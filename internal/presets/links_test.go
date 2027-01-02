package presets

import (
	"bytes"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/testutil"
)

func TestLinksStoredStrippedFromParamsAndLibraryScopeBaking(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "case")
	const modelID = "lib/case"
	defaults := map[string]any{
		"width": 40.0,
		"magnets": map[string]any{
			"clearance": 0.2,
			"depth":     2.0,
		},
	}

	// 1. User preset with links strips linked paths from params (including pruning empty nested maps).
	key, err := Create(modelID, dir, CreateOptions{
		Label: "My Linked",
		Scope: "user",
		Values: Values{
			CurrentParams: map[string]any{
				"width": 50.0,
				"magnets": map[string]any{
					"clearance": 0.1,
					"depth":     2.0,
				},
			},
			Baseline: defaults,
			Links:    map[string]string{"magnets.clearance": "magnet_clearance"},
		},
	})
	if err != nil || key != "my_linked" {
		t.Fatalf("Create user with links: key=%q err=%v", key, err)
	}
	list := List(modelID, dir, defaults, false)
	if len(list) != 2 {
		t.Fatalf("expected 2 presets, got %#v", list)
	}
	got := list[1]
	if got.Links["magnets.clearance"] != "magnet_clearance" {
		t.Fatalf("expected link stored, got %#v", got.Links)
	}
	if _, hasMagnets := got.Params["magnets"]; hasMagnets {
		t.Fatalf("expected empty magnets map pruned after stripping linked path, got %#v", got.Params)
	}
	if got.Params["width"] != 50.0 {
		t.Fatalf("expected unlinked width=50 kept, got %#v", got.Params)
	}

	// 2. User Base layer holding only links is kept and reverted cleanly.
	if err := Update(modelID, dir, "base", "user", Values{
		CurrentParams: map[string]any{
			"width": 40.0,
			"magnets": map[string]any{
				"clearance": 0.1,
				"depth":     2.0,
			},
		},
		Baseline: defaults,
		Links:    map[string]string{"magnets.clearance": "magnet_clearance"},
	}); err != nil {
		t.Fatalf("Update base with link: %v", err)
	}
	base := List(modelID, dir, defaults, false)[0]
	if base.UserLayer == nil || base.UserLayer.Links["magnets.clearance"] != "magnet_clearance" || len(base.UserLayer.Params) != 0 {
		t.Fatalf("expected base user layer with link only, got %#v", base.UserLayer)
	}
	if err := Revert(modelID, dir, "base"); err != nil {
		t.Fatalf("Revert base: %v", err)
	}
	if base = List(modelID, dir, defaults, false)[0]; base.UserLayer != nil {
		t.Fatalf("expected reverted base layer nil, got %#v", base.UserLayer)
	}

	// 3. Creating a library preset with user-only links bakes numeric values into library params
	// and keeps ONLY the user links in a user layer.
	libKey, err := Create(modelID, dir, CreateOptions{
		Label: "Shared Box",
		Scope: "library",
		Values: Values{
			CurrentParams: map[string]any{
				"width": 60.0,
				"magnets": map[string]any{
					"clearance": 0.1,
					"depth":     2.0,
				},
			},
			Baseline:  defaults,
			UserLinks: map[string]string{"magnets.clearance": "magnet_clearance"},
		},
	})
	if err != nil || libKey != "shared_box" {
		t.Fatalf("Create library with user links: key=%q err=%v", libKey, err)
	}
	libFile, err := readLibraryFile(modelID, dir)
	if err != nil {
		t.Fatal(err)
	}
	libEntry, ok := libFile.Presets.Get("shared_box")
	if !ok {
		t.Fatalf("missing shared_box in library file")
	}
	if len(libEntry.Links) != 0 {
		t.Fatalf("library file must not store user-only links: %#v", libEntry.Links)
	}
	if libEntry.Params["magnets"].(map[string]any)["clearance"] != 0.1 {
		t.Fatalf("library file should receive baked numeric value, got %#v", libEntry.Params)
	}
	userFile, err := readUserFile(modelID)
	if err != nil {
		t.Fatal(err)
	}
	userLayerEntry, ok := userFile.Presets.Get("shared_box")
	if !ok || userLayerEntry.Links["magnets.clearance"] != "magnet_clearance" || len(userLayerEntry.Params) != 0 {
		t.Fatalf("expected user layer with only links, got %#v", userLayerEntry)
	}

	// 4. Updating that library preset with different user links updates both library params and user links.
	if err := Update(modelID, dir, "shared_box", "library", Values{
		CurrentParams: map[string]any{
			"width": 65.0,
			"magnets": map[string]any{
				"clearance": 0.15,
				"depth":     2.0,
			},
		},
		Baseline:  defaults,
		UserLinks: map[string]string{"width": "box_width"},
	}); err != nil {
		t.Fatalf("Update library with user links: %v", err)
	}
	libFile, _ = readLibraryFile(modelID, dir)
	libEntry, _ = libFile.Presets.Get("shared_box")
	if len(libEntry.Links) != 0 || libEntry.Params["width"] != 65.0 {
		t.Fatalf("expected updated library entry with baked width=65 and no links, got %#v", libEntry)
	}
	userFile, _ = readUserFile(modelID)
	userLayerEntry, _ = userFile.Presets.Get("shared_box")
	if userLayerEntry.Links["width"] != "box_width" || len(userLayerEntry.Links) != 1 || len(userLayerEntry.Params) != 0 {
		t.Fatalf("expected updated user links layer, got %#v", userLayerEntry)
	}

	// 5. Move uses the worker's prepared library values.
	if err := MoveToLibrary(modelID, dir, "my_linked", Values{Baseline: defaults, CurrentParams: map[string]any{"width": 50.0, "magnets": map[string]any{"clearance": 0.12}}, UserLinks: map[string]string{"magnets.clearance": "magnet_clearance"}}); err != nil {
		t.Fatal(err)
	}
	libFile, _ = readLibraryFile(modelID, dir)
	movedLib, ok := libFile.Presets.Get("my_linked")
	if !ok || len(movedLib.Links) != 0 {
		t.Fatalf("moved library entry should have no links: %#v", movedLib)
	}
	if movedLib.Params["magnets"].(map[string]any)["clearance"] != 0.12 || movedLib.Params["width"] != 50.0 {
		t.Fatalf("moved library entry params = %#v", movedLib.Params)
	}
	userFile, _ = readUserFile(modelID)
	movedUser, ok := userFile.Presets.Get("my_linked")
	if !ok || movedUser.Links["magnets.clearance"] != "magnet_clearance" || len(movedUser.Params) != 0 {
		t.Fatalf("expected user file to retain links layer after MoveToLibrary, got %#v", movedUser)
	}
}

