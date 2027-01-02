package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log"
	"maps"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
)

// modelsResponse lists the libraries and the models found in them.
//
//ts:export
type modelsResponse struct {
	OK            bool               `json:"ok"`
	Libraries     []config.Library   `json:"libraries"`
	Models        []worker.ModelInfo `json:"models"`
	LibraryErrors map[string]string  `json:"library_errors"`
	// EmptyFolders are the folders holding nothing, which no model's path shows.
	EmptyFolders []worker.EmptyFolder `json:"empty_folders"`
	// Helpers are the Python files that are not models, for others to import.
	Helpers []worker.HelperInfo `json:"helpers"`
	// LibrariesWithReadme has the IDs of the libraries with a README.md at their root. It is
	// absent when no library is configured.
	LibrariesWithReadme *[]string `json:"libraries_with_readme,omitempty"`
}

// modelDetailResponse is one model with its parameters and presets.
//
//ts:export
type modelDetailResponse struct {
	presetsResponse
	Model    worker.ModelInfo    `json:"model"`
	Fields   []worker.ParamField `json:"fields"`
	Defaults map[string]any      `json:"defaults"`
	// Layouts are the model's export layouts, in the order it defines them.
	Layouts []worker.LayoutInfo `json:"layouts"`
}

// modelTagsRequest replaces a model's tags of one scope.
//
//ts:export
type modelTagsRequest struct {
	// Scope is "library" or "user"; left out, the library unless it is read-only.
	Scope string   `json:"scope,omitempty"`
	Tags  []string `json:"tags"`
}

//ts:export
type modelTagsResponse struct {
	OK          bool     `json:"ok"`
	Tags        []string `json:"tags"`
	LibraryTags []string `json:"library_tags"`
	UserTags    []string `json:"user_tags"`
}

// updateDefaultsRequest asks to preview, or write, the current values as the model's defaults.
//
//ts:export
type updateDefaultsRequest struct {
	presetValuesRequest
	DryRun bool `json:"dry_run"`
	// ExpectedSHA256 is the file's hash from the preview; writing requires it.
	ExpectedSHA256 string `json:"expected_sha256,omitempty"`
}

// renameModelRequest changes a model's display name, its file name, or both.
//
//ts:export
type renameModelRequest struct {
	Name     *string `json:"name,omitempty"`
	FileStem *string `json:"file_stem,omitempty"`
}

// validModelID reports whether id has the shape of a model ID, "<library_id>/<rel_local_id>".
func validModelID(id string) bool {
	isControl := func(r rune) bool { return r < 32 || r == 127 }
	if len(id) > 256 || strings.ContainsAny(id, `\:`) || strings.ContainsFunc(id, isControl) {
		return false
	}
	segments := strings.Split(id, "/")
	if len(segments) < 2 || !validLibraryIDPattern.MatchString(segments[0]) {
		return false
	}
	return !slices.ContainsFunc(segments, func(s string) bool { return s == "" || s == "." || s == ".." })
}

// extractModelID reads the model ID from the path, or writes the error and reports false.
func extractModelID(w http.ResponseWriter, r *http.Request) (string, bool) {
	modelID := r.PathValue("id")
	if !validModelID(modelID) {
		writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
		return "", false
	}
	return modelID, true
}

// attachModelSummary adds what the worker does not know about a model: its tags, its presets and
// whether it has a README.
func attachModelSummary(m *worker.ModelInfo, c variables.Catalog) {
	// The page takes both for lists, so neither may be null.
	m.Folders = nonNil(m.Folders)
	m.FolderLabels = nonNil(m.FolderLabels)
	if m.Dir == "" {
		return
	}
	id := modelLibrary(m.ID)
	overrides := map[string]bool{}
	for name := range c.Libraries[id] {
		overrides[name] = c.Overridden(id, name)
	}
	summary := presets.LoadModelSummary(m.ID, m.Dir, m.Role == worker.RoleSpec, overrides)
	m.Tags = summary.Tags
	m.LibraryTags = summary.LibraryTags
	m.UserTags = summary.UserTags
	m.Presets = summary.Presets
	m.PreferredPreset = summary.Preferred
	m.HasReadme = modelReadmeDir(*m) != ""
}

