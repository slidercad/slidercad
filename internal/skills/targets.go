package skills

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// SharedTargetID is the target every readsShared agent loads skills from.
const SharedTargetID = "agents"

// CustomIDPrefix prefixes server-assigned IDs for tracked custom folders.
const CustomIDPrefix = "custom:"

// target is one agent in the fixed global install allowlist. All directories are
// slash-separated and relative to the home directory.
type target struct {
	id     string
	label  string
	detect []string
	root   string
	// readsShared marks an agent that also loads skills from SharedTargetID's
	// folder, so a copy in both places is redundant.
	readsShared bool
}

var targets = []target{
	{id: "claude", label: "Claude Code", detect: []string{".claude"}, root: ".claude"},
	{id: "antigravity", label: "Antigravity", detect: []string{".gemini/config", ".gemini/antigravity"}, root: ".gemini/config"},
	{id: "codex", label: "Codex / ChatGPT", detect: []string{".codex"}, root: ".codex", readsShared: true},
	{id: "cursor", label: "Cursor", detect: []string{".cursor"}, root: ".cursor", readsShared: true},
	{id: "copilot", label: "GitHub Copilot", detect: []string{".copilot"}, root: ".copilot", readsShared: true},
	{id: "windsurf", label: "Windsurf", detect: []string{".codeium/windsurf", ".windsurf"}, root: ".codeium/windsurf", readsShared: true},
	{id: SharedTargetID, label: "Shared (~/.agents/skills)", detect: []string{".agents"}, root: ".agents"},
}

func findTarget(id string) (target, bool) {
	for _, t := range targets {
		if t.id == id {
			return t, true
		}
	}
	return target{}, false
}

func homeHasDir(homeDir, rel string) bool {
	info, err := os.Stat(filepath.Join(homeDir, filepath.FromSlash(rel)))
	return err == nil && info.IsDir()
}

func (t target) detected(homeDir string) bool {
	for _, rel := range t.detect {
		if homeHasDir(homeDir, rel) {
			return true
		}
	}
	return false
}

func (t target) installDir(homeDir string) string {
	root := t.root
	if t.id == "windsurf" && homeHasDir(homeDir, ".windsurf") && !homeHasDir(homeDir, ".codeium/windsurf") {
		root = ".windsurf"
	}
	return filepath.Join(homeDir, filepath.FromSlash(root), "skills", SkillName)
}

// ResolveCustomDest normalizes a user-chosen folder into the skill destination
// path. A folder already named after the skill is the destination itself;
// otherwise the skill is placed in a subfolder of it.
func ResolveCustomDest(chosenDir string) string {
	if strings.TrimSpace(chosenDir) == "" {
		return ""
	}
	chosen := filepath.Clean(chosenDir)
	if filepath.Base(chosen) == SkillName {
		return chosen
	}
	return filepath.Join(chosen, SkillName)
}

func samePath(a, b string) bool {
	ca, cb := filepath.Clean(a), filepath.Clean(b)
	if runtime.GOOS == "windows" {
		return strings.EqualFold(ca, cb)
	}
	return ca == cb
}

// CustomTargetID returns a deterministic opaque ID for a custom skill
// destination path.
func CustomTargetID(destDir string) string {
	clean := filepath.Clean(destDir)
	if runtime.GOOS == "windows" {
		clean = strings.ToLower(clean)
	}
	sum := sha256.Sum256([]byte(clean))
	return CustomIDPrefix + hex.EncodeToString(sum[:6])
}

// MatchBuiltInTarget reports whether destDir matches any built-in agent target
// under homeDir, returning its target ID when it does.
func MatchBuiltInTarget(homeDir, destDir string) (string, bool) {
	for _, t := range targets {
		if samePath(t.installDir(homeDir), destDir) {
			return t.id, true
		}
	}
	return "", false
}

// DisplayPath returns the folder that holds the skill at dest, written relative
// to homeDir as ~/... (with the OS separator) when it lies inside it.
func DisplayPath(homeDir, dest string) string {
	dir := filepath.Dir(filepath.Clean(dest))
	if homeDir == "" {
		return dir
	}
	rel, err := filepath.Rel(filepath.Clean(homeDir), dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return dir
	}
	if rel == "." {
		return "~"
	}
	return "~" + string(filepath.Separator) + rel
}
