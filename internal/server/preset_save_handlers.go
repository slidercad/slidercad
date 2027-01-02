package server

import (
	"errors"
	"maps"
	"net/http"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
)

// presetValuesRequest carries the values a preset save stores: the UI's current values,
// component preset picks, and variable links.
//
//ts:export PresetValuesPayload
type presetValuesRequest struct {
	addVariablesRequest
	preview          bool
	Params           map[string]any    `json:"params"`
	ComponentPresets map[string]string `json:"component_presets,omitempty"`
	Links            map[string]string `json:"links,omitempty"`
}

// addVariablesRequest lists personal variables to copy into the library with this save.
//
//ts:export MovePresetRequest
type addVariablesRequest struct {
	AddVariables []string `json:"add_variables,omitempty"`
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

// A save plans additions in memory, so prepare-save already sees the new
// library definitions. Nothing is persisted until the worker accepts the save.
type presetSave struct {
	values        presets.Values
	catalog       variables.Catalog
	root          string
	base          bool
	baseLinks     map[string]string
	userBaseLinks map[string]string
	before, after variables.Entries
}

func (s *Server) preparePreset(w http.ResponseWriter, r *http.Request, modelID string, schema *worker.SchemaResponse, req presetValuesRequest, scope, key string) (*presetSave, bool) {
	id := modelLibrary(modelID)
	catalog := s.variableCatalog()
	save := &presetSave{base: key == "base" && scope == "library"}
	if len(req.AddVariables) > 0 {
		if scope != "library" {
			writeError(w, http.StatusBadRequest, "invalid_scope", "Only library saves can add variables")
			return nil, false
		}
		lib, err := s.writableLibrary(id)
		if err != nil {
			writeFailure(w, err, "library_error")
			return nil, false
		}
		save.root = lib.Path
		save.before = maps.Clone(catalog.Libraries[id])
		if err := catalog.Add(id, req.AddVariables); err != nil {
			if catalog.Errors[id] != nil && !req.preview {
				if _, editErr := variables.ReadLibrary(lib.Path, true); editErr != nil {
					err = editErr
				}
			}
			writeError(w, http.StatusUnprocessableEntity, "invalid_variable", err.Error())
			return nil, false
		}
		save.after = catalog.Libraries[id]
	}
	save.catalog = catalog
	list, err := listPresets(modelID, schema)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "invalid_presets_file", err.Error())
		return nil, false
	}
	bundles, err := s.loadComponentBundles(r.Context(), modelID, schema.Fields, false)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "preset_save_error", err.Error())
		return nil, false
	}
	body := presetBody(modelID, schema, bundles, catalog)
	body["is_spec"] = isSpec(schema)
	if req.Params == nil {
		req.Params = map[string]any{}
	}
	body["params"] = req.Params
	body["component_presets"] = req.ComponentPresets
	body["scope"] = scope
	body["links"] = req.Links
	if len(list) > 0 && list[0].Key == "base" {
		save.baseLinks = list[0].Links
		if layer := list[0].UserLayer; layer != nil {
			save.userBaseLinks = layer.Links
		}
	}
	// When saving Base itself, measure against code and inherited defaults.
	// Measuring against the existing Base would erase its unchanged links.
	if save.base || save.baseLinks == nil {
		body["base_links"] = map[string]string{}
	} else {
		body["base_links"] = save.baseLinks
	}
	var below *presets.Preset
	if scope == "user" {
		below = presets.LayerBelow(list, key)
		if below != nil {
			body["below"] = below
		}
	}
	prepared, err := s.worker.PrepareSave(r.Context(), body)
	if errors.Is(err, worker.ErrInvalidPresetValues) {
		writeError(w, http.StatusUnprocessableEntity, "preset_save_error", err.Error())
		return nil, false
	}
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return nil, false
	}
	save.values = presets.Values{
		FullSnapshot:     isSpec(schema) && below == nil,
		CurrentParams:    prepared.Params,
		Baseline:         prepared.Baseline,
		SchemaShape:      buildSchemaShape(schema),
		ComponentPresets: prepared.ComponentPresets,
		Links:            prepared.Links,
		UserLinks:        prepared.UserLinks,
		Keep:             prepared.Keep,
	}
	return save, true
}

