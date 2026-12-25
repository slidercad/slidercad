package presets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

func setTestPresetEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "xdg-data"))
	t.Setenv("AppData", filepath.Join(root, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "AppData", "Local"))
	return root
}

func makeCanonicalModelDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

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

func TestListSynthesizesBaseAndReadsProjectPresetsV1(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "test_model_unique_123")
	raw := `{
		"presets": {
			"prusa": {
				"label": "Prusa Rod",
				"description": "12.7mm rod",
				"params": {"shaft_diameter": 12.7, "stale": true}
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "presets.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	defaults := map[string]any{"shaft_diameter": 10.0, "cap_style": "chamfer"}
	list, err := ListStrict("lib/test_model_unique_123", dir, defaults, nil)
	if err != nil {
		t.Fatalf("ListStrict failed: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 presets (base + prusa), got %d", len(list))
	}
	if list[0].Key != "base" || list[0].Label != "Base" {
		t.Fatalf("first preset must be synthesized Base, got %#v", list[0])
	}
	if list[1].Key != "prusa" || list[1].Params["shaft_diameter"] != 12.7 {
		t.Fatalf("unexpected library preset: %#v", list[1])
	}
	if _, hasStale := list[1].Params["stale"]; hasStale {
		t.Fatalf("stale key should have been stripped on load")
	}
}

func TestListUsesBaseSectionMetaAndSkipsBaseKeyInPresetsMap(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "test_custom_base_model")
	raw := `{
		"base": {
			"label": "Prusa Core One Spool",
			"description": "44 mm spool hub retaining clip",
			"tags": ["Spool", "spool", "Printer"],
			"verification": {"status": "verified", "note": "Printed well"}
		},
		"presets": {
			"base": {
				"label": "Should Be Ignored",
				"params": {"shaft_diameter": 99.0}
			},
			"mini": {
				"label": "Mini",
				"params": {"shaft_diameter": 8.0}
			}
		}
	}`
	if err := os.WriteFile(filepath.Join(dir, "presets.json"), []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}

	defaults := map[string]any{"shaft_diameter": 10.0}
	list := List("lib/test_custom_base_model", dir, defaults, nil)
	if len(list) != 2 {
		t.Fatalf("expected 2 presets (no duplicate base), got %d: %#v", len(list), list)
	}
	if list[0].Key != "base" || list[0].Label != "Prusa Core One Spool" || list[0].Description != "44 mm spool hub retaining clip" || list[0].Source != "base" {
		t.Fatalf("unexpected custom base preset: %#v", list[0])
	}
	if !slices.Equal(list[0].Tags, []string{"Printer", "Spool"}) {
		t.Fatalf("expected normalized base tags [Printer Spool], got %v", list[0].Tags)
	}
	if list[0].Verification == nil || list[0].Verification.Status != StatusVerified || list[0].Verification.Note != "Printed well" {
		t.Fatalf("expected base verification from envelope, got %#v", list[0].Verification)
	}
	if len(list[0].Params) != 0 {
		t.Fatalf("base preset params must stay empty, got %#v", list[0].Params)
	}
	if list[1].Key != "mini" {
		t.Fatalf("expected second preset 'mini', got %#v", list[1])
	}
}

func TestSaveSparseVsFullAndDelete(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "clip")
	defaults := map[string]any{
		"core": map[string]any{
			"diameter":  44.0,
			"thickness": 12.0,
		},
	}
	current := map[string]any{
		"core": map[string]any{
			"diameter":  44.0,
			"thickness": 6.0,
		},
	}

	// Sparse user save stores only changed fields
	key, err := Create("lib/clip", dir, CreateOptions{
		Label:       "Thin Clip",
		Description: "Half width",
		Scope:       "user",
		Values: Values{
			CurrentParams: current,
			Baseline:      defaults,
		},
	})
	if err != nil || key != "thin_clip" {
		t.Fatalf("Save sparse user failed: key=%q err=%v", key, err)
	}
	list := List("lib/clip", dir, defaults, nil)
	if len(list) != 2 || list[1].Source != "user" {
		t.Fatalf("expected user preset, got %#v", list)
	}
	coreMap := list[1].Params["core"].(map[string]any)
	if _, hasDia := coreMap["diameter"]; hasDia || coreMap["thickness"] != 6.0 {
		t.Fatalf("expected sparse diff with only thickness=6.0, got %#v", coreMap)
	}

	// A name in use in either scope is refused: changing a preset is Update's job.
	if _, err := Create("lib/clip", dir, CreateOptions{Label: "thin clip", Scope: "library"}); !errors.Is(err, ErrPresetExists) {
		t.Fatalf("Create with a taken name: err=%v, want ErrPresetExists", err)
	}
	if err := Delete("lib/clip", dir, "thin_clip", "user"); err != nil {
		t.Fatal(err)
	}

	// Complete-preset save (as used for standalone specs) stores all fields
	key2, err := Create("lib/clip", dir, CreateOptions{
		Label:       "Thin Clip",
		Description: "Shared full",
		Scope:       "library",
		Values: Values{
			FullSnapshot:  true,
			CurrentParams: current,
			Baseline:      defaults,
		},
	})
	if err != nil || key2 != "thin_clip" {
		t.Fatalf("Save full library failed: key=%q err=%v", key2, err)
	}
	if err := SetVerification("lib/clip", dir, "thin_clip", "library", &Verification{
		Status: StatusVerified,
		Note:   "Printed in PETG, snug fit",
	}); err != nil {
		t.Fatal(err)
	}
	list = List("lib/clip", dir, defaults, nil)
	if len(list) != 2 || list[1].Source != "library" {
		t.Fatalf("expected the library preset, got %#v", list)
	}
	if list[1].Verification == nil || list[1].Verification.Status != StatusVerified || list[1].Verification.Note != "Printed in PETG, snug fit" {
		t.Fatalf("expected verification preserved on library preset, got %#v", list[1].Verification)
	}
	coreMap = list[1].Params["core"].(map[string]any)
	if coreMap["diameter"] != 44.0 || coreMap["thickness"] != 6.0 {
		t.Fatalf("expected full snapshot with both fields, got %#v", coreMap)
	}

	// Verify the saved presets.json round-trips and carries no version envelope.
	diskBytes, err := os.ReadFile(filepath.Join(dir, "presets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var env PresetFile
	if err := json.Unmarshal(diskBytes, &env); err != nil {
		t.Fatal(err)
	}
	if clip, _ := env.Presets.Get("thin_clip"); clip.Label != "Thin Clip" {
		t.Fatalf("unexpected presets file on disk: %#v", env)
	}

	// Rename library preset and verify params and verification are preserved under the new key
	renamedKey, err := Rename("lib/clip", dir, "thin_clip", "library", "Slim Clip", "Updated note", nil)
	if err != nil || renamedKey != "slim_clip" {
		t.Fatalf("Rename failed: key=%q err=%v", renamedKey, err)
	}
	list = List("lib/clip", dir, defaults, nil)
	if len(list) != 2 || list[1].Key != "slim_clip" || list[1].Label != "Slim Clip" || list[1].Description != "Updated note" {
		t.Fatalf("unexpected preset after rename: %#v", list)
	}
	if list[1].Verification == nil || list[1].Verification.Status != StatusVerified || list[1].Verification.Note != "Printed in PETG, snug fit" {
		t.Fatalf("expected verification preserved after rename, got %#v", list[1].Verification)
	}

	// Delete library preset and verify canonical base cannot be deleted
	if err := Delete("lib/clip", dir, "base", "library"); err == nil {
		t.Fatalf("expected deleting base preset to fail")
	}
	if err := Delete("lib/clip", dir, "slim_clip", "library"); err != nil {
		t.Fatalf("Delete failed: %v", err)
	}
	list = List("lib/clip", dir, defaults, nil)
	if len(list) != 1 {
		t.Fatalf("expected 1 preset (base) remaining after delete, got %#v", list)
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

func TestVerificationLifecycleAndBaseMetadata(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "lid")
	defaults := map[string]any{"diameter": 150.0}

	list := List("lib/lid", dir, defaults, nil)
	if len(list) != 1 || list[0].Verification != nil || list[0].Label != "Base" {
		t.Fatalf("expected single unverified stock base preset, got %#v", list)
	}

	baseTags := []string{"Kitchen", "Lid"}
	if key, err := Rename("lib/lid", dir, "base", "base", "Base Lid", "Canonical", &baseTags); err != nil || key != "base" {
		t.Fatalf("Rename base failed: key=%q err=%v", key, err)
	}

	if err := SetVerification("lib/lid", dir, "base", "base", &Verification{
		Status: StatusVerified,
		Note:   "TPU 95A, 0.2mm layers",
	}); err != nil {
		t.Fatalf("SetVerification base failed: %v", err)
	}
	list = List("lib/lid", dir, defaults, nil)
	if len(list) != 1 || list[0].Label != "Base Lid" || list[0].Description != "Canonical" || !slices.Equal(list[0].Tags, []string{"Kitchen", "Lid"}) || list[0].Verification == nil || list[0].Verification.Status != StatusVerified || list[0].Verification.Note != "TPU 95A, 0.2mm layers" {
		t.Fatalf("unexpected base preset after verification: %#v", list)
	}

	if err := DowngradeBaseVerificationForFile(filepath.Join(dir, filepath.Base(dir)+".py")); err != nil {
		t.Fatalf("DowngradeBaseVerificationForFile failed: %v", err)
	}
	list = List("lib/lid", dir, defaults, nil)
	if list[0].Label != "Base Lid" || list[0].Description != "Canonical" || !slices.Equal(list[0].Tags, []string{"Kitchen", "Lid"}) || list[0].Verification == nil || list[0].Verification.Status != StatusUnverified || list[0].Verification.Note != "TPU 95A, 0.2mm layers" {
		t.Fatalf("expected downgraded status with preserved metadata and note, got %#v", list[0])
	}

	if err := SetVerification("lib/lid", dir, "base", "base", &Verification{Status: StatusUnverified, Note: ""}); err != nil {
		t.Fatalf("clearing base verification failed: %v", err)
	}
	// Base label/description/tags still keep presets.json alive until cleared too.
	list = List("lib/lid", dir, defaults, nil)
	if list[0].Verification != nil || list[0].Label != "Base Lid" {
		t.Fatalf("expected base metadata preserved after clearing verification, got %#v", list[0])
	}
	emptyTags := []string{}
	if _, err := Rename("lib/lid", dir, "base", "base", "", "", &emptyTags); err != nil {
		t.Fatalf("resetting base metadata failed: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "presets.json")); !os.IsNotExist(err) {
		t.Fatalf("expected empty presets.json to be removed after clearing base metadata and verification")
	}

	if _, err := Create("lib/lid", dir, CreateOptions{
		Label: "Small Bowl",
		Scope: "user",
		Values: Values{
			CurrentParams: map[string]any{"diameter": 98.0},
			Baseline:      defaults,
		},
	}); err != nil {
		t.Fatalf("Save user failed: %v", err)
	}
	if err := SetVerification("lib/lid", dir, "small_bowl", "user", &Verification{Status: StatusUsable, Note: "Slightly loose"}); err != nil {
		t.Fatalf("SetVerification user failed: %v", err)
	}
	list = List("lib/lid", dir, defaults, nil)
	if len(list) != 2 || list[1].Verification == nil || list[1].Verification.Status != StatusUsable || list[1].Verification.Note != "Slightly loose" {
		t.Fatalf("unexpected user preset verification: %#v", list)
	}

	if err := SetVerification("lib/lid", dir, "small_bowl", "user", &Verification{Status: StatusUnusable, Note: "Skirt too short"}); err != nil {
		t.Fatalf("SetVerification unusable failed: %v", err)
	}
	list = List("lib/lid", dir, defaults, nil)
	if list[1].Verification == nil || list[1].Verification.Status != StatusUnusable {
		t.Fatalf("expected unusable status, got %#v", list[1].Verification)
	}

	if _, err := ParseVerificationStatus("bogus"); err == nil {
		t.Fatalf("expected invalid status to fail parsing")
	}
}

func TestUpdateKeepsTheKeyAndAUserLayerSitsOnTheLibraryPreset(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "lid")
	defaults := map[string]any{
		"diameter": 150.0,
		"height":   10.0,
	}

	initial := `{
  "presets": {
    "anchor_round_6_cup": {
      "label": "Anchor Hocking Round 6-Cup (1.5 qt)",
      "description": "Original note",
      "verification": {"status": "verified", "note": "Snug fit"},
      "params": {
        "diameter": 187.3
      }
    }
  }
}
`
	if err := os.WriteFile(filepath.Join(dir, "presets.json"), []byte(initial), 0o644); err != nil {
		t.Fatal(err)
	}

	// Updating a hand-keyed library preset keeps its key and name; its verification goes back
	// to unverified, keeping the note.
	if err := Update("lib/lid", dir, "anchor_round_6_cup", "library", Values{
		CurrentParams: map[string]any{"diameter": 186.5, "height": 10.0},
		Baseline:      defaults,
	}); err != nil {
		t.Fatalf("Update library: %v", err)
	}
	list := List("lib/lid", dir, defaults, nil)
	if len(list) != 2 || list[1].Key != "anchor_round_6_cup" || list[1].Description != "Original note" ||
		list[1].Params["diameter"] != 186.5 {
		t.Fatalf("unexpected updated library preset: %#v", list)
	}
	if v := list[1].Verification; v == nil || v.Status != StatusUnverified || v.Note != "Snug fit" {
		t.Fatalf("expected verification reset with its note kept, got %#v", v)
	}

	// The user's update is a layer on the library preset, measured against it: the library
	// preset keeps its name and place, and the user's verification is their own.
	if err := Update("lib/lid", dir, "anchor_round_6_cup", "user", Values{
		CurrentParams: map[string]any{"diameter": 186.5, "height": 12.0},
		Baseline:      map[string]any{"diameter": 186.5, "height": 10.0},
	}); err != nil {
		t.Fatalf("Update user: %v", err)
	}
	list = List("lib/lid", dir, defaults, nil)
	got := list[1]
	if len(list) != 2 || got.Source != "library" || got.Label != "Anchor Hocking Round 6-Cup (1.5 qt)" ||
		got.Params["diameter"] != 186.5 || got.Verification != nil {
		t.Fatalf("expected the library preset with a user layer, got %#v", list)
	}
	if got.UserLayer == nil || got.UserLayer.Params["height"] != 12.0 || len(got.UserLayer.Params) != 1 {
		t.Fatalf("expected a layer holding only the changed height, got %#v", got.UserLayer)
	}
	if summary := LoadModelSummary("lib/lid", dir, false).Presets; len(summary) != 2 || !summary[1].UserLayer {
		t.Fatalf("expected the summary to mark the user layer, got %#v", summary)
	}

	// Renaming the library preset carries the layer with it.
	newKey, err := Rename("lib/lid", dir, "anchor_round_6_cup", "library", "Anchor 6-Cup", "", nil)
	if err != nil || newKey != "anchor_6_cup" {
		t.Fatalf("Rename: key=%q err=%v", newKey, err)
	}
	if list = List("lib/lid", dir, defaults, nil); list[1].UserLayer == nil {
		t.Fatalf("expected the layer to follow the rename, got %#v", list)
	}

	// Revert drops the layer and leaves the library preset as it was.
	if err := Revert("lib/lid", dir, "anchor_6_cup"); err != nil {
		t.Fatalf("Revert: %v", err)
	}
	if list = List("lib/lid", dir, defaults, nil); list[1].UserLayer != nil || list[1].Params["diameter"] != 186.5 {
		t.Fatalf("expected the library preset without a layer, got %#v", list)
	}
	if err := Revert("lib/lid", dir, "anchor_6_cup"); !errors.Is(err, ErrPresetNotFound) {
		t.Fatalf("Revert with no layer: err=%v, want ErrPresetNotFound", err)
	}

	// Updating the library preset takes in the user's layer, and deleting it drops one.
	for _, scope := range []string{"user", "library"} {
		if err := Update("lib/lid", dir, "anchor_6_cup", scope, Values{
			CurrentParams: map[string]any{"diameter": 185.0, "height": 10.0},
			Baseline:      defaults,
		}); err != nil {
			t.Fatalf("Update %s: %v", scope, err)
		}
	}
	if list = List("lib/lid", dir, defaults, nil); list[1].UserLayer != nil || list[1].Params["diameter"] != 185.0 {
		t.Fatalf("expected the library update to take in the layer, got %#v", list)
	}
	if err := Update("lib/lid", dir, "anchor_6_cup", "user", Values{
		CurrentParams: map[string]any{"diameter": 184.0},
		Baseline:      map[string]any{"diameter": 185.0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := Delete("lib/lid", dir, "anchor_6_cup", "library"); err != nil {
		t.Fatal(err)
	}
	if list = List("lib/lid", dir, defaults, nil); len(list) != 1 {
		t.Fatalf("expected deleting the library preset to drop its layer, got %#v", list)
	}

	if err := Update("lib/lid", dir, "missing", "user", Values{}); !errors.Is(err, ErrPresetNotFound) {
		t.Fatalf("Update of a missing preset: err=%v, want ErrPresetNotFound", err)
	}
	if err := Update("lib/lid", dir, "base", "library", Values{}); err == nil {
		t.Fatal("expected a library update of the base preset to be refused")
	}
}

func TestTheUserCanLayerChangesOnTheBasePreset(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "lid")
	defaults := map[string]any{"diameter": 150.0, "height": 10.0}
	if err := os.WriteFile(filepath.Join(dir, "presets.json"), []byte(`{"base": {"label": "Standard Lid"}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := Update("lib/lid", dir, "base", "user", Values{
		CurrentParams: map[string]any{"diameter": 150.0, "height": 14.0},
		Baseline:      defaults,
	}); err != nil {
		t.Fatalf("Update base: %v", err)
	}
	base := List("lib/lid", dir, defaults, nil)[0]
	if base.Label != "Standard Lid" || base.UserLayer == nil || base.UserLayer.Params["height"] != 14.0 {
		t.Fatalf("expected the base preset with the user's layer, got %#v", base)
	}
	if summary := LoadModelSummary("lib/lid", dir, false).Presets; !summary[0].UserLayer {
		t.Fatalf("expected the base summary to mark the layer, got %#v", summary)
	}
	if err := SetVerification("lib/lid", dir, "base", "user", &Verification{Status: StatusUsable}); err != nil {
		t.Fatal(err)
	}
	if base = List("lib/lid", dir, defaults, nil)[0]; base.Verification == nil || base.Verification.Status != StatusUsable {
		t.Fatalf("expected the layer's own verification, got %#v", base.Verification)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "presets.json"))
	if err != nil || strings.Contains(string(raw), "height") || strings.Contains(string(raw), "usable") {
		t.Fatalf("expected the library file untouched, got %s (%v)", raw, err)
	}

	if err := Revert("lib/lid", dir, "base"); err != nil {
		t.Fatalf("Revert base: %v", err)
	}
	if base = List("lib/lid", dir, defaults, nil)[0]; base.UserLayer != nil || base.Verification != nil {
		t.Fatalf("expected the base preset as the library has it, got %#v", base)
	}
}

