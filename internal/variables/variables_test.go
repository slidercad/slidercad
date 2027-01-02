package variables

import (
	"errors"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidateNameAndValue(t *testing.T) {
	validNames := []string{"a", "_x", "magnet_clearance", "M3_Hole_2", strings.Repeat("a", 64)}
	for _, name := range validNames {
		if err := ValidateName(name); err != nil {
			t.Errorf("ValidateName(%q) = %v, want nil", name, err)
		}
	}

	invalidNames := []string{
		"",
		" ",
		"1abc",
		"magnet-clearance",
		"magnet.clearance",
		"magnet clearance",
		" leading",
		"trailing ",
		"café",
		strings.Repeat("a", 65),
	}
	for _, name := range invalidNames {
		if err := ValidateName(name); err == nil {
			t.Errorf("ValidateName(%q) = nil, want error", name)
		}
	}

	for _, v := range []float64{0, -12.5, 0.1, 1e9} {
		if err := ValidateValue(v); err != nil {
			t.Errorf("ValidateValue(%v) = %v, want nil", v, err)
		}
	}
	for _, v := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		if err := ValidateValue(v); err == nil {
			t.Errorf("ValidateValue(%v) = nil, want error", v)
		}
	}
}

func TestParseUserVariablesValidAndFailClosed(t *testing.T) {
	validJSON := "\ufeff" + `{
  "unknown_top_level": true,
  "global": {
    "magnet_clearance": {
      "value": 0.1,
      "unit": " mm ",
      "description": "  Extra gap around magnet pockets  ",
      "extra_ignored": 42
    },
    "screw_count": {
      "value": 4
    }
  },
  "libraries": {
    "slidercad-models": {
      "magnet_clearance": {
        "value": 0.15
      }
    }
  }
}`
	parsed, err := ParseUserVariables([]byte(validJSON))
	if err != nil {
		t.Fatalf("ParseUserVariables valid: %v", err)
	}
	mc := parsed.Global["magnet_clearance"]
	if mc.Value != 0.1 || mc.Unit != "mm" || mc.Description != "Extra gap around magnet pockets" {
		t.Fatalf("unexpected magnet_clearance: %+v", mc)
	}
	if parsed.Global["screw_count"].Value != 4 {
		t.Fatalf("unexpected screw_count: %+v", parsed.Global["screw_count"])
	}
	if parsed.Libraries["slidercad-models"]["magnet_clearance"].Value != 0.15 {
		t.Fatalf("unexpected library override: %+v", parsed.Libraries)
	}

	// Empty object is valid.
	empty, err := ParseUserVariables([]byte("{}"))
	if err != nil || len(empty.Global) != 0 || len(empty.Libraries) != 0 {
		t.Fatalf("empty object: %+v, err=%v", empty, err)
	}

	invalidCases := map[string]string{
		"empty":                  "",
		"whitespace":             "   \n\t ",
		"invalid_json":           "{",
		"null_root":              "null",
		"array_root":             "[]",
		"global_null":            `{"global": null}`,
		"global_array":           `{"global": []}`,
		"libraries_null":         `{"libraries": null}`,
		"libraries_array":        `{"libraries": []}`,
		"library_entry_not_obj":  `{"libraries": {"lib": []}}`,
		"library_empty_key":      `{"libraries": {" ": {}}}`,
		"bad_global_name":        `{"global": {"bad-name": {"value": 1}}}`,
		"bad_library_var_name":   `{"libraries": {"lib": {"1bad": {"value": 1}}}}`,
		"entry_not_object":       `{"global": {"x": 1}}`,
		"entry_null":             `{"global": {"x": null}}`,
		"missing_value":          `{"global": {"x": {"unit": "mm"}}}`,
		"null_value":             `{"global": {"x": {"value": null}}}`,
		"bool_value":             `{"global": {"x": {"value": true}}}`,
		"string_value":           `{"global": {"x": {"value": "1.0"}}}`,
		"non_string_unit":        `{"global": {"x": {"value": 1, "unit": 5}}}`,
		"null_unit":              `{"global": {"x": {"value": 1, "unit": null}}}`,
		"non_string_description": `{"global": {"x": {"value": 1, "description": false}}}`,
		"null_description":       `{"global": {"x": {"value": 1, "description": null}}}`,
	}
	for name, raw := range invalidCases {
		t.Run(name, func(t *testing.T) {
			if _, err := ParseUserVariables([]byte(raw)); err == nil {
				t.Errorf("ParseUserVariables(%s) = nil, want error", raw)
			}
		})
	}
}

