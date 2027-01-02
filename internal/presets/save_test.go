package presets

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

func TestSaveSparseVsFullAndDelete(t *testing.T) {
	testutil.IsolateHome(t)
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
	list := List("lib/clip", dir, defaults, false)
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
	list = List("lib/clip", dir, defaults, false)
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
	list = List("lib/clip", dir, defaults, false)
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
	list = List("lib/clip", dir, defaults, false)
	if len(list) != 1 {
		t.Fatalf("expected 1 preset (base) remaining after delete, got %#v", list)
	}
}

func TestVerificationLifecycleAndBaseMetadata(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "lid")
	defaults := map[string]any{"diameter": 150.0}

	list := List("lib/lid", dir, defaults, false)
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
	list = List("lib/lid", dir, defaults, false)
	if len(list) != 1 || list[0].Label != "Base Lid" || list[0].Description != "Canonical" || !slices.Equal(list[0].Tags, []string{"Kitchen", "Lid"}) || list[0].Verification == nil || list[0].Verification.Status != StatusVerified || list[0].Verification.Note != "TPU 95A, 0.2mm layers" {
		t.Fatalf("unexpected base preset after verification: %#v", list)
	}

	if err := SaveBase("lib/lid", dir, nil, nil, true); err != nil {
		t.Fatalf("SaveBase failed: %v", err)
	}
	list = List("lib/lid", dir, defaults, false)
	if list[0].Label != "Base Lid" || list[0].Description != "Canonical" || !slices.Equal(list[0].Tags, []string{"Kitchen", "Lid"}) || list[0].Verification == nil || list[0].Verification.Status != StatusUnverified || list[0].Verification.Note != "TPU 95A, 0.2mm layers" {
		t.Fatalf("expected downgraded status with preserved metadata and note, got %#v", list[0])
	}

	if err := SetVerification("lib/lid", dir, "base", "base", &Verification{Status: StatusUnverified, Note: ""}); err != nil {
		t.Fatalf("clearing base verification failed: %v", err)
	}
	// Base label/description/tags still keep presets.json alive until cleared too.
	list = List("lib/lid", dir, defaults, false)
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
	list = List("lib/lid", dir, defaults, false)
	if len(list) != 2 || list[1].Verification == nil || list[1].Verification.Status != StatusUsable || list[1].Verification.Note != "Slightly loose" {
		t.Fatalf("unexpected user preset verification: %#v", list)
	}

	if err := SetVerification("lib/lid", dir, "small_bowl", "user", &Verification{Status: StatusUnusable, Note: "Skirt too short"}); err != nil {
		t.Fatalf("SetVerification unusable failed: %v", err)
	}
	list = List("lib/lid", dir, defaults, false)
	if list[1].Verification == nil || list[1].Verification.Status != StatusUnusable {
		t.Fatalf("expected unusable status, got %#v", list[1].Verification)
	}

	if _, err := ParseVerificationStatus("bogus"); err == nil {
		t.Fatalf("expected invalid status to fail parsing")
	}
}

