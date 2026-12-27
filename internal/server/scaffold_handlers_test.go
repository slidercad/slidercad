package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

func TestScaffoldDemoAndNewModel(t *testing.T) {
	pyExe := findTestPython(t)
	srv := newTestServer(t, nil)

	// Configure python_path first so worker uses valid test Python
	initCfg := map[string]any{"python_path": pyExe}
	mustServe(t, srv, http.MethodPost, "/api/config", initCfg)

	// 1. Scaffold demo into fresh empty target dir
	demoDir := filepath.Join(t.TempDir(), "my-demo")
	demoBody := map[string]any{"mode": "demo", "target_dir": demoDir}
	rec := mustServe(t, srv, http.MethodPost, "/api/models/scaffold", demoBody)
	var demoResp struct {
		OK        bool   `json:"ok"`
		LibraryID string `json:"library_id"`
		ModelID   string `json:"model_id"`
	}
	decode(t, rec, &demoResp)
	if !demoResp.OK {
		t.Fatalf("unexpected demo scaffold resp: %s", rec.Body.String())
	}
	if demoResp.ModelID != demoResp.LibraryID+"/gridfinity_bin" {
		t.Fatalf("expected gridfinity_bin model_id, got %+v", demoResp)
	}
	for _, rel := range []string{
		"AGENTS.md",
		"gridfinity_bin/gridfinity_bin.py",
		"gridfinity_bin/presets.json",
		"gridfinity_bin/README.md",
		"components/gridfinity_base/__init__.py",
		"components/gridfinity_base/gridfinity_base.py",
		"components/gridfinity_base/presets.json",
		"components/gridfinity_label_holder/gridfinity_label_holder.py",
		"components/gridfinity_stacking_lip/gridfinity_stacking_lip.py",
	} {
		if _, err := os.Stat(filepath.Join(demoDir, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("missing scaffolded demo file %s: %v", rel, err)
		}
	}

	// Non-empty target dir returns 409 target_not_empty
	rec = serve(srv, http.MethodPost, "/api/models/scaffold", demoBody)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on non-empty demo target_dir, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 2. Scaffold new model validation + creation + conflict
	// "tests", "exports" and "build" are folders discovery skips at a library root, where new models go.
	for _, badName := range []string{"", "../escape", "bad/name", `bad\name`, "bad:name", ".hidden", "_private", "setup", "CON", "tests", "exports", "build"} {
		body, _ := json.Marshal(map[string]any{"mode": "new", "name": badName, "library_id": demoResp.LibraryID})
		rec = serve(srv, http.MethodPost, "/api/models/scaffold", body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid model name %q, got %d", badName, rec.Code)
		}
	}

	// Non-snake_case and test_* names preserve filename while generating valid Python identifiers
	for _, flexibleName := range []string{"TestParametricTemplate", "test_parametric_model", "cable-clip", "1U Shelf"} {
		body, _ := json.Marshal(map[string]any{
			"mode":       "new",
			"name":       flexibleName,
			"library_id": demoResp.LibraryID,
		})
		rec = mustServe(t, srv, http.MethodPost, "/api/models/scaffold", body)
		var flexResp struct {
			OK      bool   `json:"ok"`
			ModelID string `json:"model_id"`
		}
		decode(t, rec, &flexResp)
		if !flexResp.OK || flexResp.ModelID != demoResp.LibraryID+"/"+flexibleName {
			t.Fatalf("unexpected flexible scaffold resp for %q: %s", flexibleName, rec.Body.String())
		}
		mustServe(t, srv, http.MethodGet, modelPath(flexResp.ModelID), nil)
	}

	newBody := map[string]any{
		"mode":       "new",
		"name":       "cable_clip",
		"library_id": demoResp.LibraryID,
	}
	rec = mustServe(t, srv, http.MethodPost, "/api/models/scaffold", newBody)
	var newResp struct {
		OK      bool   `json:"ok"`
		ModelID string `json:"model_id"`
	}
	decode(t, rec, &newResp)
	if !newResp.OK || newResp.ModelID != demoResp.LibraryID+"/cable_clip" {
		t.Fatalf("unexpected new model scaffold resp: %s", rec.Body.String())
	}
	if _, err := os.Stat(filepath.Join(demoDir, "cable_clip", "cable_clip.py")); err != nil {
		t.Fatalf("expected a new model file: %v", err)
	}

	// Duplicate new model returns 409 model_exists
	rec = serve(srv, http.MethodPost, "/api/models/scaffold", newBody)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 on duplicate new model, got %d (%s)", rec.Code, rec.Body.String())
	}

	// New model is discovered and its schema loads cleanly
	mustServe(t, srv, http.MethodGet, modelPath(newResp.ModelID), nil)
}

