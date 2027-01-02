package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
)

// VariableUsage describes one preset field linked to a variable.
//
//ts:export
type VariableUsage struct {
	ModelID     string `json:"model_id"`
	ModelName   string `json:"model_name"`
	PresetKey   string `json:"preset_key"`
	PresetLabel string `json:"preset_label"`
	FieldPath   string `json:"field_path"`
	Scope       string `json:"scope"`
}

// VariableEntry is one user variable along with every model preset field linked to it.
//
//ts:export
type VariableEntry struct {
	Name        string          `json:"name"`
	Value       float64         `json:"value"`
	Unit        string          `json:"unit,omitempty"`
	Description string          `json:"description,omitempty"`
	UsedBy      []VariableUsage `json:"used_by"`
}

// variablesResponse answers every request that reads or changes user variables.
//
//ts:export
type variablesResponse struct {
	OK                bool            `json:"ok"`
	Variables         []VariableEntry `json:"variables"`
	LoadError         string          `json:"load_error,omitempty"`
	CorruptBackupPath string          `json:"corrupt_backup_path,omitempty"`
}

// createVariableRequest is the body of POST /api/variables.
//
//ts:export
type createVariableRequest struct {
	Name        string  `json:"name"`
	Value       float64 `json:"value"`
	Unit        string  `json:"unit,omitempty"`
	Description string  `json:"description,omitempty"`
}

// updateVariableRequest is the body of PUT /api/variables/{name}.
//
//ts:export
type updateVariableRequest struct {
	Value       float64 `json:"value"`
	Unit        string  `json:"unit,omitempty"`
	Description string  `json:"description,omitempty"`
}

// renameVariableRequest is the body of PATCH /api/variables/{name}.
//
//ts:export
type renameVariableRequest struct {
	NewName string `json:"new_name"`
}

func (s *Server) globalVariableValues() map[string]float64 {
	if s.varsStore == nil {
		return map[string]float64{}
	}
	return s.varsStore.GlobalValues()
}

func (s *Server) libraryMaps() (roots map[string]string, readOnly map[string]bool, writableRoots []string) {
	cfg := s.cfgStore.Get()
	roots = make(map[string]string, len(cfg.Libraries))
	readOnly = make(map[string]bool, len(cfg.Libraries))
	for _, lib := range cfg.Libraries {
		if strings.TrimSpace(lib.Path) == "" {
			continue
		}
		roots[lib.ID] = lib.Path
		if lib.ReadOnly {
			readOnly[lib.ID] = true
		} else {
			writableRoots = append(writableRoots, lib.Path)
		}
	}
	return roots, readOnly, writableRoots
}

func (s *Server) knownModelNames(ctx context.Context) map[string]string {
	names := map[string]string{}
	if running, _ := s.worker.Status(); !running {
		return names
	}
	resp, err := s.worker.ListModels(ctx)
	if err != nil || !resp.OK {
		return names
	}
	for _, m := range resp.Models {
		if m.ID != "" && strings.TrimSpace(m.Name) != "" {
			names[m.ID] = strings.TrimSpace(m.Name)
		}
	}
	return names
}

func fallbackModelName(modelID string) string {
	if idx := strings.LastIndex(modelID, "/"); idx >= 0 && idx+1 < len(modelID) {
		return modelID[idx+1:]
	}
	return modelID
}

func (s *Server) buildVariablesResponse(ctx context.Context) variablesResponse {
	resp := variablesResponse{
		OK:        true,
		Variables: []VariableEntry{},
	}
	if s.varsStore == nil {
		return resp
	}
	if err := s.varsStore.LoadError(); err != nil {
		resp.LoadError = err.Error()
	}
	resp.CorruptBackupPath = s.varsStore.CorruptBackupPath()

	data := s.varsStore.Get()
	roots, readOnly, _ := s.libraryMaps()
	usagesByVar, _ := presets.FindVariableUsages(roots, readOnly)
	modelNames := s.knownModelNames(ctx)

	names := make([]string, 0, len(data.Global))
	for name := range data.Global {
		names = append(names, name)
	}
	slices.SortFunc(names, func(a, b string) int {
		return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
	})

	for _, name := range names {
		v := data.Global[name]
		rawUsages := usagesByVar[name]
		usedBy := make([]VariableUsage, 0, len(rawUsages))
		for _, u := range rawUsages {
			modelName := cmp.Or(modelNames[u.ModelID], fallbackModelName(u.ModelID))
			presetLabel := cmp.Or(u.PresetLabel, u.PresetKey)
			usedBy = append(usedBy, VariableUsage{
				ModelID:     u.ModelID,
				ModelName:   modelName,
				PresetKey:   u.PresetKey,
				PresetLabel: presetLabel,
				FieldPath:   u.FieldPath,
				Scope:       u.Scope,
			})
		}
		slices.SortFunc(usedBy, func(a, b VariableUsage) int {
			return cmp.Or(
				cmp.Compare(a.ModelID, b.ModelID),
				cmp.Compare(a.PresetKey, b.PresetKey),
				cmp.Compare(a.FieldPath, b.FieldPath),
			)
		})
		resp.Variables = append(resp.Variables, VariableEntry{
			Name:        name,
			Value:       v.Value,
			Unit:        v.Unit,
			Description: v.Description,
			UsedBy:      usedBy,
		})
	}
	return resp
}

