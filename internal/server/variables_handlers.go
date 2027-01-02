package server

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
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
	// Scope is the preset file holding the link, "library" or "user".
	Scope string `json:"scope"`
}

// VariableEntry is one definition and the saved links that use it.
//
//ts:export
type VariableEntry struct {
	// Scope is "global" for all libraries, "user_library" for a personal value
	// in one library, or "library" for a value shared with that library.
	Scope string `json:"scope"`
	// LibraryID is the library this definition belongs to, empty for global variables.
	LibraryID string `json:"library_id"`
	Name      string `json:"name"`
	variables.Variable
	UsedBy []VariableUsage `json:"used_by"`
}

// VariableLibrary describes a configured library and any error reading its variables.json.
//
//ts:export
type VariableLibrary struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ReadOnly  bool   `json:"read_only"`
	LoadError string `json:"load_error,omitempty"`
}

// variablesResponse lists definitions across all scopes, including overridden values.
//
//ts:export
type variablesResponse struct {
	OK                bool              `json:"ok"`
	Variables         []VariableEntry   `json:"variables"`
	Libraries         []VariableLibrary `json:"libraries"`
	LoadError         string            `json:"load_error,omitempty"`
	CorruptBackupPath string            `json:"corrupt_backup_path,omitempty"`
}

// variableRequest selects a definition to edit or promote. DELETE takes these
// options in the query. Preview shared edits with dry_run and return the plan as expected_plan.
//
//ts:export
type variableRequest struct {
	// Scope selects "global", "user_library" (personal) or "library" (shared).
	// Promotion takes the scope of the personal value to copy or move.
	Scope string `json:"scope"`
	// LibraryID selects the library, empty for global edits. For promotion it is the destination.
	LibraryID    string `json:"library_id"`
	DryRun       bool   `json:"dry_run,omitempty"`
	ExpectedPlan string `json:"expected_plan,omitempty"`
}

// updateVariableRequest replaces the value and metadata of one definition.
//
//ts:export
type updateVariableRequest struct {
	variableRequest
	variables.Variable
}

// createVariableRequest adds a named definition in the selected scope.
//
//ts:export
type createVariableRequest struct {
	updateVariableRequest
	Name string `json:"name"`
}

// renameVariableRequest renames a definition and the links that follow it.
//
//ts:export
type renameVariableRequest struct {
	variableRequest
	NewName string `json:"new_name"`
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
	resp := variablesResponse{OK: true, Variables: []VariableEntry{}, Libraries: []VariableLibrary{}, CorruptBackupPath: s.varsStore.CorruptBackupPath()}
	if err := s.varsStore.LoadError(); err != nil {
		resp.LoadError = err.Error()
	}
	roots := s.libraryRoots()
	catalog := s.varsStore.Catalog(roots)
	for _, lib := range s.cfgStore.Get().Libraries {
		info := VariableLibrary{ID: lib.ID, Name: lib.Name, ReadOnly: lib.ReadOnly}
		if err := catalog.Errors[lib.ID]; err != nil {
			info.LoadError = err.Error()
		}
		resp.Libraries = append(resp.Libraries, info)
	}
	files, _ := presets.ScanLinks(roots, "")
	usages := files.Usages()
	modelNames := s.knownModelNames(ctx)
	add := func(scope, id string) {
		entries := catalog.Scope(scope, id)
		names := slices.SortedFunc(maps.Keys(entries), func(a, b string) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
		})
		for _, name := range names {
			usedBy := []VariableUsage{}
			for _, u := range usages[name] {
				lib := modelLibrary(u.ModelID)
				if id != "" && lib != id {
					continue
				}
				_, owner := catalog.Resolve(lib, name)
				if u.Scope == "library" {
					if scope != variables.Library && (owner != scope || !catalog.Overridden(lib, name)) {
						continue
					}
				} else if owner != scope {
					continue
				}
				usedBy = append(usedBy, VariableUsage{
					ModelID:   u.ModelID,
					ModelName: cmp.Or(modelNames[u.ModelID], fallbackModelName(u.ModelID)),
					PresetKey: u.PresetKey, PresetLabel: u.PresetLabel,
					FieldPath: u.FieldPath, Scope: u.Scope,
				})
			}
			slices.SortFunc(usedBy, func(a, b VariableUsage) int {
				return cmp.Or(cmp.Compare(a.ModelID, b.ModelID), cmp.Compare(a.PresetKey, b.PresetKey), cmp.Compare(a.FieldPath, b.FieldPath), cmp.Compare(a.Scope, b.Scope))
			})
			resp.Variables = append(resp.Variables, VariableEntry{Scope: scope, LibraryID: id, Name: name, Variable: entries[name], UsedBy: usedBy})
		}
	}
	add(variables.Global, "")
	for _, id := range slices.Sorted(maps.Keys(catalog.User.Libraries)) {
		add(variables.UserLibrary, id)
	}
	for _, id := range slices.Sorted(maps.Keys(catalog.Libraries)) {
		add(variables.Library, id)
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
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	writeJSON(w, http.StatusOK, s.buildVariablesResponse(r.Context()))
}

