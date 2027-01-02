package git

import (
	"context"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// CommitName is how the last commit is shown.
//
//ts:export GitCommitName
type CommitName struct {
	SHA      string `json:"sha"`
	ShortSHA string `json:"short_sha"`
	Subject  string `json:"subject"`
}

// Snapshot is a copy of libraries as the last commit has them.
type Snapshot struct {
	Commit CommitName
	// File is where the last commit has the file the snapshot was made for, relative to its library. A
	// renamed file is at its old path there.
	File string
	// Libraries maps the path of each library in the repository to its copy. One that the last commit
	// does not have yet is an empty folder.
	Libraries map[string]string
}

// Snapshot copies a library as the last commit has it into the empty folder into, together with those of
// others that git finds to be in the same repository. rel is the file it is for, as the library has it
// now. The working tree, the index and the repository's list of worktrees are left alone.
func (s *Service) Snapshot(ctx context.Context, library, rel string, others []string, into string) (Snapshot, error) {
	if err := validatePath(rel); err != nil {
		return Snapshot{}, err
	}
	repo, release, err := s.open(ctx, library)
	if err != nil {
		return Snapshot{}, err
	}
	defer release()

	st, err := repo.status(ctx)
	if err != nil {
		return Snapshot{}, err
	}
	if st.Unborn {
		return Snapshot{}, ErrNoCommit
	}
	snap := Snapshot{File: st.committedPath(rel), Libraries: make(map[string]string)}
	if snap.File == "" {
		return Snapshot{}, ErrNotInLastCommit
	}
	if snap.Commit, err = repo.lastCommit(ctx); err != nil {
		return Snapshot{}, err
	}

	scopes := map[string]string{library: repo.scope}
	for _, other := range others {
		located, err := s.locate(ctx, other)
		if ctx.Err() != nil {
			return Snapshot{}, ctx.Err()
		}
		// One that git cannot read is no reason not to compare this model.
		if err == nil && located.key() == repo.key() {
			scopes[other] = located.scope
		}
	}
	files := filepath.Join(into, "files")
	var specs []string
	for lib, scope := range scopes {
		snap.Libraries[lib] = filepath.Join(files, filepath.FromSlash(scope))
		if err := os.MkdirAll(snap.Libraries[lib], 0o700); err != nil {
			return Snapshot{}, err
		}
		specs = append(specs, literalPathspec(scope))
	}
	if err := repo.checkOut(ctx, snap.Commit.SHA, path.Join(repo.scope, snap.File), specs, into, files); err != nil {
		return Snapshot{}, err
	}
	return snap, nil
}

// committedPath is where the last commit would have a file of the library, "" when the file is a new one
// or came from outside the library.
func (st Status) committedPath(rel string) string {
	i := slices.IndexFunc(st.Changes, func(c FileChange) bool { return c.Path == rel })
	if i < 0 {
		return rel
	}
	switch st.Changes[i].Status {
	case Renamed:
		return st.Changes[i].OrigPath
	case Untracked:
		return st.Changes[i].MovedFrom
	case Added:
		return ""
	}
	return rel
}

func (r *repository) lastCommit(ctx context.Context) (CommitName, error) {
	out, err := r.run(ctx, command{readsOnly: true, args: []string{
		"log", "-n", "1", "--no-show-signature", "--format=%H%x1f%h%x1f%s", "HEAD",
	}})
	if err != nil {
		return CommitName{}, err
	}
	fields := strings.Split(strings.TrimRight(out.stdout, "\r\n"), "\x1f")
	if len(fields) != 3 {
		return CommitName{}, &CommandError{Op: "log", Output: "git did not say what the last commit is", Code: CodeGitError}
	}
	return CommitName{SHA: fields[0], ShortSHA: fields[1], Subject: fields[2]}, nil
}

// checkOut writes the files of a commit that are at specs to the folder files, by way of an index of its
// own in scratch. It fails with ErrNotInLastCommit when the file wanted is not among them. Not git
// archive, which leaves out what export-ignore names.
func (r *repository) checkOut(ctx context.Context, sha, wanted string, specs []string, scratch, files string) error {
	env := []string{
		"GIT_INDEX_FILE=" + filepath.Join(scratch, "index"),
		// Nobody asked for a remote: what a partial clone or Git LFS has not fetched stays away.
		"GIT_NO_LAZY_FETCH=1",
		"GIT_LFS_SKIP_SMUDGE=1",
	}
	run := func(stdin string, args ...string) (output, error) {
		return r.run(ctx, command{args: args, stdin: stdin, env: env, timeout: snapshotTimeout})
	}
	if _, err := run("", "read-tree", sha); err != nil {
		return err
	}
	list, err := run("", append([]string{"ls-files", "-z", "--"}, specs...)...)
	if err != nil {
		return err
	}
	if !slices.Contains(strings.Split(list.stdout, "\x00"), wanted) {
		return ErrNotInLastCommit
	}
	_, err = run(list.stdout, "checkout-index", "--prefix="+filepath.ToSlash(files)+"/", "-z", "--stdin")
	return err
}
