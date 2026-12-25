package server

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"math"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/setup"
	"github.com/slidercad/slidercad/internal/worker"
)

var (
	validLibraryIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
	windowsReservedNames  = map[string]bool{
		"CON": true, "PRN": true, "AUX": true, "NUL": true,
		"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
		"COM6": true, "COM7": true, "COM8": true, "COM9": true,
		"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
		"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
	}
)

// Messages for handlers that only work in the desktop app (see requireDesktop).
const (
	msgDialogsUnavailable        = "Native dialogs are unavailable in server mode"
	msgDesktopActionsUnavailable = "Desktop actions are unavailable in server mode"
)

type configResponse struct {
	Config          config.Config `json:"config"`
	ResolvedPython  string        `json:"resolved_python"`
	NeedsOnboarding bool          `json:"needs_onboarding"`
	HasDesktop      bool          `json:"has_desktop"`
	// UpdatesCheckEnabled is check_for_updates with the mode's default applied.
	UpdatesCheckEnabled bool                   `json:"updates_check_enabled"`
	OS                  string                 `json:"os"`
	Version             string                 `json:"version"`
	ConfigError         string                 `json:"config_error,omitempty"`
	CorruptBackupPath   string                 `json:"corrupt_backup_path,omitempty"`
	WorkerRunning       bool                   `json:"worker_running"`
	WorkerStarting      bool                   `json:"worker_starting"`
	WorkerError         string                 `json:"worker_error"`
	Health              *worker.HealthResponse `json:"health,omitempty"`
	HealthError         string                 `json:"health_error,omitempty"`
}

func (s *Server) buildConfigResponse(cfg config.Config, health *worker.HealthResponse, workerErr, healthErr error) configResponse {
	if cfg.Theme == "" {
		cfg.Theme = config.DefaultTheme
	}
	running, lastErr := s.worker.Status()
	if workerErr != nil {
		lastErr = workerErr.Error()
	}
	healthErrStr := ""
	if healthErr != nil {
		healthErrStr = healthErr.Error()
	}
	cfgErrStr := ""
	if loadErr := s.cfgStore.LoadError(); loadErr != nil {
		cfgErrStr = loadErr.Error()
	}
	return configResponse{
		Config:              cfg,
		ResolvedPython:      cfg.ResolvePython(),
		NeedsOnboarding:     cfg.NeedsOnboarding(),
		HasDesktop:          s.hasDesktop(),
		UpdatesCheckEnabled: cfg.UpdatesCheckEnabled(s.hasDesktop()),
		OS:                  runtime.GOOS,
		Version:             s.Version(),
		ConfigError:         cfgErrStr,
		CorruptBackupPath:   s.cfgStore.CorruptBackupPath(),
		WorkerRunning:       running,
		WorkerStarting:      s.worker.Starting(),
		WorkerError:         lastErr,
		Health:              health,
		HealthError:         healthErrStr,
	}
}

func librariesEqual(a, b []config.Library) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i].ID != b[i].ID || a[i].Name != b[i].Name || a[i].Path != b[i].Path {
			return false
		}
	}
	return true
}

func extractModelID(w http.ResponseWriter, r *http.Request) (string, bool) {
	modelID := r.PathValue("id")
	if modelID == "" || len(modelID) > 256 {
		writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
		return "", false
	}
	for i := 0; i < len(modelID); i++ {
		if modelID[i] < 32 || modelID[i] == 127 {
			writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
			return "", false
		}
	}
	if strings.ContainsAny(modelID, `\:`) {
		writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
		return "", false
	}
	if strings.HasPrefix(modelID, "/") || strings.HasSuffix(modelID, "/") || strings.Contains(modelID, "//") {
		writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
		return "", false
	}
	parts := strings.Split(modelID, "/")
	if len(parts) < 2 {
		writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
		return "", false
	}
	if !validLibraryIDPattern.MatchString(parts[0]) || parts[0] == "." || parts[0] == ".." {
		writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
		return "", false
	}
	for _, seg := range parts {
		if seg == "" || seg == "." || seg == ".." {
			writeError(w, http.StatusBadRequest, "invalid_model_id", "Invalid model id")
			return "", false
		}
	}
	return modelID, true
}