// decodeVariableBody reads a JSON object body, verifies that a non-null "value" field is present,
// and unmarshals the payload into dst.
func decodeVariableBody(w http.ResponseWriter, r *http.Request, dst any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	defer r.Body.Close()

	raw, err := io.ReadAll(r.Body)
	if err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "Request body exceeds 2 MiB limit")
			return false
		}
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body")
		return false
	}

	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err != nil || obj == nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body")
		return false
	}
	rawVal, hasVal := obj["value"]
	if !hasVal || bytes.Equal(bytes.TrimSpace(rawVal), []byte("null")) {
		writeError(w, http.StatusBadRequest, "invalid_variable_value", "Variable value must be a finite number")
		return false
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body")
		return false
	}
	return true
}

func findFieldByPath(fields []worker.ParamField, path string) *worker.ParamField {
	for i := range fields {
		f := &fields[i]
		if f.Path == path {
			return f
		}
		if f.Type == worker.FieldGroup {
			if found := findFieldByPath(f.Children, path); found != nil {
				return found
			}
		}
	}
	return nil
}

func (s *Server) checkIntFieldConflicts(ctx context.Context, name string, value float64) string {
	if math.Trunc(value) == value {
		return ""
	}
	roots, readOnly, _ := s.libraryMaps()
	usagesByVar, err := presets.FindVariableUsages(roots, readOnly)
	if err != nil || len(usagesByVar[name]) == 0 {
		return ""
	}
	running, _ := s.worker.Status()
	if !running {
		return ""
	}
	schemas := map[string]*worker.SchemaResponse{}
	for _, u := range usagesByVar[name] {
		if u.ModelID == "" {
			continue
		}
		schema, seen := schemas[u.ModelID]
		if !seen {
			if fetched, err := s.worker.CachedSchema(ctx, u.ModelID); err == nil && fetched.OK {
				schema = fetched
			}
			schemas[u.ModelID] = schema
		}
		if schema == nil {
			continue
		}
		if field := findFieldByPath(schema.Fields, u.FieldPath); field != nil && field.Type == worker.FieldInt {
			modelName := cmp.Or(strings.TrimSpace(schema.Model.Name), u.ModelID)
			presetLabel := cmp.Or(u.PresetLabel, u.PresetKey)
			return fmt.Sprintf(
				"Cannot set %q to %g because integer field %q in %s (preset %q) is linked to it",
				name, value, u.FieldPath, modelName, presetLabel,
			)
		}
	}
	return ""
}

func (s *Server) requireVarsStore(w http.ResponseWriter) bool {
	if s.varsStore == nil {
		writeError(w, http.StatusInternalServerError, "variables_unavailable", "User variables store is unavailable")
		return false
	}
	if err := s.varsStore.ReadError(); err != nil {
		writeError(w, http.StatusInternalServerError, "variables_unavailable", err.Error())
		return false
	}
	return true
}

func (s *Server) handleGetVariables(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.buildVariablesResponse(r.Context()))
}

func (s *Server) handleCreateVariable(w http.ResponseWriter, r *http.Request) {
	if !s.requireVarsStore(w) {
		return
	}
	var req createVariableRequest
	if !decodeVariableBody(w, r, &req) {
		return
	}
	name := strings.TrimSpace(req.Name)
	if err := variables.ValidateName(name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_variable_name", err.Error())
		return
	}
	if err := variables.ValidateValue(req.Value); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_variable_value", err.Error())
		return
	}
	err := s.varsStore.CreateGlobal(name, variables.Variable{
		Value:       req.Value,
		Unit:        req.Unit,
		Description: req.Description,
	})
	if errors.Is(err, variables.ErrVariableExists) {
		writeError(w, http.StatusConflict, "variable_exists", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "variables_save_error", err.Error())
		return
	}
	s.worker.InvalidateSchemas()
	s.broadcastSSE("variables-changed", pathEvent{Path: s.varsStore.Path()})
	writeJSON(w, http.StatusOK, s.buildVariablesResponse(r.Context()))
}

