package worker

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/proctree"
)

const workerStartupTimeout = 30 * time.Second

// exitGrace bounds how long a request that failed in transit waits to learn whether the worker
// died, which takes the reaper a moment.
const exitGrace = 2 * time.Second

// Manager supervises the persistent Python worker process and provides typed HTTP calls.
type Manager struct {
	lifecycleMu sync.Mutex // serializes Start / CancelAndRestart / ConfigureOrRestart / Stop
	stateMu     sync.RWMutex

	// libraryInfo is the latest per-library manifest report from any models
	// response, so callers can read it without asking the worker.
	libraryInfoMu sync.RWMutex
	libraryInfo   map[string]LibraryInfo

	schemas schemaCache

	workerFS         fs.FS
	sdkFS            fs.FS
	extractDir       string
	sdkDir           string
	pythonPath       string
	libraries        []LibrarySpec
	cmd              *exec.Cmd
	proc             *proctree.Tree
	doneCh           chan struct{}
	baseURL          string
	authToken        string
	workerGen        uint64
	starting         bool
	lastErr          string
	onUnexpectedExit func(string)
	httpClient       *http.Client
}

// workerPackage is the Python package the worker runs as (`python -m slidercad_worker`).
// It is a unique top-level name because model libraries share the worker's sys.path:
// a generic name such as `worker` would shadow a library's own module of that name.
const workerPackage = "slidercad_worker"

// NewManager creates a Python worker manager. workerFS must hold the worker package at
// slidercad_worker/; it is extracted to a private temp directory before each launch.
func NewManager(workerFS fs.FS) *Manager {
	return &Manager{
		workerFS: workerFS,
		// No client-wide timeout: builds and exports may legitimately run for minutes.
		// Callers bound requests with their context; CancelAndRestart stops a stuck build.
		httpClient: &http.Client{
			Transport: &http.Transport{
				Proxy: nil,
			},
		},
	}
}

// SetSDKAssets configures the embedded python/ filesystem (containing slidercad/)
// extracted beside the worker package so models can always import slidercad inside the worker.
func (m *Manager) SetSDKAssets(sdkFS fs.FS) {
	m.lifecycleMu.Lock()
	m.sdkFS = sdkFS
	m.cleanupExtractDirLocked()
	m.lifecycleMu.Unlock()
}

// SetOnUnexpectedExit registers an optional callback invoked when the worker crashes mid-session.
func (m *Manager) SetOnUnexpectedExit(fn func(string)) {
	m.stateMu.Lock()
	m.onUnexpectedExit = fn
	m.stateMu.Unlock()
}

func cloneLibraries(libs []LibrarySpec) []LibrarySpec {
	out := make([]LibrarySpec, len(libs))
	copy(out, libs)
	return out
}

func generateWorkerToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf[:]), nil
}

func envWithWorkerToken(token string) []string {
	base := os.Environ()
	out := make([]string, 0, len(base)+1)
	for _, entry := range base {
		if strings.HasPrefix(entry, "SLIDERCAD_WORKER_TOKEN=") {
			continue
		}
		out = append(out, entry)
	}
	out = append(out, "SLIDERCAD_WORKER_TOKEN="+token)
	return out
}

// ensureExtracted writes the worker package (and the slidercad SDK, if configured) to a
// private temp directory and returns it. The worker is started with that directory as its
// working directory: `python -m` puts the working directory first on sys.path, so it must
// hold nothing but these two trees.
func (m *Manager) ensureExtracted() (string, error) {
	if m.extractDir != "" {
		if _, err := os.Stat(filepath.Join(m.extractDir, workerPackage, "__main__.py")); err == nil {
			return m.extractDir, nil
		}
	}
	m.cleanupExtractDirLocked()

	dir, err := os.MkdirTemp("", "slidercad-worker-*")
	if err != nil {
		return "", err
	}
	if err := extractTree(m.workerFS, workerPackage, dir); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("extract worker package: %w", err)
	}
	if m.sdkFS != nil {
		sdkDir := filepath.Join(dir, "sdk")
		if err := extractTree(m.sdkFS, "slidercad", sdkDir); err != nil {
			_ = os.RemoveAll(dir)
			return "", fmt.Errorf("extract bundled slidercad package: %w", err)
		}
		m.sdkDir = sdkDir
	}
	m.extractDir = dir
	return dir, nil
}