func isWindowsReservedDeviceName(name string) bool {
	head, _, _ := strings.Cut(name, ".")
	switch strings.ToUpper(head) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func sanitizeExportStem(raw, fallback string) string {
	normalized := strings.ReplaceAll(strings.TrimSpace(raw), "\\", "/")
	if idx := strings.LastIndex(normalized, "/"); idx >= 0 {
		normalized = normalized[idx+1:]
	}
	base := strings.TrimSpace(normalized)
	lower := strings.ToLower(base)
	for _, ext := range []string{".step", ".stp", ".stl", ".3mf"} {
		if strings.HasSuffix(lower, ext) {
			base = base[:len(base)-len(ext)]
			break
		}
	}
	base = strings.TrimSpace(base)
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	clean := strings.Trim(b.String(), "._- ")
	if len(clean) > 120 {
		clean = strings.TrimRight(clean[:120], "._- ")
	}
	if clean == "" {
		return fallback
	}
	if isWindowsReservedDeviceName(clean) {
		clean = "export_" + clean
		if len(clean) > 120 {
			clean = strings.TrimRight(clean[:120], "._- ")
		}
	}
	return clean
}

func fallbackStemFromID(modelID string) string {
	s := strings.TrimSpace(modelID)
	if idx := strings.LastIndex(s, "/"); idx >= 0 {
		s = s[idx+1:]
	}
	return sanitizeExportStem(s, "model")
}

func isValidExportFormat(fmtName string) bool {
	switch fmtName {
	case "step", "stp", "stl", "3mf":
		return true
	default:
		return false
	}
}

func validateExportQuality(quality string, lin, ang *float64) (string, error) {
	q := strings.ToLower(strings.TrimSpace(quality))
	if q == "" {
		q = "standard"
	}
	switch q {
	case "draft", "standard", "fine":
		return q, nil
	case "custom":
		if lin == nil || ang == nil {
			return "", fmt.Errorf("custom export quality requires linear_deflection and angular_deflection")
		}
		if math.IsNaN(*lin) || math.IsInf(*lin, 0) || math.IsNaN(*ang) || math.IsInf(*ang, 0) {
			return "", fmt.Errorf("custom export deflection values must be finite")
		}
		if *lin < 1e-5 || *lin > 10.0 || *ang < 1e-3 || *ang > 3.15 {
			return "", fmt.Errorf("custom export deflection values out of allowed range")
		}
		return q, nil
	default:
		return "", fmt.Errorf("unsupported export quality %q", quality)
	}
}

func (s *Server) handleGetConfig(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgStore.Get()
	writeJSON(w, http.StatusOK, s.buildConfigResponse(cfg, nil, nil, nil))
}

func (s *Server) handleSaveConfig(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Libraries         *[]libraryInput `json:"libraries"`
		PythonPath        *string         `json:"python_path"`
		ExportDir         *string         `json:"export_dir"`
		Theme             *string         `json:"theme"`
		PresetSaveScope   *string         `json:"preset_save_scope"`
		OnboardingSkipped *bool           `json:"onboarding_skipped"`
		EditorCommand     *string         `json:"editor_command"`
		SlicerCommand     *string         `json:"slicer_command"`
		ExportQuality     *string         `json:"export_quality"`
		CheckForUpdates   *bool           `json:"check_for_updates"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}

	if req.ExportQuality != nil {
		q := strings.ToLower(strings.TrimSpace(*req.ExportQuality))
		if q != "" && q != "draft" && q != "standard" && q != "fine" && q != "custom" {
			writeError(w, http.StatusBadRequest, "invalid_export_quality", "Unsupported export quality")
			return
		}
	}

	s.libraryOpMu.Lock()
	defer s.libraryOpMu.Unlock()
	prevCfg := s.cfgStore.Get()
	prevPython := prevCfg.ResolvePython()

	cfg, err := s.cfgStore.Update(func(c *config.Config) {
		if req.Libraries != nil {
			libs := s.librariesFromInput(c.Libraries, *req.Libraries)
			c.Libraries = libs
			if len(libs) > 0 {
				c.OnboardingCompleted = true
			}
		}
		if req.PythonPath != nil {
			c.PythonPath = setup.ExpandPath(*req.PythonPath)
		}
		if req.ExportDir != nil {
			c.ExportDir = setup.ExpandPath(*req.ExportDir)
		}
		if req.Theme != nil {
			t := strings.TrimSpace(*req.Theme)
			if t == "" {
				t = config.DefaultTheme
			}
			c.Theme = t
		}
		if req.PresetSaveScope != nil {
			scope := strings.TrimSpace(*req.PresetSaveScope)
			if scope == "library" || scope == "user" {
				c.PresetSaveScope = scope
			}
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
			q := strings.ToLower(strings.TrimSpace(*req.ExportQuality))
			if q == "" {
				q = "standard"
			}
			c.ExportQuality = q
		}
		if req.CheckForUpdates != nil {
			v := *req.CheckForUpdates
			c.CheckForUpdates = &v
		}
	})
	if err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	if req.Libraries != nil {
		s.forgetPendingOrigins(cfg.Libraries)
	}

	libsChanged := !librariesEqual(prevCfg.Libraries, cfg.Libraries)
	pythonChanged := prevPython != cfg.ResolvePython() || prevCfg.PythonPath != cfg.PythonPath
	runningBefore, _ := s.worker.Status()
	shouldStartStoppedWorker := !runningBefore && len(cfg.Libraries) > 0 && (req.Libraries != nil || req.PythonPath != nil)

	if libsChanged || pythonChanged || shouldStartStoppedWorker {
		writeJSON(w, http.StatusOK, s.applyLibraries(r.Context(), cfg))
		return
	}
	var health *worker.HealthResponse
	var healthErr error
	if runningBefore {
		health, healthErr = s.worker.Health(r.Context())
	}
	writeJSON(w, http.StatusOK, s.buildConfigResponse(cfg, health, nil, healthErr))
}

// applyLibraries points the worker and the file watcher at cfg's libraries
// after the list changed, and returns the config response describing the
// result. The caller holds libraryOpMu.
func (s *Server) applyLibraries(ctx context.Context, cfg config.Config) configResponse {
	var workerErr error
	if roots := cfg.LibraryRoots(); len(roots) > 0 {
		workerErr = s.worker.ConfigureOrRestart(ctx, cfg.ResolvePython(), librarySpecs(cfg))
		_ = s.watcher.Watch(roots)
	} else {
		if running, _ := s.worker.Status(); running {
			_, _ = s.worker.Configure(ctx, []worker.LibrarySpec{})
		}
		s.watcher.Stop()
	}
	if workerErr != nil {
		s.broadcastSSE("worker-error", map[string]string{"error": workerErr.Error()})
	}
	var health *worker.HealthResponse
	var healthErr error
	if running, _ := s.worker.Status(); running {
		health, healthErr = s.worker.Health(ctx)
	}
	return s.buildConfigResponse(cfg, health, workerErr, healthErr)
}

// handleSaveAppearance saves how the app looks. A field left out keeps its value.
func (s *Server) handleSaveAppearance(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Theme        *string                       `json:"theme"`
		ThemeColors  map[string]config.ThemeColors `json:"theme_colors"`
		SectionStyle *string                       `json:"section_style"`
	}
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
	if _, err := s.cfgStore.Update(func(c *config.Config) {
		if req.ThemeColors != nil {
			c.ThemeColors = req.ThemeColors
		}
		if req.Theme != nil {
			c.Theme = strings.TrimSpace(*req.Theme)
			if c.Theme == "" {
				c.Theme = config.DefaultTheme
			}
		}
		if req.SectionStyle != nil {
			c.SectionStyle = *req.SectionStyle
		}
	}); err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleSaveLayouts saves the user's own pane layouts, all of them at once.
func (s *Server) handleSaveLayouts(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Layouts []config.Layout `json:"layouts"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if !config.ValidLayouts(req.Layouts) {
		writeError(w, http.StatusBadRequest, "invalid_layouts", "Every layout needs an arrangement and a name of its own")
		return
	}
	if _, err := s.cfgStore.Update(func(c *config.Config) { c.Layouts = req.Layouts }); err != nil {
		writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	running, lastErr := s.worker.Status()
	starting := s.worker.Starting()
	if starting || !running {
		writeJSON(w, http.StatusOK, map[string]any{
			"version":         s.Version(),
			"worker_running":  running,
			"worker_starting": starting,
			"worker_error":    lastErr,
			"health":          nil,
			"health_error":    "",
		})
		return
	}

	health, healthErr := s.worker.Health(r.Context())
	healthErrStr := ""
	if healthErr != nil {
		healthErrStr = healthErr.Error()
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"version":         s.Version(),
		"worker_running":  running,
		"worker_starting": false,
		"worker_error":    lastErr,
		"health":          health,
		"health_error":    healthErrStr,
	})
}

func nearestExistingDir(p string) string {
	cur := setup.ExpandPath(p)
	for cur != "" {
		if info, err := os.Stat(cur); err == nil {
			if info.IsDir() {
				return cur
			}
			cur = filepath.Dir(cur)
			continue
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
		cur = parent
	}
	if home, err := os.UserHomeDir(); err == nil {
		return home
	}
	return ""
}

func firstLibraryPath(cfg config.Config) string {
	if len(cfg.Libraries) > 0 {
		return cfg.Libraries[0].Path
	}
	return ""
}

func isDialogCancelError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(strings.TrimSpace(err.Error()))
	switch msg {
	case "cancelled", "canceled", "cancelled by user", "canceled by user":
		return true
	}
	return strings.Contains(msg, "cancelled by user") ||
		strings.Contains(msg, "canceled by user") ||
		strings.Contains(msg, "user cancelled") ||
		strings.Contains(msg, "user canceled") ||
		strings.HasSuffix(msg, ": cancelled") ||
		strings.HasSuffix(msg, ": canceled")
}

func (s *Server) handleDialogProject(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgDialogsUnavailable) {
		return
	}
	var req struct {
		Current string `json:"current"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	startDir := strings.TrimSpace(req.Current)
	if startDir == "" {
		startDir = firstLibraryPath(s.cfgStore.Get())
	}
	if startDir == "" {
		// Libraries SliderCAD downloads or scaffolds land here, so with nothing better to
		// go on it is where the next one most likely belongs. Without this the picker
		// opened wherever the OS last left it, which contradicted where setup had just put
		// the starter library.
		startDir = config.DefaultWorkspaceDir()
	}
	startDir = nearestExistingDir(startDir)
	dir, err := s.dialogs.ChooseDirectory("Select Model Library Folder", startDir)
	if err != nil {
		if isDialogCancelError(err) {
			writeJSON(w, http.StatusOK, map[string]any{
				"path":      "",
				"cancelled": true,
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":      dir,
		"cancelled": dir == "",
	})
}

func (s *Server) handleDialogPython(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgDialogsUnavailable) {
		return
	}
	var req struct {
		Current string `json:"current"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	startDir := strings.TrimSpace(req.Current)
	if startDir == "" {
		startDir = firstLibraryPath(s.cfgStore.Get())
	}
	startDir = nearestExistingDir(startDir)
	p, err := s.dialogs.ChooseFile("Select Python Interpreter", startDir)
	if err != nil {
		if isDialogCancelError(err) {
			writeJSON(w, http.StatusOK, map[string]any{
				"path":      "",
				"cancelled": true,
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":      p,
		"cancelled": p == "",
	})
}

func (s *Server) handleDialogExportDir(w http.ResponseWriter, r *http.Request) {
	if !s.requireDesktop(w, msgDialogsUnavailable) {
		return
	}
	var req struct {
		Current string `json:"current"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	cfg := s.cfgStore.Get()
	startDir := strings.TrimSpace(req.Current)
	if startDir == "" {
		startDir = cfg.ExportDir
	}
	startDir = nearestExistingDir(startDir)
	dir, err := s.dialogs.ChooseDirectory("Select Default Export Folder", startDir)
	if err != nil {
		if isDialogCancelError(err) {
			writeJSON(w, http.StatusOK, map[string]any{
				"path":      "",
				"cancelled": true,
			})
			return
		}
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"path":      dir,
		"cancelled": dir == "",
	})
}

func (s *Server) handleWindowMinimize(w http.ResponseWriter, r *http.Request) {
	if win := s.getWindow(); win != nil {
		win.Minimise()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleWindowToggleMaximize(w http.ResponseWriter, r *http.Request) {
	maximized := false
	if win := s.getWindow(); win != nil {
		maximized = win.ToggleMaximise()
	}
	writeJSON(w, http.StatusOK, map[string]any{"maximized": maximized})
}

func (s *Server) handleWindowState(w http.ResponseWriter, r *http.Request) {
	maximized := false
	if win := s.getWindow(); win != nil {
		maximized = win.IsMaximised()
	}
	writeJSON(w, http.StatusOK, map[string]any{"maximized": maximized})
}

func (s *Server) handleWindowClose(w http.ResponseWriter, r *http.Request) {
	if win := s.getWindow(); win != nil {
		win.Close()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleCancelRender(w http.ResponseWriter, r *http.Request) {
	if err := s.worker.CancelAndRestart(r.Context()); err != nil {
		if err.Error() == "python interpreter not configured" {
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":        true,
				"cancelled": false,
			})
			return
		}
		writeError(w, http.StatusBadGateway, "worker_cancel_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"cancelled": true,
	})
}

func defaultDemoTargetDir() (string, error) {
	baseDir := config.DefaultWorkspaceDir()
	if strings.TrimSpace(baseDir) == "" {
		return "", fmt.Errorf("cannot determine home directory for demo library")
	}
	if st, err := os.Stat(baseDir); err == nil {
		if !st.IsDir() {
			return "", fmt.Errorf("%w: %s", errTargetNotDir, baseDir)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	for i := 1; i <= 1000; i++ {
		name := "demo"
		if i > 1 {
			name = fmt.Sprintf("demo-%d", i)
		}
		cand := filepath.Join(baseDir, name)
		st, statErr := os.Lstat(cand)
		if errors.Is(statErr, fs.ErrNotExist) {
			return cand, nil
		}
		if statErr != nil {
			return "", statErr
		}
		if !fsutil.IsLink(cand, st) && st.IsDir() {
			if entries, rerr := os.ReadDir(cand); rerr == nil && len(entries) == 0 {
				return cand, nil
			}
		}
	}
	return "", fmt.Errorf("could not find an available demo folder under %s", baseDir)
}

var (
	errSymlinkNotAllowed = errors.New("refusing to write through symlink")
	errTargetNotDir      = errors.New("not a directory")
)

func rejectSymlinkTarget(target string) error {
	cur := filepath.Clean(target)
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if fsutil.IsLink(cur, info) {
				return fmt.Errorf("%w: %s", errSymlinkNotAllowed, cur)
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil
		}
		cur = parent
	}
}

func ensureNoSymlinkTree(root, outPath string) error {
	if err := rejectSymlinkTarget(root); err != nil {
		return err
	}
	rel, err := filepath.Rel(root, outPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if fsutil.IsLink(cur, info) {
			return fmt.Errorf("%w: %s", errSymlinkNotAllowed, cur)
		}
	}
	return nil
}

func copyEmbeddedFS(src fs.FS, targetDir string) error {
	if err := rejectSymlinkTarget(targetDir); err != nil {
		return err
	}
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return err
	}
	return fs.WalkDir(src, ".", func(rel string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if rel == "." {
			return nil
		}
		dstPath := filepath.Join(targetDir, filepath.FromSlash(rel))
		if err := ensureNoSymlinkTree(targetDir, dstPath); err != nil {
			return err
		}
		if d.IsDir() {
			return os.MkdirAll(dstPath, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(dstPath), 0o755); err != nil {
			return err
		}
		data, err := fs.ReadFile(src, rel)
		if err != nil {
			return err
		}
		return os.WriteFile(dstPath, data, 0o644)
	})
}

func validateScaffoldModelName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if strings.HasSuffix(strings.ToLower(name), ".py") {
		name = strings.TrimSpace(name[:len(name)-3])
	}
	if name == "" || len(name) > 64 {
		return "", fmt.Errorf("Model name must be 1–64 characters.")
	}
	if name == "." || name == ".." || strings.HasPrefix(name, ".") || strings.HasSuffix(name, ".") {
		return "", fmt.Errorf("Model name cannot start or end with a dot.")
	}
	if strings.Contains(name, "..") {
		return "", fmt.Errorf("Model name cannot contain '..'.")
	}
	hasAlphaNum := false
	for _, r := range name {
		if r < 32 || r == 127 {
			return "", fmt.Errorf("Model name contains control characters.")
		}
		if strings.ContainsRune(`/\\:*?"<>|`, r) {
			return "", fmt.Errorf("Model name cannot contain path separators or OS-reserved characters (/ \\ : * ? \" < > |).")
		}
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') {
			hasAlphaNum = true
		}
	}
	if !hasAlphaNum {
		return "", fmt.Errorf("Model name must include at least one letter or number.")
	}
	if strings.HasPrefix(name, "_") {
		return "", fmt.Errorf("Model name cannot start with '_' (ignored by model discovery).")
	}
	if name == "setup" {
		return "", fmt.Errorf("Model name cannot be 'setup' (ignored by model discovery).")
	}
	// New models get their own folder at the library root, so a name discovery skips there
	// would create a model nobody can see.
	if setup.SkippedByDiscovery(name, true) {
		return "", fmt.Errorf("Model name %q is reserved (SliderCAD does not list folders with that name at a library root).", name)
	}
	baseUpper := strings.ToUpper(strings.SplitN(name, ".", 2)[0])
	if windowsReservedNames[baseUpper] {
		return "", fmt.Errorf("Model name %q is a reserved Windows filename.", name)
	}
	return name, nil
}

// starterDeclarations renders the module-level declarations a starter model
// needs. Defaults are left out.
func starterDeclarations(role string) string {
	var b strings.Builder
	if role == "component" || role == "spec" {
		fmt.Fprintf(&b, "__role__ = %q\n", role)
	}
	if b.Len() == 0 {
		return ""
	}
	return "\n" + b.String()
}

func splitIdentifierWords(name string) []string {
	var words []string
	var cur []rune
	runes := []rune(name)
	isLower := func(r rune) bool { return r >= 'a' && r <= 'z' }
	isUpper := func(r rune) bool { return r >= 'A' && r <= 'Z' }
	isDigit := func(r rune) bool { return r >= '0' && r <= '9' }
	isAlphaNum := func(r rune) bool { return isLower(r) || isUpper(r) || isDigit(r) }

	flush := func() {
		if len(cur) > 0 {
			words = append(words, string(cur))
			cur = cur[:0]
		}
	}
	for i, r := range runes {
		if !isAlphaNum(r) {
			flush()
			continue
		}
		if len(cur) > 0 && isUpper(r) {
			prev := cur[len(cur)-1]
			nextIsLower := i+1 < len(runes) && isLower(runes[i+1])
			if isLower(prev) || isDigit(prev) || (isUpper(prev) && nextIsLower) {
				flush()
			}
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

// toFileIdentifier is the file name as it appears in Python names, matching
// the worker's identifier_stem: characters a name cannot hold become underscores.
func toFileIdentifier(name string) string {
	return strings.Map(func(r rune) rune {
		if r == '_' || r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' {
			return r
		}
		return '_'
	}, name)
}

// titleWords splits a model name into capitalised words: "cable_clip" and "CableClip" both
// give ["Cable", "Clip"].
func titleWords(name string) []string {
	var out []string
	for _, w := range splitIdentifierWords(name) {
		if w != "" {
			out = append(out, strings.ToUpper(w[:1])+strings.ToLower(w[1:]))
		}
	}
	return out
}

// toDisplayName gives a model name as people read it ("Cable Clip"), for the text a new model
// shows in the app: its description and its part's label.
func toDisplayName(name string) string {
	words := titleWords(name)
	if len(words) == 0 {
		return "Model"
	}
	return strings.Join(words, " ")
}

func toPascalCase(name string) string {
	out := strings.Join(titleWords(name), "")
	if out == "" {
		return "Model"
	}
	if out[0] >= '0' && out[0] <= '9' {
		return "Model" + out
	}
	return out
}

// modelIDForPath mirrors the worker's canonical model ID rule (see
// docs/MODEL_CONTRACT.md): the .py file's path below the library root with the
// extension dropped, and a <name>/<name>.py directory wrapper collapsed. No
// directory name carries meaning, so a models/ segment is part of the ID.
// Derived from the path actually written so it cannot drift from discovery.
// scaffoldFolder resolves the folder a new model goes in, given relative to its library with
// forward slashes ("" for the library itself). It must exist. Links are the caller's to reject.
func scaffoldFolder(libraryRoot, folder string) (string, error) {
	if folder == "" {
		return libraryRoot, nil
	}
	rel := filepath.FromSlash(folder)
	if !filepath.IsLocal(rel) {
		return "", fmt.Errorf("Folder must be inside the library.")
	}
	dir := filepath.Join(libraryRoot, rel)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		return "", fmt.Errorf("Folder %q was not found in the library.", folder)
	}
	return dir, nil
}

func modelIDForPath(libraryID, libraryRoot, pyPath string) (string, error) {
	rel, err := filepath.Rel(libraryRoot, pyPath)
	if err != nil {
		return "", fmt.Errorf("model path outside library root: %w", err)
	}
	segments := strings.Split(filepath.ToSlash(rel), "/")
	stem := strings.TrimSuffix(segments[len(segments)-1], ".py")
	parents := segments[:len(segments)-1]
	if len(parents) > 0 && parents[len(parents)-1] == stem {
		parents = parents[:len(parents)-1]
	}
	return libraryID + "/" + strings.Join(append(parents, stem), "/"), nil
}

func buildStarterModelSource(name, role string) string {
	pascal := toPascalCase(name)
	display := toDisplayName(name)
	// Discovery looks for create_<file name> exactly, so the function takes the file's own name.
	fileIdent := toFileIdentifier(name)
	declarations := starterDeclarations(role)
	if role == "spec" {
		// A spec holds values and no geometry: its fields have no defaults, because every
		// value lives in a preset of its presets.json (see starterSpecPresets).
		return fmt.Sprintf(`"""%s — shared parameter specification."""
%s
from dataclasses import dataclass

from slidercad import param


@dataclass
class %sParams:
    """Shared parameters."""

    width: float = param(
        description="Nominal width",
        unit="mm", min=5.0, max=300.0, step=1.0,
    )
    thickness: float = param(
        description="Nominal thickness",
        unit="mm", min=1.0, max=50.0, step=0.5,
    )
`, display, declarations, pascal)
	}

	return fmt.Sprintf(`"""%s — parametric build123d model."""
%s
from dataclasses import dataclass

from slidercad import param


@dataclass
class %sParams:
    width: float = param(
        40.0,
        description="Overall width",
        unit="mm", min=5.0, max=300.0, step=1.0,
    )
    depth: float = param(
        30.0,
        description="Overall depth",
        unit="mm", min=5.0, max=300.0, step=1.0,
    )
    height: float = param(
        10.0,
        description="Overall height",
        unit="mm", min=1.0, max=200.0, step=0.5,
    )


def create_%s(params: %sParams):
    import build123d as b3d

    with b3d.BuildPart() as bp:
        b3d.Box(params.width, params.depth, params.height)
    part = bp.part
    part.label = "%s"
    return part


if __name__ == "__main__":
    from slidercad import main

    main()
`, display, declarations, pascal, fileIdent, pascal, display)
}

// starterSpecPresets is the presets.json a new spec starts with: one complete preset,
// marked preferred, since a spec has no base preset to open on.
const starterSpecPresets = `{
	"preferred": "standard",
	"presets": {
		"standard": {
			"label": "Standard",
			"description": "Starting values: replace them with the real thing",
			"params": {
				"width": 40.0,
				"thickness": 6.0
			}
		}
	}
}
`

func writeExclusiveFile(path string, data []byte) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return err
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil {
		return writeErr
	}
	return closeErr
}

const workspaceAgentsMD = `# SliderCAD Workspace

Each subfolder here is an independent SliderCAD library of parametric build123d models.

## Rules for agents

- Put the user's new models in my-models/ unless they name another library.
- Never create or edit files in slidercad-models/ (the official library SliderCAD downloaded) or in
  any library with "read_only": true in SliderCAD's config.json. Reading and importing are fine.
- Import a component or spec instead of copying it. Import only from libraries listed under
  "requires" in the current library's library.json, and ask the user before adding one: it may be
  there only to browse.
- If the user does not say which model they mean, run slidercad-cli show --current: it prints the one
  open in SliderCAD, with the preset and values on screen.
- If a parameter already does what the user asks for, name it and ask before changing defaults or
  code. "Update this preset" changes the preset, never the code.
- Import from another library only via its namespace (e.g. from slidercad_models.components.pull_tab import ...), never bare components/ across libraries.
- Work in one library at a time and follow its AGENTS.md if it has one.

## Authoring guidance

Use the slidercad-modeling skill if it is installed. Otherwise, before writing code, read
SKILL.md and references/model_contract.md at
https://github.com/slidercad/slidercad/tree/main/skills/slidercad-modeling.
If you are running in the ChatGPT app's Chat or Work mode, which do not load local skills, tell the
user once that its Codex view does and that SliderCAD can install the skill there.
`

// ensureWorkspaceContext adds the workspace AGENTS.md when libraryDir is a
// direct child of SliderCAD's managed libraries folder.
func ensureWorkspaceContext(libraryDir string) {
	baseDir := config.DefaultWorkspaceDir()
	if config.SamePath(filepath.Dir(libraryDir), baseDir) {
		ensureWorkspaceAgentsMD(baseDir)
	}
}

// ensureWorkspaceAgentsMD writes <baseDir>/AGENTS.md unless it already exists.
// It is best-effort: failures are logged and never fail the calling request.
func ensureWorkspaceAgentsMD(baseDir string) {
	target := filepath.Join(baseDir, "AGENTS.md")
	err := rejectSymlinkTarget(target)
	if err == nil {
		err = writeExclusiveFile(target, []byte(workspaceAgentsMD))
	}
	if err != nil && !errors.Is(err, os.ErrExist) {
		log.Printf("Workspace AGENTS.md warning: %v", err)
	}
}

type libraryContextFile struct {
	rel  string // slash-separated path inside the library
	data []byte
}

type libraryContextResult struct {
	LibraryID     string   `json:"library_id"`
	WroteAgentsMD bool     `json:"wrote_agents_md"`
	Skipped       []string `json:"skipped"`
}

// checkLibraryContextTarget rejects a symlink anywhere from root down to rel,
// and a parent folder of rel that exists as something other than a directory.
func checkLibraryContextTarget(root, rel string) error {
	target := filepath.Join(root, filepath.FromSlash(rel))
	if parent := filepath.Dir(target); parent != filepath.Clean(root) {
		if err := ensureNoSymlinkTree(root, parent); err != nil {
			return err
		}
		if st, err := os.Stat(parent); err == nil && !st.IsDir() {
			return fmt.Errorf("%w: %s", errTargetNotDir, parent)
		}
	}
	return ensureNoSymlinkTree(root, target)
}

func writeLibraryContextError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errSymlinkNotAllowed):
		writeError(w, http.StatusConflict, "symlink_not_allowed", err.Error())
	case errors.Is(err, errTargetNotDir):
		writeError(w, http.StatusConflict, "target_not_dir", err.Error())
	case errors.Is(err, os.ErrNotExist):
		writeError(w, http.StatusBadRequest, "library_missing", err.Error())
	default:
		writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
	}
}

