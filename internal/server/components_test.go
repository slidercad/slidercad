package server

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
)

func TestServerComponentDiscoveryAndPresetSaveFlow(t *testing.T) {
	py := findTestPython(t)
	srv := newTestServer(t, nil)

	libDir := filepath.Join(t.TempDir(), "my_cad")
	for _, sub := range []string{
		filepath.Join(libDir, "components", "pull_tab"),
		filepath.Join(libDir, "models", "can_lid"),
	} {
		mkdir(t, sub)
	}

	writeTestFile(t, filepath.Join(libDir, "components", "__init__.py"), "")
	writeTestFile(t, filepath.Join(libDir, "components", "pull_tab", "__init__.py"), "from .pull_tab import PullTabParams, create_pull_tab\n")
	pullTabSrc := `from __future__ import annotations
from dataclasses import dataclass
from slidercad import param

@dataclass
class PullTabParams:
    length: float = param(6.0, unit="mm")
    width: float = param(16.0, unit="mm")
    hanging_hole: bool = param(False)

def create_pull_tab(params: PullTabParams):
    return params
`
	writeTestFile(t, filepath.Join(libDir, "components", "pull_tab", "pull_tab.py"), pullTabSrc)
	pullTabPresets := `{
  "presets": {
    "heavy_duty": {
      "label": "Heavy Duty",
      "description": "Longer wider tab",
      "params": {
        "length": 8.0,
        "width": 20.0
      }
    }
  }
}
`
	writeTestFile(t, filepath.Join(libDir, "components", "pull_tab", "presets.json"), pullTabPresets)

	canLidSrc := `from __future__ import annotations
from dataclasses import dataclass
from components.pull_tab import PullTabParams
from slidercad import group, param

@dataclass
class CoreParams:
    rim_diameter: float = param(54.0, unit="mm")

@dataclass
class CanLidParams:
    core: CoreParams = group(CoreParams)
    pull_tab: PullTabParams | None = group(PullTabParams)

def create_can_lid(params: CanLidParams):
    return params
`
	writeTestFile(t, filepath.Join(libDir, "models", "can_lid", "can_lid.py"), canLidSrc)

	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "My CAD", Path: libDir}}
		c.PythonPath = py
		c.OnboardingCompleted = true
	})

	// 1. GET /api/models discovers both model and component with categories
	var listResp struct {
		OK     bool               `json:"ok"`
		Models []worker.ModelInfo `json:"models"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, "/api/models", nil), &listResp)
	if len(listResp.Models) != 2 {
		t.Fatalf("expected 2 discovered items (1 model + 1 component), got %#v", listResp.Models)
	}

	// 2. GET /api/models/lib%2Fcan_lid returns component bundle for pull_tab
	mPath := modelPath("lib/models/can_lid")
	var detailResp struct {
		OK         bool                             `json:"ok"`
		Fields     []worker.ParamField              `json:"fields"`
		Components map[string]ComponentPresetBundle `json:"components"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, mPath, nil), &detailResp)
	bundle, ok := detailResp.Components["lib/components/pull_tab"]
	if !ok {
		t.Fatalf("expected pull_tab component bundle in model detail, got %#v", detailResp.Components)
	}
	if len(bundle.Presets) != 2 || bundle.Presets[1].Key != "heavy_duty" {
		t.Fatalf("expected base + heavy_duty component presets, got %#v", bundle.Presets)
	}

	// 3. POST /api/models/lib%2Fcan_lid/presets referencing heavy_duty omits duplicated pull_tab fields
	saveBody := map[string]any{
		"label":             "Food Can 28oz",
		"description":       "Uses heavy duty pull tab",
		"scope":             "library",
		"component_presets": map[string]string{"pull_tab": "heavy_duty"},
		"params": map[string]any{
			"core": map[string]any{"rim_diameter": 101.5},
			"pull_tab": map[string]any{
				"length":       8.0,
				"width":        20.0,
				"hanging_hole": false,
			},
		},
	}
	recSave := mustServe(t, srv, http.MethodPost, mPath+"/presets", saveBody)

	rawPresetDisk, err := os.ReadFile(filepath.Join(libDir, "models", "can_lid", "presets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk presets.PresetFile
	if err := json.Unmarshal(rawPresetDisk, &onDisk); err != nil {
		t.Fatal(err)
	}
	entry, _ := onDisk.Presets.Get("food_can_28oz")
	if entry.ComponentPresets["pull_tab"] != "heavy_duty" {
		t.Fatalf("expected component_presets.pull_tab=heavy_duty on disk, got %#v", entry)
	}
	if _, hasTab := entry.Params["pull_tab"]; hasTab {
		t.Fatalf("expected pull_tab omitted from on-disk params when matching component preset, got %#v", entry.Params)
	}

	// 4. The save's response gives each preset, and each component preset, the values it resolves to.
	var saved struct {
		Presets    []presets.Preset                 `json:"presets"`
		Components map[string]ComponentPresetBundle `json:"components"`
	}
	decode(t, recSave, &saved)
	foodCan := saved.Presets[slices.IndexFunc(saved.Presets, func(p presets.Preset) bool { return p.Key == "food_can_28oz" })]
	wantFoodCan := map[string]any{
		"core":     map[string]any{"rim_diameter": 101.5},
		"pull_tab": map[string]any{"length": 8.0, "width": 20.0, "hanging_hole": false},
	}
	if !reflect.DeepEqual(foodCan.ResolvedParams, wantFoodCan) {
		t.Fatalf("food_can_28oz resolved_params = %#v, want %#v", foodCan.ResolvedParams, wantFoodCan)
	}
	heavy := saved.Components["lib/components/pull_tab"].Presets[1]
	if heavy.ResolvedParams["length"] != 8.0 || heavy.ResolvedParams["hanging_hole"] != false {
		t.Fatalf("heavy_duty resolved_params = %#v", heavy.ResolvedParams)
	}
}

func TestSpecBundleShapeKeepsFieldsThatHaveNoDefault(t *testing.T) {
	fields := []worker.ParamField{
		{Name: "diameter", Path: "diameter", Type: "float"},
		{Name: "thickness", Path: "thickness", Type: "float"},
	}
	shape := buildSchemaShape(&worker.SchemaResponse{Fields: fields})
	if _, ok := shape["diameter"]; !ok {
		t.Fatalf("expected a placeholder for diameter so presets keep its value, got %#v", shape)
	}
	kept := presets.FilterParams(map[string]any{"diameter": 6.0, "thickness": 2.0, "stray": 1.0}, shape)
	if len(kept) != 2 || kept["diameter"] != 6.0 {
		t.Fatalf("expected both spec fields kept and strays dropped, got %#v", kept)
	}
}

func TestFlagSpecPresetRefsMarksOnlyTheDanglingPreset(t *testing.T) {
	fields := []worker.ParamField{
		{Name: "magnet", Path: "magnet", Type: "group", ComponentID: "lib/specs/magnet_disc", ComponentRole: "spec"},
		{Name: "lid", Path: "lid", Type: "group", ComponentID: "lib/components/lid", ComponentRole: "component"},
	}
	bundles := map[string]ComponentPresetBundle{
		"lib/specs/magnet_disc": {
			ID:   "lib/specs/magnet_disc",
			Name: "Magnet Disc",
			Presets: []presets.Preset{
				{Key: "disc_6x2", Label: "6x2"},
				{Key: "disc_8x3", Label: "8x3"},
			},
		},
	}
	list := []presets.Preset{
		{Key: "a", Label: "A", Source: "library", ComponentPresets: map[string]string{"magnet": "disc_6x2"}},
		// A component's keys are not checked here: only a spec's preset keys are public API.
		{Key: "b", Label: "B", Source: "user", ComponentPresets: map[string]string{"lid": "gone"}},
		{Key: "c", Label: "C", Source: "user", ComponentPresets: map[string]string{"magnet": "default"}},
		{Key: "d", Label: "D", Source: "base"},
		{Key: "e", Label: "E", Source: "user", ComponentPresets: map[string]string{"magnet": "gone", "lid": "thin"}},
	}
	flagSpecPresetRefs(list, fields, bundles)
	for _, key := range []string{"a", "b", "d"} {
		for _, p := range list {
			if p.Key == key && p.Error != "" {
				t.Fatalf("preset %q must not be flagged, got %q", key, p.Error)
			}
		}
	}
	want := `This preset uses "default" of spec "Magnet Disc" for "magnet", but the spec has no preset "default" ` +
		`(it has: disc_6x2, disc_8x3). Pick a spec preset and save it again to fix it.`
	if list[2].Error != want {
		t.Fatalf("got %q, want %q", list[2].Error, want)
	}
	// Only the dangling pick is dropped from the response; the valid one stays.
	if got := list[4].ComponentPresets; len(got) != 1 || got["lid"] != "thin" || list[4].Error == "" {
		t.Fatalf("expected only the lid pick kept and Error set, got %#v / %q", got, list[4].Error)
	}
}

func TestFlagSpecPresetRefsChecksAndClonesUserLayer(t *testing.T) {
	fields := []worker.ParamField{
		{Name: "magnet", Path: "magnet", Type: "group", ComponentID: "lib/specs/magnet_disc", ComponentRole: "spec"},
		{Name: "lid", Path: "lid", Type: "group", ComponentID: "lib/components/lid", ComponentRole: "component"},
	}
	bundles := map[string]ComponentPresetBundle{
		"lib/specs/magnet_disc": {
			ID:   "lib/specs/magnet_disc",
			Name: "Magnet Disc",
			Presets: []presets.Preset{
				{Key: "disc_6x2", Label: "6x2"},
				{Key: "disc_8x3", Label: "8x3"},
			},
		},
	}
	origLayer := &presets.Layer{
		ComponentPresets: map[string]string{"magnet": "gone", "lid": "thin"},
	}
	dupLayer := &presets.Layer{
		ComponentPresets: map[string]string{"magnet": "gone"},
	}
	list := []presets.Preset{
		{
			Key:              "a",
			Label:            "A",
			Source:           "library",
			ComponentPresets: map[string]string{"magnet": "disc_6x2"},
			UserLayer:        origLayer,
		},
		{
			Key:              "b",
			Label:            "B",
			Source:           "library",
			ComponentPresets: map[string]string{"magnet": "gone"},
			UserLayer:        dupLayer,
		},
	}
	flagSpecPresetRefs(list, fields, bundles)

	// Dangling spec ref in user layer is dropped from a clone (original untouched) and flagged on preset.Error.
	if origLayer.ComponentPresets["magnet"] != "gone" {
		t.Fatalf("original UserLayer map was mutated: %#v", origLayer.ComponentPresets)
	}
	if list[0].UserLayer == origLayer {
		t.Fatalf("expected cloned UserLayer pointer when modified")
	}
	if got := list[0].UserLayer.ComponentPresets; len(got) != 1 || got["lid"] != "thin" {
		t.Fatalf("expected valid lid pick kept in cloned UserLayer, got %#v", got)
	}
	wantMsg := `This preset uses "gone" of spec "Magnet Disc" for "magnet", but the spec has no preset "gone" ` +
		`(it has: disc_6x2, disc_8x3). Pick a spec preset and save it again to fix it.`
	if list[0].Error != wantMsg {
		t.Fatalf("preset a Error = %q, want %q", list[0].Error, wantMsg)
	}
	// Identical error message across preset.ComponentPresets and preset.UserLayer.ComponentPresets is deduplicated.
	if list[1].Error != wantMsg {
		t.Fatalf("preset b Error = %q, want deduplicated %q", list[1].Error, wantMsg)
	}
	if len(list[1].ComponentPresets) != 0 || len(list[1].UserLayer.ComponentPresets) != 0 {
		t.Fatalf("expected dangling refs dropped from both maps, got %#v / %#v", list[1].ComponentPresets, list[1].UserLayer.ComponentPresets)
	}
}

func TestServerSpecHasNoBaseAndKeepsCompletePresets(t *testing.T) {
	py := findTestPython(t)
	srv := newTestServer(t, nil)

	libDir := filepath.Join(t.TempDir(), "my_cad")
	specDir := filepath.Join(libDir, "magnet_disc")
	modelDir := filepath.Join(libDir, "holder")
	for _, dir := range []string{specDir, modelDir} {
		mkdir(t, dir)
	}
	files := map[string]string{
		filepath.Join(specDir, "magnet_disc.py"): `from __future__ import annotations
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class MagnetDiscParams:
    diameter: float = param(unit="mm", min=2.0)
    thickness: float = param(unit="mm", min=1.0)
`,
		filepath.Join(specDir, "presets.json"): `{
  "presets": {
    "disc_6x2": {"label": "6 x 2", "params": {"diameter": 6.0, "thickness": 2.0}},
    "disc_8x3": {"label": "8 x 3", "params": {"diameter": 8.0, "thickness": 3.0}}
  }
}
`,
		filepath.Join(modelDir, "holder.py"): `from __future__ import annotations
from dataclasses import dataclass
from magnet_disc.magnet_disc import MagnetDiscParams
from slidercad import group

@dataclass
class HolderParams:
    magnet: MagnetDiscParams = group(MagnetDiscParams, preset="disc_6x2")

def create_holder(params: HolderParams):
    return params
`,
		filepath.Join(modelDir, "presets.json"): `{
  "presets": {
    "big": {"label": "Big", "component_presets": {"magnet": "disc_8x3"}},
    "lost": {"label": "Lost", "component_presets": {"magnet": "disc_9x9"}}
  }
}
`,
	}
	for path, content := range files {
		writeTestFile(t, path, content)
	}
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "My CAD", Path: libDir}}
		c.PythonPath = py
		c.OnboardingCompleted = true
	})

	// The spec's own catalog lists its presets and no base preset.
	rec := mustServe(t, srv, http.MethodGet, modelPath("lib/magnet_disc"), nil)
	var specResp struct {
		Fields   []worker.ParamField `json:"fields"`
		Defaults map[string]any      `json:"defaults"`
		Presets  []presets.Preset    `json:"presets"`
	}
	decode(t, rec, &specResp)
	if len(specResp.Presets) != 2 || specResp.Presets[0].Key != "disc_6x2" || specResp.Presets[1].Key != "disc_8x3" {
		t.Fatalf("expected the two spec presets and no base, got %#v", specResp.Presets)
	}
	if specResp.Presets[1].Params["diameter"] != 8.0 || len(specResp.Defaults) != 0 {
		t.Fatalf("expected complete preset params and no defaults, got %#v / %#v", specResp.Presets[1], specResp.Defaults)
	}
	if strings.Contains(rec.Body.String(), `"default"`) {
		t.Fatalf("spec fields must carry no default, got %s", rec.Body.String())
	}

	// A standalone preset saved from the spec is complete (stored in full, since specs have no Base).
	saveBody := map[string]any{
		"label":  "Copy",
		"scope":  "library",
		"params": map[string]any{"diameter": 10.0, "thickness": 2.0},
	}
	mustServe(t, srv, http.MethodPost, modelPath("lib/magnet_disc")+"/presets", saveBody)
	raw, err := os.ReadFile(filepath.Join(specDir, "presets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var onDisk presets.PresetFile
	if err := json.Unmarshal(raw, &onDisk); err != nil {
		t.Fatal(err)
	}
	copied, _ := onDisk.Presets.Get("copy")
	if got := copied.Params; got["diameter"] != 10.0 || got["thickness"] != 2.0 {
		t.Fatalf("expected the saved spec preset to be complete, got %#v", got)
	}

	// A user layer over a library spec preset stores only the fields that differ from it.
	layerBody := map[string]any{
		"scope":  "user",
		"params": map[string]any{"diameter": 6.0, "thickness": 2.2},
	}
	var layerResp struct {
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("lib/magnet_disc")+"/presets/disc_6x2", layerBody), &layerResp)
	var disc6x2 *presets.Preset
	for i := range layerResp.Presets {
		if layerResp.Presets[i].Key == "disc_6x2" {
			disc6x2 = &layerResp.Presets[i]
			break
		}
	}
	if disc6x2 == nil || disc6x2.UserLayer == nil {
		t.Fatalf("expected disc_6x2 user_layer, got %#v", layerResp.Presets)
	}
	if len(disc6x2.UserLayer.Params) != 1 || disc6x2.UserLayer.Params["thickness"] != 2.2 {
		t.Fatalf("expected sparse spec user_layer {thickness:2.2}, got %#v", disc6x2.UserLayer.Params)
	}
	if disc6x2.ResolvedParams["diameter"] != 6.0 || disc6x2.ResolvedParams["thickness"] != 2.2 {
		t.Fatalf("expected resolved_params {diameter:6, thickness:2.2}, got %#v", disc6x2.ResolvedParams)
	}

	// Setting the tweaked field back to match the library spec preset drops the user layer.
	revertBody := map[string]any{
		"scope":  "user",
		"params": map[string]any{"diameter": 6.0, "thickness": 2.0},
	}
	var resetResp struct {
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("lib/magnet_disc")+"/presets/disc_6x2", revertBody), &resetResp)
	disc6x2 = nil
	for i := range resetResp.Presets {
		if resetResp.Presets[i].Key == "disc_6x2" {
			disc6x2 = &resetResp.Presets[i]
			break
		}
	}
	if disc6x2 == nil || disc6x2.UserLayer != nil {
		t.Fatalf("expected disc_6x2 user_layer dropped on zero diff, got %#v", disc6x2)
	}

	// A model preset naming a spec preset the spec lacks is flagged on that preset alone: the
	// model still opens and its other presets are untouched.
	rec = serve(srv, http.MethodGet, modelPath("lib/holder"), nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected the model to open, got %d %s", rec.Code, rec.Body.String())
	}
	var holderResp struct {
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, rec, &holderResp)
	flagged := map[string]string{}
	for _, p := range holderResp.Presets {
		flagged[p.Key] = p.Error
	}
	if flagged["lost"] == "" || !strings.Contains(flagged["lost"], `"disc_9x9"`) {
		t.Fatalf("expected preset lost flagged naming disc_9x9, got %#v", flagged)
	}
	if flagged["big"] != "" || flagged["base"] != "" {
		t.Fatalf("expected the other presets unflagged, got %#v", flagged)
	}
}
