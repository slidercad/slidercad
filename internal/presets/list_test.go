package presets

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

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
	list, err := ListStrict("lib/test_model_unique_123", dir, defaults, false)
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
	list := List("lib/test_custom_base_model", dir, defaults, false)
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

	alphaList, err := ListStrict(alphaID, sharedDir, defaults, false)
	if err != nil {
		t.Fatalf("ListStrict alpha failed: %v", err)
	}
	if len(alphaList) != 2 || alphaList[1].Key != "alpha_large" || alphaList[1].Params["size"] != 40.0 {
		t.Fatalf("unexpected alpha presets: %#v", alphaList)
	}

	betaList, err := ListStrict(betaID, sharedDir, defaults, false)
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
	alphaList, _ = ListStrict(alphaID, sharedDir, defaults, false)
	betaList, _ = ListStrict(betaID, sharedDir, defaults, false)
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

	if _, err := ListStrict("lib/corrupt_model", dir, defaults, false); err == nil {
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
	listed, err := ListStrict("lib/corrupt_model", dir, defaults, false)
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

	listA, err := ListStrict(idA, dirA, defaults, false)
	if err != nil {
		t.Fatal(err)
	}
	listB, err := ListStrict(idB, dirB, defaults, false)
	if err != nil {
		t.Fatal(err)
	}
	listUnderscore, err := ListStrict(idUnderscore, dirA, defaults, false)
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
		for _, p := range List(modelID, dir, defaults, false) {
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
