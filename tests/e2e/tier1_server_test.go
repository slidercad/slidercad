//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

func extractConfigMap(t *testing.T, resp map[string]any) map[string]any {
	t.Helper()
	if cfg, ok := resp["config"].(map[string]any); ok {
		return cfg
	}
	return resp
}

// ---------- Area E: Config v1, Presets v1, <stem>.presets.json & Watcher (F8, F9, F10) ----------

func TestT1_F8_01_FreshGetConfigSchema(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	code, resp := srv.getJSON(t, "/api/config")
	if code != http.StatusOK {
		t.Fatalf("GET /api/config = %d: %v", code, resp)
	}
	if hasDesktop, ok := jsonBool(resp, "has_desktop"); !ok || hasDesktop {
		t.Fatalf("expected has_desktop=false in -tags server mode, got %v", resp["has_desktop"])
	}
	if strings.TrimSpace(jsonStr(resp, "os")) == "" {
		t.Fatalf("expected non-empty top-level 'os' field in GET /api/config: %v", resp)
	}
	cfg := extractConfigMap(t, resp)
	for _, key := range []string{
		"libraries", "python_path", "theme", "export_quality",
	} {
		if _, exists := cfg[key]; !exists {
			t.Fatalf("GET /api/config missing key %q in config: %v", key, cfg)
		}
	}
}

func TestT1_F8_02_PostConfigPersistenceAcrossRestart(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	code, _ := srv.postJSON(t, "/api/config", map[string]any{
		"libraries":          []map[string]string{},
		"python_path":        "",
		"export_dir":         srv.exportsDir,
		"onboarding_skipped": true,
		"editor_command":     "code",
		"slicer_command":     "orca-slicer",
		"export_quality":     "fine",
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/config = %d", code)
	}
	// A pin is keyed to the model file now, not to config.json, so pinning an undiscovered
	// model is refused rather than writing a stray config entry.
	dpCode, _ := srv.postJSON(t, encodeModelRoute("", "/api/models/", "lib/m", "/presets/preferred"), map[string]any{
		"key": "p1",
	})
	if dpCode == http.StatusOK {
		t.Fatalf("pinning a preset on an undiscovered model should not succeed, got %d", dpCode)
	}

	raw, err := os.ReadFile(srv.configPath)
	if err != nil {
		t.Fatalf("read config.json on disk: %v", err)
	}
	var onDisk map[string]any
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatalf("unmarshal config.json: %v", err)
	}

	srv2 := srv.restart(t, serverOpts{})
	_, after := srv2.getJSON(t, "/api/config")
	cfg := extractConfigMap(t, after)
	if skipped, _ := jsonBool(cfg, "onboarding_skipped"); !skipped {
		t.Fatalf("onboarding_skipped did not persist across restart: %v", cfg)
	}
	if jsonStr(cfg, "editor_command") != "code" || jsonStr(cfg, "slicer_command") != "orca-slicer" || jsonStr(cfg, "export_quality") != "fine" {
		t.Fatalf("UX config fields did not persist: %v", cfg)
	}
	if _, present := cfg["base_presets"]; present {
		t.Fatalf("config.json still carries base_presets: %v", cfg)
	}
}

func TestT1_F8_04_ConfigAtomicWriteConcurrency(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			payload, _ := json.Marshal(map[string]any{
				"libraries":      []map[string]string{},
				"export_dir":     srv.exportsDir,
				"editor_command": fmt.Sprintf("ed-%d", idx),
			})
			resp, raw, err := srv.doRaw(http.MethodPost, "/api/config", payload, nil, "")
			if err != nil {
				errs <- err
				return
			}
			if resp.StatusCode != http.StatusOK {
				errs <- fmt.Errorf("status %d: %s", resp.StatusCode, string(raw))
			}
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent POST /api/config failed: %v", err)
	}
	raw, err := os.ReadFile(srv.configPath)
	if err != nil {
		t.Fatal(err)
	}
	var parsed map[string]any
	if err := json.Unmarshal(raw, &parsed); err != nil {
		t.Fatalf("config.json corrupted after concurrent writes: %v\n%s", err, string(raw))
	}
}

