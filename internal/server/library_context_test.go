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

// postInitContext returns the status, and the error code of a refusal.
func postInitContext(t *testing.T, srv *Server, libraryIDs ...string) (int, string) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"library_ids": libraryIDs})
	if err != nil {
		t.Fatalf("marshal init-context body: %v", err)
	}
	rec := serve(srv, http.MethodPost, "/api/libraries/init-context", raw)
	var refusal struct {
		Code string `json:"code"`
	}
	if rec.Code != http.StatusNoContent {
		decode(t, rec, &refusal)
	}
	return rec.Code, refusal.Code
}

func TestLibraryInitContextWritesWithoutOverwriting(t *testing.T) {
	srv := newTestServer(t, nil)
	base := t.TempDir()
	bare := filepath.Join(base, "bare")
	custom := filepath.Join(base, "custom")
	for _, dir := range []string{bare, custom} {
		mkdir(t, dir)
	}
	writeTestFile(t, filepath.Join(custom, "AGENTS.md"), "# mine\n")
	addTestLibraries(t, srv, map[string]string{"bare": bare, "custom": custom})

	// The second pass finds both files in place.
	for range 2 {
		if code, refusal := postInitContext(t, srv, "bare", "custom"); code != http.StatusNoContent {
			t.Fatalf("init-context = %d %s", code, refusal)
		}
		wantFileContent(t, filepath.Join(bare, "AGENTS.md"), libraryAgentsMD)
		wantFileContent(t, filepath.Join(custom, "AGENTS.md"), "# mine\n")
	}
}

func TestLibraryInitContextRejectsBadRequestsBeforeWriting(t *testing.T) {
	srv := newTestServer(t, nil)
	base := t.TempDir()
	good := filepath.Join(base, "good")
	mkdir(t, good)
	filePath := filepath.Join(base, "a-file")
	writeTestFile(t, filePath, "x")
	missing := filepath.Join(base, "missing")
	addTestLibraries(t, srv, map[string]string{"good": good, "file": filePath, "missing": missing})

	cases := []struct {
		name     string
		ids      []string
		status   int
		wantCode string
	}{
		{"no ids", []string{}, http.StatusBadRequest, "invalid_request"},
		{"unknown id", []string{"good", "nope"}, http.StatusNotFound, "library_not_found"},
		{"filesystem path", []string{good}, http.StatusNotFound, "library_not_found"},
		{"missing folder", []string{"good", "missing"}, http.StatusBadRequest, "library_missing"},
		{"library is a file", []string{"good", "file"}, http.StatusConflict, "target_not_dir"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, refusal := postInitContext(t, srv, tc.ids...)
			if code != tc.status || refusal != tc.wantCode {
				t.Fatalf("got %d %q, want %d %q", code, refusal, tc.status, tc.wantCode)
			}
			wantNotExist(t, filepath.Join(good, "AGENTS.md"))
		})
	}
	wantNotExist(t, missing)

	srv.SetScaffoldAssets(nil)
	if code, refusal := postInitContext(t, srv, "good"); code != http.StatusNoContent {
		t.Fatalf("nil demoFS should succeed: got %d %s", code, refusal)
	}
}

func TestLibraryInitContextRejectsLinks(t *testing.T) {
	for kind, makeLink := range linkKinds {
		t.Run(kind, func(t *testing.T) {
			srv := newTestServer(t, nil)
			base := t.TempDir()
			good := filepath.Join(base, "good")
			outside := filepath.Join(base, "outside")
			linkedAgents := filepath.Join(base, "linked-agents")
			linkedRoot := filepath.Join(base, "linked-root")
			for _, dir := range []string{good, outside, linkedAgents} {
				mkdir(t, dir)
			}
			makeLink(t, outside, filepath.Join(linkedAgents, "AGENTS.md"))
			makeLink(t, outside, linkedRoot)
			addTestLibraries(t, srv, map[string]string{"good": good, "agents": linkedAgents, "root": linkedRoot})

			for _, id := range []string{"agents", "root"} {
				code, refusal := postInitContext(t, srv, "good", id)
				if code != http.StatusConflict || refusal != "symlink_not_allowed" {
					t.Fatalf("%s: got %d %q, want 409 symlink_not_allowed", id, code, refusal)
				}
			}
			wantNotExist(t, filepath.Join(good, "AGENTS.md"))
			if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
				t.Fatalf("expected outside directory to remain untouched, entries=%v err=%v", entries, err)
			}
		})
	}
}

func scaffoldTestDemo(t *testing.T, srv *Server, targetDir string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"mode": "demo", "target_dir": targetDir})
	if err != nil {
		t.Fatalf("marshal scaffold body: %v", err)
	}
	mustServe(t, srv, http.MethodPost, "/api/models/scaffold", body)
}

