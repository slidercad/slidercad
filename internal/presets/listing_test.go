package presets

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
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
			BOM       bool             `json:"bom"` // the files start with a byte-order mark
			Library   json.RawMessage  `json:"library"`
			User      json.RawMessage  `json:"user"`
			Presets   []map[string]any `json:"presets"`
			Preferred string           `json:"preferred"`
		} `json:"listings"`
		Refused []struct {
			Wrong string          `json:"wrong"`
			File  json.RawMessage `json:"file"`
		} `json:"refused"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}

	t.Run("files", func(t *testing.T) {
		testutil.IsolateHome(t)
		root, err := UserRoot()
		if err != nil {
			t.Fatal(err)
		}
		for _, c := range cases.Files {
			got := mustUserPath(t, c.Model)
			if want := filepath.Join(root, filepath.FromSlash(c.File)); got != want {
				t.Errorf("user presets of %q = %q, want %q", c.Model, got, want)
			}
		}
	})

	for _, c := range cases.Refused {
		t.Run("refused for "+c.Wrong, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "presets.json")
			testutil.WriteFile(t, path, string(c.File))
			if _, err := readPresetFile(path); err == nil {
				t.Error("the file was read")
			}
		})
	}

	for _, c := range cases.Listings {
		t.Run(c.Name, func(t *testing.T) {
			testutil.IsolateHome(t)
			const modelID = "lib/tray"
			modelDir := filepath.Join(t.TempDir(), "tray")
			userPath := mustUserPath(t, modelID)
			for path, data := range map[string]json.RawMessage{LibraryPresetPath(modelID, modelDir): c.Library, userPath: c.User} {
				if data == nil {
					continue
				}
				if c.BOM {
					data = append([]byte("\ufeff"), data...)
				}
				testutil.WriteFile(t, path, string(data))
			}

			defaults := map[string]any{"width": 40, "height": 10, "tab": map[string]any{"size": 1}}
			list, err := ListStrict(modelID, modelID, modelDir, defaults, c.Spec)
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
