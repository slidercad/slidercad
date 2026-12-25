package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// exitGrace bounds how long a request that failed in transit waits to learn whether the worker
// died, which takes the reaper a moment.
const exitGrace = 2 * time.Second

// getConnection returns the running worker's address and token, and the channel that closes
// when it exits.
func (m *Manager) getConnection() (string, string, <-chan struct{}, error) {
	m.stateMu.RLock()
	base := m.baseURL
	token := m.authToken
	done := m.doneCh
	lastErr := m.lastErr
	m.stateMu.RUnlock()

	if base == "" {
		if lastErr != "" {
			return "", "", nil, errors.New(lastErr)
		}
		return "", "", nil, errors.New("python worker is not running")
	}
	return base, token, done, nil
}

// send makes one request to the worker, with body as JSON when it is not nil. When the request
// fails because the worker died, send returns only once the manager knows it is gone, so the
// caller's next request starts a new worker rather than reaching for the dead one's port.
func (m *Manager) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	base, token, done, err := m.getConnection()
	if err != nil {
		return nil, err
	}

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, base+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}

	resp, err := m.httpClient.Do(req)
	if err != nil && ctx.Err() == nil && done != nil {
		select {
		case <-done:
		case <-time.After(exitGrace):
		}
	}
	return resp, err
}

func (m *Manager) doJSON(ctx context.Context, method, path string, reqBody any, dst any) error {
	var body []byte
	if reqBody != nil {
		b, err := json.Marshal(reqBody)
		if err != nil {
			return err
		}
		body = b
	}

	resp, err := m.send(ctx, method, path, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("worker HTTP %d: %s", resp.StatusCode, string(raw))
	}
	return nil
}

func (m *Manager) Health(ctx context.Context) (*HealthResponse, error) {
	var out HealthResponse
	if err := m.doJSON(ctx, http.MethodGet, "/health", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (m *Manager) Configure(ctx context.Context, libraries []LibrarySpec) (*ModelsResponse, error) {
	if libraries == nil {
		libraries = []LibrarySpec{}
	}
	var out ModelsResponse
	m.schemas.clear()
	err := m.doJSON(ctx, http.MethodPost, "/configure", map[string]any{
		"libraries": libraries,
	}, &out)
	m.schemas.clear()
	if err != nil {
		return nil, err
	}
	m.rememberLibraryInfo(&out)
	return &out, nil
}

func (m *Manager) rememberLibraryInfo(resp *ModelsResponse) {
	if resp == nil || !resp.OK {
		return
	}
	m.libraryInfoMu.Lock()
	m.libraryInfo = resp.Libraries
	m.libraryInfoMu.Unlock()
}

// LibraryInfo returns the latest manifest report for libraryID, from the last
// models response the worker sent. ok is false before the first one.
func (m *Manager) LibraryInfo(libraryID string) (info LibraryInfo, ok bool) {
	m.libraryInfoMu.RLock()
	defer m.libraryInfoMu.RUnlock()
	info, ok = m.libraryInfo[libraryID]
	return info, ok
}

// Reload evicts project modules and clears caches inside the running worker without restarting Python.
func (m *Manager) Reload(ctx context.Context) error {
	var out ModelsResponse
	m.schemas.clear()
	err := m.doJSON(ctx, http.MethodPost, "/reload", map[string]any{}, &out)
	m.schemas.clear()
	if err != nil {
		return err
	}
	if !out.OK {
		return errors.New(out.Error)
	}
	m.rememberLibraryInfo(&out)
	return nil
}

func (m *Manager) ListModels(ctx context.Context) (*ModelsResponse, error) {
	var out ModelsResponse
	if err := m.doJSON(ctx, http.MethodGet, "/models", nil, &out); err != nil {
		return nil, err
	}
	m.rememberLibraryInfo(&out)
	return &out, nil
}

// GetSchema asks the worker for modelID's schema, which waits behind any running build,
// and refreshes the cache that CachedSchema serves. Use it where the schema must be fresh.
func (m *Manager) GetSchema(ctx context.Context, modelID string) (*SchemaResponse, error) {
	gen := m.schemas.generation()
	var out SchemaResponse
	p := "/models/" + url.PathEscape(modelID) + "/schema"
	if err := m.doJSON(ctx, http.MethodGet, p, nil, &out); err != nil {
		return nil, err
	}
	if out.OK {
		stored := out
		m.schemas.put(modelID, &stored, gen)
	}
	return &out, nil
}

// ResolvedPresets is every preset's values, from the worker's preset engine.
type ResolvedPresets struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	// Presets holds a model's values by preset key.
	Presets map[string]map[string]any `json:"presets"`
	// Components holds each component's values by component ID, then preset key, without the
	// pins of the group that holds it.
	Components map[string]map[string]map[string]any `json:"components"`
}

// ResolvePresets asks the worker what every preset in body gives. body carries the model's
// defaults, fields, presets and component bundles; the worker reads no file and takes no lock.
func (m *Manager) ResolvePresets(ctx context.Context, body any) (*ResolvedPresets, error) {
	var out ResolvedPresets
	if err := m.doJSON(ctx, http.MethodPost, "/presets/resolve", body, &out); err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, fmt.Errorf("resolve presets: %s", out.Error)
	}
	return &out, nil
}