// refuseReadOnly writes a 403 and reports true when id (a model ID or a library ID) belongs to
// a read-only library. Handlers call it before touching anything inside the library.
func (s *Server) refuseReadOnly(w http.ResponseWriter, id string) bool {
	lib, readOnly := s.cfgStore.Get().LibraryReadOnly(id)
	if !readOnly {
		return false
	}
	writeError(w, http.StatusForbidden, "library_read_only", readOnlyMessage(lib))
	return true
}

func readOnlyMessage(lib config.Library) string {
	return fmt.Sprintf("%q is read-only, so SliderCAD will not change its files. Presets saved to "+
		"your settings still work. To edit this library, turn off read-only in Manage Libraries.", lib.Name)
}

const libraryAgentsMD = `# SliderCAD Model Library

This folder is a [SliderCAD](https://github.com/slidercad/slidercad) model library of parametric
build123d models.

## Layout

No folder name carries meaning — SliderCAD finds a model wherever it sits, and a model's ID comes
from its path. These are conventions, not rules:

- <model_name>/<model_name>.py at the root, with optional presets.json and README.md beside it.
- components/<component_name>/<component_name>.py: reusable parts imported by models, with an
  __init__.py re-exporting public names.
- Optional library.json at the root: declares "id", optional "source", and optional "requires" for
  cross-library imports.

components/ earns a root slot because its name appears in import statements. If a file's name
appears in an import, its folder is part of its name, so moving it means updating whatever imports
it. Models are loaded by path and move freely.

## Before changing a model

- If the user does not say which model they mean, run slidercad-cli show --current: it prints the one
  open in SliderCAD, with the preset and values on screen.
- If a parameter already does what the user asks for, name it and ask before changing defaults or
  code. "Update this preset" changes the preset, never the code.

## Before writing a model

- If the request does not say which dimensions should be adjustable, propose a short parameter
  list (name, default, unit, sensible range) and ask before modelling.
- Create new models in this library. Never create or edit files in a library that has
  "read_only": true in SliderCAD's config.json, such as the downloaded SliderCAD Models library.
  Reading and importing are fine.
- Import a component or spec instead of copying it. Import only from libraries listed under
  "requires" in library.json, and ask the user before adding one: it may be there only to browse.

## Rules

- Declare parameters with helpers from the slidercad Python package (param, param_list, group,
  main, register_libraries, run_model) — bundled in SliderCAD and available on PyPI
  (pip install slidercad).
- Import components from another library via its namespace (e.g. from slidercad_models.components.pull_tab import ...),
  never bare components/ across libraries.
- A reusable part declares __role__ = "component" at module level.
- A support module that would otherwise look like a model declares __role__ = "helper".
- Put geometry into a builder with insert(...). add(...) is deprecated in build123d 0.13.
- Never commit or keep generated .stl, .step or .3mf files in this tree.

## Authoring guidance

Use the slidercad-modeling skill if it is installed. Otherwise, before writing code, read
SKILL.md and references/model_contract.md at
https://github.com/slidercad/slidercad/tree/main/skills/slidercad-modeling.
If you are running in the ChatGPT app's Chat or Work mode, which do not load local skills, tell the
user once that its Codex view does and that SliderCAD can install the skill there.
`

