package server

import (
	"context"
	"net/http"
	"runtime"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
)

// configResponse answers every request that reads or changes the config.
//
//ts:export
type configResponse struct {
	Config          config.Config `json:"config"`
	ResolvedPython  string        `json:"resolved_python"`
	NeedsOnboarding bool          `json:"needs_onboarding"`
	HasDesktop      bool          `json:"has_desktop"`
	// UpdatesCheckEnabled is check_for_updates with the mode's default applied.
	UpdatesCheckEnabled bool   `json:"updates_check_enabled"`
	OS                  string `json:"os"`
	Version             string `json:"version"`
	// ConfigError is why config.json could not be read at startup; gone once settings are saved again.
	ConfigError string `json:"config_error,omitempty"`
	// CorruptBackupPath is the copy kept of an unreadable config.json; absent if it could not be made.
	CorruptBackupPath string `json:"corrupt_backup_path,omitempty"`
	WorkerRunning     bool   `json:"worker_running"`
	WorkerError       string `json:"worker_error"`
	// PreviousCrash is set when the launch before this one ended unexpectedly, until dismissed.
	PreviousCrash *previousCrash `json:"previous_crash,omitempty"`
}

// buildConfigResponse describes cfg and the worker. workerErr is why the worker could not be
// started just now, if it was tried; otherwise its last error is reported.
func (s *Server) buildConfigResponse(cfg config.Config, workerErr error) configResponse {
	running, lastErr := s.worker.Status()
	if workerErr != nil {
		lastErr = workerErr.Error()
	}
	configErr := ""
	if err := s.cfgStore.LoadError(); err != nil {
		configErr = err.Error()
	}
	return configResponse{
		Config:              cfg,
		ResolvedPython:      cfg.ResolvePython(),
		NeedsOnboarding:     cfg.NeedsOnboarding(),
		HasDesktop:          s.hasDesktop(),
		UpdatesCheckEnabled: cfg.UpdatesCheckEnabled(s.hasDesktop()),
		OS:                  runtime.GOOS,
		Version:             s.Version(),
		ConfigError:         configErr,
		CorruptBackupPath:   s.cfgStore.CorruptBackupPath(),
		WorkerRunning:       running,
		WorkerError:         lastErr,
		PreviousCrash:       s.previousCrash(),
	}
}

// sameLibraries reports whether two library lists give the worker the same thing to serve.
func sameLibraries(a, b []config.Library) bool {
	return slices.EqualFunc(a, b, func(x, y config.Library) bool {
		return x.ID == y.ID && x.Name == y.Name && x.Path == y.Path && x.ReadOnly == y.ReadOnly
	})
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgStore.Get()
	writeJSON(w, http.StatusOK, s.buildConfigResponse(cfg, nil))
}

// configUpdate is the body of POST /api/config. A field left out keeps its value.
//
//ts:export
type configUpdate struct {
	Libraries         *[]libraryInput       `json:"libraries,omitempty"`
	PythonPath        *string               `json:"python_path,omitempty"`
	ExportDir         *string               `json:"export_dir,omitempty"`
	OnboardingSkipped *bool                 `json:"onboarding_skipped,omitempty"`
	EditorCommand     *string               `json:"editor_command,omitempty"`
	SlicerCommand     *string               `json:"slicer_command,omitempty"`
	ExportQuality     *config.ExportQuality `json:"export_quality,omitempty"`
	CheckForUpdates   *bool                 `json:"check_for_updates,omitempty"`
}

// appearanceUpdate is the body of POST /api/config/appearance. A field left out keeps its value.
//
//ts:export
type appearanceUpdate struct {
	Theme *string `json:"theme,omitempty"`
	// ThemeColors are the user's own accent colours, by theme id.
	ThemeColors  map[string]config.ThemeColors `json:"theme_colors,omitempty"`
	SectionStyle *config.SectionStyle          `json:"section_style,omitempty"`
}

// layoutsUpdate is the body of POST /api/config/layouts: all the user's layouts.
//
//ts:export
type layoutsUpdate struct {
	Layouts []config.Layout `json:"layouts"`
}

