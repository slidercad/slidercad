package presets

import (
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

func TestSparseDiffAndFilter(t *testing.T) {
	defaults := map[string]any{
		"shaft_diameter": 10.0,
		"cap_style":      "chamfer",
		"flutes_enabled": true,
		"base": map[string]any{
			"flange_diameter": 32.0,
			"chamfer_size":    0.8,
		},
	}

	current := map[string]any{
		"shaft_diameter": 12.7,
		"cap_style":      "chamfer",
		"flutes_enabled": true,
		"obsolete_key":   99,
		"base": map[string]any{
			"flange_diameter": 36.0,
			"chamfer_size":    0.8,
		},
	}

	diff := sparseDiffWithShape(current, defaults, defaults)
	if diff["shaft_diameter"] != 12.7 {
		t.Fatalf("expected shaft_diameter=12.7, got %v", diff["shaft_diameter"])
	}
	if _, exists := diff["cap_style"]; exists {
		t.Fatalf("unchanged cap_style should not be in sparse diff")
	}
	if _, exists := diff["obsolete_key"]; exists {
		t.Fatalf("unknown key should not be in sparse diff")
	}
	baseDiff, ok := diff["base"].(map[string]any)
	if !ok || baseDiff["flange_diameter"] != 36.0 || len(baseDiff) != 1 {
		t.Fatalf("unexpected nested base diff: %#v", diff["base"])
	}

	filtered := FilterParams(map[string]any{
		"shaft_diameter": 12.7,
		"removed_field":  "old",
	}, defaults)
	if _, exists := filtered["removed_field"]; exists {
		t.Fatalf("stale key should be filtered out")
	}
}

func TestSparseDiffWithListItems(t *testing.T) {
	defaults := map[string]any{
		"cutouts": map[string]any{
			"enabled": false,
			"items": []any{
				map[string]any{"leg": "x", "length": 42.0, "height": 16.0},
			},
		},
	}

	same := map[string]any{
		"cutouts": map[string]any{
			"enabled": false,
			"items": []any{
				map[string]any{"leg": "x", "length": 42, "height": 16},
			},
		},
	}
	if diff := sparseDiffWithShape(same, defaults, defaults); len(diff) != 0 {
		t.Fatalf("expected empty sparse diff for equivalent list items, got %#v", diff)
	}

	changed := map[string]any{
		"cutouts": map[string]any{
			"enabled": true,
			"items": []any{
				map[string]any{"leg": "x", "length": 42.0, "height": 16.0},
				map[string]any{"leg": "y", "length": 25.0, "height": 10.0},
			},
		},
	}
	diff := sparseDiffWithShape(changed, defaults, defaults)
	cutoutsDiff, ok := diff["cutouts"].(map[string]any)
	if !ok {
		t.Fatalf("expected cutouts diff map, got %#v", diff)
	}
	itemsDiff, ok := cutoutsDiff["items"].([]any)
	if !ok || len(itemsDiff) != 2 {
		t.Fatalf("expected 2 items in cutouts diff, got %#v", cutoutsDiff["items"])
	}

	itemsDiff[0].(map[string]any)["leg"] = "z"
	changedItems := changed["cutouts"].(map[string]any)["items"].([]any)
	if leg := changedItems[0].(map[string]any)["leg"]; leg != "x" {
		t.Fatalf("diff shares list items with the values it was made from: got leg=%v", leg)
	}
}

func TestComponentPresetReferencesAndNullableGroups(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "can_lid")

	schemaShape := map[string]any{
		"core": map[string]any{"rim_diameter": 54.0},
		"pull_tab": map[string]any{
			"length":       6.0,
			"width":        16.0,
			"hanging_hole": false,
		},
	}

	// Effective defaults with "heavy_duty" component preset (length=8, width=20, hanging_hole=false)
	effectiveDefaults := map[string]any{
		"core": map[string]any{"rim_diameter": 54.0},
		"pull_tab": map[string]any{
			"length":       8.0,
			"width":        20.0,
			"hanging_hole": false,
		},
	}

	// 1. Unmodified component preset -> pull_tab omitted from params, only component_presets saved
	key, err := Create("lib/can_lid", dir, CreateOptions{
		Label: "Food 28oz",
		Scope: "library",
		Values: Values{
			CurrentParams: map[string]any{
				"core": map[string]any{"rim_diameter": 101.5},
				"pull_tab": map[string]any{
					"length":       8.0,
					"width":        20.0,
					"hanging_hole": false,
				},
			},
			Baseline:         effectiveDefaults,
			SchemaShape:      schemaShape,
			ComponentPresets: map[string]string{"pull_tab": "heavy_duty"},
		},
	})
	if err != nil || key != "food_28oz" {
		t.Fatalf("Save failed: key=%q err=%v", key, err)
	}

	// 2. Modified component preset -> only the single overridden field saved under pull_tab
	if _, err := Create("lib/can_lid", dir, CreateOptions{
		Label: "Food 28oz Hanging",
		Scope: "library",
		Values: Values{
			CurrentParams: map[string]any{
				"core": map[string]any{"rim_diameter": 101.5},
				"pull_tab": map[string]any{
					"length":       8.0,
					"width":        20.0,
					"hanging_hole": true,
				},
			},
			Baseline:         effectiveDefaults,
			SchemaShape:      schemaShape,
			ComponentPresets: map[string]string{"pull_tab": "heavy_duty"},
		},
	}); err != nil {
		t.Fatalf("Save modified component preset failed: %v", err)
	}

	// 3. Disabled nullable group -> saved as null without component_presets
	if _, err := Create("lib/can_lid", dir, CreateOptions{
		Label: "No Tab",
		Scope: "library",
		Values: Values{
			CurrentParams: map[string]any{
				"core":     map[string]any{"rim_diameter": 54.0},
				"pull_tab": nil,
			},
			Baseline:    schemaShape,
			SchemaShape: schemaShape,
		},
	}); err != nil {
		t.Fatalf("Save disabled nullable group failed: %v", err)
	}

	list, err := ListStrict("lib/can_lid", "lib/can_lid", dir, schemaShape, false)
	if err != nil {
		t.Fatalf("ListStrict failed: %v", err)
	}
	byKey := map[string]Preset{}
	for _, p := range list {
		byKey[p.Key] = p
	}

	p1 := byKey["food_28oz"]
	if p1.ComponentPresets["pull_tab"] != "heavy_duty" {
		t.Fatalf("expected component_presets.pull_tab=heavy_duty, got %#v", p1.ComponentPresets)
	}
	if _, hasTab := p1.Params["pull_tab"]; hasTab {
		t.Fatalf("expected pull_tab omitted from params when unmodified, got %#v", p1.Params)
	}

	p2 := byKey["food_28oz_hanging"]
	if p2.ComponentPresets["pull_tab"] != "heavy_duty" {
		t.Fatalf("expected component_presets.pull_tab=heavy_duty, got %#v", p2.ComponentPresets)
	}
	tabDiff, ok := p2.Params["pull_tab"].(map[string]any)
	if !ok || len(tabDiff) != 1 || tabDiff["hanging_hole"] != true {
		t.Fatalf("expected only hanging_hole=true override, got %#v", p2.Params["pull_tab"])
	}

	p3 := byKey["no_tab"]
	if len(p3.ComponentPresets) != 0 {
		t.Fatalf("expected empty component_presets for disabled group, got %#v", p3.ComponentPresets)
	}
	if val, exists := p3.Params["pull_tab"]; !exists || val != nil {
		t.Fatalf("expected pull_tab=nil in params for disabled group, got %#v", p3.Params)
	}

	// Rename preserves component_presets
	renamedKey, err := Rename("lib/can_lid", dir, "food_28oz", "library", "Large Food 28oz", "", nil)
	if err != nil || renamedKey != "large_food_28oz" {
		t.Fatalf("Rename failed: key=%q err=%v", renamedKey, err)
	}
	list, err = ListStrict("lib/can_lid", "lib/can_lid", dir, schemaShape, false)
	if err != nil {
		t.Fatal(err)
	}
	var foundRenamed *Preset
	for i := range list {
		if list[i].Key == "large_food_28oz" {
			foundRenamed = &list[i]
			break
		}
	}
	if foundRenamed == nil || foundRenamed.ComponentPresets["pull_tab"] != "heavy_duty" {
		t.Fatalf("expected component_presets preserved after rename, got %#v", foundRenamed)
	}
}
