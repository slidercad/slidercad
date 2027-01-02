package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log"
	"net/http"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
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
func attachModelSummary(m *worker.ModelInfo) {
	// The page takes both for lists, so neither may be null.
	m.Folders = nonNil(m.Folders)
	m.FolderLabels = nonNil(m.FolderLabels)
	if m.Dir == "" {
		return
	}
	summary := presets.LoadModelSummary(m.ID, m.Dir, m.Role == worker.RoleSpec)
	m.Tags = summary.Tags
	m.LibraryTags = summary.LibraryTags
	m.UserTags = summary.UserTags
	m.Presets = summary.Presets
	m.PreferredPreset = summary.Preferred
	m.HasReadme = modelReadmeDir(*m) != ""
}

// discoverModels asks the worker which models the libraries hold.
func (s *Server) discoverModels(ctx context.Context) (*worker.ModelsResponse, error) {
	if err := s.ensureWorkerRunning(); err != nil {
		return nil, refuse(http.StatusServiceUnavailable, "worker_unavailable", "%v", err)
	}
	resp, err := s.worker.ListModels(ctx)
	if err != nil {
		return nil, refuse(http.StatusBadGateway, "worker_error", "%v", err)
	}
	if !resp.OK {
		return nil, refuse(http.StatusUnprocessableEntity, "worker_models_error", "%s", resp.Error)
	}
	return resp, nil
}

// modelAt finds the model of a file, given from its library's root with forward slashes.
func modelAt(models []worker.ModelInfo, libraryID, file string) (worker.ModelInfo, bool) {
	for _, model := range models {
		if model.LibraryID == libraryID && filepath.ToSlash(model.RelPath) == file {
			return model, true
		}
	}
	return worker.ModelInfo{}, false
}

// listModels is discoverModels for a handler: it writes the error and reports false.
func (s *Server) listModels(w http.ResponseWriter, r *http.Request) (*worker.ModelsResponse, bool) {
	resp, err := s.discoverModels(r.Context())
	if err != nil {
		writeFailure(w, err, "worker_error")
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
	for i := range models {
		attachModelSummary(&models[i])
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

// schemaError is why the worker gave no schema, or nil when it did.
func schemaError(schema *worker.SchemaResponse, err error) error {
	if err != nil {
		return refuse(http.StatusBadGateway, "worker_error", "%v", err)
	}
	if schema.OK {
		return nil
	}
	msg := schema.Error
	if msg == "" {
		msg = "failed to load model schema"
	}
	failed := &worker.RequestError{
		Status: http.StatusUnprocessableEntity, Code: "model_error", Message: msg, ErrorDetail: schema.ErrorDetail,
	}
	if isUnknownModel(msg) {
		failed.Status, failed.Code = http.StatusNotFound, "model_not_found"
	}
	return failed
}

func (s *Server) handleGetModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	if !s.requireWorker(w) {
		return
	}

	detail, err := modelDetail(r.Context(), s.worker, modelID, modelID)
	if err != nil {
		writeRequestError(w, err, "worker_error")
		return
	}
	writeJSON(w, http.StatusOK, detail)
}

// modelDetail reads a model, and the presets and components it uses, from a worker. userID is the ID the
// user's own presets of the model are kept under.
func modelDetail(ctx context.Context, from *worker.Manager, modelID, userID string) (*modelDetailResponse, error) {
	// Opening a model must see its current source, so this fetch bypasses the cache (and refreshes it).
	schema, err := from.GetSchema(ctx, modelID)
	if err := schemaError(schema, err); err != nil {
		return nil, err
	}
	answer, err := resolvePresets(ctx, from, modelID, userID, schema)
	if err != nil {
		return nil, err
	}
	attachModelSummary(&schema.Model)
	detail := &modelDetailResponse{
		presetsResponse: *answer,
		Model:           schema.Model,
		Fields:          nonNil(schema.Fields),
		Defaults:        schema.Defaults,
		Layouts:         nonNil(schema.Layouts),
	}
	if detail.Defaults == nil {
		detail.Defaults = map[string]any{}
	}
	return detail, nil
}

func (s *Server) handleSetModelTags(w http.ResponseWriter, r *http.Request) {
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

func (s *Server) handleUpdateModelDefaults(w http.ResponseWriter, r *http.Request) {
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

	if !s.requireWorker(w) {
		return
	}

	resp, err := s.worker.UpdateDefaults(r.Context(), modelID, req.Params, req.ComponentPresets, req.DryRun, strings.TrimSpace(req.ExpectedSHA256))
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if !req.DryRun && resp.OK && resp.Updated > 0 && resp.File != "" {
		_, _ = presets.DowngradeBaseVerificationForFile(resp.File)
	}
	if resp.Changes == nil {
		resp.Changes = []worker.DefaultChange{}
	}
	if resp.Unsupported == nil {
		resp.Unsupported = []worker.UnsupportedDefaultChange{}
	}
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
