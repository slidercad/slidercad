package libraries

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/remote"
)

var (
	// ErrGitRepo: a git checkout is updated with git, never replaced.
	ErrGitRepo = errors.New("this library is a git checkout; update it with git")
	// ErrSymlink: SliderCAD never replaces a folder through a link.
	ErrSymlink = errors.New("this library folder is a link, which SliderCAD will not replace")
	// ErrWritable: an unlocked library may hold the user's work.
	ErrWritable = errors.New("this library is not read-only, so it may hold your own work")
	// ErrModified: the folder differs from what was installed, or nothing proves it does not.
	ErrModified = errors.New("this library has local edits")
	// ErrInUse: Windows refuses to rename a folder another program has open.
	ErrInUse = errors.New("this library folder is in use")
)

const (
	stagingPrefix = ".slidercad-update-"
	oldPrefix     = ".slidercad-old-"
)

// rename is fsutil.RenameWithRetry; tests replace it to simulate failures.
var rename = fsutil.RenameWithRetry

// symlink is os.Symlink; tests replace it to simulate a missing privilege.
var symlink = os.Symlink

// IsGitRepo reports whether root is itself a git checkout (.git as a folder or file). One inside a larger
// repository, such as a home folder kept in git, is not, so SliderCAD may still update it.
func IsGitRepo(root string) bool {
	_, err := os.Lstat(filepath.Join(root, ".git"))
	return err == nil
}

func checkReplaceable(root string) error {
	info, err := os.Lstat(root)
	if err != nil {
		return fmt.Errorf("library folder: %w", err)
	}
	if fsutil.IsLink(root, info) {
		return ErrSymlink
	}
	if !info.IsDir() {
		return fmt.Errorf("library path is not a folder: %s", root)
	}
	if IsGitRepo(root) {
		return ErrGitRepo
	}
	return nil
}

// AdoptOptions names the commit an untracked library is compared against.
type AdoptOptions struct {
	Root        string
	Owner, Repo string
	Commit      string
	ArchiveURL  ArchiveURLFunc
	// UserAgent is sent with the download.
	UserAgent string
}

// Adopt compares an untracked library with a commit of its upstream without
// changing a file. When they match it returns the origin to record; when they
// differ it returns modified, and the caller offers backup-and-replace.
func Adopt(ctx context.Context, opts AdoptOptions, onProgress func(remote.DownloadProgress)) (origin config.LibraryOrigin, modified bool, err error) {
	if err := checkReplaceable(opts.Root); err != nil {
		return config.LibraryOrigin{}, false, err
	}
	local, err := TreeHash(opts.Root)
	if err != nil {
		return config.LibraryOrigin{}, false, err
	}
	staging, err := os.MkdirTemp("", "slidercad-adopt-")
	if err != nil {
		return config.LibraryOrigin{}, false, fmt.Errorf("create staging folder: %w", err)
	}
	defer removeAll(staging)
	origin, err = Fetch(ctx, FetchOptions{
		Owner: opts.Owner, Repo: opts.Repo, Commit: opts.Commit,
		TargetDir: staging, Label: opts.Owner + "/" + opts.Repo, ArchiveURL: opts.ArchiveURL,
		UserAgent: opts.UserAgent,
	}, onProgress)
	if err != nil {
		return config.LibraryOrigin{}, false, err
	}
	return origin, origin.TreeHash != local, nil
}

// UpdateOptions describes one in-place library update.
type UpdateOptions struct {
	Library     config.Library
	Owner, Repo string
	// Commit is the exact commit the user approved.
	Commit string
	// DiscardModified lets an update replace local edits. The user was told to
	// copy anything worth keeping; the library ends up exactly as upstream has it.
	DiscardModified bool
	// Force lets an update replace a library that is not read-only.
	Force bool
	// BackupRoot is <configDir>/library-backups.
	BackupRoot string
	ArchiveURL ArchiveURLFunc
	// UserAgent is sent with the download.
	UserAgent string
	// BeforeSwap and AfterSwap bracket the moment the folder is replaced: the
	// caller stops whatever holds handles inside it (the watcher, a worker whose
	// Python lives there) and restarts it. BeforeSwap runs after the download,
	// so it is also where the caller re-checks anything that may have changed
	// meanwhile; an error aborts the update with nothing changed. AfterSwap runs
	// whenever BeforeSwap did, including when BeforeSwap failed.
	BeforeSwap func() error
	AfterSwap  func()
	// Persist records the new origin. It runs after the new folder is in place
	// and before the old one is discarded; an error puts the old folder back.
	Persist func(config.LibraryOrigin) error
}

// UpdateResult reports an update.
type UpdateResult struct {
	Origin config.LibraryOrigin
	// BackupPath is where the previous folder was kept, if it was.
	BackupPath string
	// Swapped is set when the folder's contents may differ from before the
	// call, on failure as well as success. It is false when the update
	// stopped before touching the folder or put the old one back intact.
	Swapped bool
}