func (s *Server) applyConfigUpdate(c *config.Config, req configUpdate) {
	if req.Libraries != nil {
		c.Libraries = s.librariesFromInput(c.Libraries, *req.Libraries)
		if len(c.Libraries) > 0 {
			c.OnboardingCompleted = true
		}
	}
	if req.PythonPath != nil {
		c.PythonPath = config.ExpandPath(*req.PythonPath)
	}
	if req.ExportDir != nil {
		c.ExportDir = config.ExpandPath(*req.ExportDir)
	}
	if req.OnboardingSkipped != nil {
		c.OnboardingSkipped = *req.OnboardingSkipped
	}
	if req.EditorCommand != nil {
		c.EditorCommand = strings.TrimSpace(*req.EditorCommand)
	}
	if req.SlicerCommand != nil {
		c.SlicerCommand = strings.TrimSpace(*req.SlicerCommand)
	}
	if req.ExportQuality != nil {
		c.ExportQuality = *req.ExportQuality
	}
	if req.CheckForUpdates != nil {
		c.CheckForUpdates = req.CheckForUpdates
	}
}

func (s *Server) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	var req configUpdate
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.ExportQuality != nil {
		quality, ok := normalizeExportQuality(*req.ExportQuality)
		if !ok {
			writeError(w, http.StatusBadRequest, "invalid_export_quality", "Unsupported export quality")
			return
		}
		req.ExportQuality = &quality
	}

	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	prevCfg := s.cfgStore.Get()
	prevPython := prevCfg.ResolvePython()

	cfg, ok := s.updateConfig(w, func(c *config.Config) { s.applyConfigUpdate(c, req) })
	if !ok {
		return
	}
	if req.Libraries != nil {
		s.forgetPendingOrigins(cfg.Libraries)
	}

	libsChanged := !sameLibraries(prevCfg.Libraries, cfg.Libraries)
	pythonChanged := prevPython != cfg.ResolvePython() || prevCfg.PythonPath != cfg.PythonPath
	running, _ := s.worker.Status()
	shouldStartStoppedWorker := !running && len(cfg.Libraries) > 0 && (req.Libraries != nil || req.PythonPath != nil)

	if libsChanged || pythonChanged || shouldStartStoppedWorker {
		writeJSON(w, http.StatusOK, s.applyLibraries(r.Context(), cfg))
		return
	}
	writeJSON(w, http.StatusOK, s.buildConfigResponse(cfg, nil))
}

// applyLibraries points the worker and the file watcher at cfg's libraries
// after the list changed, ends a comparison made with the old ones, and
// returns the config response describing the result. The caller holds
// libraryOpMu.
func (s *Server) applyLibraries(ctx context.Context, cfg config.Config) configResponse {
	s.stopComparison()
	var workerErr error
	if len(cfg.LibraryRoots()) > 0 {
		s.watchLibraries()
		workerErr = s.worker.ConfigureOrRestart(ctx, cfg.ResolvePython(), librarySpecs(cfg))
	} else {
		if running, _ := s.worker.Status(); running {
			_, _ = s.worker.Configure(ctx, nil)
		}
		s.watcher.Stop()
	}
	if workerErr != nil {
		s.broadcastSSE("worker-error", workerErrorEvent{Error: workerErr.Error()})
	}
	return s.buildConfigResponse(cfg, workerErr)
}

// handleSaveAppearance saves how the app looks. A field left out keeps its value.
func (s *Server) handleSaveAppearance(w http.ResponseWriter, r *http.Request) {
	var req appearanceUpdate
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.SectionStyle != nil {
		style := *req.SectionStyle
		if style != config.SectionStyleFullWidth && style != config.SectionStyleCards {
			writeError(w, http.StatusBadRequest, "invalid_section_style", "Unsupported section style")
			return
		}
	}
	for _, colors := range req.ThemeColors {
		if !colors.Valid() {
			writeError(w, http.StatusBadRequest, "invalid_theme_color", "Colors must look like #1a2b3c")
			return
		}
	}
	if _, ok := s.updateConfig(w, func(c *config.Config) {
		if req.ThemeColors != nil {
			c.ThemeColors = req.ThemeColors
		}
		if req.Theme != nil {
			c.Theme = strings.TrimSpace(*req.Theme)
		}
		if req.SectionStyle != nil {
			c.SectionStyle = *req.SectionStyle
		}
	}); !ok {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSaveLayouts saves the user's own pane layouts, all of them at once.
func (s *Server) handleSaveLayouts(w http.ResponseWriter, r *http.Request) {
	var req layoutsUpdate
	if !decodeJSON(w, r, &req, false) {
		return
	}
	// A request without the list must not delete every layout.
	if req.Layouts == nil || !config.ValidLayouts(req.Layouts) {
		writeError(w, http.StatusBadRequest, "invalid_layouts", "Every layout needs an arrangement and a name of its own")
		return
	}
	if _, ok := s.updateConfig(w, func(c *config.Config) { c.Layouts = req.Layouts }); !ok {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
