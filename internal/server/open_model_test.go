package server

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/openmodel"
)

func setOpenModel(srv *Server, body string) int {
	return serve(srv, http.MethodPut, "/api/open-model", body).Code
}

func TestOpenModelIsPublishedUntilTheAppQuits(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	dir, err := config.OpenModelsDir()
	if err != nil {
		t.Fatal(err)
	}

	report := `{"model":"lib/box","preset":"base","params":{"width":4},` +
		`"error":{"stage":"build","message":"boom","traceback":"Traceback"},` +
		`"selection":[{"part":"Box","part_id":"/Box/Box","kind":"face","index":2,"geometry":"plane","center":[0,0,5],"normal":[0,0,1],"area":100}]}`
	if code := setOpenModel(srv, report); code != http.StatusNoContent {
		t.Fatalf("status = %d", code)
	}
	path := openmodel.Latest(dir)
	if path == "" {
		t.Fatal("the running app is not found")
	}
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), `"model":"lib/box"`) ||
		!strings.Contains(string(data), `"error":{"stage":"build","message":"boom"`) ||
		!strings.Contains(string(data), `"selection":[{"part":"Box","part_id":"/Box/Box","kind":"face","index":2`) {
		t.Fatalf("published %s (%v)", data, err)
	}

	srv.Shutdown()
	if got := openmodel.Latest(dir); got != "" {
		t.Fatalf("still published after quitting: %s", got)
	}
	if code := setOpenModel(srv, `{"model":"lib/box"}`); code != http.StatusNoContent || openmodel.Latest(dir) != "" {
		t.Fatalf("a late report brought it back (status %d)", code)
	}
}

func TestOpenModelIsDesktopOnly(t *testing.T) {
	srv := newTestServer(t, nil)
	if code := setOpenModel(srv, `{"model":"lib/box"}`); code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", code)
	}
	dir, err := config.OpenModelsDir()
	if err != nil {
		t.Fatal(err)
	}
	if got := openmodel.Latest(dir); got != "" {
		t.Fatalf("a server build published %s", got)
	}
}
