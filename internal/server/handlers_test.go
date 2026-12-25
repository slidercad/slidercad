package server

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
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

func TestWorkerSchemaNullableWhenAndExportFilename(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "demo_box")
	utilsDir := filepath.Join(projectDir, "utils")
	mkdir(t, modelDir)
	mkdir(t, utilsDir)
	// A helper with a create_* function opts out by declaring the role, not by living in
	// utils/: no directory name of the library's own excludes a file from discovery.
	writeTestFile(t, filepath.Join(utilsDir, "helper.py"), "__role__ = \"helper\"\ndef create_helper():\n    return None\n")

	modelSrc := `from dataclasses import dataclass, field
from typing import Literal, Optional

@dataclass
class CoreParams:
    """Core shape settings."""
    mode: Literal["round", "rect"] = "round"  # Developer note that should NOT become UI desc
    diameter: Optional[float] = field(
        default=None,
        metadata={
            "label": "Outer Diameter",
            "description": "Nominal diameter of round body",
            "unit": "mm",
            "min": 10.0,
            "max": 200.0,
            "step": 1.0,
            "when": {"mode": "round"},
        },
    )
    width: float = field(default=50.0, metadata={"when": {"mode": "rect"}})

@dataclass
class ExtraParams:
    """Optional extra feature."""
    enabled: Optional[bool] = None

@dataclass
class DemoBoxParams:
    core: CoreParams = field(default_factory=CoreParams)
    extra: ExtraParams = field(default_factory=ExtraParams)

def export_filename(params: DemoBoxParams) -> str:
    return f"demo_box_{params.core.mode}"

def create_demo_box(params: DemoBoxParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "demo_box.py"), modelSrc)
	presetsJSON := `{"base":{"label":"Bench Demo Box","description":"Standard benchtop enclosure"}}`
	writeTestFile(t, filepath.Join(modelDir, "presets.json"), presetsJSON)

	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)

	// Save project config to start worker
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// GET /api/models
	rec := serve(srv, http.MethodGet, "/api/models", nil)
	var listResp struct {
		OK     bool               `json:"ok"`
		Models []worker.ModelInfo `json:"models"`
	}
	decode(t, rec, &listResp)
	if !listResp.OK || len(listResp.Models) != 1 || listResp.Models[0].ID != "test-lib/models/demo_box" {
		t.Fatalf("unexpected models list: %+v", listResp)
	}

	// GET /api/models/test-lib%2Fdemo_box
	var modelResp struct {
		OK       bool                `json:"ok"`
		Fields   []worker.ParamField `json:"fields"`
		Defaults map[string]any      `json:"defaults"`
		Presets  []struct {
			Key         string `json:"key"`
			Label       string `json:"label"`
			Description string `json:"description"`
			Source      string `json:"source"`
		} `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, modelPath("test-lib/models/demo_box"), nil), &modelResp)
	if !modelResp.OK || len(modelResp.Fields) != 2 {
		t.Fatalf("unexpected schema response: %+v", modelResp)
	}
	if len(modelResp.Presets) != 1 || modelResp.Presets[0].Key != "base" || modelResp.Presets[0].Label != "Bench Demo Box" || modelResp.Presets[0].Description != "Standard benchtop enclosure" {
		t.Fatalf("expected custom base preset from presets.json, got %+v", modelResp.Presets)
	}
	coreGroup := modelResp.Fields[0]
	if coreGroup.Description != "Core shape settings." {
		t.Fatalf("expected nested docstring fallback, got %q", coreGroup.Description)
	}
	var modeField, diaField worker.ParamField
	for _, c := range coreGroup.Children {
		if c.Name == "mode" {
			modeField = c
		}
		if c.Name == "diameter" {
			diaField = c
		}
	}
	if modeField.Description != "" {
		t.Fatalf("expected inline comment not to leak into mode.description, got %q", modeField.Description)
	}
	if !diaField.Nullable {
		t.Fatalf("expected diameter.nullable=true")
	}
	if diaField.Label != "Outer Diameter" {
		t.Fatalf("expected diameter.label='Outer Diameter', got %q", diaField.Label)
	}
	if diaField.Description != "Nominal diameter of round body" {
		t.Fatalf("expected diameter.description='Nominal diameter of round body', got %q", diaField.Description)
	}
	if diaField.Unit != "mm" {
		t.Fatalf("expected diameter.unit='mm', got %q", diaField.Unit)
	}
	if diaField.When["mode"] != "round" {
		t.Fatalf("expected diameter.when.mode='round', got %+v", diaField.When)
	}

	extraGroup := modelResp.Fields[1]
	if extraGroup.Description != "Optional extra feature." {
		t.Fatalf("expected extra docstring fallback, got %q", extraGroup.Description)
	}
	if len(extraGroup.Children) != 1 || !extraGroup.Children[0].Nullable {
		t.Fatalf("expected extra.enabled nullable=true, got %+v", extraGroup.Children)
	}

	// Verify export_filename & default export dir via SaveFile
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/demo_box", "/export"), `{"format":"stl","params":{"core":{"mode":"rect"}}}`)
	if dialogs.lastSave != "demo_box_rect.stl" {
		t.Fatalf("expected SaveFile default filename 'demo_box_rect.stl', got %q", dialogs.lastSave)
	}
	wantDefaultExportDir := config.DefaultExportDir()
	if dialogs.lastSaveDir != wantDefaultExportDir {
		t.Fatalf("expected SaveFile defaultDir %q, got %q", wantDefaultExportDir, dialogs.lastSaveDir)
	}

	// Configure a custom export_dir and verify SaveFile uses it
	customExportDir := filepath.Join(t.TempDir(), "custom-exports")
	var customCfgResp configResponse
	decode(t, mustServe(t, srv, http.MethodPost, "/api/config", map[string]any{
		"libraries":   []config.Library{{ID: "test-lib", Name: "Test Lib", Path: projectDir}},
		"python_path": findTestPython(t),
		"export_dir":  customExportDir,
	}), &customCfgResp)
	if customCfgResp.Config.ExportDir != customExportDir {
		t.Fatalf("unexpected export_dir config response: %+v", customCfgResp)
	}

	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/demo_box", "/export"), `{"format":"step","params":{"core":{"mode":"round"}}}`)
	if dialogs.lastSaveDir != customExportDir {
		t.Fatalf("expected SaveFile custom defaultDir %q, got %q", customExportDir, dialogs.lastSaveDir)
	}
	if dialogs.lastSave != "demo_box_round.step" {
		t.Fatalf("expected SaveFile filename 'demo_box_round.step', got %q", dialogs.lastSave)
	}
}

