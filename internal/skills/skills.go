// Package skills installs and packages the bundled SliderCAD modeling skill for
// AI coding agents. Callers supply the skill filesystem and the home directory.
package skills

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	// SkillName is the folder name of the skill inside an agent's skills directory.
	SkillName = "slidercad-modeling"
	// Build123dVersion is the build123d release the bundled skill was checked against.
	Build123dVersion = "0.13.0"
	// ManifestName is the metadata file written into every installed copy.
	ManifestName = ".slidercad-skill.json"
	// ManifestSchemaVersion is the on-disk format version of ManifestName.
	ManifestSchemaVersion = 1
)

// Status describes how an installed copy compares with the bundled skill.
type Status string

const (
	StatusNotInstalled    Status = "not_installed"
	StatusUpToDate        Status = "up_to_date"
	StatusUpdateAvailable Status = "update_available"
	// StatusModified marks a copy that must not be replaced without a backup:
	// edited, hand-copied, unreadable, or reached through a link.
	StatusModified Status = "modified"
)

var (
	ErrModified      = errors.New("existing skill folder has local changes")
	ErrSymlink       = errors.New("refusing to write through symlink")
	ErrUnknownTarget = errors.New("unknown skill target")
)

// Manifest is the content of ManifestName.
type Manifest struct {
	SchemaVersion    int    `json:"schema_version"`
	SkillName        string `json:"skill_name"`
	AppVersion       string `json:"app_version"`
	ContentHash      string `json:"content_hash"`
	Build123dVersion string `json:"build123d_version"`
	InstalledAt      string `json:"installed_at"`
}

// TargetStatus is the state of one supported agent's global skill folder.
type TargetStatus struct {
	ID       string `json:"id"`
	Label    string `json:"label"`
	Path     string `json:"path"`
	Detected bool   `json:"detected"`
	Status   Status `json:"status"`
}

// InstallResult reports where a skill copy landed. BackupPath is set when a
// modified copy was moved aside first.
type InstallResult struct {
	Path       string `json:"path"`
	BackupPath string `json:"backup_path,omitempty"`
}

// target is one agent in the fixed global install allowlist. All directories are
// slash-separated and relative to the home directory.
type target struct {
	id     string
	label  string
	detect []string
	root   string
}

var targets = []target{
	{id: "claude", label: "Claude Code", detect: []string{".claude"}, root: ".claude"},
	{id: "antigravity", label: "Antigravity", detect: []string{".gemini/config", ".gemini/antigravity"}, root: ".gemini/config"},
	{id: "codex", label: "Codex", detect: []string{".codex"}, root: ".codex"},
	{id: "cursor", label: "Cursor", detect: []string{".cursor"}, root: ".cursor"},
	{id: "copilot", label: "GitHub Copilot", detect: []string{".copilot"}, root: ".copilot"},
	{id: "windsurf", label: "Windsurf", detect: []string{".codeium/windsurf", ".windsurf"}, root: ".codeium/windsurf"},
	{id: "agents", label: "Shared (~/.agents/skills)", detect: []string{".agents"}, root: ".agents"},
}

func findTarget(id string) (target, bool) {
	for _, t := range targets {
		if t.id == id {
			return t, true
		}
	}
	return target{}, false
}

