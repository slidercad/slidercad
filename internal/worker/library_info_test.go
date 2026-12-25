package worker

import (
	"context"
	"net/http"
	"os"
	"testing"
)

func TestManagerRemembersLibraryInfoFromModelsResponses(t *testing.T) {
	reply := `{"ok":true,"models":[],"libraries":{"app":{"manifest_id":"app","source":"github.com/me/app","manifest_error":"","missing_requires":[{"alias":"dep","id":"dep","source":"github.com/me/dep"}]}}}`
	m := managerFor(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configure", "/models", "/reload":
			_, _ = w.Write([]byte(reply))
		default:
			http.NotFound(w, r)
		}
	})
	if _, ok := m.LibraryInfo("app"); ok {
		t.Fatal("info before any models response")
	}
	for name, call := range map[string]func() error{
		"configure": func() error { _, err := m.Configure(context.Background(), nil); return err },
		"models":    func() error { _, err := m.ListModels(context.Background()); return err },
		"reload":    func() error { return m.Reload(context.Background()) },
	} {
		m.libraryInfo = nil
		if err := call(); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		info, ok := m.LibraryInfo("app")
		if !ok || info.Source != "github.com/me/app" || len(info.MissingRequires) != 1 || info.MissingRequires[0].Alias != "dep" {
			t.Fatalf("%s: info = %+v ok=%v", name, info, ok)
		}
	}
}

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
