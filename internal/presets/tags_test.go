package presets

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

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
	listed := List(modelID, dir, defaults, false)
	if !slices.Equal(listed[1].Tags, []string{"Heavy Duty", "Structural"}) {
		t.Fatalf("Heavy tags after Update = %v", listed[1].Tags)
	}

	// SetVerification preserves tags.
	if err := SetVerification(modelID, dir, "heavy", "library", &Verification{Status: StatusVerified}); err != nil {
		t.Fatalf("SetVerification: %v", err)
	}
	listed = List(modelID, dir, defaults, false)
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
