package fsutil

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestRollbackRestoresOriginalsAndRemovesNewFiles(t *testing.T) {
	dir := t.TempDir()
	original, newFile := filepath.Join(dir, "first"), filepath.Join(dir, "second")
	if err := os.WriteFile(original, []byte("original"), 0o600); err != nil {
		t.Fatal(err)
	}
	var undo Rollback
	for _, path := range []string{original, newFile} {
		if err := undo.Capture(path); err != nil {
			t.Fatal(err)
		}
		if err := WriteFileAtomic(path, []byte("changed"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	failure := errors.New("write failed")
	result := failure
	undo.Finish(&result)
	if result != failure {
		t.Fatalf("rollback failed: %v", result)
	}
	if _, err := os.Stat(newFile); !os.IsNotExist(err) {
		t.Fatalf("new file remains: %v", err)
	}
	if data, err := os.ReadFile(original); err != nil || string(data) != "original" {
		t.Fatalf("original: %q %v", data, err)
	}
}
