package presets

import (
	"os"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/testutil"
)

func TestReconcileUserPresetsAdoptsMovedModel(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "can_lid")

	saveUserPresetForTest(t, "lib/models/can_lid", dir, "Tall Lid")
	if err := SetUserPreferred("lib/models/can_lid", dir, "tall_lid"); err != nil {
		t.Fatal(err)
	}
	oldPath := mustUserPath(t, "lib/models/can_lid")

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
	testutil.IsolateHome(t)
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
	testutil.IsolateHome(t)

	// A file written before provenance was recorded has nothing to match on, so it stays put.
	path := mustUserPath(t, "lib/models/legacy")
	testutil.WriteFile(t, path, `{"presets":{"old":{"label":"Old"}}}`)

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
	testutil.IsolateHome(t)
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

	summary := LoadModelSummary("lib/new/bracket", "", false, nil)
	if !slices.Equal(summary.UserTags, []string{"Desk", "Personal"}) {
		t.Fatalf("adopted UserTags = %v, want [Desk Personal]", summary.UserTags)
	}
}

// setClock makes the package's clock say now until the test ends.
func setClock(t *testing.T, now time.Time) {
	t.Helper()
	previous := nowFunc
	nowFunc = func() time.Time { return now }
	t.Cleanup(func() { nowFunc = previous })
}

func reconcile(t *testing.T, known ...string) ReconcileResult {
	t.Helper()
	res, err := ReconcileUserPresets(known)
	if err != nil {
		t.Fatalf("ReconcileUserPresets: %v", err)
	}
	return res
}

func markDeleted(t *testing.T, ids ...string) {
	t.Helper()
	if err := MarkUserPresetsDeleted(ids); err != nil {
		t.Fatalf("MarkUserPresetsDeleted: %v", err)
	}
}

var deletionTime = time.Date(2026, 3, 1, 12, 0, 0, 0, time.UTC)

func TestDeletedPresetsAreNotAdoptedByAnotherModel(t *testing.T) {
	testutil.IsolateHome(t)
	setClock(t, deletionTime)
	dir := makeCanonicalModelDir(t, "clip")
	saveUserPresetForTest(t, "lib/old/clip", dir, "Thin")
	saveUserPresetForTest(t, "lib/old/hook", dir, "Wide")

	// Models without user presets, and blank IDs, are nothing to mark.
	markDeleted(t, "lib/old/clip", " ", "lib/none")
	if got := readUserFileForTest(t, "lib/old/clip").DeletedAt; got != "2026-03-01T12:00:00Z" {
		t.Fatalf("deleted_at = %q", got)
	}
	if hasUserFile("lib/none") {
		t.Error("marking made a file for a model without presets")
	}

	// The hook only moved, so its presets still follow it.
	res := reconcile(t, "lib/new/clip", "lib/new/hook")
	if len(res.Adopted) != 1 || res.Adopted["lib/new/hook"] != "lib/old/hook" {
		t.Errorf("adopted = %v, want only the hook", res.Adopted)
	}
	if hasUserFile("lib/new/clip") || !hasUserFile("lib/old/clip") {
		t.Error("the deleted clip's presets were taken")
	}
}

func TestDeletedPresetsComeBackWithTheSameModel(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "clip")
	saveUserPresetForTest(t, "lib/clip", dir, "Thin")
	if err := SetUserPreferred("lib/clip", dir, "thin"); err != nil {
		t.Fatal(err)
	}
	if _, err := SetModelTags("lib/clip", dir, "user", []string{"Desk"}); err != nil {
		t.Fatal(err)
	}
	before := readUserFileForTest(t, "lib/clip")
	markDeleted(t, "lib/clip")

	if res := reconcile(t, "lib/clip"); !slices.Equal(res.Restored, []string{"lib/clip"}) {
		t.Fatalf("restored = %v", res.Restored)
	}
	if after := readUserFileForTest(t, "lib/clip"); !reflect.DeepEqual(after, before) {
		t.Errorf("restored file = %+v, want %+v", after, before)
	}
}

func TestDeletedPresetsArePrunedAfterNinetyDays(t *testing.T) {
	testutil.IsolateHome(t)
	setClock(t, deletionTime)
	saveUserPresetForTest(t, "lib/clip", makeCanonicalModelDir(t, "clip"), "Thin")
	markDeleted(t, "lib/clip")
	unreadable := mustUserPath(t, "lib/odd")
	testutil.WriteFile(t, unreadable, `{"model":"lib/odd","deleted_at":"someday","tags":["Desk"]}`)

	nowFunc = func() time.Time { return deletionTime.AddDate(0, 0, 89) }
	if res := reconcile(t, "lib/other"); len(res.Pruned) != 0 || !hasUserFile("lib/clip") {
		t.Fatalf("pruned after 89 days: %v", res.Pruned)
	}
	nowFunc = func() time.Time { return deletionTime.AddDate(0, 0, 90) }
	res := reconcile(t, "lib/other", "lib/new/odd")
	if !slices.Equal(res.Pruned, []string{"lib/clip"}) || hasUserFile("lib/clip") {
		t.Errorf("pruned = %v, want lib/clip", res.Pruned)
	}
	// A time that cannot be read is no reason to remove the file, nor to adopt it.
	if !hasUserFile("lib/odd") || len(res.Adopted) != 0 {
		t.Errorf("lib/odd was touched: %+v", res)
	}
}

func TestSavingOrMovingPresetsClearsTheDeletion(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "clip")
	saveUserPresetForTest(t, "lib/clip", dir, "Thin")
	markDeleted(t, "lib/clip")
	saveUserPresetForTest(t, "lib/clip", dir, "Wide")
	if got := readUserFileForTest(t, "lib/clip").DeletedAt; got != "" {
		t.Errorf("deleted_at after a save = %q", got)
	}

	// A model that takes over a deleted one's ID brings its own presets.
	saveUserPresetForTest(t, "lib/hook", dir, "Hook")
	markDeleted(t, "lib/clip")
	if err := MoveUserPresets("lib/hook", "lib/clip"); err != nil {
		t.Fatal(err)
	}
	moved := readUserFileForTest(t, "lib/clip")
	if !moved.Presets.Has("hook") || moved.Model != "lib/clip" || moved.DeletedAt != "" {
		t.Errorf("moved file = %+v", moved)
	}
}
