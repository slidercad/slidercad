package git

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/testutil"
)

// shown gives the files at the paths as the user sees them in the status.
func shown(t *testing.T, st Status, rels ...string) []ShownFile {
	t.Helper()
	var files []ShownFile
	for _, rel := range rels {
		i := slices.IndexFunc(st.Changes, func(c FileChange) bool { return c.Path == rel })
		if i < 0 {
			t.Fatalf("%s has not changed: %+v", rel, st.Changes)
		}
		c := st.Changes[i]
		files = append(files, ShownFile{
			Path: rel, OrigPath: c.OrigPath, MovedFrom: c.MovedFrom, Status: c.Status, Fingerprint: c.Fingerprint,
		})
	}
	return files
}

// trashOf stands in for the trash of a library: it takes files away and keeps what was in them.
func trashOf(t *testing.T, library string, into map[string]string) func(string) error {
	t.Helper()
	return func(rel string) error {
		name := filepath.Join(library, filepath.FromSlash(rel))
		content, err := os.ReadFile(name)
		if err != nil {
			return err
		}
		into[rel] = string(content)
		return os.Remove(name)
	}
}

// discard discards the changes to the paths, and checks what went to the trash.
func discard(t *testing.T, library string, wantTrash map[string]string, rels ...string) {
	t.Helper()
	s := New()
	trashed := map[string]string{}
	changed, err := s.Discard(t.Context(), library, shown(t, statusOf(t, s, library), rels...), trashOf(t, library, trashed))
	if err != nil || !changed {
		t.Fatalf("discard %v: changed = %v, %v", rels, changed, err)
	}
	if len(trashed) != len(wantTrash) {
		t.Errorf("trashed %v, want %v", trashed, wantTrash)
	}
	for rel, want := range wantTrash {
		if trashed[rel] != want {
			t.Errorf("trashed %s = %q, want %q", rel, trashed[rel], want)
		}
	}
}

// wantRefusedDiscard checks that a discard is refused before anything has happened.
func wantRefusedDiscard(t *testing.T, library string, files []ShownFile, want string) {
	t.Helper()
	before := testutil.Git(t, library, "status", "--porcelain", "-uall")
	changed, err := New().Discard(t.Context(), library, files, func(rel string) error {
		t.Errorf("%s went to the trash", rel)
		return nil
	})
	if changed || err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("changed = %v, err = %v, want %q", changed, err, want)
	}
	wantGit(t, library, before, "status", "--porcelain", "-uall")
}

func wantContent(t *testing.T, root string, files map[string]string) {
	t.Helper()
	for name, want := range files {
		if got, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))); err != nil || string(got) != want {
			t.Errorf("%s = %q, %v, want %q", name, got, err, want)
		}
	}
}

func TestDiscardModifiedAndDeletedFiles(t *testing.T) {
	committed := map[string]string{
		"unstaged.py": "one\n", "staged.py": "one\n", "both.py": "one\n", "gone.py": "one\n", "staged gone.py": "one\n",
		"uncached.py": "one\n", "other.py": "one\n", "half.py": "one\n",
	}
	root := newRepo(t, committed)
	write(t, root, map[string]string{"staged.py": "two\n", "both.py": "two\n", "half.py": "two\n"})
	testutil.Git(t, root, "add", "staged.py", "both.py", "half.py")
	write(t, root, map[string]string{
		"unstaged.py": "two\n", "both.py": "three\n", "half.py": "three\n", "other.py": "two\n", "new.py": "new\n",
	})
	remove(t, root, "gone.py")
	testutil.Git(t, root, "rm", "staged gone.py")
	// Taken out of git, and edited since. What is on disk is overwritten.
	testutil.Git(t, root, "rm", "--cached", "uncached.py")
	write(t, root, map[string]string{"uncached.py": "edited\n"})

	discard(t, root, nil, "unstaged.py", "staged.py", "both.py", "gone.py", "staged gone.py", "uncached.py")
	wantContent(t, root, map[string]string{
		"unstaged.py": "one\n", "staged.py": "one\n", "both.py": "one\n", "gone.py": "one\n", "staged gone.py": "one\n",
		"uncached.py": "one\n",
		// Not asked for, so left alone, with what is staged of it.
		"half.py": "three\n", "other.py": "two\n", "new.py": "new\n",
	})
	wantGit(t, root, "MM half.py\n M other.py\n?? new.py", "status", "--porcelain")
	wantGit(t, root, "two", "show", ":half.py")
}

func TestDiscardNewFiles(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n", "a1.py": "one\n"})
	write(t, root, map[string]string{
		"added.py": "a\n", "brief.py": "b\n", "intended.py": "i\n", "sub/new.py": "n\n", "*.py": "star\n", "a[1].py": "bracket\n",
		"kept.py": "k\n", "a.py": "two\n", "a1.py": "two\n",
	})
	testutil.Git(t, root, "add", "added.py", "brief.py", "kept.py")
	testutil.Git(t, root, "add", "--intent-to-add", "intended.py")
	remove(t, root, "brief.py")

	// As patterns, two of these names would match other files.
	discard(t, root,
		map[string]string{"added.py": "a\n", "intended.py": "i\n", "sub/new.py": "n\n", "*.py": "star\n", "a[1].py": "bracket\n"},
		"added.py", "brief.py", "intended.py", "sub/new.py", "*.py", "a[1].py")
	wantGit(t, root, " M a.py\n M a1.py\nA  kept.py", "status", "--porcelain")
}

