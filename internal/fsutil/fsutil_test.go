package fsutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
)

func isLink(t *testing.T, path string) bool {
	t.Helper()
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatalf("lstat %s: %v", path, err)
	}
	return IsLink(path, info)
}

func TestIsLinkRegularEntries(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{dir, file} {
		if isLink(t, p) {
			t.Fatalf("IsLink(%s) = true, want false", p)
		}
	}
}

func TestIsLinkSymlink(t *testing.T) {
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(t.TempDir(), link); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}
	if !isLink(t, link) {
		t.Fatalf("IsLink(symlink) = false, want true")
	}
}

func TestIsLinkJunction(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows-only")
	}
	base := t.TempDir()
	target := filepath.Join(base, "target")
	link := filepath.Join(base, "link")
	if err := os.Mkdir(target, 0o755); err != nil {
		t.Fatal(err)
	}
	// Creating a junction needs no elevation.
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, target).CombinedOutput(); err != nil {
		t.Skipf("junctions unavailable: %v: %s", err, out)
	}
	if !isLink(t, link) {
		t.Fatalf("IsLink(junction) = false, want true")
	}
	// A junction whose target is gone still redirects writes once recreated.
	if err := os.Remove(target); err != nil {
		t.Fatal(err)
	}
	if !isLink(t, link) {
		t.Fatalf("IsLink(dangling junction) = false, want true")
	}
}
