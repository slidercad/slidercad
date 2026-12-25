package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
)

func TestSaveAppearance(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	save := func(body string) int {
		return serve(srv, http.MethodPost, "/api/config/appearance", body).Code
	}

	if code := save(`{"theme":"slider-gray"}`); code != http.StatusNoContent {
		t.Fatalf("saving the theme: status = %d", code)
	}
	if code := save(`{"section_style":"cards"}`); code != http.StatusNoContent {
		t.Fatalf("saving the section style: status = %d", code)
	}
	if code := save(`{"section_style":"tiles"}`); code != http.StatusBadRequest {
		t.Fatalf("an unknown section style: status = %d, want 400", code)
	}

	if code := save(`{"theme_colors":{"slider-gray":{"primary":"#ff8800"}}}`); code != http.StatusNoContent {
		t.Fatalf("saving a theme colour: status = %d", code)
	}
	if code := save(`{"theme_colors":{"slider-gray":{"primary":"orange"}}}`); code != http.StatusBadRequest {
		t.Fatalf("a colour that is not a hex code: status = %d, want 400", code)
	}

	cfg := srv.cfgStore.Get()
	if got := cfg.ThemeColors["slider-gray"].Primary; got != "#ff8800" {
		t.Fatalf("saved primary = %q", got)
	}
	if cfg.Theme != "slider-gray" || cfg.SectionStyle != config.SectionStyleCards {
		t.Fatalf("each save should keep what it leaves out; got theme %q, style %q", cfg.Theme, cfg.SectionStyle)
	}
}

func TestSaveLayouts(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	save := func(body string) int {
		return serve(srv, http.MethodPost, "/api/config/layouts", body).Code
	}

	if code := save(`{"layouts":[{"name":"Wide","arrangement":{"left":[],"extra":1}},{"name":"Tall","arrangement":{}}]}`); code != http.StatusNoContent {
		t.Fatalf("saving two layouts: status = %d", code)
	}
	for _, bad := range []string{
		`{"layouts":[{"name":"Wide","arrangement":{}},{"name":"wide","arrangement":{}}]}`,
		`{"layouts":[{"name":"","arrangement":{}}]}`,
		`{"layouts":[{"name":" Wide","arrangement":{}}]}`,
		`{"layouts":[{"name":"Wide"}]}`,
		`{}`,
		`{"layouts":[{"name":"Wide","arrangement":[]}]}`,
	} {
		if code := save(bad); code != http.StatusBadRequest {
			t.Errorf("saving %s: status = %d, want 400", bad, code)
		}
	}

	// What the frontend sent comes back whole, also after a restart.
	reloaded, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	for _, cfg := range []config.Config{srv.cfgStore.Get(), reloaded.Get()} {
		if len(cfg.Layouts) != 2 || cfg.Layouts[0].Name != "Wide" || cfg.Layouts[1].Name != "Tall" {
			t.Fatalf("saved layouts = %+v", cfg.Layouts)
		}
		var arrangement map[string]any
		if err := json.Unmarshal(cfg.Layouts[0].Arrangement, &arrangement); err != nil || arrangement["extra"] != 1.0 {
			t.Fatalf("saved arrangement = %s (%v)", cfg.Layouts[0].Arrangement, err)
		}
	}

	if code := save(`{"layouts":[]}`); code != http.StatusNoContent || len(srv.cfgStore.Get().Layouts) != 0 {
		t.Fatalf("deleting the last layout: status = %d, left %+v", code, srv.cfgStore.Get().Layouts)
	}
}

func TestConfigAndThemeHandlers(t *testing.T) {
	dialogs := &stubDialogs{dirPath: "/tmp/example-project", filePath: "/usr/bin/python3"}
	srv := newTestServer(t, dialogs)

	// GET /api/config
	var cfgResp configResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/config", nil), &cfgResp)
	if !cfgResp.HasDesktop {
		t.Fatalf("expected has_desktop=true")
	}
	if cfgResp.OS != runtime.GOOS {
		t.Fatalf("expected os=%q, got %q", runtime.GOOS, cfgResp.OS)
	}
	if cfgResp.Config.Theme != config.DefaultTheme {
		t.Fatalf("expected default theme %q, got %q", config.DefaultTheme, cfgResp.Config.Theme)
	}

	// POST /api/config/appearance
	if rec := serve(srv, http.MethodPost, "/api/config/appearance", `{"theme":"slider-light"}`); rec.Code != http.StatusNoContent {
		t.Fatalf("POST /api/config/appearance status = %d", rec.Code)
	}

	// Verify persisted theme
	rec := serve(srv, http.MethodGet, "/api/config", nil)
	decode(t, rec, &cfgResp)
	if cfgResp.Config.Theme != "slider-light" {
		t.Fatalf("expected persisted theme 'slider-light', got %q", cfgResp.Config.Theme)
	}

	// POST /api/dialogs/project
	var dlgResp struct {
		Path      string `json:"path"`
		Cancelled bool   `json:"cancelled"`
	}
	decode(t, mustServe(t, srv, http.MethodPost, "/api/dialogs/project", `{}`), &dlgResp)
	if dlgResp.Path != "/tmp/example-project" || dlgResp.Cancelled {
		t.Fatalf("unexpected dialog resp: %+v", dlgResp)
	}

	// POST /api/dialogs/export-dir
	decode(t, mustServe(t, srv, http.MethodPost, "/api/dialogs/export-dir", `{}`), &dlgResp)
	if dlgResp.Path != "/tmp/example-project" || dlgResp.Cancelled {
		t.Fatalf("unexpected export-dir dialog resp: %+v", dlgResp)
	}
}