// IsTargetID reports whether id names a supported global install target.
func IsTargetID(id string) bool {
	_, ok := findTarget(id)
	return ok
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

// skillFiles lists the slash-separated paths of the files that make up a skill
// tree, in sorted order.
func skillFiles(fsys fs.FS) ([]string, error) {
	var files []string
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		switch d.Name() {
		case ManifestName, ".DS_Store", "Thumbs.db":
			return nil
		}
		if !d.IsDir() {
			files = append(files, p)
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list skill files: %w", err)
	}
	sort.Strings(files)
	return files, nil
}

// ContentHash returns a "sha256:<hex>" digest of a skill tree. Line endings are
// normalized so that checkouts and builds on different platforms agree.
func ContentHash(skillFS fs.FS) (string, error) {
	files, err := skillFiles(skillFS)
	if err != nil {
		return "", err
	}
	h := sha256.New()
	for _, rel := range files {
		data, err := fs.ReadFile(skillFS, rel)
		if err != nil {
			return "", fmt.Errorf("hash skill file %s: %w", rel, err)
		}
		data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		fmt.Fprintf(h, "%s\x00%d\x00", rel, len(data))
		h.Write(data)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}

func buildManifest(skillFS fs.FS, appVersion string, now time.Time) ([]byte, error) {
	hash, err := ContentHash(skillFS)
	if err != nil {
		return nil, err
	}
	data, err := json.MarshalIndent(Manifest{
		SchemaVersion:    ManifestSchemaVersion,
		SkillName:        SkillName,
		AppVersion:       appVersion,
		ContentHash:      hash,
		Build123dVersion: Build123dVersion,
		InstalledAt:      now.UTC().Format(time.RFC3339),
	}, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("encode skill manifest: %w", err)
	}
	return append(data, '\n'), nil
}

// isLink reports symlinks and Windows junctions. Go reports a junction as an
// irregular non-directory rather than as a symlink.
func isLink(mode fs.FileMode) bool {
	if mode&fs.ModeSymlink != 0 {
		return true
	}
	return mode&fs.ModeIrregular != 0 && !mode.IsDir()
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
	if isLink(info.Mode()) {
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

// inspect compares the copy at destDir with the bundled skill. A copy that
// cannot be inspected safely is reported as modified along with the reason.
func inspect(base, destDir, embeddedHash string) (Status, error) {
	info, err := os.Lstat(destDir)
	if errors.Is(err, fs.ErrNotExist) {
		return StatusNotInstalled, nil
	}
	if err != nil {
		return StatusModified, fmt.Errorf("inspect %s: %w", destDir, err)
	}
	if err := checkLinks(base, destDir); err != nil {
		return StatusModified, err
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

// Inspect reports the state of every supported agent target under homeDir.
func Inspect(homeDir, embeddedHash string) []TargetStatus {
	out := make([]TargetStatus, 0, len(targets))
	for _, t := range targets {
		dest := t.installDir(homeDir)
		// An inspection error already yields StatusModified, which blocks a
		// silent overwrite; installing surfaces the underlying reason.
		status, _ := inspect(homeDir, dest, embeddedHash)
		out = append(out, TargetStatus{
			ID:       t.id,
			Label:    t.label,
			Path:     dest,
			Detected: t.detected(homeDir),
			Status:   status,
		})
	}
	return out
}

// InstallToTarget installs the skill into an allowlisted agent folder under
// homeDir. The result carries the destination path even when it fails.
func InstallToTarget(skillFS fs.FS, homeDir, targetID, appVersion string, backupModified bool) (InstallResult, error) {
	t, ok := findTarget(targetID)
	if !ok {
		return InstallResult{}, fmt.Errorf("%w: %q", ErrUnknownTarget, targetID)
	}
	return install(skillFS, homeDir, t.installDir(homeDir), appVersion, backupModified)
}

// InstallToDir installs the skill into a user-chosen folder. A folder already
// named after the skill is the destination itself; otherwise the skill is placed
// in a subfolder of it.
func InstallToDir(skillFS fs.FS, chosenDir, appVersion string, backupModified bool) (InstallResult, error) {
	chosen := filepath.Clean(chosenDir)
	dest := chosen
	if filepath.Base(chosen) != SkillName {
		dest = filepath.Join(chosen, SkillName)
	}
	if err := rejectLink(chosen); err != nil {
		return InstallResult{Path: dest}, err
	}
	return install(skillFS, chosen, dest, appVersion, backupModified)
}

func install(skillFS fs.FS, base, destDir, appVersion string, backupModified bool) (InstallResult, error) {
	result := InstallResult{Path: destDir}

	// Checked even when destDir is absent, so a linked parent is never written through.
	if err := checkLinks(base, destDir); err != nil {
		return result, err
	}
	embeddedHash, err := ContentHash(skillFS)
	if err != nil {
		return result, err
	}
	status, err := inspect(base, destDir, embeddedHash)
	if err != nil {
		return result, err
	}
	if status == StatusModified && !backupModified {
		return result, fmt.Errorf("%w: %s", ErrModified, destDir)
	}

	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return result, fmt.Errorf("create skills folder: %w", err)
	}
	staged, err := os.MkdirTemp(parent, ".slidercad-skill-tmp-*")
	if err != nil {
		return result, fmt.Errorf("create staging folder: %w", err)
	}
	// A no-op once the staged folder has been renamed into place.
	defer os.RemoveAll(staged)

	if err := writeSkill(staged, skillFS, appVersion); err != nil {
		return result, err
	}
	result.BackupPath, err = swapInto(staged, destDir, status)
	return result, err
}

func writeSkill(dir string, skillFS fs.FS, appVersion string) error {
	// os.MkdirTemp creates the folder owner-only.
	if err := os.Chmod(dir, 0o755); err != nil {
		return fmt.Errorf("set skill folder permissions: %w", err)
	}
	files, err := skillFiles(skillFS)
	if err != nil {
		return err
	}
	for _, rel := range files {
		data, err := fs.ReadFile(skillFS, rel)
		if err != nil {
			return fmt.Errorf("read skill file %s: %w", rel, err)
		}
		out := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return fmt.Errorf("create folder for %s: %w", rel, err)
		}
		if err := os.WriteFile(out, data, 0o644); err != nil {
			return fmt.Errorf("write skill file %s: %w", rel, err)
		}
	}
	manifest, err := buildManifest(skillFS, appVersion, time.Now())
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, ManifestName), manifest, 0o644); err != nil {
		return fmt.Errorf("write skill manifest: %w", err)
	}
	return nil
}

// swapInto renames staged to destDir. Any existing copy is moved aside first and
// restored if the swap fails. A modified copy is kept as a backup, whose path is
// returned; any other copy is deleted.
func swapInto(staged, destDir string, status Status) (string, error) {
	var aside, discard, backup string
	var err error
	switch status {
	case StatusNotInstalled:
	case StatusModified:
		if backup, err = nextBackupPath(destDir, time.Now()); err != nil {
			return "", err
		}
		aside = backup
	default:
		if discard, err = os.MkdirTemp(filepath.Dir(destDir), ".slidercad-skill-old-*"); err != nil {
			return "", fmt.Errorf("create folder for the previous copy: %w", err)
		}
		aside = filepath.Join(discard, SkillName)
	}

	if aside != "" {
		if err := renameWithRetry(destDir, aside); err != nil {
			if discard != "" {
				_ = os.Remove(discard)
			}
			return "", fmt.Errorf("move existing skill aside: %w", err)
		}
	}
	if err := renameWithRetry(staged, destDir); err != nil {
		if aside != "" {
			if restoreErr := renameWithRetry(aside, destDir); restoreErr != nil {
				return "", fmt.Errorf("install skill (previous copy left at %s): %w", aside, errors.Join(err, restoreErr))
			}
		}
		if discard != "" {
			_ = os.Remove(discard)
		}
		return "", fmt.Errorf("install skill: %w", err)
	}
	if discard != "" {
		// The new copy is in place; a leftover old copy is only clutter.
		_ = os.RemoveAll(discard)
	}
	return backup, nil
}

func nextBackupPath(destDir string, now time.Time) (string, error) {
	base := destDir + ".bak-" + now.UTC().Format("20060102-150405")
	candidate := base
	for n := 2; ; n++ {
		_, err := os.Lstat(candidate)
		if errors.Is(err, fs.ErrNotExist) {
			return candidate, nil
		}
		if err != nil {
			return "", fmt.Errorf("choose backup folder: %w", err)
		}
		candidate = fmt.Sprintf("%s-%d", base, n)
	}
}

// renameWithRetry rides out transient locks held by scanners and indexers.
func renameWithRetry(src, dst string) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" && !os.IsPermission(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 15 * time.Millisecond)
	}
	return err
}

