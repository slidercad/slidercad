package config

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

const (
	AppDirName   = "slidercad"
	DefaultTheme = "slider-dark"

	// SectionStyleFullWidth and SectionStyleCards are how panes draw libraries and parameter groups.
	SectionStyleFullWidth = "full-width"
	SectionStyleCards     = "cards"
)

// Library represents a configured build123d project / model library folder.
type Library struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Path string `json:"path"`
	// ReadOnly stops SliderCAD writing into the library: no new models, renames, source default
	// updates or library presets. User-scope presets live in the config folder and still work.
	// Setup sets it on libraries it downloads; the user can clear it.
	ReadOnly bool `json:"read_only,omitempty"`
	// Origin records where SliderCAD downloaded the library from. Only the server
	// sets it, when it installs, adopts or updates the library; it is never taken
	// from a request.
	Origin LibraryOrigin `json:"origin,omitzero"`
}

// LibraryOrigin is the upstream a downloaded library tracks.
type LibraryOrigin struct {
	// Source is "github.com/<owner>/<repo>".
	Source string `json:"source"`
	// Commit is the full SHA the folder was installed or updated at.
	Commit string `json:"commit"`
	// TreeHash is libraries.TreeHash of the folder as installed, used to detect local edits.
	TreeHash string `json:"tree_hash,omitempty"`
}

// ThemeColors are the user's own accent colours for one theme, as "#rrggbb". Empty means the theme's own.
type ThemeColors struct {
	Primary   string `json:"primary,omitempty"`
	Secondary string `json:"secondary,omitempty"`
	Accent    string `json:"accent,omitempty"`
}

var hexColor = regexp.MustCompile(`^#[0-9a-f]{6}$`)

// Valid reports whether every colour that is set is a lowercase "#rrggbb".
func (t ThemeColors) Valid() bool {
	for _, color := range []string{t.Primary, t.Secondary, t.Accent} {
		if color != "" && !hexColor.MatchString(color) {
			return false
		}
	}
	return true
}

// Layout is an arrangement of the window's panes that the user saved under a name. The arrangement is
// the frontend's own JSON, kept as it is.
type Layout struct {
	Name        string          `json:"name"`
	Arrangement json.RawMessage `json:"arrangement"`
}

// ValidLayouts reports whether every layout has an arrangement and a name no other has, whatever its case.
func ValidLayouts(layouts []Layout) bool {
	seen := make(map[string]struct{}, len(layouts))
	for _, layout := range layouts {
		name := strings.ToLower(layout.Name)
		_, taken := seen[name]
		if taken || name == "" || name != strings.TrimSpace(name) || !bytes.HasPrefix(layout.Arrangement, []byte("{")) {
			return false
		}
		seen[name] = struct{}{}
	}
	return true
}

// Config holds persisted user settings for SliderCAD.
type Config struct {
	Libraries    []Library `json:"libraries"`
	PythonPath   string    `json:"python_path"`
	ExportDir    string    `json:"export_dir"`
	Theme        string    `json:"theme"`
	SectionStyle string    `json:"section_style,omitempty"` // empty means full width
	// ThemeColors is keyed by theme id.
	ThemeColors         map[string]ThemeColors `json:"theme_colors,omitempty"`
	Layouts             []Layout               `json:"layouts,omitempty"`
	PresetSaveScope     string                 `json:"preset_save_scope,omitempty"` // "user" or "library"
	OnboardingCompleted bool                   `json:"onboarding_completed,omitempty"`
	OnboardingSkipped   bool                   `json:"onboarding_skipped,omitempty"`
	EditorCommand       string                 `json:"editor_command,omitempty"`
	SlicerCommand       string                 `json:"slicer_command,omitempty"`
	RecentAgents        []string               `json:"recent_agents,omitempty"` // those the AI Agent pane has run (agent.Agent.ID), the latest first
	ExportQuality       string                 `json:"export_quality,omitempty"`
	DismissedSkillHash  string                 `json:"dismissed_skill_hash,omitempty"` // bundled skill hash whose update notice was dismissed
	CustomSkillDirs     []string               `json:"custom_skill_dirs,omitempty"`
	// CheckForUpdates turns automatic update checks on or off. Unset means the
	// mode's default; see UpdatesCheckEnabled.
	CheckForUpdates *bool `json:"check_for_updates,omitempty"`
	// DismissedAppVersion is the release (without "v") whose update notice the user has seen.
	DismissedAppVersion string `json:"dismissed_app_version,omitempty"`
}