// handleLibraryInitContext adds AGENTS.md to configured libraries that lack it.
// Existing files are never overwritten, and every library is validated before any
// file is written.
func (s *Server) handleLibraryInitContext(w http.ResponseWriter, r *http.Request) {
	var req struct {
		LibraryIDs    []string `json:"library_ids"`
		WriteAgentsMD *bool    `json:"write_agents_md"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if len(req.LibraryIDs) == 0 {
		writeError(w, http.StatusBadRequest, "invalid_request", "library_ids is required")
		return
	}

	writeAgentsMD := req.WriteAgentsMD == nil || *req.WriteAgentsMD

	var files []libraryContextFile
	if writeAgentsMD {
		files = append(files, libraryContextFile{rel: "AGENTS.md", data: []byte(libraryAgentsMD)})
	}

	cfg := s.cfgStore.Get()
	libs := make([]config.Library, 0, len(req.LibraryIDs))
	for _, id := range req.LibraryIDs {
		lib, ok := cfg.FindLibrary(id)
		if !ok {
			writeError(w, http.StatusNotFound, "library_not_found", fmt.Sprintf("Library %q is not configured", id))
			return
		}
		if lib.ReadOnly {
			writeError(w, http.StatusForbidden, "library_read_only", readOnlyMessage(lib))
			return
		}
		st, err := os.Stat(lib.Path)
		if err != nil {
			writeLibraryContextError(w, err)
			return
		}
		if !st.IsDir() {
			writeLibraryContextError(w, fmt.Errorf("%w: %s", errTargetNotDir, lib.Path))
			return
		}
		for _, file := range files {
			if err := checkLibraryContextTarget(lib.Path, file.rel); err != nil {
				writeLibraryContextError(w, err)
				return
			}
		}
		libs = append(libs, lib)
	}

	results := make([]libraryContextResult, 0, len(libs))
	for _, lib := range libs {
		res := libraryContextResult{LibraryID: lib.ID, Skipped: []string{}}
		for _, file := range files {
			target := filepath.Join(lib.Path, filepath.FromSlash(file.rel))
			err := os.MkdirAll(filepath.Dir(target), 0o755)
			if err == nil {
				err = writeExclusiveFile(target, file.data)
			}
			switch {
			case errors.Is(err, os.ErrExist):
				res.Skipped = append(res.Skipped, file.rel)
			case err != nil:
				writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
				return
			case file.rel == "AGENTS.md":
				res.WroteAgentsMD = true
			}
		}
		results = append(results, res)
	}

	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "results": results})
}

// demoEntryModelRel is the model the demo library opens on, relative to the library root and
// slash-separated. It is the only place in Go that has to track examples/demo_library's layout;
// TestDemoEntryModelExistsInExamples keeps the two in step.
const demoEntryModelRel = "gridfinity_bin/gridfinity_bin.py"

func (s *Server) handleScaffoldModel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Mode      string `json:"mode"`
		TargetDir string `json:"target_dir"`
		LibraryID string `json:"library_id"`
		Folder    string `json:"folder"`
		Name      string `json:"name"`
		Role      string `json:"role"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}

	mode := strings.ToLower(strings.TrimSpace(req.Mode))
	switch mode {
	case "demo":
		if s.demoFS == nil {
			writeError(w, http.StatusInternalServerError, "scaffold_unavailable", "Embedded demo library assets are not configured")
			return
		}
		targetDir := setup.ExpandPath(req.TargetDir)
		if targetDir == "" {
			var err error
			targetDir, err = defaultDemoTargetDir()
			if err != nil {
				writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
				return
			}
		}
		absTarget, err := filepath.Abs(targetDir)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
			return
		}
		targetDir = absTarget

		if err := rejectSymlinkTarget(targetDir); err != nil {
			if errors.Is(err, errSymlinkNotAllowed) {
				writeError(w, http.StatusConflict, "symlink_not_allowed", err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}

		if st, err := os.Stat(targetDir); err == nil {
			if !st.IsDir() {
				writeError(w, http.StatusConflict, "target_not_dir", "Target path exists and is not a directory")
				return
			}
			entries, rerr := os.ReadDir(targetDir)
			if rerr != nil {
				writeError(w, http.StatusInternalServerError, "scaffold_failed", rerr.Error())
				return
			}
			if len(entries) > 0 {
				writeError(w, http.StatusConflict, "target_not_empty", "Target directory is not empty")
				return
			}
		} else if !os.IsNotExist(err) {
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}

		if err := copyEmbeddedFS(s.demoFS, targetDir); err != nil {
			if errors.Is(err, errSymlinkNotAllowed) {
				writeError(w, http.StatusConflict, "symlink_not_allowed", err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}
		ensureWorkspaceContext(targetDir)

		cfg, err := s.cfgStore.Update(func(c *config.Config) {
			found := false
			for _, lib := range c.Libraries {
				if config.SamePath(lib.Path, targetDir) {
					found = true
					break
				}
			}
			if !found {
				c.Libraries = append(c.Libraries, config.Library{
					Name: filepath.Base(targetDir),
					Path: targetDir,
				})
			}
			c.OnboardingCompleted = true
		})
		if err != nil {
			writeError(w, http.StatusInternalServerError, "config_save_error", err.Error())
			return
		}

		var libID string
		for _, lib := range cfg.Libraries {
			if config.SamePath(lib.Path, targetDir) {
				libID = lib.ID
				break
			}
		}

		workerErr := s.worker.ConfigureOrRestart(r.Context(), cfg.ResolvePython(), librarySpecs(cfg))
		if roots := cfg.LibraryRoots(); len(roots) > 0 {
			_ = s.watcher.Watch(roots)
		}
		health, healthErr := s.worker.Health(r.Context())
		cfgResp := s.buildConfigResponse(cfg, health, workerErr, healthErr)

		pyPath := filepath.Join(targetDir, filepath.FromSlash(demoEntryModelRel))
		modelID, err := modelIDForPath(libID, targetDir, pyPath)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"target_dir": targetDir,
			"library_id": libID,
			"model_id":   modelID,
			"py_path":    pyPath,
			"path":       pyPath,
			"config":     cfgResp,
		})

	case "new":
		name, err := validateScaffoldModelName(req.Name)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_model_name", err.Error())
			return
		}
		role := strings.ToLower(strings.TrimSpace(req.Role))
		if role == "" {
			role = "model"
		}
		if role != "model" && role != "component" && role != "spec" {
			writeError(w, http.StatusBadRequest, "invalid_role", "Role must be 'model', 'component', or 'spec'")
			return
		}

		cfg := s.cfgStore.Get()
		if len(cfg.Libraries) == 0 {
			writeError(w, http.StatusBadRequest, "no_library", "Configure a model library before creating a new model")
			return
		}
		var targetLib config.Library
		if libID := strings.TrimSpace(req.LibraryID); libID != "" {
			lib, ok := cfg.FindLibrary(libID)
			if !ok {
				writeError(w, http.StatusNotFound, "library_not_found", fmt.Sprintf("Library %q not found", libID))
				return
			}
			if lib.ReadOnly {
				writeError(w, http.StatusForbidden, "library_read_only", readOnlyMessage(lib))
				return
			}
			targetLib = lib
		} else {
			found := false
			for _, lib := range cfg.Libraries {
				if !lib.ReadOnly {
					targetLib, found = lib, true
					break
				}
			}
			if !found {
				writeError(w, http.StatusForbidden, "library_read_only",
					"Every configured library is read-only. Add a library of your own, or turn off read-only in Manage Libraries.")
				return
			}
		}

		if err := rejectSymlinkTarget(targetLib.Path); err != nil {
			if errors.Is(err, errSymlinkNotAllowed) {
				writeError(w, http.StatusConflict, "symlink_not_allowed", err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}

		// Every role gets the same <name>/<name>.py, at the library's root unless the user chose a
		// folder: no folder name carries meaning, so the app does not invent one.
		folder, err := scaffoldFolder(targetLib.Path, req.Folder)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_folder", err.Error())
			return
		}
		modelDir := filepath.Join(folder, name)
		pyPath := filepath.Join(modelDir, name+".py")
		if err := ensureNoSymlinkTree(targetLib.Path, pyPath); err != nil {
			if errors.Is(err, errSymlinkNotAllowed) {
				writeError(w, http.StatusConflict, "symlink_not_allowed", err.Error())
				return
			}
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}
		if err := os.MkdirAll(modelDir, 0o755); err != nil {
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}
		src := buildStarterModelSource(name, role)
		if err := writeExclusiveFile(pyPath, []byte(src)); err != nil {
			if os.IsExist(err) {
				writeError(w, http.StatusConflict, "model_exists", fmt.Sprintf("Model already exists at %s", pyPath))
				return
			}
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}
		if role == "spec" {
			if err := writeExclusiveFile(filepath.Join(modelDir, "presets.json"), []byte(starterSpecPresets)); err != nil {
				writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
				return
			}
		}

		if running, _ := s.worker.Status(); running {
			_ = s.worker.Reload(r.Context())
		}

		modelID, err := modelIDForPath(targetLib.ID, targetLib.Path, pyPath)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "scaffold_failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":         true,
			"target_dir": targetLib.Path,
			"library_id": targetLib.ID,
			"model_id":   modelID,
			"py_path":    pyPath,
			"path":       pyPath,
		})

	default:
		writeError(w, http.StatusBadRequest, "invalid_mode", "Scaffold mode must be 'demo' or 'new'")
	}
}

