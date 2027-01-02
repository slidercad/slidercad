//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// boxModel is box/box.py: a one-slider model for the tests about presets.
const boxModel = `from dataclasses import dataclass
import build123d as b3d

@dataclass
class BoxParams:
    width: float = 10.0

def create(params: BoxParams):
    return b3d.Box(params.width, 10.0, 10.0)
`

// ---------- Area E: Config, Presets, <stem>.presets.json & Watcher (F8, F9, F10) ----------

func TestT1_F8_01_FreshGetConfigSchema(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	code, resp := srv.getJSON(t, "/api/config")
	if code != http.StatusOK {
		t.Fatalf("GET /api/config = %d: %v", code, resp)
	}
	if resp["has_desktop"] != false {
		t.Fatalf("expected has_desktop=false in -tags server mode, got %v", resp["has_desktop"])
	}
	if strings.TrimSpace(jsonStr(resp, "os")) == "" {
		t.Fatalf("expected non-empty top-level 'os' field in GET /api/config: %v", resp)
	}
	cfg := jsonMap(t, resp["config"], "config")
	for _, key := range []string{"libraries", "python_path", "theme", "export_quality"} {
		if _, exists := cfg[key]; !exists {
			t.Fatalf("GET /api/config missing key %q in config: %v", key, cfg)
		}
	}
}

func TestT1_F8_02_PostConfigPersistenceAcrossRestart(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	settings := map[string]any{
		"onboarding_skipped": true,
		"editor_command":     "code",
		"slicer_command":     "orca-slicer",
		"export_quality":     "fine",
	}
	payload := map[string]any{"libraries": []any{}, "python_path": "", "export_dir": srv.exportsDir}
	for key, value := range settings {
		payload[key] = value
	}
	if code, resp := srv.postJSON(t, "/api/config", payload); code != http.StatusOK {
		t.Fatalf("POST /api/config = %d: %v", code, resp)
	}
	// A pin is keyed to the model file now, not to config.json, so pinning an undiscovered
	// model is refused rather than writing a stray config entry.
	code, _ := srv.postJSON(t, srv.modelPath("lib/m", "/presets/preferred"), map[string]any{"key": "p1"})
	if code == http.StatusOK {
		t.Fatalf("pinning a preset on an undiscovered model should not succeed, got %d", code)
	}
	readJSONFile(t, srv.configPath)

	requireSettings := func(srv *serverHandle) {
		t.Helper()
		cfg := srv.config(t)
		for key, want := range settings {
			if cfg[key] != want {
				t.Fatalf("%s = %v, want %v as saved: %v", key, cfg[key], want, cfg)
			}
		}
		if _, present := cfg["base_presets"]; present {
			t.Fatalf("config.json still carries base_presets: %v", cfg)
		}
	}
	requireSettings(srv)
	requireSettings(srv.restart(t, serverOpts{}))
}

