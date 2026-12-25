package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

func TestSetWindowConcurrencyRace(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				if j%2 == 0 {
					srv.SetWindow(&stubWindow{})
				} else {
					srv.SetWindow(nil)
				}
				serve(srv, http.MethodPost, "/api/window/minimize", `{}`)
				serve(srv, http.MethodPost, "/api/window/toggle-maximize", `{}`)
				serve(srv, http.MethodGet, "/api/window/state", nil)
				serve(srv, http.MethodPost, "/api/window/close", `{}`)
			}
		}(i)
	}
	wg.Wait()
}

func TestDesktopActionsContainmentAndServerMode(t *testing.T) {
	base := t.TempDir()
	libDir := filepath.Join(base, "lib")
	exportDir := filepath.Join(base, "exports")
	outsideDir := filepath.Join(base, "outside")
	for _, d := range []string{libDir, exportDir, outsideDir} {
		mkdir(t, d)
	}
	modelPy := filepath.Join(libDir, "box.py")
	exportStl := filepath.Join(exportDir, "box.stl")
	secretFile := filepath.Join(outsideDir, "secret.py")
	for _, f := range []string{modelPy, exportStl, secretFile} {
		writeTestFile(t, f, "data")
	}
	symlinkEscape := filepath.Join(libDir, "escape.py")
	if err := os.Symlink(secretFile, symlinkEscape); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}

	// 1. Server mode (dialogs == nil) returns 400 desktop_unavailable
	srvNoDesktop := newTestServer(t, nil)
	for _, ep := range []string{"/api/desktop/open-editor", "/api/desktop/reveal-file", "/api/desktop/open-slicer"} {
		body, _ := json.Marshal(map[string]string{"path": modelPy})
		rec := serve(srvNoDesktop, http.MethodPost, ep, body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 in server mode for %s, got %d (%s)", ep, rec.Code, rec.Body.String())
		}
	}

	// 2. Desktop mode enforces containment and executes tokenized commands without shell
	srv := newTestServer(t, &stubDialogs{})
	var ranCmd string
	var ranArgs []string
	srv.desktopRunner = func(name string, args ...string) error {
		ranCmd = name
		ranArgs = append([]string(nil), args...)
		return nil
	}

	_, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.ExportDir = exportDir
		c.EditorCommand = `code --wait "{file}"`
		c.SlicerCommand = `prusa-slicer`
	})
	if err != nil {
		t.Fatal(err)
	}

	// Outside file -> 403 forbidden_path
	for _, forbidden := range []string{secretFile, symlinkEscape} {
		body, _ := json.Marshal(map[string]string{"path": forbidden})
		rec := serve(srv, http.MethodPost, "/api/desktop/open-editor", body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for path %q, got %d (%s)", forbidden, rec.Code, rec.Body.String())
		}
	}

	// open-editor must reject exportDir files (only library roots allowed)
	expBody := map[string]string{"path": exportStl}
	rec := serve(srv, http.MethodPost, "/api/desktop/open-editor", expBody)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for exportStl in open-editor, got %d", rec.Code)
	}

	// open-slicer rejects .py files -> 400 invalid_slicer_file
	pyBody := map[string]string{"path": modelPy}
	rec = serve(srv, http.MethodPost, "/api/desktop/open-slicer", pyBody)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for .py in open-slicer, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Valid open-editor runs tokenized command
	rec = serve(srv, http.MethodPost, "/api/desktop/open-editor", pyBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("open-editor status = %d, body = %s", rec.Code, rec.Body.String())
	}
	resolvedPy, _ := filepath.EvalSymlinks(modelPy)
	if ranCmd != "code" || len(ranArgs) != 2 || ranArgs[0] != "--wait" || ranArgs[1] != resolvedPy {
		t.Fatalf("unexpected editor command: cmd=%q args=%v", ranCmd, ranArgs)
	}

	// open-editor opens a folder with the configured editor only, never the system's default for one
	libBody := map[string]string{"path": libDir}
	openLib := func() int {
		return serve(srv, http.MethodPost, "/api/desktop/open-editor", libBody).Code
	}
	resolvedLib, _ := filepath.EvalSymlinks(libDir)
	if code := openLib(); code != http.StatusOK || ranArgs[1] != resolvedLib {
		t.Fatalf("open-editor on a folder = %d, args=%v", code, ranArgs)
	}
	changeConfig(t, srv, func(c *config.Config) { c.EditorCommand = "" })
	if code := openLib(); code != http.StatusBadRequest {
		t.Fatalf("open-editor on a folder with no editor = %d, want 400", code)
	}

	// Valid open-slicer on exportStl
	rec = serve(srv, http.MethodPost, "/api/desktop/open-slicer", expBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("open-slicer status = %d, body = %s", rec.Code, rec.Body.String())
	}
	resolvedStl, _ := filepath.EvalSymlinks(exportStl)
	if ranCmd != "prusa-slicer" || len(ranArgs) != 1 || ranArgs[0] != resolvedStl {
		t.Fatalf("unexpected slicer command: cmd=%q args=%v", ranCmd, ranArgs)
	}

	// Valid reveal-file on exportStl
	rec = serve(srv, http.MethodPost, "/api/desktop/reveal-file", expBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("reveal-file status = %d, body = %s", rec.Code, rec.Body.String())
	}

	// With no export_dir configured, the default export folder is an allowed root
	changeConfig(t, srv, func(c *config.Config) { c.ExportDir = "" })
	defaultStl := filepath.Join(config.DefaultExportDir(), "box.stl")
	mkdir(t, filepath.Dir(defaultStl))
	writeTestFile(t, defaultStl, "data")
	defaultBody := map[string]string{"path": defaultStl}
	rec = serve(srv, http.MethodPost, "/api/desktop/reveal-file", defaultBody)
	if rec.Code != http.StatusOK {
		t.Fatalf("reveal-file in default export dir status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

func TestDialogCancelErrorsReturnOKCancelled(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "cancel_box")
	mkdir(t, modelDir)
	modelSrc := `from dataclasses import dataclass

@dataclass
class CancelBoxParams:
    width: float = 10.0

def create_cancel_box(params: CancelBoxParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "cancel_box.py"), modelSrc)

	cancelErr := errors.New("cancelled by user")
	dialogs := &stubDialogs{
		dirErr:  cancelErr,
		fileErr: cancelErr,
		saveErr: cancelErr,
	}
	srv := newTestServer(t, dialogs)

	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// 1. Library, python, and export-dir dialogs return HTTP 200 {path:"", cancelled:true} on cancel errors
	for _, endpoint := range []string{"/api/dialogs/project", "/api/dialogs/python", "/api/dialogs/export-dir"} {
		rec := serve(srv, http.MethodPost, endpoint, `{}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s cancel status = %d, want 200 (body=%s)", endpoint, rec.Code, rec.Body.String())
		}
		var resp struct {
			Path      string `json:"path"`
			Cancelled bool   `json:"cancelled"`
		}
		decode(t, rec, &resp)
		if resp.Path != "" || !resp.Cancelled {
			t.Fatalf("%s cancel resp = %+v, want {Path:\"\", Cancelled:true}", endpoint, resp)
		}
	}

	// 2. Export SaveFile dialog returns HTTP 200 {ok:true, cancelled:true} on cancel error
	rec := serve(srv, http.MethodPost, modelPath("test-lib/models/cancel_box", "/export"), `{"format":"stl","params":{}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("export SaveFile cancel status = %d, want 200 (body=%s)", rec.Code, rec.Body.String())
	}
	var exportResp struct {
		OK        bool `json:"ok"`
		Cancelled bool `json:"cancelled"`
	}
	decode(t, rec, &exportResp)
	if !exportResp.OK || !exportResp.Cancelled {
		t.Fatalf("export cancel resp = %+v, want {OK:true, Cancelled:true}", exportResp)
	}

	// 3. Real dialog failures still propagate as HTTP 500 dialog_error
	realErr := errors.New("COM initialization failed")
	dialogs.dirErr = realErr
	dialogs.fileErr = realErr
	dialogs.saveErr = realErr

	for _, endpoint := range []string{"/api/dialogs/project", "/api/dialogs/python", "/api/dialogs/export-dir"} {
		rec = serve(srv, http.MethodPost, endpoint, `{}`)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s real error status = %d, want 500 (body=%s)", endpoint, rec.Code, rec.Body.String())
		}
	}
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/cancel_box", "/export"), `{"format":"stl","params":{}}`)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("export SaveFile real error status = %d, want 500 (body=%s)", rec.Code, rec.Body.String())
	}
}

// A junction is the one link kind filepath.EvalSymlinks leaves unresolved, so
// reveal-file (the only helper accepting a directory) could otherwise reveal a
// folder outside the configured roots.
func TestRevealFileRejectsJunctionOutsideRoots(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows-only")
	}
	srv := newTestServer(t, &stubDialogs{})

	base := t.TempDir()
	libDir := filepath.Join(base, "lib")
	outside := filepath.Join(base, "outside")
	for _, dir := range []string{libDir, outside} {
		mkdir(t, dir)
	}
	link := filepath.Join(libDir, "escape")
	if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, outside).CombinedOutput(); err != nil {
		t.Skipf("junctions unavailable: %v: %s", err, out)
	}

	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
	})

	var ran bool
	srv.desktopRunner = func(string, ...string) error {
		ran = true
		return nil
	}

	body := map[string]string{"path": link}
	rec := serve(srv, http.MethodPost, "/api/desktop/reveal-file", body)

	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for a junction inside a library root, got %d (%s)", rec.Code, rec.Body.String())
	}
	if ran {
		t.Fatal("desktop command ran for a junction target")
	}

	// A real directory inside the root is still allowed.
	plain := filepath.Join(libDir, "models")
	mkdir(t, plain)
	body = map[string]string{"path": plain}
	rec = serve(srv, http.MethodPost, "/api/desktop/reveal-file", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for a real directory, got %d (%s)", rec.Code, rec.Body.String())
	}
	if !ran {
		t.Fatal("desktop command did not run for a real directory")
	}
}

func TestDialogProjectDefaultsToManagedLibrariesDir(t *testing.T) {
	// Setup downloads and scaffolds libraries into the managed directory, so with no prior
	// browse location and no configured library the picker must open there rather than
	// wherever the OS last left it.
	dialogs := &stubDialogs{dirPath: t.TempDir()}
	srv := newTestServer(t, dialogs)

	baseDir := config.DefaultWorkspaceDir()
	if strings.TrimSpace(baseDir) == "" {
		t.Skip("no home directory available to resolve the managed libraries dir")
	}
	mkdir(t, baseDir)

	mustServe(t, srv, http.MethodPost, "/api/dialogs/project", `{"current":""}`)
	if !config.SamePath(dialogs.lastDirStart, baseDir) {
		t.Fatalf("expected picker to start at %q, got %q", baseDir, dialogs.lastDirStart)
	}

	// An explicit location still wins, so repeat adds keep opening where the user was.
	elsewhere := t.TempDir()
	rec := httptest.NewRecorder()
	body := `{"current":` + strconv.Quote(elsewhere) + `}`
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodPost, "/api/dialogs/project", bytes.NewBufferString(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("POST with current status = %d", rec.Code)
	}
	if !config.SamePath(dialogs.lastDirStart, elsewhere) {
		t.Fatalf("expected picker to start at %q, got %q", elsewhere, dialogs.lastDirStart)
	}
}
