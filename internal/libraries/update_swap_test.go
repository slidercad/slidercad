package libraries

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

// untouched fails the test unless lib is still exactly the installed version.
func untouched(t *testing.T, lib config.Library) {
	t.Helper()
	if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "v = 1\n" {
		t.Fatal("library folder was changed")
	}
	noLeftovers(t, filepath.Dir(lib.Path))
}

func TestUpdateRechecksFolderAfterBeforeSwap(t *testing.T) {
	archive := upstream(t, testVersions)
	tests := []struct {
		name    string
		change  func(t *testing.T, root string)
		discard bool
		want    error
	}{
		{"git checkout appears", func(t *testing.T, root string) {
			if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, false, ErrGitRepo},
		{"git checkout appears despite discard", func(t *testing.T, root string) {
			if err := os.Mkdir(filepath.Join(root, ".git"), 0o755); err != nil {
				t.Fatal(err)
			}
		}, true, ErrGitRepo},
		{"file is edited", func(t *testing.T, root string) {
			writeTree(t, root, map[string]string{"box/box.py": "my edit\n"})
		}, false, ErrModified},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			lib := installed(t, archive)
			opts := updateOpts(lib, archive, t.TempDir())
			opts.DiscardModified = tc.discard
			afterCalls := 0
			opts.BeforeSwap = func() error { tc.change(t, lib.Path); return nil }
			opts.AfterSwap = func() { afterCalls++ }
			res, err := Update(context.Background(), opts, nil)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
			if afterCalls != 1 || res.Swapped {
				t.Fatalf("AfterSwap calls = %d, swapped = %v", afterCalls, res.Swapped)
			}
			noLeftovers(t, filepath.Dir(lib.Path))
			if tc.name == "file is edited" && readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "my edit\n" {
				t.Fatal("the user's edit was lost")
			}
		})
	}
}

func TestUpdateReplacesEditsMadeDuringDownloadWhenDiscarding(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	opts := updateOpts(lib, archive, t.TempDir())
	opts.DiscardModified = true
	opts.BeforeSwap = func() error {
		writeTree(t, lib.Path, map[string]string{"box/box.py": "my edit\n"})
		return nil
	}
	if _, err := Update(context.Background(), opts, nil); err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "v = 2\n" {
		t.Fatal("update did not replace the folder")
	}
}

func TestUpdateStopsWhenBeforeSwapFails(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	opts := updateOpts(lib, archive, t.TempDir())
	afterCalls := 0
	opts.BeforeSwap = func() error { return errors.New("library was removed") }
	opts.AfterSwap = func() { afterCalls++ }
	opts.Persist = func(config.LibraryOrigin) error { t.Fatal("Persist ran"); return nil }
	res, err := Update(context.Background(), opts, nil)
	if err == nil || !strings.Contains(err.Error(), "library was removed") {
		t.Fatalf("err = %v", err)
	}
	if afterCalls != 1 || res.Swapped {
		t.Fatalf("AfterSwap calls = %d, swapped = %v", afterCalls, res.Swapped)
	}
	untouched(t, lib)
}

func TestUpdateReportsSwappedOnlyWhenFolderChanged(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	opts := updateOpts(lib, archive, t.TempDir())
	opts.Persist = func(config.LibraryOrigin) error { return errors.New("disk full") }
	res, err := Update(context.Background(), opts, nil)
	if err == nil || res.Swapped {
		t.Fatalf("restored update: swapped = %v, err = %v", res.Swapped, err)
	}

	lib = installed(t, archive)
	res, err = Update(context.Background(), updateOpts(lib, archive, t.TempDir()), nil)
	if err != nil || !res.Swapped {
		t.Fatalf("successful update: swapped = %v, err = %v", res.Swapped, err)
	}
}

func TestUpdateKeepsCarriedFoldersWhenRestoreFails(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	writeTree(t, lib.Path, map[string]string{".venv/pyvenv.cfg": "cfg"})
	real := rename
	t.Cleanup(func() { rename = real })
	rename = func(src, dst string) error {
		inStaging := strings.HasPrefix(filepath.Base(filepath.Dir(src)), stagingPrefix)
		if strings.HasPrefix(filepath.Base(src), stagingPrefix) || inStaging && filepath.Base(src) == ".venv" {
			return errors.New("simulated failure")
		}
		return real(src, dst)
	}
	_, err := Update(context.Background(), updateOpts(lib, archive, t.TempDir()), nil)
	if err == nil {
		t.Fatal("expected failure")
	}
	entries, _ := filepath.Glob(filepath.Join(filepath.Dir(lib.Path), stagingPrefix+"*"))
	if len(entries) != 1 {
		t.Fatalf("staging folders = %v, want the one holding the venv", entries)
	}
	if !strings.Contains(err.Error(), entries[0]) {
		t.Fatalf("error does not name %s: %v", entries[0], err)
	}
	if readFile(t, filepath.Join(entries[0], ".venv", "pyvenv.cfg")) != "cfg" {
		t.Fatal("venv was deleted")
	}
}

