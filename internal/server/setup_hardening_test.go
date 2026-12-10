package server

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

func postDownloadProject(srv *Server, target string) *httptest.ResponseRecorder {
	body, _ := json.Marshal(map[string]any{"target_dir": target})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodPost, "/api/setup/download-project", bytes.NewReader(body)))
	return rec
}

func TestDownloadProjectRejectsUnsafeTargets(t *testing.T) {
	srv := newTestServer(t, nil)
	upstream := starterArchiveServer(t)
	srv.archiveURL = func(string, string, string) string { return upstream.URL }

	base := t.TempDir()
	if rec := postDownloadProject(srv, filepath.Join("relative", "models")); rec.Code != http.StatusBadRequest {
		t.Fatalf("relative target: status %d, body %s", rec.Code, rec.Body.String())
	}

	readOnly := filepath.Join(base, "readonly")
	if err := os.MkdirAll(readOnly, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "ro", Name: "RO", Path: readOnly, ReadOnly: true}}
	}); err != nil {
		t.Fatal(err)
	}
	if rec := postDownloadProject(srv, filepath.Join(readOnly, "inner")); rec.Code != http.StatusForbidden {
		t.Fatalf("read-only library target: status %d, body %s", rec.Code, rec.Body.String())
	}
	wantNotExist(t, filepath.Join(readOnly, "inner"))

	for kind, makeLink := range linkKinds {
		t.Run(kind, func(t *testing.T) {
			outside := filepath.Join(t.TempDir(), "outside")
			if err := os.MkdirAll(outside, 0o755); err != nil {
				t.Fatal(err)
			}
			link := filepath.Join(t.TempDir(), "linked")
			makeLink(t, outside, link)

			for _, target := range []string{link, filepath.Join(link, "models")} {
				if rec := postDownloadProject(srv, target); rec.Code != http.StatusConflict {
					t.Fatalf("target %s: status %d, body %s", target, rec.Code, rec.Body.String())
				}
			}
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatalf("outside folder was written to: %v, %v", entries, err)
			}
		})
	}
}

func TestDownloadProjectFailureLeavesNoPartialFolder(t *testing.T) {
	srv := newTestServer(t, nil)

	// The second entry escapes the folder, so extraction fails after the first was written.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, name := range []string{"models-x/ok.py", "models-x/../../evil.py"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x = 1\n"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(buf.Bytes()) }))
	t.Cleanup(upstream.Close)
	srv.archiveURL = func(string, string, string) string { return upstream.URL }

	base := t.TempDir()
	target := filepath.Join(base, "models")
	if rec := postDownloadProject(srv, target); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
	if entries, err := os.ReadDir(base); err != nil || len(entries) != 0 {
		t.Fatalf("failed download left %v behind (err %v)", entries, err)
	}
}

func TestDownloadProjectKeepsNonEmptyTargetUntouched(t *testing.T) {
	srv := newTestServer(t, nil)
	upstream := starterArchiveServer(t)
	srv.archiveURL = func(string, string, string) string { return upstream.URL }

	target := t.TempDir()
	mine := filepath.Join(target, "mine.txt")
	if err := os.WriteFile(mine, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	if rec := postDownloadProject(srv, target); rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "not empty") {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
	if data, err := os.ReadFile(mine); err != nil || string(data) != "keep" {
		t.Fatalf("existing file changed: %q, %v", data, err)
	}
}

func TestSetupCompleteKeepsPendingOriginsWhenSaveFails(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	dir := t.TempDir()
	origin := config.LibraryOrigin{Source: "github.com/slidercad/models", Commit: strings.Repeat("a", 40), TreeHash: "sha256:x"}
	srv.rememberPendingOrigin(dir, origin)

	// A folder where config.json belongs makes the atomic rename fail.
	cfgDir, err := config.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	cfgFile := filepath.Join(cfgDir, "config.json")
	if err := os.MkdirAll(cfgFile, 0o755); err != nil {
		t.Fatal(err)
	}

	body, _ := json.Marshal(map[string]any{"libraries": []map[string]any{{"name": "Models", "path": dir}}})
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodPost, "/api/setup/complete", bytes.NewReader(body)))
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected the save to fail, got %d %s", rec.Code, rec.Body.String())
	}
	if got := srv.pendingOrigin(dir); got != origin {
		t.Fatalf("pending origin lost after a failed save: %+v", got)
	}

	if err := os.Remove(cfgFile); err != nil {
		t.Fatal(err)
	}
	postLibraries(t, srv, "/api/setup/complete", []map[string]any{{"name": "Models", "path": dir}})
	if got := srv.cfgStore.Get().Libraries[0].Origin; got != origin {
		t.Fatalf("origin after retry = %+v, want %+v", got, origin)
	}
	if got := srv.pendingOrigin(dir); got != (config.LibraryOrigin{}) {
		t.Fatalf("pending origin survived a successful save: %+v", got)
	}
}
