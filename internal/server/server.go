package server

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/git"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/setup"
	"github.com/slidercad/slidercad/internal/updates"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/watcher"
	"github.com/slidercad/slidercad/internal/worker"
)

const (
	defaultSSEKeepalive = 15 * time.Second
	maxSSELogQueue      = 64
	maxSSEControlQueue  = 4096
)

// DesktopDialogs abstracts native OS file/folder dialogs so internal/server
// has zero dependency on Wails and can run identically as a standalone web server.
// Those that choose a path return "" when the user cancels.
type DesktopDialogs interface {
	ChooseDirectory(title, startDir string) (string, error)
	ChooseFile(title, startDir string) (string, error)
	SaveFile(title, defaultDir, defaultFilename, filterName, filterPattern string) (string, error)
	// Confirm asks whether to go ahead, with a button called action beside Cancel. Closing it is a no.
	Confirm(title, message, action string) bool
}

// DesktopWindow abstracts native frameless window controls so internal/server
// has zero dependency on Wails and can run identically as a standalone web server.
type DesktopWindow interface {
	Minimise()
	ToggleMaximise() bool
	IsMaximised() bool
	Close()
}

// DesktopBrowser opens a link in the user's default browser. Wails' browser
// manager satisfies it; server builds have none.
type DesktopBrowser interface {
	OpenURL(url string) error
}

// DesktopTrash moves a file or folder to the operating system's Trash or Recycle Bin, and never
// deletes it for good instead. Server builds have none.
type DesktopTrash interface {
	MoveToTrash(path string) error
}

type sseMessage struct {
	event string
	data  string
	isLog bool
}

// sseClient is one open event stream. Broadcasts queue messages for it, so a slow page never holds
// them up. Setup logs have their own small limit, so a burst of them cannot push out other events.
type sseClient struct {
	mu        sync.Mutex
	queue     []sseMessage
	logCount  int
	ctrlCount int
	notify    chan struct{}
	closed    bool
}

func (c *sseClient) push(msg sseMessage) {
	c.mu.Lock()
	defer c.mu.Unlock()
	count, limit := &c.ctrlCount, maxSSEControlQueue
	if msg.isLog {
		count, limit = &c.logCount, maxSSELogQueue
	}
	if c.closed || *count >= limit {
		return
	}
	c.queue = append(c.queue, msg)
	*count++
	select {
	case c.notify <- struct{}{}:
	default:
	}
}

// take empties the queue and returns what was in it.
func (c *sseClient) take() []sseMessage {
	c.mu.Lock()
	defer c.mu.Unlock()
	batch := c.queue
	c.queue, c.logCount, c.ctrlCount = nil, 0, 0
	return batch
}

// close drops what is queued, and whatever a broadcast already under way still pushes.
func (c *sseClient) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	c.queue = nil
}

// Server holds the standard net/http router and coordinates the worker, config, presets, and SSE hub.
type Server struct {
	mux       *http.ServeMux
	cfgStore  *config.Store
	varsStore *variables.Store
	worker    *worker.Manager
	watcher   *watcher.Watcher
	dialogs   DesktopDialogs
	// openModel is where slidercad-cli reads which model is open; see open_model.go.
	openModel openModelPublisher
	// readOnly reports files that appear or change inside read-only libraries.
	readOnly *readOnlyChanges
	git      *git.Service

	windowMu sync.RWMutex
	window   DesktopWindow
	browser  DesktopBrowser
	trash    DesktopTrash

	demoFS  fs.FS
	sdkFS   fs.FS
	skillFS fs.FS
	// cliTrees are the Python packages slidercad-cli runs, written to config.CLIDir() on startup.
	cliTrees []fs.FS
	cli      cliEnv

	desktopRunner func(name string, args ...string) error

	githubOnce sync.Once
	github     githubAPI
	// archiveURL builds library download URLs. It is nil outside tests, which
	// point it at a local server (and thereby allow loopback downloads).
	archiveURL libraries.ArchiveURLFunc

	// pendingOrigins holds origins of folders onboarding downloaded, until
	// setup/complete saves them (see rememberPendingOrigin).
	pendingMu      sync.Mutex
	pendingOrigins map[string]config.LibraryOrigin

	// libraryOpMu keeps library list saves (which re-watch folders) from
	// running while an update swaps a library folder, and keeps startup from
	// applying a config that a save has since replaced.
	libraryOpMu sync.Mutex

	sseMu               sync.Mutex
	sseClients          map[*sseClient]struct{}
	sseKeepaliveTimeout time.Duration
	sseDone             chan struct{} // closed to end every event stream
	sseDoneOnce         sync.Once

	setupMu     sync.Mutex
	setupCancel context.CancelFunc
	envOps      envOps

	reconcileMu   sync.Mutex
	reconciledSet string
	// reconcilePauses counts the changes to library files under way, and reconcileEpoch those that ended:
	// a model list from during or before one does not say which models are gone.
	reconcilePauses int
	reconcileEpoch  int

	version string

	diag diagnosticsState

	updatesOnce sync.Once
	updates     *updates.Checker

	shuttingDown atomic.Bool
	// envUpgrading is set while uv replaces packages in the managed venv. A worker started then
	// would load OCP's .pyd files from it, and on Windows uv could no longer replace them.
	envUpgrading atomic.Bool
}

