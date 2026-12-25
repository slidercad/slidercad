package setup

import (
	"os"
	"path/filepath"
	"testing"
	"testing/fstest"
	"time"

	"github.com/slidercad/slidercad/internal/config"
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
		writeTestFile(t, p, "stale")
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

// slidercad-cli runs as soon as its entry point is there, also while the app starts for the first time.
func TestSyncCLIFilesWritesTheEntryPointLast(t *testing.T) {
	dst := t.TempDir()
	cli := fstest.MapFS{config.CLIEntryPoint: {Data: []byte("main")}}
	// A folder where a file has to go, so that writing the worker fails.
	if err := os.MkdirAll(filepath.Join(dst, "slidercad_worker", "__init__.py", "in_the_way"), 0o755); err != nil {
		t.Fatal(err)
	}
	worker := fstest.MapFS{"slidercad_worker/__init__.py": {Data: []byte("worker")}}
	if err := SyncCLIFiles(dst, cli, worker); err == nil {
		t.Fatal("the worker was written")
	}
	if _, err := os.Stat(filepath.Join(dst, config.CLIEntryPoint)); !os.IsNotExist(err) {
		t.Error("the entry point was written before the worker")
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
