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
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

const (
	// SkillName is the folder name of the skill inside an agent's skills directory.
	SkillName = "slidercad-modeling"
	// Build123dVersion is the build123d release the bundled skill was checked against.
	Build123dVersion = "0.14.0"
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
	// StatusModified marks a copy that differs from what SliderCAD wrote:
	// edited, hand-copied, or unreadable. It is replaced only when asked to.
	StatusModified Status = "modified"
	// StatusSymlink marks a location reached through a symlink or junction.
	StatusSymlink Status = "symlink"
	// StatusMissing marks a tracked custom folder whose parent no longer exists.
	StatusMissing Status = "missing"
)

var (
	ErrModified      = errors.New("existing skill folder has local changes")
	ErrSymlink       = errors.New("refusing to write through symlink")
	ErrMissingDir    = errors.New("parent folder no longer exists")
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

// InstallOptions configures an install.
type InstallOptions struct {
	AppVersion string
	// ReplaceIDs names the targets whose copy may be replaced although it has
	// local changes. Those changes are lost unless the target is also in
	// BackupIDs, which copies it into BackupDir first. BackupDir must lie
	// outside every agent's skills folder.
	ReplaceIDs []string
	BackupIDs  []string
	BackupDir  string
}

// InstallResult reports where a skill copy landed. TargetID is empty for a
// custom folder, and BackupPath is set when a modified copy was backed up.
type InstallResult struct {
	TargetID   string `json:"target_id,omitempty"`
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
	// readsShared marks an agent that also loads skills from SharedTargetID's
	// folder, so a copy in both places is redundant.
	readsShared bool
}

// SharedTargetID is the target every readsShared agent loads skills from.
const SharedTargetID = "agents"

// CustomIDPrefix prefixes server-assigned IDs for tracked custom folders.
const CustomIDPrefix = "custom:"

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

// InstallToTargets installs the skill into allowlisted agent folders under
// homeDir or tracked custom folders. Every target is checked before any is
// written, so a target that is unknown, linked, missing, or modified leaves
// all of them untouched.
func InstallToTargets(skillFS fs.FS, homeDir string, customDirs []string, targetIDs []string, opts InstallOptions) ([]InstallResult, error) {
	customByID := make(map[string]string, len(customDirs))
	for _, dir := range customDirs {
		dest := ResolveCustomDest(dir)
		if dest == "" {
			continue
		}
		if _, isBuiltIn := MatchBuiltInTarget(homeDir, dest); isBuiltIn {
			continue
		}
		id := CustomTargetID(dest)
		if _, exists := customByID[id]; !exists {
			customByID[id] = dest
		}
	}

	type resolvedTarget struct {
		id          string
		label       string
		base        string
		dest        string
		backupLabel string
		isCustom    bool
	}
	var selected []resolvedTarget
	for _, id := range targetIDs {
		if slices.ContainsFunc(selected, func(s resolvedTarget) bool { return s.id == id }) {
			continue
		}
		if t, ok := findTarget(id); ok {
			selected = append(selected, resolvedTarget{
				id:          t.id,
				label:       t.label,
				base:        homeDir,
				dest:        t.installDir(homeDir),
				backupLabel: t.id,
			})
			continue
		}
		if dest, ok := customByID[id]; ok {
			selected = append(selected, resolvedTarget{
				id:          id,
				label:       DisplayPath(homeDir, dest),
				base:        filepath.Dir(dest),
				dest:        dest,
				backupLabel: "custom",
				isCustom:    true,
			})
			continue
		}
		return nil, fmt.Errorf("%w: %q", ErrUnknownTarget, id)
	}

	embeddedHash, err := ContentHash(skillFS)
	if err != nil {
		return nil, err
	}
	statuses := make([]Status, len(selected))
	var blocked []error
	for i, s := range selected {
		if s.isCustom {
			if err := rejectLink(s.base); err != nil {
				blocked = append(blocked, fmt.Errorf("%s: %w", s.label, err))
				continue
			}
			info, err := os.Lstat(s.base)
			if errors.Is(err, fs.ErrNotExist) || (err == nil && !info.IsDir()) {
				blocked = append(blocked, fmt.Errorf("%s: %w: %s", s.label, ErrMissingDir, s.base))
				continue
			}
			if err != nil {
				blocked = append(blocked, fmt.Errorf("%s: inspect %s: %w", s.label, s.base, err))
				continue
			}
		}
		statuses[i], err = checkDestination(s.base, s.dest, embeddedHash, slices.Contains(opts.ReplaceIDs, s.id))
		if err != nil {
			// Named, because several targets can be blocked at once and a bare
			// path does not say which agent the user has to deal with.
			blocked = append(blocked, fmt.Errorf("%s: %w", s.label, err))
		}
	}
	if len(blocked) > 0 {
		return nil, errors.Join(blocked...)
	}

	results := make([]InstallResult, 0, len(selected))
	for i, s := range selected {
		backUpFirst := statuses[i] == StatusModified && slices.Contains(opts.BackupIDs, s.id)
		backup, err := writeDestination(skillFS, s.dest, s.backupLabel, statuses[i], backUpFirst, opts)
		if err != nil {
			return nil, fmt.Errorf("install for %s: %w", s.label, err)
		}
		results = append(results, InstallResult{TargetID: s.id, Path: s.dest, BackupPath: backup})
	}
	return results, nil
}

// InstallToDir installs the skill into a user-chosen folder. A folder already
// named after the skill is the destination itself; otherwise the skill is placed
// in a subfolder of it. A copy with local changes there is never replaced: once
// the folder is tracked, InstallToTargets replaces it when asked to.
func InstallToDir(skillFS fs.FS, chosenDir string, opts InstallOptions) (InstallResult, error) {
	chosen := filepath.Clean(chosenDir)
	dest := ResolveCustomDest(chosen)
	if err := rejectLink(chosen); err != nil {
		return InstallResult{}, err
	}
	embeddedHash, err := ContentHash(skillFS)
	if err != nil {
		return InstallResult{}, err
	}
	status, err := checkDestination(chosen, dest, embeddedHash, false)
	if err != nil {
		return InstallResult{}, err
	}
	if _, err := writeDestination(skillFS, dest, "custom", status, false, opts); err != nil {
		return InstallResult{}, err
	}
	return InstallResult{Path: dest}, nil
}

// checkDestination reports whether destDir may be written, without changing it.
func checkDestination(base, destDir, embeddedHash string, replaceModified bool) (Status, error) {
	// Checked even when destDir is absent, so a linked parent is never written through.
	if err := checkLinks(base, destDir); err != nil {
		return StatusModified, err
	}
	status, err := inspect(base, destDir, embeddedHash)
	if err != nil {
		return status, err
	}
	if status == StatusModified && !replaceModified {
		return status, fmt.Errorf("%w: %s", ErrModified, destDir)
	}
	return status, nil
}

// writeDestination stages a fresh copy beside destDir and swaps it into place,
// backing up the copy there first when backUpFirst is set. It returns the backup path, if any.
func writeDestination(skillFS fs.FS, destDir, label string, status Status, backUpFirst bool, opts InstallOptions) (string, error) {
	parent := filepath.Dir(destDir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return "", fmt.Errorf("create skills folder: %w", err)
	}
	staged, err := os.MkdirTemp(parent, ".slidercad-skill-tmp-*")
	if err != nil {
		return "", fmt.Errorf("create staging folder: %w", err)
	}
	// A no-op once the staged folder has been renamed into place.
	defer os.RemoveAll(staged)

	if err := writeSkill(staged, skillFS, opts.AppVersion); err != nil {
		return "", err
	}
	var backup string
	if backUpFirst {
		if backup, err = backUp(destDir, opts.BackupDir, label, time.Now()); err != nil {
			return "", fmt.Errorf("back up %s: %w", destDir, err)
		}
	}
	if err := swapInto(staged, destDir, status != StatusNotInstalled); err != nil {
		return "", err
	}
	return backup, nil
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

// backUp copies the skill at destDir into a new folder under backupDir. It
// copies rather than renames because the two may be on different volumes.
func backUp(destDir, backupDir, label string, now time.Time) (string, error) {
	if backupDir == "" {
		return "", errors.New("no backup folder configured")
	}
	if err := os.MkdirAll(backupDir, 0o755); err != nil {
		return "", err
	}
	info, err := os.Lstat(destDir)
	if err != nil {
		return "", err
	}

	base := filepath.Join(backupDir, label+"-"+now.UTC().Format("20060102-150405"))
	backup := base
	for n := 2; ; n++ {
		err := os.Mkdir(backup, 0o755)
		if err == nil {
			break
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
		backup = fmt.Sprintf("%s-%d", base, n)
	}

	if info.IsDir() {
		return backup, os.CopyFS(backup, os.DirFS(destDir))
	}
	// A stray file occupies the skill folder's name.
	data, err := os.ReadFile(destDir)
	if err != nil {
		return "", err
	}
	return backup, os.WriteFile(filepath.Join(backup, SkillName), data, 0o644)
}

// swapInto renames staged to destDir. An existing copy is moved aside first,
// restored if the swap fails, and deleted once it succeeds.
func swapInto(staged, destDir string, exists bool) error {
	if !exists {
		if err := fsutil.RenameWithRetry(staged, destDir); err != nil {
			return fmt.Errorf("install skill: %w", err)
		}
		return nil
	}

	discard, err := os.MkdirTemp(filepath.Dir(destDir), ".slidercad-skill-old-*")
	if err != nil {
		return fmt.Errorf("create folder for the previous copy: %w", err)
	}
	aside := filepath.Join(discard, SkillName)
	if err := fsutil.RenameWithRetry(destDir, aside); err != nil {
		_ = os.Remove(discard)
		return fmt.Errorf("move existing skill aside: %w", err)
	}
	if err := fsutil.RenameWithRetry(staged, destDir); err != nil {
		if restoreErr := fsutil.RenameWithRetry(aside, destDir); restoreErr != nil {
			return fmt.Errorf("install skill (previous copy left at %s): %w", aside, errors.Join(err, restoreErr))
		}
		_ = os.Remove(discard)
		return fmt.Errorf("install skill: %w", err)
	}
	// The new copy is in place; a leftover old copy is only clutter.
	_ = os.RemoveAll(discard)
	return nil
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
