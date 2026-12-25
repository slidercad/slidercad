package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/remote"
)

// commitGitHub answers LatestCommit with a fixed commit.
type commitGitHub struct {
	offlineGitHub
	sha string
}

func (g commitGitHub) LatestCommit(context.Context, string, string, string) (remote.Commit, string, bool, error) {
	if g.sha == "" {
		return remote.Commit{}, "", false, errors.New("offline (test)")
	}
	return remote.Commit{SHA: g.sha}, `"etag"`, false, nil
}

func postLibraries(t *testing.T, srv *Server, target string, libs []map[string]any) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"libraries": libs})
	if err != nil {
		t.Fatal(err)
	}
	mustServe(t, srv, http.MethodPost, target, body)
}

func TestSavingLibrariesNeverDropsOrForgesOrigin(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	dir := t.TempDir()
	recorded := config.LibraryOrigin{Source: "github.com/slidercad/models", Commit: strings.Repeat("a", 40), TreeHash: "sha256:x"}
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "models", Name: "Models", Path: dir, ReadOnly: true, Origin: recorded}}
	})
	forged := map[string]any{"source": "github.com/evil/repo", "commit": strings.Repeat("e", 40)}

	// Manage Libraries sends the list back without origin (or with a forged one).
	postLibraries(t, srv, "/api/config", []map[string]any{{"id": "models", "name": "Renamed", "path": dir, "read_only": true, "origin": forged}})
	if got := srv.cfgStore.Get().Libraries[0]; got.Origin != recorded || got.Name != "Renamed" {
		t.Fatalf("origin after save = %+v", got)
	}

	// The same folder re-added without its ID keeps its origin.
	postLibraries(t, srv, "/api/config", []map[string]any{{"name": "Models", "path": dir}})
	if got := srv.cfgStore.Get().Libraries[0].Origin; got != recorded {
		t.Fatalf("origin after re-add = %+v", got)
	}

	// A forged origin on a new library is ignored.
	other := t.TempDir()
	postLibraries(t, srv, "/api/config", []map[string]any{
		{"id": "models", "name": "Models", "path": dir},
		{"name": "Other", "path": other, "origin": forged},
	})
	for _, lib := range srv.cfgStore.Get().Libraries {
		if config.SamePath(lib.Path, other) && lib.Origin != (config.LibraryOrigin{}) {
			t.Fatalf("forged origin accepted: %+v", lib.Origin)
		}
	}
}

func starterArchiveServer(t *testing.T) *httptest.Server {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{"models-x/library.json": `{"id":"slidercad_models"}`, "models-x/box/box.py": "x = 1\n"} {
		w, _ := zw.Create(name)
		_, _ = w.Write([]byte(content))
	}
	_ = zw.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(buf.Bytes()) }))
	t.Cleanup(srv.Close)
	return srv
}

func TestOnboardingStarterDownloadRecordsOrigin(t *testing.T) {
	sha := strings.Repeat("b", 40)
	for _, tc := range []struct {
		name    string
		github  commitGitHub
		wantRef string
		tracked bool
	}{
		{"pinned to the latest commit", commitGitHub{sha: sha}, sha, true},
		{"github api unreachable", commitGitHub{}, "HEAD", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newTestServer(t, &stubDialogs{})
			srv.github = tc.github
			upstream := starterArchiveServer(t)
			var gotRef string
			srv.archiveURL = func(owner, repo, ref string) string {
				gotRef = ref
				return upstream.URL
			}

			target := filepath.Join(t.TempDir(), "slidercad-models")
			body := map[string]any{"target_dir": target}
			rec := serve(srv, http.MethodPost, "/api/setup/download-project", body)
			if rec.Code != http.StatusOK || gotRef != tc.wantRef {
				t.Fatalf("download: %d ref=%q %s", rec.Code, gotRef, rec.Body.String())
			}

			postLibraries(t, srv, "/api/setup/complete", []map[string]any{{"name": "SliderCAD Models", "path": target, "read_only": true}})
			origin := srv.cfgStore.Get().Libraries[0].Origin
			if !tc.tracked {
				if origin != (config.LibraryOrigin{}) {
					t.Fatalf("untracked download got origin %+v", origin)
				}
				return
			}
			hash, err := libraries.TreeHash(target)
			if err != nil {
				t.Fatal(err)
			}
			want := config.LibraryOrigin{Source: "github.com/slidercad/models", Commit: sha, TreeHash: hash}
			if origin != want {
				t.Fatalf("origin = %+v, want %+v", origin, want)
			}
		})
	}
}
