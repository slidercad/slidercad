package server

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

// newInstallTestServer has no libraries yet; GitHub serves slidercad/models at v1.
func newInstallTestServer(t *testing.T, dialogs DesktopDialogs) *Server {
	t.Helper()
	srv := newTestServer(t, dialogs)
	srv.github = &fakeLibraryGitHub{head: libV1}
	srv.archiveURL = libraryArchiveServer(t)
	return srv
}

func TestResolveSourceNamesTheLatestCommit(t *testing.T) {
	srv := newInstallTestServer(t, &stubDialogs{})

	rec := serve(srv, http.MethodGet, "/api/libraries/resolve-source?source=https://github.com/SliderCAD/models.git", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("resolve: %d %s", rec.Code, rec.Body.String())
	}
	var got resolvedSource
	decode(t, rec, &got)
	if got.Source != "github.com/slidercad/models" || got.Commit != libV1 {
		t.Fatalf("resolved = %+v", got)
	}

	for query, want := range map[string]int{
		"?source=gitlab.com/a/b":    http.StatusBadRequest,
		"?source=":                  http.StatusBadRequest,
		"?source=someone/elsewhere": http.StatusNotFound,
	} {
		rec := serve(srv, http.MethodGet, "/api/libraries/resolve-source"+query, nil)
		if rec.Code != want {
			t.Errorf("resolve %s: %d, want %d", query, rec.Code, want)
		}
	}
}

func TestInstallSourceDownloadsTheApprovedCommit(t *testing.T) {
	srv := newInstallTestServer(t, &stubDialogs{})

	serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"source": "slidercad/models", "commit": "main"}, http.StatusBadRequest)
	serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"source": "not a repo", "commit": libV1}, http.StatusBadRequest)

	out := serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"source": "slidercad/models", "commit": libV1}, http.StatusOK)
	if out["ok"] != true || out["config"] == nil || out["statuses"] == nil {
		t.Fatalf("install response: %v", out)
	}
	libs := srv.cfgStore.Get().Libraries
	if len(libs) != 1 {
		t.Fatalf("libraries = %+v", libs)
	}
	lib := libs[0]
	// The folder is SliderCAD's choice, in its workspace, named as the starter download is.
	wantPath := filepath.Join(config.DefaultWorkspaceDir(), "slidercad-models")
	if !config.SamePath(lib.Path, wantPath) || !lib.ReadOnly || lib.Name != starterLabel {
		t.Fatalf("installed library = %+v, want read-only at %s", lib, wantPath)
	}
	if lib.Origin.Commit != libV1 || lib.Origin.Source != "github.com/slidercad/models" || lib.Origin.TreeHash == "" {
		t.Fatalf("origin = %+v", lib.Origin)
	}
	if b, err := os.ReadFile(filepath.Join(wantPath, "box", "box.py")); err != nil || string(b) != "v = 1\n" {
		t.Fatalf("downloaded file: %q %v", b, err)
	}

	again := serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"source": "github.com/slidercad/models", "commit": libV2}, http.StatusConflict)
	if again["code"] != "library_exists" || len(srv.cfgStore.Get().Libraries) != 1 {
		t.Fatalf("second install: %v", again)
	}
}

func TestInstallSourceAddsAnExistingWorkspaceFolder(t *testing.T) {
	srv := newInstallTestServer(t, &stubDialogs{})
	base := config.DefaultWorkspaceDir()
	write := func(dir, manifest string) string {
		p := filepath.Join(base, dir)
		mkdir(t, p)
		writeTestFile(t, filepath.Join(p, "library.json"), manifest)
		return p
	}
	models := write("slidercad-models", `{"id":"slidercad_models","source":"github.com/slidercad/models"}`)
	helpers := write("helpers", `{"id":"helpers"}`)
	outside := filepath.Join(t.TempDir(), "elsewhere")
	mkdir(t, outside)

	for _, body := range []map[string]any{
		{"source": "github.com/slidercad/models", "existing_path": outside},
		{"source": "github.com/slidercad/models", "existing_path": base},
		{"source": "github.com/slidercad/models", "existing_path": helpers},
		{"id": "other", "existing_path": helpers},
	} {
		serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", body, http.StatusBadRequest)
	}
	if n := len(srv.cfgStore.Get().Libraries); n != 0 {
		t.Fatalf("refused requests added %d libraries", n)
	}

	serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"source": "slidercad/models", "existing_path": models}, http.StatusOK)
	serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"id": "helpers", "existing_path": helpers}, http.StatusOK)
	libs := srv.cfgStore.Get().Libraries
	if len(libs) != 2 {
		t.Fatalf("libraries = %+v", libs)
	}
	for _, lib := range libs {
		// Added as found: read-only, and untracked until the user checks for updates.
		if !lib.ReadOnly || lib.Origin != (config.LibraryOrigin{}) {
			t.Fatalf("added library = %+v", lib)
		}
	}
	serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"id": "helpers", "existing_path": helpers}, http.StatusConflict)
}

func TestInstallSourceIsDesktopOnly(t *testing.T) {
	srv := newInstallTestServer(t, nil)
	out := serveJSON(t, srv, http.MethodPost, "/api/libraries/install-source", map[string]any{"source": "slidercad/models", "commit": libV1}, http.StatusBadRequest)
	if out["code"] != "desktop_unavailable" {
		t.Fatalf("install in server mode: %v", out)
	}
	rec := serve(srv, http.MethodGet, "/api/libraries/resolve-source?source=slidercad/models", nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("resolve in server mode: %d", rec.Code)
	}
}
