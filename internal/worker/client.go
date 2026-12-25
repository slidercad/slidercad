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

// runningProcess returns the worker to send requests to, or why there is none.
func (m *Manager) runningProcess() (*process, error) {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	switch {
	case m.running != nil:
		return m.running, nil
	case m.lastErr != "":
		return nil, errors.New(m.lastErr)
	default:
		return nil, errors.New("python worker is not running")
	}
}

// send makes one request to the worker, with body as JSON when it is not nil. When the request
// fails because the worker died, send returns only once the manager knows it is gone, so the
// caller's next request starts a new worker rather than reaching for the dead one's port.
func (m *Manager) send(ctx context.Context, method, path string, body []byte) (*http.Response, error) {
	proc, err := m.runningProcess()
	if err != nil {
		return nil, err
	}

	var reader io.Reader
	if body != nil {
		reader = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, proc.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Authorization", "Bearer "+proc.token)

	resp, err := m.httpClient.Do(req)
	if err != nil && ctx.Err() == nil {
		select {
		case <-proc.done:
		case <-time.After(exitGrace):
		}
	}
	return resp, err
}

// request makes one request, with payload as JSON when it is not nil, and returns the worker's status
// code and body as they came.
func (m *Manager) request(ctx context.Context, method, path string, payload any) (status int, raw []byte, err error) {
	var body []byte
	if payload != nil {
		if body, err = json.Marshal(payload); err != nil {
			return 0, nil, err
		}
	}
	resp, err := m.send(ctx, method, path, body)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()

	raw, err = io.ReadAll(resp.Body)
	return resp.StatusCode, raw, err
}

// fetch makes one request and reads the worker's answer, whatever its status, as a T.
func fetch[T any](ctx context.Context, m *Manager, method, path string, payload any) (*T, error) {
	status, raw, err := m.request(ctx, method, path, payload)
	if err != nil {
		return nil, err
	}
	out := new(T)
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("worker HTTP %d: %s", status, raw)
	}
	return out, nil
}

func modelRoute(modelID, action string) string {
	return "/models/" + url.PathEscape(modelID) + "/" + action
}

// orEmpty makes missing params an empty JSON object rather than null.
func orEmpty(params map[string]any) map[string]any {
	if params == nil {
		return map[string]any{}
	}
	return params
}

func (m *Manager) Health(ctx context.Context) (*HealthResponse, error) {
	return fetch[HealthResponse](ctx, m, http.MethodGet, "/health", nil)
}

func (m *Manager) Configure(ctx context.Context, libraries []LibrarySpec) (*ModelsResponse, error) {
	if libraries == nil {
		libraries = []LibrarySpec{}
	}
	m.schemas.clear()
	out, err := fetch[ModelsResponse](ctx, m, http.MethodPost, "/configure", map[string]any{"libraries": libraries})
	m.schemas.clear()
	if err != nil {
		return nil, err
	}
	m.rememberLibraryInfo(out)
	return out, nil
}

func (m *Manager) rememberLibraryInfo(resp *ModelsResponse) {
	if !resp.OK {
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
	m.schemas.clear()
	out, err := fetch[ModelsResponse](ctx, m, http.MethodPost, "/reload", map[string]any{})
	m.schemas.clear()
	if err != nil {
		return err
	}
	if !out.OK {
		return errors.New(out.Error)
	}
	m.rememberLibraryInfo(out)
	return nil
}

func (m *Manager) ListModels(ctx context.Context) (*ModelsResponse, error) {
	out, err := fetch[ModelsResponse](ctx, m, http.MethodGet, "/models", nil)
	if err != nil {
		return nil, err
	}
	m.rememberLibraryInfo(out)
	return out, nil
}

// GetSchema asks the worker for modelID's schema, which waits behind any running build,
// and refreshes the cache that CachedSchema serves. Use it where the schema must be fresh.
func (m *Manager) GetSchema(ctx context.Context, modelID string) (*SchemaResponse, error) {
	gen := m.schemas.generation()
	out, err := fetch[SchemaResponse](ctx, m, http.MethodGet, modelRoute(modelID, "schema"), nil)
	if err != nil {
		return nil, err
	}
	if out.OK {
		stored := *out
		m.schemas.put(modelID, &stored, gen)
	}
	return out, nil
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
	out, err := fetch[ResolvedPresets](ctx, m, http.MethodPost, "/presets/resolve", body)
	if err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, fmt.Errorf("resolve presets: %s", out.Error)
	}
	return out, nil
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
	status, raw, err := m.request(ctx, http.MethodPost, "/presets/prepare-save", body)
	if err != nil {
		return nil, err
	}
	var out PreparedSave
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("worker HTTP %d: %s", status, raw)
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
	payload := map[string]any{"params": orEmpty(params)}
	if !includePreview {
		payload["include_preview"] = false
	}
	return m.request(ctx, http.MethodPost, modelRoute(modelID, "render"), payload)
}

