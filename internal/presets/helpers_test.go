package presets

import (
	"os"
	"path/filepath"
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

func mustUserPath(t *testing.T, modelID string) string {
	t.Helper()
	path, err := userPresetPath(modelID)
	if err != nil {
		t.Fatalf("userPresetPath(%q): %v", modelID, err)
	}
	return path
}
