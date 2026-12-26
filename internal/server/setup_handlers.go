package server

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"path/filepath"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/setup"
)

// beginSetupTask reserves the one slot for work that installs or downloads, or writes the error
// and reports false when it is taken. The context ends with the request or on cancelSetupTask;
// the caller defers cleanup.
func (s *Server) beginSetupTask(w http.ResponseWriter, r *http.Request) (ctx context.Context, cleanup func(), ok bool) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupCancel != nil {
		writeError(w, http.StatusConflict, "setup_conflict", "another setup task is already running")
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(r.Context())
	s.setupCancel = cancel
	cleanup = func() {
		cancel()
		s.setupMu.Lock()
		s.setupCancel = nil
		s.setupMu.Unlock()
	}
	return ctx, cleanup, true
}

func (s *Server) cancelSetupTask() bool {
	s.setupMu.Lock()
	cancel := s.setupCancel
	s.setupMu.Unlock()
	if cancel != nil {
		cancel()
		return true
	}
	return false
}

func (s *Server) handleSetupDefaults(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, setup.Defaults())
}

func (s *Server) handleSetupInspectDir(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	info := setup.InspectProjectDir(req.Path)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":   true,
		"info": info,
	})
}

func (s *Server) handleSetupProbe(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LibraryRoots []string `json:"library_roots"`
		PythonPath   string   `json:"python_path"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}

	res := setup.Probe(r.Context(), req.LibraryRoots, req.PythonPath)
	writeJSON(w, http.StatusOK, res)
}

// handleSetupDownloadProject downloads the official starter library into the
// chosen folder. What is downloaded is the server's decision, never the client's.
func (s *Server) handleSetupDownloadProject(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TargetDir string `json:"target_dir"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	target := config.ExpandPath(req.TargetDir)
	if !s.checkNewLibraryDir(w, target) {
		return
	}

	ctx, cleanup, ok := s.beginSetupTask(w, r)
	if !ok {
		return
	}
	defer cleanup()

	progress := s.libraryProgressBroadcaster("download")
	origin, err := s.downloadStarter(ctx, target, progress)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			writeCancelled(w, "Download cancelled")
			return
		}
		log.Printf("[setup] Starter library download failed: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "download_failed", err.Error())
		return
	}
	if origin != (config.LibraryOrigin{}) {
		s.rememberPendingOrigin(target, origin)
	}
	info := setup.InspectProjectDir(target)
	progress(remote.DownloadProgress{
		Stage:   "done",
		Message: fmt.Sprintf("Downloaded starter library (%d models found).", info.ModelCount),
	})
	ensureWorkspaceContext(info.Path)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"project_info": info,
	})
}

// msgEnvironmentBusy replaces uv's raw "Access is denied" when another process holds a file in
// the managed environment open.
const msgEnvironmentBusy = "Close other programs using SliderCAD's Python environment, then try again."

// errEnvironmentUpgrading is why no worker starts while the CAD packages are being upgraded.
var errEnvironmentUpgrading = errors.New("SliderCAD's Python environment is being upgraded; try again when it finishes")

// envOps are the environment operations the setup handlers run. Tests replace them; New installs
// the real ones.
type envOps struct {
	install        func(context.Context, setup.InstallOptions, func(setup.InstallEvent)) (setup.InstallResult, error)
	previewUpgrade func(context.Context, setup.InstallOptions) (setup.UpgradePreview, error)
	stopWorker     func()
	// restartWorker brings back a worker stopped for an upgrade. After a successful upgrade it
	// also reloads and tells the frontend to refresh.
	restartWorker func(upgraded bool, venvDir string)
}

func (s *Server) defaultEnvOps() envOps {
	return envOps{
		install:        setup.InstallEnvironment,
		previewUpgrade: setup.PreviewUpgrade,
		stopWorker:     s.worker.Stop,
		restartWorker: func(upgraded bool, venvDir string) {
			if upgraded {
				s.handlePyFileChanged(venvDir)
				return
			}
			s.startWorkerReporting(context.Background())
		},
	}
}

