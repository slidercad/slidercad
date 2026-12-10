package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/libraries"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/worker"
)

func workerRequirement(id, source string) worker.MissingRequirement {
	return worker.MissingRequirement{Alias: id, ID: id, Source: source}
}

var (
	libV1 = strings.Repeat("1", 40)
	libV2 = strings.Repeat("2", 40)
)

// fakeLibraryGitHub serves one repository's head commit and an archive per commit.
type fakeLibraryGitHub struct {
	offlineGitHub
	mu   sync.Mutex
	head string
}

func (g *fakeLibraryGitHub) LatestCommit(_ context.Context, owner, repo, _ string) (remote.Commit, string, bool, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if owner != "slidercad" || repo != "models" {
		return remote.Commit{}, "", false, remote.ErrNotFound
	}
	return remote.Commit{SHA: g.head}, "", false, nil
}

func (g *fakeLibraryGitHub) setHead(sha string) {
	g.mu.Lock()
	g.head = sha
	g.mu.Unlock()
}

var libraryVersions = map[string]map[string]string{
	libV1: {"library.json": `{"id":"slidercad_models","source":"github.com/slidercad/models"}`, "box/box.py": "v = 1\n"},
	libV2: {"library.json": `{"id":"slidercad_models","source":"github.com/slidercad/models"}`, "box/box.py": "v = 2\n"},
}

func libraryArchiveServer(t *testing.T) libraries.ArchiveURLFunc {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sha := strings.TrimSuffix(filepath.Base(r.URL.Path), ".zip")
		files, ok := libraryVersions[sha]
		if !ok {
			http.NotFound(w, r)
			return
		}
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for name, content := range files {
			f, _ := zw.Create("models-" + sha + "/" + name)
			_, _ = f.Write([]byte(content))
		}
		_ = zw.Close()
		_, _ = w.Write(buf.Bytes())
	}))
	t.Cleanup(srv.Close)
	return func(_, _, ref string) string { return srv.URL + "/" + ref + ".zip" }
}

// newLibraryTestServer configures one read-only library installed at v1.
func newLibraryTestServer(t *testing.T, dialogs DesktopDialogs, tracked bool) (*Server, *fakeLibraryGitHub, string) {
	t.Helper()
	srv := newTestServer(t, dialogs)
	gh := &fakeLibraryGitHub{head: libV1}
	srv.github = gh
	srv.archiveURL = libraryArchiveServer(t)
	root := filepath.Join(t.TempDir(), "slidercad-models")
	origin, err := libraries.Fetch(context.Background(), libraries.FetchOptions{
		Owner: "slidercad", Repo: "models", Commit: libV1, TargetDir: root, ArchiveURL: srv.archiveURL,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !tracked {
		origin = config.LibraryOrigin{}
	}
	if _, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "models", Name: "SliderCAD Models", Path: root, ReadOnly: true, Origin: origin}}
		c.OnboardingCompleted = true
	}); err != nil {
		t.Fatal(err)
	}
	return srv, gh, root
}

func libraryStatusOf(t *testing.T, srv *Server, query string) libraryStatus {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodGet, "/api/libraries/status"+query, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status: %d %s", rec.Code, rec.Body.String())
	}
	var resp librariesStatusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil || len(resp.Libraries) != 1 {
		t.Fatalf("status body %s: %v", rec.Body.String(), err)
	}
	return resp.Libraries[0]
}