// UpdatesCheckEnabled reports whether SliderCAD checks for updates on its own.
// Unless the user chose, the desktop app does and a headless server does not:
// a shared server should not phone out without its operator asking.
func (c Config) UpdatesCheckEnabled(hasDesktop bool) bool {
	if c.CheckForUpdates != nil {
		return *c.CheckForUpdates
	}
	return hasDesktop
}

// Store manages thread-safe loading and saving of Config.
type Store struct {
	mu                sync.RWMutex
	path              string
	cfg               Config
	loadErr           error
	corruptBackupPath string
}

var nonLibrarySlug = regexp.MustCompile(`[^a-z0-9]+`)

func defaultConfig() Config {
	return Config{
		Libraries:     []Library{},
		ExportDir:     DefaultExportDir(),
		Theme:         DefaultTheme,
		ExportQuality: "standard",
	}
}

func normalizeConfig(c *Config) {
	c.Libraries = NormalizeLibraries(c.Libraries)
	c.CustomSkillDirs = NormalizeCustomSkillDirs(c.CustomSkillDirs)
	// A blank export folder, from an older config or a cleared field, becomes
	// the default folder, so every reader sees a real path.
	if dir := ExpandPath(c.ExportDir); dir != "" {
		c.ExportDir = dir
	} else {
		c.ExportDir = DefaultExportDir()
	}
	if strings.TrimSpace(c.Theme) == "" {
		c.Theme = DefaultTheme
	}
	if strings.TrimSpace(c.ExportQuality) == "" {
		c.ExportQuality = "standard"
	}
}

func cloneConfig(src Config) Config {
	out := src
	out.Libraries = make([]Library, len(src.Libraries))
	copy(out.Libraries, src.Libraries)
	if len(src.CustomSkillDirs) > 0 {
		out.CustomSkillDirs = make([]string, len(src.CustomSkillDirs))
		copy(out.CustomSkillDirs, src.CustomSkillDirs)
	}
	out.ThemeColors = maps.Clone(src.ThemeColors)
	out.Layouts = slices.Clone(src.Layouts)
	out.RecentAgents = slices.Clone(src.RecentAgents)
	if src.CheckForUpdates != nil {
		v := *src.CheckForUpdates
		out.CheckForUpdates = &v
	}
	return out
}

// ExpandPath expands a leading "~" to the user's home directory and cleans the path.
func ExpandPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if trimmed == "~" {
				trimmed = home
			} else {
				trimmed = filepath.Join(home, trimmed[2:])
			}
		}
	}
	return filepath.Clean(trimmed)
}

func slugifyLibraryID(raw string) string {
	s := strings.ToLower(strings.TrimSpace(raw))
	s = nonLibrarySlug.ReplaceAllString(s, "-")
	s = strings.Trim(s, "-")
	if s == "" {
		return "library"
	}
	return s
}

