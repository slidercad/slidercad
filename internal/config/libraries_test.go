package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNormalizeLibrariesDisambiguatesSameNamedFolders(t *testing.T) {
	base := t.TempDir()
	pathA := filepath.Join(base, "repos", "code-cad")
	pathB := filepath.Join(base, "Documents", "code-cad")

	libs := NormalizeLibraries([]Library{
		{Path: pathA},
		{Path: pathB},
		{Path: pathA + string(os.PathSeparator)}, // duplicate path must be dropped
		{Path: "   "},                            // empty path must be dropped
	})

	if len(libs) != 2 {
		t.Fatalf("expected 2 unique libraries, got %d: %+v", len(libs), libs)
	}
	if libs[0].ID == libs[1].ID {
		t.Fatalf("expected distinct IDs for same-named folders, got %+v", libs)
	}
	if libs[0].Name != "code-cad (repos)" || libs[1].Name != "code-cad (Documents)" {
		t.Fatalf("expected parent-disambiguated names, got %+v", libs)
	}

	// Preserving existing IDs even when user renames both libraries to the same display label
	renamed := NormalizeLibraries([]Library{
		{ID: libs[0].ID, Name: "Shared Name", Path: libs[0].Path},
		{ID: libs[1].ID, Name: "Shared Name", Path: libs[1].Path},
	})
	if len(renamed) != 2 || renamed[0].ID != libs[0].ID || renamed[1].ID != libs[1].ID {
		t.Fatalf("expected existing IDs preserved across renames, got %+v", renamed)
	}
	if renamed[0].Name != "Shared Name" || renamed[1].Name != "Shared Name" {
		t.Fatalf("expected explicit user names kept verbatim, got %+v", renamed)
	}
}

func TestLibraryOriginRoundTripsAndOmitsWhenUnset(t *testing.T) {
	origin := LibraryOrigin{Source: "github.com/slidercad/models", Commit: strings.Repeat("a", 40), TreeHash: "sha256:x"}
	libs := NormalizeLibraries([]Library{
		{ID: "models", Name: "Models", Path: filepath.Join(t.TempDir(), "models"), ReadOnly: true, Origin: origin},
		{ID: "mine", Name: "Mine", Path: filepath.Join(t.TempDir(), "mine")},
	})
	if libs[0].Origin != origin {
		t.Fatalf("NormalizeLibraries dropped origin: %+v", libs[0])
	}
	data, err := json.Marshal(libs)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(data), `"origin"`) != 1 {
		t.Fatalf("an unset origin should be omitted: %s", data)
	}
	var back []Library
	if err := json.Unmarshal(data, &back); err != nil || back[0].Origin != origin {
		t.Fatalf("round trip = %+v, %v", back, err)
	}
}
