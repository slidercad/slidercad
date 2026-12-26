//go:build windows && !server

package desktop

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// This puts a folder in the real Recycle Bin, so it runs only on CI's throwaway machines.
func TestRecycleBinTakesAFolder(t *testing.T) {
	if os.Getenv("CI") == "" {
		t.Skip("moves a folder to the Recycle Bin; runs in CI")
	}
	dir := filepath.Join(t.TempDir(), "folder to recycle")
	if err := os.MkdirAll(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "sub", "file.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() { done <- recycleBin{}.MoveToTrash(dir) }()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(time.Minute):
		// Where there is no Recycle Bin, Windows asks before deleting for good.
		t.Fatal("moving to the Recycle Bin did not return; Windows may be showing a warning")
	}
	if _, err := os.Lstat(dir); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("folder is still there: %v", err)
	}
}