func TestT1_F9_01_02_05_PresetSaveVerifyAndDelete(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"box/box.py": `from dataclasses import dataclass
import build123d as b3d

@dataclass
class BoxParams:
    width: float = 10.0

def create_box(params: BoxParams):
    return b3d.Box(params.width, 10.0, 10.0)
`,
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	// T1-F9-01: save library-scoped preset
	saveRoute := encodeModelRoute("", "/api/models/", "mylib/box", "/presets")
	code, saved := srv.postJSON(t, saveRoute, map[string]any{
		"label":       "Wide Box",
		"description": "25mm wide",
		"scope":       "library",
		"params":      map[string]any{"width": 25.0},
	})
	if code != http.StatusOK || !saved["ok"].(bool) {
		t.Fatalf("save preset failed (%d): %v", code, saved)
	}
	selectedKey := jsonStr(saved, "selected_key")
	if selectedKey == "" {
		t.Fatalf("missing selected_key in save preset response: %v", saved)
	}

	presetsPath := filepath.Join(libDir, "box", "presets.json")
	raw, err := os.ReadFile(presetsPath)
	if err != nil {
		t.Fatalf("read %s: %v", presetsPath, err)
	}
	var disk map[string]any
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatalf("unmarshal presets.json: %v", err)
	}
	presetsMap := jsonMap(t, disk["presets"], "disk.presets")
	if _, ok := presetsMap[selectedKey]; !ok {
		t.Fatalf("saved key %q missing from disk presets.json: %v", selectedKey, presetsMap)
	}

	// T1-F9-02: verification metadata on "base"
	verRoute := encodeModelRoute("", "/api/models/", "mylib/box", "/presets/base/verification")
	vCode, vResp := srv.requestJSON(t, http.MethodPut, verRoute, map[string]any{
		"scope":  "base",
		"status": "verified",
		"note":   "Printed cleanly in PETG",
	})
	if vCode != http.StatusOK || !vResp["ok"].(bool) {
		t.Fatalf("set base verification failed (%d): %v", vCode, vResp)
	}
	raw2, _ := os.ReadFile(presetsPath)
	var disk2 map[string]any
	_ = json.Unmarshal(raw2, &disk2)
	defEntry := jsonMap(t, disk2["base"], "disk.base")
	defVer := jsonMap(t, defEntry["verification"], "disk.base.verification")
	if jsonStr(defVer, "status") != "verified" || jsonStr(defVer, "note") != "Printed cleanly in PETG" {
		t.Fatalf("default verification mismatch on disk: %v", defVer)
	}

	// T1-F9-05: delete saved preset & verify v1 envelope remains intact
	delRoute := encodeModelRoute("", "/api/models/", "mylib/box", "/presets/"+selectedKey+"?scope=library")
	dCode, dResp := srv.requestJSON(t, http.MethodDelete, delRoute, nil)
	if dCode != http.StatusOK || !dResp["ok"].(bool) {
		t.Fatalf("delete preset failed (%d): %v", dCode, dResp)
	}
	raw3, _ := os.ReadFile(presetsPath)
	var disk3 map[string]any
	if err := json.Unmarshal(raw3, &disk3); err != nil {
		t.Fatal(err)
	}
	if p3, ok := disk3["presets"].(map[string]any); ok {
		if _, stillThere := p3[selectedKey]; stillThere {
			t.Fatalf("deleted preset %q still present on disk", selectedKey)
		}
	}

	// A user-scope pin lives outside the library, so it has to survive a restart on its own.
	pinKey := "tall_box"
	if code, resp := srv.postJSON(t, saveRoute, map[string]any{
		"label":  "Tall Box",
		"scope":  "library",
		"params": map[string]any{"width": 40.0},
	}); code != http.StatusOK || !resp["ok"].(bool) {
		t.Fatalf("save Tall Box preset failed (%d): %v", code, resp)
	} else {
		pinKey = jsonStr(resp, "selected_key")
	}
	if pinKey == "" {
		t.Fatal("Tall Box preset returned no selected_key, so the pin check below would be vacuous")
	}
	pinRoute := encodeModelRoute("", "/api/models/", "mylib/box", "/presets/preferred")
	if code, resp := srv.postJSON(t, pinRoute, map[string]any{"key": pinKey}); code != http.StatusOK {
		t.Fatalf("pin preset %q failed (%d): %v", pinKey, code, resp)
	} else if got := jsonStr(resp, "preferred_key"); got != pinKey {
		t.Fatalf("pin response preferred_key = %q, want %q", got, pinKey)
	}

	srv2 := srv.restart(t, serverOpts{useMockCAD: true})
	srv2.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")
	_, afterDetail := srv2.getJSON(t, encodeModelRoute("", "/api/models/", "mylib/box", ""))
	if got := jsonStr(afterDetail, "preferred_key"); got != pinKey {
		t.Fatalf("pin did not survive restart: preferred_key = %q, want %q", got, pinKey)
	}
}