// SetVersion sets the build version reported by /api/config.
func (s *Server) SetVersion(v string) {
	if trimmed := strings.TrimSpace(v); trimmed != "" {
		s.version = trimmed
	}
}

// Version is the build version, "dev" when none was set.
func (s *Server) Version() string {
	return s.version
}

// hasDesktop reports whether the server runs inside the desktop app. Server
// builds (-tags server) have no native dialogs, window or browser launcher.
func (s *Server) hasDesktop() bool {
	return s.dialogs != nil
}

// requireDesktop writes a desktop_unavailable error and reports false in server
// builds, for handlers that only make sense in the desktop app.
func (s *Server) requireDesktop(w http.ResponseWriter, message string) bool {
	if !s.hasDesktop() {
		writeError(w, http.StatusBadRequest, "desktop_unavailable", message)
		return false
	}
	return true
}

// SetWindow attaches native desktop window controls (optional; nil in standalone web mode).
func (s *Server) SetWindow(win DesktopWindow) {
	s.windowMu.Lock()
	s.window = win
	s.windowMu.Unlock()
}

// SetBrowser attaches the desktop browser launcher (nil in standalone web mode).
func (s *Server) SetBrowser(b DesktopBrowser) {
	s.windowMu.Lock()
	s.browser = b
	s.windowMu.Unlock()
}

// SetTrash attaches the operating system's trash (nil in standalone web mode).
func (s *Server) SetTrash(t DesktopTrash) {
	s.windowMu.Lock()
	s.trash = t
	s.windowMu.Unlock()
}

func (s *Server) getTrash() DesktopTrash {
	s.windowMu.RLock()
	defer s.windowMu.RUnlock()
	return s.trash
}

func (s *Server) getBrowser() DesktopBrowser {
	s.windowMu.RLock()
	defer s.windowMu.RUnlock()
	return s.browser
}

func (s *Server) getWindow() DesktopWindow {
	s.windowMu.RLock()
	defer s.windowMu.RUnlock()
	return s.window
}

// SetScaffoldAssets configures the embedded offline demo library filesystem.
func (s *Server) SetScaffoldAssets(demoFS fs.FS) {
	s.demoFS = demoFS
}

// SetSDKAssets configures the embedded python/ filesystem (the slidercad/ package).
func (s *Server) SetSDKAssets(sdkFS fs.FS) {
	s.sdkFS = sdkFS
}

// SetCLIAssets configures the Python packages slidercad-cli runs, each tree holding packages
// at its top level: the CLI, the worker it drives and the bundled slidercad package.
func (s *Server) SetCLIAssets(trees ...fs.FS) {
	s.cliTrees = trees
}

func defaultDesktopRunner(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() {
		_ = cmd.Wait()
	}()
	return nil
}