// isModified reports whether root differs from the files recorded at install.
// No recorded hash means nothing proves the folder unmodified.
func isModified(root, recorded string) (bool, error) {
	current, err := TreeHash(root)
	if err != nil {
		return false, err
	}
	return recorded == "" || current != recorded, nil
}

// Update replaces a downloaded library with an exact upstream commit. The old
// folder is renamed aside first, so a program holding it open makes the whole
// update fail with ErrInUse and nothing changed. Virtual environments and
// dot-directories (outside the tree hash) are carried into the new folder.
func Update(ctx context.Context, opts UpdateOptions, onProgress func(remote.DownloadProgress)) (UpdateResult, error) {
	lib := opts.Library
	root := filepath.Clean(lib.Path)
	if err := checkReplaceable(root); err != nil {
		return UpdateResult{}, err
	}
	if !lib.ReadOnly && !opts.Force {
		return UpdateResult{}, ErrWritable
	}
	if !remote.ValidCommitSHA(opts.Commit) {
		return UpdateResult{}, errors.New("a full commit ID is required")
	}
	if modified, err := isModified(root, lib.Origin.TreeHash); err != nil {
		return UpdateResult{}, err
	} else if modified && !opts.DiscardModified {
		return UpdateResult{}, ErrModified
	}

	parent := filepath.Dir(root)
	tag := safeTag(lib.ID)
	staging, err := os.MkdirTemp(parent, stagingPrefix+tag+"-")
	if err != nil {
		return UpdateResult{}, fmt.Errorf("create staging folder: %w", err)
	}
	// Gone after a successful swap; cleans up otherwise, unless it still holds
	// folders carried out of the old library that could not be put back.
	keepStaging := false
	defer func() {
		if !keepStaging {
			_ = removeAll(staging)
		}
	}()

	origin, err := Fetch(ctx, FetchOptions{
		Owner: opts.Owner, Repo: opts.Repo, Commit: opts.Commit,
		TargetDir: staging, Label: lib.Name, ArchiveURL: opts.ArchiveURL,
		UserAgent: opts.UserAgent,
	}, onProgress)
	if err != nil {
		return UpdateResult{}, err
	}
	if err := ctx.Err(); err != nil {
		return UpdateResult{}, err
	}

	// Registered first so a failing BeforeSwap, which may already hold a lock
	// or have stopped something, is still followed by AfterSwap.
	if opts.AfterSwap != nil {
		defer opts.AfterSwap()
	}
	if opts.BeforeSwap != nil {
		if err := opts.BeforeSwap(); err != nil {
			return UpdateResult{}, err
		}
	}
	// The download took a while: check again, now that nothing else may change
	// the folder, that it is still one we may replace.
	if err := checkReplaceable(root); err != nil {
		return UpdateResult{}, err
	}
	if !opts.DiscardModified {
		if modified, err := isModified(root, lib.Origin.TreeHash); err != nil {
			return UpdateResult{}, err
		} else if modified {
			return UpdateResult{}, ErrModified
		}
	}

	old := filepath.Join(parent, oldPrefix+tag+"-"+randomSuffix())
	if err := rename(root, old); err != nil {
		if runtime.GOOS == "windows" || errors.Is(err, fs.ErrPermission) {
			return UpdateResult{}, fmt.Errorf("%w: %s (%v)", ErrInUse, root, err)
		}
		return UpdateResult{}, fmt.Errorf("move library aside: %w", err)
	}

	carried, clash, err := carrySkipped(old, staging)
	putBack := func() error {
		var errs []error
		for _, name := range carried {
			if err := rename(filepath.Join(staging, name), filepath.Join(old, name)); err != nil {
				errs = append(errs, err)
				keepStaging = true
			}
		}
		if keepStaging {
			errs = append(errs, fmt.Errorf("folders carried from the library were left in %s, which the next start moves into the library backups", staging))
		}
		if err := rename(old, root); err != nil {
			errs = append(errs, err)
		}
		return errors.Join(errs...)
	}
	if err != nil {
		if rerr := putBack(); rerr != nil {
			return UpdateResult{Swapped: true}, fmt.Errorf("%v; restoring the library also failed, its files are in %s: %w", err, old, rerr)
		}
		return UpdateResult{}, err
	}
	if err := rename(staging, root); err != nil {
		if rerr := putBack(); rerr != nil {
			return UpdateResult{Swapped: true}, fmt.Errorf("install new version: %v; restoring the library also failed, its files are in %s: %w", err, old, rerr)
		}
		return UpdateResult{}, fmt.Errorf("install new version: %w", err)
	}

	if opts.Persist != nil {
		if perr := opts.Persist(origin); perr != nil {
			// Swap back: the new folder returns to staging, the old one to root.
			var errs []error
			if err := rename(root, staging); err != nil {
				errs = append(errs, err)
			}
			if len(errs) == 0 {
				if err := putBack(); err != nil {
					errs = append(errs, err)
				}
			}
			if rerr := errors.Join(errs...); rerr != nil {
				return UpdateResult{Swapped: true}, fmt.Errorf("record update: %v; restoring the previous version also failed, its files are in %s: %w", perr, old, rerr)
			}
			return UpdateResult{}, fmt.Errorf("record update: %w", perr)
		}
	}

	result := UpdateResult{Origin: origin, Swapped: true}
	if clash {
		dest := fsutil.UniquePath(filepath.Join(opts.BackupRoot, tag+"-"+time.Now().UTC().Format("20060102T150405Z")))
		if err := moveDir(old, dest); err != nil {
			// The update stands; the previous version stays beside the library,
			// where SweepLeftovers moves it into the backups at next start.
			log.Printf("Library backup to %s failed, kept at %s: %v", dest, old, err)
			result.BackupPath = old
		} else {
			result.BackupPath = dest
		}
		return result, nil
	}
	if err := removeAll(old); err != nil {
		log.Printf("Could not remove previous library version %s: %v", old, err)
	}
	return result, nil
}