func TestStoreCRUDPreservesLibrariesAndCorruptBackups(t *testing.T) {
	path := filepath.Join(t.TempDir(), "variables.json")

	// Missing file initializes empty without creating the file on disk.
	store, err := NewStoreAt(path)
	if err != nil {
		t.Fatalf("NewStoreAt missing: %v", err)
	}
	if store.LoadError() != nil || store.CorruptBackupPath() != "" {
		t.Fatalf("unexpected load error on missing file: %v %q", store.LoadError(), store.CorruptBackupPath())
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("missing file should not be created on NewStoreAt")
	}

	// Create, duplicate check, update, rename, delete.
	if err := store.Edit("", func(e Entries) error {
		return e.Set("magnet_clearance", Variable{Value: 0.1, Unit: " mm ", Description: " Gap "}, true)
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	if err := store.Edit("", func(e Entries) error { return e.Set("magnet_clearance", Variable{Value: 0.2}, true) }); !errors.Is(err, ErrVariableExists) {
		t.Fatalf("duplicate Create = %v, want ErrVariableExists", err)
	}
	if got := store.Get().Global; got["magnet_clearance"].Value != 0.1 {
		t.Fatalf("global = %v", got)
	}

	// Seed a libraries map externally and Reload to verify libraries are preserved across writes.
	withLibs := `{
  "global": {
    "magnet_clearance": {"value": 0.1, "unit": "mm"}
  },
  "libraries": {
    "slidercad-models": {
      "magnet_clearance": {"value": 0.15}
    }
  }
}`
	if err := os.WriteFile(path, []byte(withLibs), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Reload(); err != nil {
		t.Fatalf("Reload: %v", err)
	}

	if err := store.Edit("", func(e Entries) error {
		return e.Set("magnet_clearance", Variable{Value: 0.2, Unit: "mm", Description: "Updated"}, false)
	}); err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := store.Edit("", func(e Entries) error { return e.Set("missing", Variable{Value: 1}, false) }); !errors.Is(err, ErrVariableNotFound) {
		t.Fatalf("Update missing = %v, want ErrVariableNotFound", err)
	}

	if err := store.Edit("", func(e Entries) error { return e.Rename("magnet_clearance", "mag_gap") }); err != nil {
		t.Fatalf("Rename: %v", err)
	}
	if err := store.Edit("", func(e Entries) error { return e.Rename("missing", "other") }); !errors.Is(err, ErrVariableNotFound) {
		t.Fatalf("Rename missing = %v, want ErrVariableNotFound", err)
	}
	if err := store.Edit("", func(e Entries) error { return e.Set("other", Variable{Value: 2}, true) }); err != nil {
		t.Fatal(err)
	}
	if err := store.Edit("", func(e Entries) error { return e.Rename("mag_gap", "other") }); !errors.Is(err, ErrVariableExists) {
		t.Fatalf("Rename clash = %v, want ErrVariableExists", err)
	}

	// Re-read from disk to confirm libraries were preserved cleanly.
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := ParseUserVariables(raw)
	if err != nil {
		t.Fatalf("ParseUserVariables after writes: %v", err)
	}
	if reloaded.Global["mag_gap"].Value != 0.2 || reloaded.Global["mag_gap"].Description != "Updated" {
		t.Fatalf("unexpected reloaded global: %+v", reloaded.Global)
	}
	if reloaded.Libraries["slidercad-models"]["magnet_clearance"].Value != 0.15 {
		t.Fatalf("libraries map was not preserved: %+v", reloaded.Libraries)
	}

	deleted := store.Get().Global["mag_gap"]
	err = store.Edit("", func(e Entries) error { return e.Delete("mag_gap") })
	if err != nil || deleted.Value != 0.2 {
		t.Fatalf("Delete = %+v, %v", deleted, err)
	}
	if err := store.Edit("", func(e Entries) error { return e.Delete("mag_gap") }); !errors.Is(err, ErrVariableNotFound) {
		t.Fatalf("second Delete = %v, want ErrVariableNotFound", err)
	}
	// Delete remaining global; file stays because libraries is still populated.
	if err := store.Edit("", func(e Entries) error { return e.Delete("other") }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("file should remain while libraries is populated: %v", err)
	}

	// Remove file externally and Reload resets cleanly.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := store.Reload(); err != nil {
		t.Fatalf("Reload after delete: %v", err)
	}
	if got := store.Get(); len(got.Global) != 0 || len(got.Libraries) != 0 {
		t.Fatalf("expected empty after delete+Reload, got %+v", got)
	}

	// Creating then deleting the sole global removes the empty file.
	if err := store.Edit("", func(e Entries) error { return e.Set("temp", Variable{Value: 1}, true) }); err != nil {
		t.Fatal(err)
	}
	if err := store.Edit("", func(e Entries) error { return e.Delete("temp") }); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expected empty variables.json to be removed, stat err = %v", err)
	}
}

func TestStoreCorruptFileBackupAtLoadAndReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "variables.json")
	corruptContent := `{"global": {"x": {"value": "not-a-number"}}}`
	if err := os.WriteFile(path, []byte(corruptContent), 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := NewStoreAt(path)
	if err != nil {
		t.Fatalf("NewStoreAt corrupt should not fail hard: %v", err)
	}
	if store.LoadError() == nil {
		t.Fatal("expected LoadError to be set")
	}
	backup := store.CorruptBackupPath()
	if backup == "" || !strings.Contains(filepath.Base(backup), "variables.json.corrupt.") {
		t.Fatalf("unexpected CorruptBackupPath: %q", backup)
	}
	backupBytes, err := os.ReadFile(backup)
	if err != nil || string(backupBytes) != corruptContent {
		t.Fatalf("backup mismatch: %q (%v)", string(backupBytes), err)
	}
	// Original file stays untouched on disk.
	origBytes, err := os.ReadFile(path)
	if err != nil || string(origBytes) != corruptContent {
		t.Fatalf("original file should be preserved on disk")
	}

	// Repeated Reload on identical corrupt content does not create a second backup.
	if err := store.Reload(); err == nil {
		t.Fatal("expected Reload error on corrupt file")
	}
	if store.CorruptBackupPath() != backup {
		t.Fatalf("expected single backup for same corrupt content: got %q, want %q", store.CorruptBackupPath(), backup)
	}

	// Fixing the file externally and reloading clears loadErr and corruptBackupPath.
	if err := os.WriteFile(path, []byte(`{"global": {"x": {"value": 1.5}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := store.Reload(); err != nil {
		t.Fatalf("Reload after fix: %v", err)
	}
	if store.LoadError() != nil || store.CorruptBackupPath() != "" {
		t.Fatalf("expected errors cleared after valid reload: %v %q", store.LoadError(), store.CorruptBackupPath())
	}
	if store.Get().Global["x"].Value != 1.5 {
		t.Fatalf("unexpected value after reload: %v", store.Get().Global)
	}
}

func TestFailedStoreUnreadableDirectoryRefusesWritesAndRecoversOnReload(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "variables.json")
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := NewStoreAt(path)
	if err == nil {
		t.Fatal("expected NewStoreAt on directory to return error")
	}

	store := NewFailedStore(path, err)
	if store.LoadError() == nil || store.ReadError() == nil {
		t.Fatalf("expected LoadError and ReadError set, got load=%v read=%v", store.LoadError(), store.ReadError())
	}
	if len(store.Get().Global) != 0 || len(store.Get().Libraries) != 0 {
		t.Fatalf("expected empty state on failed store")
	}
	if err := store.Edit("", func(e Entries) error { return e.Set("gap", Variable{Value: 0.2}, true) }); err == nil {
		t.Fatal("expected Create to refuse writes while readFailed")
	}
	if err := store.Edit("", func(e Entries) error { return e.Set("gap", Variable{Value: 0.3}, false) }); err == nil {
		t.Fatal("expected Update to refuse writes while readFailed")
	}
	if err := store.Edit("", func(e Entries) error { return e.Rename("gap", "gap2") }); err == nil {
		t.Fatal("expected Rename to refuse writes while readFailed")
	}
	if err := store.Edit("", func(e Entries) error { return e.Delete("gap") }); err == nil {
		t.Fatal("expected Delete to refuse writes while readFailed")
	}

	// Reload still fails while the directory is in place.
	if err := store.Reload(); err == nil {
		t.Fatal("expected Reload to keep failing while path is a directory")
	}

	// Removing the bogus directory and reloading recovers cleanly.
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := store.Reload(); err != nil {
		t.Fatalf("Reload after removing directory: %v", err)
	}
	if store.LoadError() != nil || store.ReadError() != nil {
		t.Fatalf("expected errors cleared after recovery, got load=%v read=%v", store.LoadError(), store.ReadError())
	}
	if err := store.Edit("", func(e Entries) error { return e.Set("gap", Variable{Value: 0.2}, true) }); err != nil {
		t.Fatalf("Create after recovery: %v", err)
	}
}