func TestSharedDirectoryStemPresetScoping(t *testing.T) {
	setTestPresetEnv(t)
	sharedDir := filepath.Join(t.TempDir(), "shared_scripts")
	if err := os.MkdirAll(sharedDir, 0o755); err != nil {
		t.Fatal(err)
	}

	alphaID := "code-cad/shared_scripts/alpha"
	betaID := "code-cad/shared_scripts/beta"
	defaults := map[string]any{"size": 10.0}

	if got := LibraryPresetPath(alphaID, sharedDir); got != filepath.Join(sharedDir, "alpha.presets.json") {
		t.Fatalf("LibraryPresetPath(alpha) = %q", got)
	}
	if got := LibraryPresetPath(betaID, sharedDir); got != filepath.Join(sharedDir, "beta.presets.json") {
		t.Fatalf("LibraryPresetPath(beta) = %q", got)
	}
	canonicalDir := filepath.Join(sharedDir, "gamma")
	if got := LibraryPresetPath("code-cad/shared_scripts/gamma", canonicalDir); got != filepath.Join(canonicalDir, "presets.json") {
		t.Fatalf("LibraryPresetPath(canonical gamma) = %q", got)
	}
	if got := LibraryPresetPathForScript(filepath.Join(sharedDir, "alpha.py")); got != filepath.Join(sharedDir, "alpha.presets.json") {
		t.Fatalf("LibraryPresetPathForScript(alpha.py) = %q", got)
	}
	if got := LibraryPresetPathForScript(filepath.Join(canonicalDir, "gamma.py")); got != filepath.Join(canonicalDir, "presets.json") {
		t.Fatalf("LibraryPresetPathForScript(gamma.py) = %q", got)
	}

	// Save presets for alpha and beta in the same directory; verify complete isolation
	if _, err := Create(alphaID, sharedDir, CreateOptions{Label: "Alpha Large", Scope: "library", Values: Values{CurrentParams: map[string]any{"size": 40.0}, Baseline: defaults}}); err != nil {
		t.Fatalf("Save alpha failed: %v", err)
	}
	if _, err := Create(betaID, sharedDir, CreateOptions{Label: "Beta Small", Scope: "library", Values: Values{CurrentParams: map[string]any{"size": 5.0}, Baseline: defaults}}); err != nil {
		t.Fatalf("Save beta failed: %v", err)
	}

	alphaList, err := ListStrict(alphaID, sharedDir, defaults, nil)
	if err != nil {
		t.Fatalf("ListStrict alpha failed: %v", err)
	}
	if len(alphaList) != 2 || alphaList[1].Key != "alpha_large" || alphaList[1].Params["size"] != 40.0 {
		t.Fatalf("unexpected alpha presets: %#v", alphaList)
	}

	betaList, err := ListStrict(betaID, sharedDir, defaults, nil)
	if err != nil {
		t.Fatalf("ListStrict beta failed: %v", err)
	}
	if len(betaList) != 2 || betaList[1].Key != "beta_small" || betaList[1].Params["size"] != 5.0 {
		t.Fatalf("unexpected beta presets: %#v", betaList)
	}

	// base verification and DowngradeBaseVerificationForFile scope to alpha.presets.json only
	if err := SetVerification(alphaID, sharedDir, "base", "base", &Verification{Status: StatusVerified, Note: "Alpha print OK"}); err != nil {
		t.Fatalf("SetVerification base alpha failed: %v", err)
	}
	if err := SetVerification(betaID, sharedDir, "base", "base", &Verification{Status: StatusVerified, Note: "Beta print OK"}); err != nil {
		t.Fatalf("SetVerification base beta failed: %v", err)
	}
	if err := DowngradeBaseVerificationForFile(filepath.Join(sharedDir, "alpha.py")); err != nil {
		t.Fatalf("DowngradeBaseVerificationForFile failed: %v", err)
	}
	alphaList, _ = ListStrict(alphaID, sharedDir, defaults, nil)
	betaList, _ = ListStrict(betaID, sharedDir, defaults, nil)
	if alphaList[0].Verification == nil || alphaList[0].Verification.Status != StatusUnverified || alphaList[0].Verification.Note != "Alpha print OK" {
		t.Fatalf("expected alpha base downgraded with note preserved, got %#v", alphaList[0].Verification)
	}
	if betaList[0].Verification == nil || betaList[0].Verification.Status != StatusVerified {
		t.Fatalf("expected beta base untouched, got %#v", betaList[0].Verification)
	}
}

