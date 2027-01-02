package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/testutil"
)

// newRepo makes a repository with one commit of the given files.
func newRepo(t *testing.T, files map[string]string) string {
	t.Helper()
	testutil.IsolateGit(t)
	root := t.TempDir()
	testutil.Git(t, root, "init")
	write(t, root, files)
	testutil.Git(t, root, "add", ".")
	testutil.Git(t, root, "commit", "-m", "first")
	return root
}

func write(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, content := range files {
		testutil.WriteFile(t, filepath.Join(root, filepath.FromSlash(name)), content)
	}
}

func remove(t *testing.T, root, name string) {
	t.Helper()
	if err := os.Remove(filepath.Join(root, filepath.FromSlash(name))); err != nil {
		t.Fatal(err)
	}
}

func statusOf(t *testing.T, s *Service, library string) Status {
	t.Helper()
	st, err := s.Status(t.Context(), library, true)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func diffOf(t *testing.T, s *Service, library, rel string) DiffResult {
	t.Helper()
	diff, err := s.Diff(t.Context(), library, rel)
	if err != nil {
		t.Fatal(err)
	}
	return diff
}

// wantChanges checks the changes but for their fingerprints, which are different each time.
func wantChanges(t *testing.T, got Status, want ...FileChange) {
	t.Helper()
	changes := slices.Clone(got.Changes)
	for i := range changes {
		changes[i].Fingerprint = ""
	}
	if !slices.Equal(changes, want) {
		t.Fatalf("changes = %+v\nwant %+v", changes, want)
	}
}

// wantGit checks what git itself prints for a command.
func wantGit(t *testing.T, root, want string, args ...string) {
	t.Helper()
	if got := testutil.Git(t, root, args...); got != want {
		t.Fatalf("git %s:\n%s\nwant:\n%s", strings.Join(args, " "), got, want)
	}
}

func TestStatusOutsideGit(t *testing.T) {
	s := New()
	s.loginPATH = func(context.Context) string { t.Error("looked for git"); return "" }
	st := statusOf(t, s, t.TempDir())
	if !reflect.DeepEqual(st, Status{Changes: []FileChange{}, Commits: []Commit{}}) {
		t.Fatalf("status = %+v", st)
	}
	for name, act := range map[string]func() error{
		"fetch":  func() error { _, err := s.Fetch(t.Context(), t.TempDir()); return err },
		"diff":   func() error { _, err := s.Diff(t.Context(), t.TempDir(), "a.py"); return err },
		"commit": func() error { _, err := s.Commit(t.Context(), t.TempDir(), "m", []string{"a.py"}); return err },
	} {
		if err := act(); !errors.Is(err, ErrNotGitRepo) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestUnbornBranch(t *testing.T) {
	testutil.IsolateGit(t)
	root := t.TempDir()
	testutil.Git(t, root, "init")
	write(t, root, map[string]string{"staged.py": "a\n", "new.py": "b\n"})
	testutil.Git(t, root, "add", "staged.py")
	s := New()
	st := statusOf(t, s, root)
	if !st.Unborn || st.Branch != "main" || st.Commits == nil || len(st.Commits) != 0 {
		t.Fatalf("status = %+v", st)
	}
	wantChanges(t, st,
		FileChange{Path: "staged.py", Status: Added, Staged: true},
		FileChange{Path: "new.py", Status: Untracked, Unstaged: true})
	if diff := diffOf(t, s, root, "staged.py"); !strings.Contains(diff.Diff, "+a") {
		t.Errorf("diff = %+v", diff)
	}

	if _, err := s.Commit(t.Context(), root, "begin", []string{"new.py"}); err != nil {
		t.Fatal(err)
	}
	wantGit(t, root, "new.py", "ls-tree", "-r", "--name-only", "HEAD")
	wantChanges(t, statusOf(t, s, root), FileChange{Path: "staged.py", Status: Added, Staged: true})
}

func TestStatusAndDiffOfEachChange(t *testing.T) {
	long := strings.Repeat("line\n", 20)
	root := newRepo(t, map[string]string{
		"edited.py": "one\n", "gone.py": "bye\n", "old name.py": long, "picture.bin": "a\x00b",
	})
	write(t, root, map[string]string{
		"edited.py": "two\n", "added.py": "a\n", "sub/größe [1].py": "x\ny", "new.bin": "\x00", "empty.py": "",
		"picture.bin": "a\x00c", "big.py": strings.Repeat("0123456789\n", maxDiffBytes/10),
	})
	remove(t, root, "gone.py")
	testutil.Git(t, root, "add", "added.py")
	testutil.Git(t, root, "mv", "old name.py", "new name.py")

	s := New()
	st := statusOf(t, s, root)
	if !st.IsGitRepo || !st.GitAvailable || st.NestedInRepo || st.Detached || st.Unborn || st.Branch != "main" || st.LastFetchedAt != "" {
		t.Errorf("status = %+v", st)
	}
	if len(st.Commits) != 1 || st.Commits[0].Subject != "first" || st.Commits[0].Author != "Test" || st.Commits[0].Unpushed {
		t.Errorf("commits = %+v", st.Commits)
	}
	wantChanges(t, st,
		FileChange{Path: "added.py", Status: Added, Staged: true},
		FileChange{Path: "edited.py", Status: Modified, Unstaged: true},
		FileChange{Path: "gone.py", Status: Deleted, Unstaged: true},
		FileChange{Path: "new name.py", OrigPath: "old name.py", Status: Renamed, Staged: true},
		FileChange{Path: "picture.bin", Status: Modified, Unstaged: true},
		FileChange{Path: "big.py", Status: Untracked, Unstaged: true},
		FileChange{Path: "empty.py", Status: Untracked, Unstaged: true},
		FileChange{Path: "new.bin", Status: Untracked, Unstaged: true},
		FileChange{Path: "sub/größe [1].py", Status: Untracked, Unstaged: true})

	for rel, want := range map[string]string{
		"edited.py":        "-one\n+two\n",
		"gone.py":          "-bye\n",
		"added.py":         "+a\n",
		"new name.py":      "rename from old name.py\nrename to new name.py\n",
		"sub/größe [1].py": "--- /dev/null\n+++ b/sub/größe [1].py\n@@ -0,0 +1,2 @@\n+x\n+y\n\\ No newline at end of file\n",
		"empty.py":         "--- /dev/null\n+++ b/empty.py\n",
	} {
		diff := diffOf(t, s, root, rel)
		if !strings.HasSuffix(diff.Diff, want) || diff.Path != rel || diff.Binary || diff.Truncated {
			t.Errorf("%s: %+v", rel, diff)
		}
	}
	for _, rel := range []string{"new.bin", "picture.bin"} {
		if diff := diffOf(t, s, root, rel); !diff.Binary || diff.Diff != "" {
			t.Errorf("%s: %+v", rel, diff)
		}
	}
	checkBig := func() {
		t.Helper()
		diff := diffOf(t, s, root, "big.py")
		if !diff.Truncated || !strings.HasSuffix(diff.Diff, "\n+0123456789\n") || len(diff.Diff) > maxDiffBytes*5/4 {
			t.Errorf("big.py: truncated = %v, %d bytes", diff.Truncated, len(diff.Diff))
		}
	}
	checkBig()
	testutil.Git(t, root, "add", "big.py")
	checkBig()

	testutil.Git(t, root, "checkout", "--detach")
	if st := statusOf(t, s, root); !st.Detached || len(st.Branch) != 7 || !strings.HasPrefix(st.Commits[0].SHA, st.Branch) {
		t.Errorf("detached: %+v", st)
	}
}

func TestLinksToGitHub(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	s := New()
	wantLinks := func(what, branch, pullRequests string) {
		t.Helper()
		if st := statusOf(t, s, root); st.BranchURL != branch || st.PullRequestsURL != pullRequests {
			t.Errorf("%s: branch %q, pull requests %q", what, st.BranchURL, st.PullRequestsURL)
		}
	}
	const page = "https://github.com/me/models"
	wantLinks("no remote", "", "")
	testutil.Git(t, root, "remote", "add", "origin", "git@github.com:Me/Models.git")
	wantLinks("no upstream", "", page+"/pulls")

	track := func(remote, branch string) {
		t.Helper()
		testutil.Git(t, root, "config", "branch.main.remote", remote)
		testutil.Git(t, root, "config", "branch.main.merge", "refs/heads/"+branch)
	}
	// The page is the upstream's, whatever the branch is called here.
	track("origin", "feat/lid")
	wantLinks("ssh", page+"/tree/feat/lid", page+"/pulls")
	track("origin", "fix#12")
	wantLinks("a name no link can hold", "", page+"/pulls")
	testutil.Git(t, root, "remote", "add", "fork", "https://github.com/you/models")
	track("fork", "main")
	wantLinks("a branch on another remote", "", page+"/pulls")

	track("origin", "main")
	testutil.Git(t, root, "remote", "set-url", "origin", "https://gitlab.com/me/models.git")
	wantLinks("another host", "", "")
	testutil.Git(t, root, "remote", "set-url", "origin", "ssh://git@github.com/me/models.git")
	wantLinks("an ssh address", page+"/tree/main", page+"/pulls")
	testutil.Git(t, root, "checkout", "--detach")
	wantLinks("detached", "", page+"/pulls")
	testutil.Git(t, root, "checkout", "--orphan", "fresh")
	testutil.Git(t, root, "config", "branch.fresh.remote", "origin")
	testutil.Git(t, root, "config", "branch.fresh.merge", "refs/heads/fresh")
	wantLinks("unborn", "", page+"/pulls")
}

func TestConflictedFile(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	testutil.Git(t, root, "checkout", "-b", "other")
	write(t, root, map[string]string{"a.py": "other\n"})
	testutil.Git(t, root, "commit", "-am", "other")
	testutil.Git(t, root, "checkout", "main")
	write(t, root, map[string]string{"a.py": "main\n"})
	testutil.Git(t, root, "commit", "-am", "main")
	merge := exec.Command("git", "merge", "other")
	merge.Dir = root
	if merge.Run() == nil {
		t.Fatal("merged without a conflict")
	}
	s := New()
	wantChanges(t, statusOf(t, s, root), FileChange{Path: "a.py", Status: Conflicted, Unstaged: true})
	if diff := diffOf(t, s, root, "a.py"); !strings.Contains(diff.Diff, "<<<<<<<") {
		t.Errorf("diff = %+v", diff)
	}
}

func TestPathsOutsideTheLibraryAreRefused(t *testing.T) {
	root := newRepo(t, map[string]string{"lib/a.py": "a\n", "secret.txt": "s\n"})
	library := filepath.Join(root, "lib")
	s := New()
	for _, rel := range []string{
		"", ".", "..", "../secret.txt", "sub/../../secret.txt", "./a.py", "a.py/", "/etc/passwd", ".git/config", "sub/.GIT/hooks/x", "a\x00b",
	} {
		if _, err := s.Diff(t.Context(), library, rel); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("diff %q: %v", rel, err)
		}
		if _, err := s.Commit(t.Context(), library, "m", []string{"a.py", rel}); !errors.Is(err, ErrInvalidPath) {
			t.Errorf("commit %q: %v", rel, err)
		}
	}
	if _, err := s.Commit(t.Context(), library, "m", nil); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("no files: %v", err)
	}
	if _, err := s.Commit(t.Context(), library, " \n", []string{"a.py"}); !errors.Is(err, ErrEmptyMessage) {
		t.Errorf("no message: %v", err)
	}

	if err := os.Symlink(filepath.Join(root, "secret.txt"), filepath.Join(library, "link.py")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if _, err := s.Diff(t.Context(), library, "link.py"); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("a link out of the library: %v", err)
	}
}

func TestNestedLibrary(t *testing.T) {
	root := newRepo(t, map[string]string{
		"README.md": "r\n", "cad/lib/bin/bin.py": "one\n", "cad/lib/other.py": "one\n", "cad/library2.py": "x\n",
	})
	library := filepath.Join(root, "cad", "lib")
	write(t, root, map[string]string{"README.md": "outside\n"})
	testutil.Git(t, root, "commit", "-am", "outside")

	write(t, root, map[string]string{
		"README.md": "staged outside\n", "cad/library2.py": "y\n", "outside.txt": "u\n",
		"cad/lib/bin/bin.py": "two\n", "cad/lib/other.py": "staged\n", "cad/lib/bin/presets.json": "{}\n",
	})
	testutil.Git(t, root, "add", "README.md", "cad/lib/other.py")

	s := New()
	st := statusOf(t, s, library)
	if !st.NestedInRepo || len(st.Commits) != 1 || st.Commits[0].Subject != "first" {
		t.Errorf("status = %+v", st)
	}
	wantChanges(t, st,
		FileChange{Path: "bin/bin.py", Status: Modified, Unstaged: true},
		FileChange{Path: "other.py", Status: Modified, Staged: true},
		FileChange{Path: "bin/presets.json", Status: Untracked, Unstaged: true})
	if diff := diffOf(t, s, library, "bin/bin.py"); !strings.Contains(diff.Diff, "--- a/bin/bin.py\n+++ b/bin/bin.py\n") {
		t.Errorf("diff = %+v", diff)
	}

	out, err := s.Commit(t.Context(), library, "Update the bin\n\n# Notes stay", []string{"bin/bin.py", "bin/presets.json"})
	if err != nil || !strings.Contains(out.Output, "Update the bin") {
		t.Fatalf("commit: %+v, %v", out, err)
	}
	wantGit(t, root, "cad/lib/bin/bin.py\ncad/lib/bin/presets.json", "show", "--format=", "--name-only", "HEAD")
	wantGit(t, root, "Update the bin\n\n# Notes stay", "log", "-1", "--format=%B")
	wantGit(t, root, "README.md\ncad/lib/other.py", "diff", "--cached", "--name-only")
	wantChanges(t, statusOf(t, s, library), FileChange{Path: "other.py", Status: Modified, Staged: true})
}

func TestCommitDeletedAndRenamedFiles(t *testing.T) {
	root := newRepo(t, map[string]string{
		"gone.py": "a\n", "staged gone.py": "b\n", "old.py": strings.Repeat("c\n", 9), "[a].py": "d\n", "a.py": "e\n", "kept.py": "f\n",
	})
	remove(t, root, "gone.py")
	testutil.Git(t, root, "rm", "staged gone.py")
	testutil.Git(t, root, "mv", "old.py", "new.py")
	// The first file's name is a pattern that matches the second.
	write(t, root, map[string]string{"[a].py": "d2\n", "a.py": "e2\n"})
	s := New()
	if _, err := s.Commit(t.Context(), root, "m", []string{"gone.py", "staged gone.py", "new.py", "[a].py"}); err != nil {
		t.Fatal(err)
	}
	wantGit(t, root, "[a].py\na.py\nkept.py\nnew.py", "ls-tree", "-r", "--name-only", "HEAD")
	wantChanges(t, statusOf(t, s, root), FileChange{Path: "a.py", Status: Modified, Unstaged: true})

	// Taken out of git but kept on disk: commit --only would put it back.
	testutil.Git(t, root, "rm", "--cached", "kept.py")
	wantChanges(t, statusOf(t, s, root),
		FileChange{Path: "a.py", Status: Modified, Unstaged: true},
		FileChange{Path: "kept.py", Status: Deleted, Staged: true, Unstaged: true})
	if _, err := s.Commit(t.Context(), root, "m", []string{"kept.py"}); err == nil || !strings.Contains(err.Error(), "still on disk") {
		t.Errorf("commit of a file kept on disk: %v", err)
	}
	if _, err := s.Commit(t.Context(), root, "m", []string{"new.py"}); err == nil || !strings.Contains(err.Error(), "no changes") {
		t.Errorf("commit of an unchanged file: %v", err)
	}
}

func TestFailedCommitLeavesTheIndexAsItWas(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	hook := filepath.Join(root, ".git", "hooks", "pre-commit")
	testutil.WriteFile(t, hook, "#!/bin/sh\nprintf '\\033[31mnot today\\033[0m\\n'\nexit 1\n")
	if err := os.Chmod(hook, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, root, map[string]string{"new.py": "n\n", "staged.py": "s\n", "a.py": "two\n"})
	testutil.Git(t, root, "add", "staged.py")
	before := testutil.Git(t, root, "status", "--porcelain")

	_, err := New().Commit(t.Context(), root, "m", []string{"new.py", "a.py"})
	var failed *CommandError
	if !errors.As(err, &failed) || failed.Code != CodeGitError || failed.Op != "commit" || failed.Output != "not today" {
		t.Fatalf("err = %#v", err)
	}
	wantGit(t, root, before, "status", "--porcelain")
}

func TestLockedIndex(t *testing.T) {
	delays := lockRetryDelays
	lockRetryDelays = []time.Duration{10 * time.Millisecond, 50 * time.Millisecond}
	t.Cleanup(func() { lockRetryDelays = delays })
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	write(t, root, map[string]string{"a.py": "two\n", "new.py": "n\n"})
	lock := filepath.Join(root, ".git", "index.lock")
	testutil.WriteFile(t, lock, "")

	s := New()
	_, err := s.Commit(t.Context(), root, "m", []string{"a.py"})
	var failed *CommandError
	if !errors.Is(err, ErrIndexLocked) || !errors.As(err, &failed) || failed.Code != CodeIndexLocked {
		t.Fatalf("err = %#v", err)
	}
	if len(statusOf(t, s, root).Changes) != 2 {
		t.Error("a locked index hides the status")
	}

	// A lock that goes away in time is not an error.
	lockRetryDelays = []time.Duration{10 * time.Millisecond, 600 * time.Millisecond}
	timer := time.AfterFunc(150*time.Millisecond, func() { _ = os.Remove(lock) })
	defer timer.Stop()
	if _, err := s.Commit(t.Context(), root, "m", []string{"a.py"}); err != nil {
		t.Fatal(err)
	}
}

func TestRemote(t *testing.T) {
	testutil.IsolateGit(t)
	mine, theirs := testutil.GitClones(t, map[string]string{"a.py": "one\n", "b.py": "one\n"})
	s := New()
	commit := func(root, name, content string) {
		t.Helper()
		write(t, root, map[string]string{name: content})
		if _, err := s.Commit(t.Context(), root, "edit "+name, []string{name}); err != nil {
			t.Fatal(err)
		}
	}
	push := func(root string) {
		t.Helper()
		if _, err := s.Push(t.Context(), root); err != nil {
			t.Fatal(err)
		}
	}

	commit(theirs, "a.py", "two\n")
	st := statusOf(t, s, theirs)
	if st.Upstream != "origin/main" || st.Ahead != 1 || !st.Commits[0].Unpushed || st.Commits[1].Unpushed {
		t.Fatalf("before the push: %+v", st)
	}
	push(theirs)
	if st := statusOf(t, s, theirs); st.Ahead != 0 || st.Commits[0].Unpushed {
		t.Fatalf("after the push: %+v", st)
	}

	if st := statusOf(t, s, mine); st.Behind != 0 || st.LastFetchedAt != "" {
		t.Fatalf("before the fetch: %+v", st)
	}
	if _, err := s.Fetch(t.Context(), mine); err != nil {
		t.Fatal(err)
	}
	st = statusOf(t, s, mine)
	if at, err := time.Parse(time.RFC3339, st.LastFetchedAt); st.Behind != 1 || err != nil || time.Since(at) > time.Minute {
		t.Fatalf("after the fetch: %+v", st)
	}
	// Another run of SliderCAD learns of the fetch from the repository.
	if other := statusOf(t, New(), mine); other.LastFetchedAt == "" {
		t.Error("the fetch is not remembered")
	}

	pulled, err := s.Pull(t.Context(), mine)
	if err != nil || !pulled.Changed || statusOf(t, s, mine).Behind != 0 {
		t.Fatalf("pull: %+v, %v", pulled, err)
	}
	if pulled, err = s.Pull(t.Context(), mine); err != nil || pulled.Changed {
		t.Fatalf("pull with nothing new: %+v, %v", pulled, err)
	}

	// Both sides have commits: git refuses the pull and the push.
	commit(theirs, "a.py", "three\n")
	push(theirs)
	commit(mine, "b.py", "mine\n")
	if pushed, err := s.Push(t.Context(), mine); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("push: %+v, %v", pushed, err)
	}
	synced, err := s.Sync(t.Context(), mine)
	var failed *CommandError
	if !errors.As(err, &failed) || failed.Code != CodeGitError || !strings.Contains(failed.Output, "fast-forward") ||
		synced.Stage != StagePull || synced.Pulled {
		t.Fatalf("sync of diverged branches: %+v, %v", synced, err)
	}

	testutil.Git(t, mine, "reset", "--hard", "origin/main~1")
	if synced, err = s.Sync(t.Context(), mine); err != nil || !synced.Pulled {
		t.Fatalf("sync: %+v, %v", synced, err)
	}
	commit(mine, "b.py", "mine\n")
	if synced, err = s.Sync(t.Context(), mine); err != nil || synced.Pulled || statusOf(t, s, mine).Ahead != 0 {
		t.Fatalf("sync of a new commit: %+v, %v", synced, err)
	}
}