func TestUpdateRefusesLinkedFolder(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	link := filepath.Join(t.TempDir(), "linked")
	if err := os.Symlink(lib.Path, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	lib.Path = link
	if _, err := Update(context.Background(), updateOpts(lib, archive, t.TempDir()), nil); !errors.Is(err, ErrSymlink) {
		t.Fatalf("err = %v, want ErrSymlink", err)
	}
}

func TestUpdateNoticesEditsInNestedDotDirectory(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	writeTree(t, lib.Path, map[string]string{"box/.agents/notes.md": "mine\n"})
	if _, err := Update(context.Background(), updateOpts(lib, archive, t.TempDir()), nil); !errors.Is(err, ErrModified) {
		t.Fatalf("err = %v, want ErrModified", err)
	}
	untouched(t, lib)
}

func TestTreeHashSkipsUserDirectoriesOnlyAtRoot(t *testing.T) {
	root := t.TempDir()
	writeTree(t, root, map[string]string{"a.py": ""})
	before := mustHash(t, root)
	writeTree(t, root, map[string]string{".agents/x.md": "", "venv/y": "", "__pycache__/z.pyc": ""})
	if mustHash(t, root) != before {
		t.Fatal("root-level user directories changed the hash")
	}
	for _, rel := range []string{"sub/.agents/x.md", "sub/venv/y", "sub/.venv/y"} {
		other := t.TempDir()
		writeTree(t, other, map[string]string{"a.py": ""})
		writeTree(t, other, map[string]string{rel: ""})
		if mustHash(t, other) == before {
			t.Errorf("nested %s was not hashed", rel)
		}
	}
	writeTree(t, root, map[string]string{"sub/__pycache__/z.pyc": "", "sub/q.pyc": ""})
	if mustHash(t, root) != before {
		t.Fatal("nested bytecode changed the hash")
	}
}

func TestTreeHashSeparatesLinkFromFile(t *testing.T) {
	withLink, withFile := t.TempDir(), t.TempDir()
	if err := os.Symlink("x", filepath.Join(withLink, "l")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	writeTree(t, withFile, map[string]string{"l": "link:x"})
	writeTree(t, withLink, map[string]string{"l2": ""})
	writeTree(t, withFile, map[string]string{"l2": ""})
	if mustHash(t, withLink) == mustHash(t, withFile) {
		t.Fatal("a link and a file starting with link: hash the same")
	}
}

func TestRemoveAllClearsReadOnlyFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "tree")
	file := filepath.Join(dir, "sub", "locked.txt")
	writeTree(t, dir, map[string]string{"sub/locked.txt": "x"})
	if err := os.Chmod(file, 0o444); err != nil {
		t.Fatal(err)
	}
	if err := removeAll(dir); err != nil {
		t.Fatal(err)
	}
	wantMissing(t, dir)
}

func TestCopyTreeKeepsCopiesDeletable(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	writeTree(t, src, map[string]string{"locked.txt": "x"})
	if err := os.Chmod(filepath.Join(src, "locked.txt"), 0o444); err != nil {
		t.Fatal(err)
	}
	if err := copyTree(src, dst); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dst, "locked.txt")); err != nil {
		t.Fatalf("copied file is read-only: %v", err)
	}
}

func TestCopyTreeSkipsLinksItCannotCreate(t *testing.T) {
	src, dst := t.TempDir(), filepath.Join(t.TempDir(), "copy")
	writeTree(t, src, map[string]string{"a.py": "a", "z.py": "z"})
	if err := os.Symlink("a.py", filepath.Join(src, "m.py")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	real := symlink
	t.Cleanup(func() { symlink = real })
	symlink = func(string, string) error { return errors.New("a required privilege is not held") }
	if err := copyTree(src, dst); err != nil {
		t.Fatalf("copy aborted: %v", err)
	}
	if readFile(t, filepath.Join(dst, "z.py")) != "z" {
		t.Fatal("files after the link were not copied")
	}
	wantMissing(t, filepath.Join(dst, "m.py"))
}