func TestStarterModelSourceDeclarations(t *testing.T) {
	plain := buildStarterModelSource("clip", "model")
	// Library-author features have no place in someone's first model.
	for _, unwanted := range []string{"__role__", "group(", "export_filename", "EXPORT_STL", "EXPORT_STEP"} {
		if strings.Contains(plain, unwanted) {
			t.Errorf("starter model must not contain %s:\n%s", unwanted, plain)
		}
	}
	declared := buildStarterModelSource("clip", "component")
	if !strings.Contains(declared, "\n__role__ = \"component\"\n") {
		t.Errorf("missing __role__ in:\n%s", declared)
	}
}

func TestStarterModelSourceUsesReadableName(t *testing.T) {
	src := buildStarterModelSource("cable_clip", "model")
	for _, want := range []string{
		`"""Cable Clip — parametric build123d model."""`,
		"class CableClipParams:",
		"def create(params: CableClipParams):",
		`part.label = "Cable Clip"`,
	} {
		if !strings.Contains(src, want) {
			t.Errorf("starter source missing %q:\n%s", want, src)
		}
	}
}

func TestScaffoldRoleValidation(t *testing.T) {
	srv := newTestServer(t, nil)
	libDir := filepath.Join(t.TempDir(), "spec_lib")
	mkdir(t, libDir)
	cfg, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{Name: "Spec Lib", Path: libDir}}
		c.OnboardingCompleted = true
	})
	if err != nil {
		t.Fatal(err)
	}
	specLibID := cfg.Libraries[0].ID

	badBody := map[string]any{"mode": "new", "name": "clip", "role": "assembly"}
	rec := serve(srv, http.MethodPost, "/api/models/scaffold", badBody)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_role") {
		t.Fatalf("unknown role: got %d %s, want 400 invalid_role", rec.Code, rec.Body.String())
	}

	// Valid spec scaffold generates data-only @dataclass with __role__ = "spec"
	body := map[string]any{
		"mode":       "new",
		"name":       "extrusion_profile",
		"role":       "spec",
		"library_id": specLibID,
	}
	rec = serve(srv, http.MethodPost, "/api/models/scaffold", body)
	if rec.Code != http.StatusOK {
		t.Fatalf("spec scaffold got %d %s, want 200", rec.Code, rec.Body.String())
	}
	pyPath := filepath.Join(libDir, "extrusion_profile", "extrusion_profile.py")
	raw, err := os.ReadFile(pyPath)
	if err != nil {
		t.Fatalf("read scaffolded spec: %v", err)
	}
	src := string(raw)
	if !strings.Contains(src, `__role__ = "spec"`) || !strings.Contains(src, "class ExtrusionProfileParams:") {
		t.Fatalf("unexpected spec scaffold source:\n%s", src)
	}
	if strings.Contains(src, "def create(") || strings.Contains(src, "build123d") {
		t.Fatalf("spec scaffold must hold values only, got:\n%s", src)
	}
	if strings.Contains(src, "param(40") || strings.Contains(src, "param(\n        40") {
		t.Fatalf("spec scaffold fields must have no defaults, got:\n%s", src)
	}
	presetsRaw, err := os.ReadFile(filepath.Join(libDir, "extrusion_profile", "presets.json"))
	if err != nil {
		t.Fatalf("read scaffolded spec presets: %v", err)
	}
	var starter struct {
		Preferred string                    `json:"preferred"`
		Presets   map[string]map[string]any `json:"presets"`
	}
	if err := json.Unmarshal(presetsRaw, &starter); err != nil {
		t.Fatalf("scaffolded spec presets.json is not valid JSON: %v", err)
	}
	params, _ := starter.Presets[starter.Preferred]["params"].(map[string]any)
	if starter.Preferred == "" || len(params) != 2 {
		t.Fatalf("scaffolded spec needs one complete preferred preset, got %s", presetsRaw)
	}
}