func TestT1_F9_01_02_05_PresetSaveVerifyAndDelete(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"box/box.py": boxModel})
	presetsPath := filepath.Join(libDir, "box", "presets.json")
	srv := startMockServer(t, libDir)
	savePreset := func(label string, width float64) (key string) {
		t.Helper()
		saved := srv.mustPost(t, srv.modelPath("mylib/box", "/presets"), map[string]any{
			"label":  label,
			"scope":  "library",
			"params": map[string]any{"width": width},
		})
		if key = jsonStr(saved, "selected_key"); key == "" {
			t.Fatalf("missing selected_key in save preset response: %v", saved)
		}
		return key
	}

	// T1-F9-01: save library-scoped preset
	wide := savePreset("Wide Box", 25.0)
	saved := jsonMap(t, readJSONFile(t, presetsPath)["presets"], "disk.presets")
	if _, ok := saved[wide]; !ok {
		t.Fatalf("saved key %q missing from disk presets.json: %v", wide, saved)
	}

	// T1-F9-02: verification metadata on "base"
	srv.mustSucceed(t, request{
		method: http.MethodPut,
		path:   srv.modelPath("mylib/box", "/presets/base/verification"),
		json:   map[string]any{"scope": "base", "status": "verified", "note": "Printed cleanly in PETG"},
	})
	base := jsonMap(t, readJSONFile(t, presetsPath)["base"], "disk.base")
	verification := jsonMap(t, base["verification"], "disk.base.verification")
	if jsonStr(verification, "status") != "verified" || jsonStr(verification, "note") != "Printed cleanly in PETG" {
		t.Fatalf("base verification mismatch on disk: %v", verification)
	}

	// T1-F9-05: delete the saved preset; the file stays readable
	srv.mustSucceed(t, request{
		method: http.MethodDelete,
		path:   srv.modelPath("mylib/box", "/presets/"+wide+"?scope=library"),
	})
	if left, ok := readJSONFile(t, presetsPath)["presets"].(map[string]any); ok {
		if _, stillThere := left[wide]; stillThere {
			t.Fatalf("deleted preset %q still present on disk", wide)
		}
	}

	// A user-scope pin lives outside the library, so it has to survive a restart on its own.
	tall := savePreset("Tall Box", 40.0)
	code, pinned := srv.postJSON(t, srv.modelPath("mylib/box", "/presets/preferred"), map[string]any{"key": tall})
	if code != http.StatusOK || jsonStr(pinned, "preferred_key") != tall {
		t.Fatalf("pin preset %q = %d: %v", tall, code, pinned)
	}
	srv = srv.restart(t, serverOpts{useMockCAD: true})
	srv.configure(t, oneLibrary("mylib", libDir), "")
	_, detail := srv.getJSON(t, srv.modelPath("mylib/box", ""))
	if got := jsonStr(detail, "preferred_key"); got != tall {
		t.Fatalf("pin did not survive restart: preferred_key = %q, want %q", got, tall)
	}
}

func TestT1_F9_03_SharedFolderStemPresetsScoping(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"shared/alpha.py": fixture,
		"shared/beta.py":  fixture,
	})
	srv := startMockServer(t, libDir)
	srv.mustPost(t, srv.modelPath("mylib/shared/alpha", "/presets"), map[string]any{
		"label":  "Preset A",
		"scope":  "library",
		"params": map[string]any{"width": 42.0},
	})
	srv.mustPost(t, srv.modelPath("mylib/shared/beta", "/presets"), map[string]any{
		"label":  "Preset B",
		"scope":  "library",
		"params": map[string]any{"radius": 15.0},
	})

	if _, err := os.Stat(filepath.Join(libDir, "shared", "presets.json")); err == nil {
		t.Fatalf("shared folder should use <stem>.presets.json, not shared/presets.json")
	}
	alpha := string(readFile(t, filepath.Join(libDir, "shared", "alpha.presets.json")))
	beta := string(readFile(t, filepath.Join(libDir, "shared", "beta.presets.json")))
	if strings.Contains(alpha, "Preset B") || strings.Contains(beta, "Preset A") {
		t.Fatalf("cross-contamination between alpha.presets.json and beta.presets.json")
	}
}

func TestT1_F9_04_UserScopedWindowsSafePresetFilenames(t *testing.T) {
	t.Parallel()
	partModel := `from dataclasses import dataclass
import build123d as b3d

@dataclass
class PartParams:
    size: float = 10.0

def create(params: PartParams):
    return b3d.Box(params.size, 10.0, 10.0)
`
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{
		"sub/part.py":   partModel,
		"other/part.py": partModel,
	}))
	for id, size := range map[string]float64{"mylib/sub/part": 21.0, "mylib/other/part": 33.0} {
		srv.mustPost(t, srv.modelPath(id, "/presets"), map[string]any{
			"label":  "Preset of " + id,
			"scope":  "user",
			"params": map[string]any{"size": size},
		})
	}

	entries, err := os.ReadDir(filepath.Join(srv.configDir, "presets", "mylib"))
	if err != nil {
		t.Fatal(err)
	}
	safeName := regexp.MustCompile(`^[a-zA-Z0-9._-]+--[0-9a-f]{8}\.json$`)
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !safeName.MatchString(e.Name()) {
			t.Fatalf("user preset filename %q does not match <safe_slug>--<8hex>.json", e.Name())
		}
		files = append(files, e.Name())
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 non-colliding user preset files for sub/part and other/part, got %v", files)
	}
}