func TestConfigPartialUpdateAndCorruptInfo(t *testing.T) {
	setIsolatedTestEnv(t)
	cfgDir, err := config.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "config.json"), []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(cfgStore, worker.NewManager(os.DirFS(filepath.Join("..", ".."))), nil)
	t.Cleanup(func() { srv.Shutdown() })

	// Corrupt config surfaces config_error and corrupt_backup_path
	var cfgResp configResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/config", nil), &cfgResp)
	if cfgResp.ConfigError == "" || cfgResp.CorruptBackupPath == "" {
		t.Fatalf("expected config_error and corrupt_backup_path on corrupt config, got %+v", cfgResp)
	}

	// Partial update (onboarding_skipped + editor_command + slicer_command + export_quality) does not start worker
	decode(t, mustServe(t, srv, http.MethodPost, "/api/config", `{"onboarding_skipped":true,"editor_command":"code --wait","slicer_command":"prusaslicer","export_quality":"fine"}`), &cfgResp)
	if !cfgResp.Config.OnboardingSkipped || cfgResp.NeedsOnboarding {
		t.Fatalf("expected onboarding_skipped=true and needs_onboarding=false, got %+v", cfgResp)
	}
	if cfgResp.Config.EditorCommand != "code --wait" || cfgResp.Config.SlicerCommand != "prusaslicer" || cfgResp.Config.ExportQuality != "fine" {
		t.Fatalf("unexpected persisted preferences: %+v", cfgResp.Config)
	}
	if cfgResp.WorkerRunning {
		t.Fatalf("partial preference update should not start worker")
	}

	// Invalid export_quality rejected with 400
	rec := serve(srv, http.MethodPost, "/api/config", `{"export_quality":"ultra"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 on invalid export_quality, got %d", rec.Code)
	}
}

func TestSaveConfigAndSetupCompleteBroadcastWorkerErrorSSE(t *testing.T) {
	srv := newTestServer(t, nil)
	events, _ := readEvents(t, srv)
	waitConnected(t, events)

	libDir := t.TempDir()
	badPython := filepath.Join(t.TempDir(), "does-not-exist-python")

	// 1. handleSaveConfig broadcasts worker-error SSE when worker startup fails
	saveBody := map[string]any{
		"libraries":   []config.Library{{ID: "lib", Name: "Lib", Path: libDir}},
		"python_path": badPython,
	}
	mustServe(t, srv, http.MethodPost, "/api/config", saveBody)

	waitWorkerErr := func(label string) {
		t.Helper()
		f := waitForEvent(t, events, "worker-error")
		var payload map[string]string
		if err := json.Unmarshal([]byte(f.data), &payload); err != nil || payload["error"] == "" {
			t.Fatalf("%s: invalid worker-error SSE payload: %q", label, f.data)
		}
	}
	waitWorkerErr("handleSaveConfig")

	// 2. handleSetupComplete broadcasts worker-error SSE when worker startup fails
	completeBody := map[string]any{
		"libraries":   []config.Library{{ID: "lib", Name: "Lib", Path: libDir}},
		"python_path": badPython + "-2",
	}
	mustServe(t, srv, http.MethodPost, "/api/setup/complete", completeBody)
	waitWorkerErr("handleSetupComplete")
}

func TestConfigReportsTheVersion(t *testing.T) {
	srv := newTestServer(t, nil)

	checkVersion := func(want string) {
		t.Helper()
		var cfg configResponse
		decode(t, mustServe(t, srv, http.MethodGet, "/api/config", nil), &cfg)
		if cfg.Version != want {
			t.Fatalf("/api/config version = %q, want %q", cfg.Version, want)
		}

	}

	checkVersion("dev")
	srv.SetVersion("v0.1.0-alpha")
	checkVersion("v0.1.0-alpha")
}
