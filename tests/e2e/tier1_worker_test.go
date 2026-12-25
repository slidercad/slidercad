//go:build e2e

package e2e_test

import (
	"bytes"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// ---------- Area A: Worker IPC Security & Safe Source Updates (F1, F2) ----------

func TestT1_F1_01_WorkerStartupHandshake(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{})
	if w.port <= 0 || w.port > 65535 {
		t.Fatalf("expected valid TCP port from READY handshake, got %d", w.port)
	}
}

func TestT1_F1_02_ValidBearerAndLoopbackHealth(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{})
	body := w.mustGet(t, "/health")
	for _, key := range []string{"python_version", "build123d_version", "ocp_tessellate_version"} {
		if _, exists := body[key]; !exists {
			t.Fatalf("GET /health missing required contract key %q in %v", key, body)
		}
	}
}

func TestT1_F1_03_AlternateLoopbackHosts(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{})
	for _, name := range []string{"localhost", "LOCALHOST", "[::1]"} {
		host := fmt.Sprintf("%s:%d", name, w.port)
		resp, raw := w.mustDo(t, request{method: http.MethodGet, path: "/health", host: host})
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("Host %q status = %d, want 200 (body: %s)", host, resp.StatusCode, raw)
		}
	}
}

func TestT1_F1_04_MissingOrWrongBearerTokenRejected(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{})
	for name, header := range map[string]string{
		"missing":      "",
		"wrong_bearer": "Bearer wrong-token-value",
		"basic_auth":   "Basic dXNlcjpwYXNz",
	} {
		t.Run(name, func(t *testing.T) {
			code, body := w.callJSON(t, request{
				method:  http.MethodGet,
				path:    "/health",
				headers: map[string]string{"Authorization": header},
			})
			if code != http.StatusUnauthorized && code != http.StatusForbidden {
				t.Fatalf("status = %d, want 401 or 403", code)
			}
			if body["ok"] != false {
				t.Fatalf("expected ok=false, got %v", body)
			}
		})
	}
}

func TestT1_F1_05_NonLoopbackHostRejected(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{})
	resp, raw := w.mustDo(t, request{method: http.MethodGet, path: "/health", host: "evil.example:8080"})
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("non-loopback Host status = %d, want 403 (body: %s)", resp.StatusCode, raw)
	}
}

func TestT1_F2_01_02_03_UpdateDefaultsDryRunApplyAndSyntax(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	pyFile := filepath.Join(libDir, "stdlib_dataclass.py")
	original := readFile(t, pyFile)
	originalSHA := sha256HexFile(t, pyFile)
	w := startMockWorker(t, libDir)
	route := w.modelPath("mylib/stdlib_dataclass", "/update-defaults")

	// T1-F2-01: dry_run=true returns sha256 matching disk and leaves bytes untouched
	dry := w.mustPost(t, route, map[string]any{
		"params":  map[string]any{"width": 24.5},
		"dry_run": true,
	})
	if got := jsonStr(dry, "sha256"); got != originalSHA {
		t.Fatalf("dry-run sha256 = %q, want %q", got, originalSHA)
	}
	if !bytes.Equal(readFile(t, pyFile), original) {
		t.Fatalf("dry-run mutated file on disk")
	}

	// T1-F2-02: apply with valid expected_sha256
	w.mustPost(t, route, map[string]any{
		"params":          map[string]any{"width": 24.5},
		"expected_sha256": originalSHA,
		"dry_run":         false,
	})
	requireDefaultWidth(t, w, "mylib/stdlib_dataclass", 24.5)

	// T1-F2-03: valid Python syntax + render succeeds
	requireCompiles(t, pyFile)
	w.mustRender(t, "mylib/stdlib_dataclass", nil)
}

// requireDefaultWidth checks the default the worker now reads from a model's source.
func requireDefaultWidth(t *testing.T, w *apiClient, modelID string, want float64) {
	t.Helper()
	schema := w.mustGet(t, w.modelPath(modelID, "/schema"))
	if got := jsonMap(t, schema["defaults"], "defaults")["width"]; got != want {
		t.Fatalf("%s default width = %v, want %v", modelID, got, want)
	}
}

func requireCompiles(t *testing.T, pyFile string) {
	t.Helper()
	if out, err := exec.Command(resolvePython(t), "-m", "py_compile", pyFile).CombinedOutput(); err != nil {
		t.Fatalf("py_compile %s failed: %v\n%s", pyFile, err, out)
	}
}