func TestMalformedOrWrongSchemaPresetsPreservedOnDisk(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "corrupt_model")
	presetPath := filepath.Join(dir, "presets.json")
	defaults := map[string]any{"width": 10.0}

	malformed := []byte("{broken json: [1, 2")
	if err := os.WriteFile(presetPath, malformed, 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := ListStrict("lib/corrupt_model", dir, defaults, nil); err == nil {
		t.Fatalf("expected ListStrict to error on malformed JSON")
	}
	if _, err := Create("lib/corrupt_model", dir, CreateOptions{Label: "New", Scope: "library", Values: Values{CurrentParams: map[string]any{"width": 20.0}, Baseline: defaults}}); err == nil {
		t.Fatalf("expected Save to error on malformed library presets.json")
	}
	if err := SetVerification("lib/corrupt_model", dir, "base", "base", &Verification{Status: StatusVerified}); err == nil {
		t.Fatalf("expected SetVerification to error on malformed presets.json")
	}
	if err := Delete("lib/corrupt_model", dir, "x", "library"); err == nil {
		t.Fatalf("expected Delete to error on malformed presets.json")
	}
	if _, err := Rename("lib/corrupt_model", dir, "x", "library", "Y", "", nil); err == nil {
		t.Fatalf("expected Rename to error on malformed presets.json")
	}
	if err := DowngradeBaseVerificationForFile(filepath.Join(dir, filepath.Base(dir)+".py")); err == nil {
		t.Fatalf("expected DowngradeBaseVerificationForFile to error on malformed presets.json")
	}

	afterMalformed, err := os.ReadFile(presetPath)
	if err != nil || string(afterMalformed) != string(malformed) {
		t.Fatalf("malformed presets.json must never be wiped or modified, got %q err=%v", afterMalformed, err)
	}

	// A preset file carrying keys this build does not know (including the retired
	// schema_version envelope) is read normally: unknown keys are ignored, not rejected.
	unknownKeys := []byte(`{"schema_version": 2, "future_key": true, "presets": {"a": {"label": "A", "params": {"width": 15}}}}`)
	if err := os.WriteFile(presetPath, unknownKeys, 0o644); err != nil {
		t.Fatal(err)
	}
	listed, err := ListStrict("lib/corrupt_model", dir, defaults, nil)
	if err != nil {
		t.Fatalf("unknown keys must not be a read error: %v", err)
	}
	var foundA bool
	for _, p := range listed {
		if p.Key == "a" && p.Label == "A" {
			foundA = true
		}
	}
	if !foundA {
		t.Fatalf("expected preset \"a\" to load alongside unknown keys, got %#v", listed)
	}
}