func splitCommandTokens(raw string) ([]string, error) {
	var tokens []string
	var cur strings.Builder
	inToken := false
	inSingle := false
	inDouble := false

	for i := 0; i < len(raw); i++ {
		ch := raw[i]
		if inSingle {
			if ch == '\'' {
				inSingle = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		if inDouble {
			if ch == '\\' && i+1 < len(raw) && (raw[i+1] == '"' || raw[i+1] == '\\') {
				i++
				cur.WriteByte(raw[i])
			} else if ch == '"' {
				inDouble = false
			} else {
				cur.WriteByte(ch)
			}
			continue
		}
		switch ch {
		case ' ', '\t', '\r', '\n':
			if inToken {
				tokens = append(tokens, cur.String())
				cur.Reset()
				inToken = false
			}
		case '\'':
			inSingle = true
			inToken = true
		case '"':
			inDouble = true
			inToken = true
		default:
			cur.WriteByte(ch)
			inToken = true
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in command")
	}
	if inToken {
		tokens = append(tokens, cur.String())
	}
	return tokens, nil
}

func resolveContainmentRoots(cfg config.Config, includeExports bool) []string {
	var rawRoots []string
	rawRoots = append(rawRoots, cfg.LibraryRoots()...)
	if includeExports {
		if exp := cfg.ExportDir; exp != "" {
			rawRoots = append(rawRoots, exp)
		}
	}
	var resolved []string
	seen := make(map[string]struct{}, len(rawRoots))
	for _, r := range rawRoots {
		abs, err := filepath.Abs(r)
		if err != nil {
			continue
		}
		eval, err := filepath.EvalSymlinks(abs)
		if err != nil {
			continue
		}
		if _, ok := seen[eval]; ok {
			continue
		}
		seen[eval] = struct{}{}
		resolved = append(resolved, eval)
	}
	return resolved
}

func isPathContainedInAny(target string, roots []string) bool {
	for _, root := range roots {
		rel, err := filepath.Rel(root, target)
		if err != nil {
			continue
		}
		if rel == "." {
			return true
		}
		if rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true
		}
	}
	return false
}

func (s *Server) validateDesktopPath(w http.ResponseWriter, r *http.Request, includeExports bool, requireFile bool) (config.Config, string, bool) {
	if !s.requireDesktop(w, msgDesktopActionsUnavailable) {
		return config.Config{}, "", false
	}
	var req struct {
		Path string `json:"path"`
	}
	if !decodeJSON(w, r, &req, false) {
		return config.Config{}, "", false
	}
	rawPath := strings.TrimSpace(req.Path)
	if rawPath == "" {
		writeError(w, http.StatusBadRequest, "invalid_path", "Path is required")
		return config.Config{}, "", false
	}
	expanded := setup.ExpandPath(rawPath)
	absPath, err := filepath.Abs(expanded)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_path", "Invalid path")
		return config.Config{}, "", false
	}
	resolvedPath, err := filepath.EvalSymlinks(absPath)
	if err != nil {
		if os.IsNotExist(err) {
			writeError(w, http.StatusNotFound, "path_not_found", "Target path does not exist")
			return config.Config{}, "", false
		}
		writeError(w, http.StatusBadRequest, "invalid_path", err.Error())
		return config.Config{}, "", false
	}
	info, err := os.Stat(resolvedPath)
	if err != nil {
		writeError(w, http.StatusNotFound, "path_not_found", err.Error())
		return config.Config{}, "", false
	}
	if requireFile && info.IsDir() {
		writeError(w, http.StatusBadRequest, "invalid_path", "Target path must be a file")
		return config.Config{}, "", false
	}
	// EvalSymlinks resolves POSIX symlinks but leaves a Windows junction in
	// place, so anything still a link here would pass containment below while
	// pointing outside the configured roots. Paths *through* a junction already
	// fail EvalSymlinks, so only the final component can reach this point.
	if linkInfo, err := os.Lstat(resolvedPath); err == nil && fsutil.IsLink(resolvedPath, linkInfo) {
		writeError(w, http.StatusConflict, "symlink_not_allowed", "Refusing to act on a directory link")
		return config.Config{}, "", false
	}

	cfg := s.cfgStore.Get()
	roots := resolveContainmentRoots(cfg, includeExports)
	if !isPathContainedInAny(resolvedPath, roots) {
		writeError(w, http.StatusForbidden, "forbidden_path", "Path is outside configured library and export directories")
		return config.Config{}, "", false
	}
	return cfg, resolvedPath, true
}

func buildDesktopCommand(customCmd, targetPath string, reveal bool) (string, []string, error) {
	if strings.TrimSpace(customCmd) != "" {
		tokens, err := splitCommandTokens(customCmd)
		if err != nil {
			return "", nil, err
		}
		if len(tokens) > 0 {
			replaced := false
			for i := 1; i < len(tokens); i++ {
				if strings.Contains(tokens[i], "{file}") || strings.Contains(tokens[i], "{path}") {
					tokens[i] = strings.ReplaceAll(tokens[i], "{file}", targetPath)
					tokens[i] = strings.ReplaceAll(tokens[i], "{path}", targetPath)
					replaced = true
				}
			}
			if !replaced {
				tokens = append(tokens, targetPath)
			}
			return tokens[0], tokens[1:], nil
		}
	}

	switch runtime.GOOS {
	case "darwin":
		if reveal {
			return "open", []string{"-R", targetPath}, nil
		}
		return "open", []string{targetPath}, nil
	case "windows":
		if reveal {
			return "explorer.exe", []string{"/select," + targetPath}, nil
		}
		return "explorer.exe", []string{targetPath}, nil
	default:
		if reveal {
			dir := targetPath
			if info, err := os.Stat(targetPath); err == nil && !info.IsDir() {
				dir = filepath.Dir(targetPath)
			}
			return "xdg-open", []string{dir}, nil
		}
		return "xdg-open", []string{targetPath}, nil
	}
}

func (s *Server) handleDesktopOpenEditor(w http.ResponseWriter, r *http.Request) {
	cfg, resolvedPath, ok := s.validateDesktopPath(w, r, false, false)
	if !ok {
		return
	}
	// The system's default for a folder is its file manager, or on macOS launching it when it is an app.
	if info, err := os.Stat(resolvedPath); strings.TrimSpace(cfg.EditorCommand) == "" && (err != nil || info.IsDir()) {
		writeError(w, http.StatusBadRequest, "editor_not_configured", "Set an editor command in Settings to open folders")
		return
	}
	cmdName, args, err := buildDesktopCommand(cfg.EditorCommand, resolvedPath, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_editor_command", err.Error())
		return
	}
	if err := s.desktopRunner(cmdName, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "desktop_launch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDesktopRevealFile(w http.ResponseWriter, r *http.Request) {
	_, resolvedPath, ok := s.validateDesktopPath(w, r, true, false)
	if !ok {
		return
	}
	cmdName, args, err := buildDesktopCommand("", resolvedPath, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_command", err.Error())
		return
	}
	if err := s.desktopRunner(cmdName, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "desktop_launch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) handleDesktopOpenSlicer(w http.ResponseWriter, r *http.Request) {
	cfg, resolvedPath, ok := s.validateDesktopPath(w, r, true, true)
	if !ok {
		return
	}
	ext := strings.ToLower(filepath.Ext(resolvedPath))
	if ext != ".stl" && ext != ".3mf" && ext != ".step" && ext != ".stp" {
		writeError(w, http.StatusBadRequest, "invalid_slicer_file", "Slicer actions only support .stl, .3mf, .step, or .stp files")
		return
	}
	cmdName, args, err := buildDesktopCommand(cfg.SlicerCommand, resolvedPath, false)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_slicer_command", err.Error())
		return
	}
	if err := s.desktopRunner(cmdName, args...); err != nil {
		writeError(w, http.StatusInternalServerError, "desktop_launch_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func attachModelSummary(modelID string, m *worker.ModelInfo) {
	if m == nil || m.Dir == "" {
		return
	}
	summary := presets.LoadModelSummary(modelID, m.Dir, m.Role == "spec")
	m.Tags = summary.Tags
	m.LibraryTags = summary.LibraryTags
	m.UserTags = summary.UserTags
	m.Presets = summary.Presets
	m.PreferredPreset = summary.Preferred
	m.HasReadme = modelReadmeDir(*m) != ""
}

func (s *Server) handleListModels(w http.ResponseWriter, r *http.Request) {
	cfg := s.cfgStore.Get()
	if len(cfg.Libraries) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":             true,
			"libraries":      []config.Library{},
			"models":         []worker.ModelInfo{},
			"library_errors": map[string]string{},
		})
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}

	resp, err := s.worker.ListModels(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if !resp.OK {
		writeError(w, http.StatusUnprocessableEntity, "worker_models_error", resp.Error)
		return
	}

	models := resp.Models
	if models == nil {
		models = []worker.ModelInfo{}
	}
	libErrors := resp.LibraryErrors
	if libErrors == nil {
		libErrors = map[string]string{}
	}
	s.reconcileUserPresets(models)
	for i := range models {
		attachModelSummary(models[i].ID, &models[i])
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":                    true,
		"libraries":             cfg.Libraries,
		"models":                models,
		"library_errors":        libErrors,
		"libraries_with_readme": librariesWithReadme(cfg.Libraries),
	})
}

func writeWorkerSchemaError(w http.ResponseWriter, schema *worker.SchemaResponse, err error) {
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	msg := "failed to load model schema"
	var detail worker.ErrorDetail
	if schema != nil {
		if schema.Error != "" {
			msg = schema.Error
		}
		detail = schema.ErrorDetail
	}
	if strings.HasPrefix(msg, "Unknown model:") {
		writeWorkerError(w, http.StatusNotFound, "model_not_found", msg, detail)
		return
	}
	writeWorkerError(w, http.StatusUnprocessableEntity, "model_error", msg, detail)
}

func (s *Server) handleGetModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}

	// Opening a model must see its current source, so this fetch bypasses the cache (and refreshes it).
	schema, err := s.worker.GetSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return
	}

	presetList, componentBundles, ok := s.presetListing(w, r, modelID, schema)
	if !ok {
		return
	}
	fields := schema.Fields
	if fields == nil {
		fields = []worker.ParamField{}
	}
	defaults := schema.Defaults
	if defaults == nil {
		defaults = map[string]any{}
	}

	attachModelSummary(modelID, &schema.Model)
	preferredKey := presets.PreferredKey(modelID, schema.Model.Dir)

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"model":         schema.Model,
		"fields":        fields,
		"defaults":      defaults,
		"presets":       presetList,
		"components":    componentBundles,
		"preferred_key": preferredKey,
	})
}

