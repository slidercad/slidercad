//go:build e2e

package e2e_test

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func copyLibraryTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".venv", "venv", "__pycache__", "exports":
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyLibraryTree(%s -> %s): %v", src, dst, err)
	}
}

func assertValidSTLBytes(t *testing.T, data []byte) {
	t.Helper()
	tris := decodeSTLTriangleCount(t, data)
	if tris <= 0 {
		t.Fatalf("STL has 0 triangles")
	}
}

func assertValidSTEPBytes(t *testing.T, data []byte) {
	t.Helper()
	text := strings.TrimSpace(string(data))
	if !strings.HasPrefix(text, "ISO-10303-21;") || !strings.Contains(text, "END-ISO-10303-21;") {
		t.Fatalf("invalid STEP payload (len=%d)", len(data))
	}
}

func assertValid3MFBytes(t *testing.T, data []byte) {
	t.Helper()
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatalf("invalid 3MF ZIP: %v", err)
	}
	for _, f := range zr.File {
		if f.Name == "3D/3dmodel.model" {
			return
		}
	}
	t.Fatalf("3MF missing 3D/3dmodel.model")
}

// T4-01: Real-World examples/demo_project End-to-End Maker Workflow
func TestT4_01_DemoProjectMakerWorkflow(t *testing.T) {
	demoDir := filepath.Join(t.TempDir(), "demo_project")
	copyDir(t, repoPath("examples", "demo_project"), demoDir)

	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "demo", "name": "Demo", "path": demoDir}}, "")

	// (a) Always-runnable discovery, schema, presets v1 & persistence checks
	_, list := srv.getJSON(t, "/api/models")
	models := jsonSlice(t, list["models"], "models")
	var binInfo map[string]any
	for _, item := range models {
		im := jsonMap(t, item, "m")
		if jsonStr(im, "id") == "demo/gridfinity_bin" {
			binInfo = im
			break
		}
	}
	if binParametric, _ := jsonBool(binInfo, "parametric"); binInfo == nil || !binParametric {
		t.Fatalf("demo/gridfinity_bin not discovered as kind=parametric: %v", models)
	}

	_, detail := srv.getJSON(t, encodeModelRoute("", "/api/models/", "demo/gridfinity_bin", ""))
	if ok, _ := jsonBool(detail, "ok"); !ok {
		t.Fatalf("GET demo/gridfinity_bin failed: %v", detail)
	}
	fields := jsonSlice(t, detail["fields"], "fields")
	for _, grpName := range []string{
		"core", "base", "stacking_lip", "label", "scoop", "dividers", "overhang",
	} {
		if findField(fields, grpName) == nil {
			t.Fatalf("gridfinity_bin schema missing group %q: %v", grpName, fields)
		}
	}

	presets := jsonSlice(t, detail["presets"], "presets")
	var shippedPreset map[string]any
	for _, p := range presets {
		pm := jsonMap(t, p, "preset")
		if jsonStr(pm, "key") == "1x1x4u_scoop_label_1u" {
			shippedPreset = pm
			break
		}
	}
	if shippedPreset == nil {
		t.Fatalf("gridfinity_bin missing 1x1x4u_scoop_label_1u preset: %v", presets)
	}

	// Widen the bin to 4 units, save it as a new project preset, and mark it verified
	defaults := jsonMap(t, detail["defaults"], "defaults")
	core := jsonMap(t, defaults["core"], "defaults.core")
	core["grid_x"] = 4

	pCode, pResp := srv.postJSON(t, encodeModelRoute("", "/api/models/", "demo/gridfinity_bin", "/presets"), map[string]any{
		"label":        "Wide Bin",
		"description":  "Four units across",
		"scope":        "project",
		"params":       defaults,
		"verification": map[string]any{"status": "verified", "note": "Printed cleanly"},
	})
	if pCode != http.StatusOK || !pResp["ok"].(bool) {
		t.Fatalf("save Wide Bin preset failed (%d): %v", pCode, pResp)
	}

	presetsRaw, err := os.ReadFile(filepath.Join(demoDir, "gridfinity_bin", "presets.json"))
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	if err := json.Unmarshal(presetsRaw, &disk); err != nil {
		t.Fatal(err)
	}

	// (b) Real-CAD geometry render + STL/STEP/3MF browser download export
	t.Run("RealCAD", func(t *testing.T) {
		py := requireRealCAD(t)
		realSrv := startServer(t, serverOpts{})
		realSrv.configure(t, []map[string]string{{"id": "demo", "name": "Demo", "path": demoDir}}, py)

		for _, tc := range []struct {
			name   string
			params map[string]any
		}{
			{"base", map[string]any{}},
			{"1x1x4u_scoop_label_1u", jsonMap(t, shippedPreset["params"], "shipped.params")},
		} {
			rCode, rResp := realSrv.postJSON(t, encodeModelRoute("", "/api/models/", "demo/gridfinity_bin", "/render"), map[string]any{"params": tc.params})
			if rCode != http.StatusOK || !rResp["ok"].(bool) {
				t.Fatalf("real CAD render gridfinity_bin (%s) failed (%d): %v", tc.name, rCode, rResp)
			}
			shapes := jsonMap(t, rResp["shapes"], "shapes")
			if parts := jsonSlice(t, shapes["parts"], "parts"); len(parts) == 0 {
				t.Fatalf("gridfinity_bin (%s) returned 0 parts", tc.name)
			}
		}

		expRoute := encodeModelRoute("", "/api/models/", "demo/gridfinity_bin", "/export")
		for _, exp := range []struct {
			format  string
			quality string
			check   func(*testing.T, []byte)
		}{
			{"stl", "fine", assertValidSTLBytes},
			{"step", "standard", assertValidSTEPBytes},
			{"3mf", "standard", assertValid3MFBytes},
		} {
			b, _ := json.Marshal(map[string]any{"params": map[string]any{}, "format": exp.format, "quality": exp.quality})
			resp, raw, err := realSrv.doRaw(http.MethodPost, expRoute, b, nil, "")
			if err != nil || resp.StatusCode != http.StatusOK {
				t.Fatalf("demo/gridfinity_bin %s export failed (%v, %v): %s", exp.format, err, resp, string(raw))
			}
			exp.check(t, raw)
		}
	})
}

