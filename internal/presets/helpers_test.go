package presets

import (
	"os"
	"path/filepath"
	"testing"
)

func makeCanonicalModelDir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// readUserFileForTest loads a model's user-scope preset file straight from disk.
func readUserFileForTest(t *testing.T, modelID string) PresetFile {
	t.Helper()
	file, err := readPresetFile(mustUserPath(t, modelID))
	if err != nil {
		t.Fatal(err)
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

func mustUserPath(t *testing.T, modelID string) string {
	t.Helper()
	path, err := userPresetPath(modelID)
	if err != nil {
		t.Fatalf("userPresetPath(%q): %v", modelID, err)
	}
	return path
}