// handleSetupUpgradePreview reports what upgrading the CAD packages would change. A dry run
// touches no files, so the worker keeps running.
func (s *Server) handleSetupUpgradePreview(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LibraryRoots []string `json:"library_roots"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	ctx, cleanup, ok := s.beginSetupTask(w, r)
	if !ok {
		return
	}
	defer cleanup()

	preview, err := s.envOps.previewUpgrade(ctx, setup.InstallOptions{LibraryRoots: req.LibraryRoots})
	if err != nil {
		if errors.Is(err, context.Canceled) {
			writeCancelled(w, "Preview cancelled")
			return
		}
		log.Printf("[setup] Upgrade preview failed: %v", err)
		writeError(w, http.StatusUnprocessableEntity, "upgrade_preview_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"has_updates":   preview.HasUpdates,
		"summary_lines": preview.SummaryLines,
	})
}

// workerUsesManagedVenv reports whether the worker runs, or would run after a restart, from
// SliderCAD's managed environment and so keeps files in it open.
func (s *Server) workerUsesManagedVenv() bool {
	venvDir, err := config.StudioVenvDir()
	if err != nil {
		return false
	}
	return s.workerPythonInside(venvDir)
}

func (s *Server) handleSetupInstallEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LibraryRoots []string `json:"library_roots"`
		Upgrade      bool     `json:"upgrade"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}

	ctx, cleanup, ok := s.beginSetupTask(w, r)
	if !ok {
		return
	}
	defer cleanup()

	// On Windows a running worker has OCP's .pyd files loaded, and uv cannot replace them.
	workerStopped := false
	if req.Upgrade && s.workerUsesManagedVenv() {
		// Set first, so a request arriving now cannot start the worker again behind the stop.
		s.envUpgrading.Store(true)
		s.envOps.stopWorker()
		workerStopped = true
	}

	log.Printf("[setup] Installing the Python environment (upgrade: %t)", req.Upgrade)
	res, err := s.envOps.install(ctx, setup.InstallOptions{
		LibraryRoots: req.LibraryRoots,
		SDKFS:        s.sdkFS,
		Upgrade:      req.Upgrade,
	}, func(ev setup.InstallEvent) {
		// A failed install is a common reason to report a bug, so its output goes to the log too.
		for _, line := range []string{ev.Message, ev.LogLine} {
			if line != "" {
				log.Printf("[setup] %s", line)
			}
		}
		if ev.Message != "" {
			s.broadcastSSE("setup-progress", map[string]any{
				"task":    "install",
				"stage":   ev.Stage,
				"message": ev.Message,
			})
		}
		if ev.LogLine != "" {
			s.broadcastSSE("setup-log", map[string]any{
				"task":  "install",
				"stage": ev.Stage,
				"line":  ev.LogLine,
			})
		}
	})
	// Before answering, so the next request sees the worker as it is now. It comes back after a
	// failed upgrade too, running whatever versions are still installed.
	if workerStopped {
		s.envUpgrading.Store(false)
		venvDir, _ := config.StudioVenvDir()
		s.envOps.restartWorker(err == nil, venvDir)
	}
	if err != nil {
		if errors.Is(err, context.Canceled) {
			writeCancelled(w, "Installation cancelled")
			return
		}
		log.Printf("[setup] Installation failed: %v", err)
		if req.Upgrade && setup.IsLockedFileError(err) {
			writeError(w, http.StatusUnprocessableEntity, "environment_busy", msgEnvironmentBusy)
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "install_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"python_path": res.PythonPath,
	})
}

func (s *Server) handleSetupCancel(w http.ResponseWriter, r *http.Request) {
	cancelled := s.cancelSetupTask()
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"cancelled": cancelled,
	})
}

// handleSetupCreateLibrary creates a folder for the user's own models, with an AGENTS.md telling
// agents to put new work there. An existing folder is reused and its AGENTS.md is never replaced.
func (s *Server) handleSetupCreateLibrary(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	dir := config.ExpandPath(req.Path)
	if !s.checkNewLibraryDir(w, dir) {
		return
	}
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		writeError(w, http.StatusConflict, "target_not_dir", "not a directory: "+dir)
		return
	}
	err := os.MkdirAll(dir, 0o755)
	if err == nil {
		err = writeExclusiveFile(filepath.Join(dir, "AGENTS.md"), []byte(libraryAgentsMD))
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		writeError(w, http.StatusInternalServerError, "create_library_failed", err.Error())
		return
	}
	ensureWorkspaceContext(dir)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "info": setup.InspectProjectDir(dir)})
}

// checkNewLibraryDir vets a folder the server is about to fill, answering the
// request itself when it is unusable: it must be absolute, free of symlinks
// (also in its ancestors), and not inside a read-only library.
func (s *Server) checkNewLibraryDir(w http.ResponseWriter, dir string) bool {
	if dir == "" || !filepath.IsAbs(dir) {
		writeError(w, http.StatusBadRequest, "invalid_path", "An absolute folder path is required")
		return false
	}
	if err := rejectSymlinkTarget(dir); err != nil {
		writeFailure(w, err, "scaffold_failed")
		return false
	}
	if lib, readOnly := s.readOnlyLibraryForPath(dir); readOnly {
		writeError(w, http.StatusForbidden, "library_read_only", readOnlyMessage(lib))
		return false
	}
	return true
}

// readOnlyLibraryForPath finds the read-only library target is in, or would be once created.
func (s *Server) readOnlyLibraryForPath(target string) (config.Library, bool) {
	resolvedTarget := resolvePathWithMissingTail(target)
	for _, lib := range s.cfgStore.Get().Libraries {
		if !lib.ReadOnly {
			continue
		}
		libPath := config.ExpandPath(lib.Path)
		if libPath != "" && isPathInside(resolvedTarget, resolvePathWithMissingTail(libPath)) {
			return lib, true
		}
	}
	return config.Library{}, false
}

// resolvePathWithMissingTail follows the links in as much of path as exists.
func resolvePathWithMissingTail(path string) string {
	cur, tail := filepath.Clean(path), ""
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			return filepath.Join(real, tail)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(path)
		}
		cur, tail = parent, filepath.Join(filepath.Base(cur), tail)
	}
}

func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Libraries  []libraryInput `json:"libraries"`
		ExportDir  string         `json:"export_dir"`
		PythonPath string         `json:"python_path"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}

	exportDir := config.ExpandPath(req.ExportDir)
	pythonPath := config.ExpandPath(req.PythonPath)

	// Keep python_path empty when it matches SliderCAD's auto-detected shared venv.
	// Explicit choices (such as a specific library .venv or conda env) are persisted so
	// reordering or removing libraries later never silently swaps the interpreter.
	if config.SamePath(pythonPath, config.StudioVenvPython()) {
		pythonPath = ""
	}

	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	cfg, ok := s.updateConfig(w, func(c *config.Config) {
		c.Libraries = s.librariesFromInput(c.Libraries, req.Libraries)
		c.ExportDir = exportDir
		c.PythonPath = pythonPath
		c.OnboardingCompleted = true
	})
	if !ok {
		return
	}
	s.clearPendingOrigins()
	writeJSON(w, http.StatusOK, s.applyLibraries(r.Context(), cfg))
}
