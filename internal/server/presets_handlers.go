package server

import (
	"net/http"
	"strings"

	"github.com/slidercad/slidercad/internal/presets"
)

func (s *Server) handleGetPresets(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}
	if answer, ok := s.presetAnswer(w, r, modelID, schema); ok {
		writeJSON(w, http.StatusOK, answer)
	}
}

func (s *Server) handleSetPresetVerification(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	var req struct {
		Scope  string `json:"scope"`
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}

	status, err := presets.ParseVerificationStatus(req.Status)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_verification_status", err.Error())
		return
	}

	scope := presetScope(req.Scope)
	if key == "base" && strings.TrimSpace(req.Scope) != "user" {
		scope = "base"
	}
	// The base preset's verification is stored in the library's presets.json, unless it is
	// the verification of the user's changes to it.
	if scope != "user" && s.refuseReadOnly(w, modelID) {
		return
	}

	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}

	err = presets.SetVerification(modelID, schema.Model.Dir, key, scope, &presets.Verification{
		Status: status,
		Note:   req.Note,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "preset_verification_error", err.Error())
		return
	}

	if answer, ok := s.presetAnswer(w, r, modelID, schema); ok {
		writeJSON(w, http.StatusOK, answer)
	}
}

func (s *Server) handleRenamePreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	oldKey := strings.TrimSpace(r.PathValue("key"))
	var req struct {
		Scope       string    `json:"scope"`
		Label       string    `json:"label"`
		Description string    `json:"description"`
		Tags        *[]string `json:"tags,omitempty"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	scope := presetScope(req.Scope)
	if oldKey == "base" {
		scope = "base"
	}
	// Base preset metadata is stored in the library's presets.json.
	if scope != "user" && s.refuseReadOnly(w, modelID) {
		return
	}

	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}

	newKey, err := presets.Rename(modelID, schema.Model.Dir, oldKey, scope, req.Label, req.Description, req.Tags)
	if err != nil {
		writeError(w, http.StatusBadRequest, "preset_rename_error", err.Error())
		return
	}

	answer, ok := s.presetAnswer(w, r, modelID, schema)
	if !ok {
		return
	}
	answer["key"] = newKey
	writeJSON(w, http.StatusOK, answer)
}

func (s *Server) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	scope := presetScope(r.URL.Query().Get("scope"))
	if scope == "library" && s.refuseReadOnly(w, modelID) {
		return
	}

	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}

	if err := presets.Delete(modelID, schema.Model.Dir, key, scope); err != nil {
		writeError(w, http.StatusBadRequest, "preset_delete_error", err.Error())
		return
	}

	if answer, ok := s.presetAnswer(w, r, modelID, schema); ok {
		writeJSON(w, http.StatusOK, answer)
	}
}

func (s *Server) handleSetPreferredPreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	key := strings.TrimSpace(req.Key)

	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}

	if err := presets.SetUserPreferred(modelID, schema.Model.Dir, key); err != nil {
		writeError(w, http.StatusInternalServerError, "preset_pin_error", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"preferred_key": presets.PreferredKey(modelID, schema.Model.Dir),
	})
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
