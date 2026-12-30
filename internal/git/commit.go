package git

import (
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Commit commits the chosen changed files of the library as they are on disk, and nothing else: what
// is staged for other files stays staged. A failed commit leaves the index as it was.
func (s *Service) Commit(ctx context.Context, library, message string, rels []string) (ActionOutput, error) {
	if strings.TrimSpace(message) == "" {
		return ActionOutput{}, ErrEmptyMessage
	}
	if len(rels) == 0 {
		return ActionOutput{}, fmt.Errorf("choose at least one file: %w", ErrInvalidPath)
	}
	for _, rel := range rels {
		if err := validatePath(rel); err != nil {
			return ActionOutput{}, err
		}
	}
	repo, release, err := s.open(ctx, library)
	if err != nil {
		return ActionOutput{}, err
	}
	defer release()
	st, err := repo.status(ctx)
	if err != nil {
		return ActionOutput{}, err
	}
	chosen, untracked, err := chooseFiles(library, st.Changes, rels)
	if err != nil {
		return ActionOutput{}, err
	}

	// commit --only takes files git knows about. This tells it of the new ones without their content.
	if len(untracked) > 0 {
		args := append([]string{"add", "--intent-to-add", "--"}, repo.pathspecs(untracked)...)
		if _, err := repo.run(ctx, command{args: args}); err != nil {
			return ActionOutput{}, repo.forget(ctx, untracked, err)
		}
	}
	args := append([]string{"commit", "--only", "-F", "-", "--"}, repo.pathspecs(chosen)...)
	out, err := repo.run(ctx, command{args: args, stdin: message, timeout: commitTimeout})
	if err != nil {
		return ActionOutput{}, repo.forget(ctx, untracked, err)
	}
	return ActionOutput{Output: out.text}, nil
}

// chooseFiles returns the files to commit for the chosen paths, a renamed one with the path it had,
// and which of them git does not know yet.
func chooseFiles(library string, changes []FileChange, rels []string) (chosen, untracked []string, err error) {
	refuse := func(format, rel string) error {
		return &CommandError{Op: "commit", Output: fmt.Sprintf(format, rel), Code: CodeGitError}
	}
	for _, rel := range rels {
		i := slices.IndexFunc(changes, func(c FileChange) bool { return c.Path == rel })
		if i < 0 {
			return nil, nil, refuse("%s has no changes to commit", rel)
		}
		if slices.Contains(chosen, rel) {
			continue
		}
		change := changes[i]
		chosen = append(chosen, rel)
		removed := ""
		switch {
		case change.Status == Untracked:
			untracked = append(untracked, rel)
		case change.Status == Deleted && change.Staged:
			removed = rel
		case change.OrigPath != "":
			removed = change.OrigPath
			chosen = append(chosen, removed)
		}
		if removed == "" {
			continue
		}
		// commit --only takes files from disk, so it would put this one back.
		if _, err := os.Lstat(filepath.Join(library, filepath.FromSlash(removed))); err == nil {
			return nil, nil, refuse("%s was removed from git but is still on disk. Commit it in a terminal.", removed)
		}
	}
	return chosen, untracked, nil
}

// forget undoes add --intent-to-add after the commit failed with cause, and returns the error to report.
func (r *repository) forget(ctx context.Context, untracked []string, cause error) error {
	if len(untracked) == 0 {
		return cause
	}
	args := []string{"update-index", "--force-remove", "--"}
	for _, rel := range untracked {
		args = append(args, path.Join(r.scope, rel))
	}
	// Also when the commit failed because its time was up.
	if _, err := r.run(context.WithoutCancel(ctx), command{args: args}); err != nil {
		return fmt.Errorf("%w\nThe new files also stayed marked as added: %v", cause, err)
	}
	return cause
}