func TestT1_F10_01_02_03_04_WatcherSSEAndFiltering(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"box/box.py": `from dataclasses import dataclass
import build123d as b3d
from components.helper import make_dim

@dataclass
class BoxParams:
    size: float = 10.0

def create(params: BoxParams):
    w = make_dim(params.size)
    return b3d.Box(w, 10.0, 10.0)
`,
		"components/helper.py": "def make_dim(v: float) -> float:\n    return v\n",
		"shared/alpha.py":      fixture,
	})
	srv := startMockServer(t, libDir)
	sse := srv.connectSSE(t)

	// T1-F10-04: writes in exports/ and __pycache__/ must NOT emit file-changed
	for _, ignored := range []string{"exports", "__pycache__"} {
		if err := os.Mkdir(filepath.Join(libDir, ignored), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeFile(t, filepath.Join(libDir, "exports", "part.stl"), "solid x\nendsolid x\n")
	writeFile(t, filepath.Join(libDir, "__pycache__", "box.cpython-314.pyc"), "pyc")
	sse.expectNone(t, 1200*time.Millisecond, "file-changed")

	// T1-F10-01: .py edit emits file-changed with id: <seq>
	appendToFile(t, filepath.Join(libDir, "box", "box.py"), "\n# edit\n")
	changed := sse.waitFor(t, 4*time.Second, "file-changed")
	if _, err := strconv.Atoi(changed.ID); err != nil {
		t.Fatalf("expected integer SSE id, got %+v", changed)
	}

	// T1-F10-02: components/ edit triggers reload & reflected in render
	writeFile(t, filepath.Join(libDir, "components", "helper.py"), "def make_dim(v: float) -> float:\n    return v * 3.0\n")
	sse.waitFor(t, 4*time.Second, "file-changed")
	box := jsonMap(t, srv.mustRender(t, "mylib/box", map[string]any{"size": 10.0})["bbox"], "bbox")
	if box["dx"] != 30.0 {
		t.Fatalf("after components/helper.py edit, expected bbox dx=30, got %v", box)
	}

	// T1-F10-03: presets.json and <stem>.presets.json edits emit presets-changed
	// These fixtures deliberately keep the retired schema_version key: a preset file that still
	// carries it must be read normally, with the unknown key ignored.
	writeFile(t, filepath.Join(libDir, "box", "presets.json"), `{"schema_version":1,"presets":{}}`)
	sse.waitFor(t, 4*time.Second, "presets-changed")
	writeFile(t, filepath.Join(libDir, "shared", "alpha.presets.json"), `{"schema_version":1,"presets":{}}`)
	sse.waitFor(t, 4*time.Second, "presets-changed")

	// T1-F10-06: so does an edit to the user's own presets, which are outside every library
	userDir := filepath.Join(srv.configDir, "presets", "mylib")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(userDir, "box--00000000.json"), `{"model":"mylib/box","presets":{}}`)
	sse.waitFor(t, 4*time.Second, "presets-changed")
}