// ---------- Area B: Python 3.11-3.14 Typing, BOM & Render Performance (F3, F4) ----------

func TestT1_F3_01_02_03_04_05_TypingAndUTF8BOM(t *testing.T) {
	t.Parallel()
	w := startMockWorker(t, setupTempModelLib(t, map[string]string{"typing_bom.py": fixture}))

	// T1-F3-05: UTF-8 BOM discovered as parametric
	if model := w.modelsByID(t)["mylib/typing_bom"]; model["parametric"] != true {
		t.Fatalf("typing_bom should be discovered as parametric, got %v", model)
	}

	// T1-F3-01: PEP 604 float | None unwrapped cleanly
	fields := jsonSlice(t, w.mustGet(t, w.modelPath("mylib/typing_bom", "/schema"))["fields"], "fields")
	optFloat := findField(fields, "opt_float")
	if optFloat == nil {
		t.Fatalf("opt_float missing from schema fields: %v", fields)
	}
	if optFloat["nullable"] != true {
		t.Fatalf("opt_float expected nullable=true, got %v", optFloat)
	}
	if fType := jsonStr(optFloat, "type"); fType != "float" && fType != "number" {
		t.Fatalf("opt_float expected unwrapped float/number type, got %q (%v)", fType, optFloat)
	}

	// T1-F3-02 & T1-F3-03: str | None, int | None, bare list coercion
	w.mustRender(t, "mylib/typing_bom", map[string]any{"opt_str": nil, "opt_int": nil, "tags": []string{"a", "b"}})
	w.mustRender(t, "mylib/typing_bom", map[string]any{"opt_str": "hello", "opt_int": 7, "tags": []string{"x"}})

	// T1-F3-04: Optional[bool] / bool | None empty string "" -> None (not False!)
	name := w.mustPost(t, w.modelPath("mylib/typing_bom", "/export-name"), map[string]any{
		"params": map[string]any{"opt_bool": ""},
	})
	if stem := jsonStr(name, "export_filename"); !strings.Contains(stem, "flag_none") {
		t.Fatalf("opt_bool=\"\" coerced unexpectedly; export_filename = %q, want *flag_none*", stem)
	}
}

func TestT1_F4_01_RenderCacheHitAndDeterministicCacheTag(t *testing.T) {
	t.Parallel()
	w := startMockWorker(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))

	first := w.mustRender(t, "mylib/stdlib_dataclass", map[string]any{"width": 12.0})
	if first["cached"] == true {
		t.Fatalf("first render should have cached=false, got true")
	}
	second := w.mustRender(t, "mylib/stdlib_dataclass", map[string]any{"width": 12.0})
	if second["cached"] != true {
		t.Fatalf("second identical render should have cached=true, got %v", second)
	}
	changed := w.mustRender(t, "mylib/stdlib_dataclass", map[string]any{"width": 30.0})
	if changed["cached"] == true {
		t.Fatalf("changed param render should have cached=false, got true")
	}
	before := jsonMap(t, first["bbox"], "first.bbox")
	after := jsonMap(t, changed["bbox"], "changed.bbox")
	if before["dx"] == after["dx"] {
		t.Fatalf("changing width 12 -> 30 did not update bbox dx (%v == %v)", before["dx"], after["dx"])
	}
}

func TestT1_F4_02_GoRawJSONRenderForwarding(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	resp := srv.mustRender(t, "mylib/stdlib_dataclass", nil)
	for _, k := range []string{"shapes", "build_time_ms", "cached"} {
		if _, exists := resp[k]; !exists {
			t.Fatalf("Go render response missing key %q: %v", k, resp)
		}
	}
}

func TestT1_F4_03_RealCADEdgeDeduplication(t *testing.T) {
	t.Parallel()
	py := requireRealCAD(t)
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	w := startWorker(t, py, workerOpts{libraries: oneLibrary("mylib", libDir)})
	if edges := countEdgesInRender(t, w.mustRender(t, "mylib/stdlib_dataclass", nil)); edges != 12 {
		t.Fatalf("Box unique edge count = %d, want 12 (duplicate half-edges present if 24)", edges)
	}
}

