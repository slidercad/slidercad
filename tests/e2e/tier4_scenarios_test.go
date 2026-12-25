//go:build e2e

package e2e_test

import (
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

// T4-01: Real-World examples/demo_library End-to-End Maker Workflow
func TestT4_01_DemoLibraryMakerWorkflow(t *testing.T) {
	t.Parallel()
	demoDir := filepath.Join(t.TempDir(), "demo_library")
	copyLibrary(t, repoPath("examples", "demo_library"), demoDir)
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, oneLibrary("demo", demoDir), "")

	// (a) Always-runnable discovery, schema, presets & persistence checks
	if model := srv.modelsByID(t)["demo/gridfinity_bin"]; model["parametric"] != true {
		t.Fatalf("demo/gridfinity_bin should be discovered as parametric, got %v", model)
	}
	detail := srv.mustGet(t, srv.modelPath("demo/gridfinity_bin", ""))
	fields := jsonSlice(t, detail["fields"], "fields")
	for _, group := range []string{"core", "base", "stacking_lip", "label", "scoop", "dividers", "overhang"} {
		if findField(fields, group) == nil {
			t.Fatalf("gridfinity_bin schema missing group %q: %v", group, fields)
		}
	}
	var shipped map[string]any
	for _, item := range jsonSlice(t, detail["presets"], "presets") {
		if preset := jsonMap(t, item, "preset"); jsonStr(preset, "key") == "1x1x4u_scoop_label_1u" {
			shipped = jsonMap(t, preset["params"], "shipped.params")
		}
	}
	if shipped == nil {
		t.Fatalf("gridfinity_bin missing 1x1x4u_scoop_label_1u preset: %v", detail["presets"])
	}

	// Widen the bin to 4 units, save it as a new library preset, and mark it verified
	wide := jsonMap(t, detail["defaults"], "defaults")
	jsonMap(t, wide["core"], "defaults.core")["grid_x"] = 4
	srv.mustPost(t, srv.modelPath("demo/gridfinity_bin", "/presets"), map[string]any{
		"label":        "Wide Bin",
		"description":  "Four units across",
		"scope":        "library",
		"params":       wide,
		"verification": map[string]any{"status": "verified", "note": "Printed cleanly"},
	})
	readJSONFile(t, filepath.Join(demoDir, "gridfinity_bin", "presets.json"))

	// (b) Real-CAD geometry render + STL/STEP/3MF browser download export
	t.Run("RealCAD", func(t *testing.T) {
		py := requireRealCAD(t)
		srv := startServer(t, serverOpts{})
		srv.configure(t, oneLibrary("demo", demoDir), py)
		renderParts(t, srv.mustRender(t, "demo/gridfinity_bin", nil))
		renderParts(t, srv.mustRender(t, "demo/gridfinity_bin", shipped))
		for format, quality := range map[string]string{"stl": "fine", "step": "standard", "3mf": "standard"} {
			_, exported := srv.mustExport(t, "demo/gridfinity_bin", map[string]any{"format": format, "quality": quality})
			requireValidExport(t, format, exported)
		}
	})
}

// T4-02: Reference-library workflow — discovery, export naming, then real geometry and exports.
// Asserts properties of whatever the reference library contains, never a fixed roster: see the
// Area F11 comment in tier1_artifacts_test.go.
func TestT4_02_ReferenceLibraryWorkflow(t *testing.T) {
	t.Parallel()
	libCopy := filepath.Join(t.TempDir(), "reference-library")
	copyLibrary(t, referenceLibraryDir(t), libCopy)
	library := oneLibrary("ref", libCopy)
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, library, "")

	// (a) Always-runnable: every model parses, enough are parametric, details load.
	var standalone []string
	for id, model := range srv.modelsByID(t) {
		if problem := jsonStr(model, "parse_error"); problem != "" {
			t.Fatalf("model %q failed to parse (%q)", id, problem)
		}
		if model["parametric"] != true {
			continue
		}
		srv.mustGet(t, srv.modelPath(id, ""))
		// Components are parts of other models and specs have no geometry: only models stand alone.
		if jsonStr(model, "role") == "model" {
			standalone = append(standalone, id)
		}
	}
	if len(standalone) < 4 {
		t.Fatalf("expected at least 4 standalone parametric models, got %v", standalone)
	}
	slices.Sort(standalone)

	// Export-name returns lowercase snake_case stems via worker IPC.
	w := startWorker(t, resolvePython(t), workerOpts{libraries: library, useMockCAD: true})
	snakeCase := regexp.MustCompile(`^[a-z0-9_]+$`)
	for _, id := range standalone {
		resp := w.mustPost(t, w.modelPath(id, "/export-name"), map[string]any{"params": map[string]any{}})
		if stem := jsonStr(resp, "export_filename"); !snakeCase.MatchString(strings.ReplaceAll(stem, ".", "_")) {
			t.Fatalf("model %s export_filename stem %q is not lowercase snake_case", id, stem)
		}
	}

	// (b) Real-CAD geometry renders and STL/STEP exports, across several real models.
	t.Run("RealCAD", func(t *testing.T) {
		py := requireRealCAD(t)
		srv := startServer(t, serverOpts{})
		srv.configure(t, library, py)
		for _, id := range standalone[:4] {
			// Render at the model's own defaults, then at its first library preset if it has one.
			paramSets := []map[string]any{{}}
			for _, item := range jsonSlice(t, srv.mustGet(t, srv.modelPath(id, ""))["presets"], "presets") {
				preset := jsonMap(t, item, "preset")
				if jsonStr(preset, "source") != "library" {
					continue
				}
				if params, ok := preset["params"].(map[string]any); ok && len(params) > 0 {
					paramSets = append(paramSets, params)
				}
				break
			}
			for _, params := range paramSets {
				renderParts(t, srv.mustRender(t, id, params))
				for _, format := range []string{"stl", "step"} {
					_, exported := srv.mustExport(t, id, map[string]any{"params": params, "format": format, "quality": "standard"})
					requireValidExport(t, format, exported)
				}
			}
		}
	})
}
