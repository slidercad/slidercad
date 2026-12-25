package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/testutil"
)

func TestSetupOnboardingHandlers(t *testing.T) {
	srv := newTestServer(t, nil)

	// Fresh config should request onboarding
	var cfgResp configResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/config", nil), &cfgResp)
	if !cfgResp.NeedsOnboarding {
		t.Fatalf("expected needs_onboarding=true for fresh config")
	}
	if cfgResp.HasDesktop {
		t.Fatalf("expected has_desktop=false when dialogs=nil")
	}

	// GET /api/setup/defaults
	var defResp struct {
		DefaultDownloadDir string `json:"default_download_dir"`
		StudioVenvDir      string `json:"studio_venv_dir"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, "/api/setup/defaults", nil), &defResp)
	if defResp.DefaultDownloadDir == "" || defResp.StudioVenvDir == "" {
		t.Fatalf("unexpected defaults response: %+v", defResp)
	}

	// POST /api/setup/inspect-dir
	projDir := filepath.Join(t.TempDir(), "sample_proj")
	mkdir(t, filepath.Join(projDir, "models", "demo"))
	writeTestFile(t, filepath.Join(projDir, "models", "demo", "demo.py"), "# demo\n")

	inspectBody := map[string]any{"path": projDir}
	var inspectResp struct {
		OK   bool `json:"ok"`
		Info struct {
			Exists     bool `json:"exists"`
			HasModels  bool `json:"has_models"`
			ModelCount int  `json:"model_count"`
		} `json:"info"`
	}
	decode(t, mustServe(t, srv, http.MethodPost, "/api/setup/inspect-dir", inspectBody), &inspectResp)
	if !inspectResp.OK || !inspectResp.Info.Exists || !inspectResp.Info.HasModels || inspectResp.Info.ModelCount != 1 {
		t.Fatalf("unexpected inspect response: %+v", inspectResp)
	}

	// POST /api/setup/probe
	probeBody := map[string]any{"library_roots": []string{projDir}}
	mustServe(t, srv, http.MethodPost, "/api/setup/probe", probeBody)

	// POST /api/setup/complete marks onboarding completed and persists libraries
	completeBody := map[string]any{
		"libraries": []config.Library{{Name: "Sample Proj", Path: projDir}},
	}
	decode(t, mustServe(t, srv, http.MethodPost, "/api/setup/complete", completeBody), &cfgResp)
	if cfgResp.NeedsOnboarding || !cfgResp.Config.OnboardingCompleted {
		t.Fatalf("expected onboarding_completed=true and needs_onboarding=false after complete, got %+v", cfgResp)
	}
	if len(cfgResp.Config.Libraries) != 1 || cfgResp.Config.Libraries[0].Path != projDir {
		t.Fatalf("expected persisted library %q, got %+v", projDir, cfgResp.Config.Libraries)
	}
	if cfgResp.Config.ExportDir != config.DefaultExportDir() {
		t.Fatalf("blank export dir saved as %q, want the default", cfgResp.Config.ExportDir)
	}
}

func TestSetupCompleteKeepsAPythonWhosePathDiffersOnlyInCase(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("such paths are different files only where case counts")
	}
	srv := newTestServer(t, nil)
	venvDir, err := config.StudioVenvDir()
	if err != nil {
		t.Fatal(err)
	}
	shared := filepath.Join(venvDir, "bin", "python")
	testutil.WriteFile(t, shared, "")
	if config.StudioVenvPython() != shared {
		t.Fatalf("shared python = %q", config.StudioVenvPython())
	}
	other := filepath.Join(filepath.Dir(venvDir), strings.ToUpper(filepath.Base(venvDir)), "bin", "python")
	for chosen, want := range map[string]string{shared: "", other: other} {
		mustServe(t, srv, http.MethodPost, "/api/setup/complete", map[string]any{"python_path": chosen})
		if got := srv.cfgStore.Get().PythonPath; got != want {
			t.Errorf("choosing %q saved %q, want %q", chosen, got, want)
		}
	}
}

func TestSetupCreateLibrary(t *testing.T) {
	srv := newTestServer(t, nil)
	post := func(path string) (int, string) {
		t.Helper()
		body, _ := json.Marshal(map[string]string{"path": path})
		rec := serve(srv, http.MethodPost, "/api/setup/create-library", body)
		return rec.Code, rec.Body.String()
	}

	dir := filepath.Join(t.TempDir(), "my-models")
	if code, body := post(dir); code != http.StatusOK {
		t.Fatalf("create: %d %s", code, body)
	}
	wantFileContent(t, filepath.Join(dir, "AGENTS.md"), libraryAgentsMD)

	// An existing folder is reused, and its AGENTS.md is the user's to keep.
	writeTestFile(t, filepath.Join(dir, "AGENTS.md"), "mine")
	if code, body := post(dir); code != http.StatusOK {
		t.Fatalf("reuse: %d %s", code, body)
	}
	wantFileContent(t, filepath.Join(dir, "AGENTS.md"), "mine")

	if code, _ := post("relative/path"); code != http.StatusBadRequest {
		t.Fatalf("relative path: got %d, want 400", code)
	}
	file := filepath.Join(t.TempDir(), "a-file")
	writeTestFile(t, file, "x")
	if code, _ := post(file); code != http.StatusConflict {
		t.Fatalf("file path: got %d, want 409", code)
	}
}

func TestSetupCreateLibraryRefusesReadOnlyLibrary(t *testing.T) {
	roDir := t.TempDir()
	srv := newTestServer(t, &stubDialogs{})
	cfgBody := map[string]any{
		"libraries": []config.Library{
			{ID: "ro", Name: "Official", Path: roDir, ReadOnly: true},
		},
	}
	mustServe(t, srv, http.MethodPost, "/api/config", cfgBody)

	for _, target := range []string{roDir, filepath.Join(roDir, "nested", "my_models")} {
		body := map[string]string{"path": target}
		rec := serve(srv, http.MethodPost, "/api/setup/create-library", body)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("POST /api/setup/create-library (%s): got %d, want 403 (%s)", target, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "library_read_only") {
			t.Fatalf("expected library_read_only error code, got %s", rec.Body.String())
		}
	}
	if _, err := os.Stat(filepath.Join(roDir, "AGENTS.md")); !os.IsNotExist(err) {
		t.Fatalf("expected AGENTS.md not to be created in read-only library, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(roDir, "nested")); !os.IsNotExist(err) {
		t.Fatalf("expected nested dir not to be created in read-only library, err=%v", err)
	}
}