func TestScaffoldRejectsSymlinks(t *testing.T) {
	srv := newTestServer(t, nil)
	base := t.TempDir()

	// 1. mode: "demo" rejects symlinked empty directory
	outsideEmpty := filepath.Join(base, "outside-empty")
	mkdir(t, outsideEmpty)
	symDemo := filepath.Join(base, "sym-demo")
	if err := os.Symlink(outsideEmpty, symDemo); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}

	demoBody := map[string]any{"mode": "demo", "target_dir": symDemo}
	rec := serve(srv, http.MethodPost, "/api/models/scaffold", demoBody)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for symlinked demo target_dir, got %d (%s)", rec.Code, rec.Body.String())
	}
	if entries, err := os.ReadDir(outsideEmpty); err != nil || len(entries) != 0 {
		t.Fatalf("expected outside directory to remain untouched, entries=%v err=%v", entries, err)
	}

	// 2. mode: "demo" rejects non-existent subdir under a symlinked parent
	nestedUnderSym := filepath.Join(symDemo, "nested_demo")
	nestedBody := map[string]any{"mode": "demo", "target_dir": nestedUnderSym}
	rec = serve(srv, http.MethodPost, "/api/models/scaffold", nestedBody)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for demo target under symlinked parent, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. mode: "new" rejects a symlinked model folder inside a configured library
	libDir := filepath.Join(base, "lib")
	outsideModels := filepath.Join(base, "outside-models")
	mkdir(t, libDir)
	mkdir(t, outsideModels)
	if err := os.Symlink(outsideModels, filepath.Join(libDir, "my_part")); err != nil {
		t.Fatal(err)
	}
	_, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
	})
	if err != nil {
		t.Fatal(err)
	}

	newBody := map[string]any{
		"mode":       "new",
		"library_id": "lib",
		"name":       "my_part",
	}
	rec = serve(srv, http.MethodPost, "/api/models/scaffold", newBody)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for a symlinked model folder in mode=new, got %d (%s)", rec.Code, rec.Body.String())
	}
	if entries, err := os.ReadDir(outsideModels); err != nil || len(entries) != 0 {
		t.Fatalf("expected outsideModels to remain empty, entries=%v err=%v", entries, err)
	}
}

func TestScaffoldIntoFolder(t *testing.T) {
	srv := newTestServer(t, nil)
	base := t.TempDir()
	libDir := filepath.Join(base, "lib")
	mkdir(t, filepath.Join(libDir, "parts", "clips"))
	writeTestFile(t, filepath.Join(libDir, "notes.txt"), "")
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
	})
	scaffold := func(folder string) *httptest.ResponseRecorder {
		body := map[string]any{"mode": "new", "library_id": "lib", "folder": folder, "name": "my_clip"}
		return serve(srv, http.MethodPost, "/api/models/scaffold", body)
	}

	rec := scaffold("parts/clips")
	var resp struct {
		ModelID string `json:"model_id"`
	}
	decode(t, rec, &resp)
	if rec.Code != http.StatusOK {
		t.Fatalf("scaffold into a folder = %d %s", rec.Code, rec.Body.String())
	}
	if resp.ModelID != "lib/parts/clips/my_clip" {
		t.Errorf("model_id = %q", resp.ModelID)
	}
	if _, err := os.Stat(filepath.Join(libDir, "parts", "clips", "my_clip", "my_clip.py")); err != nil {
		t.Error(err)
	}

	for _, folder := range []string{"..", "../outside", "parts/../../outside", base, "missing", "notes.txt"} {
		if rec := scaffold(folder); rec.Code != http.StatusBadRequest {
			t.Errorf("folder %q = %d, want 400", folder, rec.Code)
		}
	}
	if entries, _ := os.ReadDir(base); len(entries) != 1 {
		t.Errorf("something was created outside the library: %v", entries)
	}
}