func pathDedupeKey(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

// SamePath reports whether two filesystem paths refer to the same location after
// expanding leading "~" and cleaning separators (case-insensitive on Windows).
func SamePath(a, b string) bool {
	ea := ExpandPath(a)
	eb := ExpandPath(b)
	if ea == "" || eb == "" {
		return false
	}
	return pathDedupeKey(ea) == pathDedupeKey(eb)
}

// NormalizeLibraries cleans paths, drops empty/duplicate paths, assigns sensible display names
// (disambiguating colliding folder basenames when names were auto-derived), and ensures stable
// unique IDs for every library.
func NormalizeLibraries(libs []Library) []Library {
	type pending struct {
		id        string
		name      string
		path      string
		readOnly  bool
		origin    LibraryOrigin
		autoNamed bool
	}

	seenPaths := make(map[string]struct{}, len(libs))
	items := make([]pending, 0, len(libs))
	for _, lib := range libs {
		p := ExpandPath(lib.Path)
		if p == "" {
			continue
		}
		pk := pathDedupeKey(p)
		if _, dup := seenPaths[pk]; dup {
			continue
		}
		seenPaths[pk] = struct{}{}

		name := strings.TrimSpace(lib.Name)
		autoNamed := false
		if name == "" {
			base := filepath.Base(p)
			if base == "" || base == "." || base == string(os.PathSeparator) {
				base = "Library"
			}
			name = base
			autoNamed = true
		}

		items = append(items, pending{
			id:        strings.TrimSpace(lib.ID),
			name:      name,
			path:      p,
			readOnly:  lib.ReadOnly,
			origin:    lib.Origin,
			autoNamed: autoNamed,
		})
	}

	// If multiple libraries share the same case-insensitive name, disambiguate any
	// auto-named entries using their parent directory name (e.g. "code-cad (Documents)").
	nameCounts := make(map[string]int, len(items))
	for _, it := range items {
		nameCounts[strings.ToLower(it.name)]++
	}
	for i := range items {
		if items[i].autoNamed && nameCounts[strings.ToLower(items[i].name)] > 1 {
			parent := filepath.Base(filepath.Dir(items[i].path))
			if parent != "" && parent != "." && parent != string(os.PathSeparator) {
				items[i].name = fmt.Sprintf("%s (%s)", items[i].name, parent)
			}
		}
	}

	usedIDs := make(map[string]struct{}, len(items))
	out := make([]Library, 0, len(items))

	// First reserve existing valid unique IDs so renames/reorders never churn preset keys.
	reserved := make([]string, len(items))
	for i, it := range items {
		if it.id != "" {
			cand := slugifyLibraryID(it.id)
			if _, exists := usedIDs[cand]; !exists {
				usedIDs[cand] = struct{}{}
				reserved[i] = cand
			}
		}
	}

	for i, it := range items {
		id := reserved[i]
		if id == "" {
			baseSlug := slugifyLibraryID(it.name)
			if baseSlug == "library" {
				baseSlug = slugifyLibraryID(filepath.Base(it.path))
			}
			id = baseSlug
			for n := 2; ; n++ {
				if _, exists := usedIDs[id]; !exists {
					break
				}
				id = fmt.Sprintf("%s-%d", baseSlug, n)
			}
			usedIDs[id] = struct{}{}
		}
		out = append(out, Library{
			ID:       id,
			Name:     it.name,
			Path:     it.path,
			ReadOnly: it.readOnly,
			Origin:   it.origin,
		})
	}

	return out
}

// NormalizeCustomSkillDirs expands leading "~", cleans paths, drops empty
// entries, and deduplicates while preserving order.
func NormalizeCustomSkillDirs(dirs []string) []string {
	if len(dirs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(dirs))
	out := make([]string, 0, len(dirs))
	for _, d := range dirs {
		p := ExpandPath(d)
		if p == "" {
			continue
		}
		pk := pathDedupeKey(p)
		if _, dup := seen[pk]; dup {
			continue
		}
		seen[pk] = struct{}{}
		out = append(out, p)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ConfigDir returns ~/.config/slidercad (or OS equivalent), creating it if needed.
func ConfigDir() (string, error) {
	dir, err := configDirPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func configDirPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, AppDirName), nil
}

// FilePath returns the path of config.json without creating anything.
func FilePath() (string, error) {
	dir, err := configDirPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads config.json at path for a process that must not write anything, such as
// slidercad-cli. Unlike NewStore it neither creates folders nor backs up a corrupt file.
// A missing file returns an error satisfying errors.Is(err, fs.ErrNotExist).
func Load(path string) (Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return parseConfigBytes(data)
}

func studioDataDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	switch goos {
	case "darwin":
		home, err := userHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Caches", AppDirName), nil
	case "windows":
		if local := strings.TrimSpace(getenv("LOCALAPPDATA")); local != "" {
			return filepath.Join(local, AppDirName), nil
		}
		home, err := userHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "AppData", "Local", AppDirName), nil
	default:
		if xdg := strings.TrimSpace(getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Join(xdg, AppDirName), nil
		}
		home, err := userHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share", AppDirName), nil
	}
}

// StudioVenvDir returns the space-free OS-native path to SliderCAD's shared managed virtual environment:
// - darwin: ~/Library/Caches/slidercad/venv
// - windows: %LOCALAPPDATA%\slidercad\venv
// - linux/other: $XDG_DATA_HOME/slidercad/venv or ~/.local/share/slidercad/venv
func StudioVenvDir() (string, error) {
	return studioVenvDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func studioVenvDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	base, err := studioDataDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "venv"), nil
}

