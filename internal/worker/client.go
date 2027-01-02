package worker

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/presets"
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
	status, _, raw, err = m.requestWithHeader(ctx, method, path, payload)
	return status, raw, err
}

// requestWithHeader is request, with the header of the answer too.
func (m *Manager) requestWithHeader(
	ctx context.Context, method, path string, payload any,
) (status int, header http.Header, raw []byte, err error) {
	var body []byte
	if payload != nil {
		if body, err = json.Marshal(payload); err != nil {
			return 0, nil, nil, err
		}
	}
	resp, err := m.send(ctx, method, path, body)
	if err != nil {
		return 0, nil, nil, err
	}
	defer resp.Body.Close()

	raw, err = io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, raw, err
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

// RequestError is a request that the worker refused, or that failed in it.
type RequestError struct {
	// Status is the worker's HTTP status.
	Status int
	// Code says which refusal it is, when the worker gives one.
	Code    string
	Message string
	ErrorDetail
}

func (e *RequestError) Error() string { return e.Message }

// call makes one request and reads the worker's answer as a T, or a *RequestError when it is a failure.
func call[T any](ctx context.Context, m *Manager, method, path string, payload any) (*T, error) {
	status, raw, err := m.request(ctx, method, path, payload)
	if err != nil {
		return nil, err
	}
	if status != http.StatusOK {
		var failure struct {
			Code  string `json:"code"`
			Error string `json:"error"`
			ErrorDetail
		}
		if err := json.Unmarshal(raw, &failure); err != nil || failure.Error == "" {
			failure.Error = fmt.Sprintf("worker HTTP %d: %s", status, raw)
		}
		return nil, &RequestError{
			Status: status, Code: failure.Code, Message: failure.Error, ErrorDetail: failure.ErrorDetail,
		}
	}
	out := new(T)
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("read the worker's answer to %s: %w", path, err)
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

// DescribeFolder asks the worker what folder, a path from a library's root with forward slashes,
// holds. With imports it also reads every library for files that import from it.
func (m *Manager) DescribeFolder(ctx context.Context, libraryID, folder string, imports bool) (*FolderDescription, error) {
	out, err := fetch[FolderDescription](ctx, m, http.MethodPost, "/folders/describe",
		map[string]any{"library_id": libraryID, "path": folder, "imports": imports})
	if err != nil {
		return nil, err
	}
	if !out.OK {
		return nil, errors.New(out.Error)
	}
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
	OK          bool                      `json:"ok"`
	Error       string                    `json:"error"`
	Below       map[string]*presets.Layer `json:"below"`
	GroupStarts map[string]presets.Layer  `json:"group_starts"`
	// Presets holds a model's values by preset key.
	Presets map[string]map[string]any `json:"presets"`
	// Components holds each component's values by component ID, then preset key, without the
	// pins of the group that holds it.
	Components         map[string]map[string]map[string]any    `json:"components"`
	PresetLinks        map[string]map[string]string            `json:"preset_links"`
	PresetHiddenLinks  map[string]map[string]string            `json:"preset_hidden_links"`
	ComponentLinks     map[string]map[string]map[string]string `json:"component_links"`
	ComponentOverrides map[string]map[string]map[string]string `json:"component_overrides"`
	VariableOverrides  map[string]map[string]string            `json:"variable_overrides"`
	// PresetErrors holds link validation errors by preset key.
	PresetErrors map[string]string `json:"preset_errors,omitempty"`
}

// AllLinks includes the inherited fields a model hides in its groups. These
// still affect the model and its verification when their variables change.
func (r *ResolvedPresets) AllLinks(key string) map[string]string {
	if len(r.PresetHiddenLinks[key]) == 0 {
		return r.PresetLinks[key]
	}
	links := maps.Clone(r.PresetHiddenLinks[key])
	maps.Copy(links, r.PresetLinks[key])
	return links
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
	// Links holds the validated variable links to store.
	Links     map[string]string `json:"links,omitempty"`
	UserLinks map[string]string `json:"user_links"`
	Keep      []string          `json:"keep"`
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

// RenderOptions says what a render draws and how much of it to send.
type RenderOptions struct {
	// IncludePreview also builds the model's reference geometry.
	IncludePreview bool
	// Layout is the key of an export layout; empty, the assembled parts are drawn.
	Layout string
	// DeferReference lets the worker leave out reference geometry that is slow to build, for a second request.
	DeferReference bool
	// KnownMeshes are the keys of the meshes the page has, which are left out.
	KnownMeshes []string
	// FromScratch has the worker read the model's code again and use nothing that it made before.
	FromScratch bool
	// BuildID is what BuildOutput finds the output of this render by, a single line.
	BuildID string
}

// RenderRaw forwards a render request to the Python worker and returns the raw HTTP status code
// and JSON response body without unmarshaling or re-marshaling large geometry buffers.
func (m *Manager) RenderRaw(ctx context.Context, modelID string, params map[string]any, opts RenderOptions) (int, []byte, error) {
	payload := map[string]any{"params": orEmpty(params)}
	if !opts.IncludePreview {
		payload["include_preview"] = false
	}
	if opts.Layout != "" {
		payload["layout"] = opts.Layout
	}
	if opts.DeferReference {
		payload["defer_reference"] = true
	}
	if len(opts.KnownMeshes) > 0 {
		payload["known_meshes"] = opts.KnownMeshes
	}
	if opts.FromScratch {
		payload["from_scratch"] = true
	}
	if opts.BuildID != "" {
		payload["build_id"] = opts.BuildID
	}
	return m.request(ctx, http.MethodPost, modelRoute(modelID, "render"), payload)
}

// CloseModel frees the memory the worker holds for modelID. A worker that is not running holds none.
func (m *Manager) CloseModel(ctx context.Context, modelID string) error {
	if running, _ := m.Status(); !running {
		return nil
	}
	_, err := call[struct{}](ctx, m, http.MethodPost, modelRoute(modelID, "close"), nil)
	return err
}

// DynamicRaw asks the worker to evaluate a model's dynamic limits and returns the raw HTTP status
// code and JSON body. specPresets maps a spec group path to its candidate presets' values.
func (m *Manager) DynamicRaw(ctx context.Context, modelID string, params map[string]any, specPresets map[string]any) (int, []byte, error) {
	payload := map[string]any{"params": orEmpty(params), "spec_presets": orEmpty(specPresets)}
	return m.request(ctx, http.MethodPost, modelRoute(modelID, "dynamic"), payload)
}

// ExportName asks the worker what to call an export of modelID's layout with params. stem is empty when the
// worker has no name to give, as for a model that does not load.
func (m *Manager) ExportName(ctx context.Context, modelID string, params map[string]any, layout string) (stem, libraryID string, err error) {
	payload := map[string]any{"params": params}
	if layout != "" {
		payload["layout"] = layout
	}
	out, err := fetch[ExportNameResponse](ctx, m, http.MethodPost, modelRoute(modelID, "export-name"), payload)
	if err != nil {
		return "", "", err
	}
	if !out.OK {
		return "", "", nil
	}
	return strings.TrimSpace(out.ExportFilename), strings.TrimSpace(out.LibraryID), nil
}

func (m *Manager) UpdateDefaults(ctx context.Context, modelID string, params map[string]any, componentPresets map[string]string, keep []string, dryRun bool, expectedSHA256 string) (*UpdateDefaultsResponse, error) {
	payload := map[string]any{
		"params":          params,
		"dry_run":         dryRun,
		"expected_sha256": expectedSHA256,
	}
	if len(componentPresets) > 0 {
		payload["component_presets"] = componentPresets
	}
	if len(keep) > 0 {
		payload["keep"] = keep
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
	out, err := call[RenameModelResponse](ctx, m, http.MethodPost, modelRoute(modelID, "rename"), payload)
	m.schemas.clear()
	return out, err
}

type refactorRequest struct {
	LibraryID string `json:"library_id"`
	RefactorChange
	Fingerprint string `json:"fingerprint,omitempty"`
}

// PreviewRefactor asks the worker what renaming or moving something in a library would do.
func (m *Manager) PreviewRefactor(ctx context.Context, libraryID string, change RefactorChange) (*RefactorPreview, error) {
	return call[RefactorPreview](ctx, m, http.MethodPost, "/refactor/preview",
		refactorRequest{LibraryID: libraryID, RefactorChange: change})
}

// ApplyRefactor has the worker make a change it previewed, unless the files are no longer those that
// fingerprint stands for.
func (m *Manager) ApplyRefactor(ctx context.Context, libraryID string, change RefactorChange, fingerprint string) (*RefactorResult, error) {
	out, err := call[RefactorResult](ctx, m, http.MethodPost, "/refactor/apply",
		refactorRequest{LibraryID: libraryID, RefactorChange: change, Fingerprint: fingerprint})
	m.schemas.clear()
	return out, err
}

// DescribeItemDelete asks the worker what deleting a model (target is its ID) or a helper (its path in
// the library) would take with it.
func (m *Manager) DescribeItemDelete(ctx context.Context, libraryID, kind, target string) (*ItemDescription, error) {
	return call[ItemDescription](ctx, m, http.MethodPost, "/items/describe-delete",
		map[string]any{"library_id": libraryID, "kind": kind, "target": target})
}

// CopyItem duplicates a model (folder or file + sidecar) or helper beside the original.
func (m *Manager) CopyItem(ctx context.Context, libraryID, kind, target, newName string, name *string) (*CopyItemResponse, error) {
	body := map[string]any{
		"library_id": libraryID,
		"kind":       kind,
		"target":     target,
		"new_name":   newName,
	}
	if name != nil {
		body["name"] = *name
	}
	return call[CopyItemResponse](ctx, m, http.MethodPost, "/items/copy", body)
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

type exportRequest struct {
	Params map[string]any `json:"params"`
	ExportOptions
}

// ExportError is an export the worker refused, or that failed in the model's own code.
type ExportError struct {
	// Status is the worker's HTTP status.
	Status  int
	Message string
	// Existing are the names of the files the export would replace, when that is why it was refused.
	Existing []string
	ErrorDetail
}

func (e *ExportError) Error() string { return e.Message }

// export asks the worker for an export and returns its answer, or an *ExportError when that is a failure.
func (m *Manager) export(
	ctx context.Context, modelID string, params map[string]any, opts ExportOptions,
) (http.Header, []byte, error) {
	status, header, raw, err := m.requestWithHeader(
		ctx, http.MethodPost, modelRoute(modelID, "export"), exportRequest{orEmpty(params), opts},
	)
	if err != nil {
		return nil, nil, err
	}
	if status == http.StatusOK {
		return header, raw, nil
	}
	var failure struct {
		Error    string   `json:"error"`
		Existing []string `json:"existing"`
		ErrorDetail
	}
	_ = json.Unmarshal(raw, &failure)
	if failure.Error == "" {
		failure.Error = fmt.Sprintf("export failed (HTTP %d)", status)
	}
	return nil, nil, &ExportError{
		Status: status, Message: failure.Error, Existing: failure.Existing, ErrorDetail: failure.ErrorDetail,
	}
}

// ExportToPath exports a model to opts.OutputPath, or to opts.OutputDir with a file for each part.
func (m *Manager) ExportToPath(ctx context.Context, modelID string, params map[string]any, opts ExportOptions) (*ExportResponse, error) {
	_, raw, err := m.export(ctx, modelID, params, opts)
	if err != nil {
		return nil, err
	}
	out := new(ExportResponse)
	if err := json.Unmarshal(raw, out); err != nil {
		return nil, fmt.Errorf("read the worker's answer to an export: %w", err)
	}
	return out, nil
}

// ViewOutdatedHeader is on the worker's answer, and on the server's own, when an export that is sent as a
// file differs from what the page was shown: see ExportResponse.ViewOutdated.
const ViewOutdatedHeader = "X-SliderCAD-View-Outdated"

// ExportBytes exports a model and returns the contents of the file, or of a zip when each part gets
// its own, and whether the page was shown something else.
func (m *Manager) ExportBytes(
	ctx context.Context, modelID string, params map[string]any, opts ExportOptions,
) (raw []byte, viewOutdated bool, err error) {
	opts.OutputPath, opts.OutputDir = "", ""
	header, raw, err := m.export(ctx, modelID, params, opts)
	return raw, header.Get(ViewOutdatedHeader) != "", err
}