// extractTree copies the directory root of fsys, minus any __pycache__, into dstDir/root.
func extractTree(fsys fs.FS, root, dstDir string) error {
	return fs.WalkDir(fsys, root, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		dst := filepath.Join(dstDir, filepath.FromSlash(p))
		if d.IsDir() {
			if d.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return os.MkdirAll(dst, 0o700)
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(dst), 0o700); err != nil {
			return err
		}
		return os.WriteFile(dst, data, 0o600)
	})
}

func (m *Manager) cleanupExtractDirLocked() {
	if m.extractDir != "" {
		_ = os.RemoveAll(m.extractDir)
		m.extractDir = ""
	}
	m.sdkDir = ""
}

// Start launches the persistent Python worker subprocess and waits for READY <port>.
func (m *Manager) Start(pythonPath string, libraries []LibrarySpec) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	return m.startLocked(context.Background(), pythonPath, libraries)
}

// EnsureStarted guarantees a single running worker without killing an in-flight
// startup. Concurrent callers wait for an active Start to finish and reuse it.
func (m *Manager) EnsureStarted(pythonPath string, libraries []LibrarySpec) error {
	m.stateMu.RLock()
	if m.baseURL != "" {
		m.stateMu.RUnlock()
		return nil
	}
	m.stateMu.RUnlock()

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.stateMu.RLock()
	alreadyRunning := m.baseURL != ""
	m.stateMu.RUnlock()
	if alreadyRunning {
		return nil
	}
	return m.startLocked(context.Background(), pythonPath, libraries)
}

func formatLogSnippet(line string) string {
	const maxLogBytes = 512
	if len(line) <= maxLogBytes {
		return line
	}
	return fmt.Sprintf("%s... (%d bytes)", line[:maxLogBytes], len(line))
}

func (m *Manager) startLocked(ctx context.Context, pythonPath string, libraries []LibrarySpec) error {
	m.stopLocked()

	libsCopy := cloneLibraries(libraries)
	m.stateMu.Lock()
	m.pythonPath = pythonPath
	m.libraries = libsCopy
	m.workerGen++
	m.starting = true
	m.lastErr = ""
	m.stateMu.Unlock()

	defer func() {
		m.stateMu.Lock()
		m.starting = false
		m.stateMu.Unlock()
	}()

	if err := ctx.Err(); err != nil {
		m.setErr(err.Error())
		return err
	}

	workDir, err := m.ensureExtracted()
	if err != nil {
		m.setErr(err.Error())
		return err
	}

	token, err := generateWorkerToken()
	if err != nil {
		m.setErr(err.Error())
		return err
	}

	args := []string{"-u", "-m", workerPackage, "--port", "0"}
	if m.sdkDir != "" {
		args = append(args, "--sdk-dir", m.sdkDir)
	}
	if len(libsCopy) > 0 {
		if b, merr := json.Marshal(libsCopy); merr == nil {
			args = append(args, "--libraries-json", string(b))
		}
	}

	cmd := exec.Command(pythonPath, args...)
	cmd.Dir = workDir
	proctree.Configure(cmd)
	cmd.Env = envWithWorkerToken(token)

	stdout, err := cmd.StdoutPipe()
	if err != nil {
		m.setErr(err.Error())
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		m.setErr(err.Error())
		return err
	}

	if err := cmd.Start(); err != nil {
		msg := fmt.Sprintf("failed to start python (%s): %v", pythonPath, err)
		m.setErr(msg)
		return errors.New(msg)
	}

	proc := proctree.Attach(cmd.Process)
	doneCh := make(chan struct{})
	var ioWG sync.WaitGroup
	ioWG.Add(2)

	// Drain stderr with unbounded bufio.Reader so long lines (>128 KB) never deadlock.
	go func() {
		defer ioWG.Done()
		br := bufio.NewReaderSize(stderr, 64*1024)
		for {
			line, rerr := br.ReadString('\n')
			if len(line) > 0 {
				trimmed := strings.TrimRight(line, "\r\n")
				if trimmed != "" {
					log.Printf("[python] %s", formatLogSnippet(trimmed))
				}
			}
			if rerr != nil {
				break
			}
		}
	}()

	readyCh := make(chan int, 1)
	errCh := make(chan error, 1)

	// Drain stdout with unbounded bufio.Reader and capture READY <port>.
	go func() {
		defer ioWG.Done()
		br := bufio.NewReaderSize(stdout, 64*1024)
		signaled := false
		for {
			line, rerr := br.ReadString('\n')
			if len(line) > 0 {
				trimmed := strings.TrimSpace(line)
				if !signaled && strings.HasPrefix(trimmed, "READY ") {
					portStr := strings.TrimPrefix(trimmed, "READY ")
					port, perr := strconv.Atoi(strings.TrimSpace(portStr))
					if perr != nil {
						signaled = true
						errCh <- fmt.Errorf("invalid READY port %q: %w", portStr, perr)
					} else {
						signaled = true
						readyCh <- port
					}
				} else if trimmed != "" {
					log.Printf("[python:out] %s", formatLogSnippet(trimmed))
				}
			}
			if rerr != nil {
				if !signaled {
					if errors.Is(rerr, io.EOF) {
						errCh <- errors.New("python worker exited before READY signal")
					} else {
						errCh <- rerr
					}
				}
				break
			}
		}
	}()

	// Single waiter goroutine reaps the child once pipe readers finish.
	go func() {
		ioWG.Wait()
		waitErr := cmd.Wait()
		proc.Close()
		// Recorded before doneCh closes: send waits on doneCh and then expects the manager to
		// know the worker is gone.
		m.onProcessExited(cmd, waitErr)
		close(doneCh)
	}()

	timer := time.NewTimer(workerStartupTimeout)
	defer timer.Stop()

	select {
	case port := <-readyCh:
		m.stateMu.Lock()
		select {
		case <-doneCh:
			m.stateMu.Unlock()
			err := errors.New("python worker exited immediately after READY signal")
			m.setErr(err.Error())
			return err
		default:
		}
		m.cmd = cmd
		m.proc = proc
		m.doneCh = doneCh
		m.baseURL = fmt.Sprintf("http://127.0.0.1:%d", port)
		m.authToken = token
		m.stateMu.Unlock()
		log.Printf("Python worker started (%s) on http://127.0.0.1:%d", pythonPath, port)
		return nil

	case err := <-errCh:
		proc.Kill()
		<-doneCh
		m.setErr(err.Error())
		return err

	case <-ctx.Done():
		proc.Kill()
		<-doneCh
		m.setErr(ctx.Err().Error())
		return ctx.Err()

	case <-timer.C:
		proc.Kill()
		<-doneCh
		msg := "timed out waiting for python worker startup (30s)"
		m.setErr(msg)
		return errors.New(msg)
	}
}