func (s *Server) commitPreset(save *presetSave, write func() error) (err error) {
	if save.base || save.after != nil {
		defer s.holdLibraryFiles()()
	}
	if save.after == nil {
		return write()
	}
	var undo fsutil.Rollback
	defer undo.Finish(&err)
	path := variables.LibraryPath(save.root)
	if err = undo.Capture(path); err != nil {
		return err
	}
	if err = variables.WriteLibrary(save.root, save.before, save.after); err != nil {
		return err
	}
	if err = write(); err != nil {
		return err
	}
	s.variablesChanged(path, true)
	return nil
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
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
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
	save, ok := s.preparePreset(w, r, modelID, schema, req.presetValuesRequest, scope, "")
	if !ok {
		return
	}

	var key string
	err := s.commitPreset(save, func() error {
		var err error
		key, err = presets.Create(modelID, schema.Model.Dir, presets.CreateOptions{
			Label:       label,
			Description: req.Description,
			Scope:       scope,
			Tags:        req.Tags,
			Values:      save.values,
		})
		return err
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
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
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

	save, ok := s.preparePreset(w, r, modelID, schema, req.presetValuesRequest, scope, key)
	if !ok {
		return
	}
	err := s.commitPreset(save, func() error { return presets.Update(modelID, schema.Model.Dir, key, scope, save.values) })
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
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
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

func movedPresetOverridden(selected *presets.Preset, save *presetSave, libID string) bool {
	if len(selected.VariableOverrides) > 0 {
		return true
	}
	for _, name := range save.values.Links {
		if save.catalog.Overridden(libID, name) {
			return true
		}
	}
	for _, link := range selected.ResolvedLinks {
		lib, name := variables.SplitLink(libID, link)
		if save.catalog.Overridden(lib, name) {
			return true
		}
	}
	return false
}

// handleMovePresetToLibrary moves a preset of the user's own into the library's presets file, so
// it travels with the library. A read-only library takes no library presets.
func (s *Server) handleMovePresetToLibrary(w http.ResponseWriter, r *http.Request) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	modelID, ok := extractModelID(w, r)
	if !ok || s.refuseReadOnly(w, modelID) {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}
	var req addVariablesRequest
	if !decodeJSON(w, r, &req, true) {
		return
	}
	answer, ok := s.presetAnswer(w, r, modelID, schema)
	if !ok {
		return
	}
	var selected *presets.Preset
	for i := range answer.Presets {
		if answer.Presets[i].Key == key {
			selected = &answer.Presets[i]
			break
		}
	}
	if selected != nil && selected.Source == "library" && selected.UserLayer != nil {
		writeError(w, http.StatusConflict, "preset_exists", "The library already has a preset with that key")
		return
	}
	if selected == nil || selected.Source != "user" {
		writeError(w, http.StatusNotFound, "preset_not_found", "No preset of your own has that key")
		return
	}
	if selected.Error != "" {
		writeError(w, http.StatusUnprocessableEntity, "preset_move_error", selected.Error)
		return
	}
	payload := presetValuesRequest{addVariablesRequest: req, Params: selected.ResolvedParams, Links: selected.ResolvedLinks, ComponentPresets: selected.ComponentPresets}
	save, ok := s.preparePreset(w, r, modelID, schema, payload, "library", key)
	if !ok {
		return
	}
	overridden := movedPresetOverridden(selected, save, modelLibrary(modelID))
	err := s.commitPreset(save, func() error {
		return presets.MoveToLibrary(modelID, schema.Model.Dir, key, save.values, overridden)
	})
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