// T1-F10-05: a file dropped into a read-only library is reported once, as a
// "readonly-library-changed" event naming the library and the file; the same drop into a
// writable library is not reported.
func TestT1_F10_05_ReadOnlyLibraryChangeSSE(t *testing.T) {
	t.Parallel()
	lockedDir := setupTempModelLib(t, map[string]string{"box/box.py": "x = 1\n"})
	mineDir := setupTempModelLib(t, map[string]string{"cup/cup.py": "x = 1\n"})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]any{
		{"id": "locked", "name": "Locked Models", "path": lockedDir, "read_only": true},
		{"id": "mine", "name": "My Models", "path": mineDir},
	}, "")
	sse := srv.connectSSE(t)

	writeFile(t, filepath.Join(mineDir, "extra.py"), "y = 1\n")
	writeFile(t, filepath.Join(lockedDir, "clip.py"), "y = 1\n")
	writeFile(t, filepath.Join(lockedDir, "box", "box.py"), "x = 2\n")

	event := sse.waitFor(t, 8*time.Second, "readonly-library-changed")
	var payload struct {
		LibraryID   string `json:"library_id"`
		LibraryName string `json:"library_name"`
		Total       int    `json:"total"`
		Files       []struct {
			Path   string `json:"path"`
			Change string `json:"change"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(event.Data), &payload); err != nil {
		t.Fatalf("decode %q: %v", event.Data, err)
	}
	got := map[string]string{}
	for _, f := range payload.Files {
		got[f.Path] = f.Change
	}
	if payload.LibraryID != "locked" || payload.LibraryName != "Locked Models" || payload.Total != 2 ||
		got["clip.py"] != "added" || got["box/box.py"] != "modified" || len(got) != 2 {
		t.Fatalf("unexpected readonly-library-changed payload: %s", event.Data)
	}

	// One event for the burst, and none for the writable library.
	sse.expectNone(t, 2500*time.Millisecond, "readonly-library-changed")
}

// ---------- Area G: Supervision, Setup Hardening, Security Middleware, SSE & -tags server (F12, F13, F14) ----------

// A model's schema lists the keywords it computes with functions, and /dynamic answers them.
func TestT1_DynamicLimitsSchemaAndEvaluation(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{
		"dynamic_limits.py":                fixture,
		"specs/hinge_screw/hinge_screw.py": fixture,
		"specs/hinge_screw/presets.json":   fixture,
	}))

	schema := jsonSlice(t, srv.mustGet(t, srv.modelPath("mylib/dynamic_limits", ""))["fields"], "fields")
	dynamicByPath := map[string][]any{}
	for _, f := range schema {
		field := jsonMap(t, f, "field")
		if keywords, ok := field["dynamic"].([]any); ok {
			dynamicByPath[jsonStr(field, "path")] = keywords
		}
	}
	want := map[string]string{"width": "max", "count": "when", "screw": "compatible", "auto_screw": "preset"}
	if len(dynamicByPath) != len(want) {
		t.Fatalf("unexpected dynamic fields: %v", dynamicByPath)
	}
	for path, keyword := range want {
		if got := dynamicByPath[path]; len(got) != 1 || got[0] != keyword {
			t.Fatalf("field %s dynamic = %v, want [%s]", path, got, keyword)
		}
	}

	// Auto: a nullable spec group whose preset is chosen by the model, so it names none itself.
	autoScrew := findField(schema, "auto_screw")
	if autoScrew["nullable"] != true {
		t.Fatalf("auto_screw nullable = %v, want true", autoScrew["nullable"])
	}
	if preset, present := autoScrew["component_preset"]; present {
		t.Fatalf("auto_screw component_preset = %v, want absent", preset)
	}

	hingeScrewPresets := map[string]any{
		"small": map[string]any{"head_diameter": 4.0, "length": 8.0},
		"wide":  map[string]any{"head_diameter": 9.0, "length": 12.0},
	}
	resp := srv.mustPost(t, srv.modelPath("mylib/dynamic_limits", "/dynamic"), map[string]any{
		"params": map[string]any{
			"depth": 20.0, "width": 8.0, "solid": true, "count": 3, "ear_width": 6.0,
			"screw": map[string]any{"head_diameter": 4.0, "length": 8.0},
		},
		"spec_presets": map[string]any{
			"screw":      hingeScrewPresets,
			"auto_screw": hingeScrewPresets,
		},
	})
	fields := jsonMap(t, resp["fields"], "fields")
	if got := jsonMap(t, fields["width"], "width")["max"]; got != 10.0 {
		t.Fatalf("width max = %v, want 10", got)
	}
	if got := jsonMap(t, fields["count"], "count")["when"]; got != false {
		t.Fatalf("count when = %v, want false", got)
	}
	compatible := jsonMap(t, jsonMap(t, fields["screw"], "screw")["compatible"], "compatible")
	if len(compatible) != 1 || compatible["wide"] != "Head too wide for the hinge ear" {
		t.Fatalf("screw compatible = %v, want only wide with its reason", compatible)
	}
	if got := jsonMap(t, fields["auto_screw"], "auto_screw")["preset"]; got != "wide" {
		t.Fatalf("auto_screw preset = %v, want wide", got)
	}

	code, resp := srv.postJSON(t, srv.modelPath("mylib/missing", "/dynamic"), map[string]any{"params": map[string]any{}})
	if code != http.StatusNotFound {
		t.Fatalf("POST dynamic for an unknown model = %d: %v", code, resp)
	}
}

func TestT1_F12_01_WorkerKillAutoRecovery(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	for _, pid := range srv.findWorkerPIDs(t) {
		_ = killProcess(pid)
	}
	time.Sleep(300 * time.Millisecond)

	srv.modelsByID(t)
	srv.mustRender(t, "mylib/stdlib_dataclass", nil)
}

func TestT1_F12_02_CleanShutdownReapsWorker(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	pids := srv.findWorkerPIDs(t)
	srv.stop()

	deadline := time.Now().Add(5 * time.Second)
	for slices.ContainsFunc(pids, isProcessAlive) {
		if time.Now().After(deadline) {
			t.Fatalf("worker PIDs %v still alive 5s after server SIGTERM", pids)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestT1_F12_05_InvalidPythonPathRecovery(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	srv := startServer(t, serverOpts{useMockCAD: true})

	code, resp := srv.postJSON(t, "/api/config", map[string]any{
		"libraries":   oneLibrary("mylib", libDir),
		"python_path": "/nonexistent/python-missing-e2e",
		"export_dir":  srv.exportsDir,
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/config with bad python crashed or returned %d: %v", code, resp)
	}
	if strings.TrimSpace(jsonStr(resp, "worker_error")) == "" {
		t.Fatalf("expected non-empty worker_error for invalid python_path, got %v", resp)
	}

	// Restore valid python_path and confirm recovery
	srv.configure(t, oneLibrary("mylib", libDir), "")
	srv.mustRender(t, "mylib/stdlib_dataclass", nil)
}

func TestT1_F13_02_FreshServerSetupProbe(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	code, resp := srv.postJSON(t, "/api/setup/probe", map[string]any{"library_roots": []string{}})
	if code != http.StatusOK {
		t.Fatalf("POST /api/setup/probe = %d: %v", code, resp)
	}
}

func TestT1_F14_01_AllowedHostHeaders(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	for host, want := range map[string]int{
		fmt.Sprintf("localhost:%d", srv.port): http.StatusOK,
		fmt.Sprintf("127.0.0.1:%d", srv.port): http.StatusOK,
		fmt.Sprintf("[::1]:%d", srv.port):     http.StatusOK,
		// The desktop app's internal host, which the desktop build alone accepts
		// (wails.localhost is verified in internal/server's own tests).
		"wails":                           http.StatusForbidden,
		fmt.Sprintf("wails:%d", srv.port): http.StatusForbidden,
		"attacker.com:8080":               http.StatusForbidden,
	} {
		resp, raw := srv.mustDo(t, request{method: http.MethodGet, path: "/api/config", host: host})
		if resp.StatusCode != want {
			t.Fatalf("Host %q status = %d, want %d (body: %s)", host, resp.StatusCode, want, raw)
		}
	}
}

func TestT1_F14_02_CSPSecurityHeaders(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	for _, path := range []string{"/", "/api/config"} {
		resp, _ := srv.mustDo(t, request{method: http.MethodGet, path: path})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", path, resp.StatusCode)
		}
		csp := resp.Header.Get("Content-Security-Policy")
		for _, directive := range []string{"default-src 'self'", "script-src 'self'", "font-src 'self' data:", "object-src 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, directive) {
				t.Fatalf("GET %s CSP %q missing %q", path, csp, directive)
			}
		}
	}
}

func TestT1_F14_03_StandardizedJSONErrorEnvelope(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	resp, raw := srv.mustDo(t, request{method: http.MethodGet, path: srv.modelPath("missing/part", "")})
	if resp.StatusCode < 400 || resp.StatusCode >= 500 {
		t.Fatalf("missing model status = %d, want 4xx (body: %s)", resp.StatusCode, raw)
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("error Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("error body not valid JSON: %v", err)
	}
	if body["ok"] != false || strings.TrimSpace(jsonStr(body, "error")) == "" {
		t.Fatalf("expected ok=false and an error in the envelope, got %v", body)
	}
}

func TestT1_F14_05_06_07_ServerModeDesktopDisabledAndDownload(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	srv := startMockServer(t, libDir)

	// T1-F14-05: has_desktop: false
	if _, resp := srv.getJSON(t, "/api/config"); resp["has_desktop"] != false {
		t.Fatalf("expected has_desktop=false, got %v", resp["has_desktop"])
	}

	// T1-F14-06: browser download export
	header, _ := srv.mustExport(t, "mylib/stdlib_dataclass", map[string]any{"format": "stl", "quality": "standard"})
	if cd := header.Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, ".stl") {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}

	// T1-F14-07: desktop endpoints gated cleanly in -tags server
	for _, path := range []string{"/api/desktop/open-editor", "/api/desktop/reveal-file", "/api/desktop/open-slicer"} {
		code, body := srv.postJSON(t, path, map[string]any{"path": filepath.Join(libDir, "stdlib_dataclass.py")})
		if code < 400 || body["ok"] != false {
			t.Fatalf("%s in -tags server mode = %d %v, want a 4xx error envelope", path, code, body)
		}
	}
}

func TestT1_F14_08_ScaffoldOfflineDemo(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{useMockCAD: true})
	target := mkdir(t, "offline_demo")
	code, resp := srv.postJSON(t, "/api/models/scaffold", map[string]any{"mode": "demo", "target_dir": target})
	if code != http.StatusOK {
		t.Fatalf("POST /api/models/scaffold (demo) = %d: %v", code, resp)
	}

	for _, rel := range []string{
		"gridfinity_bin/gridfinity_bin.py",
		"gridfinity_bin/presets.json",
		"components/gridfinity_base/gridfinity_base.py",
		"components/gridfinity_base/presets.json",
		"components/gridfinity_label_holder/gridfinity_label_holder.py",
		"components/gridfinity_stacking_lip/gridfinity_stacking_lip.py",
	} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("demo scaffold missing %s: %v", rel, err)
		}
	}
	readJSONFile(t, filepath.Join(target, "gridfinity_bin", "presets.json"))

	srv.configure(t, oneLibrary("demo", target), "")
	models := srv.modelsByID(t)
	// The models sit at the library root, so the ID carries no folder segment.
	for _, want := range []string{
		"demo/gridfinity_bin",
		"demo/components/gridfinity_base",
		"demo/components/gridfinity_label_holder",
		"demo/components/gridfinity_stacking_lip",
	} {
		if models[want] == nil {
			t.Fatalf("scaffolded %s not discovered: %v", want, models)
		}
	}
}

// Library downloads, in-place updates and opening links need a desktop, and
// automatic update checks stay off until someone asks for them.
func TestT1_F14_10_ServerModeGatesLibraryChangesAndUpdateChecks(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{useMockCAD: true})
	for _, path := range []string{"/api/desktop/open-url", "/api/libraries/models/adopt", "/api/libraries/models/update"} {
		code, body := srv.postJSON(t, path, map[string]any{
			"url":    "https://github.com/slidercad/models",
			"commit": strings.Repeat("a", 40),
		})
		if code != http.StatusBadRequest || jsonStr(body, "code") != "desktop_unavailable" {
			t.Fatalf("%s = %d %v, want 400 desktop_unavailable", path, code, body)
		}
	}
	if _, resp := srv.getJSON(t, "/api/config"); resp["updates_check_enabled"] != false {
		t.Fatalf("updates_check_enabled should default to false in server mode: %v", resp)
	}
}