func TestWorkerListCoercionAndEmptyStringHandling(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "list_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field
from typing import List, Optional

@dataclass
class SlotsParams:
    z_positions: Optional[List[float]] = None

@dataclass
class ListDemoParams:
    slots: SlotsParams = field(default_factory=SlotsParams)

def export_filename(params: ListDemoParams) -> str:
    if params.slots.z_positions is None:
        return "list_demo_auto"
    return "list_demo_" + "_".join(str(int(v)) for v in params.slots.z_positions)

def create_list_demo(params: ListDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "list_demo.py"), modelSrc)

	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// Empty string must coerce to None (not empty string)
	serve(srv, http.MethodPost, modelPath("test-lib/models/list_demo", "/export"), `{"format":"stl","params":{"slots":{"z_positions":""}}}`)
	if dialogs.lastSave != "list_demo_auto.stl" {
		t.Fatalf("expected empty string to coerce to None -> 'list_demo_auto.stl', got %q", dialogs.lastSave)
	}

	// Comma-separated string must coerce to List[float]
	serve(srv, http.MethodPost, modelPath("test-lib/models/list_demo", "/export"), `{"format":"stl","params":{"slots":{"z_positions":"10, 25.0, 40"}}}`)
	if dialogs.lastSave != "list_demo_10_25_40.stl" {
		t.Fatalf("expected CSV list coercion -> 'list_demo_10_25_40.stl', got %q", dialogs.lastSave)
	}

	// Verify warm reload picks up edited .py without restarting worker
	editedSrc := `from dataclasses import dataclass, field
from typing import List, Optional

@dataclass
class SlotsParams:
    z_positions: Optional[List[float]] = None

@dataclass
class ListDemoParams:
    slots: SlotsParams = field(default_factory=SlotsParams)

def export_filename(params: ListDemoParams) -> str:
    return "list_demo_reloaded"

def create_list_demo(params: ListDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "list_demo.py"), editedSrc)
	if err := srv.worker.Reload(t.Context()); err != nil {
		t.Fatalf("warm Reload failed: %v", err)
	}
	serve(srv, http.MethodPost, modelPath("test-lib/models/list_demo", "/export"), `{"format":"stl","params":{}}`)
	if dialogs.lastSave != "list_demo_reloaded.stl" {
		t.Fatalf("expected warm reload to update module -> 'list_demo_reloaded.stl', got %q", dialogs.lastSave)
	}
}

func TestPresetsPinDeleteAndSurgicalUpdateDefaults(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "clip_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field
from typing import Optional

BASE_GAP = 1.0

def param(default, **kwargs):
    return field(default=default, metadata=kwargs)

@dataclass
class CoreParams:
    """Core dimensions — UTF-8 check (°)."""
    thickness: float = param(
        12.0,
        description="Thickness — keep this comment intact",
        unit="mm",
    )
    angle: float = 95.0  # Opening angle in °
    label_text: str = "spools"
    enabled: bool = True
    override: Optional[float] = None
    computed_gap: float = BASE_GAP * 2.0

@dataclass
class ClipDemoParams:
    core: CoreParams = field(default_factory=CoreParams)

def create_clip_demo(params: ClipDemoParams):
    return None
`
	modelFile := filepath.Join(modelDir, "clip_demo.py")
	writeTestFile(t, modelFile, modelSrc)

	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// 1. Save a local preset, pin as preferred, promote to library, then delete
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets"), `{"label":"Thin Clip","description":"6mm","scope":"user","params":{"core":{"thickness":6.0,"angle":95.0}}}`)

	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets/preferred"), `{"key":"thin_clip"}`)

	// GET /api/models/test-lib%2Fclip_demo should return pinned preferred_key
	rec := serve(srv, http.MethodGet, modelPath("test-lib/models/clip_demo"), nil)
	var detailResp struct {
		OK           bool   `json:"ok"`
		PreferredKey string `json:"preferred_key"`
	}
	decode(t, rec, &detailResp)
	if !detailResp.OK || detailResp.PreferredKey != "thin_clip" {
		t.Fatalf("expected preferred_key='thin_clip', got %+v", detailResp)
	}

	// A new preset may not take a name in use: the user's preset is updated instead.
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets"), `{"label":"Thin Clip","scope":"library","params":{"core":{"thickness":6.0}}}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("POST preset with a taken name status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}

	// Save a library preset and pin it
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets"), `{"label":"Shared Clip","description":"6mm shared","scope":"library","params":{"core":{"thickness":6.0,"angle":95.0}}}`)
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets/preferred"), `{"key":"shared_clip"}`)

	// Rename pinned library preset and verify preferred pin follows the new key
	var renameResp struct {
		OK           bool   `json:"ok"`
		Key          string `json:"key"`
		PreferredKey string `json:"preferred_key"`
	}
	decode(t, mustServe(t, srv, http.MethodPatch, modelPath("test-lib/models/clip_demo", "/presets/shared_clip"), `{"scope":"library","label":"Slim Clip","description":"6mm renamed"}`), &renameResp)
	if !renameResp.OK || renameResp.Key != "slim_clip" || renameResp.PreferredKey != "slim_clip" {
		t.Fatalf("expected rename to migrate preferred pin to 'slim_clip', got %+v", renameResp)
	}

	// Delete library preset clears pinned preferred_key
	var delResp struct {
		OK           bool   `json:"ok"`
		PreferredKey string `json:"preferred_key"`
	}
	decode(t, mustServe(t, srv, http.MethodDelete, modelPath("test-lib/models/clip_demo", "/presets/slim_clip?scope=library"), nil), &delResp)
	if !delResp.OK || delResp.PreferredKey != "" {
		t.Fatalf("expected cleared preferred_key after delete, got %+v", delResp)
	}

	// 2. Fail-closed test: attempting to update only computed_gap (non-literal expression) must report unsupported and not write file
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":false,"params":{"core":{"computed_gap":5.0}}}`)
	var badResp worker.UpdateDefaultsResponse
	decode(t, rec, &badResp)
	if badResp.OK || len(badResp.Unsupported) != 1 || badResp.Unsupported[0].Path != "core.computed_gap" || badResp.Unsupported[0].ReasonCode != "non_literal_expression" || badResp.Unsupported[0].OwnerClass != "CoreParams" {
		t.Fatalf("expected fail-closed unsupported on core.computed_gap, got %+v", badResp)
	}
	afterBadBytes, _ := os.ReadFile(modelFile)
	if string(afterBadBytes) != modelSrc {
		t.Fatalf("file must remain untouched after failed update")
	}

	// 2b. Partial apply preview: mixed local literal + non-literal expression reports both
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":true,"params":{"core":{"thickness":8.0,"computed_gap":5.0}}}`)
	var mixedPreview worker.UpdateDefaultsResponse
	decode(t, rec, &mixedPreview)
	if !mixedPreview.OK || len(mixedPreview.Changes) != 1 || len(mixedPreview.Unsupported) != 1 {
		t.Fatalf("expected 1 local change + 1 unsupported in mixed preview, got %+v", mixedPreview)
	}

	// 3. Dry-run preview on safe literal changes
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":true,"params":{"core":{"thickness":10.5,"angle":110.0,"label_text":"prusa","enabled":false,"override":4.2}}}`)
	var previewResp worker.UpdateDefaultsResponse
	decode(t, rec, &previewResp)
	if !previewResp.OK || len(previewResp.Changes) != 5 || len(previewResp.Unsupported) != 0 || previewResp.SHA256 == "" {
		t.Fatalf("unexpected preview response: %+v", previewResp)
	}

	// 4. Missing expected_sha256 on non-dry-run must be rejected with 400
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":false,"params":{"core":{"thickness":10.5}}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when expected_sha256 is missing on dry_run=false, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. Stale SHA-256 must abort without modifying file
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":false,"expected_sha256":"deadbeef","params":{"core":{"thickness":10.5}}}`)
	var staleResp worker.UpdateDefaultsResponse
	decode(t, rec, &staleResp)
	if staleResp.OK {
		t.Fatalf("expected stale sha256 to fail, got %+v", staleResp)
	}

	// 6. Apply with matching SHA-256 and verify surgical edits + preserved comments + reloaded defaults
	applyPayload := map[string]any{
		"dry_run":           false,
		"expected_sha256":   previewResp.SHA256,
		"component_presets": map[string]string{"core": "base"},
		"params": map[string]any{
			"core": map[string]any{
				"thickness":  10.5,
				"angle":      110.0,
				"label_text": "prusa",
				"enabled":    false,
				"override":   4.2,
			},
		},
	}
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), applyPayload)
	var applyResp worker.UpdateDefaultsResponse
	decode(t, rec, &applyResp)
	if !applyResp.OK || applyResp.Updated != 5 {
		t.Fatalf("expected 5 updated defaults, got %+v", applyResp)
	}

	updatedBytes, err := os.ReadFile(modelFile)
	if err != nil {
		t.Fatalf("read updated model: %v", err)
	}
	updatedStr := string(updatedBytes)
	for _, mustContain := range []string{
		`description="Thickness — keep this comment intact"`,
		`# Opening angle in °`,
		`10.5,`,
		`angle: float = 110.0  # Opening angle in °`,
		`label_text: str = "prusa"`,
		`enabled: bool = False`,
		`override: Optional[float] = 4.2`,
		`computed_gap: float = BASE_GAP * 2.0`,
	} {
		if !bytes.Contains(updatedBytes, []byte(mustContain)) {
			t.Fatalf("updated file missing expected snippet %q\n--- file ---\n%s", mustContain, updatedStr)
		}
	}

	// Subsequent GET /api/models/test-lib%2Fclip_demo must reflect new canonical defaults immediately
	rec = serve(srv, http.MethodGet, modelPath("test-lib/models/clip_demo"), nil)
	var refreshed struct {
		OK       bool           `json:"ok"`
		Defaults map[string]any `json:"defaults"`
	}
	decode(t, rec, &refreshed)
	if !refreshed.OK {
		t.Fatalf("failed to fetch refreshed schema: %s", rec.Body.String())
	}
	coreDefaults := refreshed.Defaults["core"].(map[string]any)
	if coreDefaults["thickness"] != 10.5 || coreDefaults["angle"] != 110.0 || coreDefaults["label_text"] != "prusa" || coreDefaults["enabled"] != false || coreDefaults["override"] != 4.2 {
		t.Fatalf("refreshed defaults did not match updated values: %#v", coreDefaults)
	}
}