// DynamicRaw asks the worker to evaluate a model's dynamic limits and returns the raw HTTP status
// code and JSON body. specPresets maps a spec group path to its candidate presets' values.
func (m *Manager) DynamicRaw(ctx context.Context, modelID string, params map[string]any, specPresets map[string]any) (int, []byte, error) {
	payload := map[string]any{"params": orEmpty(params), "spec_presets": orEmpty(specPresets)}
	return m.request(ctx, http.MethodPost, modelRoute(modelID, "dynamic"), payload)
}

// ExportName asks the worker what to call an export of modelID with params. stem is empty when the
// worker has no name to give, as for a model that does not load.
func (m *Manager) ExportName(ctx context.Context, modelID string, params map[string]any) (stem, libraryID string, err error) {
	out, err := fetch[ExportNameResponse](ctx, m, http.MethodPost, modelRoute(modelID, "export-name"), map[string]any{"params": params})
	if err != nil {
		return "", "", err
	}
	if !out.OK {
		return "", "", nil
	}
	return strings.TrimSpace(out.ExportFilename), strings.TrimSpace(out.LibraryID), nil
}

func (m *Manager) UpdateDefaults(ctx context.Context, modelID string, params map[string]any, componentPresets map[string]string, dryRun bool, expectedSHA256 string) (*UpdateDefaultsResponse, error) {
	payload := map[string]any{
		"params":          params,
		"dry_run":         dryRun,
		"expected_sha256": expectedSHA256,
	}
	if len(componentPresets) > 0 {
		payload["component_presets"] = componentPresets
	}
	out, err := fetch[UpdateDefaultsResponse](ctx, m, http.MethodPost, modelRoute(modelID, "update-defaults"), payload)
	if !dryRun {
		// The edited defaults are in the schema; do not wait for the file watcher to say so.
		m.schemas.clear()
	}
	return out, err
}

func (m *Manager) RenameModel(ctx context.Context, modelID string, name, fileStem *string) (*RenameModelResponse, error) {
	payload := map[string]any{}
	if name != nil {
		payload["name"] = *name
	}
	if fileStem != nil {
		payload["file_stem"] = *fileStem
	}
	out, err := fetch[RenameModelResponse](ctx, m, http.MethodPost, modelRoute(modelID, "rename"), payload)
	m.schemas.clear()
	return out, err
}

// QualifyImports rewrites the plain imports of pyFile, a model copied out of sourceLibraryID, to that
// library's namespace. moving lists the source library files (slash-separated, relative to it) that
// move along with the model; imports of those stay plain.
func (m *Manager) QualifyImports(ctx context.Context, pyFile, sourceLibraryID string, moving []string) (*QualifyImportsResponse, error) {
	return fetch[QualifyImportsResponse](ctx, m, http.MethodPost, "/libraries/qualify-imports", map[string]any{
		"path":              pyFile,
		"source_library_id": sourceLibraryID,
		"moving":            moving,
	})
}

func buildExportPayload(params map[string]any, opts ExportOptions) map[string]any {
	payload := map[string]any{
		"params": orEmpty(params),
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

// ExportToPath exports a model to opts.OutputPath.
func (m *Manager) ExportToPath(ctx context.Context, modelID string, params map[string]any, opts ExportOptions) (*ExportResponse, error) {
	return fetch[ExportResponse](ctx, m, http.MethodPost, modelRoute(modelID, "export"), buildExportPayload(params, opts))
}

// ExportBytes exports a model and returns the file's contents.
func (m *Manager) ExportBytes(ctx context.Context, modelID string, params map[string]any, opts ExportOptions) ([]byte, error) {
	opts.OutputPath = ""
	status, raw, err := m.request(ctx, http.MethodPost, modelRoute(modelID, "export"), buildExportPayload(params, opts))
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		return nil, fmt.Errorf("export failed (HTTP %d): %s", status, raw)
	}
	return raw, nil
}