func (m *Manager) onProcessExited(cmd *exec.Cmd, waitErr error) {
	var cb func(string)
	var errMsg string

	m.stateMu.Lock()
	if m.cmd == cmd {
		m.cmd = nil
		m.proc = nil
		m.doneCh = nil
		m.baseURL = ""
		m.authToken = ""
		m.workerGen++
		if waitErr != nil {
			errMsg = fmt.Sprintf("python worker exited unexpectedly: %v", waitErr)
		} else {
			errMsg = "python worker exited unexpectedly"
		}
		m.lastErr = errMsg
		cb = m.onUnexpectedExit
	}
	m.stateMu.Unlock()
	m.schemas.clear()

	if cb != nil && errMsg != "" {
		cb(errMsg)
	}
}

func (m *Manager) setErr(msg string) {
	m.stateMu.Lock()
	m.lastErr = msg
	m.stateMu.Unlock()
}

// CancelAndRestart immediately kills the active worker process tree (unblocking any wedged
// build/render request) and spawns a fresh worker with the last configured interpreter & libraries.
func (m *Manager) CancelAndRestart(ctx context.Context) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	if err := ctx.Err(); err != nil {
		return err
	}

	m.stateMu.RLock()
	curPy := m.pythonPath
	curLibs := cloneLibraries(m.libraries)
	m.stateMu.RUnlock()

	if strings.TrimSpace(curPy) == "" {
		return errors.New("python interpreter not configured")
	}

	m.stopLocked()
	return m.startLocked(ctx, curPy, curLibs)
}

