package server

import (
	"errors"
	"net/http"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
)

// presetValuesRequest carries the values a preset save stores: the UI's current values,
// component preset picks, and variable links.
//
//ts:export PresetValuesPayload
type presetValuesRequest struct {
	Params           map[string]any    `json:"params"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Links            map[string]string `json:"links,omitempty"`
}

// createPresetRequest is the body that adds a preset.
//
//ts:export
type createPresetRequest struct {
	presetValuesRequest
	Label       string   `json:"label"`
	Description string   `json:"description"`
	Scope       string   `json:"scope"`
	Tags        []string `json:"tags,omitempty"`
}

// updatePresetRequest is the body that saves the current values into a preset.
//
//ts:export
type updatePresetRequest struct {
	presetValuesRequest
	Scope string `json:"scope"`
}

// savePresetResponse is presetsResponse after a save, naming the preset to select.
//
//ts:export
type savePresetResponse struct {
	presetsResponse
	SelectedKey     string `json:"selected_key"`
	PresetSaveScope string `json:"preset_save_scope"`
}

// presetValues asks the worker's preset engine what a save of req keeps and what it is measured
// against: the model's defaults, or below, the library preset a user's changes sit on. On failure
// it writes the error response and returns false.
func (s *Server) presetValues(
	w http.ResponseWriter,
	r *http.Request,
	modelID string,
	schema *worker.SchemaResponse,
	req presetValuesRequest,
	below *presets.Preset,
) (presets.Values, bool) {
	if req.Params == nil {
		req.Params = map[string]any{}
	}
	body := map[string]any{
		"is_spec":           isSpec(schema),
		"defaults":          schema.Defaults,
		"fields":            schema.Fields,
		"components":        s.loadComponentBundles(r.Context(), modelID, schema.Fields),
		"params":            req.Params,
		"component_presets": req.ComponentPresets,
		"variables":         s.globalVariableValues(),
	}
	if len(req.Links) > 0 {
		body["links"] = req.Links
	}
	if below != nil {
		body["below"] = below
	}
	prepared, err := s.worker.PrepareSave(r.Context(), body)
	if errors.Is(err, worker.ErrInvalidPresetValues) {
		writeError(w, http.StatusUnprocessableEntity, "preset_save_error", err.Error())
		return presets.Values{}, false
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return presets.Values{}, false
	}
	return presets.Values{
		// A standalone spec preset has no Base to diff against, so it stores every field;
		// a user layer over a library spec preset diffs sparsely against the preset below.
		FullSnapshot:     isSpec(schema) && below == nil,
		CurrentParams:    prepared.Params,
		Baseline:         prepared.Baseline,
		SchemaShape:      buildSchemaShape(schema),
		ComponentPresets: prepared.ComponentPresets,
		Links:            prepared.Links,
	}, true
}

// presetSchema starts the worker and returns the model's schema, or writes the error response.
func (s *Server) presetSchema(w http.ResponseWriter, r *http.Request, modelID string) (*worker.SchemaResponse, bool) {
	if !s.requireWorker(w) {
		return nil, false
	}
	schema, err := s.worker.CachedSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return nil, false
	}
	return schema, true
}

// writePresetSaved answers a save with the preset it selects and every preset as it now stands.
func (s *Server) writePresetSaved(w http.ResponseWriter, r *http.Request, modelID, key string, schema *worker.SchemaResponse) {
	answer, ok := s.presetAnswer(w, r, modelID, schema)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, savePresetResponse{
		presetsResponse: *answer, SelectedKey: key, PresetSaveScope: s.cfgStore.Get().PresetSaveScope,
	})
}

func presetScope(raw string) string {
	if strings.TrimSpace(raw) == "library" {
		return "library"
	}
	return "user"
}

// handleCreatePreset adds a new preset. A name already in use is refused with 409: the UI
// updates an existing preset through handleUpdatePreset instead.
func (s *Server) handleCreatePreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req createPresetRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	label := strings.TrimSpace(req.Label)
	if label == "" {
		writeError(w, http.StatusBadRequest, "invalid_preset_label", "Preset name is required")
		return
	}
	scope := presetScope(req.Scope)
	if scope == "library" && s.refuseReadOnly(w, modelID) {
		return
	}
	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}
	values, ok := s.presetValues(w, r, modelID, schema, req.presetValuesRequest, nil)
	if !ok {
		return
	}

	key, err := presets.Create(modelID, schema.Model.Dir, presets.CreateOptions{
		Label:       label,
		Description: req.Description,
		Scope:       scope,
		Tags:        req.Tags,
		Values:      values,
	})
	if errors.Is(err, presets.ErrPresetExists) {
		writeError(w, http.StatusConflict, "preset_exists", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "preset_save_error", err.Error())
		return
	}

	// A read-only library only takes user-scope saves, which says nothing about the user's choice.
	if _, readOnly := s.cfgStore.Get().LibraryReadOnly(modelID); !readOnly {
		_, _ = s.cfgStore.Update(func(c *config.Config) {
			c.PresetSaveScope = scope
		})
	}
	s.writePresetSaved(w, r, modelID, key, schema)
}

// handleUpdatePreset saves the UI's current values into an existing preset: a library preset
// ("library"), or the user's own preset or their changes to a library or base preset ("user").
func (s *Server) handleUpdatePreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	var req updatePresetRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	scope := presetScope(req.Scope)
	if scope == "library" && s.refuseReadOnly(w, modelID) {
		return
	}
	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}
	if key == "base" && isSpec(schema) {
		writeError(w, http.StatusBadRequest, "invalid_preset_key", "Specs have no base preset")
		return
	}

	var below *presets.Preset
	if scope == "user" && key != "base" {
		list, err := listPresets(modelID, schema)
		if err != nil {
			writeError(w, http.StatusUnprocessableEntity, "invalid_presets_file", err.Error())
			return
		}
		below = presets.LayerBelow(list, key)
	}
	values, ok := s.presetValues(w, r, modelID, schema, req.presetValuesRequest, below)
	if !ok {
		return
	}

	err := presets.Update(modelID, schema.Model.Dir, key, scope, values)
	if errors.Is(err, presets.ErrPresetNotFound) {
		writeError(w, http.StatusNotFound, "preset_not_found", err.Error())
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "preset_save_error", err.Error())
		return
	}
	s.writePresetSaved(w, r, modelID, key, schema)
}

// handleRevertPreset drops the user's changes to a library or base preset.
func (s *Server) handleRevertPreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}
	if key == "base" && isSpec(schema) {
		writeError(w, http.StatusBadRequest, "invalid_preset_key", "Specs have no base preset")
		return
	}
	err := presets.Revert(modelID, schema.Model.Dir, key)
	if errors.Is(err, presets.ErrPresetNotFound) {
		writeError(w, http.StatusNotFound, "preset_not_found", "This preset has no user changes to revert")
		return
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "preset_revert_error", err.Error())
		return
	}
	s.writePresetSaved(w, r, modelID, key, schema)
}

// handleMovePresetToLibrary moves a preset of the user's own into the library's presets file, so
// it travels with the library. A read-only library takes no library presets.
func (s *Server) handleMovePresetToLibrary(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok || s.refuseReadOnly(w, modelID) {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}
	err := presets.MoveToLibrary(modelID, schema.Model.Dir, key, s.globalVariableValues())
	switch {
	case errors.Is(err, presets.ErrPresetNotFound):
		writeError(w, http.StatusNotFound, "preset_not_found", "No preset of your own has that key")
		return
	case errors.Is(err, presets.ErrPresetExists):
		writeError(w, http.StatusConflict, "preset_exists", "The library already has a preset with that key")
		return
	case err != nil:
		writeError(w, http.StatusUnprocessableEntity, "preset_move_error", err.Error())
		return
	}
	s.writePresetSaved(w, r, modelID, key, schema)
}