func TestDiscardNamesThatArePatterns(t *testing.T) {
	root := newRepo(t, map[string]string{"a[1].py": "one\n", "a1.py": "one\n"})
	write(t, root, map[string]string{"a[1].py": "two\n", "a1.py": "two\n"})
	discard(t, root, nil, "a[1].py")
	wantGit(t, root, " M a1.py", "status", "--porcelain")
}

func TestDiscardRenamedFiles(t *testing.T) {
	long := strings.Repeat("line\n", 20)
	root := newRepo(t, map[string]string{"old.py": long, "first.py": strings.Repeat("x\n", 20), "b.py": strings.Repeat("b\n", 20)})
	testutil.Git(t, root, "mv", "old.py", "new.py")
	write(t, root, map[string]string{"new.py": long + "more\n"})
	// Renamed, and then deleted: only the old name can come back.
	testutil.Git(t, root, "mv", "first.py", "second.py")
	remove(t, root, "second.py")
	// Renamed, with a new file under the old name.
	testutil.Git(t, root, "mv", "b.py", "c.py")
	write(t, root, map[string]string{"b.py": "precious\n"})

	st := statusOf(t, New(), root)
	wantRefusedDiscard(t, root, shown(t, st, "c.py"), "There is a new file at b.py")
	discard(t, root, map[string]string{"new.py": long + "more\n", "c.py": strings.Repeat("b\n", 20), "b.py": "precious\n"},
		"new.py", "second.py", "c.py", "b.py")
	wantGit(t, root, "", "status", "--porcelain")
}

func TestDiscardInAFolderOfALargerRepository(t *testing.T) {
	root := newRepo(t, map[string]string{"bin.py": "one\n", "cad/bin.py": "one\n", "moved.py": strings.Repeat("m\n", 20)})
	library := filepath.Join(root, "cad")
	write(t, root, map[string]string{"bin.py": "two\n", "cad/bin.py": "two\n", "cad/new.py": "n\n", "new.py": "outside\n"})
	testutil.Git(t, root, "add", "bin.py", "cad")
	testutil.Git(t, root, "mv", "moved.py", "cad/moved.py")
	// To the library the moved file is a new one. Where it came from is not its to restore.
	discard(t, library, map[string]string{"new.py": "n\n", "moved.py": strings.Repeat("m\n", 20)}, "bin.py", "new.py", "moved.py")
	wantGit(t, root, "M  bin.py\nD  moved.py\n?? new.py", "status", "--porcelain")
	wantContent(t, root, map[string]string{"bin.py": "two\n", "cad/bin.py": "one\n"})
}

func TestDiscardBeforeTheFirstCommit(t *testing.T) {
	testutil.IsolateGit(t)
	root := t.TempDir()
	testutil.Git(t, root, "init")
	write(t, root, map[string]string{"added.py": "a\n", "brief.py": "b\n", "new.py": "n\n", "kept.py": "k\n"})
	testutil.Git(t, root, "add", "added.py", "brief.py", "kept.py")
	remove(t, root, "brief.py")
	discard(t, root, map[string]string{"added.py": "a\n", "new.py": "n\n"}, "added.py", "brief.py", "new.py")
	wantGit(t, root, "A  kept.py", "status", "--porcelain")
}

func TestDiscardRefusals(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n", "b.py": "one\n", "taken.py": "one\n", "sub/c.py": "one\n"})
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
	write(t, root, map[string]string{"b.py": "two\n", "new.py": "n\n"})
	// Git would delete what is in these places now, which it has no copy of.
	remove(t, root, "taken.py")
	remove(t, root, "sub/c.py")
	remove(t, root, "sub")
	write(t, root, map[string]string{"taken.py/precious.txt": "p\n", "sub": "precious\n"})

	st := statusOf(t, New(), root)
	b, fresh := shown(t, st, "b.py")[0], shown(t, st, "new.py")[0]
	for name, tc := range map[string]struct {
		file ShownFile
		want string
	}{
		"conflict":              {shown(t, st, "a.py")[0], "Resolve it in a terminal"},
		"folder in its place":   {shown(t, st, "taken.py")[0], "is a folder now"},
		"file for its folder":   {shown(t, st, "sub/c.py")[0], "sub is no longer a folder"},
		"no longer changed":     {ShownFile{Path: "sub.py", Status: Modified}, ErrFilesChanged.Error()},
		"another status":        {ShownFile{Path: "b.py", Status: Deleted}, ErrFilesChanged.Error()},
		"another original path": {ShownFile{Path: "b.py", OrigPath: "z.py", Status: Modified}, ErrFilesChanged.Error()},
		"outside the library":   {ShownFile{Path: "../b.py", Status: Modified}, ErrInvalidPath.Error()},
		"old path outside":      {ShownFile{Path: "b.py", OrigPath: "../z.py", Status: Renamed}, ErrInvalidPath.Error()},
	} {
		t.Run(name, func(t *testing.T) {
			// With others that could be discarded, which are then left alone too.
			wantRefusedDiscard(t, root, []ShownFile{b, fresh, tc.file}, tc.want)
		})
	}
	wantRefusedDiscard(t, root, nil, "choose at least one file")
	wantContent(t, root, map[string]string{"b.py": "two\n", "new.py": "n\n", "taken.py/precious.txt": "p\n", "sub": "precious\n"})
}

