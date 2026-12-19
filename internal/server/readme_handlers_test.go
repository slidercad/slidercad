package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
)

// newReadmeTestServer configures one library, "lib", with a README at its root and in bin/.
func newReadmeTestServer(t *testing.T) (*Server, string) {
	t.Helper()
	srv := newTestServer(t, &stubDialogs{})
	root := filepath.Join(t.TempDir(), "lib")
	writeTestFile(t, filepath.Join(root, "README.md"), "# Library\n\n[Bin](bin/)")
	writeTestFile(t, filepath.Join(root, "bin", "README.md"), "# Bin\n\n![photo](photo.png) <b>raw</b>\n\n## Parameters\n\n### Wall")
	writeTestFile(t, filepath.Join(root, "bin", "photo.png"), "\x89PNG")
	writeTestFile(t, filepath.Join(root, "bin", "bin.py"), "")
	writeTestFile(t, filepath.Join(root, "notes.txt"), "secret")
	if _, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: root}}
	}); err != nil {
		t.Fatal(err)
	}
	return srv, root
}

func getRaw(t *testing.T, srv *Server, target string) *httptest.ResponseRecorder {
	t.Helper()
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodGet, target, nil))
	return rec
}

func TestLibraryReadmeRendersSafeHTML(t *testing.T) {
	srv, _ := newReadmeTestServer(t)

	out := doUpdatesRequest(t, srv, http.MethodGet, "/api/libraries/lib/readme", "", http.StatusOK)
	if html, _ := out["html"].(string); !strings.Contains(html, `href="library:bin"`) {
		t.Fatalf("library README: %v", out)
	}

	out = doUpdatesRequest(t, srv, http.MethodGet, "/api/libraries/lib/readme?dir=bin", "", http.StatusOK)
	html, _ := out["html"].(string)
	if !strings.Contains(html, `src="/api/libraries/lib/image?path=bin%2Fphoto.png"`) || strings.Contains(html, "<b>") {
		t.Fatalf("model README: %s", html)
	}
	if headings, _ := json.Marshal(out["parameters"]); string(headings) != `[{"id":"readme-wall","text":"Wall"}]` {
		t.Fatalf("model README parameters: %s", headings)
	}

	for _, target := range []string{
		"/api/libraries/lib/readme?dir=..",
		"/api/libraries/lib/readme?dir=missing",
		"/api/libraries/nope/readme",
	} {
		if rec := getRaw(t, srv, target); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", target, rec.Code)
		}
	}
}

func TestLibraryImageServesOnlyImagesInsideTheLibrary(t *testing.T) {
	srv, root := newReadmeTestServer(t)
	outside := filepath.Join(t.TempDir(), "outside.png")
	writeTestFile(t, outside, "\x89PNG")
	if err := os.Symlink(outside, filepath.Join(root, "bin", "link.png")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}

	rec := getRaw(t, srv, "/api/libraries/lib/image?path=bin/photo.png")
	if rec.Code != http.StatusOK || rec.Header().Get("Content-Type") != "image/png" {
		t.Fatalf("photo: %d %v", rec.Code, rec.Header())
	}
	if csp := rec.Header().Get("Content-Security-Policy"); !strings.Contains(csp, "sandbox") {
		t.Fatalf("CSP = %q", csp)
	}
	for _, rel := range []string{"notes.txt", "bin/bin.py", "../outside.png", "bin/link.png", "/etc/passwd.png", `bin\photo.png`} {
		if rec := getRaw(t, srv, "/api/libraries/lib/image?path="+rel); rec.Code != http.StatusNotFound {
			t.Errorf("%s: status %d", rel, rec.Code)
		}
	}
}

func TestModelReadmeDir(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "bin", "README.md"), "x")
	writeTestFile(t, filepath.Join(root, "parts", "README.md"), "x")
	writeTestFile(t, filepath.Join(root, "README.md"), "x")
	cases := map[string]string{
		"bin/bin.py":     "bin", // its own folder
		"parts/clip.py":  "",    // a README for the whole folder, not this model
		"top.py":         "",    // the library's README
		"empty/empty.py": "",    // no README
	}
	for rel, want := range cases {
		m := worker.ModelInfo{RelPath: rel, Dir: filepath.Join(root, filepath.Dir(rel))}
		if got := modelReadmeDir(m); got != want {
			t.Errorf("modelReadmeDir(%s) = %q, want %q", rel, got, want)
		}
	}
	libs := []config.Library{{ID: "a", Path: root}, {ID: "b", Path: filepath.Join(root, "empty")}}
	if got := librariesWithReadme(libs); len(got) != 1 || got[0] != "a" {
		t.Errorf("librariesWithReadme = %v", got)
	}
}