// New creates a new HTTP server with all JSON API and SSE routes registered.
func New(cfgStore *config.Store, workerMgr *worker.Manager, dialogs DesktopDialogs) *Server {
	varsStore, err := variables.NewStore()
	if err != nil {
		log.Printf("Variables store initialization warning: %v", err)
		varsPath, _ := config.VariablesFilePath()
		varsStore = variables.NewFailedStore(varsPath, err)
	}
	s := &Server{
		mux:                 http.NewServeMux(),
		cfgStore:            cfgStore,
		varsStore:           varsStore,
		worker:              workerMgr,
		dialogs:             dialogs,
		git:                 git.New(),
		desktopRunner:       defaultDesktopRunner,
		cli:                 defaultCLIEnv(),
		sseClients:          make(map[*sseClient]struct{}),
		sseDone:             make(chan struct{}),
		sseKeepaliveTimeout: defaultSSEKeepalive,
		version:             "dev",
		diag:                diagnosticsState{probePython: probeReportPython},
	}

	s.worker.SetOnUnexpectedExit(func(msg string) {
		s.broadcastSSE("worker-error", workerErrorEvent{Error: msg})
	})
	s.envOps = s.defaultEnvOps()
	s.watcher = watcher.New(s.handleSourceFileChanged, s.handlePresetFileChanged)
	s.readOnly = newReadOnlyChanges(
		readOnlyChangeDebounce,
		func() []config.Library { return s.cfgStore.Get().Libraries },
		func(ev readOnlyChangeEvent) { s.broadcastSSE("readonly-library-changed", ev) },
	)
	s.watcher.OnFileChange(s.readOnly.record)
	s.watcher.IgnoreExports(func() string { return s.cfgStore.Get().ExportDir })
	// A folder with nothing to reload in it only changes what the Explorer lists.
	s.watcher.OnFolderChange(s.broadcastFoldersChanged)
	s.watchUserPresets()
	s.watchUserVariables()
	// The page re-renders an open README, and refreshes which models have one.
	s.watcher.OnReadmeChange(func(path string) {
		s.broadcastSSE("readme-changed", pathEvent{Path: path})
	})
	s.registerRoutes()
	return s
}

func librarySpecs(cfg config.Config) []worker.LibrarySpec {
	specs := make([]worker.LibrarySpec, 0, len(cfg.Libraries))
	for _, lib := range cfg.Libraries {
		specs = append(specs, worker.LibrarySpec{
			ID:       lib.ID,
			Name:     lib.Name,
			Path:     lib.Path,
			ReadOnly: lib.ReadOnly,
		})
	}
	return specs
}

// StartServices boots the Python worker and library watcher using persisted config.
func (s *Server) StartServices() {
	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	cfg := s.cfgStore.Get()
	needsOnboarding := cfg.NeedsOnboarding()
	if !needsOnboarding {
		s.sweepLibraryLeftovers(cfg)
		// Ahead of anything slow: the page is open already, and its first request starts the worker too.
		s.watchLibraries()
	}
	s.syncCLIFiles()
	s.startOpenModel()
	if needsOnboarding {
		return
	}
	pyPath := cfg.ResolvePython()
	log.Printf("Using Python interpreter %s", pyPath)
	if s.sdkFS != nil {
		go func(py string, sdk fs.FS) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			if err := setup.EnsureManagedVenvSDK(ctx, py, sdk); err != nil {
				log.Printf("Managed venv slidercad SDK sync warning: %v", err)
			}
		}(pyPath, s.sdkFS)
	}
	if err := s.worker.EnsureStarted(pyPath, librarySpecs(cfg)); err != nil {
		log.Printf("Worker startup warning: %v", err)
	}
}

// watchUserPresets has the watcher report changes to the user's own preset files too, which an AI
// agent may edit. The folder has to exist to be watched.
func (s *Server) watchUserPresets() {
	dir, err := presets.UserRoot()
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		log.Printf("Not watching user presets: %v", err)
		return
	}
	s.watcher.IncludeUserPresets(dir)
}

// watchUserVariables watches <config>/variables.json so edits made outside the app update live.
func (s *Server) watchUserVariables() {
	if s.varsStore == nil || s.varsStore.Path() == "" {
		return
	}
	if _, err := config.ConfigDir(); err != nil {
		log.Printf("Not watching user variables: %v", err)
		return
	}
	s.watcher.IncludeUserVariables(s.varsStore.Path())
	s.watcher.OnVariablesChange(s.handleVariablesFileChanged)
}