// Not parallel: it times a render, and other tests' work would slow it.
func TestT1_F4_04_RealCADRenderCacheSpeedSanity(t *testing.T) {
	py := requireRealCAD(t)
	demoCopy := filepath.Join(t.TempDir(), "demo")
	copyLibrary(t, repoPath("examples", "demo_library"), demoCopy)
	w := startWorker(t, py, workerOpts{libraries: oneLibrary("demo", demoCopy)})
	w.mustRender(t, "demo/gridfinity_bin", nil)

	start := time.Now()
	second := w.mustRender(t, "demo/gridfinity_bin", nil)
	elapsed := time.Since(start)
	if second["cached"] != true {
		t.Fatalf("second gridfinity_bin render expected cached=true, got %v", second)
	}
	if elapsed >= 500*time.Millisecond {
		t.Fatalf("cached gridfinity_bin render took %v, want < 500ms", elapsed)
	}
}

// ---------- Area C: Progressive Discovery, slidercad Package & Contract Doc (F5, F6) ----------

// Every kind of file discovery has to tell apart, and some it has to leave out.
var discoveryLibrary = map[string]string{
	"arbitrary_script.py": fixture,
	"stdlib_dataclass.py": fixture,
	"syntax_error.py":     fixture,
	"full_meta/full_meta.py": `from dataclasses import dataclass
from slidercad import group, param, param_list
import build123d as b3d

@dataclass
class SubGroup:
    """Nested group doc."""
    enabled: bool = param(True, description="Enable feature")
    count: int = param(2, description="Count", when={"enabled": True})

@dataclass
class FullMetaParams:
    mode: str = param("a", description="Mode")
    sub: SubGroup = group(SubGroup)
    holes: list[float] = param_list(lambda: [3.0, 5.0], description="Hole diameters", unit="mm")

def create_full_meta(params: FullMetaParams):
    return b3d.Box(10, 10, 10)
`,
	"components/sample_comp/sample_comp.py": "__role__ = \"component\"\ndef create_sample_comp(): pass\n",
	"specs/sample_spec/sample_spec.py":      "__role__ = \"spec\"\nfrom dataclasses import dataclass\nfrom slidercad import param\n@dataclass\nclass SampleSpecParams:\n    width: float = param()\n    depth: float = param()\n",
	"specs/sample_spec/presets.json":        `{"presets": {"standard": {"params": {"width": 10.0, "depth": 5.0}}}}`,
	"spec_consumer.py": `from dataclasses import dataclass
from slidercad import group
from specs.sample_spec.sample_spec import SampleSpecParams
import build123d as b3d

@dataclass
class SpecConsumerParams:
    spec: SampleSpecParams = group(SampleSpecParams, preset="standard")

def create_spec_consumer(params: SpecConsumerParams):
    return b3d.Box(params.spec.width, params.spec.depth, 5)

def preview_spec_consumer(params: SpecConsumerParams):
    return b3d.Box(params.spec.width + 10, params.spec.depth + 10, 2)
`,
	"utils/helper_not_model.py":         "def helper(): return 1\n",
	"components/comp_helper_not_cad.py": "CONST = 123\n",
	"exports/exported_not_model.py":     "def create_x(): pass\n",
	"__pycache__/cached_not_model.py":   "def create_y(): pass\n",
	".venv/venv_not_model.py":           "def create_z(): pass\n",
	"tests/test_not_model.py":           "def create_w(): pass\n",
}

