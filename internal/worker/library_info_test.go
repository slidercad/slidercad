package worker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestManagerRemembersLibraryInfoFromModelsResponses(t *testing.T) {
	reply := `{"ok":true,"models":[],"libraries":{"app":{"manifest_id":"app","source":"github.com/me/app","manifest_error":"","missing_requires":[{"alias":"dep","id":"dep","source":"github.com/me/dep"}]}}}`
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/configure", "/models", "/reload":
			_, _ = w.Write([]byte(reply))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	m := NewManager(nil)
	if _, ok := m.LibraryInfo("app"); ok {
		t.Fatal("info before any models response")
	}
	m.stateMu.Lock()
	m.baseURL = srv.URL
	m.stateMu.Unlock()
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