// CLIDir returns the folder slidercad-cli runs its Python from. The app writes the CLI, the
// worker it drives and the bundled slidercad package there on startup, beside the managed venv,
// so the launcher finds a stable copy rather than the worker's per-launch temp folder.
func CLIDir() (string, error) {
	return cliDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func cliDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	base, err := studioDataDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "cli"), nil
}

// OpenModelsDir returns the folder where running apps say which model they have open, for
// slidercad-cli to read (see internal/openmodel).
func OpenModelsDir() (string, error) {
	base, err := studioDataDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "open-models"), nil
}

// StudioToolsDir returns the OS-native path to SliderCAD's managed helper binaries directory (e.g. uv).
func StudioToolsDir() (string, error) {
	return studioToolsDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func studioToolsDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	base, err := studioDataDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "tools"), nil
}

// StudioUVPath returns the OS-native path to SliderCAD's managed uv binary.
func StudioUVPath() (string, error) {
	return studioUVPathForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func studioUVPathForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	toolsDir, err := studioToolsDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	name := "uv"
	if goos == "windows" {
		name = "uv.exe"
	}
	return filepath.Join(toolsDir, name), nil
}

// VenvPythonExecutable returns the expected Python executable inside a venv directory.
func VenvPythonExecutable(venvDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venvDir, "Scripts", "python.exe")
	}
	return filepath.Join(venvDir, "bin", "python")
}

// StudioVenvPython returns the Python executable inside SliderCAD's shared managed venv if present.
func StudioVenvPython() string {
	venvDir, err := StudioVenvDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(venvDir, "bin", "python"),
		filepath.Join(venvDir, "bin", "python3"),
	}
	if runtime.GOOS == "windows" {
		candidates = []string{
			filepath.Join(venvDir, "Scripts", "python.exe"),
		}
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

// FindDirVenvPython returns the Python executable inside <dir>/.venv or <dir>/venv if present.
func FindDirVenvPython(dir string) string {
	root := ExpandPath(dir)
	if root == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(root, ".venv", "bin", "python"),
		filepath.Join(root, ".venv", "bin", "python3"),
		filepath.Join(root, "venv", "bin", "python"),
		filepath.Join(root, "venv", "bin", "python3"),
	}
	if runtime.GOOS == "windows" {
		candidates = []string{
			filepath.Join(root, ".venv", "Scripts", "python.exe"),
			filepath.Join(root, "venv", "Scripts", "python.exe"),
		}
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

func parseConfigBytes(data []byte) (Config, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return Config{}, errors.New("config.json is empty")
	}
	var rawObj map[string]json.RawMessage
	if err := json.Unmarshal(data, &rawObj); err != nil {
		return Config{}, err
	}
	if rawObj == nil {
		return Config{}, errors.New("config.json must contain a JSON object")
	}
	loaded := defaultConfig()
	if err := json.Unmarshal(data, &loaded); err != nil {
		return Config{}, err
	}
	normalizeConfig(&loaded)
	return loaded, nil
}

func backupCorruptConfig(origPath string, data []byte) string {
	ts := time.Now().UTC().Format("20060102T150405Z")
	candidate := fsutil.UniquePath(fmt.Sprintf("%s.corrupt.%s", origPath, ts))
	if err := fsutil.WriteFileAtomic(candidate, data, 0o600); err != nil {
		return ""
	}
	return candidate
}

// NewStore loads existing config from disk or initializes defaults.
// If an existing config.json is corrupt, NewStore backs it up to
// config.json.corrupt.<timestamp>, preserves the original file on disk,
// records LoadError(), and initializes clean defaults in memory.
func NewStore() (*Store, error) {
	if _, err := ConfigDir(); err != nil {
		return nil, err
	}
	p, err := FilePath()
	if err != nil {
		return nil, err
	}
	s := &Store{
		path: p,
		cfg:  defaultConfig(),
	}

	data, err := os.ReadFile(p)
	if err != nil {
		if os.IsNotExist(err) {
			return s, nil
		}
		return nil, err
	}

	loaded, parseErr := parseConfigBytes(data)
	if parseErr != nil {
		s.loadErr = parseErr
		s.corruptBackupPath = backupCorruptConfig(p, data)
		return s, nil
	}
	s.cfg = loaded
	return s, nil
}

// LoadError returns any parse/schema error encountered when loading config.json at startup.
func (s *Store) LoadError() error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.loadErr
}

