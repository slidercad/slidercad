package server

import (
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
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

func TestUpdateDefaultsOnlyBaseLinksChange(t *testing.T) {
	const src = `from dataclasses import dataclass
@dataclass
class BoxParams:
    width: float = 40.0
    height: float = 40.0
    depth: float = 40.0
def create(params: BoxParams):
    return params
`
	s, root := variableLibrary(t, map[string]string{
		"box.py":           src,
		"box.presets.json": `{"base":{"links":{"width":"gap","depth":"gap"}}}`,
		"variables.json":   `{"variables":{"gap":{"value":40},"fit":{"value":40}}}`,
	})
	route := modelPath("lib/box", "/update-defaults")
	body := map[string]any{
		"params": map[string]any{"width": 40, "height": 40, "depth": 40},
		"links":  map[string]string{"width": "fit", "height": "gap"},
	}
	want := []worker.DefaultLinkChange{
		{Path: "depth", Before: "gap"},
		{Path: "height", After: "gap"},
		{Path: "width", Before: "gap", After: "fit"},
	}
	path := filepath.Join(root, "box.presets.json")
	check := func(dry bool, expected []worker.DefaultLinkChange, stored map[string]string) {
		t.Helper()
		body["dry_run"] = dry
		var resp worker.UpdateDefaultsResponse
		decode(t, mustServe(t, s, "POST", route, body), &resp)
		if !resp.OK || len(resp.Changes) > 0 || resp.Updated != 0 || resp.LinkChanges == nil || !slices.Equal(resp.LinkChanges, expected) {
			t.Fatalf("dry_run=%v: %+v", dry, resp)
		}
		body["expected_sha256"] = resp.SHA256
		if links := readPresets(t, path).Base.Links; !maps.Equal(links, stored) {
			t.Fatalf("stored links = %v, want %v", links, stored)
		}
		wantFileContent(t, filepath.Join(root, "box.py"), src)
	}
	saved := map[string]string{"width": "fit", "height": "gap"}
	check(true, want, map[string]string{"width": "gap", "depth": "gap"})
	check(false, want, saved)
	check(true, nil, saved)

	// A personal link can change without changing either the source or the library links.
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"mine","value":40}`)
	body["links"] = map[string]string{"width": "fit", "height": "gap", "depth": "mine"}
	personal := []worker.DefaultLinkChange{{Path: "depth", After: "mine", Personal: true}}
	check(true, personal, saved)
	check(false, personal, saved)
	check(true, nil, saved)
	body["links"] = saved
	check(true, []worker.DefaultLinkChange{{Path: "depth", Before: "mine", Personal: true}}, saved)
}

func TestVariablePlanKeepsOptionalGroupOff(t *testing.T) {
	const src = `from dataclasses import dataclass
from slidercad import group
@dataclass
class LidParams:
    height: float = 40.0
@dataclass
class BoxParams:
    width: float = 40.0
    lid: LidParams | None = group(LidParams, enabled=False)
def create(params: BoxParams):
    return params
`
	s, root := variableLibrary(t, map[string]string{
		"box.py":           src,
		"box.presets.json": `{"base":{"links":{"width":"gap","lid.height":"gap"}}}`,
	})
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 42}
	const url = "/api/variables/gap"
	impact := previewVariable(t, s, "PUT", url, body)
	if len(impact.Problems) > 0 || len(impact.SourceChanges) != 1 || impact.SourceChanges[0].Path != "width" ||
		len(impact.Unchecked) != 1 || !strings.Contains(impact.Unchecked[0].Reason, "lid.height") {
		t.Fatalf("preview: %+v", impact)
	}
	body["expected_plan"] = impact.Plan
	mustServe(t, s, "PUT", url, body)
	wantFileContent(t, filepath.Join(root, "box.py"), strings.Replace(src, "width: float = 40.0", "width: float = 42.0", 1))
	var answer presetsResponse
	decode(t, mustServe(t, s, "GET", modelPath("lib/box", "/presets"), nil), &answer)
	start := answer.GroupStarts["lid"]
	if start.Links["lid.height"] != "gap" || start.Params["height"] != 42.0 {
		t.Fatalf("optional lid start: %+v", start)
	}
	body["value"] = 40
	if impact := previewVariable(t, s, "PUT", url, body); len(impact.Unchecked) != 0 {
		t.Fatalf("listed a literal that is already right: %+v", impact)
	}
}

func TestVariablePlanOnlyNewPresetErrorsBlock(t *testing.T) {
	s, root := variableLibrary(t, map[string]string{
		"box.py": `from dataclasses import dataclass
@dataclass
class BoxParams:
    width: float = 40.0
    count: int = 40
def create(params: BoxParams):
    return params
`,
		"box.presets.json": `{"presets":{"wide":{"links":{"width":"missing","count":"gap"}}}}`,
	})
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 42}
	const url = "/api/variables/gap"
	confirmVariable(t, s, "PUT", url, body)
	body["value"] = 43.5
	blocked := previewVariable(t, s, "PUT", url, body)
	if len(blocked.Problems) != 1 || !strings.Contains(blocked.Problems[0], "count") || strings.Contains(blocked.Problems[0], "missing") {
		t.Fatalf("only the new int conflict should block: %+v", blocked)
	}
	// Another program saved a fraction, so the preset is broken whatever this edit does.
	writeTestFile(t, variables.LibraryPath(root), `{"variables":{"gap":{"value":41.5}}}`)
	if impact := previewVariable(t, s, "PUT", url, body); len(impact.Problems) != 0 || len(impact.Presets) != 1 {
		t.Fatalf("an int conflict from before the change should not block: %+v", impact)
	}
	// Base would have to write the fraction in the integer's own literal.
	writeTestFile(t, filepath.Join(root, "box.presets.json"), `{"base":{"links":{"count":"gap"}}}`)
	if impact := previewVariable(t, s, "PUT", url, body); len(impact.Problems) != 1 || !strings.Contains(impact.Problems[0], "count") {
		t.Fatalf("a fraction cannot be an integer's default: %+v", impact)
	}
}
