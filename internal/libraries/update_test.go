package libraries

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
)

var (
	shaV1 = strings.Repeat("1", 40)
	shaV2 = strings.Repeat("2", 40)
)

// upstream serves a fake GitHub archive per commit.
func upstream(t *testing.T, versions map[string]map[string]string) ArchiveURLFunc {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sha := strings.TrimSuffix(filepath.Base(r.URL.Path), ".zip")
		files, ok := versions[sha]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(zipOf(t, "repo-"+sha+"/", files))
	}))
	t.Cleanup(srv.Close)
	return func(owner, repo, ref string) string { return srv.URL + "/" + ref + ".zip" }
}

var testVersions = map[string]map[string]string{
	shaV1: {"library.json": `{"id":"m"}`, "box/box.py": "v = 1\n", "old_only.py": "gone in v2\n"},
	shaV2: {"library.json": `{"id":"m"}`, "box/box.py": "v = 2\n", "new_only.py": "added\n"},
}

// installed downloads v1 into a fresh folder, as an install would.
func installed(t *testing.T, archive ArchiveURLFunc) config.Library {
	t.Helper()
	root := filepath.Join(t.TempDir(), "models")
	origin, err := Fetch(context.Background(), FetchOptions{Owner: "o", Repo: "r", Commit: shaV1, TargetDir: root, ArchiveURL: archive}, nil)
	if err != nil {
		t.Fatal(err)
	}
	return config.Library{ID: "models", Name: "Models", Path: root, ReadOnly: true, Origin: origin}
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantMissing(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatalf("%s should not exist (err=%v)", path, err)
	}
}

func noLeftovers(t *testing.T, parent string) {
	t.Helper()
	entries, _ := os.ReadDir(parent)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), stagingPrefix) || strings.HasPrefix(e.Name(), oldPrefix) {
			t.Fatalf("leftover %s in %s", e.Name(), parent)
		}
	}
}

func updateOpts(lib config.Library, archive ArchiveURLFunc, backupRoot string) UpdateOptions {
	return UpdateOptions{Library: lib, Owner: "o", Repo: "r", Commit: shaV2, BackupRoot: backupRoot, ArchiveURL: archive}
}