// listModels asks the worker which models the libraries hold, or writes the error and reports false.
func (s *Server) listModels(w http.ResponseWriter, r *http.Request) (*worker.ModelsResponse, bool) {
	if !s.requireWorker(w) {
		return nil, false
	}
	resp, err := s.worker.ListModels(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return nil, false
	}
	if !resp.OK {
		writeError(w, http.StatusUnprocessableEntity, "worker_models_error", resp.Error)
		return nil, false
	}
	return resp, true
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgStore.Get()
	if len(cfg.Libraries) == 0 {
		writeJSON(w, http.StatusOK, modelsResponse{
			OK:            true,
			Libraries:     []config.Library{},
			Models:        []worker.ModelInfo{},
			LibraryErrors: map[string]string{},
			EmptyFolders:  []worker.EmptyFolder{},
			Helpers:       []worker.HelperInfo{},
		})
		return
	}

	epoch := s.presetEpoch()
	resp, ok := s.listModels(w, r)
	if !ok {
		return
	}

	models := nonNil(resp.Models)
	libErrors := resp.LibraryErrors
	if libErrors == nil {
		libErrors = map[string]string{}
	}
	s.reconcileUserPresets(models, epoch)
	catalog := s.variableCatalog()
	for i := range models {
		attachModelSummary(&models[i], catalog)
	}
	withReadme := librariesWithReadme(cfg.Libraries)
	writeJSON(w, http.StatusOK, modelsResponse{
		OK:                  true,
		Libraries:           cfg.Libraries,
		Models:              models,
		LibraryErrors:       libErrors,
		EmptyFolders:        nonNil(resp.EmptyFolders),
		Helpers:             nonNil(resp.Helpers),
		LibrariesWithReadme: &withReadme,
	})
}

// isUnknownModel reports whether a worker error says it has no model with the ID it was given.
func isUnknownModel(workerError string) bool {
	return strings.HasPrefix(workerError, "Unknown model:")
}

func writeWorkerSchemaError(w http.ResponseWriter, schema *worker.SchemaResponse, err error) {
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	msg := schema.Error
	if msg == "" {
		msg = "failed to load model schema"
	}
	if isUnknownModel(msg) {
		writeWorkerError(w, http.StatusNotFound, "model_not_found", msg, schema.ErrorDetail)
		return
	}
	writeWorkerError(w, http.StatusUnprocessableEntity, "model_error", msg, schema.ErrorDetail)
}

func (s *Server) handleGetModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	if !s.requireWorker(w) {
		return
	}

	// Opening a model must see its current source, so this fetch bypasses the cache (and refreshes it).
	schema, err := s.worker.GetSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return
	}

	answer, ok := s.presetAnswer(w, r, modelID, schema)
	if !ok {
		return
	}
	attachModelSummary(&schema.Model, s.variableCatalog())
	detail := modelDetailResponse{
		presetsResponse: *answer,
		Model:           schema.Model,
		Fields:          schema.Fields,
		Defaults:        schema.Defaults,
		Layouts:         schema.Layouts,
	}
	if detail.Fields == nil {
		detail.Fields = []worker.ParamField{}
	}
	if detail.Defaults == nil {
		detail.Defaults = map[string]any{}
	}
	if detail.Layouts == nil {
		detail.Layouts = []worker.LayoutInfo{}
	}
	writeJSON(w, http.StatusOK, detail)
}