func TestFailedFetchIsNotTheLastOne(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	testutil.Git(t, root, "remote", "add", "origin", filepath.Join(t.TempDir(), "missing"))
	s := New()
	if _, err := s.Fetch(t.Context(), root); err == nil {
		t.Fatal("fetched from nowhere")
	}
	if st := statusOf(t, s, root); st.LastFetchedAt != "" {
		t.Errorf("last fetched at %s", st.LastFetchedAt)
	}
}

func TestMissingGit(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	program, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", t.TempDir())
	s := New()
	s.folders = nil
	asked := 0
	s.loginPATH = func(context.Context) string { asked++; return "" }
	for range 2 {
		st := statusOf(t, s, root)
		if !st.IsGitRepo || st.GitAvailable || st.ErrorCode != CodeGitNotFound || st.Error != "Git was not found on PATH." ||
			st.Branch != "main" || st.Changes == nil || st.Commits == nil {
			t.Fatalf("status = %+v", st)
		}
	}
	if asked != 1 {
		t.Errorf("started the login shell %d times", asked)
	}
	if _, err := s.Fetch(t.Context(), root); !errors.Is(err, ErrGitNotFound) {
		t.Errorf("fetch: %v", err)
	}

	// Git is found once it is there, without a restart.
	s.folders = []string{filepath.Dir(program)}
	if st := statusOf(t, s, root); !st.GitAvailable {
		t.Errorf("status = %+v", st)
	}
	fromShell := New()
	fromShell.folders = nil
	fromShell.loginPATH = func(context.Context) string { return filepath.Dir(program) }
	if st := statusOf(t, fromShell, root); !st.GitAvailable {
		t.Errorf("status = %+v", st)
	}
}