// syncCLIFiles refreshes slidercad-cli's Python folder so the command matches this app. It runs
// before setup finishes too: the launcher reports a missing interpreter itself.
func (s *Server) syncCLIFiles() {
	if len(s.cliTrees) == 0 {
		return
	}
	dir, err := config.CLIDir()
	if err == nil {
		err = setup.SyncCLIFiles(dir, s.cliTrees...)
	}
	if err != nil {
		log.Printf("slidercad-cli files warning: %v", err)
	}
}

// CloseEventStreams ends every /events stream, and any opened later. A stream lasts as long as its
// browser tab, so an HTTP server that waits for its requests to finish would wait for the tab.
func (s *Server) CloseEventStreams() {
	s.sseDoneOnce.Do(func() { close(s.sseDone) })
}

// Shutdown stops any in-flight setup task, the file watcher, and the Python worker cleanly.
func (s *Server) Shutdown() {
	s.shuttingDown.Store(true)
	s.CloseEventStreams()
	s.readOnly.stop()
	s.openModel.close()
	s.cancelSetupTask()
	s.watcher.Stop()
	s.worker.Stop()
}

// DesktopMiddleware adapts the Go ServeMux for Wails3 desktop AssetOptions.Middleware.
// Any matched /api/* or /events route is handled by Go; everything else
// falls through to Wails' static/dev asset server, permitting internal Wails hosts/origins.
func (s *Server) DesktopMiddleware(next http.Handler) http.Handler {
	return s.middleware(next, true)
}

// ServerMiddleware adapts the Go ServeMux for Wails3 headless server AssetOptions.Middleware.
// Any matched /api/* or /events route is handled by Go; everything else
// falls through to Wails' static/dev asset server, rejecting internal Wails hosts/origins.
func (s *Server) ServerMiddleware(next http.Handler) http.Handler {
	return s.middleware(next, false)
}

func (s *Server) middleware(next http.Handler, allowWailsInternal bool) http.Handler {
	combined := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, pattern := s.mux.Handler(r)
		if pattern != "" || strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/events" {
			s.mux.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
	return s.securityMiddleware(combined, allowWailsInternal)
}

