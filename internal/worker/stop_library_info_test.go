package worker

import (
	"os"
	"testing"
)

func TestStopForgetsLibraryInfo(t *testing.T) {
	m := NewManager(os.DirFS(t.TempDir()))
	m.rememberLibraryInfo(&ModelsResponse{OK: true, Libraries: map[string]LibraryInfo{"models": {ManifestID: "m"}}})
	if _, ok := m.LibraryInfo("models"); !ok {
		t.Fatal("library info was not remembered")
	}
	m.Stop()
	if _, ok := m.LibraryInfo("models"); ok {
		t.Fatal("stale library info survived a stop")
	}
}