// carrySkipped moves the user-owned top-level directories (virtual
// environments and dot-directories, see carriedAtRoot) from the old folder into
// the new one. An entry upstream now ships wins; the user's copy stays behind
// and clash is set so the old folder is kept as a backup.
func carrySkipped(old, staging string) (carried []string, clash bool, err error) {
	entries, err := os.ReadDir(old)
	if err != nil {
		return nil, false, fmt.Errorf("read previous library: %w", err)
	}
	for _, e := range entries {
		name := e.Name()
		if !e.IsDir() || name == ".git" || !carriedAtRoot(name) {
			continue
		}
		dst := filepath.Join(staging, name)
		if _, err := os.Lstat(dst); err == nil {
			clash = true
			continue
		}
		if err := rename(filepath.Join(old, name), dst); err != nil {
			return carried, clash, fmt.Errorf("keep %s: %w", name, err)
		}
		carried = append(carried, name)
	}
	return carried, clash, nil
}

// SweepLeftovers cleans up after an interrupted update. Nothing is deleted: a
// previous version may hold the only copy of edited files, and a staging folder
// may hold virtual environments carried out of the library, so both are moved
// into backupRoot.
func SweepLeftovers(parents []string, backupRoot string) {
	seen := map[string]bool{}
	for _, parent := range parents {
		if seen[parent] {
			continue
		}
		seen[parent] = true
		entries, err := os.ReadDir(parent)
		if err != nil {
			continue
		}
		for _, e := range entries {
			name := e.Name()
			p := filepath.Join(parent, name)
			var backupName string
			switch {
			case strings.HasPrefix(name, stagingPrefix):
				backupName = "staging-" + strings.TrimPrefix(name, stagingPrefix)
			case strings.HasPrefix(name, oldPrefix):
				backupName = strings.TrimPrefix(name, oldPrefix)
			default:
				continue
			}
			dest := fsutil.UniquePath(filepath.Join(backupRoot, backupName))
			if err := moveDir(p, dest); err != nil {
				log.Printf("Could not move interrupted library update %s into backups: %v", p, err)
			}
		}
	}
}

// moveDir renames src to dst, copying across volumes when a rename cannot.
func moveDir(src, dst string) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	if _, err := os.Lstat(dst); err == nil {
		return fmt.Errorf("backup destination already exists: %s", dst)
	}
	if err := rename(src, dst); err == nil {
		return nil
	}
	if err := copyTree(src, dst); err != nil {
		_ = removeAll(dst)
		return err
	}
	return removeAll(src)
}

func copyTree(src, dst string) error {
	return filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		switch {
		case fsutil.IsLink(path, info):
			link, err := os.Readlink(path)
			if err != nil {
				return err
			}
			// Recreating a link needs a privilege most Windows users lack. Losing
			// one is better than aborting a move that would strand the folder,
			// and the link's target is never followed.
			if err := symlink(link, target); err != nil {
				log.Printf("Not copying link %s: %v", path, err)
			}
			return nil
		case d.IsDir():
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target, info.Mode().Perm())
	})
}

// copyFile copies src to dst. The copy is always owner-writable: a read-only
// file would otherwise stop the copy being deleted again on Windows.
func copyFile(src, dst string, perm fs.FileMode) error {
	perm |= 0o200
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_EXCL, perm)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

// safeTag makes a library ID safe for a folder name.
func safeTag(id string) string {
	var b strings.Builder
	for _, r := range id {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			b.WriteRune(r)
		}
	}
	if b.Len() == 0 {
		return "library"
	}
	return b.String()
}

func randomSuffix() string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// removeAll is os.RemoveAll that also clears files marked read-only, which
// Windows refuses to delete (an upstream archive can carry them).
func removeAll(path string) error {
	err := os.RemoveAll(path)
	if err == nil {
		return nil
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil || d.Type()&(fs.ModeSymlink|fs.ModeIrregular) != 0 {
			return nil // never reach through a link into its target
		}
		if d.IsDir() {
			_ = os.Chmod(p, 0o777)
		} else {
			_ = os.Chmod(p, 0o666)
		}
		return nil
	})
	return os.RemoveAll(path)
}