func (s *Server) handleSetModelTags(w http.ResponseWriter, r *http.Request) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req modelTagsRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}

	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		if _, ro := s.cfgStore.Get().LibraryReadOnly(modelID); ro {
			scope = "user"
		} else {
			scope = "library"
		}
	}
	if scope != "library" && scope != "user" {
		writeError(w, http.StatusBadRequest, "invalid_scope", fmt.Sprintf("invalid tag scope %q", scope))
		return
	}
	if scope == "library" && s.refuseReadOnly(w, modelID) {
		return
	}

	resp, ok := s.listModels(w, r)
	if !ok {
		return
	}

	i := slices.IndexFunc(resp.Models, func(m worker.ModelInfo) bool { return m.ID == modelID })
	if i < 0 {
		writeError(w, http.StatusNotFound, "model_not_found", fmt.Sprintf("model %q not found", modelID))
		return
	}

	summary, err := presets.SetModelTags(modelID, resp.Models[i].Dir, scope, req.Tags)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "model_tags_error", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, modelTagsResponse{
		OK:          true,
		Tags:        nonNil(summary.Tags),
		LibraryTags: nonNil(summary.LibraryTags),
		UserTags:    nonNil(summary.UserTags),
	})
}

func defaultLinkChanges(before, after map[string]string, personal bool) []worker.DefaultLinkChange {
	paths := make(map[string]string, len(before)+len(after))
	maps.Copy(paths, before)
	maps.Copy(paths, after)
	changes := []worker.DefaultLinkChange{}
	for _, path := range slices.Sorted(maps.Keys(paths)) {
		if before[path] != after[path] {
			changes = append(changes, worker.DefaultLinkChange{Personal: personal, Path: path, Before: before[path], After: after[path]})
		}
	}
	return changes
}

func unsupportedConflictsWithLinks(unsupported []worker.UnsupportedDefaultChange, links, userLinks map[string]string) bool {
	if len(unsupported) == 0 || (len(links) == 0 && len(userLinks) == 0) {
		return false
	}
	for _, u := range unsupported {
		prefix := u.Path + "."
		for path := range links {
			if u.Path == path || strings.HasPrefix(path, prefix) {
				return true
			}
		}
		for path := range userLinks {
			if u.Path == path || strings.HasPrefix(path, prefix) {
				return true
			}
		}
	}
	return false
}

