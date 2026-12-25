package presets

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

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
