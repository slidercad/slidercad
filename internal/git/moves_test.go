package git

import (
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

// wantMoves checks where the status says that untracked files were before, by their path now.
func wantMoves(t *testing.T, st Status, want map[string]string) {
	t.Helper()
	got := map[string]string{}
	for _, change := range st.Changes {
		if change.MovedFrom == "" {
			continue
		}
		if change.Status != Untracked {
			t.Errorf("%+v is not untracked", change)
		}
		got[change.Path] = change.MovedFrom
	}
	if !maps.Equal(got, want) {
		t.Errorf("moves = %v, want %v\nof %+v", got, want, st.Changes)
	}
}

// move moves a file as any program but git does.
func move(t *testing.T, root, from, to string) {
	t.Helper()
	target := filepath.Join(root, filepath.FromSlash(to))
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(root, filepath.FromSlash(from)), target); err != nil {
		t.Fatal(err)
	}
}

// model is the code of a model that has little in common with one of another name.
func model(name string) string { return strings.Repeat("make("+name+")\n", 20) }

func TestMovesWithoutGit(t *testing.T) {
	// The presets are alike, so that only the models say whose they are.
	const noPresets = "{\"presets\": {}}\n"
	root := newRepo(t, map[string]string{
		"box/box.py": model("box"), "box/presets.json": noPresets,
		"cup.py": model("cup"), "cup.presets.json": noPresets,
		"lid.py": model("lid"), "gone.py": model("gone"), "empty.py": "", "staged.py": model("staged"),
	})
	// A model that gets a folder of its name has its presets under another name there.
	move(t, root, "box/box.py", "a/crate.py")
	move(t, root, "box/presets.json", "a/crate.presets.json")
	move(t, root, "cup.py", "mug/mug.py")
	move(t, root, "cup.presets.json", "mug/presets.json")
	write(t, root, map[string]string{"mug/presets.json": "{\"presets\": {\"tall\": {\"params\": {\"height\": 120}}}}\n"})
	// Edited since, and with another new file that is less like it.
	move(t, root, "lid.py", "sub/[1] größe.py")
	write(t, root, map[string]string{
		"sub/[1] größe.py": model("lid") + "more\n", "aaa.py": model("lid")[:150] + model("other")[:120],
	})
	remove(t, root, "gone.py")
	// An empty file is like any other.
	move(t, root, "empty.py", "blank.py")
	// Git knows of this one. A file that was added since the last commit is not there to go back to.
	testutil.Git(t, root, "mv", "staged.py", "told.py")
	write(t, root, map[string]string{"late.py": model("late")})
	testutil.Git(t, root, "add", "late.py")
	move(t, root, "late.py", "later.py")

	index := filepath.Join(root, ".git", "index")
	before, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	st := statusOf(t, New(), root)
	wantMoves(t, st, map[string]string{
		"a/crate.py": "box/box.py", "a/crate.presets.json": "box/presets.json",
		"mug/mug.py": "cup.py", "mug/presets.json": "cup.presets.json", "sub/[1] größe.py": "lid.py",
	})
	after, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("the index was written to")
	}

	// Both entries are as they would be without the other, so a commit takes them as before.
	if _, err := New().Commit(t.Context(), root, "Move", []string{"lid.py", "sub/[1] größe.py"}); err != nil {
		t.Fatal(err)
	}
	wantGit(t, root, "D\tlid.py\nA\tsub/[1] größe.py",
		"-c", "core.quotepath=false", "show", "--format=", "--name-status", "--no-renames")
}

func TestMovesInAFolderOfALinkedWorktree(t *testing.T) {
	main := newRepo(t, map[string]string{"cad/old.py": model("old"), "outside.py": model("outside")})
	root := filepath.Join(t.TempDir(), "linked")
	testutil.Git(t, main, "worktree", "add", root)
	move(t, root, "cad/old.py", "cad/sub/new.py")
	// To the library this is a new file.
	move(t, root, "outside.py", "cad/inside.py")
	// There is no empty file here, whose object git would write for a new one that it is told of.
	objects := testutil.Git(t, root, "count-objects")
	wantMoves(t, statusOf(t, New(), filepath.Join(root, "cad")), map[string]string{"sub/new.py": "old.py"})
	wantGit(t, root, objects, "count-objects")
	wantMoves(t, statusOf(t, New(), main), map[string]string{})
}

func TestStatusWhenMovesCannotBeFoundOut(t *testing.T) {
	root := newRepo(t, map[string]string{"old.py": model("old")})
	move(t, root, "old.py", "new.py")
	t.Setenv("TMPDIR", filepath.Join(root, "missing"))
	t.Setenv("TMP", filepath.Join(root, "missing"))
	wantChanges(t, statusOf(t, New(), root),
		FileChange{Path: "old.py", Status: Deleted, Unstaged: true}, FileChange{Path: "new.py", Status: Untracked, Unstaged: true})
}
