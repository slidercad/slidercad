package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

func TestWorkerSchemaNullableWhenAndExportFilename(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "demo_box")
	utilsDir := filepath.Join(projectDir, "utils")
	mkdir(t, modelDir)
	mkdir(t, utilsDir)
	// A helper with a create function opts out by declaring the role, not by living in
	// utils/: no directory name of the library's own excludes a file from discovery.
	writeTestFile(t, filepath.Join(utilsDir, "helper.py"), "__role__ = \"helper\"\ndef create():\n    return None\n")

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

def create(params: DemoBoxParams):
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

func TestModelDetailListsExportLayouts(t *testing.T) {
	projectDir := t.TempDir()
	writeTestFile(t, filepath.Join(projectDir, "plain.py"), "def create(size: float = 1.0):\n    return None\n")
	writeTestFile(t, filepath.Join(projectDir, "clamp.py"), `from slidercad import export_layout

def create(size: float = 1.0):
    return None

@export_layout("3D print")
def print_flat(parts):
    """On their strongest side."""
    return parts

@export_layout("Mill, side 2", arrange=False)
def mill_back(parts):
    return parts
`)
	srv := newTestServer(t, nil)
	serveLibraries(t, srv, config.Library{ID: "lib", Name: "Lib", Path: projectDir})

	for id, want := range map[string]string{
		"lib/plain": `[]`,
		"lib/clamp": `[{"key":"print_flat","label":"3D print","description":"On their strongest side.","arrange":true},` +
			`{"key":"mill_back","label":"Mill, side 2","description":"","arrange":false}]`,
	} {
		var detail struct {
			Layouts json.RawMessage `json:"layouts"`
		}
		decode(t, mustServe(t, srv, http.MethodGet, modelPath(id), nil), &detail)
		if string(detail.Layouts) != want {
			t.Errorf("%s layouts = %s, want %s", id, detail.Layouts, want)
		}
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

def create(params: CutoutDemoParams):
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
	serve(srv, http.MethodPost, modelPath("test-lib/models/cutout_demo", "/export"), `{"format":"stl","params":{"cutouts":{"enabled":true,"items":[{"leg":"x","length":20},{"leg":"y","length":55,"depth":5}]}}}`)
	if dialogs.lastSave != "cutout_demo_2_x20_y55.stl" {
		t.Fatalf("expected structured list coercion -> 'cutout_demo_2_x20_y55.stl', got %q", dialogs.lastSave)
	}

	serve(srv, http.MethodPost, modelPath("test-lib/models/cutout_demo", "/export"), `{"format":"stl","params":{"cutouts":{"enabled":true,"items":[]}}}`)
	if dialogs.lastSave != "cutout_demo_0_none.stl" {
		t.Fatalf("expected empty list coercion -> 'cutout_demo_0_none.stl', got %q", dialogs.lastSave)
	}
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

def create(params: CClipParams):
    return None
`
	writeTestFile(t, filepath.Join(libA, "models", "c_clip", "c_clip.py"), clipSrc)
	writeTestFile(t, filepath.Join(libA, "root_part.py"), "def create(): return None\n")
	writeTestFile(t, filepath.Join(libA, "models", "gridfinity", "bin", "bin.py"), "def create(): return None\n")
	writeTestFile(t, filepath.Join(libA, "models", "gridfinity", "spacers", "corner.py"), "def create(): return None\n")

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
	serve(srv, http.MethodPost, modelPath(libAID+"/models/c_clip", "/export"), `{"format":"stl","params":{"width":12}}`)
	if dialogs.lastSave != "c_clip_lib_a_12.stl" || dialogs.lastSaveDir != config.DefaultExportDir() {
		t.Fatalf("lib A export mismatch: file=%q dir=%q", dialogs.lastSave, dialogs.lastSaveDir)
	}

	serve(srv, http.MethodPost, modelPath(libBID+"/models/c_clip", "/export"), `{"format":"stl","params":{"width":14}}`)
	if dialogs.lastSave != "c_clip_lib_b_14.stl" || dialogs.lastSaveDir != config.DefaultExportDir() {
		t.Fatalf("lib B export mismatch (components isolation failed?): file=%q dir=%q", dialogs.lastSave, dialogs.lastSaveDir)
	}

	serve(srv, http.MethodPost, modelPath(libAID+"/models/c_clip", "/export"), `{"format":"stl","params":{"width":16}}`)
	if dialogs.lastSave != "c_clip_lib_a_16.stl" || dialogs.lastSaveDir != config.DefaultExportDir() {
		t.Fatalf("lib A second export mismatch: file=%q dir=%q", dialogs.lastSave, dialogs.lastSaveDir)
	}
}

func TestModelIDValidationAndStrictPresetsError(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "bad_presets")
	mkdir(t, modelDir)
	writeTestFile(t, filepath.Join(modelDir, "bad_presets.py"), "def create(): return None\n")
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

func TestModelTagsAndPresetTagsHandlers(t *testing.T) {
	libDir := t.TempDir()
	modelDir := filepath.Join(libDir, "tagged_box")
	mkdir(t, modelDir)
	pySrc := `from dataclasses import dataclass

@dataclass
class TaggedBoxParams:
    width: float = 20.0

def create(p: TaggedBoxParams):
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

def create(p: RoBoxParams):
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

// A stub worker that adds a model as it starts stands in for anything else that writes to a library
// between the worker's first look at it and the start of the watch.
func TestModelAddedWhileTheWorkerStartsIsNoticed(t *testing.T) {
	for name, start := range map[string]func(*Server){
		"at launch":                      (*Server).StartServices,
		"after the library list changed": func(s *Server) { s.applyLibraries(context.Background(), s.cfgStore.Get()) },
	} {
		t.Run(name, func(t *testing.T) {
			pyExe := findTestPython(t)
			setIsolatedTestEnv(t)
			libDir := t.TempDir()
			cfgStore, err := config.NewStore()
			if err != nil {
				t.Fatal(err)
			}
			stubWorker := fmt.Sprintf(`
class Handler(StubHandler):
    def do_GET(self):
        if self.authorized(): self.send_json({"ok": True, "models": [], "library_errors": {}})
    def do_POST(self):
        self.do_GET()

with open(os.path.join(%q, "late.py"), "w") as f:
    f.write("from build123d import *\n")
`, libDir)
			srv := New(cfgStore, worker.NewManager(workertest.HandlerFS(stubWorker)), nil)
			t.Cleanup(srv.Shutdown)
			changeConfig(t, srv, func(c *config.Config) {
				c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
				c.PythonPath = pyExe
				c.OnboardingCompleted = true
			})
			events, _ := readEvents(t, srv)
			waitConnected(t, events)

			start(srv)
			if got := waitForEvent(t, events, "file-changed"); !strings.Contains(got.data, "late.py") {
				t.Fatalf("file-changed carried %s", got.data)
			}
		})
	}
}
