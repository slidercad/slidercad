package config

import (
	"bytes"
	"cmp"
	"encoding/json"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

const (
	AppDirName   = "slidercad"
	DefaultTheme = "slider-dark"
)

// SectionStyle is how panes draw their sections: the Explorer's libraries and the parameter groups.
type SectionStyle string

const (
	SectionStyleFullWidth SectionStyle = "full-width"
	SectionStyleCards     SectionStyle = "cards"
)

// ExportQuality names how finely an export is tessellated; "custom" takes its own deflections.
type ExportQuality string

const (
	QualityDraft    ExportQuality = "draft"
	QualityStandard ExportQuality = "standard"
	QualityFine     ExportQuality = "fine"
	QualityCustom   ExportQuality = "custom"
)

// ThemeColors are the user's own accent colours for one theme, as "#rrggbb". Empty means the theme's own.
//
//ts:export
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
// the frontend's own JSON, kept as it is: it may have been saved by another version.
//
//ts:export SavedLayout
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
//
//ts:export
type Config struct {
	Libraries  []Library `json:"libraries"`
	PythonPath string    `json:"python_path"`
	// ExportDir is where exports are saved. Never blank: the default folder is filled in.
	ExportDir    string       `json:"export_dir"`
	Theme        string       `json:"theme"`
	SectionStyle SectionStyle `json:"section_style,omitempty"` // empty means full width
	// ThemeColors is keyed by theme id.
	ThemeColors         map[string]ThemeColors `json:"theme_colors,omitempty"`
	Layouts             []Layout               `json:"layouts,omitempty"`
	PresetSaveScope     string                 `json:"preset_save_scope,omitempty"` // "user" or "library"
	OnboardingCompleted bool                   `json:"onboarding_completed,omitempty"`
	OnboardingSkipped   bool                   `json:"onboarding_skipped,omitempty"`
	EditorCommand       string                 `json:"editor_command,omitempty"`
	SlicerCommand       string                 `json:"slicer_command,omitempty"`
	RecentAgents        []string               `json:"recent_agents,omitempty"` // those the AI Agent pane has run (agent.Agent.ID), the latest first
	ExportQuality       ExportQuality          `json:"export_quality,omitempty"`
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

func defaultConfig() Config {
	return Config{
		Libraries:     []Library{},
		ExportDir:     DefaultExportDir(),
		Theme:         DefaultTheme,
		ExportQuality: QualityStandard,
	}
}

func normalizeConfig(c *Config) {
	c.Libraries = NormalizeLibraries(c.Libraries)
	c.CustomSkillDirs = NormalizeCustomSkillDirs(c.CustomSkillDirs)
	// A blank export folder, from an older config or a cleared field, becomes
	// the default folder, so every reader sees a real path.
	c.ExportDir = cmp.Or(ExpandPath(c.ExportDir), DefaultExportDir())
	if strings.TrimSpace(c.Theme) == "" {
		c.Theme = DefaultTheme
	}
	if strings.TrimSpace(string(c.ExportQuality)) == "" {
		c.ExportQuality = QualityStandard
	}
}

func cloneConfig(src Config) Config {
	out := src
	out.Libraries = slices.Clone(src.Libraries)
	out.CustomSkillDirs = slices.Clone(src.CustomSkillDirs)
	out.ThemeColors = maps.Clone(src.ThemeColors)
	out.Layouts = slices.Clone(src.Layouts)
	out.RecentAgents = slices.Clone(src.RecentAgents)
	if src.CheckForUpdates != nil {
		v := *src.CheckForUpdates
		out.CheckForUpdates = &v
	}
	return out
}

// NormalizeCustomSkillDirs expands leading "~", cleans paths, drops empty
// entries, and deduplicates while preserving order.
func NormalizeCustomSkillDirs(dirs []string) []string {
	var out []string
	seen := make(map[string]struct{}, len(dirs))
	for _, dir := range dirs {
		dir = ExpandPath(dir)
		key := fsutil.PathKey(dir)
		if _, dup := seen[key]; dup || dir == "" {
			continue
		}
		seen[key] = struct{}{}
		out = append(out, dir)
	}
	return out
}

// NeedsOnboarding returns true when the user has neither completed nor skipped onboarding
// and has not configured any model libraries yet.
func (c Config) NeedsOnboarding() bool {
	return !c.OnboardingCompleted && !c.OnboardingSkipped && len(c.Libraries) == 0
}