func TestDiscardOfFilesEditedSinceTheyWereShown(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n", "b.py": "one\n", "gone.py": "one\n"})
	write(t, root, map[string]string{"a.py": "two\n", "b.py": "two\n", "new.py": "two\n"})
	remove(t, root, "gone.py")
	edit := func(name string) {
		t.Helper()
		// As long as before, and maybe within the same tick of the file system's clock.
		write(t, root, map[string]string{name: "six\n"})
		later := time.Now().Add(time.Millisecond)
		if err := os.Chtimes(filepath.Join(root, name), later, later); err != nil {
			t.Fatal(err)
		}
	}
	files := shown(t, statusOf(t, New(), root), "a.py", "b.py", "new.py")
	for _, name := range []string{"b.py", "new.py"} {
		edit(name)
		wantRefusedDiscard(t, root, files, ErrFilesChanged.Error())
		files = shown(t, statusOf(t, New(), root), "a.py", "b.py", "new.py")
	}
	discard(t, root, map[string]string{"new.py": "six\n"}, "a.py", "b.py", "new.py", "gone.py")
	wantGit(t, root, "", "status", "--porcelain")
}

func TestDiscardRefusesAChangedIndexWithTheSameWorkingFile(t *testing.T) {
	root := newRepo(t, map[string]string{"clip.py": "original\n"})
	write(t, root, map[string]string{"clip.py": "staged\n"})
	testutil.Git(t, root, "add", "clip.py")
	write(t, root, map[string]string{"clip.py": "on disk\n"})
	files := shown(t, statusOf(t, New(), root), "clip.py")
	testutil.Git(t, root, "restore", "--staged", "clip.py")
	wantRefusedDiscard(t, root, files, ErrFilesChanged.Error())
	wantContent(t, root, map[string]string{"clip.py": "on disk\n"})
}

func TestDiscardOfAMoveWithoutGit(t *testing.T) {
	code := strings.Repeat("line\n", 20)
	root := newRepo(t, map[string]string{"old.py": code})
	write(t, root, map[string]string{"sub/new.py": code + "more\n"})
	remove(t, root, "old.py")

	files := shown(t, statusOf(t, New(), root), "old.py", "sub/new.py")
	if files[1].MovedFrom != "old.py" {
		t.Fatalf("files = %+v", files)
	}
	// A new file where the old one was is not to be written over.
	write(t, root, map[string]string{"old.py": "precious\n"})
	wantRefusedDiscard(t, root, files, ErrFilesChanged.Error())
	wantContent(t, root, map[string]string{"old.py": "precious\n"})
	remove(t, root, "old.py")

	discard(t, root, map[string]string{"sub/new.py": code + "more\n"}, "old.py", "sub/new.py")
	wantGit(t, root, "", "status", "--porcelain")
}

// Git does not report such a rename for a library's own folder, but nothing promises that it never will.
func TestRenameFromOutsideTheLibraryIsRefused(t *testing.T) {
	repo := &repository{scope: "cad", root: t.TempDir()}
	st := repo.parseStatus("2 R. N... 100644 100644 100644 a b R100 cad/new.py\x00old.py\x00")
	wantChanges(t, st, FileChange{Path: "new.py", Status: Renamed, Staged: true})
	if _, err := repo.planDiscard(t.Context(), st, shown(t, st, "new.py")); err == nil || !strings.Contains(err.Error(), "from outside") {
		t.Errorf("err = %v", err)
	}
}

func TestDiscardThatFailsPartOfTheWay(t *testing.T) {
	root := newRepo(t, map[string]string{"a.py": "one\n"})
	write(t, root, map[string]string{"a.py": "two\n", "first.py": "1\n", "second.py": "2\n"})
	s := New()
	full := errors.New("the trash is full")
	trashed := map[string]string{}
	changed, err := s.Discard(t.Context(), root, shown(t, statusOf(t, s, root), "a.py", "first.py", "second.py"), func(rel string) error {
		if rel == "second.py" {
			return full
		}
		return trashOf(t, root, trashed)(rel)
	})
	if !changed || !errors.Is(err, full) || len(trashed) != 1 {
		t.Errorf("changed = %v, err = %v, trashed %v", changed, err, trashed)
	}
	wantGit(t, root, " M a.py\n?? second.py", "status", "--porcelain")
}