func (s *Server) handleUpdateModelDefaults(w http.ResponseWriter, r *http.Request) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req updateDefaultsRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}
	if s.refuseReadOnly(w, modelID) {
		return
	}

	schema, ok := s.presetSchema(w, r, modelID)
	if !ok {
		return
	}
	req.preview = req.DryRun
	save, ok := s.preparePreset(w, r, modelID, schema, req.presetValuesRequest, "library", "base")
	if !ok {
		return
	}
	// prepare-save substitutes library values even for inherited links it omits.
	// Those numbers must reach update-defaults too, or a user's override leaks into code.
	params := save.values.CurrentParams
	hasSavedLinks := len(save.values.Links) > 0 || len(save.values.UserLinks) > 0
	update := func(ctx context.Context, dry bool) (*worker.UpdateDefaultsResponse, error) {
		result, err := s.worker.UpdateDefaults(ctx, modelID, params, req.ComponentPresets, save.values.Keep, dry, strings.TrimSpace(req.ExpectedSHA256))
		if err == nil && unsupportedConflictsWithLinks(result.Unsupported, save.values.Links, save.values.UserLinks) {
			result.OK = false
			result.Error = "Cannot save links with unsupported default edits"
		}
		return result, err
	}
	var resp *worker.UpdateDefaultsResponse
	var err error
	if req.DryRun || hasSavedLinks {
		resp, err = update(r.Context(), true)
	}
	if !req.DryRun && err == nil && (resp == nil || resp.OK) {
		err = s.commitPreset(save, func() (err error) {
			var undo fsutil.Rollback
			defer undo.Finish(&err)
			if err = undo.Capture(schema.Model.Path); err != nil {
				return err
			}
			resp, err = update(context.WithoutCancel(r.Context()), false)
			if err != nil {
				return err
			}
			if !resp.OK {
				return errors.New(resp.Error)
			}
			return presets.SaveBase(modelID, schema.Model.Dir, save.values.Links, save.values.UserLinks, resp.Updated > 0)
		})
		if err == nil {
			s.worker.InvalidateSchemas()
			s.broadcastSSE("presets-changed", pathEvent{Path: ""})
			if resp.Updated > 0 {
				s.broadcastSSE("file-changed", pathEvent{Path: resp.File})
			}
		}
	}
	if err != nil && (resp == nil || resp.OK) {
		writeError(w, http.StatusBadGateway, "update_defaults_failed", err.Error())
		return
	}
	resp.Changes = nonNil(resp.Changes)
	resp.Unsupported = nonNil(resp.Unsupported)
	resp.LinkChanges = append(defaultLinkChanges(save.baseLinks, save.values.Links, false),
		defaultLinkChanges(save.userBaseLinks, save.values.UserLinks, true)...)
	if !resp.OK {
		if isUnknownModel(resp.Error) {
			writeWorkerError(w, http.StatusNotFound, "model_not_found", resp.Error, resp.ErrorDetail)
			return
		}
		if strings.Contains(resp.Error, "expected_sha256 is required") {
			writeError(w, http.StatusBadRequest, "missing_sha256", resp.Error)
			return
		}
		if len(resp.Unsupported) == 0 && len(resp.Changes) == 0 && resp.SHA256 == "" {
			writeWorkerError(w, http.StatusUnprocessableEntity, "update_defaults_failed", resp.Error, resp.ErrorDetail)
			return
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRenameModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req renameModelRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.Name == nil && req.FileStem == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "name or file_stem is required")
		return
	}
	if s.refuseReadOnly(w, modelID) {
		return
	}

	if !s.requireWorker(w) {
		return
	}

	resp, err := s.renameModel(r.Context(), modelID, req)
	if err != nil {
		writeRequestError(w, err, "rename_failed")
		return
	}
	if resp.Changed {
		s.handleSourceFileChanged(resp.Path)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) renameModel(ctx context.Context, modelID string, req renameModelRequest) (*worker.RenameModelResponse, error) {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	defer s.holdLibraryFiles()()
	// Once begun it is finished, or the user's presets would not follow the model.
	resp, err := s.worker.RenameModel(context.WithoutCancel(ctx), modelID, req.Name, req.FileStem)
	if err != nil {
		return nil, err
	}
	moveUserPresets([]worker.MovedModel{{OldID: modelID, NewID: resp.ModelID}})
	return resp, nil
}

// presetEpoch tells a list of models made before a change to the libraries' files from one made after.
func (s *Server) presetEpoch() int {
	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	return s.reconcileEpoch
}

// reconcileUserPresets re-attaches user-scope preset files whose model moved on disk. The
// discovered ID set is fingerprinted so a refresh that discovered the same models does no
// filesystem work, which keeps this off the hot path of every model list. epoch is what presetEpoch
// said before the models were listed.
func (s *Server) reconcileUserPresets(models []worker.ModelInfo, epoch int) {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		if id := strings.TrimSpace(m.ID); id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	fingerprint := hex.EncodeToString(sum[:])

	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if s.reconcilePauses > 0 || s.reconcileEpoch != epoch || s.reconciledSet == fingerprint {
		return
	}
	s.reconciledSet = fingerprint

	res, err := presets.ReconcileUserPresets(ids)
	if err != nil {
		log.Printf("preset reconciliation: %v", err)
		return
	}
	for newID, oldID := range res.Adopted {
		log.Printf("preset reconciliation: adopted user presets from %q as %q", oldID, newID)
	}
	for _, oldID := range res.Ambiguous {
		log.Printf("preset reconciliation: %q matches more than one model; left in place", oldID)
	}
	if n := len(res.Restored); n > 0 {
		log.Printf("preset reconciliation: restored the user presets of %d deleted model(s) that are back", n)
	}
	if n := len(res.Pruned); n > 0 {
		log.Printf("preset reconciliation: removed the user presets of %d model(s) deleted long ago", n)
	}
}
