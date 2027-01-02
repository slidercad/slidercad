package presets

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

func readText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestKeysThatSliderCADDoesNotKnowStayInPlace(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "box")
	path := filepath.Join(dir, "presets.json")
	testutil.WriteFile(t, path, `{
  "$schema": "https://example.com/presets.json",
  "base": {"verification": {"status": "verified"}, "author": {"name": "Ann"}},
  "presets": {
    "b": {"label": "B", "Params": {"width": 2}, "order": [3, 1]},
    "a": {"label": "A", "zeta": null, "alpha": 1}
  }
}`)

	if _, err := DowngradeBaseVerificationForFile(filepath.Join(dir, "box.py")); err != nil {
		t.Fatal(err)
	}
	if err := Update("lib/box", dir, "b", "library", Values{
		CurrentParams: map[string]any{"width": 3.0}, Baseline: map[string]any{"width": 1.0},
	}); err != nil {
		t.Fatal(err)
	}
	// "Params" is read as "params", as encoding/json matches names in any case, so only one of them is left.
	want := `{
  "base": {
    "author": {
      "name": "Ann"
    }
  },
  "presets": {
    "b": {
      "label": "B",
      "params": {
        "width": 3
      },
      "order": [
        3,
        1
      ]
    },
    "a": {
      "label": "A",
      "alpha": 1,
      "zeta": null
    }
  },
  "$schema": "https://example.com/presets.json"
}
`
	if got := readText(t, path); got != want {
		t.Errorf("presets.json:\n%s\nwant:\n%s", got, want)
	}
}

func TestAFileWithOnlyUnknownKeysIsKept(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "box")
	path := filepath.Join(dir, "presets.json")
	for name, c := range map[string]struct{ file, want string }{
		"in the file":     {`{"future": 1, "presets": {"a": {"label": "A"}}}`, `"future": 1`},
		"in base":         {`{"base": {"future": 1}, "presets": {"a": {"label": "A"}}}`, `"future": 1`},
		"nothing unknown": {`{"presets": {"a": {"label": "A"}}}`, ""},
	} {
		t.Run(name, func(t *testing.T) {
			testutil.WriteFile(t, path, c.file)
			if err := Delete("lib/box", dir, "a", "library"); err != nil {
				t.Fatal(err)
			}
			if c.want == "" {
				if _, err := os.Stat(path); !os.IsNotExist(err) {
					t.Fatalf("expected the empty file to be removed, got %v", err)
				}
				return
			}
			if got := readText(t, path); !strings.Contains(got, c.want) {
				t.Errorf("presets.json = %s, want %s in it", got, c.want)
			}
		})
	}
}

func TestAUserLayerWithAnUnknownKeyIsNotDropped(t *testing.T) {
	testutil.IsolateHome(t)
	dir := makeCanonicalModelDir(t, "box")
	testutil.WriteFile(t, filepath.Join(dir, "presets.json"), `{"presets": {"a": {"label": "A"}}}`)
	userPath := mustUserPath(t, "lib/box")
	testutil.WriteFile(t, userPath, `{"presets": {"a": {"params": {"width": 2}, "future": 1}}}`)

	same := map[string]any{"width": 1.0}
	if err := Update("lib/box", dir, "a", "user", Values{CurrentParams: same, Baseline: same}); err != nil {
		t.Fatal(err)
	}
	if got := readText(t, userPath); !strings.Contains(got, `"future": 1`) || strings.Contains(got, "width") {
		t.Errorf("user presets = %s", got)
	}
}