// PreparedSave is what saving the current values as a preset stores, before the sparse diff.
type PreparedSave struct {
	OK    bool   `json:"ok"`
	Error string `json:"error"`
	// ComponentPresets holds the component presets worth keeping.
	ComponentPresets map[string]string `json:"component_presets"`
	// Baseline is what the preset's sparse params are measured against.
	Baseline map[string]any `json:"baseline"`
	// Params holds the current values without bind= fields, which a preset never stores.
	Params map[string]any `json:"params"`
}

// ErrInvalidPresetValues is returned when the worker rejects preset values before saving (HTTP 422).
var ErrInvalidPresetValues = errors.New("invalid preset values")

type presetValuesError struct {
	msg string
}

func (e presetValuesError) Error() string {
	if e.msg != "" {
		return e.msg
	}
	return ErrInvalidPresetValues.Error()
}

func (e presetValuesError) Unwrap() error { return ErrInvalidPresetValues }

// PrepareSave asks the worker which component presets and values a new preset keeps.
func (m *Manager) PrepareSave(ctx context.Context, body any) (*PreparedSave, error) {
	status, raw, err := m.postRaw(ctx, "/presets/prepare-save", body)
	if err != nil {
		return nil, err
	}
	var out PreparedSave
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("worker HTTP %d: %s", status, string(raw))
	}
	if status == http.StatusUnprocessableEntity {
		return nil, presetValuesError{msg: out.Error}
	}
	if !out.OK {
		return nil, fmt.Errorf("prepare preset save: %s", out.Error)
	}
	return &out, nil
}

// RenderRaw forwards a render request to the Python worker and returns the raw HTTP status code
// and JSON response body without unmarshaling or re-marshaling large geometry buffers.
func (m *Manager) RenderRaw(ctx context.Context, modelID string, params map[string]any, includePreview bool) (int, []byte, error) {
	if params == nil {
		params = map[string]any{}
	}
	payload := map[string]any{"params": params}
	if !includePreview {
		payload["include_preview"] = false
	}
	return m.postRaw(ctx, "/models/"+url.PathEscape(modelID)+"/render", payload)
}

// DynamicRaw asks the worker to evaluate a model's dynamic limits and returns the raw HTTP status
// code and JSON body. specPresets maps a spec group path to its candidate presets' values.
func (m *Manager) DynamicRaw(ctx context.Context, modelID string, params map[string]any, specPresets map[string]any) (int, []byte, error) {
	if params == nil {
		params = map[string]any{}
	}
	if specPresets == nil {
		specPresets = map[string]any{}
	}
	payload := map[string]any{"params": params, "spec_presets": specPresets}
	return m.postRaw(ctx, "/models/"+url.PathEscape(modelID)+"/dynamic", payload)
}

// postRaw POSTs payload as JSON to the worker and returns its status code and body as they came,
// for routes whose answer the server relays without reading.
func (m *Manager) postRaw(ctx context.Context, path string, payload any) (int, []byte, error) {
	bodyBytes, err := json.Marshal(payload)
	if err != nil {
		return 0, nil, err
	}
	resp, err := m.send(ctx, http.MethodPost, path, bodyBytes)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, raw, nil
}