func (s *Server) handleRenderModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Params         map[string]any `json:"params"`
		IncludePreview *bool          `json:"include_preview,omitempty"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}
	includePreview := true
	if req.IncludePreview != nil {
		includePreview = *req.IncludePreview
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}

	statusCode, raw, err := s.worker.RenderRaw(r.Context(), modelID, req.Params, includePreview)
	relayWorkerAnswer(w, r, statusCode, raw, err, "model_build_error", "render")
}

// handleDynamicModel relays the evaluation of a model's dynamic limits: the bounds, visibility and
// spec-preset compatibility its functions give for the current values.
func (s *Server) handleDynamicModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Params      map[string]any `json:"params"`
		SpecPresets map[string]any `json:"spec_presets"`
	}
	if !decodeJSON(w, r, &req, true) {
		return
	}
	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}

	statusCode, raw, err := s.worker.DynamicRaw(r.Context(), modelID, req.Params, req.SpecPresets)
	relayWorkerAnswer(w, r, statusCode, raw, err, "model_error", "dynamic evaluation")
}

// relayWorkerAnswer passes a worker's 200 answer through unread and turns any other into the
// server's error shape. A failure of the model itself (422, or 500 from an exception in its code)
// becomes a 422 with modelErrorCode; what names the request in a message the worker left empty.
func relayWorkerAnswer(w http.ResponseWriter, r *http.Request, statusCode int, raw []byte, err error, modelErrorCode, what string) {
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if statusCode == http.StatusOK {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
		return
	}

	var errPayload struct {
		Error string `json:"error"`
		worker.ErrorDetail
	}
	_ = json.Unmarshal(raw, &errPayload)
	msg := errPayload.Error
	if msg == "" {
		msg = fmt.Sprintf("worker %s failed (HTTP %d)", what, statusCode)
	}
	switch statusCode {
	case http.StatusNotFound:
		writeWorkerError(w, http.StatusNotFound, "model_not_found", msg, errPayload.ErrorDetail)
	case http.StatusBadRequest:
		writeWorkerError(w, http.StatusBadRequest, "bad_request", msg, errPayload.ErrorDetail)
	case http.StatusUnprocessableEntity, http.StatusInternalServerError:
		writeWorkerError(w, http.StatusUnprocessableEntity, modelErrorCode, msg, errPayload.ErrorDetail)
	default:
		writeWorkerError(w, http.StatusBadGateway, "worker_error", msg, errPayload.ErrorDetail)
	}
}

func (s *Server) handleExportModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Params            map[string]any `json:"params"`
		Format            string         `json:"format"`
		Quality           string         `json:"quality"`
		LinearDeflection  *float64       `json:"linear_deflection"`
		AngularDeflection *float64       `json:"angular_deflection"`
		Filename          string         `json:"filename"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}

	fmtName := strings.ToLower(strings.TrimSpace(req.Format))
	if fmtName == "" {
		fmtName = "step"
	}
	if !isValidExportFormat(fmtName) {
		writeError(w, http.StatusBadRequest, "invalid_export_format", fmt.Sprintf("Unsupported export format: %s", req.Format))
		return
	}

	cfg := s.cfgStore.Get()
	qualityInput := req.Quality
	if strings.TrimSpace(qualityInput) == "" {
		qualityInput = cfg.ExportQuality
	}
	quality, err := validateExportQuality(qualityInput, req.LinearDeflection, req.AngularDeflection)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_export_quality", err.Error())
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}

	var stem string
	var libraryID string
	if customStem := strings.TrimSpace(req.Filename); customStem != "" {
		stem = sanitizeExportStem(customStem, fallbackStemFromID(modelID))
		if lib, _, found := strings.Cut(modelID, "/"); found {
			libraryID = lib
		}
	} else {
		var nameErr error
		stem, libraryID, nameErr = s.worker.ExportName(r.Context(), modelID, req.Params)
		if nameErr != nil || strings.TrimSpace(stem) == "" {
			stem = fallbackStemFromID(modelID)
		} else {
			stem = sanitizeExportStem(stem, fallbackStemFromID(modelID))
		}
		if libraryID == "" {
			if lib, _, found := strings.Cut(modelID, "/"); found {
				libraryID = lib
			}
		}
	}
	defaultFile := fmt.Sprintf("%s.%s", stem, fmtName)

	opts := worker.ExportOptions{
		Format:            fmtName,
		Quality:           quality,
		LinearDeflection:  req.LinearDeflection,
		AngularDeflection: req.AngularDeflection,
	}

	if !s.hasDesktop() {
		raw, err := s.worker.ExportBytesWithOptions(r.Context(), modelID, req.Params, opts)
		if err != nil {
			if strings.Contains(err.Error(), "export failed (HTTP 404)") || strings.Contains(err.Error(), "Unknown model:") {
				writeError(w, http.StatusNotFound, "model_not_found", err.Error())
				return
			}
			if strings.Contains(err.Error(), "export failed (HTTP 400)") {
				writeError(w, http.StatusBadRequest, "bad_request", err.Error())
				return
			}
			if strings.Contains(err.Error(), "export failed (HTTP ") {
				writeError(w, http.StatusUnprocessableEntity, "export_failed", err.Error())
				return
			}
			writeError(w, http.StatusBadGateway, "worker_error", err.Error())
			return
		}
		w.Header().Set("Content-Type", "application/octet-stream")
		if disp := mime.FormatMediaType("attachment", map[string]string{"filename": defaultFile}); disp != "" {
			w.Header().Set("Content-Disposition", disp)
		} else {
			w.Header().Set("Content-Disposition", "attachment")
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(raw)
		return
	}

	filterName := strings.ToUpper(fmtName) + " Files"
	filterPattern := "*." + fmtName

	exportDir := cfg.ExportDir
	if exportDir != "" {
		_ = os.MkdirAll(exportDir, 0o755)
	}

	outPath, err := s.dialogs.SaveFile("Export "+strings.ToUpper(fmtName), exportDir, defaultFile, filterName, filterPattern)
	if err != nil {
		if isDialogCancelError(err) {
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": true})
			return
		}
		writeError(w, http.StatusInternalServerError, "dialog_error", err.Error())
		return
	}
	if outPath == "" {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "cancelled": true})
		return
	}

	opts.OutputPath = outPath
	resp, err := s.worker.ExportToPathWithOptions(r.Context(), modelID, req.Params, opts)
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if !resp.OK {
		if strings.HasPrefix(resp.Error, "Unknown model:") {
			writeWorkerError(w, http.StatusNotFound, "model_not_found", resp.Error, resp.ErrorDetail)
			return
		}
		writeWorkerError(w, http.StatusUnprocessableEntity, "export_failed", resp.Error, resp.ErrorDetail)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":        true,
		"cancelled": false,
		"path":      resp.Path,
		"size":      resp.Size,
	})
}