func TestUserPresetsCanonicalModelIDWindowsSafeAndCollisionFree(t *testing.T) {
	setTestPresetEnv(t)
	dirA := makeCanonicalModelDir(t, "bin")
	dirB := makeCanonicalModelDir(t, "bin")
	defaults := map[string]any{"width": 42.0}

	idA := "code-cad/gridfinity/bin"
	idB := "personal/gridfinity/bin"
	idUnderscore := "code-cad/gridfinity_bin"

	if _, err := Create(idA, dirA, CreateOptions{Label: "Wide", Description: "Lib A wide", Scope: "user", Values: Values{CurrentParams: map[string]any{"width": 84.0}, Baseline: defaults}}); err != nil {
		t.Fatalf("Save lib A failed: %v", err)
	}
	if _, err := Create(idB, dirB, CreateOptions{Label: "Wide", Description: "Lib B wide", Scope: "user", Values: Values{CurrentParams: map[string]any{"width": 126.0}, Baseline: defaults}}); err != nil {
		t.Fatalf("Save lib B failed: %v", err)
	}
	if _, err := Create(idUnderscore, dirA, CreateOptions{Label: "Wide", Description: "Underscore wide", Scope: "user", Values: Values{CurrentParams: map[string]any{"width": 168.0}, Baseline: defaults}}); err != nil {
		t.Fatalf("Save underscore ID failed: %v", err)
	}

	listA, err := ListStrict(idA, dirA, defaults, nil)
	if err != nil {
		t.Fatal(err)
	}
	listB, err := ListStrict(idB, dirB, defaults, nil)
	if err != nil {
		t.Fatal(err)
	}
	listUnderscore, err := ListStrict(idUnderscore, dirA, defaults, nil)
	if err != nil {
		t.Fatal(err)
	}

	if len(listA) != 2 || listA[1].Params["width"] != 84.0 {
		t.Fatalf("unexpected lib A presets: %#v", listA)
	}
	if len(listB) != 2 || listB[1].Params["width"] != 126.0 {
		t.Fatalf("unexpected lib B presets: %#v", listB)
	}
	if len(listUnderscore) != 2 || listUnderscore[1].Params["width"] != 168.0 {
		t.Fatalf("unexpected underscore ID presets (collision?): %#v", listUnderscore)
	}

	pathA, err := userPresetPath(idA)
	if err != nil {
		t.Fatal(err)
	}
	pathUnderscore, err := userPresetPath(idUnderscore)
	if err != nil {
		t.Fatal(err)
	}
	if pathA == pathUnderscore {
		t.Fatalf("expected distinct user preset files for %q and %q, both mapped to %q", idA, idUnderscore, pathA)
	}
	sumA := sha256.Sum256([]byte(idA))
	wantNameA := "gridfinity_bin--" + hex.EncodeToString(sumA[:4]) + ".json"
	if filepath.Base(filepath.Dir(pathA)) != "code-cad" || filepath.Base(pathA) != wantNameA {
		t.Fatalf("unexpected user preset path %q, want dir=code-cad base=%q", pathA, wantNameA)
	}

	// Ensure Windows-unsafe characters in modelID never reach filename
	unsafePath, err := userPresetPath(`my:lib/sub\part?name*<1>`)
	if err != nil {
		t.Fatal(err)
	}
	base := filepath.Base(unsafePath)
	if strings.ContainsAny(base, `\/:*?"<>|`) {
		t.Fatalf("user preset filename %q contains Windows-unsafe characters", base)
	}
}

func TestConcurrentPresetMutationsUnderRace(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "concurrent_part")
	modelID := "lib/concurrent_part"
	defaults := map[string]any{"val": 1.0}

	const workers = 10
	var wg sync.WaitGroup
	errCh := make(chan error, workers*3)

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			label := fmt.Sprintf("Variant %d", idx)
			key, err := Create(modelID, dir, CreateOptions{Label: label, Description: "concurrent save", Scope: "library", Values: Values{CurrentParams: map[string]any{"val": float64(idx + 2)}, Baseline: defaults}})
			if err != nil {
				errCh <- fmt.Errorf("Save(%d): %w", idx, err)
				return
			}
			if err := SetVerification(modelID, dir, key, "library", &Verification{Status: StatusVerified, Note: label}); err != nil {
				errCh <- fmt.Errorf("SetVerification(%d): %w", idx, err)
				return
			}
			if _, err := ListStrict(modelID, dir, defaults, nil); err != nil {
				errCh <- fmt.Errorf("ListStrict(%d): %w", idx, err)
				return
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	finalList, err := ListStrict(modelID, dir, defaults, nil)
	if err != nil {
		t.Fatalf("final ListStrict failed: %v", err)
	}
	if len(finalList) != workers+1 {
		t.Fatalf("expected %d presets (base + %d concurrent saves), got %d", workers+1, workers, len(finalList))
	}
}