func TestDefaultDemoTargetDirAndDemoScaffoldAppendsExistingLibraries(t *testing.T) {
	srv := newTestServer(t, nil)

	// Re-point home for deterministic Documents/slidercad/demo assertions
	home := setIsolatedTestEnv(t)

	// Without Documents -> <home>/slidercad/demo
	gotNoDocs, err := defaultDemoTargetDir()
	if err != nil {
		t.Fatalf("defaultDemoTargetDir (no Documents): %v", err)
	}
	wantNoDocs := filepath.Join(home, "slidercad", "demo")
	if gotNoDocs != wantNoDocs {
		t.Fatalf("defaultDemoTargetDir (no Documents) = %q, want %q", gotNoDocs, wantNoDocs)
	}

	// With Documents -> <home>/Documents/slidercad/demo
	docsDir := filepath.Join(home, "Documents")
	mkdir(t, docsDir)
	wantDemo1 := filepath.Join(docsDir, "slidercad", "demo")
	got1, err := defaultDemoTargetDir()
	if err != nil {
		t.Fatalf("defaultDemoTargetDir (with Documents): %v", err)
	}
	if got1 != wantDemo1 {
		t.Fatalf("defaultDemoTargetDir = %q, want %q", got1, wantDemo1)
	}

	// Seed an existing library first, then scaffold demo with default target_dir
	existingLib := filepath.Join(t.TempDir(), "existing-lib")
	mkdir(t, existingLib)
	serveLibraries(t, srv, config.Library{ID: "existing", Name: "Existing", Path: existingLib})

	rec := mustServe(t, srv, http.MethodPost, "/api/models/scaffold", `{"mode":"demo"}`)
	var demoResp struct {
		OK        bool           `json:"ok"`
		TargetDir string         `json:"target_dir"`
		LibraryID string         `json:"library_id"`
		ModelID   string         `json:"model_id"`
		Config    configResponse `json:"config"`
	}
	decode(t, rec, &demoResp)
	if !demoResp.OK {
		t.Fatalf("unexpected demo scaffold resp: %s", rec.Body.String())
	}
	if !config.SamePath(demoResp.TargetDir, wantDemo1) {
		t.Fatalf("demo target_dir = %q, want %q", demoResp.TargetDir, wantDemo1)
	}
	if len(demoResp.Config.Config.Libraries) != 2 {
		t.Fatalf("expected existing library preserved and demo appended (2 total), got %+v", demoResp.Config.Config.Libraries)
	}
	if !config.SamePath(demoResp.Config.Config.Libraries[0].Path, existingLib) {
		t.Fatalf("expected existing library first, got %+v", demoResp.Config.Config.Libraries)
	}
	if !config.SamePath(demoResp.Config.Config.Libraries[1].Path, wantDemo1) {
		t.Fatalf("expected demo library second, got %+v", demoResp.Config.Config.Libraries)
	}

	// Now that demo is non-empty, defaultDemoTargetDir increments to demo-2, then demo-3
	wantDemo2 := filepath.Join(docsDir, "slidercad", "demo-2")
	got2, err := defaultDemoTargetDir()
	if err != nil {
		t.Fatalf("defaultDemoTargetDir (second): %v", err)
	}
	if got2 != wantDemo2 {
		t.Fatalf("defaultDemoTargetDir (second) = %q, want %q", got2, wantDemo2)
	}

	mkdir(t, wantDemo2)
	writeTestFile(t, filepath.Join(wantDemo2, "keep.txt"), "x")
	wantDemo3 := filepath.Join(docsDir, "slidercad", "demo-3")
	got3, err := defaultDemoTargetDir()
	if err != nil {
		t.Fatalf("defaultDemoTargetDir (third): %v", err)
	}
	if got3 != wantDemo3 {
		t.Fatalf("defaultDemoTargetDir (third) = %q, want %q", got3, wantDemo3)
	}

	// Scaffolding demo into an already-configured empty library reuses its entry via config.SamePath
	emptyPreConfigured := filepath.Join(t.TempDir(), "PreConfiguredDemo")
	mkdir(t, emptyPreConfigured)
	_, err = srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = append(c.Libraries, config.Library{
			ID:   "preconf",
			Name: "PreConfigured",
			Path: emptyPreConfigured,
		})
	})
	if err != nil {
		t.Fatalf("Update config: %v", err)
	}
	targetForRequest := emptyPreConfigured
	if runtime.GOOS == "windows" {
		targetForRequest = strings.ToLower(emptyPreConfigured)
	}
	reuseBody := map[string]any{"mode": "demo", "target_dir": targetForRequest}
	rec = mustServe(t, srv, http.MethodPost, "/api/models/scaffold", reuseBody)
	var reuseResp struct {
		OK        bool           `json:"ok"`
		LibraryID string         `json:"library_id"`
		Config    configResponse `json:"config"`
	}
	decode(t, rec, &reuseResp)
	if !reuseResp.OK {
		t.Fatalf("unexpected reuse resp: %s", rec.Body.String())
	}
	if reuseResp.LibraryID != "preconf" {
		t.Fatalf("expected reused library_id 'preconf', got %q", reuseResp.LibraryID)
	}
	if len(reuseResp.Config.Config.Libraries) != 3 {
		t.Fatalf("expected no duplicate library entry (3 total), got %+v", reuseResp.Config.Config.Libraries)
	}
}

// The demo scaffold derives its opening model ID from demoEntryModelRel, so a rename inside
// examples/demo_library would otherwise hand the frontend an ID that discovery never reports.
func TestDemoEntryModelExistsInExamples(t *testing.T) {
	demoRoot := filepath.Join("..", "..", "examples", "demo_library")
	entry := filepath.Join(demoRoot, filepath.FromSlash(demoEntryModelRel))
	if _, err := os.Stat(entry); err != nil {
		t.Fatalf("demoEntryModelRel %q does not exist under %s: %v", demoEntryModelRel, demoRoot, err)
	}
	if filepath.Ext(demoEntryModelRel) != ".py" {
		t.Fatalf("demoEntryModelRel %q is not a Python file", demoEntryModelRel)
	}
}

func TestDefaultDemoTargetDirStopsWhenWorkspaceIsFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_DOCUMENTS_DIR", filepath.Join(home, "Documents"))
	mkdir(t, filepath.Join(home, "Documents"))
	writeTestFile(t, filepath.Join(home, "Documents", "slidercad"), "file")
	if _, err := defaultDemoTargetDir(); err == nil {
		t.Fatalf("expected error when workspace path is a regular file")
	}
}