func TestT1_F5_01_to_06_ProgressiveDiscoveryAndASTCache(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, discoveryLibrary)
	w := startMockWorker(t, libDir)
	models := w.modelsByID(t)
	schema := func(t *testing.T, id string) map[string]any {
		t.Helper()
		return w.mustGet(t, w.modelPath(id, "/schema"))
	}

	t.Run("F5-01 arbitrary script", func(t *testing.T) {
		if model := models["mylib/arbitrary_script"]; model["parametric"] != false {
			t.Fatalf("arbitrary_script should be discovered with parametric=false, got %v", model)
		}
		w.mustRender(t, "mylib/arbitrary_script", nil)
	})

	t.Run("F5-02 stdlib dataclass", func(t *testing.T) {
		if model := models["mylib/stdlib_dataclass"]; model["parametric"] != true {
			t.Fatalf("stdlib_dataclass should be discovered as parametric, got %v", model)
		}
		if findField(jsonSlice(t, schema(t, "mylib/stdlib_dataclass")["fields"], "fields"), "width") == nil {
			t.Fatalf("stdlib_dataclass missing width field in schema")
		}
	})

	t.Run("F5-03 full metadata", func(t *testing.T) {
		if model := models["mylib/full_meta"]; model["parametric"] != true {
			t.Fatalf("full_meta should be discovered as parametric, got %v", model)
		}
		if base, present := schema(t, "mylib/full_meta")["base_preset"]; present {
			t.Fatalf("schema should no longer carry base_preset: %v", base)
		}
	})

	t.Run("F5-04 syntax error stays visible", func(t *testing.T) {
		model, found := models["mylib/syntax_error"]
		if !found || model["parametric"] != nil || strings.TrimSpace(jsonStr(model, "parse_error")) == "" {
			t.Fatalf("syntax_error should be listed with a parse_error and no interface, got %v", model)
		}
	})

	t.Run("F5-05 roles and files that are not models", func(t *testing.T) {
		if model := models["mylib/components/sample_comp"]; jsonStr(model, "role") != "component" {
			t.Fatalf("expected components/sample_comp discovered with role=component, got %v", model)
		}
		for id := range models {
			if strings.Contains(id, "_not_model") || strings.Contains(id, "_not_cad") {
				t.Fatalf("a file that is no model leaked into GET /models as %q", id)
			}
		}
	})

	t.Run("spec", func(t *testing.T) {
		model := models["mylib/specs/sample_spec"]
		if jsonStr(model, "role") != "spec" || jsonStr(model, "entrypoint") != "" {
			t.Fatalf("sample_spec should be a spec with no entrypoint, got %v", model)
		}
		for _, field := range jsonSlice(t, schema(t, "mylib/specs/sample_spec")["fields"], "sample_spec fields") {
			if _, hasDefault := jsonMap(t, field, "sample_spec field")["default"]; hasDefault {
				t.Fatalf("a spec field has no default, got %v", field)
			}
		}
	})

	// A linked spec shows only its picker, its fields hidden, and preview_<stem> adds reference parts.
	t.Run("model linking a spec, with a preview", func(t *testing.T) {
		if model := models["mylib/spec_consumer"]; model["has_preview"] != true {
			t.Fatalf("spec_consumer should be discovered with has_preview=true, got %v", model)
		}
		spec := findField(jsonSlice(t, schema(t, "mylib/spec_consumer")["fields"], "fields"), "spec")
		if spec == nil || jsonStr(spec, "component_role") != "spec" {
			t.Fatalf("spec_consumer spec field missing component_role=spec: %v", spec)
		}
		for _, item := range jsonSlice(t, spec["children"], "spec.children") {
			if child := jsonMap(t, item, "spec child"); child["hidden"] != true {
				t.Fatalf("expected linked spec child %q to default to hidden=true, got %v", jsonStr(child, "name"), child)
			}
		}
		without := w.mustPost(t, w.modelPath("mylib/spec_consumer", "/render"), map[string]any{
			"params":          map[string]any{},
			"include_preview": false,
		})
		if refs, present := without["reference_part_ids"]; present {
			t.Fatalf("include_preview=false should omit reference_part_ids, got %v", refs)
		}
		with := w.mustRender(t, "mylib/spec_consumer", nil)
		if len(jsonSlice(t, with["reference_part_ids"], "reference_part_ids")) == 0 {
			t.Fatalf("include_preview=true expected non-empty reference_part_ids, got %v", with)
		}
	})

	t.Run("F5-06 AST cache follows the file", func(t *testing.T) {
		target := filepath.Join(libDir, "stdlib_dataclass.py")
		updated := strings.Replace(string(readFile(t, target)), "height: float = field(", "extra_rib: float = 2.0\n    height: float = field(", 1)
		time.Sleep(20 * time.Millisecond)
		writeFile(t, target, updated)
		w.postJSON(t, "/reload", map[string]any{})
		if findField(jsonSlice(t, schema(t, "mylib/stdlib_dataclass")["fields"], "fields"), "extra_rib") == nil {
			t.Fatalf("AST cache did not invalidate after file edit; extra_rib missing from schema")
		}
	})
}