// T4-02: Reference-library workflow — discovery, export naming, then real geometry and exports.
// Asserts properties of whatever the reference library contains, never a fixed roster: see the
// Area F11 comment in tier1_artifacts_test.go.
func TestT4_02_ReferenceLibraryWorkflow(t *testing.T) {
	libCopy := filepath.Join(t.TempDir(), "reference-library")
	copyLibraryTree(t, referenceLibraryDir(t), libCopy)

	py := resolvePython(t)
	libs := []map[string]string{{"id": "ref", "name": "Reference", "path": libCopy}}
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, libs, py)

	// (a) Always-runnable: every model parses, enough are parametric, details load.
	_, list := srv.getJSON(t, "/api/models")
	models := jsonSlice(t, list["models"], "models")
	if len(models) < 4 {
		t.Fatalf("expected a realistic library of at least 4 models, got %d", len(models))
	}
	var standalone []string
	for _, item := range models {
		im := jsonMap(t, item, "m")
		id := jsonStr(im, "id")
		if pe := jsonStr(im, "parse_error"); pe != "" {
			t.Fatalf("model %q failed to parse (%q)", id, pe)
		}
		parametric, _ := jsonBool(im, "parametric")
		if !parametric {
			continue
		}
		dCode, detail := srv.getJSON(t, encodeModelRoute("", "/api/models/", id, ""))
		if dCode != http.StatusOK || !detail["ok"].(bool) {
			t.Fatalf("GET %s failed (%d): %v", id, dCode, detail)
		}
		// Components are parts of other models and specs have no geometry: only models stand alone.
		if jsonStr(im, "role") == "model" {
			standalone = append(standalone, id)
		}
	}
	if len(standalone) < 4 {
		t.Fatalf("expected at least 4 standalone parametric models, got %d", len(standalone))
	}

	// Export-name returns lowercase snake_case stems via worker IPC.
	w := startWorker(t, py, workerOpts{libraries: libs, useMockCAD: true})
	snakeRe := regexp.MustCompile(`^[a-z0-9_]+$`)
	for _, id := range standalone {
		eCode, eResp := w.postJSON(t, encodeModelRoute("", "/models/", id, "/export-name"), map[string]any{"params": map[string]any{}})
		if eCode != http.StatusOK || !eResp["ok"].(bool) {
			t.Fatalf("export-name %s failed (%d): %v", id, eCode, eResp)
		}
		stem := jsonStr(eResp, "export_filename")
		if stem == "" || !snakeRe.MatchString(strings.ReplaceAll(stem, ".", "_")) {
			t.Fatalf("model %s export_filename stem %q is not lowercase snake_case", id, stem)
		}
	}

	// (b) Real-CAD geometry renders and STL/STEP exports, across several real models.
	t.Run("RealCAD", func(t *testing.T) {
		realPy := requireRealCAD(t)
		realSrv := startServer(t, serverOpts{})
		realSrv.configure(t, libs, realPy)

		targets := standalone
		if len(targets) > 4 {
			targets = targets[:4]
		}
		for _, modelID := range targets {
			// Render at the model's own defaults, then at its first project preset if it has one.
			paramSets := []map[string]any{{}}
			_, detail := realSrv.getJSON(t, encodeModelRoute("", "/api/models/", modelID, ""))
			for _, p := range jsonSlice(t, detail["presets"], "presets") {
				pm := jsonMap(t, p, "preset")
				if jsonStr(pm, "source") != "project" {
					continue
				}
				if params, ok := pm["params"].(map[string]any); ok && len(params) > 0 {
					paramSets = append(paramSets, params)
				}
				break
			}

			for _, params := range paramSets {
				rCode, rResp := realSrv.postJSON(t, encodeModelRoute("", "/api/models/", modelID, "/render"), map[string]any{"params": params})
				if rCode != http.StatusOK || !rResp["ok"].(bool) {
					t.Fatalf("real CAD render %s failed (%d): %v", modelID, rCode, rResp)
				}
				shapes := jsonMap(t, rResp["shapes"], "shapes")
				if len(jsonSlice(t, shapes["parts"], "parts")) == 0 {
					t.Fatalf("%s returned 0 parts", modelID)
				}

				for _, fmtName := range []string{"stl", "step"} {
					b, _ := json.Marshal(map[string]any{"params": params, "format": fmtName, "quality": "standard"})
					resp, raw, err := realSrv.doRaw(http.MethodPost, encodeModelRoute("", "/api/models/", modelID, "/export"), b, nil, "")
					if err != nil || resp.StatusCode != http.StatusOK {
						t.Fatalf("%s %s export failed (%v, %v): %s", modelID, fmtName, err, resp, string(raw))
					}
					if fmtName == "stl" {
						assertValidSTLBytes(t, raw)
					} else {
						assertValidSTEPBytes(t, raw)
					}
				}
			}
		}
	})
}

