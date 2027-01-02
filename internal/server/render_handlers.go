package server

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/openmodel"
	"github.com/slidercad/slidercad/internal/worker"
)

// maxExportStem bounds an export's file name, in bytes and without its extension.
const maxExportStem = 120

// sanitizeExportStem turns what a user or a model calls an export into a file name every system
// takes, without its folder or extension; fallback when nothing is left of it.
func sanitizeExportStem(raw, fallback string) string {
	name := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	name = strings.TrimSpace(name[strings.LastIndex(name, "/")+1:])
	lower := strings.ToLower(name)
	for _, format := range exportFormats {
		if strings.HasSuffix(lower, "."+format) {
			name = strings.TrimSpace(name[:len(name)-len(format)-1])
			break
		}
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
			return r
		}
		return '_'
	}, name)
	stem := clampExportStem(strings.Trim(name, "._- "))
	if stem == "" {
		return fallback
	}
	if isWindowsReservedDeviceName(stem) {
		stem = clampExportStem("export_" + stem)
	}
	return stem
}

func clampExportStem(stem string) string {
	if len(stem) <= maxExportStem {
		return stem
	}
	return strings.TrimRight(stem[:maxExportStem], "._- ")
}

// exportFormats are the formats a model exports to, by file extension.
var exportFormats = []string{"step", "stp", "stl", "3mf"}

func isExportFormat(format string) bool {
	return slices.Contains(exportFormats, format)
}

// normalizeExportQuality tidies a quality's name, blank being standard. ok is false when there is
// no such quality.
func normalizeExportQuality(raw config.ExportQuality) (quality config.ExportQuality, ok bool) {
	quality = config.ExportQuality(strings.ToLower(strings.TrimSpace(string(raw))))
	if quality == "" {
		quality = config.QualityStandard
	}
	known := []config.ExportQuality{config.QualityDraft, config.QualityStandard, config.QualityFine, config.QualityCustom}
	return quality, slices.Contains(known, quality)
}

func validateExportQuality(raw config.ExportQuality, lin, ang *float64) (config.ExportQuality, error) {
	quality, ok := normalizeExportQuality(raw)
	if !ok {
		return "", fmt.Errorf("unsupported export quality %q", raw)
	}
	if quality != config.QualityCustom {
		return quality, nil
	}
	if lin == nil || ang == nil {
		return "", fmt.Errorf("custom export quality requires linear_deflection and angular_deflection")
	}
	if math.IsNaN(*lin) || math.IsInf(*lin, 0) || math.IsNaN(*ang) || math.IsInf(*ang, 0) {
		return "", fmt.Errorf("custom export deflection values must be finite")
	}
	if *lin < 1e-5 || *lin > 10.0 || *ang < 1e-3 || *ang > 3.15 {
		return "", fmt.Errorf("custom export deflection values out of allowed range")
	}
	return quality, nil
}

// buildIDPattern is what the page's own name for a build looks like. No other build has it, in any window.
var buildIDPattern = regexp.MustCompile(`^[0-9A-Za-z-]{1,64}$`)

// checkBuildID writes an error and reports false for an ID that the page would not make. It may leave one out.
func checkBuildID(w http.ResponseWriter, buildID string) bool {
	if buildID != "" && !buildIDPattern.MatchString(buildID) {
		writeError(w, http.StatusBadRequest, "invalid_build_id", "Invalid build ID")
		return false
	}
	return true
}

// buildOutputResponse is what a build has printed so far.
//
//ts:export
type buildOutputResponse struct {
	OK     bool   `json:"ok"`
	Output string `json:"output"`
}

// handleBuildOutput answers with what a build that is still going on has printed. It waits for nothing.
func (s *Server) handleBuildOutput(w http.ResponseWriter, r *http.Request) {
	buildID := r.PathValue("id")
	if checkBuildID(w, buildID) {
		writeJSON(w, http.StatusOK, buildOutputResponse{OK: true, Output: s.worker.BuildOutput(buildID)})
	}
}

