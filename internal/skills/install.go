package skills

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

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
