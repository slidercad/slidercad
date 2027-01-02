package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// ShownFile is a changed file as the user was shown it.
//
//ts:export GitShownFile
type ShownFile struct {
	// All of them are as in FileChange.
	Path        string     `json:"path"`
	OrigPath    string     `json:"orig_path,omitempty"`
	MovedFrom   string     `json:"moved_from,omitempty"`
	Status      FileStatus `json:"status"`
	Fingerprint string     `json:"fingerprint,omitempty"`
}

// shows reports whether a change is the one the user was shown, of a file that was not edited since.
func (f ShownFile) shows(c FileChange) bool {
	return f == ShownFile{
		Path: c.Path, OrigPath: c.OrigPath, MovedFrom: c.MovedFrom, Status: c.Status, Fingerprint: c.Fingerprint,
	}
}

// IsNew reports whether the last commit has nothing at the file's path, so that git could not bring
// it back.
func (f ShownFile) IsNew() bool {
	return f.Status == Untracked || f.Status == Added || f.Status == Renamed
}

// Discard takes files of the library back to the last commit. New ones, which git has no copy of, go
// to toTrash, and what the others hold is lost. It touches nothing unless every file is still as it was
// shown and not edited since, and nothing else in the repository. changed is set once it has begun, also
// when it then failed.
func (s *Service) Discard(
	ctx context.Context,
	library string,
	files []ShownFile,
	toTrash func(rel string) error,
) (changed bool, err error) {
	if len(files) == 0 {
		return false, errNoFiles
	}
	for _, file := range files {
		if err := file.Validate(); err != nil {
			return false, err
		}
	}
	repo, release, err := s.open(ctx, library)
	if err != nil {
		return false, err
	}
	defer release()
	st, err := repo.status(ctx)
	if err != nil {
		return false, err
	}
	plan, err := repo.planDiscard(ctx, st, files)
	if err != nil {
		return false, err
	}
	// Once more, as git took a while and an editor or an agent may be at work.
	for _, file := range files {
		if repo.fingerprint(file.Path) != diskFingerprint(file.Fingerprint) {
			return false, ErrFilesChanged
		}
	}

	for _, rel := range plan.trash {
		if err := toTrash(rel); err != nil {
			return changed, err
		}
		changed = true
	}
	if len(plan.untrack) > 0 {
		if err := repo.untrack(ctx, plan.untrack); err != nil {
			return changed, err
		}
		changed = true
	}
	if len(plan.restore) > 0 {
		args := append([]string{"restore", "--source=HEAD", "--staged", "--worktree", "--"}, repo.pathspecs(plan.restore)...)
		// One that fails may have restored some of them.
		changed = true
		if _, err := repo.run(ctx, command{args: args}); err != nil {
			return changed, err
		}
	}
	return changed, nil
}

// Validate refuses a path that is not one of a file inside the library.
func (f ShownFile) Validate() error {
	if f.OrigPath != "" {
		if err := validatePath(f.OrigPath); err != nil {
			return err
		}
	}
	return validatePath(f.Path)
}

// discardPlan is what Discard does, in this order: a renamed file's old path may be in the way of
// being restored until a new file there has gone to the trash.
type discardPlan struct {
	trash, untrack, restore []string
}

// planDiscard works out what becomes of each file, and refuses what cannot be discarded safely.
func (r *repository) planDiscard(ctx context.Context, st Status, files []ShownFile) (discardPlan, error) {
	var plan discardPlan
	// committed are the paths to take from the last commit, if it has them.
	var committed []string
	for i, file := range files {
		if slices.Contains(files[:i], file) {
			continue
		}
		if !slices.ContainsFunc(st.Changes, file.shows) {
			return plan, ErrFilesChanged
		}
		switch {
		case file.Status == Conflicted:
			return plan, refused("discard", "%s has a conflict. Resolve it in a terminal first.", file.Path)
		case file.Status == Renamed && file.OrigPath == "":
			return plan, refused("discard", "%s came from outside this library. Discard it in a terminal.", file.Path)
		case file.IsNew():
			if err := r.ensureTrashable(file.Path); err != nil {
				return plan, err
			}
			plan.trash = append(plan.trash, file.Path)
			if file.Status != Untracked {
				plan.untrack = append(plan.untrack, file.Path)
			}
		default:
			committed = append(committed, file.Path)
		}
		if file.OrigPath != "" {
			committed = append(committed, file.OrigPath)
		}
	}

	inHead, err := r.inLastCommit(ctx, st, committed)
	if err != nil {
		return plan, err
	}
	for _, rel := range committed {
		if !inHead[rel] { // It was added and then deleted, so only the index still has it.
			plan.untrack = append(plan.untrack, rel)
			continue
		}
		if err := r.ensureReplaceable(rel); err != nil {
			return plan, err
		}
		plan.restore = append(plan.restore, rel)
	}
	for _, file := range files {
		if err := r.ensureOldPathFree(file, plan.trash); err != nil {
			return plan, err
		}
	}
	return plan, nil
}