func postLibraryChange(t *testing.T, srv *Server, path string, body map[string]any, want int) map[string]any {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodPost, path, bytes.NewReader(raw)))
	if rec.Code != want {
		t.Fatalf("POST %s: %d, want %d: %s", path, rec.Code, want, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return out
}

func TestLibraryStatusAndUpdate(t *testing.T) {
	srv, gh, root := newLibraryTestServer(t, &stubDialogs{}, true)

	st := libraryStatusOf(t, srv, "?check_remote=1")
	if !st.Updatable || st.UpdateAvailable || st.LocallyModified || st.Source != "github.com/slidercad/models" || st.RepoURL != "https://github.com/slidercad/models" {
		t.Fatalf("installed status = %+v", st)
	}

	gh.setHead(libV2)
	st = libraryStatusOf(t, srv, "?check_remote=1")
	wantCompare := "https://github.com/slidercad/models/compare/" + libV1 + "..." + libV2
	if !st.UpdateAvailable || st.LatestCommit != libV2 || st.CompareURL != wantCompare {
		t.Fatalf("status with update = %+v", st)
	}

	// Local edits block the update until the user asks for a backup.
	if err := os.WriteFile(filepath.Join(root, "box", "box.py"), []byte("my edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if st := libraryStatusOf(t, srv, ""); !st.LocallyModified {
		t.Fatalf("edit not detected: %+v", st)
	}
	out := postLibraryChange(t, srv, "/api/libraries/models/update", map[string]any{"commit": libV2}, http.StatusConflict)
	if out["code"] != "library_modified" {
		t.Fatalf("update with edits: %v", out)
	}
	postLibraryChange(t, srv, "/api/libraries/models/update", map[string]any{"commit": "main"}, http.StatusBadRequest)

	postLibraryChange(t, srv, "/api/libraries/models/update", map[string]any{"commit": libV2, "backup_modified": true, "discard_modified": true}, http.StatusBadRequest)
	out = postLibraryChange(t, srv, "/api/libraries/models/update", map[string]any{"commit": libV2, "backup_modified": true}, http.StatusOK)
	backup, _ := out["backup_path"].(string)
	cfgDir, _ := config.ConfigDir()
	if !strings.HasPrefix(backup, filepath.Join(cfgDir, libraryBackupDirName)) {
		t.Fatalf("backup_path = %q", backup)
	}
	if data, _ := os.ReadFile(filepath.Join(backup, "box", "box.py")); string(data) != "my edit\n" {
		t.Fatalf("backup content = %q", data)
	}
	if data, _ := os.ReadFile(filepath.Join(root, "box", "box.py")); string(data) != "v = 2\n" {
		t.Fatalf("library content = %q", data)
	}
	lib := srv.cfgStore.Get().Libraries[0]
	if lib.Origin.Commit != libV2 {
		t.Fatalf("origin not recorded: %+v", lib.Origin)
	}
	if st := libraryStatusOf(t, srv, ""); st.UpdateAvailable || st.LocallyModified {
		t.Fatalf("status after update = %+v", st)
	}
}

func TestLibraryAdopt(t *testing.T) {
	srv, _, root := newLibraryTestServer(t, &stubDialogs{}, false)

	st := libraryStatusOf(t, srv, "?check_remote=1")
	if !st.Adoptable || st.Updatable || st.Origin != nil || st.LatestCommit != libV1 {
		t.Fatalf("untracked status = %+v", st)
	}

	// A different commit than the folder holds: nothing is recorded.
	out := postLibraryChange(t, srv, "/api/libraries/models/adopt", map[string]any{"commit": libV2}, http.StatusConflict)
	if out["code"] != "library_modified" || srv.cfgStore.Get().Libraries[0].Origin.Commit != "" {
		t.Fatalf("mismatched adopt: %v", out)
	}

	postLibraryChange(t, srv, "/api/libraries/models/adopt", map[string]any{"commit": libV1}, http.StatusOK)
	origin := srv.cfgStore.Get().Libraries[0].Origin
	hash, _ := libraries.TreeHash(root)
	if origin.Commit != libV1 || origin.Source != "github.com/slidercad/models" || origin.TreeHash != hash {
		t.Fatalf("adopted origin = %+v", origin)
	}
	if st := libraryStatusOf(t, srv, ""); !st.Updatable || st.Adoptable {
		t.Fatalf("status after adopt = %+v", st)
	}
}

func TestLibraryChangesAreDesktopOnly(t *testing.T) {
	srv, _, _ := newLibraryTestServer(t, nil, true)
	for _, path := range []string{"/api/libraries/models/update", "/api/libraries/models/adopt"} {
		if out := postLibraryChange(t, srv, path, map[string]any{"commit": libV2}, http.StatusBadRequest); out["code"] != "desktop_unavailable" {
			t.Fatalf("%s in server mode: %v", path, out)
		}
	}
}

func TestOpenURLAllowsConfiguredLibraryPages(t *testing.T) {
	srv, _, _ := newLibraryTestServer(t, &stubDialogs{}, true)
	libs := srv.cfgStore.Get().Libraries
	for _, ok := range []string{
		"https://github.com/slidercad/models",
		"https://github.com/slidercad/models/compare/" + libV1 + "..." + libV2,
	} {
		if _, err := allowedExternalURL(ok, libs); err != nil {
			t.Errorf("rejected %s", ok)
		}
	}
	for _, bad := range []string{
		"https://github.com/someone/else",
		"https://github.com/slidercad/models/issues",
		"https://github.com/slidercad/models/compare/main...dev",
		"https://github.com/slidercad/models/compare/" + libV1 + "..." + libV2 + "/extra",
	} {
		if _, err := allowedExternalURL(bad, libs); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
}

func TestFindExistingLibrary(t *testing.T) {
	setIsolatedTestEnv(t)
	base := config.DefaultWorkspaceDir()
	write := func(dir, manifest string) string {
		p := filepath.Join(base, dir)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(p, "library.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	models := write("slidercad-models", `{"id":"slidercad_models","source":"https://github.com/SliderCAD/models.git"}`)
	helpers := write("helpers", `{"id":"Helpers"}`)

	if got := findExistingLibrary(workerRequirement("", "github.com/slidercad/models"), nil); got != models {
		t.Fatalf("by source: %q", got)
	}
	if got := findExistingLibrary(workerRequirement("helpers", ""), nil); got != helpers {
		t.Fatalf("by id: %q", got)
	}
	configured := []config.Library{{ID: "m", Path: models}}
	if got := findExistingLibrary(workerRequirement("", "github.com/slidercad/models"), configured); got != "" {
		t.Fatalf("an already configured folder is not offered: %q", got)
	}
	if got := findExistingLibrary(workerRequirement("other", "github.com/x/other"), nil); got != "" {
		t.Fatalf("unrelated: %q", got)
	}
}

func TestLibraryStatusDescribesGitCheckouts(t *testing.T) {
	srv, _, root := newLibraryTestServer(t, &stubDialogs{}, true)
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"HEAD": "ref: refs/heads/main\n", "config": "[remote \"origin\"]\n\turl = https://github.com/slidercad/models.git\n"} {
		if err := os.WriteFile(filepath.Join(root, ".git", name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	st := libraryStatusOf(t, srv, "")
	if !st.IsGitRepo || st.Updatable || st.GitRemote != "github.com/slidercad/models" || st.GitBranch != "main" {
		t.Fatalf("status = %+v", st)
	}
}