// cancelRenderRequest is the body of a cancelled build: which one it is, for what it printed.
//
//ts:export
type cancelRenderRequest struct {
	BuildID string `json:"build_id,omitempty"`
}

// cancelRenderResponse says whether there was anything to stop, and what the build had printed until then.
//
//ts:export
type cancelRenderResponse struct {
	OK        bool   `json:"ok"`
	Cancelled bool   `json:"cancelled"`
	Output    string `json:"output"`
}

// handleCancelRender stops whatever the worker is doing. It fails when no worker starts in place of the
// stopped one, and has what the build printed then too.
func (s *Server) handleCancelRender(w http.ResponseWriter, r *http.Request) {
	var req cancelRenderRequest
	if !decodeJSON(w, r, &req, true) || !checkBuildID(w, req.BuildID) {
		return
	}
	if err := s.worker.CancelAndRestart(r.Context()); err != nil {
		if err.Error() == "python interpreter not configured" {
			writeJSON(w, http.StatusOK, cancelRenderResponse{OK: true})
			return
		}
		detail := worker.ErrorDetail{Output: s.worker.BuildOutput(req.BuildID)}
		writeWorkerError(w, http.StatusBadGateway, "worker_cancel_failed", err.Error(), detail)
		return
	}
	writeJSON(w, http.StatusOK, cancelRenderResponse{
		OK: true, Cancelled: true, Output: s.worker.BuildOutput(req.BuildID),
	})
}

// renderRequest is the body of a render: the current values.
//
//ts:export
type renderRequest struct {
	Params map[string]any `json:"params"`
	// IncludePreview also builds the model's reference geometry; left out, it does.
	IncludePreview bool `json:"include_preview,omitempty"`
	// Layout is the key of the export layout to draw; left out, the assembled parts are.
	Layout string `json:"layout,omitempty"`
	// DeferReference asks for the parts first when the reference geometry is slow to build. The answer
	// then says reference_pending, and the same request without this gets the rest.
	DeferReference bool `json:"defer_reference,omitempty"`
	// KnownMeshes are the keys of the meshes the page has already, which the answer leaves out.
	KnownMeshes []string `json:"known_meshes,omitempty"`
	// FromScratch reads the model's code again and uses nothing that was made before.
	FromScratch bool `json:"from_scratch,omitempty"`
	// BuildID is what the page asks for the output of this build by. Both requests of a build have the same.
	BuildID string `json:"build_id,omitempty"`
}

// dynamicRequest is the body of an evaluation of a model's dynamic limits.
//
//ts:export
type dynamicRequest struct {
	Params map[string]any `json:"params"`
	// SpecPresets holds, by spec group path, the values of each preset to test for compatibility.
	SpecPresets map[string]any `json:"spec_presets"`
}

// inspectRequest is the body of POST /api/models/{id}/inspect: the selected face or edge on a rendered model.
//
//ts:export InspectRequest
type inspectRequest struct {
	Params map[string]any `json:"params"`
	// Layout is the key of the export layout on screen; left out, the assembled parts are inspected.
	Layout string `json:"layout,omitempty"`
	// PartID is the viewer path of the part that holds the selected face or edge.
	PartID string                 `json:"part_id"`
	Kind   openmodel.SelectedKind `json:"kind"`
	Index  int                    `json:"index"`
}

func (s *Server) handleRenderModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	req := renderRequest{IncludePreview: true}
	if !decodeJSON(w, r, &req, true) || !checkBuildID(w, req.BuildID) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}

	if !s.requireWorker(w) {
		return
	}

	statusCode, raw, err := s.worker.RenderRaw(r.Context(), modelID, req.Params, worker.RenderOptions{
		IncludePreview: req.IncludePreview,
		Layout:         req.Layout,
		DeferReference: req.DeferReference,
		KnownMeshes:    req.KnownMeshes,
		FromScratch:    req.FromScratch,
		BuildID:        req.BuildID,
	})
	if err != nil && r.Context().Err() == nil {
		// The worker crashed, or another window stopped it: what the model printed last may say where.
		detail := worker.ErrorDetail{Output: s.worker.BuildOutput(req.BuildID)}
		writeWorkerError(w, http.StatusBadGateway, "worker_error", err.Error(), detail)
		return
	}
	relayWorkerAnswer(w, r, statusCode, raw, err, "model_build_error", "render")
}