// ExportName asks the worker what to call an export of modelID with params. stem is empty when the
// worker has no name to give, as for a model that does not load.
func (m *Manager) ExportName(ctx context.Context, modelID string, params map[string]any) (stem, libraryID string, err error) {
	var out ExportNameResponse
	p := "/models/" + url.PathEscape(modelID) + "/export-name"
	if err := m.doJSON(ctx, http.MethodPost, p, map[string]any{"params": params}, &out); err != nil {
		return "", "", err
	}
	if !out.OK {
		return "", "", nil
	}
	return strings.TrimSpace(out.ExportFilename), strings.TrimSpace(out.LibraryID), nil
}

func (m *Manager) UpdateDefaults(ctx context.Context, modelID string, params map[string]any, componentPresets map[string]string, dryRun bool, expectedSHA256 string) (*UpdateDefaultsResponse, error) {
	var out UpdateDefaultsResponse
	p := "/models/" + url.PathEscape(modelID) + "/update-defaults"
	payload := map[string]any{
		"params":          params,
		"dry_run":         dryRun,
		"expected_sha256": expectedSHA256,
	}
	if len(componentPresets) > 0 {
		payload["component_presets"] = componentPresets
	}
	err := m.doJSON(ctx, http.MethodPost, p, payload, &out)
	if !dryRun {
		// The edited defaults are in the schema; do not wait for the file watcher to say so.
		m.schemas.clear()
	}
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func (m *Manager) RenameModel(ctx context.Context, modelID string, name, fileStem *string) (*RenameModelResponse, error) {
	var out RenameModelResponse
	p := "/models/" + url.PathEscape(modelID) + "/rename"
	payload := map[string]any{}
	if name != nil {
		payload["name"] = *name
	}
	if fileStem != nil {
		payload["file_stem"] = *fileStem
	}
	err := m.doJSON(ctx, http.MethodPost, p, payload, &out)
	m.schemas.clear()
	if err != nil {
		return nil, err
	}
	return &out, nil
}

// QualifyImports rewrites the plain imports of pyFile, a model copied out of sourceLibraryID, to that
// library's namespace. moving lists the source library files (slash-separated, relative to it) that
// move along with the model; imports of those stay plain.
func (m *Manager) QualifyImports(ctx context.Context, pyFile, sourceLibraryID string, moving []string) (*QualifyImportsResponse, error) {
	var out QualifyImportsResponse
	err := m.doJSON(ctx, http.MethodPost, "/libraries/qualify-imports", map[string]any{
		"path":              pyFile,
		"source_library_id": sourceLibraryID,
		"moving":            moving,
	}, &out)
	if err != nil {
		return nil, err
	}
	return &out, nil
}

func buildExportPayload(params map[string]any, opts ExportOptions) map[string]any {
	if params == nil {
		params = map[string]any{}
	}
	payload := map[string]any{
		"params": params,
		"format": opts.Format,
	}
	if opts.OutputPath != "" {
		payload["output_path"] = opts.OutputPath
	}
	if q := strings.TrimSpace(opts.Quality); q != "" {
		payload["quality"] = q
	}
	if opts.LinearDeflection != nil {
		payload["linear_deflection"] = *opts.LinearDeflection
	}
	if opts.AngularDeflection != nil {
		payload["angular_deflection"] = *opts.AngularDeflection
	}
	return payload
}

// ExportToPathWithOptions exports a model to disk using configurable tessellation quality options.
func (m *Manager) ExportToPathWithOptions(ctx context.Context, modelID string, params map[string]any, opts ExportOptions) (*ExportResponse, error) {
	var out ExportResponse
	p := "/models/" + url.PathEscape(modelID) + "/export"
	if err := m.doJSON(ctx, http.MethodPost, p, buildExportPayload(params, opts), &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ExportBytesWithOptions exports a model and returns raw bytes using configurable tessellation quality options.
func (m *Manager) ExportBytesWithOptions(ctx context.Context, modelID string, params map[string]any, opts ExportOptions) ([]byte, error) {
	opts.OutputPath = ""
	b, err := json.Marshal(buildExportPayload(params, opts))
	if err != nil {
		return nil, err
	}
	resp, err := m.send(ctx, http.MethodPost, "/models/"+url.PathEscape(modelID)+"/export", b)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	raw, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, err
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("export failed (HTTP %d): %s", resp.StatusCode, string(raw))
	}
	return raw, nil
}