func TestUpdateKeepsTheKeyAndAUserLayerSitsOnTheLibraryPreset(t *testing.T) {
	testutil.IsolateHome(t)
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
	testutil.WriteFile(t, filepath.Join(dir, "presets.json"), initial)

	// Updating a hand-keyed library preset keeps its key and name; its verification goes back
	// to unverified, keeping the note.
	if err := Update("lib/lid", dir, "anchor_round_6_cup", "library", Values{
		CurrentParams: map[string]any{"diameter": 186.5, "height": 10.0},
		Baseline:      defaults,
	}); err != nil {
		t.Fatalf("Update library: %v", err)
	}
	list := List("lib/lid", dir, defaults, false)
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
	list = List("lib/lid", dir, defaults, false)
	got := list[1]
	if len(list) != 2 || got.Source != "library" || got.Label != "Anchor Hocking Round 6-Cup (1.5 qt)" ||
		got.Params["diameter"] != 186.5 || got.Verification != nil {
		t.Fatalf("expected the library preset with a user layer, got %#v", list)
	}
	if got.UserLayer == nil || got.UserLayer.Params["height"] != 12.0 || len(got.UserLayer.Params) != 1 {
		t.Fatalf("expected a layer holding only the changed height, got %#v", got.UserLayer)
	}
	if summary := LoadModelSummary("lib/lid", dir, false, nil).Presets; len(summary) != 2 || !summary[1].UserLayer {
		t.Fatalf("expected the summary to mark the user layer, got %#v", summary)
	}

	// Renaming the library preset carries the layer with it.
	newKey, err := Rename("lib/lid", dir, "anchor_round_6_cup", "library", "Anchor 6-Cup", "", nil)
	if err != nil || newKey != "anchor_6_cup" {
		t.Fatalf("Rename: key=%q err=%v", newKey, err)
	}
	if list = List("lib/lid", dir, defaults, false); list[1].UserLayer == nil {
		t.Fatalf("expected the layer to follow the rename, got %#v", list)
	}

	// Revert drops the layer and leaves the library preset as it was.
	if err := Revert("lib/lid", dir, "anchor_6_cup"); err != nil {
		t.Fatalf("Revert: %v", err)
	}
	if list = List("lib/lid", dir, defaults, false); list[1].UserLayer != nil || list[1].Params["diameter"] != 186.5 {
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
	if list = List("lib/lid", dir, defaults, false); list[1].UserLayer != nil || list[1].Params["diameter"] != 185.0 {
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
	if list = List("lib/lid", dir, defaults, false); len(list) != 1 {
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
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "lid")
	defaults := map[string]any{"diameter": 150.0, "height": 10.0}
	testutil.WriteFile(t, filepath.Join(dir, "presets.json"), `{"base": {"label": "Standard Lid"}}`)

	if err := Update("lib/lid", dir, "base", "user", Values{
		CurrentParams: map[string]any{"diameter": 150.0, "height": 14.0},
		Baseline:      defaults,
	}); err != nil {
		t.Fatalf("Update base: %v", err)
	}
	base := List("lib/lid", dir, defaults, false)[0]
	if base.Label != "Standard Lid" || base.UserLayer == nil || base.UserLayer.Params["height"] != 14.0 {
		t.Fatalf("expected the base preset with the user's layer, got %#v", base)
	}
	if summary := LoadModelSummary("lib/lid", dir, false, nil).Presets; !summary[0].UserLayer {
		t.Fatalf("expected the base summary to mark the layer, got %#v", summary)
	}
	if err := SetVerification("lib/lid", dir, "base", "user", &Verification{Status: StatusUsable}); err != nil {
		t.Fatal(err)
	}
	if base = List("lib/lid", dir, defaults, false)[0]; base.Verification == nil || base.Verification.Status != StatusUsable {
		t.Fatalf("expected the layer's own verification, got %#v", base.Verification)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "presets.json"))
	if err != nil || strings.Contains(string(raw), "height") || strings.Contains(string(raw), "usable") {
		t.Fatalf("expected the library file untouched, got %s (%v)", raw, err)
	}

	if err := Revert("lib/lid", dir, "base"); err != nil {
		t.Fatalf("Revert base: %v", err)
	}
	if base = List("lib/lid", dir, defaults, false)[0]; base.UserLayer != nil || base.Verification != nil {
		t.Fatalf("expected the base preset as the library has it, got %#v", base)
	}
}

func TestConcurrentPresetMutationsUnderRace(t *testing.T) {
	testutil.IsolateHome(t)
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
			if _, err := ListStrict(modelID, dir, defaults, false); err != nil {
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

	finalList, err := ListStrict(modelID, dir, defaults, false)
	if err != nil {
		t.Fatalf("final ListStrict failed: %v", err)
	}
	if len(finalList) != workers+1 {
		t.Fatalf("expected %d presets (base + %d concurrent saves), got %d", workers+1, workers, len(finalList))
	}
}

func TestMoveToProjectKeepsThePresetAndItsPin(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "clip")
	libPath := LibraryPresetPath("lib/clip", dir)
	testutil.WriteFile(t, libPath, `{"presets":{"thin":{"label":"Thin"}}}`)
	defaults := map[string]any{"core": map[string]any{"thickness": 10.0}}
	saveUserPresetForTest(t, "lib/clip", dir, "Slim")
	if err := SetUserPreferred("lib/clip", dir, "slim"); err != nil {
		t.Fatal(err)
	}

	if err := MoveToLibrary("lib/clip", dir, "slim", Values{CurrentParams: map[string]any{"core": map[string]any{"thickness": 4.0}}, Baseline: defaults}, false); err != nil {
		t.Fatalf("MoveToLibrary: %v", err)
	}
	list := List("lib/clip", dir, defaults, false)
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
	if err := MoveToLibrary("lib/clip", dir, "thin", Values{}, false); !errors.Is(err, ErrPresetExists) {
		t.Fatalf("moving a user layer: err=%v, want ErrPresetExists", err)
	}
	if err := MoveToLibrary("lib/clip", dir, "missing", Values{}, false); !errors.Is(err, ErrPresetNotFound) {
		t.Fatalf("moving a missing preset: err=%v, want ErrPresetNotFound", err)
	}
}

func TestEmptyAndStaleOnlyUserLayersAreDropped(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "lid")
	const modelID = "lib/lid"
	defaults := map[string]any{"diameter": 150.0, "height": 10.0}
	testutil.WriteFile(t, filepath.Join(dir, "presets.json"), `{
			"base": {"label": "Standard Lid", "verification": {"status": "verified", "note": "Good base"}},
			"presets": {
				"wide": {
					"label": "Wide",
					"verification": {"status": "verified", "note": "Good wide"},
					"params": {"diameter": 180.0}
				}
			}
		}`)

	// Zero-diff save on base or library preset when no layer exists writes nothing.
	zeroBase := Values{CurrentParams: defaults, Baseline: defaults}
	if err := Update(modelID, dir, "base", "user", zeroBase); err != nil {
		t.Fatalf("zero-diff Update base: %v", err)
	}
	zeroLib := Values{CurrentParams: map[string]any{"diameter": 180.0, "height": 10.0}, Baseline: map[string]any{"diameter": 180.0, "height": 10.0}}
	if err := Update(modelID, dir, "wide", "user", zeroLib); err != nil {
		t.Fatalf("zero-diff Update wide: %v", err)
	}
	upath := mustUserPath(t, modelID)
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
	if list := List(modelID, dir, defaults, false); len(list) != 3 || list[2].Key != "mine" {
		t.Fatalf("expected user-only preset 'mine' kept after zero-diff update, got %#v", list)
	}

	// Stale-only raw user layers (dropped by FilterParams) leave UserLayer nil and keep library verification.
	staleUser := `{
		"model": "lib/lid",
		"base": {"params": {"removed_field": 1}, "verification": {"status": "unusable", "note": "Old base"}},
		"presets": {
			"wide": {"params": {"removed_field": 2}, "verification": {"status": "unusable", "note": "Old wide"}}
		}
	}`
	testutil.WriteFile(t, upath, staleUser)
	list := List(modelID, dir, defaults, false)
	if list[0].UserLayer != nil || list[0].Verification == nil || list[0].Verification.Status != StatusVerified || list[0].Verification.Note != "Good base" {
		t.Fatalf("expected stale-only base layer ignored and base verification kept, got %#v", list[0])
	}
	if list[1].UserLayer != nil || list[1].Verification == nil || list[1].Verification.Status != StatusVerified || list[1].Verification.Note != "Good wide" {
		t.Fatalf("expected stale-only library layer ignored and library verification kept, got %#v", list[1])
	}
}