// ConfigureOrRestart updates libraries on the warm worker when the Python interpreter
// is unchanged, avoiding a ~4s cold build123d re-import. Falls back to Restart otherwise.
func (m *Manager) ConfigureOrRestart(ctx context.Context, pythonPath string, libraries []LibrarySpec) error {
	libsCopy := cloneLibraries(libraries)

	m.stateMu.Lock()
	running := m.baseURL != ""
	curPy := m.pythonPath
	genBefore := m.workerGen
	if running && curPy == pythonPath {
		m.libraries = libsCopy
	}
	m.stateMu.Unlock()

	if running && curPy == pythonPath {
		resp, err := m.Configure(ctx, libsCopy)
		// A caller that gave up waiting says nothing about the worker's health.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err == nil && resp.OK {
			m.stateMu.Lock()
			sameWorker := m.workerGen == genBefore && m.baseURL != ""
			if sameWorker {
				m.libraries = libsCopy
				m.lastErr = ""
			}
			m.stateMu.Unlock()
			if sameWorker {
				return nil
			}
		}
	}

	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()

	m.stateMu.RLock()
	stillRunningSamePy := m.baseURL != "" && m.pythonPath == pythonPath
	m.stateMu.RUnlock()
	if stillRunningSamePy {
		resp, err := m.Configure(ctx, libsCopy)
		if err == nil && resp.OK {
			m.stateMu.Lock()
			m.libraries = libsCopy
			m.lastErr = ""
			m.stateMu.Unlock()
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
	}

	return m.startLocked(context.Background(), pythonPath, libsCopy)
}

// Stop terminates the Python worker cleanly and removes temporary worker script files.
func (m *Manager) Stop() {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	m.stopLocked()
	m.cleanupExtractDirLocked()
	// Manifest reports describe what the stopped worker last loaded; the files
	// may change before the next one reads them.
	m.libraryInfoMu.Lock()
	m.libraryInfo = nil
	m.libraryInfoMu.Unlock()
}

// PythonPath returns the interpreter the worker was last started with, which
// is empty before the first start.
func (m *Manager) PythonPath() string {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.pythonPath
}

// Close terminates the Python worker and cleans up temporary files.
func (m *Manager) Close() {
	m.Stop()
}

func (m *Manager) stopLocked() {
	m.stateMu.Lock()
	cmd := m.cmd
	proc := m.proc
	doneCh := m.doneCh
	m.cmd = nil
	m.proc = nil
	m.doneCh = nil
	m.baseURL = ""
	m.authToken = ""
	m.workerGen++
	m.stateMu.Unlock()
	m.schemas.clear()

	if proc != nil {
		proc.Kill()
	} else if cmd != nil && cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
	if doneCh != nil {
		<-doneCh
	}
}

// Status returns whether the worker is running and any startup/crash error without blocking on startup.
func (m *Manager) Status() (bool, string) {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.baseURL != "", m.lastErr
}

// Starting returns true while the Python worker subprocess is booting.
func (m *Manager) Starting() bool {
	m.stateMu.RLock()
	defer m.stateMu.RUnlock()
	return m.starting
}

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

func (m *Manager) Render(ctx context.Context, modelID string, params map[string]any) (*RenderResponse, error) {
	var out RenderResponse
	p := "/models/" + url.PathEscape(modelID) + "/render"
	if err := m.doJSON(ctx, http.MethodPost, p, map[string]any{"params": params}, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func fallbackStemFromID(modelID string) string {
	s := strings.TrimSpace(modelID)
	if idx := strings.Index(s, "::"); idx >= 0 {
		s = s[idx+2:]
	}
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	}
	if idx := strings.LastIndex(s, "__"); idx >= 0 {
		s = s[idx+2:]
	}
	s = strings.TrimSpace(s)

	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), "._ ")
	if clean == "" {
		return "model"
	}
	return clean
}

func (m *Manager) ExportName(ctx context.Context, modelID string, params map[string]any) (string, string, error) {
	var out ExportNameResponse
	p := "/models/" + url.PathEscape(modelID) + "/export-name"
	if err := m.doJSON(ctx, http.MethodPost, p, map[string]any{"params": params}, &out); err != nil {
		return fallbackStemFromID(modelID), "", err
	}
	stem := strings.TrimSpace(out.ExportFilename)
	if !out.OK || stem == "" {
		stem = fallbackStemFromID(modelID)
	}
	return stem, strings.TrimSpace(out.LibraryID), nil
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

func (m *Manager) ExportToPath(ctx context.Context, modelID string, params map[string]any, format, outputPath string) (*ExportResponse, error) {
	return m.ExportToPathWithOptions(ctx, modelID, params, ExportOptions{
		Format:     format,
		OutputPath: outputPath,
		Quality:    "standard",
	})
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

func (m *Manager) ExportBytes(ctx context.Context, modelID string, params map[string]any, format string) ([]byte, error) {
	return m.ExportBytesWithOptions(ctx, modelID, params, ExportOptions{
		Format:  format,
		Quality: "standard",
	})
}