func TestWorkerStructuredAndScalarListSchema(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "cutout_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field
from typing import List, Literal, Optional

@dataclass
class CutoutItem:
    """Single notch definition."""
    leg: Literal["x", "y"] = field(default="x", metadata={"description": "Target leg"})
    length: float = field(default=40.0, metadata={"unit": "mm", "min": 1.0, "max": 200.0, "step": 1.0})
    depth: Optional[float] = field(default=None, metadata={"unit": "mm"})

@dataclass
class CutoutsParams:
    """Cutouts section."""
    enabled: bool = False
    items: List[CutoutItem] = field(
        default_factory=lambda: [CutoutItem(leg="x", length=42.0)],
        metadata={"description": "Configured cutouts", "item_label": "Cutout"},
    )
    offsets: Optional[List[float]] = field(
        default=None,
        metadata={"description": "Optional Z offsets", "item_label": "Offset", "unit": "mm", "step": 0.5},
    )

@dataclass
class CutoutDemoParams:
    cutouts: CutoutsParams = field(default_factory=CutoutsParams)

def export_filename(params: CutoutDemoParams) -> str:
    legs = "_".join(f"{c.leg}{int(c.length)}" for c in params.cutouts.items)
    return f"cutout_demo_{len(params.cutouts.items)}_{legs or 'none'}"

def create_cutout_demo(params: CutoutDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "cutout_demo.py"), modelSrc)

	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	rec := serve(srv, http.MethodGet, modelPath("test-lib/models/cutout_demo"), nil)
	var modelResp struct {
		OK       bool                `json:"ok"`
		Fields   []worker.ParamField `json:"fields"`
		Defaults map[string]any      `json:"defaults"`
	}
	decode(t, rec, &modelResp)
	if !modelResp.OK || len(modelResp.Fields) != 1 {
		t.Fatalf("unexpected schema response: %+v", modelResp)
	}

	var itemsField, offsetsField worker.ParamField
	for _, c := range modelResp.Fields[0].Children {
		if c.Name == "items" {
			itemsField = c
		}
		if c.Name == "offsets" {
			offsetsField = c
		}
	}

	if itemsField.Type != "list" || itemsField.Item == nil {
		t.Fatalf("expected items field type='list' with item schema, got %+v", itemsField)
	}
	if itemsField.Item.Type != "group" || itemsField.Item.Label != "Cutout" {
		t.Fatalf("expected structured item group labeled 'Cutout', got %+v", itemsField.Item)
	}
	if len(itemsField.Item.Children) != 3 {
		t.Fatalf("expected 3 item children, got %+v", itemsField.Item.Children)
	}
	if itemsField.Item.Children[0].Type != "enum" || len(itemsField.Item.Children[0].Choices) != 2 {
		t.Fatalf("expected leg enum child, got %+v", itemsField.Item.Children[0])
	}
	if itemsField.Item.Children[1].Unit != "mm" || itemsField.Item.Children[2].Nullable != true {
		t.Fatalf("unexpected item child metadata: %+v", itemsField.Item.Children)
	}

	if offsetsField.Type != "list" || !offsetsField.Nullable || offsetsField.Item == nil {
		t.Fatalf("expected nullable scalar list for offsets, got %+v", offsetsField)
	}
	if offsetsField.Item.Type != "float" || offsetsField.Item.Label != "Offset" || offsetsField.Item.Unit != "mm" {
		t.Fatalf("unexpected scalar item schema: %+v", offsetsField.Item)
	}

	// Verify structured list payload coercion (multiple items + empty list)
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/cutout_demo", "/export"), `{"format":"stl","params":{"cutouts":{"enabled":true,"items":[{"leg":"x","length":20},{"leg":"y","length":55,"depth":5}]}}}`)
	if dialogs.lastSave != "cutout_demo_2_x20_y55.stl" {
		t.Fatalf("expected structured list coercion -> 'cutout_demo_2_x20_y55.stl', got %q", dialogs.lastSave)
	}

	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/cutout_demo", "/export"), `{"format":"stl","params":{"cutouts":{"enabled":true,"items":[]}}}`)
	if dialogs.lastSave != "cutout_demo_0_none.stl" {
		t.Fatalf("expected empty list coercion -> 'cutout_demo_0_none.stl', got %q", dialogs.lastSave)
	}
}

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

func TestPresetVerificationHandlers(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "ver_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field

@dataclass
class CoreParams:
    width: float = 40.0

@dataclass
class VerDemoParams:
    core: CoreParams = field(default_factory=CoreParams)

def create_ver_demo(params: VerDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "ver_demo.py"), modelSrc)
	writeTestFile(t, filepath.Join(modelDir, "presets.json"), `{"base":{"label":"Standard Block","description":"40mm block"}}`)

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	type presetWire struct {
		Key          string `json:"key"`
		Label        string `json:"label"`
		Description  string `json:"description"`
		Source       string `json:"source"`
		Verification *struct {
			Status string `json:"status"`
			Note   string `json:"note"`
		} `json:"verification"`
	}

	// 1. Mark canonical base preset verified via PUT .../presets/base/verification
	var verResp struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/base/verification"), `{"scope":"base","status":"verified","note":"Printed in PETG, exact fit"}`), &verResp)
	if !verResp.OK || len(verResp.Presets) != 1 {
		t.Fatalf("unexpected base verification response: %+v", verResp)
	}
	if verResp.Presets[0].Verification == nil || verResp.Presets[0].Verification.Status != "verified" || verResp.Presets[0].Verification.Note != "Printed in PETG, exact fit" {
		t.Fatalf("expected verified base preset, got %+v", verResp.Presets[0])
	}

	// 2. Reject invalid verification status with 400
	rec := serve(srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/base/verification"), `{"scope":"base","status":"bogus","note":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Save a library preset, then verify it
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/ver_demo", "/presets"), `{"label":"Wide Block","description":"60mm","scope":"library","params":{"core":{"width":60.0}}}`)
	var saveResp struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/wide_block/verification"), `{"scope":"library","status":"usable","note":"Slightly tight on first layer"}`), &saveResp)
	if !saveResp.OK || len(saveResp.Presets) != 2 {
		t.Fatalf("unexpected save preset response: %+v", saveResp)
	}
	if saveResp.Presets[1].Verification == nil || saveResp.Presets[1].Verification.Status != "usable" {
		t.Fatalf("expected usable status on saved library preset, got %+v", saveResp.Presets[1])
	}

	// 4. Update saved library preset verification to unusable
	mustServe(t, srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/wide_block/verification"), `{"scope":"library","status":"unusable","note":"Interferes with bracket"}`)

	// 5. Updating Base metadata via PATCH .../presets/base must preserve canonical "base" verification
	mustServe(t, srv, http.MethodPatch, modelPath("test-lib/models/ver_demo", "/presets/base"), `{"scope":"base","label":"Refined Block","description":"40mm updated note","tags":["Block"]}`)

	rec = serve(srv, http.MethodGet, modelPath("test-lib/models/ver_demo", "/presets"), nil)
	var afterMeta struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, rec, &afterMeta)
	if !afterMeta.OK {
		t.Fatalf("GET presets after metadata update failed: %s", rec.Body.String())
	}
	if afterMeta.Presets[0].Label != "Refined Block" || afterMeta.Presets[0].Description != "40mm updated note" {
		t.Fatalf("expected updated Base label/description, got %+v", afterMeta.Presets[0])
	}
	if afterMeta.Presets[0].Verification == nil || afterMeta.Presets[0].Verification.Status != "verified" || afterMeta.Presets[0].Verification.Note != "Printed in PETG, exact fit" {
		t.Fatalf("expected metadata-only update to preserve verified status, got %+v", afterMeta.Presets[0].Verification)
	}

	// 6. Applying parameter update-defaults must downgrade canonical "base" status to unverified while preserving note
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/ver_demo", "/update-defaults"), `{"dry_run":true,"params":{"core":{"width":45.0}}}`)
	var previewResp worker.UpdateDefaultsResponse
	decode(t, rec, &previewResp)
	if !previewResp.OK {
		t.Fatalf("preview update-defaults failed: %s", rec.Body.String())
	}

	applyBody := map[string]any{
		"dry_run":         false,
		"expected_sha256": previewResp.SHA256,
		"params":          map[string]any{"core": map[string]any{"width": 45.0}},
	}
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/ver_demo", "/update-defaults"), applyBody)

	rec = serve(srv, http.MethodGet, modelPath("test-lib/models/ver_demo", "/presets"), nil)
	var afterUpdate struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, rec, &afterUpdate)
	if !afterUpdate.OK {
		t.Fatalf("GET presets failed: %s", rec.Body.String())
	}
	if afterUpdate.Presets[0].Verification == nil || afterUpdate.Presets[0].Verification.Status != "unverified" || afterUpdate.Presets[0].Verification.Note != "Printed in PETG, exact fit" {
		t.Fatalf("expected base verification downgraded to unverified with preserved note, got %+v", afterUpdate.Presets[0].Verification)
	}
	if afterUpdate.Presets[1].Verification == nil || afterUpdate.Presets[1].Verification.Status != "unusable" {
		t.Fatalf("expected library preset verification intact, got %+v", afterUpdate.Presets[1].Verification)
	}
}