func (s *Server) registerRoutes() {
	// Config
	s.mux.HandleFunc("GET /api/config", s.handleGetConfig)
	s.mux.HandleFunc("POST /api/config", s.handleSaveConfig)
	s.mux.HandleFunc("POST /api/config/appearance", s.handleSaveAppearance)
	s.mux.HandleFunc("POST /api/config/layouts", s.handleSaveLayouts)

	// Variables
	s.mux.HandleFunc("GET /api/variables", s.handleGetVariables)
	s.mux.HandleFunc("POST /api/variables", s.handleCreateVariable)
	s.mux.HandleFunc("PUT /api/variables/{name}", s.handleUpdateVariable)
	s.mux.HandleFunc("PATCH /api/variables/{name}", s.handleRenameVariable)
	s.mux.HandleFunc("DELETE /api/variables/{name}", s.handleDeleteVariable)
	s.mux.HandleFunc("POST /api/variables/{name}/promote", s.handlePromoteVariable)

	// Onboarding & Environment Setup
	s.mux.HandleFunc("GET /api/setup/defaults", s.handleSetupDefaults)
	s.mux.HandleFunc("POST /api/setup/inspect-dir", s.handleSetupInspectDir)
	s.mux.HandleFunc("POST /api/setup/probe", s.handleSetupProbe)
	s.mux.HandleFunc("POST /api/setup/download-project", s.handleSetupDownloadProject)
	s.mux.HandleFunc("POST /api/setup/create-library", s.handleSetupCreateLibrary)
	s.mux.HandleFunc("POST /api/setup/install-env", s.handleSetupInstallEnv)
	s.mux.HandleFunc("POST /api/setup/upgrade-preview", s.handleSetupUpgradePreview)
	s.mux.HandleFunc("POST /api/setup/cancel", s.handleSetupCancel)
	s.mux.HandleFunc("POST /api/setup/complete", s.handleSetupComplete)

	// Library AI Context
	s.mux.HandleFunc("POST /api/libraries/init-context", s.handleLibraryInitContext)
	s.mux.HandleFunc("GET /api/libraries/status", s.handleLibrariesStatus)
	s.mux.HandleFunc("POST /api/libraries/{id}/adopt", s.handleLibraryAdopt)
	s.mux.HandleFunc("POST /api/libraries/{id}/update", s.handleLibraryUpdate)
	s.mux.HandleFunc("POST /api/libraries/{id}/transfer-files", s.handleTransferFiles)
	s.mux.HandleFunc("GET /api/libraries/resolve-source", s.handleResolveSource)
	s.mux.HandleFunc("GET /api/libraries/{id}/readme", s.handleLibraryReadme)
	s.mux.HandleFunc("GET /api/libraries/{id}/image", s.handleLibraryImage)
	s.mux.HandleFunc("POST /api/libraries/install-source", s.handleInstallSource)

	// Source control
	s.mux.HandleFunc("GET /api/git/status", s.handleGitOverview)
	s.mux.HandleFunc("GET /api/libraries/{id}/git/status", s.handleGitStatus)
	s.mux.HandleFunc("GET /api/libraries/{id}/git/diff", s.handleGitDiff)
	s.mux.HandleFunc("POST /api/libraries/{id}/git/commit", s.handleGitCommit)
	s.mux.HandleFunc("POST /api/libraries/{id}/git/fetch", s.handleGitFetch)
	s.mux.HandleFunc("POST /api/libraries/{id}/git/pull", s.handleGitPull)
	s.mux.HandleFunc("POST /api/libraries/{id}/git/push", s.handleGitPush)
	s.mux.HandleFunc("POST /api/libraries/{id}/git/sync", s.handleGitSync)

	// Explorer folders
	s.mux.HandleFunc("POST /api/libraries/{id}/folders", s.handleCreateFolder)
	s.mux.HandleFunc("GET /api/libraries/{id}/folders/contents", s.handleFolderContents)
	s.mux.HandleFunc("POST /api/libraries/{id}/folders/delete", s.handleDeleteFolder)

	// Renaming, moving, copying and deleting what is in a library
	s.mux.HandleFunc("GET /api/libraries/{id}/items/contents", s.handleItemContents)
	s.mux.HandleFunc("POST /api/libraries/{id}/items/delete", s.handleDeleteItem)
	s.mux.HandleFunc("POST /api/libraries/{id}/items/copy", s.handleCopyItem)
	s.mux.HandleFunc("POST /api/libraries/{id}/refactor/preview", s.handleRefactorPreview)
	s.mux.HandleFunc("POST /api/libraries/{id}/refactor/apply", s.handleRefactorApply)

	// Native OS Dialogs
	s.mux.HandleFunc("POST /api/dialogs/project", s.handleDialogProject)
	s.mux.HandleFunc("POST /api/dialogs/python", s.handleDialogPython)
	s.mux.HandleFunc("POST /api/dialogs/export-dir", s.handleDialogExportDir)

	// Native Frameless Window Controls
	s.mux.HandleFunc("POST /api/window/minimize", s.handleWindowMinimize)
	s.mux.HandleFunc("POST /api/window/toggle-maximize", s.handleWindowToggleMaximize)
	s.mux.HandleFunc("GET /api/window/state", s.handleWindowState)
	s.mux.HandleFunc("POST /api/window/close", s.handleWindowClose)

	// Render Cancellation, Scaffolding & Desktop Actions
	s.mux.HandleFunc("POST /api/render/cancel", s.handleCancelRender)
	s.mux.HandleFunc("GET /api/render/{id}/output", s.handleBuildOutput)
	s.mux.HandleFunc("POST /api/models/scaffold", s.handleScaffoldModel)
	s.mux.HandleFunc("POST /api/desktop/open-editor", s.handleDesktopOpenEditor)
	s.mux.HandleFunc("POST /api/desktop/reveal-file", s.handleDesktopRevealFile)
	s.mux.HandleFunc("POST /api/desktop/open-slicer", s.handleDesktopOpenSlicer)
	s.mux.HandleFunc("POST /api/desktop/open-url", s.handleDesktopOpenURL)

	// Models, Rendering, Exporting & Presets
	s.mux.HandleFunc("PUT /api/open-model", s.handleSetOpenModel)
	s.mux.HandleFunc("GET /api/models", s.handleListModels)
	s.mux.HandleFunc("GET /api/models/{id}", s.handleGetModel)
	s.mux.HandleFunc("POST /api/models/{id}/render", s.handleRenderModel)
	s.mux.HandleFunc("POST /api/models/{id}/close", s.handleCloseModel)
	s.mux.HandleFunc("POST /api/models/{id}/dynamic", s.handleDynamicModel)
	s.mux.HandleFunc("POST /api/models/{id}/export", s.handleExportModel)
	s.mux.HandleFunc("GET /api/models/{id}/presets", s.handleGetPresets)
	s.mux.HandleFunc("POST /api/models/{id}/presets", s.handleCreatePreset)
	s.mux.HandleFunc("PUT /api/models/{id}/presets/{key}", s.handleUpdatePreset)
	s.mux.HandleFunc("DELETE /api/models/{id}/presets/{key}/user-layer", s.handleRevertPreset)
	s.mux.HandleFunc("POST /api/models/{id}/presets/{key}/move-to-library", s.handleMovePresetToLibrary)
	s.mux.HandleFunc("PATCH /api/models/{id}/presets/{key}", s.handleRenamePreset)
	s.mux.HandleFunc("PUT /api/models/{id}/presets/{key}/verification", s.handleSetPresetVerification)
	s.mux.HandleFunc("DELETE /api/models/{id}/presets/{key}", s.handleDeletePreset)
	s.mux.HandleFunc("POST /api/models/{id}/presets/preferred", s.handleSetPreferredPreset)
	s.mux.HandleFunc("PUT /api/models/{id}/tags", s.handleSetModelTags)
	s.mux.HandleFunc("POST /api/models/{id}/update-defaults", s.handleUpdateModelDefaults)
	s.mux.HandleFunc("POST /api/models/{id}/rename", s.handleRenameModel)

	// AI Agent Skill
	s.mux.HandleFunc("GET /api/skills/status", s.handleSkillsStatus)
	s.mux.HandleFunc("POST /api/skills/install", s.handleSkillsInstall)
	s.mux.HandleFunc("POST /api/skills/install-custom", s.handleSkillsInstallCustom)
	s.mux.HandleFunc("POST /api/skills/custom/remove", s.handleSkillsRemoveCustom)
	s.mux.HandleFunc("GET /api/skills/download", s.handleSkillsDownload)
	s.mux.HandleFunc("POST /api/skills/dismiss-update", s.handleSkillsDismissUpdate)

	// slidercad-cli launcher
	s.mux.HandleFunc("GET /api/cli", s.handleCLIStatus)
	s.mux.HandleFunc("POST /api/cli/install", s.handleCLIInstall)

	// Diagnostics
	s.mux.HandleFunc("GET /api/diagnostics/report", s.handleDiagnosticsReport)
	s.mux.HandleFunc("POST /api/diagnostics/save", s.handleDiagnosticsSave)
	s.mux.HandleFunc("POST /api/diagnostics/open-folder", s.handleDiagnosticsOpenFolder)
	s.mux.HandleFunc("POST /api/diagnostics/page-error", s.handlePageError)
	s.mux.HandleFunc("POST /api/diagnostics/dismiss-crash", s.handleDismissCrash)

	// Release update notice
	s.mux.HandleFunc("GET /api/updates/status", s.handleUpdatesStatus)
	s.mux.HandleFunc("POST /api/updates/dismiss", s.handleUpdatesDismiss)

	// SSE for hot-reload
	s.mux.HandleFunc("GET /events", s.handleSSE)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		log.Printf("json encode error: %v", err)
	}
}

