package skills

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// Status describes how an installed copy compares with the bundled skill.
type Status string

const (
	StatusNotInstalled    Status = "not_installed"
	StatusUpToDate        Status = "up_to_date"
	StatusUpdateAvailable Status = "update_available"
	// StatusModified marks a copy that differs from what SliderCAD wrote:
	// edited, hand-copied, or unreadable. It is replaced only when asked to.
	StatusModified Status = "modified"
	// StatusSymlink marks a location reached through a symlink or junction.
	StatusSymlink Status = "symlink"
	// StatusMissing marks a tracked custom folder whose parent no longer exists.
	StatusMissing Status = "missing"
)

// TargetStatus is the state of one supported agent's global skill folder.
type TargetStatus struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Path     string `json:"path"`
	Detected bool   `json:"detected"`
	// ReadsShared is true when this agent also loads skills from the shared
	// folder, so installing into both leaves two copies of the same skill.
	ReadsShared bool   `json:"reads_shared"`
	Custom      bool   `json:"custom,omitempty"`
	Status      Status `json:"status"`
	// InstalledAt is when SliderCAD wrote the copy, in RFC 3339. Empty when there is none of its own.
	InstalledAt string `json:"installed_at,omitempty"`
	// LinkedTo is the ID of the tracked custom folder a symlinked target
	// resolves to, so the agent's real state can be read from that folder.
	LinkedTo string `json:"linked_to,omitempty"`
	// DisplayPath is the folder holding the skill, shortened to ~ under the home
	// directory, for a compact list; Path stays the exact destination.
	DisplayPath string `json:"display_path"`
}

// rejectLink fails when p exists and is a link.
func rejectLink(p string) error {
	info, err := os.Lstat(p)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("inspect %s: %w", p, err)
	}
	if fsutil.IsLink(p, info) {
		return fmt.Errorf("%w: %s", ErrSymlink, p)
	}
	return nil
}

// checkLinks rejects links in every path segment below base down to destDir and
// in everything inside destDir. base itself and its ancestors are not checked,
// because system-level links above a home directory are normal.
func checkLinks(base, destDir string) error {
	rel, err := filepath.Rel(base, destDir)
	if err != nil {
		return fmt.Errorf("resolve %s: %w", destDir, err)
	}
	if rel != "." {
		cur := base
		for _, seg := range strings.Split(rel, string(filepath.Separator)) {
			cur = filepath.Join(cur, seg)
			if err := rejectLink(cur); err != nil {
				return err
			}
		}
	}
	return filepath.WalkDir(destDir, func(p string, _ fs.DirEntry, walkErr error) error {
		if errors.Is(walkErr, fs.ErrNotExist) {
			return nil
		}
		if walkErr != nil {
			return fmt.Errorf("inspect %s: %w", p, walkErr)
		}
		return rejectLink(p)
	})
}

// inspect compares the copy at destDir with the bundled skill. Link checks run
// first so an absent target under a linked parent still reports StatusSymlink.
func inspect(base, destDir, embeddedHash string) (Status, error) {
	if err := checkLinks(base, destDir); err != nil {
		if errors.Is(err, ErrSymlink) {
			return StatusSymlink, err
		}
		return StatusModified, err
	}
	info, err := os.Lstat(destDir)
	if errors.Is(err, fs.ErrNotExist) {
		return StatusNotInstalled, nil
	}
	if err != nil {
		return StatusModified, fmt.Errorf("inspect %s: %w", destDir, err)
	}
	if !info.IsDir() {
		return StatusModified, nil
	}

	data, err := os.ReadFile(filepath.Join(destDir, ManifestName))
	if errors.Is(err, fs.ErrNotExist) {
		return StatusModified, nil
	}
	if err != nil {
		return StatusModified, fmt.Errorf("read skill manifest: %w", err)
	}
	var m Manifest
	if json.Unmarshal(data, &m) != nil || m.SchemaVersion != ManifestSchemaVersion || m.SkillName != SkillName {
		return StatusModified, nil
	}

	diskHash, err := ContentHash(os.DirFS(destDir))
	if err != nil {
		return StatusModified, err
	}
	switch {
	case diskHash != m.ContentHash:
		return StatusModified, nil
	case m.ContentHash != embeddedHash:
		return StatusUpdateAvailable, nil
	default:
		return StatusUpToDate, nil
	}
}