// handleCloseModel frees the memory that a model the page no longer shows takes up in the worker.
func (s *Server) handleCloseModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	if err := s.worker.CloseModel(r.Context(), modelID); err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, okResponse{OK: true})
}

// handleDynamicModel relays the evaluation of a model's dynamic limits: the bounds, visibility and
// spec-preset compatibility its functions give for the current values.
func (s *Server) handleDynamicModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req dynamicRequest
	if !decodeJSON(w, r, &req, true) {
		return
	}
	if !s.requireWorker(w) {
		return
	}

	statusCode, raw, err := s.worker.DynamicRaw(r.Context(), modelID, req.Params, req.SpecPresets)
	relayWorkerAnswer(w, r, statusCode, raw, err, "model_error", "dynamic evaluation")
}

// handleInspectModel relays exact B-Rep face/edge inspection to the Python worker.
func (s *Server) handleInspectModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req inspectRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}
	if !s.requireWorker(w) {
		return
	}

	statusCode, raw, err := s.worker.InspectRaw(r.Context(), modelID, req.Params, worker.InspectOptions{
		Layout: req.Layout,
		PartID: req.PartID,
		Kind:   string(req.Kind),
		Index:  req.Index,
	})
	relayWorkerAnswer(w, r, statusCode, raw, err, "model_error", "inspect")
}

// relayWorkerAnswer passes a worker's 200 answer through unread and turns any other into the
// server's error shape. A failure of the model itself (422, or 500 from an exception in its code)
// becomes a 422 with modelErrorCode; what names the request in a message the worker left empty.
func relayWorkerAnswer(w http.ResponseWriter, r *http.Request, statusCode int, raw []byte, err error, modelErrorCode, what string) {
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if statusCode == http.StatusOK {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
		return
	}

	var errPayload struct {
		Error string `json:"error"`
		Code  string `json:"code"`
		worker.ErrorDetail
	}
	_ = json.Unmarshal(raw, &errPayload)
	msg := errPayload.Error
	if msg == "" {
		msg = fmt.Sprintf("worker %s failed (HTTP %d)", what, statusCode)
	}
	switch statusCode {
	case http.StatusNotFound:
		writeWorkerError(w, http.StatusNotFound, "model_not_found", msg, errPayload.ErrorDetail)
	case http.StatusBadRequest:
		writeWorkerError(w, http.StatusBadRequest, "bad_request", msg, errPayload.ErrorDetail)
	case http.StatusConflict:
		writeWorkerError(w, http.StatusConflict, errPayload.Code, msg, errPayload.ErrorDetail)
	case http.StatusUnprocessableEntity, http.StatusInternalServerError:
		writeWorkerError(w, http.StatusUnprocessableEntity, modelErrorCode, msg, errPayload.ErrorDetail)
	default:
		writeWorkerError(w, http.StatusBadGateway, "worker_error", msg, errPayload.ErrorDetail)
	}
}

// exportRequest is the body of an export.
//
//ts:export
type exportRequest struct {
	Params  map[string]any       `json:"params"`
	Format  string               `json:"format"`
	Quality config.ExportQuality `json:"quality,omitempty"`
	// For the custom quality only, as is AngularDeflection.
	LinearDeflection  *float64 `json:"linear_deflection,omitempty"`
	AngularDeflection *float64 `json:"angular_deflection,omitempty"`
	Filename          string   `json:"filename,omitempty"`
	// Layout is the key of the export layout to export; left out, the assembled parts are.
	Layout string `json:"layout,omitempty"`
	// Parts are the names of the parts to export; left out, all of them are.
	Parts []string `json:"parts,omitempty"`
	// SeparateFiles gives each part a file of its own: in a folder the user picks in the desktop app,
	// or in a zip.
	SeparateFiles bool `json:"separate_files,omitempty"`
	// Direct writes a single temporary file in SliderCAD's pruned slicer cache folder without asking
	// where, in the desktop app only.
	Direct bool `json:"direct,omitempty"`
}