func (s *Server) handleUpdateVariable(w http.ResponseWriter, r *http.Request) {
	if !s.requireVarsStore(w) {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	var req updateVariableRequest
	if !decodeVariableBody(w, r, &req) {
		return
	}
	if err := variables.ValidateValue(req.Value); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_variable_value", err.Error())
		return
	}
	if _, exists := s.varsStore.Get().Global[name]; !exists {
		writeError(w, http.StatusNotFound, "variable_not_found", variables.ErrVariableNotFound.Error())
		return
	}
	if conflict := s.checkIntFieldConflicts(r.Context(), name, req.Value); conflict != "" {
		writeError(w, http.StatusUnprocessableEntity, "variable_int_conflict", conflict)
		return
	}
	err := s.varsStore.UpdateGlobal(name, variables.Variable{
		Value:       req.Value,
		Unit:        req.Unit,
		Description: req.Description,
	})
	if errors.Is(err, variables.ErrVariableNotFound) {
		writeError(w, http.StatusNotFound, "variable_not_found", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, "variables_save_error", err.Error())
		return
	}
	s.worker.InvalidateSchemas()
	s.broadcastSSE("variables-changed", pathEvent{Path: s.varsStore.Path()})
	writeJSON(w, http.StatusOK, s.buildVariablesResponse(r.Context()))
}

func (s *Server) handleRenameVariable(w http.ResponseWriter, r *http.Request) {
	if !s.requireVarsStore(w) {
		return
	}
	oldName := strings.TrimSpace(r.PathValue("name"))
	var req renameVariableRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	newName := strings.TrimSpace(req.NewName)
	if err := variables.ValidateName(newName); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_variable_name", err.Error())
		return
	}
	err := s.varsStore.RenameGlobal(oldName, newName)
	switch {
	case errors.Is(err, variables.ErrVariableNotFound):
		writeError(w, http.StatusNotFound, "variable_not_found", err.Error())
		return
	case errors.Is(err, variables.ErrVariableExists):
		writeError(w, http.StatusConflict, "variable_exists", err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, "variables_save_error", err.Error())
		return
	}
	if oldName != newName {
		_, _, writableRoots := s.libraryMaps()
		if err := presets.RenameVariableLinks(oldName, newName, writableRoots); err != nil {
			_ = s.varsStore.RenameGlobal(newName, oldName)
			writeError(w, http.StatusInternalServerError, "variables_rename_links_error", err.Error())
			return
		}
		s.worker.InvalidateSchemas()
		s.broadcastSSE("variables-changed", pathEvent{Path: s.varsStore.Path()})
		s.broadcastSSE("presets-changed", pathEvent{Path: ""})
	}
	writeJSON(w, http.StatusOK, s.buildVariablesResponse(r.Context()))
}

func (s *Server) handleDeleteVariable(w http.ResponseWriter, r *http.Request) {
	if !s.requireVarsStore(w) {
		return
	}
	name := strings.TrimSpace(r.PathValue("name"))
	current, exists := s.varsStore.Get().Global[name]
	if !exists {
		writeError(w, http.StatusNotFound, "variable_not_found", variables.ErrVariableNotFound.Error())
		return
	}
	_, _, writableRoots := s.libraryMaps()
	if err := presets.BakeDeletedVariableLinks(name, current.Value, writableRoots); err != nil {
		writeError(w, http.StatusInternalServerError, "variables_bake_error", err.Error())
		return
	}
	if _, err := s.varsStore.DeleteGlobal(name); err != nil {
		if errors.Is(err, variables.ErrVariableNotFound) {
			writeError(w, http.StatusNotFound, "variable_not_found", err.Error())
			return
		}
		writeError(w, http.StatusInternalServerError, "variables_save_error", err.Error())
		return
	}
	s.worker.InvalidateSchemas()
	s.broadcastSSE("variables-changed", pathEvent{Path: s.varsStore.Path()})
	s.broadcastSSE("presets-changed", pathEvent{Path: ""})
	writeJSON(w, http.StatusOK, s.buildVariablesResponse(r.Context()))
}
