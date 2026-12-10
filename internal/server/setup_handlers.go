package server

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/setup"
)

func (s *Server) beginSetupTask(parent context.Context) (context.Context, func(), error) {
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if s.setupCancel != nil {
		return nil, nil, errors.New("another setup task is already running")
	}
	ctx, cancel := context.WithCancel(parent)
	s.setupCancel = cancel
	cleanup := func() {
		cancel()
		s.setupMu.Lock()
		s.setupCancel = nil
		s.setupMu.Unlock()
	}
	return ctx, cleanup, nil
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
	target := setup.ExpandPath(req.TargetDir)
	if target == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "A target folder is required")
		return
	}

	ctx, cleanup, err := s.beginSetupTask(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, "setup_conflict", err.Error())
		return
	}
	defer cleanup()

	progress := s.downloadProgressBroadcaster()
	added, err := remote.DownloadArchive(ctx, remote.DownloadOptions{
		URL:       s.starterURL,
		TargetDir: target,
		Label:     "SliderCAD Models",
	}, progress)
	if err != nil {
		if errors.Is(err, context.Canceled) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "cancelled": true, "error": "Download cancelled"})
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "download_failed", err.Error())
		return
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
		"files_added":  added,
	})
}

// downloadProgressBroadcaster relays archive download progress to the
// frontend's setup-progress stream.
func (s *Server) downloadProgressBroadcaster() func(remote.DownloadProgress) {
	return func(p remote.DownloadProgress) {
		s.broadcastSSE("setup-progress", map[string]any{
			"task":             "download",
			"stage":            p.Stage,
			"message":          p.Message,
			"bytes_downloaded": p.BytesDownloaded,
			"total_bytes":      p.TotalBytes,
			"files_extracted":  p.FilesExtracted,
			"total_files":      p.TotalFiles,
		})
	}
}

func (s *Server) handleSetupInstallEnv(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LibraryRoots []string `json:"library_roots"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}

	ctx, cleanup, err := s.beginSetupTask(r.Context())
	if err != nil {
		writeError(w, http.StatusConflict, "setup_conflict", err.Error())
		return
	}
	defer cleanup()

	res, err := setup.InstallEnvironment(ctx, setup.InstallOptions{
		LibraryRoots: req.LibraryRoots,
		SDKFS:        s.sdkFS,
	}, func(ev setup.InstallEvent) {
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
	if err != nil {
		if errors.Is(err, context.Canceled) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": false, "cancelled": true, "error": "Installation cancelled"})
			return
		}
		writeError(w, http.StatusUnprocessableEntity, "install_failed", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":          true,
		"venv_dir":    res.VenvDir,
		"python_path": res.PythonPath,
		"candidate":   res.Candidate,
		"uv_path":     res.UVPath,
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
	dir := setup.ExpandPath(req.Path)
	if dir == "" || !filepath.IsAbs(dir) {
		writeError(w, http.StatusBadRequest, "invalid_path", "An absolute folder path is required")
		return
	}
	if err := rejectSymlinkTarget(dir); err != nil {
		writeLibraryContextError(w, err)
		return
	}
	if lib, readOnly := s.readOnlyLibraryForPath(dir); readOnly {
		writeError(w, http.StatusForbidden, "library_read_only", readOnlyMessage(lib))
		return
	}
	if st, err := os.Stat(dir); err == nil && !st.IsDir() {
		writeLibraryContextError(w, fmt.Errorf("%w: %s", errTargetNotDir, dir))
		return
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		writeError(w, http.StatusInternalServerError, "create_library_failed", err.Error())
		return
	}
	if err := writeExclusiveFile(filepath.Join(dir, "AGENTS.md"), []byte(libraryAgentsMD)); err != nil && !errors.Is(err, os.ErrExist) {
		writeError(w, http.StatusInternalServerError, "create_library_failed", err.Error())
		return
	}
	ensureWorkspaceContext(dir)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "info": setup.InspectProjectDir(dir)})
}

func (s *Server) readOnlyLibraryForPath(target string) (config.Library, bool) {
	resolvedTarget := resolvePathWithMissingTail(target)
	for _, lib := range s.cfgStore.Get().Libraries {
		if !lib.ReadOnly {
			continue
		}
		libPath := setup.ExpandPath(lib.Path)
		if libPath == "" {
			continue
		}
		resolvedRoot := resolvePathWithMissingTail(libPath)
		if isPathContainedInAny(resolvedTarget, []string{resolvedRoot}) {
			return lib, true
		}
	}
	return config.Library{}, false
}

func resolvePathWithMissingTail(path string) string {
	cur := filepath.Clean(path)
	var tail []string
	for {
		if real, err := filepath.EvalSymlinks(cur); err == nil {
			for i := len(tail) - 1; i >= 0; i-- {
				real = filepath.Join(real, tail[i])
			}
			return real
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return filepath.Clean(path)
		}
		tail = append(tail, filepath.Base(cur))
		cur = parent
	}
}

func (s *Server) handleSetupComplete(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Libraries  []config.Library `json:"libraries"`
		ExportDir  string           `json:"export_dir"`
		PythonPath string           `json:"python_path"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}

	libraries := config.NormalizeLibraries(req.Libraries)
	exportDir := setup.ExpandPath(req.ExportDir)
	pythonPath := setup.ExpandPath(req.PythonPath)

	// Keep python_path empty when it matches SliderCAD's auto-detected shared venv.
	// Explicit choices (such as a specific library .venv or conda env) are persisted so
	// reordering or removing libraries later never silently swaps the interpreter.
	if pythonPath != "" {
		if studioPy := setup.FindStudioVenvPython(); studioPy != "" && strings.EqualFold(filepath.Clean(pythonPath), filepath.Clean(studioPy)) {
			pythonPath = ""
		}
	}

	cfg, err := s.cfgStore.Update(func(c *config.Config) {
		c.Libraries = libraries
		c.ExportDir = exportDir
		c.PythonPath = pythonPath
		c.OnboardingCompleted = true
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}

	var workerErr error
	if roots := cfg.LibraryRoots(); len(roots) > 0 {
		workerErr = s.worker.ConfigureOrRestart(r.Context(), cfg.ResolvePython(), librarySpecs(cfg))
		if workerErr != nil {
			s.broadcastSSE("worker-error", map[string]string{"error": workerErr.Error()})
		}
		_ = s.watcher.Watch(roots)
	} else {
		s.watcher.Stop()
	}

	health, healthErr := s.worker.Health(r.Context())
	writeJSON(w, http.StatusOK, s.buildConfigResponse(cfg, health, workerErr, healthErr))
}