func writeError(w http.ResponseWriter, status int, code, message string) {
	writeWorkerError(w, status, code, message, worker.ErrorDetail{})
}

// writeWorkerError is writeError for a failure the worker reported, passing its traceback,
// plain-words summary, stage and the model's own output through to the UI.
func writeWorkerError(w http.ResponseWriter, status int, code, message string, detail worker.ErrorDetail) {
	payload := errorResponse{Code: code, Error: message, Stage: detail.Stage, Output: detail.Output}
	if strings.TrimSpace(detail.Traceback) != "" {
		payload.Traceback = detail.Traceback
	}
	if strings.TrimSpace(detail.Summary) != "" {
		payload.Summary = detail.Summary
	}
	writeJSON(w, status, payload)
}

// refusal is an error that names the HTTP answer it maps to, for checks made away from a handler.
type refusal struct {
	status  int
	code    string
	message string
}

func (e *refusal) Error() string { return e.message }

func refuse(status int, code, format string, args ...any) *refusal {
	return &refusal{status: status, code: code, message: fmt.Sprintf(format, args...)}
}

// writeFailure answers with the refusal err holds, or else with a 500 under the given code.
func writeFailure(w http.ResponseWriter, err error, code string) {
	var r *refusal
	if errors.As(err, &r) {
		writeError(w, r.status, r.code, r.message)
		return
	}
	writeError(w, http.StatusInternalServerError, code, err.Error())
}