func TestUpdatePresetKeepsItsKeyAndLayersTheUsersChanges(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "lid_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field

@dataclass
class CoreParams:
    diameter: float = 150.0

@dataclass
class LidDemoParams:
    core: CoreParams = field(default_factory=CoreParams)

def create_lid_demo(params: LidDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "lid_demo.py"), modelSrc)

	seedPresets := `{
  "presets": {
    "anchor_round_6_cup": {
      "label": "Anchor Hocking Round 6-Cup (1.5 qt)",
      "description": "Initial bowl",
      "params": {
        "core": {
          "diameter": 187.3
        }
      }
    }
  }
}
`
	writeTestFile(t, filepath.Join(modelDir, "presets.json"), seedPresets)

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// Pin the hand-keyed preset as preferred
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/lid_demo", "/presets/preferred"), `{"key":"anchor_round_6_cup"}`)

	type presetResp struct {
		OK          bool   `json:"ok"`
		SelectedKey string `json:"selected_key"`
		Presets     []struct {
			Key            string         `json:"key"`
			Description    string         `json:"description"`
			Source         string         `json:"source"`
			Params         map[string]any `json:"params"`
			UserLayer      map[string]any `json:"user_layer"`
			ResolvedParams map[string]any `json:"resolved_params"`
		} `json:"presets"`
	}
	send := func(method, path, body string, want int) presetResp {
		t.Helper()
		rec := serve(srv, method, modelPath("test-lib/models/lid_demo", path), body)
		if rec.Code != want {
			t.Fatalf("%s %s status = %d, want %d, body = %s", method, path, rec.Code, want, rec.Body.String())
		}
		var resp presetResp
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp
	}
	diameter := func(values map[string]any) any {
		core, _ := values["core"].(map[string]any)
		return core["diameter"]
	}

	// Updating the library preset keeps its key and description.
	resp := send(http.MethodPut, "/presets/anchor_round_6_cup", `{"scope":"library","params":{"core":{"diameter":186.2}}}`, http.StatusOK)
	if resp.SelectedKey != "anchor_round_6_cup" || len(resp.Presets) != 2 || resp.Presets[1].Description != "Initial bowl" ||
		diameter(resp.Presets[1].Params) != 186.2 {
		t.Fatalf("unexpected library update response: %+v", resp)
	}

	// The user's update is a layer on it, which the preset engine lays over the library's values.
	resp = send(http.MethodPut, "/presets/anchor_round_6_cup", `{"scope":"user","params":{"core":{"diameter":185.0}}}`, http.StatusOK)
	layered := resp.Presets[1]
	if layered.Source != "library" || diameter(layered.Params) != 186.2 || layered.UserLayer == nil ||
		diameter(layered.ResolvedParams) != 185.0 {
		t.Fatalf("expected the library preset with the user's layer, got %+v", layered)
	}

	// Reverting gives the library's values back; a second revert has nothing to drop.
	resp = send(http.MethodDelete, "/presets/anchor_round_6_cup/user-layer", "", http.StatusOK)
	if resp.Presets[1].UserLayer != nil || diameter(resp.Presets[1].ResolvedParams) != 186.2 {
		t.Fatalf("expected the library preset without a layer, got %+v", resp.Presets[1])
	}
	send(http.MethodDelete, "/presets/anchor_round_6_cup/user-layer", "", http.StatusNotFound)
	send(http.MethodPut, "/presets/missing", `{"scope":"user","params":{}}`, http.StatusNotFound)

	// Creating with the library preset's name is refused.
	send(http.MethodPost, "/presets", `{"label":"Anchor Hocking Round 6-Cup (1.5 qt)","scope":"user","params":{}}`, http.StatusConflict)

	// Saving with a distinct name creates a new preset
	var saveResp presetResp
	decode(t, mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/lid_demo", "/presets"), `{"label":"Anchor Hocking Round 6-Cup (Loose)","description":"Loose variant","scope":"library","params":{"core":{"diameter":188.0}}}`), &saveResp)
	if !saveResp.OK || saveResp.SelectedKey != "anchor_hocking_round_6_cup_loose" || len(saveResp.Presets) != 3 {
		t.Fatalf("expected 3 presets with new key, got %+v", saveResp)
	}

	// A preset of the user's own moves into the library under its key; the move happens once.
	send(http.MethodPost, "/presets", `{"label":"Wide Bowl","scope":"user","params":{"core":{"diameter":200.0}}}`, http.StatusOK)
	resp = send(http.MethodPost, "/presets/wide_bowl/move-to-library", "", http.StatusOK)
	moved := resp.Presets[len(resp.Presets)-1]
	if resp.SelectedKey != "wide_bowl" || moved.Key != "wide_bowl" || moved.Source != "library" || diameter(moved.ResolvedParams) != 200.0 {
		t.Fatalf("expected wide_bowl as a library preset, got %+v", resp)
	}
	send(http.MethodPost, "/presets/wide_bowl/move-to-library", "", http.StatusNotFound)
}

func TestMultiLibraryNestedFoldersIsolationAndExports(t *testing.T) {
	base := t.TempDir()
	libA := filepath.Join(base, "repos", "code-cad")
	libB := filepath.Join(base, "downloads", "code-cad")
	missingLib := filepath.Join(base, "offline", "unplugged")

	for _, dir := range []string{
		filepath.Join(libA, "components"),
		filepath.Join(libA, "models", "c_clip"),
		filepath.Join(libA, "models", "gridfinity", "bin"),
		filepath.Join(libA, "models", "gridfinity", "spacers"),
	} {
		mkdir(t, dir)
	}
	writeTestFile(t, filepath.Join(libA, "components", "tag.py"), "TAG = 'lib_a'\n")
	clipSrc := `from dataclasses import dataclass
from components.tag import TAG

@dataclass
class CClipParams:
    width: float = 10.0

def export_filename(params: CClipParams) -> str:
    return f"c_clip_{TAG}_{int(params.width)}"

def create_c_clip(params: CClipParams):
    return None
`
	writeTestFile(t, filepath.Join(libA, "models", "c_clip", "c_clip.py"), clipSrc)
	writeTestFile(t, filepath.Join(libA, "root_part.py"), "def create_root_part(): return None\n")
	writeTestFile(t, filepath.Join(libA, "models", "gridfinity", "bin", "bin.py"), "def create_bin(): return None\n")
	writeTestFile(t, filepath.Join(libA, "models", "gridfinity", "spacers", "corner.py"), "def create_corner(): return None\n")

	for _, dir := range []string{
		filepath.Join(libB, "components"),
		filepath.Join(libB, "models", "c_clip"),
	} {
		mkdir(t, dir)
	}
	writeTestFile(t, filepath.Join(libB, "components", "tag.py"), "TAG = 'lib_b'\n")
	writeTestFile(t, filepath.Join(libB, "models", "c_clip", "c_clip.py"), clipSrc)

	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)

	cfgResp := serveLibraries(t, srv,
		config.Library{Path: libA},
		config.Library{Path: libB},
		config.Library{ID: "offline", Name: "Offline", Path: missingLib},
	)
	if len(cfgResp.Config.Libraries) != 3 {
		t.Fatalf("expected 3 libraries, got %+v", cfgResp.Config.Libraries)
	}
	libAID := cfgResp.Config.Libraries[0].ID
	libBID := cfgResp.Config.Libraries[1].ID
	if libAID == libBID {
		t.Fatalf("expected distinct IDs for same-named folders, got %+v", cfgResp.Config.Libraries)
	}

	rec := serve(srv, http.MethodGet, "/api/models", nil)
	var listResp struct {
		OK            bool               `json:"ok"`
		Models        []worker.ModelInfo `json:"models"`
		LibraryErrors map[string]string  `json:"library_errors"`
	}
	decode(t, rec, &listResp)
	if !listResp.OK || len(listResp.Models) != 5 {
		t.Fatalf("expected 5 discovered models across 2 valid libs, got %+v", listResp)
	}
	if listResp.LibraryErrors["offline"] == "" {
		t.Fatalf("expected library_errors entry for missing 'offline' library, got %+v", listResp.LibraryErrors)
	}

	byID := map[string]worker.ModelInfo{}
	for _, m := range listResp.Models {
		byID[m.ID] = m
	}

	rootPart, ok := byID[libAID+"/root_part"]
	if !ok || len(rootPart.Folders) != 0 || rootPart.LocalID != "root_part" {
		t.Fatalf("unexpected root_part metadata: %+v", rootPart)
	}
	binModel, ok := byID[libAID+"/models/gridfinity/bin"]
	if !ok || len(binModel.Folders) != 2 || binModel.Folders[1] != "gridfinity" || binModel.FolderLabels[1] != "Gridfinity" || binModel.LocalID != "models/gridfinity/bin" {
		t.Fatalf("unexpected nested canonical bin metadata: %+v", binModel)
	}
	cornerModel, ok := byID[libAID+"/models/gridfinity/spacers/corner"]
	if !ok || len(cornerModel.Folders) != 3 || cornerModel.LocalID != "models/gridfinity/spacers/corner" {
		t.Fatalf("unexpected deep corner metadata: %+v", cornerModel)
	}

	// Verify %2F nested model schema routing works cleanly
	mustServe(t, srv, http.MethodGet, modelPath(libAID+"/models/gridfinity/spacers/corner"), nil)

	// Verify per-library components/ import isolation AND the shared default export folder
	rec = serve(srv, http.MethodPost, modelPath(libAID+"/models/c_clip", "/export"), `{"format":"stl","params":{"width":12}}`)
	if dialogs.lastSave != "c_clip_lib_a_12.stl" || dialogs.lastSaveDir != config.DefaultExportDir() {
		t.Fatalf("lib A export mismatch: file=%q dir=%q", dialogs.lastSave, dialogs.lastSaveDir)
	}

	rec = serve(srv, http.MethodPost, modelPath(libBID+"/models/c_clip", "/export"), `{"format":"stl","params":{"width":14}}`)
	if dialogs.lastSave != "c_clip_lib_b_14.stl" || dialogs.lastSaveDir != config.DefaultExportDir() {
		t.Fatalf("lib B export mismatch (components isolation failed?): file=%q dir=%q", dialogs.lastSave, dialogs.lastSaveDir)
	}

	rec = serve(srv, http.MethodPost, modelPath(libAID+"/models/c_clip", "/export"), `{"format":"stl","params":{"width":16}}`)
	if dialogs.lastSave != "c_clip_lib_a_16.stl" || dialogs.lastSaveDir != config.DefaultExportDir() {
		t.Fatalf("lib A second export mismatch: file=%q dir=%q", dialogs.lastSave, dialogs.lastSaveDir)
	}
}

