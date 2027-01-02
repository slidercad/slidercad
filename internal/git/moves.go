package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/presets"
)

// movesTimeout is short, as the status is worth having without the moves.
const movesTimeout = 5 * time.Second

// addMoves fills in where untracked files were before, for those that were moved without telling git, as
// SliderCAD does. Git then has a deleted file and an untracked one. When this cannot be found out, they
// stay just that.
func (r *repository) addMoves(ctx context.Context, st *Status) {
	gone := map[string]bool{}
	var fresh, unsure []string
	for _, change := range st.Changes {
		switch {
		case change.Status == Untracked:
			fresh = append(fresh, change.Path)
		case change.Status == Deleted && change.Unstaged && diskFingerprint(change.Fingerprint) == "":
			gone[change.Path] = true
			if change.Staged { // It may have been added since the last commit.
				unsure = append(unsure, change.Path)
			}
		}
	}
	if len(gone) == 0 || len(fresh) == 0 {
		return
	}
	committed, err := r.inLastCommit(ctx, *st, unsure)
	if err != nil {
		return
	}
	for _, rel := range unsure {
		if !committed[rel] {
			delete(gone, rel)
		}
	}
	moves, err := r.detectMoves(ctx, fresh)
	if err != nil {
		return
	}
	pairPresets(moves, gone, fresh)
	for i := range st.Changes {
		if from := moves[st.Changes[i].Path]; gone[from] {
			st.Changes[i].MovedFrom = from
		}
	}
}

// detectMoves asks git which untracked files are deleted ones at a new path, and returns the old path by
// the new one. Git only compares files in its index, so it gets a copy of that to add them to, and a
// folder of its own for the empty object that adding them writes.
func (r *repository) detectMoves(ctx context.Context, untracked []string) (map[string]string, error) {
	out, err := r.run(ctx, command{args: []string{"rev-parse", "--git-path", "objects"}, readsOnly: true})
	if err != nil {
		return nil, err
	}
	objects := filepath.FromSlash(strings.TrimRight(out.stdout, "\r\n"))
	if !filepath.IsAbs(objects) {
		objects = filepath.Join(r.root, objects)
	}
	index, err := os.ReadFile(filepath.Join(r.gitDir, "index"))
	if err != nil {
		return nil, err
	}

	scratch, err := os.MkdirTemp("", "slidercad-moves-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	indexCopy, ownObjects := filepath.Join(scratch, "index"), filepath.Join(scratch, "objects")
	if err := os.MkdirAll(filepath.Join(ownObjects, "info"), 0o700); err != nil {
		return nil, err
	}
	alternates := filepath.ToSlash(objects) + "\n"
	if err := os.WriteFile(filepath.Join(ownObjects, "info", "alternates"), []byte(alternates), 0o600); err != nil {
		return nil, err
	}
	if err := os.WriteFile(indexCopy, index, 0o600); err != nil {
		return nil, err
	}
	env := []string{"GIT_INDEX_FILE=" + indexCopy, "GIT_OBJECT_DIRECTORY=" + ownObjects, "GIT_NO_LAZY_FETCH=1"}

	if _, err := r.run(ctx, command{
		// A split index would keep part of itself beside the real one.
		args:  []string{"-c", "core.splitIndex=false", "add", "--intent-to-add", "--pathspec-from-file=-", "--pathspec-file-nul"},
		stdin: strings.Join(r.pathspecs(untracked), "\x00"), env: env, timeout: movesTimeout,
	}); err != nil {
		return nil, err
	}
	out, err = r.run(ctx, command{
		args: []string{
			"diff", "--name-status", "-z", "--find-renames", "--no-rename-empty", "--diff-filter=R",
			"--ignore-submodules=all", "--", r.pathspec(""),
		},
		env: env, timeout: movesTimeout, readsOnly: true,
	})
	if err != nil {
		return nil, err
	}
	moves := map[string]string{}
	entries := strings.Split(out.stdout, "\x00") // For each: R and how alike they are, the old path, the new one.
	for ; len(entries) >= 3; entries = entries[3:] {
		from, wasInside := r.inLibrary(entries[1])
		to, isInside := r.inLibrary(entries[2])
		if wasInside && isInside {
			moves[to] = from
		}
	}
	return moves, nil
}

// pairPresets has the library's presets of a model go where the model went. Git compares content, which
// takes one short presets file for another, and an edited one for a new file.
func pairPresets(moves map[string]string, gone map[string]bool, untracked []string) {
	presetsOf := func(model string) string { return filepath.ToSlash(presets.LibraryPresetPathForScript(model)) }
	for _, to := range untracked {
		from := moves[to]
		if !gone[from] || !strings.HasSuffix(from, ".py") || !strings.HasSuffix(to, ".py") {
			continue
		}
		oldPresets, newPresets := presetsOf(from), presetsOf(to)
		if !gone[oldPresets] || !slices.Contains(untracked, newPresets) {
			continue
		}
		for other, old := range moves {
			if old == oldPresets {
				delete(moves, other)
			}
		}
		moves[newPresets] = oldPresets
	}
}