func TestUpdateReplacesFilesAndKeepsVenvAndDotDirectories(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	writeTree(t, lib.Path, map[string]string{
		".venv/pyvenv.cfg":          "home = x\n",
		".agents/skills/x/SKILL.md": "mine\n",
		"box/__pycache__/box.pyc":   "bytecode",
	})

	var calls []string
	opts := updateOpts(lib, archive, filepath.Join(t.TempDir(), "backups"))
	opts.BeforeSwap = func() { calls = append(calls, "before") }
	opts.AfterSwap = func() { calls = append(calls, "after") }
	var persisted config.LibraryOrigin
	opts.Persist = func(o config.LibraryOrigin) error {
		calls = append(calls, "persist")
		persisted = o
		return nil
	}
	res, err := Update(context.Background(), opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(calls, ",") != "before,persist,after" {
		t.Fatalf("calls = %v", calls)
	}
	if res.Origin.Commit != shaV2 || persisted != res.Origin || res.Origin.TreeHash != mustHash(t, lib.Path) || res.BackupPath != "" {
		t.Fatalf("result = %+v", res)
	}
	if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "v = 2\n" || readFile(t, filepath.Join(lib.Path, "new_only.py")) != "added\n" {
		t.Fatal("new version not installed")
	}
	wantMissing(t, filepath.Join(lib.Path, "old_only.py"))
	if readFile(t, filepath.Join(lib.Path, ".venv", "pyvenv.cfg")) != "home = x\n" || readFile(t, filepath.Join(lib.Path, ".agents", "skills", "x", "SKILL.md")) != "mine\n" {
		t.Fatal("venv or dot-directory not carried across")
	}
	noLeftovers(t, filepath.Dir(lib.Path))
}

func TestUpdateRefusals(t *testing.T) {
	archive := upstream(t, testVersions)
	ctx := context.Background()

	t.Run("git checkout", func(t *testing.T) {
		lib := installed(t, archive)
		writeTree(t, lib.Path, map[string]string{".git/HEAD": "ref"})
		if _, err := Update(ctx, updateOpts(lib, archive, t.TempDir()), nil); !errors.Is(err, ErrGitRepo) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("writable without force", func(t *testing.T) {
		lib := installed(t, archive)
		lib.ReadOnly = false
		if _, err := Update(ctx, updateOpts(lib, archive, t.TempDir()), nil); !errors.Is(err, ErrWritable) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("local edits without backup", func(t *testing.T) {
		lib := installed(t, archive)
		writeTree(t, lib.Path, map[string]string{"box/box.py": "my edit\n"})
		if _, err := Update(ctx, updateOpts(lib, archive, t.TempDir()), nil); !errors.Is(err, ErrModified) {
			t.Fatalf("err = %v", err)
		}
		if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "my edit\n" {
			t.Fatal("refused update changed files")
		}
	})
	t.Run("no recorded hash counts as modified", func(t *testing.T) {
		lib := installed(t, archive)
		lib.Origin = config.LibraryOrigin{}
		if _, err := Update(ctx, updateOpts(lib, archive, t.TempDir()), nil); !errors.Is(err, ErrModified) {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("not a full commit", func(t *testing.T) {
		lib := installed(t, archive)
		opts := updateOpts(lib, archive, t.TempDir())
		opts.Commit = "main"
		if _, err := Update(ctx, opts, nil); err == nil {
			t.Fatal("updated to a branch name")
		}
	})
}

func TestUpdateBacksUpLocalEditsWhenAsked(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	writeTree(t, lib.Path, map[string]string{"box/box.py": "my edit\n"})
	backups := filepath.Join(t.TempDir(), "library-backups")
	opts := updateOpts(lib, archive, backups)
	opts.BackupModified = true
	res, err := Update(context.Background(), opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(res.BackupPath, backups) || readFile(t, filepath.Join(res.BackupPath, "box", "box.py")) != "my edit\n" {
		t.Fatalf("backup = %q", res.BackupPath)
	}
	if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "v = 2\n" {
		t.Fatal("update not applied")
	}
	noLeftovers(t, filepath.Dir(lib.Path))
}

func TestUpdateKeepsUsersDotDirectoryWhenUpstreamShipsOne(t *testing.T) {
	versions := map[string]map[string]string{
		shaV1: testVersions[shaV1],
		shaV2: {"library.json": `{"id":"m"}`, ".agents/skills/upstream/SKILL.md": "upstream\n"},
	}
	archive := upstream(t, versions)
	lib := installed(t, archive)
	writeTree(t, lib.Path, map[string]string{".agents/skills/mine/SKILL.md": "mine\n"})
	res, err := Update(context.Background(), updateOpts(lib, archive, filepath.Join(t.TempDir(), "b")), nil)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(lib.Path, ".agents", "skills", "upstream", "SKILL.md")) != "upstream\n" {
		t.Fatal("upstream's dot-directory should win")
	}
	if res.BackupPath == "" || readFile(t, filepath.Join(res.BackupPath, ".agents", "skills", "mine", "SKILL.md")) != "mine\n" {
		t.Fatalf("user's dot-directory lost, backup = %q", res.BackupPath)
	}
}

func TestUpdateRollsBack(t *testing.T) {
	archive := upstream(t, testVersions)
	check := func(t *testing.T, lib config.Library) {
		t.Helper()
		if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "v = 1\n" || readFile(t, filepath.Join(lib.Path, ".venv", "pyvenv.cfg")) != "cfg" {
			t.Fatal("previous version not restored")
		}
		noLeftovers(t, filepath.Dir(lib.Path))
	}

	t.Run("config write fails", func(t *testing.T) {
		lib := installed(t, archive)
		writeTree(t, lib.Path, map[string]string{".venv/pyvenv.cfg": "cfg"})
		opts := updateOpts(lib, archive, t.TempDir())
		opts.Persist = func(config.LibraryOrigin) error { return errors.New("disk full") }
		if _, err := Update(context.Background(), opts, nil); err == nil || !strings.Contains(err.Error(), "disk full") {
			t.Fatalf("err = %v", err)
		}
		check(t, lib)
	})

	t.Run("new version cannot be moved in", func(t *testing.T) {
		lib := installed(t, archive)
		writeTree(t, lib.Path, map[string]string{".venv/pyvenv.cfg": "cfg"})
		real := rename
		t.Cleanup(func() { rename = real })
		rename = func(src, dst string) error {
			if strings.HasPrefix(filepath.Base(src), stagingPrefix) {
				return errors.New("simulated failure")
			}
			return real(src, dst)
		}
		if _, err := Update(context.Background(), updateOpts(lib, archive, t.TempDir()), nil); err == nil {
			t.Fatal("expected failure")
		}
		check(t, lib)
	})
}

func TestUpdateBacksUpAcrossVolumes(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	writeTree(t, lib.Path, map[string]string{"box/box.py": "my edit\n"})
	backups := filepath.Join(t.TempDir(), "backups")
	real := rename
	t.Cleanup(func() { rename = real })
	rename = func(src, dst string) error {
		if strings.HasPrefix(dst, backups) {
			return errors.New("invalid cross-device link")
		}
		return real(src, dst)
	}
	opts := updateOpts(lib, archive, backups)
	opts.BackupModified = true
	res, err := Update(context.Background(), opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if readFile(t, filepath.Join(res.BackupPath, "box", "box.py")) != "my edit\n" {
		t.Fatal("copy fallback did not back up")
	}
	noLeftovers(t, filepath.Dir(lib.Path))
}

func TestUpdateReportsFolderInUseOnWindows(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses to rename a folder another process is using")
	}
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	// A terminal or agent whose working directory is inside the library.
	cmd := exec.Command("ping", "-n", "30", "127.0.0.1")
	cmd.Dir = filepath.Join(lib.Path, "box")
	if err := cmd.Start(); err != nil {
		t.Skipf("cannot start a holder process: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	time.Sleep(200 * time.Millisecond)

	_, err := Update(context.Background(), updateOpts(lib, archive, t.TempDir()), nil)
	if !errors.Is(err, ErrInUse) {
		t.Fatalf("err = %v, want ErrInUse", err)
	}
	if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "v = 1\n" {
		t.Fatal("folder changed")
	}
	noLeftovers(t, filepath.Dir(lib.Path))
}

func TestSweepLeftovers(t *testing.T) {
	parent, backups := t.TempDir(), filepath.Join(t.TempDir(), "backups")
	writeTree(t, parent, map[string]string{
		stagingPrefix + "models-abc/box.py": "half",
		oldPrefix + "models-def/box.py":     "my edit",
		"models/box.py":                     "current",
	})
	SweepLeftovers([]string{parent, parent}, backups)
	noLeftovers(t, parent)
	if readFile(t, filepath.Join(backups, "models-def", "box.py")) != "my edit" || readFile(t, filepath.Join(parent, "models", "box.py")) != "current" {
		t.Fatal("sweep lost or moved the wrong files")
	}
}

func TestAdopt(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	recorded := lib.Origin
	writeTree(t, lib.Path, map[string]string{".venv/pyvenv.cfg": "x"})

	origin, modified, err := Adopt(context.Background(), AdoptOptions{Root: lib.Path, Owner: "o", Repo: "r", Commit: shaV1, ArchiveURL: archive}, nil)
	if err != nil || modified || origin != recorded {
		t.Fatalf("unmodified: origin=%+v modified=%v err=%v", origin, modified, err)
	}
	_, modified, err = Adopt(context.Background(), AdoptOptions{Root: lib.Path, Owner: "o", Repo: "r", Commit: shaV2, ArchiveURL: archive}, nil)
	if err != nil || !modified {
		t.Fatalf("different commit: modified=%v err=%v", modified, err)
	}
	writeTree(t, lib.Path, map[string]string{".git/HEAD": "ref"})
	if _, _, err := Adopt(context.Background(), AdoptOptions{Root: lib.Path, Owner: "o", Repo: "r", Commit: shaV1, ArchiveURL: archive}, nil); !errors.Is(err, ErrGitRepo) {
		t.Fatalf("git checkout: %v", err)
	}
}

func TestUpdateDiscardsLocalEditsWhenAsked(t *testing.T) {
	archive := upstream(t, testVersions)
	lib := installed(t, archive)
	writeTree(t, lib.Path, map[string]string{"box/box.py": "my edit\n", "mine.py": "added\n"})
	if err := os.Remove(filepath.Join(lib.Path, "old_only.py")); err != nil {
		t.Fatal(err)
	}
	backups := filepath.Join(t.TempDir(), "library-backups")
	opts := updateOpts(lib, archive, backups)
	opts.Commit = shaV1 // restore the installed version
	opts.DiscardModified = true
	res, err := Update(context.Background(), opts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.BackupPath != "" {
		t.Fatalf("discard kept a backup at %s", res.BackupPath)
	}
	if readFile(t, filepath.Join(lib.Path, "box", "box.py")) != "v = 1\n" || readFile(t, filepath.Join(lib.Path, "old_only.py")) != "gone in v2\n" {
		t.Fatal("installed version not restored")
	}
	wantMissing(t, filepath.Join(lib.Path, "mine.py"))
	wantMissing(t, backups)
	noLeftovers(t, filepath.Dir(lib.Path))
}