func TestComponentPresetReferencesAndNullableGroups(t *testing.T) {
	setTestPresetEnv(t)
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

	list, err := ListStrict("lib/can_lid", dir, schemaShape, nil)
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
	list, err = ListStrict("lib/can_lid", dir, schemaShape, nil)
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

// readUserFileForTest loads a model's user-scope preset file straight from disk.
func readUserFileForTest(t *testing.T, modelID string) PresetFile {
	t.Helper()
	path, err := userPresetPath(modelID)
	if err != nil {
		t.Fatalf("userPresetPath(%q): %v", modelID, err)
	}
	file, err := readPresetFile(path)
	if err != nil {
		t.Fatalf("readPresetFile(%q): %v", path, err)
	}
	return file
}

func saveUserPresetForTest(t *testing.T, modelID, dir, label string) {
	t.Helper()
	defaults := map[string]any{"core": map[string]any{"thickness": 10.0}}
	current := map[string]any{"core": map[string]any{"thickness": 4.0}}
	if _, err := Create(modelID, dir, CreateOptions{
		Label: label,
		Scope: "user",
		Values: Values{
			CurrentParams: current,
			Baseline:      defaults,
		},
	}); err != nil {
		t.Fatalf("Save(%q): %v", modelID, err)
	}
}

func TestUserPinWinsOverProjectPinAndSurvivesWithoutOwnPresets(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "clip")

	// A library ships a preferred preset in its library preset file.
	libPath := LibraryPresetPath("lib/clip", dir)
	if err := os.WriteFile(libPath, []byte(`{"preferred":"shipped","presets":{"shipped":{"label":"Shipped"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := PreferredKey("lib/clip", dir); got != "shipped" {
		t.Fatalf("library pin: PreferredKey = %q, want %q", got, "shipped")
	}
	if got := LoadModelSummary("lib/clip", dir, false).Preferred; got != "shipped" {
		t.Fatalf("library pin: summary Preferred = %q, want %q", got, "shipped")
	}

	// A user pin overrides it, and is kept even though the user file holds no presets of its own.
	if err := SetUserPreferred("lib/clip", dir, "shipped"); err != nil {
		t.Fatal(err)
	}
	userFile := readUserFileForTest(t, "lib/clip")
	if userFile.Preferred != "shipped" || userFile.Presets.Len() != 0 {
		t.Fatalf("expected pin-only user file, got %#v", userFile)
	}
	if userFile.Model != "lib/clip" {
		t.Fatalf("expected provenance 'lib/clip', got %q", userFile.Model)
	}

	// Resetting to Base while the library ships a library pin records "base" in user scope
	// so PreferredKey returns "" (Base) rather than falling back to the library pin.
	if err := SetUserPreferred("lib/clip", dir, "base"); err != nil {
		t.Fatal(err)
	}
	userFile = readUserFileForTest(t, "lib/clip")
	if userFile.Preferred != "base" {
		t.Fatalf("expected explicit 'base' override, got %#v", userFile)
	}
	if got := PreferredKey("lib/clip", dir); got != "" {
		t.Fatalf("after resetting to base: PreferredKey = %q, want empty", got)
	}
	if got := LoadModelSummary("lib/clip", dir, false).Preferred; got != "" {
		t.Fatalf("after resetting to base: summary Preferred = %q, want empty", got)
	}

	// Deleting an unrelated user preset preserves the explicit "base" override.
	saveUserPresetForTest(t, "lib/clip", dir, "Temp")
	if err := Delete("lib/clip", dir, "temp", "user"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got := PreferredKey("lib/clip", dir); got != "" {
		t.Fatalf("after deleting unrelated preset: PreferredKey = %q, want empty", got)
	}

	// Without a library pin, resetting to Base clears the user pin and leaves no empty file behind.
	if err := os.WriteFile(libPath, []byte(`{"presets":{"shipped":{"label":"Shipped"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetUserPreferred("lib/clip", dir, ""); err != nil {
		t.Fatal(err)
	}
	path, err := userPresetPath("lib/clip")
	if err != nil {
		t.Fatal(err)
	}
	if _, serr := os.Stat(path); !os.IsNotExist(serr) {
		t.Fatalf("expected empty user preset file to be removed, stat err = %v", serr)
	}
	if got := PreferredKey("lib/clip", dir); got != "" {
		t.Fatalf("without library pin: PreferredKey = %q, want empty", got)
	}
}

func TestDeleteClearsPinAndRenameCarriesItAcrossScopes(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "clip")
	defaults := map[string]any{"core": map[string]any{"thickness": 10.0}}

	saveUserPresetForTest(t, "lib/clip", dir, "Thin Clip")
	if err := SetUserPreferred("lib/clip", dir, "thin_clip"); err != nil {
		t.Fatal(err)
	}

	// Renaming in user scope keeps the pin pointed at the same preset.
	newKey, err := Rename("lib/clip", dir, "thin_clip", "user", "Slim Clip", "", nil)
	if err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if newKey != "slim_clip" {
		t.Fatalf("Rename key = %q, want slim_clip", newKey)
	}
	if got := PreferredKey("lib/clip", dir); got != "slim_clip" {
		t.Fatalf("after rename: PreferredKey = %q, want slim_clip", got)
	}

	// A pin in the user file naming a library preset follows a rename there.
	if _, err := Create("lib/clip", dir, CreateOptions{
		Label: "Wide Clip",
		Scope: "library",
		Values: Values{
			FullSnapshot:  true,
			CurrentParams: map[string]any{"core": map[string]any{"thickness": 4.0}},
			Baseline:      defaults,
		},
	}); err != nil {
		t.Fatalf("Create library: %v", err)
	}
	if err := SetUserPreferred("lib/clip", dir, "wide_clip"); err != nil {
		t.Fatal(err)
	}
	if _, err := Rename("lib/clip", dir, "wide_clip", "library", "Trim Clip", "", nil); err != nil {
		t.Fatalf("Rename library: %v", err)
	}
	if got := PreferredKey("lib/clip", dir); got != "trim_clip" {
		t.Fatalf("cross-scope rename: PreferredKey = %q, want trim_clip", got)
	}

	// Deleting the pinned preset leaves no dangling pin behind.
	if err := Delete("lib/clip", dir, "trim_clip", "library"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if got := PreferredKey("lib/clip", dir); got != "" {
		t.Fatalf("after delete: PreferredKey = %q, want empty", got)
	}
}

func TestReconcileUserPresetsAdoptsMovedModel(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "can_lid")

	saveUserPresetForTest(t, "lib/models/can_lid", dir, "Tall Lid")
	if err := SetUserPreferred("lib/models/can_lid", dir, "tall_lid"); err != nil {
		t.Fatal(err)
	}
	oldPath, err := userPresetPath("lib/models/can_lid")
	if err != nil {
		t.Fatal(err)
	}

	// The model moved to the library root, so discovery now reports a different ID.
	res, err := ReconcileUserPresets([]string{"lib/can_lid", "lib/other"})
	if err != nil {
		t.Fatalf("ReconcileUserPresets: %v", err)
	}
	if res.Adopted["lib/can_lid"] != "lib/models/can_lid" {
		t.Fatalf("expected adoption of lib/models/can_lid, got %#v", res.Adopted)
	}
	if _, serr := os.Stat(oldPath); !os.IsNotExist(serr) {
		t.Fatalf("expected orphan file to be moved, stat err = %v", serr)
	}

	adopted := readUserFileForTest(t, "lib/can_lid")
	if adopted.Model != "lib/can_lid" {
		t.Fatalf("expected rewritten provenance, got %q", adopted.Model)
	}
	if adopted.Preferred != "tall_lid" {
		t.Fatalf("expected pin to survive adoption, got %q", adopted.Preferred)
	}
	if !adopted.Presets.Has("tall_lid") {
		t.Fatalf("expected preset to survive adoption, got %#v", adopted.Presets)
	}

	// A second pass has nothing left to do.
	again, err := ReconcileUserPresets([]string{"lib/can_lid", "lib/other"})
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Adopted) != 0 {
		t.Fatalf("expected idempotent pass, got %#v", again.Adopted)
	}
}

func TestReconcileUserPresetsLeavesRiskyMatchesAlone(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "clip")

	// Two discovered models share the orphan's stem, so adoption would be a guess.
	saveUserPresetForTest(t, "lib/models/clip", dir, "Thin Clip")
	res, err := ReconcileUserPresets([]string{"lib/gridfinity/clip", "lib/rack/clip"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Adopted) != 0 {
		t.Fatalf("expected no adoption for an ambiguous stem, got %#v", res.Adopted)
	}
	if len(res.Ambiguous) != 1 || res.Ambiguous[0] != "lib/models/clip" {
		t.Fatalf("expected lib/models/clip reported ambiguous, got %#v", res.Ambiguous)
	}
	if _, err := os.Stat(mustUserPath(t, "lib/models/clip")); err != nil {
		t.Fatalf("ambiguous orphan must stay in place: %v", err)
	}

	// A match in another library is not a match: libraries are independent namespaces.
	res, err = ReconcileUserPresets([]string{"other-lib/clip"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Adopted) != 0 {
		t.Fatalf("expected no cross-library adoption, got %#v", res.Adopted)
	}

	// A model that still exists is never treated as an orphan.
	res, err = ReconcileUserPresets([]string{"lib/models/clip"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Adopted) != 0 || len(res.Ambiguous) != 0 {
		t.Fatalf("expected a known model to be left alone, got %#v / %#v", res.Adopted, res.Ambiguous)
	}
}

func mustUserPath(t *testing.T, modelID string) string {
	t.Helper()
	path, err := userPresetPath(modelID)
	if err != nil {
		t.Fatalf("userPresetPath(%q): %v", modelID, err)
	}
	return path
}

func TestReconcileSkipsFilesWithoutProvenance(t *testing.T) {
	setTestPresetEnv(t)

	// A file written before provenance was recorded has nothing to match on, so it stays put.
	path := mustUserPath(t, "lib/models/legacy")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"presets":{"old":{"label":"Old"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	res, err := ReconcileUserPresets([]string{"lib/legacy"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Adopted) != 0 {
		t.Fatalf("expected no adoption without provenance, got %#v", res.Adopted)
	}
	if _, serr := os.Stat(path); serr != nil {
		t.Fatalf("expected provenanceless file preserved: %v", serr)
	}
}

// A user-scope rename or delete never writes the library's presets.json, even when its pin names
// the renamed key or names nothing that exists. The library may be read-only, and its pin is the
// author's.
func TestUserScopeChangesNeverWriteProjectFile(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "bin")
	libPath := LibraryPresetPath("lib/bin", dir)
	shipped := []byte(`{"preferred":"2x2x6u","presets":{"2x2x6u":{"label":"2x2x6u"}}}`)
	if err := os.WriteFile(libPath, shipped, 0o644); err != nil {
		t.Fatal(err)
	}
	unchanged := func(step string) {
		t.Helper()
		got, err := os.ReadFile(libPath)
		if err != nil || string(got) != string(shipped) {
			t.Fatalf("%s rewrote the library's presets.json: %s (err %v)", step, got, err)
		}
	}

	// The user's changes to the library's preset, which a user-scope rename cannot take away
	// from it, then reverted.
	if err := Update("lib/bin", dir, "2x2x6u", "user", Values{
		CurrentParams: map[string]any{"size": 3.0},
		Baseline:      map[string]any{"size": 2.0},
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	unchanged("user-scope update")
	if _, err := Rename("lib/bin", dir, "2x2x6u", "user", "My 2x2x6u", "", nil); !errors.Is(err, ErrPresetExists) {
		t.Fatalf("user-scope rename of a library preset: err=%v, want ErrPresetExists", err)
	}
	if got := PreferredKey("lib/bin", dir); got != "2x2x6u" {
		t.Fatalf("library pin = %q, want it still on the library's 2x2x6u", got)
	}
	if err := Revert("lib/bin", dir, "2x2x6u"); err != nil {
		t.Fatalf("Revert: %v", err)
	}
	unchanged("user-scope revert")

	// A stale library pin is left for its author, not cleared by the user's delete.
	shipped = []byte(`{"preferred":"gone","presets":{"2x2x6u":{"label":"2x2x6u"}}}`)
	if err := os.WriteFile(libPath, shipped, 0o644); err != nil {
		t.Fatal(err)
	}
	saveUserPresetForTest(t, "lib/bin", dir, "Tall")
	if err := Delete("lib/bin", dir, "tall", "user"); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	unchanged("user-scope delete with a stale library pin")
}

// Renaming the library's preset moves the user's pin and their layer on it along with it.
func TestProjectRenameCarriesTheUsersPinAndLayer(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "clip")
	libPath := LibraryPresetPath("lib/clip", dir)
	if err := os.WriteFile(libPath, []byte(`{"presets":{"thin":{"label":"Thin"},"slim_old":{"label":"Old"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	defaults := map[string]any{"size": 2.0}
	if err := Update("lib/clip", dir, "thin", "user", Values{
		CurrentParams: map[string]any{"size": 3.0},
		Baseline:      defaults,
	}); err != nil {
		t.Fatal(err)
	}
	if err := SetUserPreferred("lib/clip", dir, "thin"); err != nil {
		t.Fatal(err)
	}
	saveUserPresetForTest(t, "lib/clip", dir, "Slim")
	if _, err := Rename("lib/clip", dir, "thin", "library", "Slim", "", nil); !errors.Is(err, ErrPresetExists) {
		t.Fatalf("rename onto a user preset's key: err=%v, want ErrPresetExists", err)
	}
	if _, err := Rename("lib/clip", dir, "thin", "library", "Narrow", "", nil); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if got := PreferredKey("lib/clip", dir); got != "narrow" {
		t.Fatalf("PreferredKey = %q, want narrow", got)
	}
	if list := List("lib/clip", dir, defaults, nil); list[1].Key != "narrow" || list[1].UserLayer == nil {
		t.Fatalf("expected the layer under the new key, got %#v", list)
	}
}

func TestMoveToProjectKeepsThePresetAndItsPin(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "clip")
	libPath := LibraryPresetPath("lib/clip", dir)
	if err := os.WriteFile(libPath, []byte(`{"presets":{"thin":{"label":"Thin"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	defaults := map[string]any{"core": map[string]any{"thickness": 10.0}}
	saveUserPresetForTest(t, "lib/clip", dir, "Slim")
	if err := SetUserPreferred("lib/clip", dir, "slim"); err != nil {
		t.Fatal(err)
	}

	if err := MoveToLibrary("lib/clip", dir, "slim"); err != nil {
		t.Fatalf("MoveToLibrary: %v", err)
	}
	list := List("lib/clip", dir, defaults, nil)
	moved := list[len(list)-1]
	if moved.Key != "slim" || moved.Source != "library" || moved.UserLayer != nil {
		t.Fatalf("expected slim as a library preset with no user layer, got %#v", moved)
	}
	if got := moved.Params["core"].(map[string]any)["thickness"]; got != 4.0 {
		t.Fatalf("moved values: thickness = %v, want 4", got)
	}
	if got := PreferredKey("lib/clip", dir); got != "slim" {
		t.Fatalf("PreferredKey = %q, want slim", got)
	}

	// The user's changes to a library preset are not a preset of their own to move.
	if err := Update("lib/clip", dir, "thin", "user", Values{
		CurrentParams: map[string]any{"core": map[string]any{"thickness": 3.0}},
		Baseline:      defaults,
	}); err != nil {
		t.Fatal(err)
	}
	if err := MoveToLibrary("lib/clip", dir, "thin"); !errors.Is(err, ErrPresetExists) {
		t.Fatalf("moving a user layer: err=%v, want ErrPresetExists", err)
	}
	if err := MoveToLibrary("lib/clip", dir, "missing"); !errors.Is(err, ErrPresetNotFound) {
		t.Fatalf("moving a missing preset: err=%v, want ErrPresetNotFound", err)
	}
}

func TestPresetsKeepTheirFileOrder(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "bolt")
	const modelID = "lib/bolt"
	raw := `{"presets": {
		"m5": {"label": "M5", "params": {"size": 5}},
		"m10": {"label": "M10", "params": {"size": 10}},
		"m3": {"label": "M3", "params": {"size": 3}}
	}}`
	presetsPath := filepath.Join(dir, "presets.json")
	if err := os.WriteFile(presetsPath, []byte(raw), 0o644); err != nil {
		t.Fatal(err)
	}
	defaults := map[string]any{"size": 4.0}
	listKeys := func() []string {
		var keys []string
		for _, p := range List(modelID, dir, defaults, nil) {
			keys = append(keys, p.Key)
		}
		return keys
	}
	save := func(label, scope string, size float64) {
		t.Helper()
		if _, err := Create(modelID, dir, CreateOptions{
			Label: label,
			Scope: scope,
			Values: Values{
				CurrentParams: map[string]any{"size": size},
				Baseline:      defaults,
			},
		}); err != nil {
			t.Fatalf("Save(%q, %s): %v", label, scope, err)
		}
	}

	if got := listKeys(); !slices.Equal(got, []string{"base", "m5", "m10", "m3"}) {
		t.Fatalf("listed %v, want the file's order after base", got)
	}

	// The user's presets follow the library's; a library preset the user changed keeps its place.
	save("A user preset", "user", 7)
	if err := Update(modelID, dir, "m10", "user", Values{
		CurrentParams: map[string]any{"size": 11.0},
		Baseline:      map[string]any{"size": 10.0},
	}); err != nil {
		t.Fatal(err)
	}
	if got := listKeys(); !slices.Equal(got, []string{"base", "m5", "m10", "m3", "a_user_preset"}) {
		t.Fatalf("with user presets listed %v", got)
	}

	// Saving into the library's file adds at the end and leaves the rest where they were,
	// and renaming keeps the preset's place.
	save("M4", "library", 4.5)
	if err := Update(modelID, dir, "m5", "library", Values{
		CurrentParams: map[string]any{"size": 5.5},
		Baseline:      defaults,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := Rename(modelID, dir, "m10", "library", "M12", "", nil); err != nil {
		t.Fatal(err)
	}
	disk, err := os.ReadFile(presetsPath)
	if err != nil {
		t.Fatal(err)
	}
	var file PresetFile
	if err := json.Unmarshal(disk, &file); err != nil {
		t.Fatal(err)
	}
	var onDisk []string
	for k := range file.Presets.All() {
		onDisk = append(onDisk, k)
	}
	if !slices.Equal(onDisk, []string{"m5", "m12", "m3", "m4"}) {
		t.Fatalf("presets.json order = %v", onDisk)
	}
}

func TestTagSlugAndNormalizeTags(t *testing.T) {
	if got := TagSlug("  3D Print!!  "); got != "3d-print" {
		t.Fatalf("TagSlug = %q, want 3d-print", got)
	}
	if got := TagSlug("---"); got != "" {
		t.Fatalf("TagSlug(---) = %q, want empty", got)
	}
	got := NormalizeTags([]string{"  Functional  ", "functional", "3D Print!!", "3d-print", "---", "   "})
	want := []string{"3D Print!!", "Functional"}
	if !slices.Equal(got, want) {
		t.Fatalf("NormalizeTags = %v, want %v", got, want)
	}
	if empty := NormalizeTags([]string{"---", "  "}); empty != nil {
		t.Fatalf("NormalizeTags(empty) = %v, want nil", empty)
	}
}

func TestPresetTagsLifecycleAndSummaries(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "bracket")
	const modelID = "lib/bracket"
	defaults := map[string]any{"width": 20.0}
	listSummaries := func() []PresetSummary { return LoadModelSummary(modelID, dir, false).Presets }

	// Empty initially.
	if got := listSummaries(); got != nil {
		t.Fatalf("initial summaries = %v, want nil", got)
	}

	// Save library presets with tags.
	if _, err := Create(modelID, dir, CreateOptions{
		Label:       "Heavy",
		Description: "Thick wall",
		Scope:       "library",
		Tags:        []string{"  Structural ", "structural", "Heavy Duty"},
		Values: Values{
			CurrentParams: map[string]any{"width": 30.0},
			Baseline:      defaults,
		},
	}); err != nil {
		t.Fatalf("Save library: %v", err)
	}
	if _, err := Create(modelID, dir, CreateOptions{
		Label: "Light",
		Scope: "library",
		Values: Values{
			CurrentParams: map[string]any{"width": 15.0},
			Baseline:      defaults,
		},
	}); err != nil {
		t.Fatalf("Save Light: %v", err)
	}

	// Updating Heavy's values keeps its tags.
	if err := Update(modelID, dir, "heavy", "library", Values{
		CurrentParams: map[string]any{"width": 32.0},
		Baseline:      defaults,
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	listed := List(modelID, dir, defaults, nil)
	if !slices.Equal(listed[1].Tags, []string{"Heavy Duty", "Structural"}) {
		t.Fatalf("Heavy tags after Update = %v", listed[1].Tags)
	}

	// SetVerification preserves tags.
	if err := SetVerification(modelID, dir, "heavy", "library", &Verification{Status: StatusVerified}); err != nil {
		t.Fatalf("SetVerification: %v", err)
	}
	listed = List(modelID, dir, defaults, nil)
	if !slices.Equal(listed[1].Tags, []string{"Heavy Duty", "Structural"}) {
		t.Fatalf("Heavy tags after SetVerification = %v", listed[1].Tags)
	}

	// The user changes Heavy, which keeps the library's tags, and adds a preset of their own.
	if err := Update(modelID, dir, "heavy", "user", Values{
		CurrentParams: map[string]any{"width": 35.0},
		Baseline:      map[string]any{"width": 32.0},
	}); err != nil {
		t.Fatalf("Update user: %v", err)
	}
	if _, err := Create(modelID, dir, CreateOptions{
		Label: "Mini",
		Scope: "user",
		Tags:  []string{"Small"},
		Values: Values{
			CurrentParams: map[string]any{"width": 10.0},
			Baseline:      defaults,
		},
	}); err != nil {
		t.Fatalf("Save user-only: %v", err)
	}

	summaries := listSummaries()
	if len(summaries) != 4 {
		t.Fatalf("summaries len = %d, want 4 (base + 3 presets): %+v", len(summaries), summaries)
	}
	if summaries[0].Key != "base" || summaries[0].Source != "base" {
		t.Fatalf("summaries[0] = %+v, want base", summaries[0])
	}
	if summaries[1].Key != "heavy" || summaries[1].Source != "library" || !summaries[1].UserLayer ||
		!slices.Equal(summaries[1].Tags, []string{"Heavy Duty", "Structural"}) {
		t.Fatalf("summaries[1] = %+v", summaries[1])
	}
	if summaries[2].Key != "light" || summaries[2].Source != "library" || summaries[2].Tags != nil {
		t.Fatalf("summaries[2] = %+v", summaries[2])
	}
	if summaries[3].Key != "mini" || summaries[3].Source != "user" || !slices.Equal(summaries[3].Tags, []string{"Small"}) {
		t.Fatalf("summaries[3] = %+v", summaries[3])
	}

	// Rename with nil tags preserves tags; Rename with non-nil tags replaces them.
	if _, err := Rename(modelID, dir, "mini", "user", "Micro", "Tiny", nil); err != nil {
		t.Fatalf("Rename(nil tags): %v", err)
	}
	if got := listSummaries()[3].Tags; !slices.Equal(got, []string{"Small"}) {
		t.Fatalf("tags after Rename(nil) = %v, want [Small]", got)
	}
	newTags := []string{"Tiny", "  tiny ", "Desk"}
	if _, err := Rename(modelID, dir, "micro", "user", "Micro", "Tiny", &newTags); err != nil {
		t.Fatalf("Rename(newTags): %v", err)
	}
	if got := listSummaries()[3].Tags; !slices.Equal(got, []string{"Desk", "Tiny"}) {
		t.Fatalf("tags after Rename(newTags) = %v, want [Desk Tiny]", got)
	}

	// Renaming with an empty slice clears them.
	if _, err := Rename(modelID, dir, "micro", "user", "Micro", "Tiny", &[]string{}); err != nil {
		t.Fatalf("Rename(clear tags): %v", err)
	}
	if got := listSummaries()[3].Tags; got != nil {
		t.Fatalf("tags after clearing = %v, want nil", got)
	}

	// Malformed library presets.json is ignored silently.
	if err := os.WriteFile(filepath.Join(dir, "presets.json"), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	malformedSummaries := listSummaries()
	if len(malformedSummaries) != 3 || malformedSummaries[0].Key != "base" || malformedSummaries[1].Key != "heavy" || malformedSummaries[2].Key != "micro" {
		t.Fatalf("summaries with malformed library file = %+v", malformedSummaries)
	}

	// Spec summary suppresses Base even when presets exist; 0-preset model with Base metadata includes Base.
	if got := LoadModelSummary(modelID, dir, true).Presets; len(got) != 2 || got[0].Key != "heavy" {
		t.Fatalf("spec LoadModelSummary should exclude base, got %+v", got)
	}
	baseOnlyDir := makeCanonicalModelDir(t, "base_only")
	baseOnlyTags := []string{"RC"}
	if _, err := Rename("lib/base_only", baseOnlyDir, "base", "base", "RC Default", "", &baseOnlyTags); err != nil {
		t.Fatal(err)
	}
	if got := LoadModelSummary("lib/base_only", baseOnlyDir, false).Presets; len(got) != 1 || got[0].Key != "base" || got[0].Label != "RC Default" || !slices.Equal(got[0].Tags, []string{"RC"}) {
		t.Fatalf("0-preset model with custom Base metadata = %+v", got)
	}
}

func TestModelTagsLoadSetClearAndRoundTrip(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "bracket")
	const modelID = "lib/bracket"
	defaults := map[string]any{"width": 20.0}

	// Empty initially.
	summary := LoadModelSummary(modelID, dir, false)
	if summary.Tags != nil || summary.LibraryTags != nil || summary.UserTags != nil || summary.Presets != nil {
		t.Fatalf("initial LoadModelSummary = %+v, want all nil", summary)
	}

	// Set library-scope tags on a model with no presets yet.
	summary, err := SetModelTags(modelID, dir, "library", []string{"  Functional  ", "functional", "Workshop", "---"})
	if err != nil {
		t.Fatalf("SetModelTags library: %v", err)
	}
	if !slices.Equal(summary.LibraryTags, []string{"Functional", "Workshop"}) {
		t.Fatalf("LibraryTags = %v", summary.LibraryTags)
	}
	if summary.UserTags != nil {
		t.Fatalf("UserTags = %v, want nil", summary.UserTags)
	}
	if !slices.Equal(summary.Tags, []string{"Functional", "Workshop"}) {
		t.Fatalf("Tags = %v", summary.Tags)
	}

	// Set user-scope tags: overlapping slug ("workshop") keeps library's first-seen label,
	// while new user tags append after library tags.
	summary, err = SetModelTags(modelID, dir, "user", []string{"workshop", "  My Favorites  ", "my-favorites"})
	if err != nil {
		t.Fatalf("SetModelTags user: %v", err)
	}
	if !slices.Equal(summary.LibraryTags, []string{"Functional", "Workshop"}) {
		t.Fatalf("LibraryTags = %v", summary.LibraryTags)
	}
	if !slices.Equal(summary.UserTags, []string{"My Favorites", "workshop"}) {
		t.Fatalf("UserTags = %v", summary.UserTags)
	}
	if !slices.Equal(summary.Tags, []string{"Functional", "My Favorites", "Workshop"}) {
		t.Fatalf("merged Tags = %v, want [Functional My Favorites Workshop]", summary.Tags)
	}
	userFile := readUserFileForTest(t, modelID)
	if userFile.Model != modelID {
		t.Fatalf("user file Model = %q, want %q", userFile.Model, modelID)
	}

	// Save, Rename, and SetVerification in library scope preserve model-level tags.
	if _, err := Create(modelID, dir, CreateOptions{
		Label: "Heavy",
		Scope: "library",
		Values: Values{
			CurrentParams: map[string]any{"width": 30.0},
			Baseline:      defaults,
		},
	}); err != nil {
		t.Fatalf("Save library: %v", err)
	}
	if _, err := Rename(modelID, dir, "heavy", "library", "Sturdy", "Updated", nil); err != nil {
		t.Fatalf("Rename library: %v", err)
	}
	if err := SetVerification(modelID, dir, "sturdy", "library", &Verification{Status: StatusVerified}); err != nil {
		t.Fatalf("SetVerification library: %v", err)
	}

	summary = LoadModelSummary(modelID, dir, false)
	if !slices.Equal(summary.LibraryTags, []string{"Functional", "Workshop"}) {
		t.Fatalf("LibraryTags after Save/Rename/SetVerification = %v", summary.LibraryTags)
	}
	if !slices.Equal(summary.UserTags, []string{"My Favorites", "workshop"}) {
		t.Fatalf("UserTags after Save/Rename/SetVerification = %v", summary.UserTags)
	}
	if len(summary.Presets) != 2 || summary.Presets[0].Key != "base" || summary.Presets[1].Key != "sturdy" {
		t.Fatalf("Presets after round-trip = %+v", summary.Presets)
	}

	// Clearing user tags removes the user file (since it had no presets/pin/base), leaving library tags intact.
	summary, err = SetModelTags(modelID, dir, "user", []string{})
	if err != nil {
		t.Fatalf("SetModelTags clear user: %v", err)
	}
	if summary.UserTags != nil {
		t.Fatalf("UserTags after clear = %v, want nil", summary.UserTags)
	}
	if !slices.Equal(summary.Tags, []string{"Functional", "Workshop"}) {
		t.Fatalf("Tags after user clear = %v", summary.Tags)
	}
	upath, err := userPresetPath(modelID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(upath); !os.IsNotExist(err) {
		t.Fatalf("expected empty user preset file to be removed, stat err = %v", err)
	}

	// Clearing library tags keeps presets.json because it still has the "sturdy" preset.
	summary, err = SetModelTags(modelID, dir, "library", nil)
	if err != nil {
		t.Fatalf("SetModelTags clear library: %v", err)
	}
	if summary.LibraryTags != nil || summary.Tags != nil {
		t.Fatalf("expected nil library/merged tags, got %+v", summary)
	}
	if len(summary.Presets) != 2 || summary.Presets[0].Key != "base" || summary.Presets[1].Key != "sturdy" {
		t.Fatalf("expected preset to remain after clearing library tags, got %+v", summary.Presets)
	}

	// Invalid scope returns an error, and malformed target file fails closed.
	if _, err := SetModelTags(modelID, dir, "invalid", []string{"x"}); err == nil {
		t.Fatal("expected error for invalid scope")
	}
	if err := os.WriteFile(filepath.Join(dir, "presets.json"), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := SetModelTags(modelID, dir, "library", []string{"x"}); err == nil {
		t.Fatal("expected error for malformed library presets.json")
	}
}

func TestReconcileUserPresetsAdoptsTagsOnlyFile(t *testing.T) {
	setTestPresetEnv(t)
	if _, err := SetModelTags("lib/old/bracket", "", "user", []string{"Personal", "Desk"}); err != nil {
		t.Fatalf("SetModelTags: %v", err)
	}

	res, err := ReconcileUserPresets([]string{"lib/new/bracket"})
	if err != nil {
		t.Fatalf("ReconcileUserPresets: %v", err)
	}
	if res.Adopted["lib/new/bracket"] != "lib/old/bracket" {
		t.Fatalf("Adopted = %+v, want lib/new/bracket <- lib/old/bracket", res.Adopted)
	}

	summary := LoadModelSummary("lib/new/bracket", "", false)
	if !slices.Equal(summary.UserTags, []string{"Desk", "Personal"}) {
		t.Fatalf("adopted UserTags = %v, want [Desk Personal]", summary.UserTags)
	}
}

func TestEmptyAndStaleOnlyUserLayersAreDropped(t *testing.T) {
	setTestPresetEnv(t)
	dir := makeCanonicalModelDir(t, "lid")
	const modelID = "lib/lid"
	defaults := map[string]any{"diameter": 150.0, "height": 10.0}
	if err := os.WriteFile(
		filepath.Join(dir, "presets.json"),
		[]byte(`{
			"base": {"label": "Standard Lid", "verification": {"status": "verified", "note": "Good base"}},
			"presets": {
				"wide": {
					"label": "Wide",
					"verification": {"status": "verified", "note": "Good wide"},
					"params": {"diameter": 180.0}
				}
			}
		}`),
		0o644,
	); err != nil {
		t.Fatal(err)
	}

	// Zero-diff save on base or library preset when no layer exists writes nothing.
	zeroBase := Values{CurrentParams: defaults, Baseline: defaults}
	if err := Update(modelID, dir, "base", "user", zeroBase); err != nil {
		t.Fatalf("zero-diff Update base: %v", err)
	}
	zeroLib := Values{CurrentParams: map[string]any{"diameter": 180.0, "height": 10.0}, Baseline: map[string]any{"diameter": 180.0, "height": 10.0}}
	if err := Update(modelID, dir, "wide", "user", zeroLib); err != nil {
		t.Fatalf("zero-diff Update wide: %v", err)
	}
	upath, err := userPresetPath(modelID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(upath); !os.IsNotExist(err) {
		t.Fatalf("expected no user preset file written for zero-diff saves, stat err = %v", err)
	}

	// Saving a real layer then saving back to zero-diff clears base layer and deletes library layer entry.
	if err := Update(modelID, dir, "base", "user", Values{
		CurrentParams: map[string]any{"diameter": 150.0, "height": 14.0},
		Baseline:      defaults,
	}); err != nil {
		t.Fatal(err)
	}
	if err := Update(modelID, dir, "wide", "user", Values{
		CurrentParams: map[string]any{"diameter": 185.0, "height": 10.0},
		Baseline:      map[string]any{"diameter": 180.0, "height": 10.0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := Update(modelID, dir, "base", "user", zeroBase); err != nil {
		t.Fatal(err)
	}
	if err := Update(modelID, dir, "wide", "user", zeroLib); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(upath); !os.IsNotExist(err) {
		t.Fatalf("expected user preset file removed after clearing layers to zero-diff, stat err = %v", err)
	}

	// A user-only preset updated to zero-diff is kept.
	if _, err := Create(modelID, dir, CreateOptions{
		Label:  "Mine",
		Scope:  "user",
		Values: Values{CurrentParams: map[string]any{"diameter": 160.0, "height": 10.0}, Baseline: defaults},
	}); err != nil {
		t.Fatal(err)
	}
	if err := Update(modelID, dir, "mine", "user", zeroBase); err != nil {
		t.Fatal(err)
	}
	if list := List(modelID, dir, defaults, nil); len(list) != 3 || list[2].Key != "mine" {
		t.Fatalf("expected user-only preset 'mine' kept after zero-diff update, got %#v", list)
	}

	// Stale-only raw user layers (dropped by FilterParams) leave UserLayer nil and keep library verification.
	staleUser := []byte(`{
		"model": "lib/lid",
		"base": {"params": {"removed_field": 1}, "verification": {"status": "unusable", "note": "Old base"}},
		"presets": {
			"wide": {"params": {"removed_field": 2}, "verification": {"status": "unusable", "note": "Old wide"}}
		}
	}`)
	if err := os.MkdirAll(filepath.Dir(upath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(upath, staleUser, 0o644); err != nil {
		t.Fatal(err)
	}
	list := List(modelID, dir, defaults, nil)
	if list[0].UserLayer != nil || list[0].Verification == nil || list[0].Verification.Status != StatusVerified || list[0].Verification.Note != "Good base" {
		t.Fatalf("expected stale-only base layer ignored and base verification kept, got %#v", list[0])
	}
	if list[1].UserLayer != nil || list[1].Verification == nil || list[1].Verification.Status != StatusVerified || list[1].Verification.Note != "Good wide" {
		t.Fatalf("expected stale-only library layer ignored and library verification kept, got %#v", list[1])
	}
}