// T4-03: both binaries build and the headless one serves. The frontend check, Vitest, go test and
// pytest that used to run here are what CI runs on every push; re-running them inside a Go test
// only made the suite slow to finish and vague about what broke.
func TestT4_03_BothBinariesBuildAndServerServes(t *testing.T) {
	tmpBin := t.TempDir()

	// The desktop build is the one that can break on a Wails-only import leaking into
	// internal/server, and the server build is the one that can break on the reverse.
	for _, tc := range []struct {
		name string
		args []string
	}{
		{"desktop", []string{"build", "-o", filepath.Join(tmpBin, exeName("slidercad")), "."}},
		{"server", []string{"build", "-tags", "server", "-o", filepath.Join(tmpBin, exeName("slidercad-server")), "."}},
	} {
		cmd := exec.Command("go", tc.args...)
		cmd.Dir = suiteRepoRoot
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("go %v (%s) failed: %v\n%s", tc.args, tc.name, err, string(out))
		}
	}

	srv := startServer(t, serverOpts{})
	rootResp, _, err := srv.doRaw(http.MethodGet, "/", nil, nil, "")
	if err != nil || rootResp.StatusCode != http.StatusOK {
		t.Fatalf("server GET / failed: %v %v", err, rootResp)
	}
	_, cfg := srv.getJSON(t, "/api/config")
	if hd, ok := jsonBool(cfg, "has_desktop"); !ok || hd {
		t.Fatalf("server has_desktop = %v, want false", cfg["has_desktop"])
	}
	srv.stop()
}
