package git

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

// filesIn reads every file below a folder, by its path with forward slashes.
func filesIn(t *testing.T, root string) map[string]string {
	t.Helper()
	files := map[string]string{}
	err := filepath.WalkDir(root, func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(name)
		rel, _ := filepath.Rel(root, name)
		files[filepath.ToSlash(rel)] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func wantFiles(t *testing.T, root string, want map[string]string) {
	t.Helper()
	if got := filesIn(t, root); !maps.Equal(got, want) {
		t.Fatalf("files in %s = %v\nwant %v", root, got, want)
	}
}

func snapshotOf(t *testing.T, library, rel string, others ...string) Snapshot {
	t.Helper()
	snap, err := New().Snapshot(t.Context(), library, rel, others, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return snap
}

func TestSnapshotIsTheLastCommit(t *testing.T) {
	committed := map[string]string{
		"staged.py": "old staged\n", "unstaged.py": "old unstaged\n", "deleted.py": "old deleted\n",
		"kept/a [1].py": "kept\n", "notes.md": "not exported\n", ".gitattributes": "notes.md export-ignore\n",
	}
	root := newRepo(t, committed)
	write(t, root, map[string]string{"staged.py": "new\n", "added.py": "new\n"})
	testutil.Git(t, root, "add", "staged.py", "added.py")
	write(t, root, map[string]string{"unstaged.py": "new\n", "untracked.py": "new\n"})
	remove(t, root, "deleted.py")

	state := func() []string {
		return []string{
			testutil.Git(t, root, "status", "--porcelain"),
			testutil.Git(t, root, "worktree", "list"),
			testutil.Git(t, root, "diff", "--cached"),
		}
	}
	before := state()
	// After git status, which may itself save what it learned in the index.
	index, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	onDisk := filesIn(t, filepath.Join(root, "kept"))

	snap := snapshotOf(t, root, "unstaged.py")
	wantFiles(t, snap.Libraries[root], committed)
	if snap.File != "unstaged.py" || snap.Commit.Subject != "first" {
		t.Errorf("snapshot = %+v", snap)
	}
	wantGit(t, root, snap.Commit.SHA, "rev-parse", "HEAD")
	wantGit(t, root, snap.Commit.ShortSHA, "rev-parse", "--short", "HEAD")

	after, err := os.ReadFile(filepath.Join(root, ".git", "index"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(index) {
		t.Error("the index was written to")
	}
	if got := state(); !reflect.DeepEqual(got, before) {
		t.Errorf("repository after = %q\nwant %q", got, before)
	}
	wantFiles(t, filepath.Join(root, "kept"), onDisk)
	wantContent(t, root, map[string]string{"staged.py": "new\n", "unstaged.py": "new\n", "untracked.py": "new\n"})
}

func TestSnapshotOfLibrariesInOneRepository(t *testing.T) {
	root := newRepo(t, map[string]string{
		"cad/parts/a.py": "old\n", "cad/shared/b.py": "old\n", "firmware/main.c": "old\n",
	})
	write(t, root, map[string]string{"cad/parts/a.py": "new\n", "cad/shared/b.py": "new\n", "cad/later/c.py": "new\n"})
	parts, shared, later := filepath.Join(root, "cad", "parts"), filepath.Join(root, "cad", "shared"), filepath.Join(root, "cad", "later")
	elsewhere, noRepo := newRepo(t, map[string]string{"d.py": "old\n"}), t.TempDir()

	snap := snapshotOf(t, parts, "a.py", parts, shared, later, elsewhere, noRepo)
	if len(snap.Libraries) != 3 {
		t.Fatalf("libraries = %v", snap.Libraries)
	}
	wantFiles(t, snap.Libraries[parts], map[string]string{"a.py": "old\n"})
	wantFiles(t, snap.Libraries[shared], map[string]string{"b.py": "old\n"})
	wantFiles(t, snap.Libraries[later], map[string]string{})
	// Each is at its place in the repository, and nothing outside the libraries is copied.
	wantFiles(t, filepath.Dir(filepath.Dir(snap.Libraries[parts])), map[string]string{
		"cad/parts/a.py": "old\n", "cad/shared/b.py": "old\n",
	})
}

func TestSnapshotForARenamedFile(t *testing.T) {
	root := newRepo(t, map[string]string{"lib/old.py": "a\nb\nc\n", "outside.py": "d\ne\nf\n"})
	library := filepath.Join(root, "lib")
	testutil.Git(t, root, "mv", "lib/old.py", "lib/new.py")
	testutil.Git(t, root, "mv", "outside.py", "lib/inside.py")

	if snap := snapshotOf(t, library, "new.py"); snap.File != "old.py" {
		t.Errorf("file = %q", snap.File)
	}
	if _, err := New().Snapshot(t.Context(), library, "inside.py", nil, t.TempDir()); !errors.Is(err, ErrNotInLastCommit) {
		t.Errorf("file from outside the library: %v", err)
	}
}

func TestSnapshotForAFileMovedWithoutGit(t *testing.T) {
	root := newRepo(t, map[string]string{"old.py": "a\nb\nc\n"})
	remove(t, root, "old.py")
	write(t, root, map[string]string{"sub/new.py": "a\nb\nc\n"})
	if snap := snapshotOf(t, root, "sub/new.py"); snap.File != "old.py" {
		t.Errorf("file = %q", snap.File)
	}
}

// Another library that git cannot read is as good as one elsewhere. The compared one has to be readable.
func TestSnapshotBesideAnUnreadableRepository(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "a\n"})
	broken := newRepo(t, map[string]string{"b.py": "b\n"})
	write(t, broken, map[string]string{".git/config": "[core\n"})

	if snap := snapshotOf(t, root, "a.py", broken); len(snap.Libraries) != 1 {
		t.Errorf("libraries = %v", snap.Libraries)
	}
	if _, err := New().Snapshot(t.Context(), broken, "b.py", []string{root}, t.TempDir()); err == nil {
		t.Error("the library's own repository cannot be read, and that was not said")
	}
}

func TestSnapshotRefusals(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "a\n", ".gitignore": "ignored.py\n"})
	write(t, root, map[string]string{"new.py": "b\n", "added.py": "c\n", "ignored.py": "d\n"})
	testutil.Git(t, root, "add", "added.py")
	for _, rel := range []string{"new.py", "added.py", "ignored.py", "missing.py"} {
		if _, err := New().Snapshot(t.Context(), root, rel, nil, t.TempDir()); !errors.Is(err, ErrNotInLastCommit) {
			t.Errorf("%s: %v", rel, err)
		}
	}
	if _, err := New().Snapshot(t.Context(), root, "../a.py", nil, t.TempDir()); !errors.Is(err, ErrInvalidPath) {
		t.Errorf("path outside the library: %v", err)
	}
	if _, err := New().Snapshot(t.Context(), t.TempDir(), "a.py", nil, t.TempDir()); !errors.Is(err, ErrNotGitRepo) {
		t.Errorf("no repository: %v", err)
	}

	unborn := t.TempDir()
	testutil.Git(t, unborn, "init")
	write(t, unborn, map[string]string{"a.py": "a\n"})
	if _, err := New().Snapshot(t.Context(), unborn, "a.py", nil, t.TempDir()); !errors.Is(err, ErrNoCommit) {
		t.Errorf("no commit yet: %v", err)
	}
}