// schemaBasePresetMeta reports whether the model is a spec, which has no base preset to list.
func schemaBasePresetMeta(schema *worker.SchemaResponse) bool {
	return schema != nil && schema.Model.Role == "spec"
}

func (s *Server) handleGetPresets(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}
	schema, err := s.worker.CachedSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return
	}
	presetList, componentBundles, ok := s.presetListing(w, r, modelID, schema)
	if !ok {
		return
	}
	attachModelSummary(modelID, &schema.Model)
	preferredKey := presets.PreferredKey(modelID, schema.Model.Dir)
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"presets":       presetList,
		"components":    componentBundles,
		"preferred_key": preferredKey,
	})
}

func (s *Server) handleSetPresetVerification(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	var req struct {
		Scope  string `json:"scope"`
		Status string `json:"status"`
		Note   string `json:"note"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}

	status, err := presets.ParseVerificationStatus(req.Status)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid_verification_status", err.Error())
		return
	}

	scope := strings.TrimSpace(req.Scope)
	if key == "base" {
		if scope != "user" {
			scope = "base"
		}
	} else if scope != "library" {
		scope = "user"
	}
	// The base preset's verification is stored in the library's presets.json, unless it is
	// the verification of the user's changes to it.
	if scope != "user" && s.refuseReadOnly(w, modelID) {
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}
	schema, err := s.worker.CachedSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return
	}

	err = presets.SetVerification(modelID, schema.Model.Dir, key, scope, &presets.Verification{
		Status: status,
		Note:   req.Note,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, "preset_verification_error", err.Error())
		return
	}

	presetList, componentBundles, ok := s.presetListing(w, r, modelID, schema)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":         true,
		"presets":    presetList,
		"components": componentBundles,
	})
}

func (s *Server) handleRenamePreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	oldKey := strings.TrimSpace(r.PathValue("key"))
	var req struct {
		Scope       string    `json:"scope"`
		Label       string    `json:"label"`
		Description string    `json:"description"`
		Tags        *[]string `json:"tags,omitempty"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	scope := strings.TrimSpace(req.Scope)
	if oldKey == "base" {
		scope = "base"
	} else if scope != "library" {
		scope = "user"
	}
	// Base preset metadata is stored in the library's presets.json.
	if scope != "user" && s.refuseReadOnly(w, modelID) {
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}
	schema, err := s.worker.CachedSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return
	}

	newKey, err := presets.Rename(modelID, schema.Model.Dir, oldKey, scope, req.Label, req.Description, req.Tags)
	if err != nil {
		writeError(w, http.StatusBadRequest, "preset_rename_error", err.Error())
		return
	}

	attachModelSummary(modelID, &schema.Model)
	preferredKey := presets.PreferredKey(modelID, schema.Model.Dir)

	presetList, componentBundles, ok := s.presetListing(w, r, modelID, schema)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"key":           newKey,
		"presets":       presetList,
		"components":    componentBundles,
		"preferred_key": preferredKey,
	})
}

