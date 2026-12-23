package presets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

// slidercad-cli reads preset files on its own, in Python. testdata/listing.json holds the cases both
// must agree on; slidercad_cli/tests/test_presets.py runs the same ones.
func TestListingCasesSharedWithTheCLI(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "listing.json"))
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Files []struct {
			Model string `json:"model"`
			File  string `json:"file"`
		} `json:"files"`
		Listings []struct {
			Name      string           `json:"name"`
			Spec      bool             `json:"spec"`
			Library   json.RawMessage  `json:"library"`
			User      json.RawMessage  `json:"user"`
			Presets   []map[string]any `json:"presets"`
			Preferred string           `json:"preferred"`
		} `json:"listings"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}

	t.Run("files", func(t *testing.T) {
		setTestPresetEnv(t)
		root, err := UserRoot()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases.Files {
			got, err := userPresetPath(c.Model)
			if err != nil {
				t.Fatal(err)
			}
			if want := filepath.Join(root, filepath.FromSlash(c.File)); got != want {
				t.Errorf("user presets of %q = %q, want %q", c.Model, got, want)
			}
		}
	})

	for _, c := range cases.Listings {
		t.Run(c.Name, func(t *testing.T) {
			setTestPresetEnv(t)
			const modelID = "lib/tray"
			modelDir := filepath.Join(t.TempDir(), "tray")
			userPath, err := userPresetPath(modelID)
			if err != nil {
				t.Fatal(err)
			}
			for path, data := range map[string]json.RawMessage{LibraryPresetPath(modelID, modelDir): c.Library, userPath: c.User} {
				if data == nil {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, data, 0o644); err != nil {
					t.Fatal(err)
				}
			}

			defaults := map[string]any{"width": 40, "height": 10, "tab": map[string]any{"size": 1}}
			list, err := ListStrict(modelID, modelDir, defaults, &BaseMeta{NoBase: c.Spec})
			if err != nil {
				t.Fatal(err)
			}
			if got := asListed(t, list); !reflect.DeepEqual(got, c.Presets) {
				t.Errorf("presets:\n got %v\nwant %v", got, c.Presets)
			}
			if got := PreferredKey(modelID, modelDir); got != c.Preferred {
				t.Errorf("preferred = %q, want %q", got, c.Preferred)
			}
		})
	}
}

// asListed is list as the case file writes it: JSON without its empty values.
func asListed(t *testing.T, list []Preset) []map[string]any {
	t.Helper()
	raw, err := json.Marshal(list)
	if err != nil {
		t.Fatal(err)
	}
	var out []map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	for _, preset := range out {
		for key, value := range preset {
			if m, isMap := value.(map[string]any); value == "" || isMap && len(m) == 0 {
				delete(preset, key)
			}
		}
	}
	return out
}