// exportResponse answers an export in the desktop app, which the user may cancel in the dialog; only
// ok and cancelled are then there. A single file has its path and size, and one file per part the
// folder they went in and each file.
//
//ts:export
type exportResponse struct {
	OK        bool    `json:"ok"`
	Cancelled bool    `json:"cancelled"`
	Path      *string `json:"path,omitempty"`
	Size      *int64  `json:"size,omitempty"`

	OutputDir *string               `json:"output_dir,omitempty"`
	Files     []worker.ExportedFile `json:"files,omitempty"`
	// ViewOutdated says that the page shows other geometry for these values than what was exported, and has to
	// ask for it again.
	ViewOutdated bool `json:"view_outdated,omitempty"`
}

// options validates what the export is asked to be. A blank quality takes defaultQuality.
func (req exportRequest) options(defaultQuality config.ExportQuality) (worker.ExportOptions, error) {
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format == "" {
		format = "step"
	}
	if !isExportFormat(format) {
		return worker.ExportOptions{}, refuse(http.StatusBadRequest, "invalid_export_format", "Unsupported export format: %s", req.Format)
	}
	if strings.TrimSpace(string(req.Quality)) == "" {
		req.Quality = defaultQuality
	}
	quality, err := validateExportQuality(req.Quality, req.LinearDeflection, req.AngularDeflection)
	if err != nil {
		return worker.ExportOptions{}, refuse(http.StatusBadRequest, "invalid_export_quality", "%v", err)
	}
	isBlank := func(part string) bool { return strings.TrimSpace(part) == "" }
	if req.Parts != nil && (len(req.Parts) == 0 || slices.ContainsFunc(req.Parts, isBlank)) {
		return worker.ExportOptions{}, refuse(http.StatusBadRequest, "invalid_export_parts", "Choose at least one part to export, by name")
	}
	return worker.ExportOptions{
		Format:            format,
		Quality:           string(quality),
		LinearDeflection:  req.LinearDeflection,
		AngularDeflection: req.AngularDeflection,
		Layout:            req.Layout,
		Parts:             req.Parts,
		SeparateFiles:     req.SeparateFiles,
	}, nil
}

// handleExportModel exports a model to a file or folder the user picks in the desktop app, directly to
// the export folder when asked to, or as a browser download in a server build.
func (s *Server) handleExportModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req exportRequest
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.Direct && !s.requireDesktop(w, msgDesktopActionsUnavailable) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}
	opts, err := req.options(s.cfgStore.Get().ExportQuality)
	if err != nil {
		writeFailure(w, err, "invalid_export")
		return
	}
	if req.Direct && opts.SeparateFiles {
		writeError(w, http.StatusBadRequest, "invalid_export", "Open in Slicer writes a single file; choose One file")
		return
	}
	if !s.requireWorker(w) {
		return
	}
	stem := s.exportStem(r.Context(), modelID, req)
	if opts.SeparateFiles {
		opts.StemOverride = stem
	}
	switch {
	case !s.hasDesktop():
		s.exportDownload(w, r, modelID, req.Params, opts, stem)
	case req.Direct:
		s.exportDirect(w, r, modelID, req.Params, opts, stem+"."+opts.Format)
	case opts.SeparateFiles:
		s.exportToFolder(w, r, modelID, req.Params, opts)
	default:
		s.exportToFile(w, r, modelID, req.Params, opts, stem+"."+opts.Format)
	}
}