func TestSecurityMiddleware(t *testing.T) {
	srv := newTestServer(t, nil)
	staticNext := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("static"))
	})
	desktop, server := srv.DesktopMiddleware(staticNext), srv.ServerMiddleware(staticNext)

	// send makes a request with a host and headers of its own; an empty header is left out.
	send := func(handler http.Handler, method, target, host string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(`{"theme":"light"}`))
		req.Host = host
		for name, value := range headers {
			if value != "" {
				req.Header.Set(name, value)
			}
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	const appearance = "/api/config/appearance"
	jsonFrom := func(header, value string) map[string]string {
		return map[string]string{"Content-Type": "application/json", header: value}
	}

	// 1. Disallowed Host rejected with 403
	for _, badHost := range []string{"evil.com", "evil.com:8080", "192.168.1.50:8080", "wails", ""} {
		rec := send(server, http.MethodGet, "/api/config", badHost, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for Host=%q, got %d", badHost, rec.Code)
		}
		if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("expected security headers even on 403 response, got %v", rec.Header())
		}
	}

	// Allowed hosts
	for _, okHost := range []string{"localhost", "localhost:8080", "127.0.0.1:9000", "[::1]", "[::1]:8080", "wails.localhost"} {
		if rec := send(server, http.MethodGet, "/api/config", okHost, nil); rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for Host=%q, got %d (%s)", okHost, rec.Code, rec.Body.String())
		}
	}

	// SLIDERCAD_ALLOWED_HOSTS support
	t.Setenv("SLIDERCAD_ALLOWED_HOSTS", "cad.local, 10.0.0.5")
	if rec := send(server, http.MethodGet, "/api/config", "cad.local:8443", nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for SLIDERCAD_ALLOWED_HOSTS host, got %d", rec.Code)
	}

	// Wails' internal host and origin are allowed in the desktop app only.
	fromWails := jsonFrom("Origin", "wails://wails")
	if rec := send(desktop, http.MethodPost, appearance, "wails", fromWails); rec.Code != http.StatusNoContent {
		t.Fatalf("expected DesktopMiddleware to allow wails host+origin, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := send(server, http.MethodPost, appearance, "wails", fromWails); rec.Code != http.StatusForbidden {
		t.Fatalf("expected ServerMiddleware to reject Host: wails, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := send(server, http.MethodPost, appearance, "localhost", fromWails); rec.Code != http.StatusForbidden {
		t.Fatalf("expected ServerMiddleware to reject Origin: wails://wails, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Static assets get the security headers too, and may be cached.
	rec := send(desktop, http.MethodGet, "/index.html", "wails.localhost", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "static" {
		t.Fatalf("expected the static asset, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Security-Policy") != cspPolicy {
		t.Fatalf("unexpected CSP header: %q", rec.Header().Get("Content-Security-Policy"))
	}
	if rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("unexpected Referrer-Policy: %q", rec.Header().Get("Referrer-Policy"))
	}
	if rec.Header().Get("Cache-Control") != "" {
		t.Fatalf("did not expect no-store Cache-Control on static asset, got %q", rec.Header().Get("Cache-Control"))
	}

	// /api/* gets Cache-Control: no-store
	rec = send(server, http.MethodGet, "/api/config", "localhost", nil)
	if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("expected no-store Cache-Control on /api/config, got %q", rec.Header().Get("Cache-Control"))
	}

	// Cross-site Sec-Fetch-Site & Origin checks on mutating methods
	for _, site := range []string{"cross-site", "same-site"} {
		if rec := send(server, http.MethodPost, appearance, "localhost", jsonFrom("Sec-Fetch-Site", site)); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for Sec-Fetch-Site=%q, got %d", site, rec.Code)
		}
	}
	for _, badOrigin := range []string{"null", "https://evil.example", "wails://wails", "file://"} {
		if rec := send(server, http.MethodPost, appearance, "localhost", jsonFrom("Origin", badOrigin)); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for Origin=%q, got %d", badOrigin, rec.Code)
		}
	}
	rec = send(server, http.MethodDelete, modelPath("test/m", "/presets/foo"), "localhost", map[string]string{"Origin": "https://attacker.test"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-site DELETE, got %d", rec.Code)
	}

	// Missing or wrong Content-Type on POST/PUT/PATCH -> 415
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		for _, contentType := range []string{"", "text/plain"} {
			rec := send(server, method, appearance, "localhost", map[string]string{"Content-Type": contentType})
			if rec.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("expected 415 on %s with Content-Type %q, got %d", method, contentType, rec.Code)
			}
		}
	}

	// Oversized JSON body (>2 MiB) -> 413 body_too_large
	huge := `{"theme":"` + strings.Repeat("a", (2<<20)+1024) + `"}`
	if resp := serveJSON(t, srv, http.MethodPost, appearance, huge, http.StatusRequestEntityTooLarge); resp["ok"] != false || resp["code"] != "body_too_large" {
		t.Fatalf("unexpected 413 envelope: %v", resp)
	}
}

func TestModelIDValidationAndStrictPresetsError(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "bad_presets")
	mkdir(t, modelDir)
	writeTestFile(t, filepath.Join(modelDir, "bad_presets.py"), "def create_bad_presets(): return None\n")
	corruptJSON := "{not valid json"
	presetsFile := filepath.Join(modelDir, "presets.json")
	writeTestFile(t, presetsFile, corruptJSON)

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv, config.Library{ID: "lib", Name: "Lib", Path: projectDir})

	// Invalid modelIDs rejected with 400 invalid_model_id
	for _, badID := range []string{"single", "lib/..", "../secret", "lib/sub/../x", "lib:part", "lib\\part", "lib/bad\x07id"} {
		rec := serve(srv, http.MethodGet, modelPath(badID), nil)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for invalid modelID %q, got %d (%s)", badID, rec.Code, rec.Body.String())
		}
	}

	// Malformed presets.json returns 422 invalid_presets_file and is preserved untouched on disk
	for _, endpoint := range []string{modelPath("lib/models/bad_presets"), modelPath("lib/models/bad_presets", "/presets")} {
		rec := serve(srv, http.MethodGet, endpoint, nil)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("expected 422 on %s with malformed presets.json, got %d (%s)", endpoint, rec.Code, rec.Body.String())
		}
	}
	diskBytes, err := os.ReadFile(presetsFile)
	if err != nil || string(diskBytes) != corruptJSON {
		t.Fatalf("expected malformed presets.json to remain untouched, got %q (err=%v)", string(diskBytes), err)
	}
}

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