// installedAt reads when the copy at destDir was written, if it is as SliderCAD wrote it.
func installedAt(destDir string, status Status) string {
	if status != StatusUpToDate && status != StatusUpdateAvailable {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(destDir, ManifestName))
	var m Manifest
	if err != nil || json.Unmarshal(data, &m) != nil {
		return ""
	}
	return m.InstalledAt
}

// Inspect reports the state of every supported agent target under homeDir.
func Inspect(homeDir, embeddedHash string) []TargetStatus {
	out := make([]TargetStatus, 0, len(targets))
	for _, t := range targets {
		dest := t.installDir(homeDir)
		// An inspection error already yields StatusModified, which blocks a
		// silent overwrite; installing surfaces the underlying reason.
		status, _ := inspect(homeDir, dest, embeddedHash)
		out = append(out, TargetStatus{
			ID:          t.id,
			Label:       t.label,
			Path:        dest,
			DisplayPath: DisplayPath(homeDir, dest),
			Detected:    t.detected(homeDir),
			ReadsShared: t.readsShared,
			Status:      status,
			InstalledAt: installedAt(dest, status),
		})
	}
	return out
}

// InspectCustomDir inspects one tracked custom folder, anchored at its parent
// directory so OS-level links above it (such as /var -> /private/var) are allowed.
func InspectCustomDir(destDir, embeddedHash string) (Status, error) {
	dest := ResolveCustomDest(destDir)
	if dest == "" {
		return StatusMissing, ErrMissingDir
	}
	parent := filepath.Dir(dest)
	if err := rejectLink(parent); err != nil {
		if errors.Is(err, ErrSymlink) {
			return StatusSymlink, err
		}
		return StatusModified, err
	}
	info, err := os.Lstat(parent)
	if errors.Is(err, fs.ErrNotExist) {
		return StatusMissing, nil
	}
	if err != nil {
		return StatusMissing, fmt.Errorf("inspect %s: %w", parent, err)
	}
	if !info.IsDir() {
		return StatusMissing, fmt.Errorf("%w: %s", ErrMissingDir, parent)
	}
	return inspect(parent, dest, embeddedHash)
}

// InspectCustom reports the state of every tracked custom folder, skipping
// duplicates and any path that matches a built-in agent target.
func InspectCustom(customDirs []string, homeDir, embeddedHash string) []TargetStatus {
	if len(customDirs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(customDirs))
	out := make([]TargetStatus, 0, len(customDirs))
	for _, dir := range customDirs {
		dest := ResolveCustomDest(dir)
		if dest == "" {
			continue
		}
		if _, isBuiltIn := MatchBuiltInTarget(homeDir, dest); isBuiltIn {
			continue
		}
		id := CustomTargetID(dest)
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		status, _ := InspectCustomDir(dest, embeddedHash)
		out = append(out, TargetStatus{
			ID:          id,
			Label:       DisplayPath(homeDir, dest),
			Path:        dest,
			DisplayPath: DisplayPath(homeDir, dest),
			Detected:    true,
			Custom:      true,
			Status:      status,
			InstalledAt: installedAt(dest, status),
		})
	}
	return out
}

// LinkTargets sets LinkedTo on every symlinked built-in target whose resolved
// skill folder is another target in statuses (either a tracked custom folder or
// a built-in folder such as ~/.agents/skills). SliderCAD still never writes
// through the link; it only reports what the agent will load.
func LinkTargets(statuses []TargetStatus) {
	resolved := make(map[string]string)
	for _, s := range statuses {
		if s.Status == StatusSymlink {
			continue
		}
		if real, err := resolveTargetRealPath(s.Path); err == nil {
			resolved[s.ID] = real
		}
	}
	if len(resolved) == 0 {
		return
	}
	for i := range statuses {
		s := &statuses[i]
		if s.Custom || s.Status != StatusSymlink {
			continue
		}
		real, err := resolveTargetRealPath(s.Path)
		if err != nil {
			continue
		}
		for _, c := range statuses {
			if c.ID != s.ID && resolved[c.ID] != "" && samePath(resolved[c.ID], real) {
				s.LinkedTo = c.ID
				break
			}
		}
	}
}

func resolveTargetRealPath(path string) (string, error) {
	real, err := filepath.EvalSymlinks(path)
	if err == nil {
		return real, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	parentReal, perr := filepath.EvalSymlinks(filepath.Dir(path))
	if perr != nil {
		return "", perr
	}
	return filepath.Join(parentReal, filepath.Base(path)), nil
}
