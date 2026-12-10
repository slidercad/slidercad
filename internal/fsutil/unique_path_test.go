package fsutil

import (
	"os"
	"path/filepath"
	"testing"
)

func TestUniquePath(t *testing.T) {
	base := filepath.Join(t.TempDir(), "backup")
	if got := UniquePath(base); got != base {
		t.Fatalf("free path = %q, want %q", got, base)
	}
	if err := os.Mkdir(base, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := UniquePath(base), base+".1"; got != want {
		t.Fatalf("taken path = %q, want %q", got, want)
	}
	if err := os.Mkdir(base+".1", 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := UniquePath(base), base+".2"; got != want {
		t.Fatalf("twice taken path = %q, want %q", got, want)
	}
}