func TestFindRenameAndBakeVariableLinks(t *testing.T) {
	testutil.IsolateHome(t)
	libRoot := t.TempDir()
	roRoot := t.TempDir()
	modelDir := filepath.Join(libRoot, "case")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(modelDir, "presets.json"), `{
  "base": {"label": "Standard Case"},
  "presets": {
    "wide": {"label": "Wide Case", "params": {"width": 80}}
  }
}`)
	// Standalone library preset file with a link in a read-only lib.
	testutil.WriteFile(t, filepath.Join(roRoot, "clip.presets.json"), `{
  "presets": {
    "tight": {"label": "Tight", "links": {"gap": "magnet_clearance"}}
  }
}`)

	// User presets for lib/case: base link + layer on wide + user-only preset.
	defaults := map[string]any{"width": 40.0, "magnets": map[string]any{"clearance": 0.2}}
	if err := Update("lib/case", modelDir, "base", "user", Values{
		CurrentParams: defaults,
		Baseline:      defaults,
		Links:         map[string]string{"magnets.clearance": "magnet_clearance"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := Update("lib/case", modelDir, "wide", "user", Values{
		CurrentParams: map[string]any{"width": 80.0, "magnets": map[string]any{"clearance": 0.1}},
		Baseline:      map[string]any{"width": 80.0, "magnets": map[string]any{"clearance": 0.2}},
		Links:         map[string]string{"magnets.clearance": "magnet_clearance"},
	}); err != nil {
		t.Fatal(err)
	}
	// Deleted model's user preset file must be ignored by FindVariableUsages.
	deletedPath := mustUserPath(t, "lib/old_model")
	testutil.WriteFile(t, deletedPath, `{
  "model": "lib/old_model",
  "deleted_at": "2026-01-01T00:00:00Z",
  "presets": {"p": {"label": "P", "links": {"w": "magnet_clearance"}}}
}`)

	usages, err := findUsages(map[string]string{"lib": libRoot, "ro": roRoot})
	if err != nil {
		t.Fatalf("FindVariableUsages: %v", err)
	}
	mcUsages := usages["magnet_clearance"]
	if len(mcUsages) != 3 {
		t.Fatalf("expected 3 active usages (excluding deleted model), got %#v", mcUsages)
	}
	// Verify inherited library preset labels for user layers.
	labelsByKey := map[string]string{}
	for _, u := range mcUsages {
		labelsByKey[u.ModelID+":"+u.PresetKey] = u.PresetLabel
	}
	if labelsByKey["lib/case:base"] != "Standard Case" || labelsByKey["lib/case:wide"] != "Wide Case" {
		t.Fatalf("expected inherited library labels on user layers, got %#v", labelsByKey)
	}
	if labelsByKey["ro/clip:tight"] != "Tight" {
		t.Fatalf("expected library usage from ro/clip, got %#v", labelsByKey)
	}

	// Rename updates writable user + writable library files, leaving read-only lib untouched.
	if err := rewriteLinks(libRoot, "magnet_clearance", "mag_gap", 0); err != nil {
		t.Fatalf("RenameVariableLinks: %v", err)
	}
	usagesAfterRename, err := findUsages(map[string]string{"lib": libRoot, "ro": roRoot})
	if err != nil {
		t.Fatal(err)
	}
	if len(usagesAfterRename["mag_gap"]) != 2 || len(usagesAfterRename["magnet_clearance"]) != 1 {
		t.Fatalf("unexpected usages after rename: %#v", usagesAfterRename)
	}

	// Bake deletes links and writes the numeric value into params at the nested dotted path.
	if err := rewriteLinks(libRoot, "mag_gap", "", 0.125); err != nil {
		t.Fatalf("BakeDeletedVariableLinks: %v", err)
	}
	userFile, err := readUserFile("lib/case")
	if err != nil {
		t.Fatal(err)
	}
	if userFile.Base == nil || len(userFile.Base.Links) != 0 || userFile.Base.Params["magnets"].(map[string]any)["clearance"] != 0.125 {
		t.Fatalf("expected baked base param 0.125 and cleared links, got %#v", userFile.Base)
	}
	wideEntry, _ := userFile.Presets.Get("wide")
	if len(wideEntry.Links) != 0 || wideEntry.Params["magnets"].(map[string]any)["clearance"] != 0.125 {
		t.Fatalf("expected baked wide param 0.125 and cleared links, got %#v", wideEntry)
	}
}

func TestRenameAndBakeFailClosedOnCorruptPresetFile(t *testing.T) {
	testutil.IsolateHome(t)
	libRoot := t.TempDir()
	goodDir := filepath.Join(libRoot, "good")
	badDir := filepath.Join(libRoot, "bad")
	if err := os.MkdirAll(goodDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(badDir, 0o755); err != nil {
		t.Fatal(err)
	}

	// Valid user preset file referencing magnet_clearance.
	defaults := map[string]any{"width": 40.0}
	if err := Update("lib/good", goodDir, "base", "user", Values{
		CurrentParams: defaults,
		Baseline:      defaults,
		Links:         map[string]string{"width": "magnet_clearance"},
	}); err != nil {
		t.Fatal(err)
	}
	// Corrupt library preset file in the same writable library.
	testutil.WriteFile(t, filepath.Join(badDir, "presets.json"), "{not valid json")

	if err := rewriteLinks(libRoot, "magnet_clearance", "mag_gap", 0); err == nil {
		t.Fatal("expected RenameVariableLinks to fail on corrupt preset file")
	}
	// Valid user preset must remain untouched (no partial rewrite).
	userFile, err := readUserFile("lib/good")
	if err != nil {
		t.Fatal(err)
	}
	if userFile.Base == nil || userFile.Base.Links["width"] != "magnet_clearance" {
		t.Fatalf("expected valid user preset untouched after failed rename, got %#v", userFile.Base)
	}

	if err := rewriteLinks(libRoot, "magnet_clearance", "", 0.2); err == nil {
		t.Fatal("expected BakeDeletedVariableLinks to fail on corrupt preset file")
	}
	userFile, err = readUserFile("lib/good")
	if err != nil {
		t.Fatal(err)
	}
	if userFile.Base == nil || userFile.Base.Links["width"] != "magnet_clearance" {
		t.Fatalf("expected valid user preset untouched after failed bake, got %#v", userFile.Base)
	}
}

func TestRenameRollsBackWrittenFilesOnPartialWriteFailure(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("directory chmod 0o555 write-block test requires non-root unix")
	}
	testutil.IsolateHome(t)
	libRoot := t.TempDir()
	modelDir := filepath.Join(libRoot, "case")
	if err := os.MkdirAll(modelDir, 0o755); err != nil {
		t.Fatal(err)
	}
	libPresetPath := filepath.Join(modelDir, "presets.json")
	testutil.WriteFile(t, libPresetPath, `{
  "presets": {
    "tight": {"label": "Tight", "links": {"width": "magnet_clearance"}}
  }
}`)

	// User preset file is visited and written before library preset files.
	defaults := map[string]any{"width": 40.0}
	if err := Update("lib/case", modelDir, "base", "user", Values{
		CurrentParams: defaults,
		Baseline:      defaults,
		Links:         map[string]string{"width": "magnet_clearance"},
	}); err != nil {
		t.Fatal(err)
	}
	userPath := mustUserPath(t, "lib/case")
	origUserBytes, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}

	// Make the library model directory read-only so writing the second preset file fails.
	if err := os.Chmod(modelDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = os.Chmod(modelDir, 0o755)
	})

	if err := rewriteLinks(libRoot, "magnet_clearance", "mag_gap", 0); err == nil {
		t.Fatal("expected RenameVariableLinks to fail when second preset directory is read-only")
	}

	// First file must be rolled back to its original bytes and link name.
	afterUserBytes, err := os.ReadFile(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(afterUserBytes, origUserBytes) {
		t.Fatalf("expected user preset file rolled back to original bytes:\ngot:\n%s\nwant:\n%s", afterUserBytes, origUserBytes)
	}
	userFile, err := readUserFile("lib/case")
	if err != nil {
		t.Fatal(err)
	}
	if userFile.Base == nil || userFile.Base.Links["width"] != "magnet_clearance" {
		t.Fatalf("expected user preset link restored to magnet_clearance, got %#v", userFile.Base)
	}
}

func findUsages(roots map[string]string) (map[string][]LinkUsage, error) {
	files, err := ScanLinks(roots, "")
	return files.Usages(), err
}

func rewriteLinks(root, name, target string, value float64) (err error) {
	files, err := ScanLinks(map[string]string{"lib": root}, "lib")
	if err != nil {
		return err
	}
	for _, f := range files {
		f.Rewrite(name, target, value)
	}
	var undo fsutil.Rollback
	defer undo.Finish(&err)
	return files.Apply(&undo)
}