func TestCloseEventStreamsLetsTheServerStop(t *testing.T) {
	srv := newTestServer(t, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := ts.Client().Get(ts.URL + "/events")
	if err != nil {
		t.Fatalf("connect /events: %v", err)
	}
	defer resp.Body.Close()

	srv.CloseEventStreams()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ts.Config.Shutdown(ctx); err != nil {
		t.Fatalf("the server still waits for the event stream: %v", err)
	}
}

func TestSSEKeepsControlEventsUnderALogBurst(t *testing.T) {
	srv := newTestServer(t, nil)
	srv.sseKeepaliveTimeout = 30 * time.Millisecond
	events, keepalives := readEvents(t, srv)

	first := waitConnected(t, events)
	prevID, err := strconv.Atoi(first.id)
	if err != nil {
		t.Fatalf("unexpected initial SSE frame: %+v", first)
	}
	select {
	case <-keepalives:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE keepalive")
	}

	// Flood 500 setup-log lines, then send critical control events
	for i := range 500 {
		srv.broadcastSSE("setup-log", map[string]any{"line": i})
	}
	srv.broadcastSSE("setup-progress", map[string]string{"stage": "done"})
	srv.broadcastSSE("file-changed", map[string]string{"path": "/tmp/box.py"})
	srv.broadcastSSE("worker-error", map[string]string{"error": "boom"})

	seen := map[string]int{}
	deadline := time.After(3 * time.Second)
	for seen["setup-progress"] == 0 || seen["file-changed"] == 0 || seen["worker-error"] == 0 {
		select {
		case f := <-events:
			id, err := strconv.Atoi(f.id)
			if err != nil || id <= prevID {
				t.Fatalf("expected strictly increasing SSE id > %d, got %q (frame %+v)", prevID, f.id, f)
			}
			prevID = id
			seen[f.event]++
		case <-deadline:
			t.Fatalf("dropped control events under log burst; seen=%v", seen)
		}
	}
}

func TestWorkerCrashIsBroadcast(t *testing.T) {
	// This worker answers any GET and dies shortly after it is ready.
	crashWorker := `
import os, socketserver, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

class Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def do_GET(self):
        self.send_response(200)
        self.end_headers()

srv = Server(("127.0.0.1", 0), Handler)
print(f"READY {srv.server_address[1]}", flush=True)
threading.Timer(0.15, lambda: os._exit(1)).start()
srv.serve_forever()
`
	py := findTestPython(t)
	mgr := worker.NewManager(workertest.StubFS(crashWorker))
	srv := New(newTestServer(t, nil).cfgStore, mgr, nil)
	t.Cleanup(srv.Shutdown)
	events, _ := readEvents(t, srv)

	if err := mgr.Start(py, nil); err != nil {
		t.Fatalf("start crash worker: %v", err)
	}
	if f := waitForEvent(t, events, "worker-error"); !strings.Contains(f.data, "exited unexpectedly") {
		t.Fatalf("worker-error after an unexpected exit = %q", f.data)
	}
}

func TestDynamicRelaysWorkerAnswers(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	// Echoes the request body for lib/echo so the test sees what the worker was sent.
	stubWorker := `
import json, os, socketserver
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOKEN = os.environ.get("SLIDERCAD_WORKER_TOKEN", "")

class _Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class H(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def _send(self, obj, code=200):
        b = json.dumps(obj, separators=(",", ":")).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_GET(self):
        if self.headers.get("Authorization") != f"Bearer {TOKEN}": return self._send({"ok": False}, 401)
        if self.path == "/health": return self._send({"ok": True})
        if self.path == "/models": return self._send({"ok": True, "models": []})
        self._send({"ok": False}, 404)
    def do_POST(self):
        if self.headers.get("Authorization") != f"Bearer {TOKEN}": return self._send({"ok": False}, 401)
        n = int(self.headers.get("Content-Length", "0") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        if self.path == "/configure": return self._send({"ok": True, "models": [], "library_errors": {}})
        if self.path == "/models/lib%2Fecho/dynamic":
            return self._send({"ok": True, "fields": {"w": {"max": 9.1}}, "echo": body})
        if self.path == "/models/lib%2Fbroken/dynamic":
            return self._send({"ok": False, "error": "SyntaxError: bad", "traceback": "tb line 1"}, 422)
        if self.path == "/models/lib%2Fcrash/dynamic":
            return self._send({"ok": False, "error": "boom"}, 500)
        if self.path == "/models/lib%2Fbad/dynamic":
            return self._send({"ok": False, "error": "spec_presets must be an object"}, 400)
        if self.path == "/models/lib%2Fodd/dynamic":
            return self._send({"ok": False, "error": "odd"}, 418)
        self._send({"ok": False, "error": "Unknown model: missing"}, 404)

srv = _Server(("127.0.0.1", 0), H)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`
	mgr := worker.NewManager(workertest.StubFS(stubWorker))
	srv := New(cfgStore, mgr, nil)
	t.Cleanup(func() { srv.Shutdown() })

	libDir := t.TempDir()
	if _, err := cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
	}); err != nil {
		t.Fatal(err)
	}

	post := func(id, body string) *httptest.ResponseRecorder {
		return serve(srv, http.MethodPost, modelPath(id, "/dynamic"), body)
	}

	rec := post("lib/echo", `{"params":{"a":1},"spec_presets":{"screw":{"m5":{"d":5}}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("200 relay status = %d (%s)", rec.Code, rec.Body.String())
	}
	var ok struct {
		Fields map[string]map[string]float64 `json:"fields"`
		Echo   struct {
			Params      map[string]any `json:"params"`
			SpecPresets map[string]any `json:"spec_presets"`
		} `json:"echo"`
	}
	decode(t, rec, &ok)
	if ok.Fields["w"]["max"] != 9.1 {
		t.Fatalf("worker body was not relayed unchanged: %s", rec.Body.String())
	}
	if ok.Echo.Params["a"] != 1.0 || ok.Echo.SpecPresets["screw"] == nil {
		t.Fatalf("worker did not get params and spec_presets: %s", rec.Body.String())
	}

	// Both request keys are optional: the worker still gets objects.
	rec = post("lib/echo", `{}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"echo":{"params":{},"spec_presets":{}}`)) {
		t.Fatalf("empty request should send empty objects: %d %s", rec.Code, rec.Body.String())
	}

	cases := []struct {
		id     string
		status int
		code   string
	}{
		{"lib/missing", http.StatusNotFound, "model_not_found"},
		{"lib/bad", http.StatusBadRequest, "bad_request"},
		{"lib/broken", http.StatusUnprocessableEntity, "model_error"},
		{"lib/crash", http.StatusUnprocessableEntity, "model_error"},
		{"lib/odd", http.StatusBadGateway, "worker_error"},
	}
	for _, tc := range cases {
		rec = post(tc.id, `{"params":{}}`)
		var env struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if rec.Code != tc.status || env.Code != tc.code {
			t.Errorf("%s: got %d %q, want %d %q (%s)", tc.id, rec.Code, env.Code, tc.status, tc.code, rec.Body.String())
		}
	}
	if rec = post("lib/broken", `{}`); !bytes.Contains(rec.Body.Bytes(), []byte("tb line 1")) {
		t.Errorf("422 should carry the traceback: %s", rec.Body.String())
	}
}

func TestCancelRenderAndRenderRawStreaming(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	stubWorker := `
import json, os, socketserver, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import unquote

TOKEN = os.environ.get("SLIDERCAD_WORKER_TOKEN", "")

class _Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class H(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def _ok(self):
        return self.headers.get("Authorization") == f"Bearer {TOKEN}"
    def _send(self, obj, code=200):
        b = json.dumps(obj, separators=(",", ":")).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_GET(self):
        if not self._ok(): return self._send({"ok": False}, 401)
        if self.path == "/health": return self._send({"ok": True})
        if self.path == "/models": return self._send({"ok": True, "models": []})
        self._send({"ok": False}, 404)
    def do_POST(self):
        if not self._ok(): return self._send({"ok": False}, 401)
        n = int(self.headers.get("Content-Length", "0") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        if self.path == "/configure": return self._send({"ok": True, "models": [], "library_errors": {}})
        if self.path == "/models/lib%2Fslow/render":
            time.sleep(30)
            return self._send({"ok": True})
        if self.path == "/models/lib%2Ffast/render":
            return self._send({"ok": True, "model_id": "lib/fast", "shapes": {"parts": []}, "raw_marker": 42})
        if self.path == "/models/lib%2Fbroken/render":
            return self._send({"ok": False, "error": "SyntaxError: bad", "traceback": "tb line 1", "summary": "A fillet or chamfer failed."}, 422)
        self._send({"ok": False, "error": "Unknown model: missing"}, 404)

srv = _Server(("127.0.0.1", 0), H)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`
	mgr := worker.NewManager(workertest.StubFS(stubWorker))
	srv := New(cfgStore, mgr, nil)
	t.Cleanup(func() { srv.Shutdown() })

	libDir := t.TempDir()
	_, err = cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
	})
	if err != nil {
		t.Fatal(err)
	}

	// RenderRaw streams raw JSON directly including custom fields without re-marshaling
	rec := serve(srv, http.MethodPost, modelPath("lib/fast", "/render"), `{"params":{}}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"raw_marker":42`)) {
		t.Fatalf("expected raw streamed JSON, got %d %s", rec.Code, rec.Body.String())
	}

	// Model error returns 422 with standardized error envelope & traceback
	rec = serve(srv, http.MethodPost, modelPath("lib/broken", "/render"), `{"params":{}}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on model error, got %d (%s)", rec.Code, rec.Body.String())
	}
	var errResp struct {
		OK        bool   `json:"ok"`
		Code      string `json:"code"`
		Error     string `json:"error"`
		Traceback string `json:"traceback"`
		Summary   string `json:"summary"`
	}
	decode(t, rec, &errResp)
	if errResp.OK || errResp.Code != "model_build_error" || errResp.Traceback != "tb line 1" || errResp.Summary != "A fillet or chamfer failed." {
		t.Fatalf("unexpected 422 envelope: %s", rec.Body.String())
	}

	// Start slow render in background and cancel it via POST /api/render/cancel
	slowDone := make(chan int, 1)
	go func() {
		r := serve(srv, http.MethodPost, modelPath("lib/slow", "/render"), `{"params":{}}`)
		slowDone <- r.Code
	}()
	time.Sleep(100 * time.Millisecond)

	rec = mustServe(t, srv, http.MethodPost, "/api/render/cancel", `{}`)
	var cancelResp struct {
		OK        bool `json:"ok"`
		Cancelled bool `json:"cancelled"`
	}
	decode(t, rec, &cancelResp)
	if !cancelResp.OK || !cancelResp.Cancelled {
		t.Fatalf("unexpected cancel response: %s", rec.Body.String())
	}

	select {
	case <-slowDone:
	case <-time.After(3 * time.Second):
		t.Fatal("slow render did not unblock after /api/render/cancel")
	}

	// Subsequent render succeeds on the respawned worker
	mustServe(t, srv, http.MethodPost, modelPath("lib/fast", "/render"), `{"params":{}}`)
}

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
		"def create_cable_clip(",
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
	if strings.Contains(src, "def create_") || strings.Contains(src, "build123d") {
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

func TestExportServerDownloadAndQualityValidation(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	stubWorker := `
import json, os, socketserver, sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOKEN = os.environ.get("SLIDERCAD_WORKER_TOKEN", "")

class _Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class H(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def _ok(self):
        return self.headers.get("Authorization") == f"Bearer {TOKEN}"
    def _send(self, obj, code=200):
        b = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_POST(self):
        if not self._ok(): return self._send({"ok": False}, 401)
        n = int(self.headers.get("Content-Length", "0") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        if self.path == "/configure": return self._send({"ok": True, "models": [], "library_errors": {}})
        if self.path.endswith("/render"):
            return self._send({"ok": True, "echo_include_preview": body.get("include_preview", "omitted")})
        if self.path.endswith("/export-name"):
            return self._send({"ok": True, "export_filename": "bracket_part", "library_id": "lib"})
        if self.path.endswith("/export"):
            payload = ("MESH:" + str(body.get("quality")) + ":" + str(body.get("format"))).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        self._send({"ok": False}, 404)

srv = _Server(("127.0.0.1", 0), H)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`
	mgr := worker.NewManager(workertest.StubFS(stubWorker))
	srv := New(cfgStore, mgr, nil) // nil dialogs simulates -tags server mode
	t.Cleanup(func() { srv.Shutdown() })

	libDir := t.TempDir()
	_, _ = cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
	})

	// Server mode download streams attachment with sanitized Content-Disposition
	rec := serve(srv, http.MethodPost, modelPath("lib/bracket", "/export"), `{"format":"stl","quality":"fine","filename":"../../evil\"; hack.stl","params":{}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 browser download, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("unexpected Content-Type: %q", rec.Header().Get("Content-Type"))
	}
	disp := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(disp, "attachment;") || strings.Contains(disp, "..") || strings.Contains(disp, "/") {
		t.Fatalf("unsafe Content-Disposition header: %q", disp)
	}
	if rec.Body.String() != "MESH:fine:stl" {
		t.Fatalf("unexpected exported bytes: %q", rec.Body.String())
	}

	// Validation rejections (400)
	badPayloads := []string{
		`{"format":"obj","params":{}}`,
		`{"format":"stl","quality":"ultra","params":{}}`,
		`{"format":"stl","quality":"custom","params":{}}`,
		`{"format":"stl","quality":"custom","linear_deflection":-0.1,"angular_deflection":0.2,"params":{}}`,
		`{"format":"stl","quality":"custom","linear_deflection":0.1,"angular_deflection":9.9,"params":{}}`,
	}
	for _, body := range badPayloads {
		rec = serve(srv, http.MethodPost, modelPath("lib/bracket", "/export"), body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for export payload %s, got %d (%s)", body, rec.Code, rec.Body.String())
		}
	}

	// Render forwards include_preview: false when disabled and omits it by default
	recRenderDefault := serve(srv, http.MethodPost, modelPath("lib/bracket", "/render"), `{"params":{}}`)
	var renderResp struct {
		EchoIncludePreview any `json:"echo_include_preview"`
	}
	if recRenderDefault.Code != http.StatusOK || json.Unmarshal(recRenderDefault.Body.Bytes(), &renderResp) != nil || renderResp.EchoIncludePreview != "omitted" {
		t.Fatalf("default render include_preview forwarding failed: %d %s", recRenderDefault.Code, recRenderDefault.Body.String())
	}
	recRenderNoPrev := serve(srv, http.MethodPost, modelPath("lib/bracket", "/render"), `{"params":{},"include_preview":false}`)
	renderResp = struct {
		EchoIncludePreview any `json:"echo_include_preview"`
	}{}
	if recRenderNoPrev.Code != http.StatusOK || json.Unmarshal(recRenderNoPrev.Body.Bytes(), &renderResp) != nil || renderResp.EchoIncludePreview != false {
		t.Fatalf("include_preview=false render forwarding failed: %d %s", recRenderNoPrev.Code, recRenderNoPrev.Body.String())
	}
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

func TestSanitizeExportStem(t *testing.T) {
	// Windows reserved device names (case-insensitive, with or without extension/sub-extension)
	for _, reserved := range []string{"CON", "con", "CON.stl", "prn", "AUX.step", "nul.3mf", "COM1", "com9", "LPT1", "lpt9.stl", "CON.part"} {
		got := sanitizeExportStem(reserved, "model")
		if !strings.HasPrefix(got, "export_") {
			t.Errorf("sanitizeExportStem(%q) = %q, expected 'export_' prefix", reserved, got)
		}
	}

	// Non-reserved names remain unprefixed
	for in, want := range map[string]string{
		"CON0":        "CON0",
		"COM10":       "COM10",
		"config":      "config",
		"bracket.stl": "bracket",
		"../../a/b":   "b",
		"...":         "model",
	} {
		if got := sanitizeExportStem(in, "model"); got != want {
			t.Errorf("sanitizeExportStem(%q) = %q, want %q", in, got, want)
		}
	}

	// Length clamped to <= 120 chars
	long := strings.Repeat("a", 400)
	gotLong := sanitizeExportStem(long, "model")
	if len(gotLong) != 120 {
		t.Fatalf("expected length 120, got %d (%q)", len(gotLong), gotLong)
	}

	longReserved := "CON." + strings.Repeat("x", 150)
	gotLongReserved := sanitizeExportStem(longReserved, "model")
	if !strings.HasPrefix(gotLongReserved, "export_CON.") || len(gotLongReserved) > 120 {
		t.Fatalf("expected prefixed and <=120 chars for %q, got len=%d (%q)", longReserved, len(gotLongReserved), gotLongReserved)
	}
}

func TestServerShutdownWithActiveWatcherEdits(t *testing.T) {
	srv := newTestServer(t, nil)

	libDir := t.TempDir()
	pyFile := filepath.Join(libDir, "box.py")
	writeTestFile(t, pyFile, "def create_box(): return None\n")

	serveLibraries(t, srv, config.Library{ID: "lib", Name: "Lib", Path: libDir})

	// Trigger watcher edits right before and concurrently with Shutdown()
	for i := 0; i < 5; i++ {
		writeTestFile(t, pyFile, "x = "+strconv.Itoa(i)+"\n")
		time.Sleep(30 * time.Millisecond)
	}

	// Wait just past one debounce tick so handlePyFileChanged may be in-flight during Shutdown()
	time.Sleep(240 * time.Millisecond)
	srv.Shutdown()

	// Wait past another debounce window to verify no callback respawns the worker after Shutdown()
	time.Sleep(350 * time.Millisecond)
	running, _ := srv.worker.Status()
	if running {
		t.Fatal("expected worker to remain stopped after Server.Shutdown() despite active watcher edits")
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

def create_lid(params: LidParams):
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

func TestModelTagsAndPresetTagsHandlers(t *testing.T) {
	libDir := t.TempDir()
	modelDir := filepath.Join(libDir, "tagged_box")
	mkdir(t, modelDir)
	pySrc := `from dataclasses import dataclass

@dataclass
class TaggedBoxParams:
    width: float = 20.0

def create_tagged_box(p: TaggedBoxParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "tagged_box.py"), pySrc)

	roLibDir := t.TempDir()
	roModelDir := filepath.Join(roLibDir, "ro_box")
	mkdir(t, roModelDir)
	roPySrc := `from dataclasses import dataclass

@dataclass
class RoBoxParams:
    width: float = 20.0

def create_ro_box(p: RoBoxParams):
    return None
`
	writeTestFile(t, filepath.Join(roModelDir, "ro_box.py"), roPySrc)
	writeTestFile(t, filepath.Join(roModelDir, "presets.json"), `{"tags":["Shipped","Workshop"]}`+"\n")

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv,
		config.Library{ID: "lib", Name: "Lib", Path: libDir},
		config.Library{ID: "ro", Name: "ReadOnly", Path: roLibDir, ReadOnly: true},
	)

	// PUT /api/models/{id}/tags with omitted scope defaults to "library" on a writable library.
	var tagResp struct {
		OK          bool     `json:"ok"`
		Tags        []string `json:"tags"`
		LibraryTags []string `json:"library_tags"`
		UserTags    []string `json:"user_tags"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("lib/tagged_box", "/tags"), `{"tags":["  Functional  ","functional","Workshop"]}`), &tagResp)
	if !tagResp.OK || !slices.Equal(tagResp.Tags, []string{"Functional", "Workshop"}) ||
		!slices.Equal(tagResp.LibraryTags, []string{"Functional", "Workshop"}) ||
		len(tagResp.UserTags) != 0 {
		t.Fatalf("PUT library tags response = %+v", tagResp)
	}

	// Add user-scope tags on the writable library; overlapping slug keeps library's label.
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("lib/tagged_box", "/tags"), `{"scope":"user","tags":["workshop","Personal"]}`), &tagResp)
	if !slices.Equal(tagResp.Tags, []string{"Functional", "Personal", "Workshop"}) ||
		!slices.Equal(tagResp.LibraryTags, []string{"Functional", "Workshop"}) ||
		!slices.Equal(tagResp.UserTags, []string{"Personal", "workshop"}) {
		t.Fatalf("PUT user tags response = %+v", tagResp)
	}

	// Read-only library refuses library scope, and omitted scope defaults to user.
	rec := serve(srv, http.MethodPut, modelPath("ro/ro_box", "/tags"), `{"scope":"library","tags":["Nope"]}`)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("PUT library tags on read-only library: %d %s, want 403", rec.Code, rec.Body.String())
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("ro/ro_box", "/tags"), `{"tags":["Favorites","shipped"]}`), &tagResp)
	if !slices.Equal(tagResp.Tags, []string{"Favorites", "Shipped", "Workshop"}) ||
		!slices.Equal(tagResp.LibraryTags, []string{"Shipped", "Workshop"}) ||
		!slices.Equal(tagResp.UserTags, []string{"Favorites", "shipped"}) {
		t.Fatalf("PUT read-only user tags response = %+v", tagResp)
	}

	// Unknown model returns 404.
	rec = serve(srv, http.MethodPut, modelPath("lib/does_not_exist", "/tags"), `{"tags":["X"]}`)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("PUT unknown model tags: %d %s, want 404", rec.Code, rec.Body.String())
	}

	// Save a library preset with tags and a user preset with tags.
	mustServe(t, srv, http.MethodPost, modelPath("lib/tagged_box", "/presets"), `{"label":"Wide","scope":"library","params":{"width":40},"tags":["Wide","wide","Desk"]}`)

	// Updating its values keeps its tags.
	mustServe(t, srv, http.MethodPut, modelPath("lib/tagged_box", "/presets/wide"), `{"scope":"library","params":{"width":45}}`)

	// GET /api/models returns model tags (merged, library, user) and preset summaries with normalized tags.
	var listResp struct {
		OK     bool               `json:"ok"`
		Models []worker.ModelInfo `json:"models"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, "/api/models", nil), &listResp)
	byID := map[string]worker.ModelInfo{}
	for _, m := range listResp.Models {
		byID[m.ID] = m
	}
	if len(byID) != 2 {
		t.Fatalf("models len = %d, want 2", len(byID))
	}
	m := byID["lib/tagged_box"]
	if !slices.Equal(m.Tags, []string{"Functional", "Personal", "Workshop"}) ||
		!slices.Equal(m.LibraryTags, []string{"Functional", "Workshop"}) ||
		!slices.Equal(m.UserTags, []string{"Personal", "workshop"}) {
		t.Fatalf("lib/tagged_box tags = %+v", m)
	}
	if len(m.Presets) != 2 || m.Presets[0].Key != "base" || m.Presets[1].Key != "wide" || !slices.Equal(m.Presets[1].Tags, []string{"Desk", "Wide"}) {
		t.Fatalf("model.Presets = %+v", m.Presets)
	}
	ro := byID["ro/ro_box"]
	if !slices.Equal(ro.Tags, []string{"Favorites", "Shipped", "Workshop"}) ||
		!slices.Equal(ro.LibraryTags, []string{"Shipped", "Workshop"}) ||
		!slices.Equal(ro.UserTags, []string{"Favorites", "shipped"}) {
		t.Fatalf("ro/ro_box tags = %+v", ro)
	}

	// GET /api/models/{id} includes the same model tags and preset summaries.
	var schemaResp struct {
		OK    bool             `json:"ok"`
		Model worker.ModelInfo `json:"model"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, modelPath("lib/tagged_box", ""), nil), &schemaResp)
	if !schemaResp.OK ||
		!slices.Equal(schemaResp.Model.Tags, []string{"Functional", "Personal", "Workshop"}) ||
		!slices.Equal(schemaResp.Model.LibraryTags, []string{"Functional", "Workshop"}) ||
		!slices.Equal(schemaResp.Model.UserTags, []string{"Personal", "workshop"}) ||
		len(schemaResp.Model.Presets) != 2 ||
		schemaResp.Model.Presets[0].Key != "base" ||
		schemaResp.Model.Presets[1].Key != "wide" {
		t.Fatalf("schema model tags/presets = %+v", schemaResp.Model)
	}

	// PATCH without tags preserves tags.
	var patchResp struct {
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPatch, modelPath("lib/tagged_box", "/presets/wide"), `{"scope":"library","label":"Extra Wide","description":"Renamed"}`), &patchResp)
	if len(patchResp.Presets) != 2 || !slices.Equal(patchResp.Presets[1].Tags, []string{"Desk", "Wide"}) {
		t.Fatalf("presets after PATCH without tags = %+v", patchResp.Presets)
	}

	// PATCH with tags replaces tags.
	decode(t, mustServe(t, srv, http.MethodPatch, modelPath("lib/tagged_box", "/presets/extra_wide"), `{"scope":"library","label":"Extra Wide","tags":["  Heavy  ","heavy"]}`), &patchResp)
	if !slices.Equal(patchResp.Presets[1].Tags, []string{"Heavy"}) {
		t.Fatalf("presets after PATCH with tags = %+v", patchResp.Presets)
	}

	// PATCH with explicit empty tags clears them.
	var clearResp struct {
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPatch, modelPath("lib/tagged_box", "/presets/extra_wide"), `{"scope":"library","label":"Extra Wide","tags":[]}`), &clearResp)
	if len(clearResp.Presets[1].Tags) != 0 {
		t.Fatalf("expected cleared tags, got %v", clearResp.Presets[1].Tags)
	}
}

func TestSpecRejectsBaseUpdateAndRevert(t *testing.T) {
	pyExe := findTestPython(t)
	libDir := filepath.Join(t.TempDir(), "lib")
	specDir := filepath.Join(libDir, "magnet")
	mkdir(t, specDir)
	specSrc := `from __future__ import annotations
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class MagnetParams:
    diameter: float = param(unit="mm")
`
	writeTestFile(t, filepath.Join(specDir, "magnet.py"), specSrc)
	writeTestFile(t, filepath.Join(specDir, "presets.json"), `{"preferred":"d6","presets":{"d6":{"label":"6mm","params":{"diameter":6.0}}}}`)

	srv := newTestServer(t, &stubDialogs{})
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
		c.OnboardingCompleted = true
	})

	recPut := serve(srv, http.MethodPut, modelPath("lib/magnet", "/presets/base"), `{"scope":"user","params":{"diameter":8.0}}`)
	if recPut.Code != http.StatusBadRequest || !strings.Contains(recPut.Body.String(), "invalid_preset_key") || !strings.Contains(recPut.Body.String(), "Specs have no base preset") {
		t.Fatalf("PUT spec base status=%d body=%s", recPut.Code, recPut.Body.String())
	}

	recRev := serve(srv, http.MethodDelete, modelPath("lib/magnet", "/presets/base/user-layer"), nil)
	if recRev.Code != http.StatusBadRequest || !strings.Contains(recRev.Body.String(), "invalid_preset_key") || !strings.Contains(recRev.Body.String(), "Specs have no base preset") {
		t.Fatalf("DELETE spec base user-layer status=%d body=%s", recRev.Code, recRev.Body.String())
	}
}

func TestSpecPresetGroupsSaveAndCompleteness(t *testing.T) {
	pyExe := findTestPython(t)
	libDir := filepath.Join(t.TempDir(), "lib")
	specDir := filepath.Join(libDir, "screw")
	mkdir(t, specDir)
	specSrc := `from __future__ import annotations
__role__ = "spec"
from dataclasses import dataclass
from slidercad import group, param

@dataclass
class ScrewHead:
    diameter: float = param(unit="mm")
    height: float = param(unit="mm")

@dataclass
class ScrewParams:
    major_diameter: float = param(unit="mm")
    pitch: float | None = param(None, unit="mm")
    socket: ScrewHead | None = group(ScrewHead, enabled=False)
    flat: ScrewHead | None = group(ScrewHead, enabled=False)
`
	writeTestFile(t, filepath.Join(specDir, "screw.py"), specSrc)
	writeTestFile(t, filepath.Join(specDir, "presets.json"), `{"preferred":"m3","presets":{"m3":{"label":"M3","params":{"major_diameter":3.0,"socket":{"diameter":5.5,"height":3.0}}}}}`)

	srv := newTestServer(t, &stubDialogs{})
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
		c.OnboardingCompleted = true
	})

	// Creating with an incomplete variant group fails with 422 and names the missing field.
	badCreate := `{"label":"M4","scope":"library","params":{"major_diameter":4.0,"flat":{"diameter":8.4}}}`
	recBad := serve(srv, http.MethodPost, modelPath("lib/screw", "/presets"), badCreate)
	if recBad.Code != http.StatusUnprocessableEntity || !strings.Contains(recBad.Body.String(), "Flat · Height") {
		t.Fatalf("POST incomplete spec preset status=%d body=%s", recBad.Code, recBad.Body.String())
	}

	// Creating with optional fields/groups omitted succeeds (not treated as missing required fields).
	omittedCreate := `{"label":"M4","scope":"library","params":{"major_diameter":4.0,"socket":{"diameter":7.0,"height":4.0}}}`
	mustServe(t, srv, http.MethodPost, modelPath("lib/screw", "/presets"), omittedCreate)

	// Updating with an incomplete variant group fails with 422.
	badUpdate := `{"scope":"library","params":{"major_diameter":4.0,"flat":{"diameter":8.4}}}`
	recBadUp := serve(srv, http.MethodPut, modelPath("lib/screw", "/presets/m4"), badUpdate)
	if recBadUp.Code != http.StatusUnprocessableEntity || !strings.Contains(recBadUp.Body.String(), "Flat · Height") {
		t.Fatalf("PUT incomplete spec preset status=%d body=%s", recBadUp.Code, recBadUp.Body.String())
	}

	// Updating with complete variant group succeeds and persists cleanly.
	goodUpdate := `{"scope":"library","params":{"major_diameter":4.0,"pitch":0.7,"socket":{"diameter":7.0,"height":4.0},"flat":{"diameter":8.4,"height":2.7}}}`
	var updated struct {
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("lib/screw", "/presets/m4"), goodUpdate), &updated)
	var m4 *presets.Preset
	for i := range updated.Presets {
		if updated.Presets[i].Key == "m4" {
			m4 = &updated.Presets[i]
		}
	}
	if m4 == nil || m4.ResolvedParams["pitch"] != 0.7 {
		t.Fatalf("expected updated m4 pitch=0.7, got %+v", m4)
	}
	flat, ok := m4.ResolvedParams["flat"].(map[string]any)
	if !ok || flat["diameter"] != 8.4 || flat["height"] != 2.7 {
		t.Fatalf("expected updated m4 flat={8.4, 2.7}, got %#v", m4.ResolvedParams["flat"])
	}
}
