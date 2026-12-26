package server

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"mime"
	"net/http"
	"os"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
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

// cancelResponse says whether there was anything to stop.
type cancelResponse struct {
	OK        bool `json:"ok"`
	Cancelled bool `json:"cancelled"`
}

func (s *Server) handleCancelRender(w http.ResponseWriter, r *http.Request) {
	if err := s.worker.CancelAndRestart(r.Context()); err != nil {
		if err.Error() == "python interpreter not configured" {
			writeJSON(w, http.StatusOK, cancelResponse{OK: true})
			return
		}
		writeError(w, http.StatusBadGateway, "worker_cancel_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, cancelResponse{OK: true, Cancelled: true})
}

// renderRequest is the body of a render: the current values.
//
//ts:export
type renderRequest struct {
	Params map[string]any `json:"params"`
	// IncludePreview also builds the model's reference geometry; left out, it does.
	IncludePreview bool `json:"include_preview,omitempty"`
}

// dynamicRequest is the body of an evaluation of a model's dynamic limits.
//
//ts:export
type dynamicRequest struct {
	Params map[string]any `json:"params"`
	// SpecPresets holds, by spec group path, the values of each preset to test for compatibility.
	SpecPresets map[string]any `json:"spec_presets"`
}

func (s *Server) handleRenderModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	req := renderRequest{IncludePreview: true}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}

	if !s.requireWorker(w, r) {
		return
	}

	statusCode, raw, err := s.worker.RenderRaw(r.Context(), modelID, req.Params, req.IncludePreview)
	relayWorkerAnswer(w, r, statusCode, raw, err, "model_build_error", "render")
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
	if !s.requireWorker(w, r) {
		return
	}

	statusCode, raw, err := s.worker.DynamicRaw(r.Context(), modelID, req.Params, req.SpecPresets)
	relayWorkerAnswer(w, r, statusCode, raw, err, "model_error", "dynamic evaluation")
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
	// LinearDeflection and AngularDeflection are for the custom quality only.
	LinearDeflection  *float64 `json:"linear_deflection,omitempty"`
	AngularDeflection *float64 `json:"angular_deflection,omitempty"`
	Filename          string   `json:"filename,omitempty"`
}

// exportResponse answers an export to a file in the desktop app, which the user may cancel in the
// save dialog; path and size are then absent.
//
//ts:export
type exportResponse struct {
	OK        bool    `json:"ok"`
	Cancelled bool    `json:"cancelled"`
	Path      *string `json:"path,omitempty"`
	Size      *int64  `json:"size,omitempty"`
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
	return worker.ExportOptions{
		Format:            format,
		Quality:           string(quality),
		LinearDeflection:  req.LinearDeflection,
		AngularDeflection: req.AngularDeflection,
	}, nil
}

// handleExportModel exports a model to a file the user picks in the desktop app, or as a browser
// download in a server build.
func (s *Server) handleExportModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req exportRequest
	if !decodeJSON(w, r, &req, false) {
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
	if !s.requireWorker(w, r) {
		return
	}
	filename := s.exportStem(r.Context(), modelID, req) + "." + opts.Format
	if s.hasDesktop() {
		s.exportToFile(w, r, modelID, req.Params, opts, filename)
	} else {
		s.exportDownload(w, r, modelID, req.Params, opts, filename)
	}
}

// exportStem names an export: as the user typed it, or as the model's export_filename gives it, or
// else after the model.
func (s *Server) exportStem(ctx context.Context, modelID string, req exportRequest) string {
	stem := req.Filename
	if strings.TrimSpace(stem) == "" {
		if name, _, err := s.worker.ExportName(ctx, modelID, req.Params); err == nil {
			stem = name
		}
	}
	return sanitizeExportStem(stem, sanitizeExportStem(modelID, "model"))
}

func (s *Server) exportDownload(w http.ResponseWriter, r *http.Request, modelID string, params map[string]any, opts worker.ExportOptions, filename string) {
	raw, err := s.worker.ExportBytes(r.Context(), modelID, params, opts)
	if err != nil {
		msg := err.Error()
		switch {
		case strings.Contains(msg, "export failed (HTTP 404)"), strings.Contains(msg, "Unknown model:"):
			writeError(w, http.StatusNotFound, "model_not_found", msg)
		case strings.Contains(msg, "export failed (HTTP 400)"):
			writeError(w, http.StatusBadRequest, "bad_request", msg)
		case strings.Contains(msg, "export failed (HTTP "):
			writeError(w, http.StatusUnprocessableEntity, "export_failed", msg)
		default:
			writeError(w, http.StatusBadGateway, "worker_error", msg)
		}
		return
	}
	w.Header().Set("Content-Type", "application/octet-stream")
	w.Header().Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": filename}))
	_, _ = w.Write(raw)
}

func (s *Server) exportToFile(w http.ResponseWriter, r *http.Request, modelID string, params map[string]any, opts worker.ExportOptions, filename string) {
	exportDir := s.cfgStore.Get().ExportDir
	if exportDir != "" {
		_ = os.MkdirAll(exportDir, 0o755)
	}
	format := strings.ToUpper(opts.Format)
	outPath, err := s.dialogs.SaveFile("Export "+format, exportDir, filename, format+" Files", "*."+opts.Format)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	if outPath == "" {
		writeJSON(w, http.StatusOK, exportResponse{OK: true, Cancelled: true})
		return
	}

	opts.OutputPath = outPath
	resp, err := s.worker.ExportToPath(r.Context(), modelID, params, opts)
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if !resp.OK {
		if isUnknownModel(resp.Error) {
			writeWorkerError(w, http.StatusNotFound, "model_not_found", resp.Error, resp.ErrorDetail)
			return
		}
		writeWorkerError(w, http.StatusUnprocessableEntity, "export_failed", resp.Error, resp.ErrorDetail)
		return
	}
	writeJSON(w, http.StatusOK, exportResponse{OK: true, Path: &resp.Path, Size: &resp.Size})
}