// BuildZip packages the skill as a zip archive holding a single SkillName folder.
func BuildZip(skillFS fs.FS, appVersion string) ([]byte, error) {
	now := time.Now()
	manifest, err := buildManifest(skillFS, appVersion, now)
	if err != nil {
		return nil, err
	}
	files, err := skillFiles(skillFS)
	if err != nil {
		return nil, err
	}

	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(rel string, data []byte) error {
		w, err := zw.CreateHeader(&zip.FileHeader{
			Name:     path.Join(SkillName, rel),
			Method:   zip.Deflate,
			Modified: now,
		})
		if err != nil {
			return fmt.Errorf("add %s to zip: %w", rel, err)
		}
		if _, err := w.Write(data); err != nil {
			return fmt.Errorf("write %s to zip: %w", rel, err)
		}
		return nil
	}

	for _, rel := range files {
		data, err := fs.ReadFile(skillFS, rel)
		if err != nil {
			return nil, fmt.Errorf("read skill file %s: %w", rel, err)
		}
		if err := add(rel, data); err != nil {
			return nil, err
		}
	}
	if err := add(ManifestName, manifest); err != nil {
		return nil, err
	}
	if err := zw.Close(); err != nil {
		return nil, fmt.Errorf("finish skill zip: %w", err)
	}
	return buf.Bytes(), nil
}