func TestDemoScaffoldWritesWorkspaceAgentsMD(t *testing.T) {
	srv := newTestServer(t, nil)
	baseDir := filepath.Join(testHomeDir(t), "slidercad")
	workspace := filepath.Join(baseDir, "AGENTS.md")

	// A demo outside the managed folder leaves it alone, as does a deeper one.
	elsewhere := t.TempDir()
	scaffoldTestDemo(t, srv, filepath.Join(elsewhere, "demo"))
	wantNotExist(t, filepath.Join(elsewhere, "AGENTS.md"))
	scaffoldTestDemo(t, srv, filepath.Join(baseDir, "nested", "demo"))
	wantNotExist(t, workspace)

	scaffoldTestDemo(t, srv, filepath.Join(baseDir, "demo"))
	wantFileContent(t, workspace, workspaceAgentsMD)

	writeTestFile(t, workspace, "# mine\n")
	scaffoldTestDemo(t, srv, filepath.Join(baseDir, "demo-2"))
	wantFileContent(t, workspace, "# mine\n")
}

func TestDownloadStarterWritesWorkspaceAgentsMD(t *testing.T) {
	srv := newTestServer(t, nil)

	var archive bytes.Buffer
	zw := zip.NewWriter(&archive)
	entry, err := zw.Create("models-main/models/box/box.py")
	if err != nil {
		t.Fatalf("zip create: %v", err)
	}
	if _, err := entry.Write([]byte("# box\n")); err != nil {
		t.Fatalf("zip write: %v", err)
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(archive.Bytes())
	}))
	defer upstream.Close()

	srv.archiveURL = func(string, string, string) string { return upstream.URL }
	download := func(targetDir string) {
		t.Helper()
		body, err := json.Marshal(map[string]any{"target_dir": targetDir})
		if err != nil {
			t.Fatalf("marshal download body: %v", err)
		}
		mustServe(t, srv, http.MethodPost, "/api/setup/download-project", body)
	}

	elsewhere := t.TempDir()
	download(filepath.Join(elsewhere, "models"))
	wantNotExist(t, filepath.Join(elsewhere, "AGENTS.md"))

	// A "~" target is matched against the managed folder after expansion.
	download("~/slidercad/models")
	wantFileContent(t, filepath.Join(testHomeDir(t), "slidercad", "AGENTS.md"), workspaceAgentsMD)
}

func TestEnsureWorkspaceAgentsMDSkipsLinkedFolder(t *testing.T) {
	for kind, makeLink := range linkKinds {
		t.Run(kind, func(t *testing.T) {
			base := t.TempDir()
			outside := filepath.Join(base, "outside")
			mkdir(t, outside)
			linked := filepath.Join(base, "linked")
			makeLink(t, outside, linked)
			ensureWorkspaceAgentsMD(linked)
			wantNotExist(t, filepath.Join(outside, "AGENTS.md"))
		})
	}
}