// CorruptBackupPath returns the backup file path created when a corrupt config.json was detected.
func (s *Store) CorruptBackupPath() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.corruptBackupPath
}

// Get returns a deep copy of the current configuration.
func (s *Store) Get() Config {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return cloneConfig(s.cfg)
}

// Update atomically updates and persists configuration.
func (s *Store) Update(fn func(*Config)) (Config, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := cloneConfig(s.cfg)
	fn(&next)
	normalizeConfig(&next)

	data, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return cloneConfig(s.cfg), err
	}
	if err := fsutil.WriteFileAtomic(s.path, append(data, '\n'), 0o644); err != nil {
		return cloneConfig(s.cfg), err
	}
	s.cfg = next
	s.loadErr = nil
	return cloneConfig(s.cfg), nil
}

// FindLibrary returns the configured library with the given ID, if present.
func (c Config) FindLibrary(id string) (Library, bool) {
	for _, lib := range c.Libraries {
		if lib.ID == id {
			return lib, true
		}
	}
	return Library{}, false
}

// LibraryReadOnly reports whether the library holding modelID (a canonical
// "<library_id>/<rel_local_id>" ID, or a bare library ID) is read-only. An unknown library is not.
func (c Config) LibraryReadOnly(modelID string) (Library, bool) {
	libID, _, _ := strings.Cut(modelID, "/")
	lib, ok := c.FindLibrary(libID)
	return lib, ok && lib.ReadOnly
}

// LibraryRoots returns all configured library root paths in order.
func (c Config) LibraryRoots() []string {
	roots := make([]string, 0, len(c.Libraries))
	for _, lib := range c.Libraries {
		if lib.Path != "" {
			roots = append(roots, lib.Path)
		}
	}
	return roots
}

// ResolvePython determines the shared Python executable to use:
// 1. Explicit PythonPath if set
// 2. Shared SliderCAD-managed venv (StudioVenvDir()) if present
// 3. First configured library containing a .venv or venv Python executable
// 4. Fallback to "python3" (or "python" on Windows)
func (c Config) ResolvePython() string {
	if py := strings.TrimSpace(c.PythonPath); py != "" {
		return ExpandPath(py)
	}
	if studioPy := StudioVenvPython(); studioPy != "" {
		return studioPy
	}
	for _, lib := range c.Libraries {
		if libPy := FindDirVenvPython(lib.Path); libPy != "" {
			return libPy
		}
	}
	if runtime.GOOS == "windows" {
		return "python"
	}
	if _, err := exec.LookPath("python3"); err == nil {
		return "python3"
	}
	if _, err := exec.LookPath("python"); err == nil {
		return "python"
	}
	return "python3"
}

// NeedsOnboarding returns true when the user has neither completed nor skipped onboarding
// and has not configured any model libraries yet.
func (c Config) NeedsOnboarding() bool {
	return !c.OnboardingCompleted && !c.OnboardingSkipped && len(c.Libraries) == 0
}

// DefaultWorkspaceDir returns the managed parent directory for what SliderCAD
// creates on the user's behalf: <Documents>/slidercad when ~/Documents exists, or
// <home>/slidercad otherwise. Empty when there is no home directory.
func DefaultWorkspaceDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	baseDir := home
	docsDir := filepath.Join(home, "Documents")
	if st, err := os.Stat(docsDir); err == nil && st.IsDir() {
		baseDir = docsDir
	}
	return filepath.Join(baseDir, AppDirName)
}

// DefaultExportDir is the export folder a new config starts with. It is
// deliberately outside every model library.
func DefaultExportDir() string {
	base := DefaultWorkspaceDir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "exports")
}