// inLastCommit says at which of the library's paths the last commit has a file.
func (r *repository) inLastCommit(ctx context.Context, st Status, rels []string) (map[string]bool, error) {
	found := make(map[string]bool, len(rels))
	if st.Unborn || len(rels) == 0 {
		return found, nil
	}
	args := append([]string{"ls-tree", "-z", "HEAD", "--"}, r.pathspecs(rels)...)
	out, err := r.run(ctx, command{args: args, readsOnly: true})
	if err != nil {
		return nil, err
	}
	for entry := range strings.SplitSeq(out.stdout, "\x00") { // mode type object, a tab, path
		kind, name, _ := strings.Cut(entry, "\t")
		if rel, ok := r.inLibrary(name); ok && !strings.Contains(kind, " tree ") {
			found[rel] = true
		}
	}
	return found, nil
}

// untrack takes files out of the index and leaves the disk alone. Unlike git restore, it also works
// before the first commit.
func (r *repository) untrack(ctx context.Context, rels []string) error {
	args := []string{"update-index", "--force-remove", "--"}
	for _, rel := range rels {
		args = append(args, path.Join(r.scope, rel))
	}
	_, err := r.run(ctx, command{args: args})
	return err
}

func (r *repository) onDisk(rel string) string {
	return filepath.Join(r.library, filepath.FromSlash(rel))
}

// ensureTrashable refuses a folder: git lists a repository inside this one as a single added file.
func (r *repository) ensureTrashable(rel string) error {
	info, err := os.Lstat(r.onDisk(rel))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ErrFilesChanged
	case err != nil:
		return err
	case info.IsDir():
		return refused("discard", "%s is a folder. Discard it in a terminal.", rel)
	}
	return nil
}

// ensureReplaceable refuses to restore a file when something else has taken its place: a folder of its
// name, or a file or link where a folder on the way to it was. Git would delete that without a word,
// also when it has no copy of it.
func (r *repository) ensureReplaceable(rel string) error {
	if info, err := os.Lstat(r.onDisk(rel)); err == nil && info.IsDir() {
		return refused("discard", "%s is a folder now. Discard the change in a terminal.", rel)
	}
	for dir := path.Dir(rel); dir != "."; dir = path.Dir(dir) {
		name := r.onDisk(dir)
		if info, err := os.Lstat(name); err == nil && (!info.IsDir() || fsutil.IsLink(name, info)) {
			return refused("discard", "%s is no longer a folder. Discard the change in a terminal.", dir)
		}
	}
	return nil
}

// ensureOldPathFree refuses a renamed file when a new one is where it was, unless that goes to the trash
// too: git has no copy of it, and the user was not told that it would be lost.
func (r *repository) ensureOldPathFree(file ShownFile, trash []string) error {
	if file.OrigPath == "" || slices.Contains(trash, file.OrigPath) {
		return nil
	}
	old, err := os.Lstat(r.onDisk(file.OrigPath))
	if err != nil {
		return nil
	}
	// Where the disk takes names that differ only in case for one, this is the renamed file itself.
	if renamed, err := os.Lstat(r.onDisk(file.Path)); err == nil && os.SameFile(old, renamed) {
		return nil
	}
	return refused("discard", "There is a new file at %s. Move it away first.", file.OrigPath)
}

// refused is a request that git is not asked to carry out, as it would lose something or fail.
func refused(op, format, rel string) error {
	return &CommandError{Op: op, Output: fmt.Sprintf(format, rel), Code: CodeGitError}
}