// A read-only library refuses every write into its folder before the worker is involved.
func TestReadOnlyLibraryRefusesWrites(t *testing.T) {
	srv := newTestServer(t, nil)
	ro := t.TempDir()
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = append(c.Libraries, config.Library{ID: "ro", Name: "Starter", Path: ro, ReadOnly: true})
		c.PresetSaveScope = "library"
	})

	model := "ro/widget/widget"
	cases := []struct {
		name   string
		method string
		target string
		body   string
	}{
		{"new model in it", http.MethodPost, "/api/models/scaffold", `{"mode":"new","name":"clip","library_id":"ro"}`},
		{"new model with no writable library", http.MethodPost, "/api/models/scaffold", `{"mode":"new","name":"clip"}`},
		{"agents context", http.MethodPost, "/api/libraries/init-context", `{"library_ids":["ro"]}`},
		{"library preset", http.MethodPost, modelPath(model, "/presets"), `{"label":"A","scope":"library","params":{}}`},
		{"library verification", http.MethodPut, modelPath(model, "/presets/a/verification"), `{"scope":"library","status":"verified"}`},
		{"base verification", http.MethodPut, modelPath(model, "/presets/base/verification"), `{"status":"verified"}`},
		{"base preset rename", http.MethodPatch, modelPath(model, "/presets/base"), `{"scope":"base","label":"Custom"}`},
		{"base preset rename omitted scope", http.MethodPatch, modelPath(model, "/presets/base"), `{"label":"Custom"}`},
		{"library preset rename", http.MethodPatch, modelPath(model, "/presets/a"), `{"scope":"library","label":"B"}`},
		{"library preset delete", http.MethodDelete, modelPath(model, "/presets/a?scope=library"), ``},
		{"move to library", http.MethodPost, modelPath(model, "/presets/a/move-to-library"), ``},
		{"library model tags", http.MethodPut, modelPath(model, "/tags"), `{"scope":"library","tags":["demo"]}`},
		{"source defaults", http.MethodPost, modelPath(model, "/update-defaults"), `{"params":{},"dry_run":true}`},
		{"model rename", http.MethodPost, modelPath(model, "/rename"), `{"name":"Other"}`},
		{"refactor preview", http.MethodPost, "/api/libraries/ro/refactor/preview", `{"kind":"model","model_id":"ro/widget/widget","new_name":"x"}`},
		{"refactor", http.MethodPost, "/api/libraries/ro/refactor/apply", `{"kind":"folder","rel_path":"widget","new_name":"x","fingerprint":"f"}`},
		{"item contents", http.MethodGet, "/api/libraries/ro/items/contents?kind=model&target=ro/widget/widget", ``},
		{"item delete", http.MethodPost, "/api/libraries/ro/items/delete", `{"kind":"model","target":"ro/widget/widget","fingerprint":"f"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := serve(srv, tc.method, tc.target, tc.body)
			if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "library_read_only") {
				t.Fatalf("got %d %s, want 403 library_read_only", rec.Code, rec.Body.String())
			}
		})
	}
	if entries, _ := os.ReadDir(ro); len(entries) != 0 {
		t.Fatalf("read-only library was written to: %v", entries)
	}
	if got := srv.cfgStore.Get().PresetSaveScope; got != "library" {
		t.Fatalf("preset_save_scope = %q, want it left at library", got)
	}
	if lib, _ := srv.cfgStore.Get().FindLibrary("ro"); !lib.ReadOnly {
		t.Fatalf("read_only did not survive the config round trip")
	}
}

// A read-only library still takes user-scope presets, and none of that work writes into it;
// Create New with no library chosen skips it for the first writable library.
func TestReadOnlyLibraryAllowsUserWork(t *testing.T) {
	pyExe := findTestPython(t)
	roDir := t.TempDir()
	mineDir := t.TempDir()
	modelDir := filepath.Join(roDir, "lid")
	writeTestFile(t, filepath.Join(modelDir, "lid.py"), `from dataclasses import dataclass

@dataclass
class LidParams:
    diameter: float = 150.0

def create(params: LidParams):
    return None
`)
	shipped := `{"preferred":"medium","presets":{"medium":{"label":"Medium","params":{"diameter":120.0}}}}`
	libPresets := filepath.Join(modelDir, "presets.json")
	writeTestFile(t, libPresets, shipped)

	srv := newTestServer(t, &stubDialogs{})
	saveBody, _ := json.Marshal(map[string]any{
		"libraries": []config.Library{
			{ID: "ro", Name: "Official", Path: roDir, ReadOnly: true},
			{ID: "mine", Name: "My Models", Path: mineDir},
		},
		"python_path": pyExe,
	})
	do := func(method, target, body string) {
		t.Helper()
		rec := serve(srv, method, target, body)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s %s: %d %s", method, target, rec.Code, rec.Body.String())
		}
	}
	untouched := func(step string) {
		t.Helper()
		wantFileContent(t, libPresets, shipped)
		if entries, _ := os.ReadDir(roDir); len(entries) != 1 {
			t.Fatalf("%s: read-only library gained files: %v", step, entries)
		}
	}
	do(http.MethodPost, "/api/config", string(saveBody))
	changeConfig(t, srv, func(c *config.Config) { c.PresetSaveScope = "library" })

	// The user's changes to the library's preset, then reverted.
	do(http.MethodPut, modelPath("ro/lid", "/presets/medium"), `{"scope":"user","params":{"diameter":99.0}}`)
	untouched("user update")
	do(http.MethodDelete, modelPath("ro/lid", "/presets/medium/user-layer"), ``)
	untouched("user revert")

	// A preset of the user's own, renamed and deleted.
	do(http.MethodPost, modelPath("ro/lid", "/presets"), `{"label":"Mine","scope":"user","params":{"diameter":99.0}}`)
	untouched("user save")
	if got := srv.cfgStore.Get().PresetSaveScope; got != "library" {
		t.Fatalf("preset_save_scope = %q, want library left alone", got)
	}
	do(http.MethodPatch, modelPath("ro/lid", "/presets/mine"), `{"scope":"user","label":"My Medium"}`)
	untouched("user rename")
	do(http.MethodDelete, modelPath("ro/lid", "/presets/my_medium?scope=user"), ``)
	untouched("user delete")

	do(http.MethodPost, "/api/models/scaffold", `{"mode":"new","name":"clip"}`)
	if _, err := os.Stat(filepath.Join(mineDir, "clip", "clip.py")); err != nil {
		t.Fatalf("Create New did not land in the first writable library: %v", err)
	}
	untouched("new model")
}