// exportStem names an export: as the user typed it, or as the model's export_filename gives it, or
// else after the model.
func (s *Server) exportStem(ctx context.Context, modelID string, req exportRequest) string {
	stem := req.Filename
	if strings.TrimSpace(stem) == "" {
		if name, _, err := s.worker.ExportName(ctx, modelID, req.Params, req.Layout); err == nil {
			stem = name
		}
	}
	return sanitizeExportStem(stem, sanitizeExportStem(modelID, "model"))
}

// writeExportError answers for an export the worker did not make.
func writeExportError(w http.ResponseWriter, err error) {
	var failure *worker.ExportError
	if !errors.As(err, &failure) {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	status, code := http.StatusUnprocessableEntity, "export_failed"
	switch {
	case failure.Status == http.StatusNotFound, isUnknownModel(failure.Message):
		status, code = http.StatusNotFound, "model_not_found"
	case failure.Status == http.StatusBadRequest:
		status, code = http.StatusBadRequest, "bad_request"
	}
	writeWorkerError(w, status, code, failure.Message, failure.ErrorDetail)
}

// exportDownload sends an export to the browser as a file called stem: a zip when each part gets its own.
func (s *Server) exportDownload(w http.ResponseWriter, r *http.Request, modelID string, params map[string]any, opts worker.ExportOptions, stem string) {
	raw, viewOutdated, err := s.worker.ExportBytes(r.Context(), modelID, params, opts)
	if err != nil {
		writeExportError(w, err)
		return
	}
	contentType, filename := "application/octet-stream", stem+"."+opts.Format
	if opts.SeparateFiles {
		contentType, filename = "application/zip", stem+".zip"
	}
	w.Header().Set("Content-Type", contentType)
	if viewOutdated {
		w.Header().Set(worker.ViewOutdatedHeader, "1")
	}
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	_, _ = w.Write(raw)
}

// ensureExportDir returns the configured export folder, made if it is not there yet.
func (s *Server) ensureExportDir() string {
	exportDir := s.cfgStore.Get().ExportDir
	if exportDir != "" {
		_ = os.MkdirAll(exportDir, 0o755)
	}
	return exportDir
}

const (
	slicerCacheMaxAge   = 24 * time.Hour
	slicerCacheMaxFiles = 10
)

// pruneSlicerCache removes expired or excess regular files from the slicer cache directory,
// leaving room for the file about to be written (keepName) so the folder stays small.
func pruneSlicerCache(dir, keepName string, now time.Time) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type cachedFile struct {
		name    string
		modTime time.Time
	}
	var kept []cachedFile
	for _, entry := range entries {
		name := entry.Name()
		if name == keepName || entry.IsDir() || entry.Type()&os.ModeSymlink != 0 {
			continue
		}
		info, err := entry.Info()
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		if now.Sub(info.ModTime()) > slicerCacheMaxAge {
			_ = os.Remove(filepath.Join(dir, name))
			continue
		}
		kept = append(kept, cachedFile{name: name, modTime: info.ModTime()})
	}
	maxOthers := slicerCacheMaxFiles - 1
	if len(kept) <= maxOthers {
		return
	}
	slices.SortFunc(kept, func(a, b cachedFile) int {
		if a.modTime.After(b.modTime) {
			return -1
		}
		if a.modTime.Before(b.modTime) {
			return 1
		}
		return strings.Compare(a.name, b.name)
	})
	for _, stale := range kept[maxOthers:] {
		_ = os.Remove(filepath.Join(dir, stale.name))
	}
}