func TestMoveToLibraryPreservesVerificationForLinkedPreset(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "case")
	const modelID = "lib/case"
	defaults := map[string]any{"width": 40.0}

	key, err := Create(modelID, dir, CreateOptions{
		Label: "Verified Linked",
		Scope: "user",
		Values: Values{
			CurrentParams: map[string]any{"width": 60.0},
			Baseline:      defaults,
			Links:         map[string]string{"width": "box_width"},
		},
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := SetVerification(modelID, dir, key, "user", &Verification{
		Status: StatusVerified,
		Note:   "Printed cleanly in PETG",
	}); err != nil {
		t.Fatalf("SetVerification: %v", err)
	}

	if err := MoveToLibrary(modelID, dir, key, Values{CurrentParams: map[string]any{"width": 60.0}, Baseline: map[string]any{"width": 40.0}, UserLinks: map[string]string{"width": "box_width"}}, false); err != nil {
		t.Fatalf("MoveToLibrary: %v", err)
	}

	list, err := ListStrict(modelID, dir, defaults, false)
	if err != nil {
		t.Fatalf("ListStrict: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 presets, got %#v", list)
	}
	moved := list[1]
	if moved.Source != "library" || moved.UserLayer == nil || moved.UserLayer.Links["width"] != "box_width" {
		t.Fatalf("expected moved library preset with user links layer, got %#v", moved)
	}
	if moved.Verification == nil || moved.Verification.Status != StatusVerified || moved.Verification.Note != "Printed cleanly in PETG" {
		t.Fatalf("expected verification preserved after MoveToLibrary, got %#v", moved.Verification)
	}
}

func TestClearingVerificationPrunesEmptyUserOverlay(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "lid")
	const modelID = "lib/lid"
	testutil.WriteFile(t, filepath.Join(dir, "presets.json"), `{
		"presets": {
			"wide": {"label": "Wide", "params": {"diameter": 180.0}}
		}
	}`)

	if HasUserPresets(modelID) {
		t.Fatal("expected HasUserPresets to start false")
	}

	// Verify the library preset in user scope without a user_layer (e.g. variable override).
	if err := SetVerification(modelID, dir, "wide", "user", &Verification{
		Status: StatusVerified,
		Note:   "PETG override",
	}); err != nil {
		t.Fatalf("SetVerification(verified): %v", err)
	}
	if !HasUserPresets(modelID) {
		t.Fatal("expected HasUserPresets true while user verification entry exists")
	}

	// Clearing verification back to unverified with an empty note removes the empty entry and file.
	if err := SetVerification(modelID, dir, "wide", "user", &Verification{
		Status: StatusUnverified,
		Note:   "",
	}); err != nil {
		t.Fatalf("SetVerification(unverified): %v", err)
	}
	if HasUserPresets(modelID) {
		t.Fatal("expected HasUserPresets false after clearing verification-only user overlay")
	}
	if _, err := os.Stat(mustUserPath(t, modelID)); !os.IsNotExist(err) {
		t.Fatalf("expected empty user presets file to be removed, stat err = %v", err)
	}

	// Clearing verification on a library preset that DOES have a user layer keeps the layer.
	defaults := map[string]any{"diameter": 150.0, "height": 10.0}
	if err := Update(modelID, dir, "wide", "user", Values{
		CurrentParams: map[string]any{"diameter": 180.0, "height": 14.0},
		Baseline:      map[string]any{"diameter": 180.0, "height": 10.0},
	}); err != nil {
		t.Fatal(err)
	}
	if err := SetVerification(modelID, dir, "wide", "user", &Verification{Status: StatusVerified}); err != nil {
		t.Fatal(err)
	}
	if err := SetVerification(modelID, dir, "wide", "user", &Verification{Status: StatusUnverified}); err != nil {
		t.Fatal(err)
	}
	list := List(modelID, dir, defaults, false)
	if !HasUserPresets(modelID) || list[1].UserLayer == nil || list[1].UserLayer.Params["height"] != 14.0 || list[1].Verification != nil {
		t.Fatalf("expected user layer kept when clearing verification, got %#v", list[1])
	}
}