func TestT1_F6_03_04_SlidercadPackageStandaloneRuntime(t *testing.T) {
	t.Parallel()
	script := `
import sys
sys.path.insert(0, sys.argv[1])
from dataclasses import dataclass, fields
from slidercad import param, param_list, group, main, register_libraries, run_model

@dataclass
class Child:
    enabled: bool = param(True, description="Toggle")

@dataclass
class Root:
    child: Child = group(Child, label="Child", description="Child group")
    items: list[int] = param_list(lambda: [1, 2], unit="mm")

r = Root()
assert r.child.enabled is True
assert r.items == [1, 2]
fmap = {f.name: dict(f.metadata) for f in fields(Root)}
assert fmap["child"]["label"] == "Child"
assert fmap["child"]["description"] == "Child group"
assert fmap["items"]["unit"] == "mm"
assert callable(main) and callable(register_libraries) and callable(run_model)
`
	if out, err := exec.Command(resolvePython(t), "-c", script, repoPath("python")).CombinedOutput(); err != nil {
		t.Fatalf("standalone slidercad package test failed: %v\n%s", err, out)
	}
}

// ---------- Area D: Canonical modelID, Export Quality Presets & Worker pytest (F7) ----------

func TestT1_F7_01_CanonicalModelIDPercent2FRouting(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"sub/widget.py": fixture})
	w := startMockWorker(t, libDir)
	if models := w.modelsByID(t); models["mylib/sub/widget"] == nil {
		t.Fatalf("expected canonical modelID mylib/sub/widget in %v", models)
	}
	w.mustGet(t, w.modelPath("mylib/sub/widget", "/schema"))

	// Also verify through Go server
	srv := startMockServer(t, libDir)
	srv.mustGet(t, srv.modelPath("mylib/sub/widget", ""))
}

func TestT1_F7_02_ExportNameStemHook(t *testing.T) {
	t.Parallel()
	w := startMockWorker(t, setupTempModelLib(t, map[string]string{"sub/widget.py": fixture}))
	resp := w.mustPost(t, w.modelPath("mylib/sub/widget", "/export-name"), map[string]any{
		"params": map[string]any{"size": 10.0},
	})
	if stem := jsonStr(resp, "export_filename"); stem != "widget_10mm" {
		t.Fatalf("export_filename = %q, want widget_10mm", stem)
	}
}

// startCurvedExportWorker starts a worker on real CAD, and returns a function that exports the
// curved_export fixture with these options and reads the file.
func startCurvedExportWorker(t *testing.T) (export func(options map[string]any) []byte) {
	t.Helper()
	py := requireRealCAD(t)
	libDir := setupTempModelLib(t, map[string]string{"curved_export.py": fixture})
	w := startWorker(t, py, workerOpts{libraries: oneLibrary("mylib", libDir)})
	return func(options map[string]any) []byte {
		t.Helper()
		outPath := filepath.Join(t.TempDir(), "exported."+options["format"].(string))
		options["params"] = map[string]any{}
		options["output_path"] = outPath
		w.mustPost(t, w.modelPath("mylib/curved_export", "/export"), options)
		return readFile(t, outPath)
	}
}

func TestT1_F7_03_RealCADSTLExport(t *testing.T) {
	t.Parallel()
	export := startCurvedExportWorker(t)
	requireValidExport(t, "stl", export(map[string]any{"format": "stl", "quality": "standard"}))
}

func TestT1_F7_04_RealCADSTEPAnd3MFExport(t *testing.T) {
	t.Parallel()
	export := startCurvedExportWorker(t)
	requireValidExport(t, "step", export(map[string]any{"format": "step"}))
	requireValidExport(t, "3mf", export(map[string]any{"format": "3mf", "quality": "standard"}))
}

func TestT1_F7_05_RealCADExportQualityPresetsOrdering(t *testing.T) {
	t.Parallel()
	export := startCurvedExportWorker(t)
	triangles := func(options map[string]any) int {
		t.Helper()
		options["format"] = "stl"
		return stlTriangleCount(t, export(options))
	}
	draft := triangles(map[string]any{"quality": "draft"})
	standard := triangles(map[string]any{"quality": "standard"})
	fine := triangles(map[string]any{"quality": "fine"})
	custom := triangles(map[string]any{
		"quality":            "custom",
		"linear_deflection":  0.005,
		"angular_deflection": 0.05,
	})
	if !(draft <= standard && standard <= fine && draft < fine) {
		t.Fatalf("expected triangle ordering draft (%d) <= standard (%d) <= fine (%d) with draft < fine", draft, standard, fine)
	}
	if custom <= draft {
		t.Fatalf("custom tight deflection triangles (%d) should exceed draft (%d)", custom, draft)
	}
}