func (s *Server) handleDeletePreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	key := strings.TrimSpace(r.PathValue("key"))
	scope := strings.TrimSpace(r.URL.Query().Get("scope"))
	if scope != "library" {
		scope = "user"
	}
	if scope == "library" && s.refuseReadOnly(w, modelID) {
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}
	schema, err := s.worker.CachedSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return
	}

	if err := presets.Delete(modelID, schema.Model.Dir, key, scope); err != nil {
		writeError(w, http.StatusBadRequest, "preset_delete_error", err.Error())
		return
	}

	presetList, componentBundles, ok := s.presetListing(w, r, modelID, schema)
	if !ok {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"presets":       presetList,
		"components":    componentBundles,
		"preferred_key": presets.PreferredKey(modelID, schema.Model.Dir),
	})
}

func (s *Server) handleSetPreferredPreset(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Key string `json:"key"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	key := strings.TrimSpace(req.Key)

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}
	schema, err := s.worker.CachedSchema(r.Context(), modelID)
	if err != nil || !schema.OK {
		writeWorkerSchemaError(w, schema, err)
		return
	}

	if err := presets.SetUserPreferred(modelID, schema.Model.Dir, key); err != nil {
		writeError(w, http.StatusInternalServerError, "preset_pin_error", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":            true,
		"preferred_key": presets.PreferredKey(modelID, schema.Model.Dir),
	})
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

func (s *Server) handleSetModelTags(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Scope string   `json:"scope"`
		Tags  []string `json:"tags"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}

	scope := strings.TrimSpace(req.Scope)
	if scope == "" {
		if _, ro := s.cfgStore.Get().LibraryReadOnly(modelID); ro {
			scope = "user"
		} else {
			scope = "library"
		}
	}
	if scope != "library" && scope != "user" {
		writeError(w, http.StatusBadRequest, "invalid_scope", fmt.Sprintf("invalid tag scope %q", scope))
		return
	}
	if scope == "library" && s.refuseReadOnly(w, modelID) {
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}
	resp, err := s.worker.ListModels(r.Context())
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if !resp.OK {
		writeError(w, http.StatusUnprocessableEntity, "worker_models_error", resp.Error)
		return
	}

	modelDir := ""
	found := false
	for _, m := range resp.Models {
		if m.ID == modelID {
			modelDir = m.Dir
			found = true
			break
		}
	}
	if !found {
		writeError(w, http.StatusNotFound, "model_not_found", fmt.Sprintf("model %q not found", modelID))
		return
	}

	summary, err := presets.SetModelTags(modelID, modelDir, scope, req.Tags)
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "model_tags_error", err.Error())
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"ok":           true,
		"tags":         nonNilStrings(summary.Tags),
		"library_tags": nonNilStrings(summary.LibraryTags),
		"user_tags":    nonNilStrings(summary.UserTags),
	})
}

func (s *Server) handleUpdateModelDefaults(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Params           map[string]any    `json:"params"`
		ComponentPresets map[string]string `json:"component_presets,omitempty"`
		DryRun           bool              `json:"dry_run"`
		ExpectedSHA256   string            `json:"expected_sha256"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.Params == nil {
		req.Params = map[string]any{}
	}
	if s.refuseReadOnly(w, modelID) {
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}

	resp, err := s.worker.UpdateDefaults(r.Context(), modelID, req.Params, req.ComponentPresets, req.DryRun, strings.TrimSpace(req.ExpectedSHA256))
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if !req.DryRun && resp.OK && resp.Updated > 0 && resp.File != "" {
		_ = presets.DowngradeBaseVerificationForFile(resp.File)
	}
	if resp.Changes == nil {
		resp.Changes = []worker.DefaultChange{}
	}
	if resp.Unsupported == nil {
		resp.Unsupported = []worker.UnsupportedDefaultChange{}
	}
	if !resp.OK {
		if strings.HasPrefix(resp.Error, "Unknown model:") {
			writeWorkerError(w, http.StatusNotFound, "model_not_found", resp.Error, resp.ErrorDetail)
			return
		}
		if strings.Contains(resp.Error, "expected_sha256 is required") {
			writeError(w, http.StatusBadRequest, "missing_sha256", resp.Error)
			return
		}
		if len(resp.Unsupported) == 0 && len(resp.Changes) == 0 && resp.SHA256 == "" {
			writeWorkerError(w, http.StatusUnprocessableEntity, "update_defaults_failed", resp.Error, resp.ErrorDetail)
			return
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleRenameModel(w http.ResponseWriter, r *http.Request) {
	modelID, ok := extractModelID(w, r)
	if !ok {
		return
	}
	var req struct {
		Name     *string `json:"name"`
		FileStem *string `json:"file_stem"`
	}
	if !decodeJSON(w, r, &req, false) {
		return
	}
	if req.Name == nil && req.FileStem == nil {
		writeError(w, http.StatusBadRequest, "invalid_request", "name or file_stem is required")
		return
	}
	if s.refuseReadOnly(w, modelID) {
		return
	}

	if err := s.ensureWorkerRunning(r.Context()); err != nil {
		writeError(w, http.StatusServiceUnavailable, "worker_unavailable", err.Error())
		return
	}

	resp, err := s.worker.RenameModel(r.Context(), modelID, req.Name, req.FileStem)
	if err != nil {
		writeError(w, http.StatusBadGateway, "worker_error", err.Error())
		return
	}
	if !resp.OK {
		status := http.StatusBadRequest
		code := "invalid_name"
		switch {
		case strings.HasPrefix(resp.Error, "Unknown model:"):
			status = http.StatusNotFound
			code = "model_not_found"
		case strings.Contains(resp.Error, "already exists"):
			status = http.StatusConflict
			code = "already_exists"
		case strings.Contains(resp.Error, "outside its configured library"):
			status = http.StatusForbidden
			code = "forbidden_path"
		}
		writeWorkerError(w, status, code, resp.Error, resp.ErrorDetail)
		return
	}
	if resp.ModelID != "" && resp.ModelID != modelID {
		_ = presets.MoveUserPresets(modelID, resp.ModelID)
	}
	writeJSON(w, http.StatusOK, resp)
}

// reconcileUserPresets re-attaches user-scope preset files whose model moved on disk. The
// discovered ID set is fingerprinted so a refresh that discovered the same models does no
// filesystem work, which keeps this off the hot path of every model list.
func (s *Server) reconcileUserPresets(models []worker.ModelInfo) {
	ids := make([]string, 0, len(models))
	for _, m := range models {
		if id := strings.TrimSpace(m.ID); id != "" {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	sum := sha256.Sum256([]byte(strings.Join(ids, "\n")))
	fingerprint := hex.EncodeToString(sum[:])

	s.reconcileMu.Lock()
	defer s.reconcileMu.Unlock()
	if s.reconciledSet == fingerprint {
		return
	}
	s.reconciledSet = fingerprint

	res, err := presets.ReconcileUserPresets(ids)
	if err != nil {
		log.Printf("preset reconciliation: %v", err)
		return
	}
	for newID, oldID := range res.Adopted {
		log.Printf("preset reconciliation: adopted user presets from %q as %q", oldID, newID)
	}
	for _, oldID := range res.Ambiguous {
		log.Printf("preset reconciliation: %q matches more than one model; left in place", oldID)
	}
}
