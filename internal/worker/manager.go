package worker

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"os/exec"
	"strings"
	"sync"

	"github.com/slidercad/slidercad/internal/proctree"
)

// Manager supervises the persistent Python worker process and provides typed HTTP calls.
type Manager struct {
	lifecycleMu sync.Mutex // serializes EnsureStarted / CancelAndRestart / ConfigureOrRestart / Stop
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

// EnsureStarted guarantees a single running worker without killing an in-flight
// startup. Concurrent callers wait for an active start to finish and reuse it.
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
// is unchanged, avoiding a ~4s cold build123d re-import. Falls back to a restart otherwise.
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