// writeRequestError answers with why the worker did not do what it was asked: its own status and code
// when it refused, else the given code.
func writeRequestError(w http.ResponseWriter, err error, code string) {
	var failed *worker.RequestError
	if !errors.As(err, &failed) {
		writeFailure(w, err, code)
		return
	}
	writeWorkerError(w, failed.Status, cmp.Or(failed.Code, code), failed.Message, failed.ErrorDetail)
}

// writeCancelled answers a request whose work the user stopped, which is not a failure.
func writeCancelled(w http.ResponseWriter, message string) {
	writeJSON(w, http.StatusOK, cancelledResponse{Cancelled: true, Error: message})
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any, allowEmptyEOF bool) bool {
	r.Body = http.MaxBytesReader(w, r.Body, maxJSONBodyBytes)
	defer r.Body.Close()

	dec := json.NewDecoder(r.Body)
	err := dec.Decode(dst)
	if err == nil {
		return true
	}
	if allowEmptyEOF && errors.Is(err, io.EOF) {
		return true
	}
	var maxErr *http.MaxBytesError
	if errors.As(err, &maxErr) {
		writeError(w, http.StatusRequestEntityTooLarge, "body_too_large", "Request body exceeds 2 MiB limit")
		return false
	}
	writeError(w, http.StatusBadRequest, "invalid_json", "Invalid JSON body")
	return false
}

func (s *Server) broadcastSSE(eventName string, payload any) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return
	}
	msg := sseMessage{
		event: eventName,
		data:  string(raw),
		isLog: eventName == "setup-log",
	}

	s.sseMu.Lock()
	clients := make([]*sseClient, 0, len(s.sseClients))
	for c := range s.sseClients {
		clients = append(clients, c)
	}
	s.sseMu.Unlock()

	for _, c := range clients {
		c.push(msg)
	}
}

func (s *Server) handleSourceFileChanged(path string) {
	if s.shuttingDown.Load() {
		return
	}
	// Preset routes read cached schemas; drop them now rather than when the reload runs,
	// which may be queued behind a build.
	s.worker.InvalidateSchemas()
	// Fast warm reload (~20ms) keeps build123d/OCP loaded in memory. It queues behind any
	// running build or export, so it has no deadline: a busy worker must not be killed.
	if err := s.worker.Reload(context.Background()); err != nil {
		if s.shuttingDown.Load() {
			return
		}
		log.Printf("Warm reload after %s failed: %v", path, err)
		if !s.startWorkerReporting() {
			return
		}
	} else {
		log.Printf("Library file changed (%s) -> warm reloaded worker", cmp.Or(path, "several"))
	}
	s.broadcastSSE("file-changed", pathEvent{Path: path})
}

// startWorkerReporting starts a worker if none is running (it crashed, or was
// stopped) and reports whether one is. A failure is broadcast.
func (s *Server) startWorkerReporting() bool {
	if err := s.ensureWorkerRunning(); err != nil {
		if !s.shuttingDown.Load() {
			log.Printf("Worker start failed: %v", err)
			s.broadcastSSE("worker-error", workerErrorEvent{Error: err.Error()})
		}
		return false
	}
	return true
}

func (s *Server) broadcastFoldersChanged(path string) {
	s.broadcastSSE("folders-changed", pathEvent{Path: path})
}

// watchLibraries has the watcher report changes to the configured libraries. Call it before the worker
// reads them: nothing would report a file that was added after that and before the watch began. The
// caller holds libraryOpMu.
func (s *Server) watchLibraries() {
	if roots := s.cfgStore.Get().LibraryRoots(); len(roots) > 0 {
		if err := s.watcher.Watch(roots); err != nil {
			log.Printf("Not watching libraries: %v", err)
		}
	}
}