// exportDirect writes a disposable export into SliderCAD's pruned slicer cache folder without asking.
func (s *Server) exportDirect(w http.ResponseWriter, r *http.Request, modelID string, params map[string]any, opts worker.ExportOptions, filename string) {
	slicerDir, err := config.SlicerCacheDir()
	if err != nil || slicerDir == "" {
		writeError(w, http.StatusInternalServerError, "invalid_export", "Could not determine slicer cache directory")
		return
	}
	if err := os.MkdirAll(slicerDir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "invalid_export", fmt.Sprintf("Could not create slicer cache directory: %v", err))
		return
	}
	pruneSlicerCache(slicerDir, filename, time.Now())
	opts.OutputPath = filepath.Join(slicerDir, filename)
	resp, err := s.worker.ExportToPath(r.Context(), modelID, params, opts)
	if err != nil {
		writeExportError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, exportedFile(resp))
}

func (s *Server) exportToFile(w http.ResponseWriter, r *http.Request, modelID string, params map[string]any, opts worker.ExportOptions, filename string) {
	format := strings.ToUpper(opts.Format)
	outPath, err := s.dialogs.SaveFile("Export "+format, s.ensureExportDir(), filename, format+" Files", "*."+opts.Format)
	opts.OutputPath = outPath
	resp, ok := s.exportToChosen(w, r, modelID, params, opts, outPath, err)
	if ok {
		writeJSON(w, http.StatusOK, exportedFile(resp))
	}
}

// exportedFile answers for an export that is a single file.
func exportedFile(resp *worker.ExportResponse) exportResponse {
	return exportResponse{OK: true, Path: &resp.Path, Size: &resp.Size, ViewOutdated: resp.ViewOutdated}
}

// exportToFolder gives each part a file of its own, in a folder the user picks.
func (s *Server) exportToFolder(w http.ResponseWriter, r *http.Request, modelID string, params map[string]any, opts worker.ExportOptions) {
	outDir, err := s.dialogs.ChooseDirectory("Export "+strings.ToUpper(opts.Format), s.ensureExportDir())
	opts.OutputDir = outDir
	resp, ok := s.exportToChosen(w, r, modelID, params, opts, outDir, err)
	if ok {
		writeJSON(w, http.StatusOK, exportResponse{
			OK: true, OutputDir: &resp.OutputDir, Files: resp.Files, ViewOutdated: resp.ViewOutdated,
		})
	}
}

// exportToChosen exports to what a dialog answered with, chosen or dialogErr. When the user cancelled
// or something failed, it writes the answer itself and reports false.
func (s *Server) exportToChosen(
	w http.ResponseWriter,
	r *http.Request,
	modelID string,
	params map[string]any,
	opts worker.ExportOptions,
	chosen string,
	dialogErr error,
) (*worker.ExportResponse, bool) {
	if dialogErr != nil {
		writeError(w, http.StatusInternalServerError, "dialog_error", dialogErr.Error())
		return nil, false
	}
	if chosen == "" {
		writeJSON(w, http.StatusOK, exportResponse{OK: true, Cancelled: true})
		return nil, false
	}
	resp, err := s.worker.ExportToPath(r.Context(), modelID, params, opts)
	var refused *worker.ExportError
	if errors.As(err, &refused) && len(refused.Existing) > 0 {
		// The save dialog asks this itself, but one that picks a folder cannot know what goes in it.
		if !s.dialogs.Confirm("Replace Files?", replaceQuestion(refused.Existing, chosen), "Replace") {
			writeJSON(w, http.StatusOK, exportResponse{OK: true, Cancelled: true})
			return nil, false
		}
		opts.ReplaceExisting = true
		resp, err = s.worker.ExportToPath(r.Context(), modelID, params, opts)
	}
	if err != nil {
		writeExportError(w, err)
		return nil, false
	}
	return resp, true
}

// replaceQuestion asks whether an export may replace files, which are in folder. It names the first few.
func replaceQuestion(files []string, folder string) string {
	const most = 5
	named := strings.Join(files[:min(len(files), most)], "\n")
	if more := len(files) - most; more > 0 {
		named += fmt.Sprintf("\nand %d more", more)
	}
	are := "These files are"
	if len(files) == 1 {
		are = "This file is"
	}
	return fmt.Sprintf("%s already in %s:\n\n%s", are, filepath.Base(folder), named)
}