func (s *Server) handleCreateVariable(w http.ResponseWriter, r *http.Request) {
	var req createVariableRequest
	if decodeVariableBody(w, r, &req) {
		s.changeVariable(w, r, req.variableRequest, variableEdit{Action: "create", Name: req.Name, Value: req.Variable})
	}
}

func (s *Server) handleUpdateVariable(w http.ResponseWriter, r *http.Request) {
	var req updateVariableRequest
	if decodeVariableBody(w, r, &req) {
		s.changeVariable(w, r, req.variableRequest, variableEdit{Action: "update", Name: r.PathValue("name"), Value: req.Variable})
	}
}

func (s *Server) handleRenameVariable(w http.ResponseWriter, r *http.Request) {
	var req renameVariableRequest
	if decodeJSON(w, r, &req, false) {
		s.changeVariable(w, r, req.variableRequest, variableEdit{Action: "rename", Name: r.PathValue("name"), NewName: req.NewName})
	}
}

func (s *Server) handleDeleteVariable(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	req := variableRequest{Scope: q.Get("scope"), LibraryID: q.Get("library_id"), DryRun: q.Get("dry_run") == "true", ExpectedPlan: q.Get("expected_plan")}
	s.changeVariable(w, r, req, variableEdit{Action: "delete", Name: r.PathValue("name")})
}

func (s *Server) handlePromoteVariable(w http.ResponseWriter, r *http.Request) {
	var req variableRequest
	if decodeJSON(w, r, &req, false) {
		s.changeVariable(w, r, req, variableEdit{Action: "promote", Name: r.PathValue("name")})
	}
}

func (s *Server) changeVariable(w http.ResponseWriter, r *http.Request, req variableRequest, edit variableEdit) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	if !s.requireVarsStore(w) {
		return
	}
	edit.Name, edit.NewName = strings.TrimSpace(edit.Name), strings.TrimSpace(edit.NewName)
	edit.Scope, edit.LibraryID = req.Scope, req.LibraryID
	if err := variables.ValidateName(edit.Name); err != nil {
		writeError(w, http.StatusBadRequest, "invalid_variable_name", err.Error())
		return
	}
	if edit.Action == "rename" {
		if err := variables.ValidateName(edit.NewName); err != nil {
			writeError(w, http.StatusBadRequest, "invalid_variable_name", err.Error())
			return
		}
	}
	if (req.Scope != variables.Global && req.Scope != variables.UserLibrary && req.Scope != variables.Library) ||
		(edit.Action == "promote" && req.Scope == variables.Library) ||
		(req.LibraryID == "") != (req.Scope == variables.Global && edit.Action != "promote") {
		writeError(w, http.StatusBadRequest, "invalid_scope", "Specify a variable scope and its library")
		return
	}
	if req.LibraryID != "" {
		if _, ok := s.cfgStore.Get().FindLibrary(req.LibraryID); !ok {
			writeError(w, http.StatusNotFound, "library_not_found", "Unknown library")
			return
		}
	}
	shared := edit.shared()
	if shared && s.refuseReadOnly(w, req.LibraryID) {
		return
	}
	if shared && !req.DryRun {
		defer s.holdLibraryFiles()()
	}
	// A watcher notification may still be in the debounce interval.
	if err := s.varsStore.Reload(); err != nil && s.varsStore.ReadError() != nil {
		writeFailure(w, err, "variables_unavailable")
		return
	}
	plan, err := s.planVariable(r.Context(), edit, req.DryRun)
	switch {
	case errors.Is(err, variables.ErrVariableExists):
		writeError(w, http.StatusConflict, "variable_exists", err.Error())
		return
	case errors.Is(err, variables.ErrVariableNotFound):
		writeError(w, http.StatusNotFound, "variable_not_found", err.Error())
		return
	case err != nil:
		writeFailure(w, err, "variables_save_error")
		return
	}
	if req.DryRun {
		writeJSON(w, http.StatusOK, plan.impact)
		return
	}
	if shared && req.ExpectedPlan != plan.impact.Plan {
		writeJSON(w, http.StatusConflict, plan.impact)
		return
	}
	if len(plan.impact.Problems) > 0 {
		if shared {
			writeJSON(w, http.StatusUnprocessableEntity, plan.impact)
		} else {
			code := "variable_change_blocked"
			if plan.intConflict {
				code = "variable_int_conflict"
			}
			writeError(w, http.StatusUnprocessableEntity, code, strings.Join(plan.impact.Problems, "\n"))
		}
		return
	}
	if err := s.applyVariable(context.WithoutCancel(r.Context()), plan); err != nil {
		writeFailure(w, err, "variables_save_error")
		return
	}
	path := s.varsStore.Path()
	if shared {
		path = variables.LibraryPath(plan.root)
	}
	s.variablesChanged(path, len(plan.files) > 0)
	if len(plan.sources) > 0 {
		s.broadcastSSE("file-changed", pathEvent{Path: ""})
	}
	writeJSON(w, http.StatusOK, s.buildVariablesResponse(r.Context()))
}