// holdLibraryFiles keeps the rest of the server off the libraries' files while a caller, who holds
// libraryOpMu, moves or deletes some of them. It returns what ends that.
//
// The watcher stops, as fsnotify holds a handle on every watched folder, which Windows then refuses to
// move. User presets are not matched up with models until the change is over and theirs are settled too.
func (s *Server) holdLibraryFiles() (release func()) {
	s.reconcileMu.Lock()
	s.reconcilePauses++
	s.reconcileMu.Unlock()
	s.watcher.Stop()
	return func() {
		s.watchLibraries()
		s.reconcileMu.Lock()
		s.reconcilePauses--
		s.reconcileEpoch++
		s.reconcileMu.Unlock()
	}
}

func (s *Server) handlePresetFileChanged(path string) {
	if s.shuttingDown.Load() {
		return
	}
	log.Printf("Presets file changed (%s)", cmp.Or(path, "several"))
	// A model may take its defaults from them. The worker notices by itself.
	s.worker.InvalidateSchemas()
	s.broadcastSSE("presets-changed", pathEvent{Path: path})
}

func (s *Server) handleVariablesFileChanged(path string) {
	if s.shuttingDown.Load() {
		return
	}
	log.Printf("Variables file changed (%s)", cmp.Or(path, "variables.json"))
	if s.varsStore != nil && (path == "" || config.SamePath(path, s.varsStore.Path())) {
		if err := s.varsStore.Reload(); err != nil {
			log.Printf("Variables reload error: %v", err)
		}
	}
	s.variablesChanged(path, false)
}

func (s *Server) variablesChanged(path string, presetsChanged bool) {
	s.worker.InvalidateSchemas()
	s.broadcastSSE("variables-changed", pathEvent{Path: path})
	if presetsChanged {
		s.broadcastSSE("presets-changed", pathEvent{Path: ""})
	}
}

func (s *Server) handleSSE(w http.ResponseWriter, r *http.Request) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeError(w, http.StatusInternalServerError, "streaming_unsupported", "streaming unsupported")
		return
	}

	rc := http.NewResponseController(w)
	_ = rc.SetWriteDeadline(time.Time{})

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")

	client := &sseClient{notify: make(chan struct{}, 1)}
	s.sseMu.Lock()
	s.sseClients[client] = struct{}{}
	s.sseMu.Unlock()

	defer func() {
		s.sseMu.Lock()
		delete(s.sseClients, client)
		s.sseMu.Unlock()

		client.close()
	}()

	seq := 0
	send := func(event, data string) error {
		seq++
		_, err := fmt.Fprintf(w, "id: %d\nevent: %s\ndata: %s\n\n", seq, event, data)
		return err
	}
	if send("connected", "{}") != nil {
		return
	}
	flusher.Flush()

	keepalive := time.NewTicker(s.sseKeepaliveTimeout)
	defer keepalive.Stop()

	drain := func() bool {
		for {
			batch := client.take()
			if len(batch) == 0 {
				return true
			}
			for _, msg := range batch {
				if send(msg.event, msg.data) != nil {
					return false
				}
			}
			flusher.Flush()
		}
	}

	ctx := r.Context()
	for {
		if !drain() {
			return
		}
		select {
		case <-ctx.Done():
			return
		case <-s.sseDone:
			return
		case <-client.notify:
			// drained at top of loop
		case <-keepalive.C:
			if !drain() {
				return
			}
			if _, err := fmt.Fprint(w, ": keepalive\n\n"); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// requireWorker starts the worker if it is not running, and writes the error and reports false
// when it cannot.
func (s *Server) requireWorker(w http.ResponseWriter) bool {
	if err := s.ensureWorkerRunning(); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return false
	}
	return true
}

// updateConfig applies change to the saved config, and writes the error and reports false when
// it cannot be saved.
func (s *Server) updateConfig(w http.ResponseWriter, change func(*config.Config)) (config.Config, bool) {
	cfg, err := s.cfgStore.Update(change)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return cfg, false
	}
	return cfg, true
}

func (s *Server) ensureWorkerRunning() error {
	running, _ := s.worker.Status()
	if running {
		return nil
	}
	if s.envUpgrading.Load() {
		return errEnvironmentUpgrading
	}
	cfg := s.cfgStore.Get()
	return s.worker.EnsureStarted(cfg.ResolvePython(), librarySpecs(cfg))
}