func TestT1_F9_03_SharedFolderStemPresetsScoping(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"shared/alpha.py": "",
		"shared/beta.py":  "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	cA, rA := srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/shared/alpha", "/presets"), map[string]any{
		"label":  "Preset A",
		"scope":  "library",
		"params": map[string]any{"width": 42.0},
	})
	if cA != http.StatusOK || !rA["ok"].(bool) {
		t.Fatalf("save preset alpha failed (%d): %v", cA, rA)
	}
	cB, rB := srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/shared/beta", "/presets"), map[string]any{
		"label":  "Preset B",
		"scope":  "library",
		"params": map[string]any{"radius": 15.0},
	})
	if cB != http.StatusOK || !rB["ok"].(bool) {
		t.Fatalf("save preset beta failed (%d): %v", cB, rB)
	}

	alphaFile := filepath.Join(libDir, "shared", "alpha.presets.json")
	betaFile := filepath.Join(libDir, "shared", "beta.presets.json")
	if _, err := os.Stat(filepath.Join(libDir, "shared", "presets.json")); err == nil {
		t.Fatalf("shared folder should use <stem>.presets.json, not shared/presets.json")
	}
	rawA, err := os.ReadFile(alphaFile)
	if err != nil {
		t.Fatalf("missing %s: %v", alphaFile, err)
	}
	rawB, err := os.ReadFile(betaFile)
	if err != nil {
		t.Fatalf("missing %s: %v", betaFile, err)
	}
	if strings.Contains(string(rawA), "Preset B") || strings.Contains(string(rawB), "Preset A") {
		t.Fatalf("cross-contamination between alpha.presets.json and beta.presets.json")
	}
}

func TestT1_F9_04_UserScopedWindowsSafePresetFilenames(t *testing.T) {
	t.Parallel()
	modelSrc := `from dataclasses import dataclass
import build123d as b3d

@dataclass
class PartParams:
    size: float = 10.0

def create_part(params: PartParams):
    return b3d.Box(params.size, 10.0, 10.0)
`
	libDir := setupTempModelLib(t, map[string]string{
		"sub/part.py":   modelSrc,
		"other/part.py": modelSrc,
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "lib", "name": "Lib", "path": libDir}}, "")

	c1, r1 := srv.postJSON(t, encodeModelRoute("", "/api/models/", "lib/sub/part", "/presets"), map[string]any{
		"label":  "Sub Preset",
		"scope":  "user",
		"params": map[string]any{"size": 21.0},
	})
	if c1 != http.StatusOK || !r1["ok"].(bool) {
		t.Fatalf("save user preset 1 failed (%d): %v", c1, r1)
	}
	c2, r2 := srv.postJSON(t, encodeModelRoute("", "/api/models/", "lib/other/part", "/presets"), map[string]any{
		"label":  "Other Preset",
		"scope":  "user",
		"params": map[string]any{"size": 33.0},
	})
	if c2 != http.StatusOK || !r2["ok"].(bool) {
		t.Fatalf("save user preset 2 failed (%d): %v", c2, r2)
	}

	userLibDir := filepath.Join(srv.userConfigDir, "slidercad", "presets", "lib")
	entries, err := os.ReadDir(userLibDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", userLibDir, err)
	}
	pat := regexp.MustCompile(`^[a-zA-Z0-9._-]+--[0-9a-f]{8}\.json$`)
	var files []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		if !pat.MatchString(e.Name()) {
			t.Fatalf("user preset filename %q does not match <safe_slug>--<8hex>.json", e.Name())
		}
		files = append(files, e.Name())
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 non-colliding user preset files for lib/sub/part and lib/other/part, got %v", files)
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

def create_box(params: BoxParams):
    w = make_dim(params.size)
    return b3d.Box(w, 10.0, 10.0)