func TestGitStartedByAnotherGit(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	write(t, root, map[string]string{"a.py": "two\n"})
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "elsewhere"))
	t.Setenv("GIT_INDEX_FILE", filepath.Join(t.TempDir(), "index"))
	wantChanges(t, statusOf(t, New(), root), FileChange{Path: "a.py", Status: Modified, Unstaged: true})
}

func TestGitThatHangsIsStopped(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	program := filepath.Join(t.TempDir(), "git")
	testutil.WriteFile(t, program, "#!/bin/sh\nsleep 30\n")
	if err := os.Chmod(program, 0o755); err != nil {
		t.Fatal(err)
	}
	repo := &repository{service: New(), program: program, root: t.TempDir()}
	started := time.Now()
	_, err := repo.run(t.Context(), command{args: []string{"fetch"}, timeout: 50 * time.Millisecond})
	if err == nil || !strings.Contains(err.Error(), "did not finish") || time.Since(started) > 10*time.Second {
		t.Errorf("after %s: %v", time.Since(started), err)
	}
}

func TestCleanOutput(t *testing.T) {
	for text, want := range map[string]string{
		"fatal: unable to access 'https://me:ghp_x@example.com/r.git/': no\n": "fatal: unable to access 'https://example.com/r.git/': no",
		"To git@example.com:me/r.git":                                         "To git@example.com:me/r.git",
		"\x1b[1;31mred\x1b[0m\r\n10%\r100%\n\a":                               "red\n100%",
	} {
		if got := cleanOutput(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
