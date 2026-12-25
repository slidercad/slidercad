package presets

import (
	"errors"
	"os"
	"testing"
)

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
	if list := List("lib/clip", dir, defaults, false); list[1].Key != "narrow" || list[1].UserLayer == nil {
		t.Fatalf("expected the layer under the new key, got %#v", list)
	}
}