`,
		"components/helper.py": "def make_dim(v: float) -> float:\n    return v\n",
		"shared/alpha.py":      "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	sse := srv.connectSSE(t)
	sse.waitForEvent(t, 5*time.Second, func(e sseEvent) bool { return e.Event == "connected" })

	// T1-F10-04: writes in exports/ and __pycache__/ must NOT emit file-changed
	_ = os.MkdirAll(filepath.Join(libDir, "exports"), 0o755)
	_ = os.MkdirAll(filepath.Join(libDir, "__pycache__"), 0o755)
	_ = os.WriteFile(filepath.Join(libDir, "exports", "part.stl"), []byte("solid x\nendsolid x\n"), 0o644)
	_ = os.WriteFile(filepath.Join(libDir, "__pycache__", "box.cpython-314.pyc"), []byte("pyc"), 0o644)
	select {
	case evt := <-sse.events:
		if evt.Event == "file-changed" {
			t.Fatalf("unexpected file-changed event for ignored directory: %+v", evt)
		}
	case <-time.After(1200 * time.Millisecond):
	}

	// T1-F10-01: .py edit emits file-changed with id: <seq>
	boxFile := filepath.Join(libDir, "box", "box.py")
	origBox, _ := os.ReadFile(boxFile)
	_ = os.WriteFile(boxFile, append(origBox, []byte("\n# edit\n")...), 0o644)
	evt1 := sse.waitForEvent(t, 4*time.Second, func(e sseEvent) bool { return e.Event == "file-changed" })
	if evt1.ID == "" {
		t.Fatalf("file-changed SSE missing id: field: %+v", evt1)
	}

	// T1-F10-02: components/ edit triggers reload & reflected in render
	helperFile := filepath.Join(libDir, "components", "helper.py")
	_ = os.WriteFile(helperFile, []byte("def make_dim(v: float) -> float:\n    return v * 3.0\n"), 0o644)
	_ = sse.waitForEvent(t, 4*time.Second, func(e sseEvent) bool { return e.Event == "file-changed" })
	_, rResp := srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/box", "/render"), map[string]any{"params": map[string]any{"size": 10.0}})
	bb := jsonMap(t, rResp["bbox"], "bbox")
	if dx, _ := bb["dx"].(float64); dx != 30.0 {
		t.Fatalf("after components/helper.py edit, expected bbox dx=30, got %v", bb)
	}

	// T1-F10-03: presets.json and <stem>.presets.json edits emit presets-changed
	// These fixtures deliberately keep the retired schema_version key: a preset file that still
	// carries it must be read normally, with the unknown key ignored.
	_ = os.WriteFile(filepath.Join(libDir, "box", "presets.json"), []byte(`{"schema_version":1,"presets":{}}`), 0o644)
	_ = sse.waitForEvent(t, 4*time.Second, func(e sseEvent) bool { return e.Event == "presets-changed" })
	_ = os.WriteFile(filepath.Join(libDir, "shared", "alpha.presets.json"), []byte(`{"schema_version":1,"presets":{}}`), 0o644)
	_ = sse.waitForEvent(t, 4*time.Second, func(e sseEvent) bool { return e.Event == "presets-changed" })

	// T1-F10-06: so does an edit to the user's own presets, which are outside every library
	userDir := filepath.Join(srv.userConfigDir, "slidercad", "presets", "mylib")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	_ = os.WriteFile(filepath.Join(userDir, "box--00000000.json"), []byte(`{"model":"mylib/box","presets":{}}`), 0o644)
	_ = sse.waitForEvent(t, 4*time.Second, func(e sseEvent) bool { return e.Event == "presets-changed" })
}

// T1-F10-05: a file dropped into a read-only library is reported once, as a
// "readonly-library-changed" event naming the library and the file; the same drop into a
// writable library is not reported.
func TestT1_F10_05_ReadOnlyLibraryChangeSSE(t *testing.T) {
	t.Parallel()
	lockedDir := setupTempModelLib(t, map[string]string{"box/box.py": "x = 1\n"})
	mineDir := setupTempModelLib(t, map[string]string{"cup/cup.py": "x = 1\n"})
	srv := startServer(t, serverOpts{useMockCAD: true})
	code, resp := srv.postJSON(t, "/api/config", map[string]any{
		"libraries": []map[string]any{
			{"id": "locked", "name": "Locked Models", "path": lockedDir, "read_only": true},
			{"id": "mine", "name": "My Models", "path": mineDir},
		},
		"python_path": resolvePython(t),
		"export_dir":  srv.exportsDir,
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/config returned %d: %v", code, resp)
	}

	sse := srv.connectSSE(t)
	sse.waitForEvent(t, 5*time.Second, func(e sseEvent) bool { return e.Event == "connected" })

	_ = os.WriteFile(filepath.Join(mineDir, "extra.py"), []byte("y = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lockedDir, "clip.py"), []byte("y = 1\n"), 0o644)
	_ = os.WriteFile(filepath.Join(lockedDir, "box", "box.py"), []byte("x = 2\n"), 0o644)

	evt := sse.waitForEvent(t, 8*time.Second, func(e sseEvent) bool { return e.Event == "readonly-library-changed" })
	var payload struct {
		LibraryID   string `json:"library_id"`
		LibraryName string `json:"library_name"`
		Total       int    `json:"total"`
		Files       []struct {
			Path   string `json:"path"`
			Change string `json:"change"`
		} `json:"files"`
	}
	if err := json.Unmarshal([]byte(evt.Data), &payload); err != nil {
		t.Fatalf("decode %q: %v", evt.Data, err)
	}
	got := map[string]string{}
	for _, f := range payload.Files {
		got[f.Path] = f.Change
	}
	if payload.LibraryID != "locked" || payload.LibraryName != "Locked Models" || payload.Total != 2 ||
		got["clip.py"] != "added" || got["box/box.py"] != "modified" || len(got) != 2 {
		t.Fatalf("unexpected readonly-library-changed payload: %s", evt.Data)
	}

	// One event for the burst, and none for the writable library.
	deadline := time.After(2500 * time.Millisecond)
	for {
		select {
		case e := <-sse.events:
			if e.Event == "readonly-library-changed" {
				t.Fatalf("second readonly-library-changed event: %s", e.Data)
			}
		case <-deadline:
			return
		}
	}
}

// ---------- Area G: Supervision, Setup Hardening, Security Middleware, SSE & -tags server (F12, F13, F14) ----------

// A model's schema lists the keywords it computes with functions, and /dynamic answers them.
func TestT1_DynamicLimitsSchemaAndEvaluation(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"dynamic_limits.py":                "",
		"specs/hinge_screw/hinge_screw.py": "",
		"specs/hinge_screw/presets.json":   "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	code, detail := srv.getJSON(t, encodeModelRoute("", "/api/models/", "mylib/dynamic_limits", ""))
	if code != http.StatusOK {
		t.Fatalf("GET model = %d: %v", code, detail)
	}
	dynamicByPath := map[string][]any{}
	var autoScrew map[string]any
	for _, f := range jsonSlice(t, detail["fields"], "fields") {
		fm := jsonMap(t, f, "field")
		if d, ok := fm["dynamic"].([]any); ok {
			dynamicByPath[jsonStr(fm, "path")] = d
		}
		if jsonStr(fm, "path") == "auto_screw" {
			autoScrew = fm
		}
	}
	want := map[string]string{"width": "max", "count": "when", "screw": "compatible", "auto_screw": "preset"}
	if len(dynamicByPath) != len(want) {
		t.Fatalf("unexpected dynamic fields: %v", dynamicByPath)
	}
	for path, keyword := range want {
		if d := dynamicByPath[path]; len(d) != 1 || d[0] != keyword {
			t.Fatalf("field %s dynamic = %v, want [%s]", path, d, keyword)
		}
	}

	// Auto: a nullable spec group whose preset is chosen by the model, so it names none itself.
	if autoScrew == nil {
		t.Fatalf("auto_screw missing from schema fields: %v", detail["fields"])
	}
	if nullable, _ := jsonBool(autoScrew, "nullable"); !nullable {
		t.Fatalf("auto_screw nullable = %v, want true", autoScrew["nullable"])
	}
	if preset, present := autoScrew["component_preset"]; present {
		t.Fatalf("auto_screw component_preset = %v, want absent", preset)
	}

	hingeScrewPresets := map[string]any{
		"small": map[string]any{"head_diameter": 4.0, "length": 8.0},
		"wide":  map[string]any{"head_diameter": 9.0, "length": 12.0},
	}
	code, resp := srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/dynamic_limits", "/dynamic"), map[string]any{
		"params": map[string]any{
			"depth": 20.0, "width": 8.0, "solid": true, "count": 3, "ear_width": 6.0,
			"screw": map[string]any{"head_diameter": 4.0, "length": 8.0},
		},
		"spec_presets": map[string]any{
			"screw":      hingeScrewPresets,
			"auto_screw": hingeScrewPresets,
		},
	})
	if code != http.StatusOK {
		t.Fatalf("POST dynamic = %d: %v", code, resp)
	}
	if ok, _ := jsonBool(resp, "ok"); !ok {
		t.Fatalf("dynamic not ok: %v", resp)
	}
	fields := jsonMap(t, resp["fields"], "fields")
	if got := jsonMap(t, fields["width"], "width")["max"]; got != 10.0 {
		t.Fatalf("width max = %v, want 10", got)
	}
	if got, ok := jsonMap(t, fields["count"], "count")["when"].(bool); !ok || got {
		t.Fatalf("count when = %v, want false", fields["count"])
	}
	compatible := jsonMap(t, jsonMap(t, fields["screw"], "screw")["compatible"], "compatible")
	if len(compatible) != 1 || compatible["wide"] != "Head too wide for the hinge ear" {
		t.Fatalf("screw compatible = %v, want only wide with its reason", compatible)
	}

	if got := jsonMap(t, fields["auto_screw"], "auto_screw")["preset"]; got != "wide" {
		t.Fatalf("auto_screw preset = %v, want wide", got)
	}

	code, resp = srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/missing", "/dynamic"), map[string]any{"params": map[string]any{}})
	if code != http.StatusNotFound {
		t.Fatalf("POST dynamic for an unknown model = %d: %v", code, resp)
	}
}

func TestT1_F12_01_WorkerKillAutoRecovery(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	pids := srv.findWorkerPIDs(t)
	if len(pids) == 0 {
		t.Fatalf("expected running child Python worker PID")
	}
	for _, pid := range pids {
		_ = killProcess(pid)
	}
	time.Sleep(300 * time.Millisecond)

	mCode, mResp := srv.getJSON(t, "/api/models")
	if mCode != http.StatusOK || !mResp["ok"].(bool) {
		t.Fatalf("GET /api/models after worker SIGKILL failed (%d): %v", mCode, mResp)
	}
	rCode, rResp := srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/stdlib_dataclass", "/render"), map[string]any{"params": map[string]any{}})
	if rCode != http.StatusOK || !rResp["ok"].(bool) {
		t.Fatalf("render after worker SIGKILL failed (%d): %v", rCode, rResp)
	}
}

func TestT1_F12_02_CleanShutdownReapsWorker(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	pids := srv.findWorkerPIDs(t)
	if len(pids) == 0 {
		t.Fatalf("expected child worker PID before shutdown")
	}
	srv.stop()

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		anyAlive := false
		for _, pid := range pids {
			if isProcessAlive(pid) {
				anyAlive = true
				break
			}
		}
		if !anyAlive {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("worker PIDs %v still alive 5s after server SIGTERM", pids)
}

func TestT1_F12_03_CancelInfiniteLoopAndRecover(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"infinite_loop.py":    "",
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	loopDone := make(chan int, 1)
	go func() {
		b, _ := json.Marshal(map[string]any{"params": map[string]any{"loop": true}})
		resp, _, err := srv.doRaw(http.MethodPost, encodeModelRoute("", "/api/models/", "mylib/infinite_loop", "/render"), b, nil, "")
		if err != nil {
			loopDone <- -1
			return
		}
		loopDone <- resp.StatusCode
	}()

	time.Sleep(500 * time.Millisecond)
	cCode, cResp := srv.postJSON(t, "/api/render/cancel", map[string]any{})
	if cCode != http.StatusOK {
		t.Fatalf("POST /api/render/cancel = %d: %v", cCode, cResp)
	}

	select {
	case <-loopDone:
	case <-time.After(5 * time.Second):
		t.Fatalf("in-flight infinite-loop render did not unblock within 5s after cancel")
	}

	rCode, rResp := srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/stdlib_dataclass", "/render"), map[string]any{"params": map[string]any{}})
	if rCode != http.StatusOK || !rResp["ok"].(bool) {
		t.Fatalf("subsequent valid render after cancel failed (%d): %v", rCode, rResp)
	}
}

func TestT1_F12_05_InvalidPythonPathRecovery(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	sse := srv.connectSSE(t)
	sse.waitForEvent(t, 5*time.Second, func(e sseEvent) bool { return e.Event == "connected" })

	code, badResp := srv.postJSON(t, "/api/config", map[string]any{
		"libraries":   []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}},
		"python_path": "/nonexistent/python-missing-e2e",
		"export_dir":  srv.exportsDir,
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/config with bad python crashed or returned %d: %v", code, badResp)
	}
	if strings.TrimSpace(jsonStr(badResp, "worker_error")) == "" {
		t.Fatalf("expected non-empty worker_error for invalid python_path, got %v", badResp)
	}

	// Restore valid python_path and confirm recovery
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, resolvePython(t))
	rCode, rResp := srv.postJSON(t, encodeModelRoute("", "/api/models/", "mylib/stdlib_dataclass", "/render"), map[string]any{"params": map[string]any{}})
	if rCode != http.StatusOK || !rResp["ok"].(bool) {
		t.Fatalf("render after restoring valid python_path failed (%d): %v", rCode, rResp)
	}
}

func TestT1_F13_02_FreshServerConfigAndSetupProbe(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	code, cfg := srv.getJSON(t, "/api/config")
	if code != http.StatusOK {
		t.Fatalf("GET /api/config = %d: %v", code, cfg)
	}
	pCode, pResp := srv.postJSON(t, "/api/setup/probe", map[string]any{"library_roots": []string{}})
	if pCode != http.StatusOK {
		t.Fatalf("POST /api/setup/probe = %d: %v", pCode, pResp)
	}
}

func TestT1_F14_01_AllowedHostHeaders(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	hosts := []string{
		fmt.Sprintf("localhost:%d", srv.port),
		fmt.Sprintf("127.0.0.1:%d", srv.port),
		fmt.Sprintf("[::1]:%d", srv.port),
	}
	for _, h := range hosts {
		resp, raw, err := srv.doRaw(http.MethodGet, "/api/config", nil, nil, h)
		if err != nil {
			t.Fatalf("Host %q failed: %v", h, err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Host %q status = %d, want 200 (body: %s)", h, resp.StatusCode, string(raw))
		}
	}

	// Desktop-only internal host must be rejected with 403 on -tags server
	// (wails.localhost is verified against DesktopMiddleware in internal/server/handlers_test.go).
	for _, disallowed := range []string{"wails", fmt.Sprintf("wails:%d", srv.port)} {
		resp, raw, err := srv.doRaw(http.MethodGet, "/api/config", nil, nil, disallowed)
		if err != nil {
			t.Fatalf("Host %q failed: %v", disallowed, err)
		}
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("Host %q status = %d, want 403 (body: %s)", disallowed, resp.StatusCode, string(raw))
		}
	}
}

func TestT1_F14_02_CSPSecurityHeaders(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	for _, route := range []string{"/", "/api/config"} {
		resp, _, err := srv.doRaw(http.MethodGet, route, nil, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d", route, resp.StatusCode)
		}
		csp := resp.Header.Get("Content-Security-Policy")
		for _, directive := range []string{"default-src 'self'", "script-src 'self'", "object-src 'none'", "frame-ancestors 'none'"} {
			if !strings.Contains(csp, directive) {
				t.Fatalf("GET %s CSP %q missing %q", route, csp, directive)
			}
		}
	}
}

func TestT1_F14_03_StandardizedJSONErrorEnvelope(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	resp, raw, err := srv.doRaw(http.MethodGet, encodeModelRoute("", "/api/models/", "missing/part", ""), nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode < 400 || resp.StatusCode >= 500 {
		t.Fatalf("missing model status = %d, want 4xx (body: %s)", resp.StatusCode, string(raw))
	}
	if ct := resp.Header.Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Fatalf("error Content-Type = %q, want application/json", ct)
	}
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("error body not valid JSON: %v", err)
	}
	if ok, exists := jsonBool(body, "ok"); !exists || ok {
		t.Fatalf("expected ok=false in error envelope, got %v", body)
	}
	if strings.TrimSpace(jsonStr(body, "error")) == "" {
		t.Fatalf("expected non-empty error string in envelope: %v", body)
	}
}

func TestT1_F14_04_SSEIDs(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	sse := srv.connectSSE(t)
	sse.waitForEvent(t, 5*time.Second, func(e sseEvent) bool { return e.Event == "connected" })

	// Trigger file change and check id: <integer>
	pyFile := filepath.Join(libDir, "stdlib_dataclass.py")
	orig, _ := os.ReadFile(pyFile)
	_ = os.WriteFile(pyFile, append(orig, []byte("\n# sse-id-check\n")...), 0o644)
	evt := sse.waitForEvent(t, 4*time.Second, func(e sseEvent) bool { return e.Event == "file-changed" })
	if _, err := strconv.Atoi(evt.ID); err != nil {
		t.Fatalf("expected integer SSE id, got %q", evt.ID)
	}
}

func TestT1_F14_05_06_07_ServerModeDesktopDisabledAndDownload(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	// T1-F14-05: has_desktop: false
	_, cfgResp := srv.getJSON(t, "/api/config")
	if hd, ok := jsonBool(cfgResp, "has_desktop"); !ok || hd {
		t.Fatalf("expected has_desktop=false, got %v", cfgResp["has_desktop"])
	}

	// T1-F14-06: browser download export
	body, _ := json.Marshal(map[string]any{
		"params":  map[string]any{},
		"format":  "stl",
		"quality": "standard",
	})
	resp, raw, err := srv.doRaw(http.MethodPost, encodeModelRoute("", "/api/models/", "mylib/stdlib_dataclass", "/export"), body, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("browser export status = %d: %s", resp.StatusCode, string(raw))
	}
	cd := resp.Header.Get("Content-Disposition")
	if !strings.Contains(cd, "attachment") || !strings.Contains(cd, ".stl") {
		t.Fatalf("unexpected Content-Disposition: %q", cd)
	}
	if len(raw) == 0 {
		t.Fatalf("exported STL download was empty")
	}

	// T1-F14-07: desktop endpoints gated cleanly in -tags server
	for _, route := range []string{"/api/desktop/open-editor", "/api/desktop/reveal-file", "/api/desktop/open-slicer"} {
		payload, _ := json.Marshal(map[string]any{"path": filepath.Join(libDir, "stdlib_dataclass.py")})
		dResp, dRaw, dErr := srv.doRaw(http.MethodPost, route, payload, nil, "")
		if dErr != nil {
			t.Fatalf("%s failed: %v", route, dErr)
		}
		if dResp.StatusCode < 400 {
			t.Fatalf("%s in -tags server mode returned %d, want 4xx error envelope (body: %s)", route, dResp.StatusCode, string(dRaw))
		}
		var errEnv map[string]any
		if err := json.Unmarshal(dRaw, &errEnv); err != nil {
			t.Fatalf("%s did not return JSON error envelope: %v", route, err)
		}
		if ok, exists := jsonBool(errEnv, "ok"); !exists || ok {
			t.Fatalf("%s expected ok=false, got %v", route, errEnv)
		}
	}
}

func TestT1_F14_08_ScaffoldOfflineDemo(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{useMockCAD: true})
	target := filepath.Join(t.TempDir(), "offline_demo")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}

	code, resp := srv.postJSON(t, "/api/models/scaffold", map[string]any{
		"mode":       "demo",
		"target_dir": target,
	})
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
	rawPresets, _ := os.ReadFile(filepath.Join(target, "gridfinity_bin", "presets.json"))
	var pJSON map[string]any
	if err := json.Unmarshal(rawPresets, &pJSON); err != nil {
		t.Fatalf("scaffolded gridfinity_bin presets.json is not valid JSON: %s", string(rawPresets))
	}

	srv.configure(t, []map[string]string{{"id": "demo", "name": "Demo", "path": target}}, "")
	_, models := srv.getJSON(t, "/api/models")
	// The models sit at the library root, so the ID carries no folder segment.
	for _, want := range []string{
		"demo/gridfinity_bin",
		"demo/components/gridfinity_base",
		"demo/components/gridfinity_label_holder",
		"demo/components/gridfinity_stacking_lip",
	} {
		if !strings.Contains(fmt.Sprint(models["models"]), want) {
			t.Fatalf("scaffolded %s not discovered: %v", want, models)
		}
	}
}

func TestT1_F14_09_ScaffoldNewCustomModel(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{useMockCAD: true})
	target := filepath.Join(t.TempDir(), "custom_lib")
	if err := os.MkdirAll(target, 0o755); err != nil {
		t.Fatal(err)
	}
	srv.configure(t, []map[string]string{{"id": "custom", "name": "Custom", "path": target}}, "")

	code, resp := srv.postJSON(t, "/api/models/scaffold", map[string]any{
		"mode":       "new",
		"library_id": "custom",
		"name":       "my_bracket",
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/models/scaffold (new) = %d: %v", code, resp)
	}

	bracketPath := filepath.Join(target, "my_bracket", "my_bracket.py")
	rawBracket, err := os.ReadFile(bracketPath)
	if err != nil {
		t.Fatalf("new model scaffold missing my_bracket/my_bracket.py: %v", err)
	}
	if !strings.Contains(string(rawBracket), "from slidercad import") {
		t.Fatalf("scaffolded my_bracket.py does not import from slidercad:\n%s", string(rawBracket))
	}
	if _, err := os.Stat(filepath.Join(target, "utils", "params.py")); !os.IsNotExist(err) {
		t.Fatalf("new model scaffold should not vendor utils/params.py (err=%v)", err)
	}

	_, mResp := srv.getJSON(t, "/api/models")
	models := jsonSlice(t, mResp["models"], "models")
	found := false
	for _, item := range models {
		im := jsonMap(t, item, "m")
		parametric, _ := jsonBool(im, "parametric")
		if jsonStr(im, "id") == "custom/my_bracket" && parametric {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("custom/my_bracket not discovered as kind=parametric: %v", models)
	}
}

// Library downloads, in-place updates and opening links need a desktop, and
// automatic update checks stay off until someone asks for them.
func TestT1_F14_10_ServerModeGatesLibraryChangesAndUpdateChecks(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{useMockCAD: true})

	for _, route := range []string{"/api/desktop/open-url", "/api/libraries/models/adopt", "/api/libraries/models/update"} {
		payload, _ := json.Marshal(map[string]any{"url": "https://github.com/slidercad/models", "commit": strings.Repeat("a", 40)})
		resp, raw, err := srv.doRaw(http.MethodPost, route, payload, nil, "")
		if err != nil {
			t.Fatalf("%s failed: %v", route, err)
		}
		var env map[string]any
		if err := json.Unmarshal(raw, &env); err != nil {
			t.Fatalf("%s did not return a JSON error envelope: %v (%s)", route, err, string(raw))
		}
		if resp.StatusCode != http.StatusBadRequest || jsonStr(env, "code") != "desktop_unavailable" {
			t.Fatalf("%s = %d %v, want 400 desktop_unavailable", route, resp.StatusCode, env)
		}
	}

	_, cfgResp := srv.getJSON(t, "/api/config")
	if enabled, ok := jsonBool(cfgResp, "updates_check_enabled"); !ok || enabled {
		t.Fatalf("updates_check_enabled should default to false in server mode: %v", cfgResp)
	}
}
