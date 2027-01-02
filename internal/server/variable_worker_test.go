package server

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/variables"
)

// Use the real Python endpoints so these tests exercise both trips through
// Go's schema and the resolver's distinction between hidden and editable fields.
func variableLibrary(t *testing.T, files map[string]string) (*Server, string) {
	t.Helper()
	s := newTestServer(t, nil)
	root := t.TempDir()
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	for path, body := range files {
		writeTestFile(t, filepath.Join(root, path), body)
	}
	serveLibraries(t, s, config.Library{ID: "lib", Name: "Library", Path: root})
	return s, root
}

func TestVariablePlanHiddenAndExplicitGroupFields(t *testing.T) {
	s, root := variableLibrary(t, map[string]string{
		"clip.py": `from dataclasses import dataclass
__role__ = "component"
@dataclass
class ClipParams:
    width: float = 40.0
    height: float = 5.0
def create(params: ClipParams):
    return params
`,
		"clip.presets.json": `{"base":{"links":{"width":"gap"}}}`,
		"box.py": `from dataclasses import dataclass
from slidercad import group
from clip import ClipParams
@dataclass
class BoxParams:
    hidden: ClipParams = group(ClipParams, hide=["width"])
    explicit: ClipParams = group(ClipParams, params={"width":40.0})
def create(params: BoxParams):
    return params
`,
		"box.presets.json": `{"base":{"verification":{"status":"verified","note":"shared"}}}`,
	})
	const url = "/api/variables/gap"
	route := modelPath("lib/box", "/presets")
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"gap","value":50}`)
	var result presetsResponse
	decode(t, mustServe(t, s, "PUT", route+"/base/verification", `{"scope":"library","status":"verified","note":"local"}`), &result)
	base := result.Presets[0]
	if len(base.ResolvedLinks) != 0 || len(base.VariableOverrides) != 1 || base.VariableOverrides["hidden.width"] != "gap" {
		t.Fatal(base)
	}
	mustServe(t, s, "PUT", url, `{"scope":"global","value":51}`)
	decode(t, mustServe(t, s, "GET", route, nil), &result)
	if v := result.Presets[0].Verification; v == nil || v.Status != "unverified" || v.Note != "local" {
		t.Fatal(v)
	}
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 45}
	impact := previewVariable(t, s, "PUT", url, body)
	if len(impact.Presets) != 2 || impact.Presets[0].ModelID != "lib/box" || !impact.Presets[0].ResetsVerification ||
		!slices.Equal(impact.Presets[0].FieldPaths, []string{"hidden.width"}) {
		t.Fatalf("impact = %+v", impact)
	}
	body["expected_plan"] = impact.Plan
	mustServe(t, s, "PUT", url, body)
	if v := readPresets(t, filepath.Join(root, "box.presets.json")).Base.Verification; v.Status != "unverified" || v.Note != "shared" {
		t.Fatal(v)
	}
}
