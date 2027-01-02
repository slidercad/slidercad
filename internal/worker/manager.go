package worker

import (
	"context"
	"errors"
	"io/fs"
	"net/http"
	"slices"
	"strings"
	"sync"
)

// Manager supervises the persistent Python worker process and provides typed HTTP calls.
type Manager struct {
	lifecycleMu sync.Mutex // serializes Start / EnsureStarted / CancelAndRestart / ConfigureOrRestart / Stop
	stateMu     sync.RWMutex

	// libraryInfo is the latest per-library manifest report from any models
	// response, so callers can read it without asking the worker.
	libraryInfoMu sync.RWMutex
	libraryInfo   map[string]LibraryInfo

	schemas schemaCache

	httpClient *http.Client

	// Guarded by lifecycleMu.
	workerFS   fs.FS
	sdkFS      fs.FS
	extractDir string
	sdkDir     string

	// Guarded by stateMu. pythonPath and libraries are what the worker last started or was set up with.
	pythonPath       string
	libraries        []LibrarySpec
	running          *process // nil until a worker is ready, and again once it has gone
	lastErr          string
	endedOutput      buildOutput // of the last build that a worker since ended was asked for
	onUnexpectedExit func(string)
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

// Another returns a manager for one more worker of the same program, which has not been started.
func (m *Manager) Another() *Manager {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	another := NewManager(m.workerFS)
	another.sdkFS = m.sdkFS
	return another
}

// SetOnUnexpectedExit registers an optional callback invoked when the worker crashes mid-session.
func (m *Manager) SetOnUnexpectedExit(fn func(string)) {
	m.stateMu.Lock()
	m.onUnexpectedExit = fn
	m.stateMu.Unlock()
}

// Start starts a worker in place of any that runs. Once ctx ends it gives up, and leaves none running.
func (m *Manager) Start(ctx context.Context, pythonPath string, libraries []LibrarySpec) error {
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	return m.startLocked(ctx, pythonPath, libraries)
}

// EnsureStarted guarantees a single running worker without killing an in-flight
// startup. Concurrent callers wait for an active start to finish and reuse it.
func (m *Manager) EnsureStarted(pythonPath string, libraries []LibrarySpec) error {
	if running, _ := m.Status(); running {
		return nil
	}
	m.lifecycleMu.Lock()
	defer m.lifecycleMu.Unlock()
	if running, _ := m.Status(); running {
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
	pythonPath, libraries := m.pythonPath, m.libraries
	m.stateMu.RUnlock()

	if strings.TrimSpace(pythonPath) == "" {
		return errors.New("python interpreter not configured")
	}
	return m.startLocked(ctx, pythonPath, libraries)
}

// ConfigureOrRestart updates libraries on the warm worker when the Python interpreter
// is unchanged, avoiding a ~4s cold build123d re-import. Falls back to a restart otherwise.
func (m *Manager) ConfigureOrRestart(ctx context.Context, pythonPath string, libraries []LibrarySpec) error {
	libraries = slices.Clone(libraries)

	m.stateMu.Lock()
	proc := m.running
	if m.pythonPath != pythonPath {
		proc = nil
	}
	if proc != nil {
		m.libraries = libraries
	}
	m.stateMu.Unlock()

	if proc != nil {
		resp, err := m.Configure(ctx, libraries)
		// A caller that gave up waiting says nothing about the worker's health.
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
		if err == nil && resp.OK {
			m.stateMu.Lock()
			sameWorker := m.running == proc
			if sameWorker {
				m.libraries = libraries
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

	// Another call may have started a worker with this interpreter meanwhile.
	m.stateMu.RLock()
	reusable := m.running != nil && m.pythonPath == pythonPath
	m.stateMu.RUnlock()
	if reusable {
		resp, err := m.Configure(ctx, libraries)
		if err == nil && resp.OK {
			m.stateMu.Lock()
			m.libraries = libraries
			m.lastErr = ""
			m.stateMu.Unlock()
			return nil
		}
		if ctxErr := ctx.Err(); ctxErr != nil {
			return ctxErr
		}
	}

	return m.startLocked(context.Background(), pythonPath, libraries)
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
	return m.running != nil, m.lastErr
}
