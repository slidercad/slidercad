package setup

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"
)

func TestSyncCLIFilesWritesTreesAndRemovesStaleFiles(t *testing.T) {
	dst := filepath.Join(t.TempDir(), "cli")
	cli := fstest.MapFS{
		"slidercad_cli/__main__.py":             {Data: []byte("main")},
		"slidercad_cli/__pycache__/x.cpython.c": {Data: []byte("bytecode")},
	}
	sdk := fstest.MapFS{"slidercad/__init__.py": {Data: []byte("sdk")}}

	stale := []string{
		filepath.Join(dst, "slidercad_cli", "dropped.py"),
		filepath.Join(dst, "old_package", "__init__.py"),
		filepath.Join(dst, "stray.txt"),
	}
	for _, p := range stale {
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("stale"), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if err := SyncCLIFiles(dst, cli, sdk); err != nil {
		t.Fatal(err)
	}

	for rel, want := range map[string]string{
		filepath.Join("slidercad_cli", "__main__.py"): "main",
		filepath.Join("slidercad", "__init__.py"):     "sdk",
	} {
		got, err := os.ReadFile(filepath.Join(dst, rel))
		if err != nil || string(got) != want {
			t.Fatalf("%s = %q, %v; want %q", rel, got, err, want)
		}
	}
	for _, p := range append(stale, filepath.Join(dst, "slidercad_cli", "__pycache__"), filepath.Join(dst, "old_package")) {
		if _, err := os.Stat(p); !os.IsNotExist(err) {
			t.Fatalf("%s still exists after sync", p)
		}
	}
}

func TestSyncCLIFilesLeavesUnchangedFilesAlone(t *testing.T) {
	dst := t.TempDir()
	tree := fstest.MapFS{"slidercad_cli/__main__.py": {Data: []byte("main")}}
	if err := SyncCLIFiles(dst, tree); err != nil {
		t.Fatal(err)
	}
	p := filepath.Join(dst, "slidercad_cli", "__main__.py")
	old := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(p, old, old); err != nil {
		t.Fatal(err)
	}
	if err := SyncCLIFiles(dst, tree); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if !info.ModTime().Equal(old) {
		t.Fatalf("unchanged file was rewritten: mtime %v, want %v", info.ModTime(), old)
	}
}
