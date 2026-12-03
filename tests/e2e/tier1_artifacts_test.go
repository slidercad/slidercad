//go:build e2e

package e2e_test

import (
	"encoding/json"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

// ---------- Area F: Reference Library & Demo Migration (F11) ----------
//
// "Reference library" means a checkout of the curated slidercad/models library, resolved by
// referenceLibraryDir. These tests assert properties of whatever that library contains rather than
// a fixed roster of model names: it grows over time, and the versions of these tests that pinned a
// roster (in a personal sandbox repo, by absolute path) only ever passed on one machine.

func TestT1_F11_01_ReferenceLibraryPresetFiles(t *testing.T) {
	libDir := referenceLibraryDir(t)
	var checked int
	err := filepath.WalkDir(libDir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" || d.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(d.Name(), "presets.json") {
			return nil
		}
		raw, readErr := os.ReadFile(p)
		if readErr != nil {
			return readErr
		}
		var doc map[string]any
		if jsonErr := json.Unmarshal(raw, &doc); jsonErr != nil {
			t.Errorf("%s is not valid JSON: %v", p, jsonErr)
			return nil
		}
		if _, ok := doc["schema_version"]; ok {
			t.Errorf("%s still carries a schema_version envelope", p)
		}
		presetsMap, ok := doc["presets"].(map[string]any)
		if !ok || len(presetsMap) == 0 {
			if _, hasDefault := doc["default"]; !hasDefault {
				t.Errorf("%s has neither a presets map nor a default section", p)
			}
		}
		for key, entry := range presetsMap {
			em, ok := entry.(map[string]any)
			if !ok {
				t.Errorf("%s preset %q is not an object", p, key)
				continue
			}
			if strings.TrimSpace(jsonStr(em, "label")) == "" {
				t.Errorf("%s preset %q has no label", p, key)
			}
		}
		checked++
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", libDir, err)
	}
	if checked == 0 {
		t.Fatalf("no presets.json found anywhere under %s", libDir)
	}
}

func TestT1_F11_02_DemoProjectPresetsV1(t *testing.T) {
	p := repoPath("examples", "demo_project", "models", "spool_cap", "presets.json")
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("read %s: %v", p, err)
	}
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("parse %s: %v", p, err)
	}
	if _, ok := doc["schema_version"]; ok {
		t.Fatalf("unexpected schema_version envelope: %v", doc["schema_version"])
	}
	presetsMap := jsonMap(t, doc["presets"], "demo.presets")
	if _, ok := presetsMap["prusa_spool_holder"]; !ok {
		t.Fatalf("demo spool_cap missing prusa_spool_holder preset: %v", presetsMap)
	}
}

func TestT1_F11_04_ReferenceLibraryDiscoversCleanly(t *testing.T) {
	libDir := referenceLibraryDir(t)
	py := resolvePython(t)
	w := startWorker(t, py, workerOpts{
		libraries:  []map[string]string{{"id": "ref", "name": "Reference", "path": libDir}},
		useMockCAD: true,
	})
	code, resp := w.getJSON(t, "/models")
	if code != http.StatusOK || !resp["ok"].(bool) {
		t.Fatalf("GET /models failed (%d): %v", code, resp)
	}
	models := jsonSlice(t, resp["models"], "models")
	if len(models) < 4 {
		t.Fatalf("expected a realistic library of at least 4 models, got %d", len(models))
	}
	var parametric, components int
	for _, item := range models {
		im := jsonMap(t, item, "model")
		id := jsonStr(im, "id")
		if pe := jsonStr(im, "parse_error"); pe != "" {
			t.Errorf("model %q failed to parse: %s", id, pe)
			continue
		}
		if !strings.HasPrefix(id, "ref/") {
			t.Errorf("model id %q is not namespaced under its library", id)
		}
		if p, _ := jsonBool(im, "parametric"); p {
			parametric++
		}
		if jsonStr(im, "role") == "component" {
			components++
		}
	}
	if parametric < 4 {
		t.Fatalf("expected at least 4 parametric models, got %d of %d", parametric, len(models))
	}
	if components == 0 {
		t.Fatalf("expected the reference library to declare at least one __role__ = component")
	}
}

// ---------- Area H: Frontend Checks, Vitest, Bundle/CSS & 3D Viewport / UX (F15, F16, F17) ----------

func TestT1_F15_01_FrontendPackageJSONHygiene(t *testing.T) {
	raw, err := os.ReadFile(repoPath("frontend", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg map[string]any
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatal(err)
	}
	deps := jsonMap(t, pkg["dependencies"], "dependencies")
	devDeps := jsonMap(t, pkg["devDependencies"], "devDependencies")

	tcv := jsonStr(deps, "three-cad-viewer")
	if tcv == "" || tcv == "latest" || tcv == "*" {
		t.Fatalf("three-cad-viewer must be pinned to a specific version range, got %q", tcv)
	}
	if _, hasTypo := deps["@tailwindcss/typography"]; hasTypo {
		t.Fatalf("@tailwindcss/typography must be removed from dependencies")
	}
	if _, hasTypo := devDeps["@tailwindcss/typography"]; hasTypo {
		t.Fatalf("@tailwindcss/typography must be removed from devDependencies")
	}
}

func TestT1_F15_02_FrontendSvelteCheck(t *testing.T) {
	requireNPM(t)
	cmd := exec.Command("npm", "--prefix", repoPath("frontend"), "run", "check")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("npm run check failed: %v\n%s", err, string(out))
	}
	// svelte-check switches between a human summary ("found 0 errors and 0 warnings") and a machine
	// line ("0 ERRORS 0 WARNINGS") depending on whether stdout is a TTY, so match case-insensitively
	// rather than pinning one of the two forms.
	text := strings.ToUpper(string(out))
	if !strings.Contains(text, "0 ERRORS") || !strings.Contains(text, "0 WARNINGS") {
		t.Fatalf("expected svelte-check to report 0 errors and 0 warnings, got:\n%s", string(out))
	}
}

func TestT1_F15_03_FrontendVitestSuite(t *testing.T) {
	requireNPM(t)
	cmd := exec.Command("npm", "--prefix", repoPath("frontend"), "test")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("npm --prefix frontend test failed: %v\n%s", err, string(out))
	}
}

func TestT1_F15_04_05_FrontendBuildCSSBudgetLazyChunkAndCSP(t *testing.T) {
	requireNPM(t)
	cmd := exec.Command("npm", "--prefix", repoPath("frontend"), "run", "build")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("npm --prefix frontend run build failed: %v\n%s", err, string(out))
	}

	// Check entry CSS (trimmed DaisyUI) < 160 KiB, separate lazy cadViewer-*.css chunk > 0, and total CSS < 264 KiB baseline
	assetsDir := repoPath("frontend", "dist", "assets")
	entries, err := os.ReadDir(assetsDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", assetsDir, err)
	}
	var totalCSS int64
	var indexCSS int64
	var cadViewerCSS int64
	var jsFiles []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		if strings.HasSuffix(e.Name(), ".css") {
			totalCSS += info.Size()
			if strings.HasPrefix(e.Name(), "index-") {
				indexCSS += info.Size()
			} else if strings.HasPrefix(e.Name(), "cadViewer-") {
				cadViewerCSS += info.Size()
			}
		} else if strings.HasSuffix(e.Name(), ".js") {
			jsFiles = append(jsFiles, e.Name())
		}
	}
	if indexCSS == 0 || indexCSS >= 160*1024 {
		t.Fatalf("entry CSS (index-*.css) size = %d bytes, want >0 and < %d (trimmed DaisyUI themes)", indexCSS, 160*1024)
	}
	if cadViewerCSS == 0 {
		t.Fatalf("expected separately chunked lazy viewer CSS (cadViewer-*.css) with size > 0, got 0")
	}
	if totalCSS == 0 || totalCSS >= 264*1024 {
		t.Fatalf("total built CSS size = %d bytes, want >0 and < %d (vs 264 KiB baseline)", totalCSS, 264*1024)
	}

	// Check theme-init.js & no inline <script> body in dist/index.html
	if _, err := os.Stat(repoPath("frontend", "dist", "theme-init.js")); err != nil {
		t.Fatalf("missing frontend/dist/theme-init.js: %v", err)
	}
	indexRaw, err := os.ReadFile(repoPath("frontend", "dist", "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	inlineScriptRe := regexp.MustCompile(`(?is)<script\b([^>]*)>(.*?)</script>`)
	for _, match := range inlineScriptRe.FindAllStringSubmatch(string(indexRaw), -1) {
		attrs, body := match[1], strings.TrimSpace(match[2])
		if body != "" || !strings.Contains(strings.ToLower(attrs), "src=") {
			t.Fatalf("CSP violation: found inline <script> in dist/index.html: %s", match[0])
		}
	}

	// Verify three-cad-viewer is split into a dedicated lazy JS chunk (separate from entry index chunk)
	if len(jsFiles) < 2 {
		t.Fatalf("expected >= 2 JS chunks (entry + lazy three-cad-viewer chunk), got %v", jsFiles)
	}
	entryMatch := regexp.MustCompile(`src="/assets/([^"]+\.js)"`).FindStringSubmatch(string(indexRaw))
	if len(entryMatch) < 2 {
		t.Fatalf("could not locate entry JS script in dist/index.html:\n%s", string(indexRaw))
	}
	entryJS := entryMatch[1]
	entryBytes, _ := os.ReadFile(filepath.Join(assetsDir, entryJS))
	if strings.Contains(string(entryBytes), "three-cad-viewer") && len(entryBytes) > 800*1024 {
		t.Fatalf("entry JS chunk %s appears to statically bundle three-cad-viewer (%d bytes)", entryJS, len(entryBytes))
	}
}

func TestT1_F16_01_02_ViewportPreservationAndOfflineHDRIBlocking(t *testing.T) {
	requireNPM(t)
	cmd := exec.Command("npm", "--prefix", repoPath("frontend"), "test", "--", "--reporter=verbose")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("frontend Vitest failed: %v\n%s", err, string(out))
	}
	text := strings.ToLower(string(out))
	if !strings.Contains(text, "viewport") && !strings.Contains(text, "cadviewer") {
		t.Fatalf("Vitest output did not run CadViewportController specs:\n%s", string(out))
	}
	if !strings.Contains(text, "polyhaven") && !strings.Contains(text, "hdri") {
		t.Fatalf("Vitest output did not verify Poly Haven / HDRI external fetch blocking:\n%s", string(out))
	}
}

func TestT1_F16_03_ServerServesBuiltSPAAssets(t *testing.T) {
	srv := startServer(t, serverOpts{})
	resp, body, err := srv.doRaw(http.MethodGet, "/", nil, nil, "")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET / = %d", resp.StatusCode)
	}
	html := string(body)
	assetRe := regexp.MustCompile(`(?:src|href)="(/assets/[^"]+|/theme-init\.js)"`)
	matches := assetRe.FindAllStringSubmatch(html, -1)
	if len(matches) == 0 {
		t.Fatalf("no /assets/ or /theme-init.js references found in GET / HTML:\n%s", html)
	}
	for _, m := range matches {
		assetURL := m[1]
		aResp, _, aErr := srv.doRaw(http.MethodGet, assetURL, nil, nil, "")
		if aErr != nil {
			t.Fatalf("GET %s failed: %v", assetURL, aErr)
		}
		if aResp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", assetURL, aResp.StatusCode)
		}
	}
}

func TestT1_F17_01_FrontendStateRacesAndDialogShowModal(t *testing.T) {
	requireNPM(t)
	cmd := exec.Command("npm", "--prefix", repoPath("frontend"), "test")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("frontend Vitest failed: %v\n%s", err, string(out))
	}

	// Verify built bundle uses native .showModal() for dialogs
	var foundShowModal bool
	_ = filepath.WalkDir(repoPath("frontend", "dist", "assets"), func(path string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() && strings.HasSuffix(d.Name(), ".js") {
			b, _ := os.ReadFile(path)
			if strings.Contains(string(b), "showModal(") {
				foundShowModal = true
			}
		}
		return nil
	})
	if !foundShowModal {
		t.Fatalf("built frontend bundle does not call native <dialog>.showModal()")
	}
}

func TestT1_F17_02_UXConfigFieldsRoundTrip(t *testing.T) {
	srv := startServer(t, serverOpts{})
	code, _ := srv.postJSON(t, "/api/config", map[string]any{
		"libraries":          []map[string]string{},
		"export_dir":         srv.exportsDir,
		"onboarding_skipped": true,
		"editor_command":     "nvim",
		"slicer_command":     "prusaslicer",
		"export_quality":     "draft",
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/config = %d", code)
	}
	_, got := srv.getJSON(t, "/api/config")
	cfg := extractConfigMap(t, got)
	if skipped, _ := jsonBool(cfg, "onboarding_skipped"); !skipped {
		t.Fatalf("onboarding_skipped not persisted: %v", cfg)
	}
	if jsonStr(cfg, "editor_command") != "nvim" || jsonStr(cfg, "slicer_command") != "prusaslicer" || jsonStr(cfg, "export_quality") != "draft" {
		t.Fatalf("UX config fields mismatch: %v", cfg)
	}
}

func TestT1_F17_03_GlobalWorkerErrorSSEPropagation(t *testing.T) {
	libDir := setupTempModelLib(t, map[string]string{
		"stdlib_dataclass.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	sse := srv.connectSSE(t)
	sse.waitForEvent(t, 5*time.Second, func(e sseEvent) bool { return e.Event == "connected" })

	_, _ = srv.postJSON(t, "/api/config", map[string]any{
		"libraries":   []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}},
		"python_path": "/nonexistent/broken-python-for-sse",
		"export_dir":  srv.exportsDir,
	})

	evt := sse.waitForEvent(t, 5*time.Second, func(e sseEvent) bool { return e.Event == "worker-error" })
	var payload map[string]any
	if err := json.Unmarshal([]byte(evt.Data), &payload); err != nil {
		t.Fatalf("invalid worker-error JSON: %v (%s)", err, evt.Data)
	}
	if strings.TrimSpace(jsonStr(payload, "error")) == "" {
		t.Fatalf("worker-error SSE missing readable error message: %v", payload)
	}
}

func TestT1_F17_04_ExportQualityPresetsAcceptedByServer(t *testing.T) {
	libDir := setupTempModelLib(t, map[string]string{
		"curved_export.py": "",
	})
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, []map[string]string{{"id": "mylib", "name": "MyLib", "path": libDir}}, "")

	route := encodeModelRoute("", "/api/models/", "mylib/curved_export", "/export")
	for _, tc := range []map[string]any{
		{"params": map[string]any{}, "format": "stl", "quality": "draft", "filename": "custom_draft"},
		{"params": map[string]any{}, "format": "stl", "quality": "standard"},
		{"params": map[string]any{}, "format": "stl", "quality": "fine"},
		{"params": map[string]any{}, "format": "stl", "quality": "custom", "linear_deflection": 0.01, "angular_deflection": 0.1},
	} {
		b, _ := json.Marshal(tc)
		resp, raw, err := srv.doRaw(http.MethodPost, route, b, nil, "")
		if err != nil {
			t.Fatal(err)
		}
		if resp.StatusCode != http.StatusOK || len(raw) == 0 {
			t.Fatalf("export %v failed (%d): %s", tc["quality"], resp.StatusCode, string(raw))
		}
		if fn, ok := tc["filename"].(string); ok {
			cd := resp.Header.Get("Content-Disposition")
			if !strings.Contains(cd, fn) {
				t.Fatalf("expected custom filename %q in Content-Disposition %q", fn, cd)
			}
		}
	}
}

// ---------- Area I: Cross-Platform Packaging, Licensing & CI (F18) ----------

func TestT1_F18_01_DeadBuildFilesRemoved(t *testing.T) {
	deadPaths := []string{
		"build/android",
		"build/ios",
		"build/windows/msix",
		"build/linux/appimage/build.sh",
		"build/linux/desktop",
	}
	for _, rel := range deadPaths {
		if _, err := os.Stat(repoPath(rel)); err == nil {
			t.Fatalf("dead packaging artifact still exists: %s", rel)
		}
	}
}

func TestT1_F18_02_BuildConfigYmlRealMetadata(t *testing.T) {
	raw, err := os.ReadFile(repoPath("build", "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	for _, bad := range []string{"My Company", "My Product", "com.mycompany.myproduct", `"0.0.1"`, "Code CAD Studio", "code-cad-studio", "com.ltcovalt.codecadstudio"} {
		if strings.Contains(text, bad) {
			t.Fatalf("build/config.yml still contains placeholder or legacy metadata %q", bad)
		}
	}
	if !strings.Contains(text, "SliderCAD") {
		t.Fatalf("build/config.yml missing 'SliderCAD' productName")
	}
	if !strings.Contains(text, "com.slidercad.app") {
		t.Fatalf("build/config.yml missing 'com.slidercad.app' productIdentifier")
	}
}

func TestT1_F18_03_WindowsManifestAndNSISAlignment(t *testing.T) {
	manifestRaw, err := os.ReadFile(repoPath("build", "windows", "wails.exe.manifest"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(manifestRaw), `version="0.1.0.0"`) {
		t.Fatalf("wails.exe.manifest missing 4-part version=\"0.1.0.0\":\n%s", string(manifestRaw))
	}

	nsiRaw, err := os.ReadFile(repoPath("build", "windows", "nsis", "project.nsi"))
	if err != nil {
		t.Fatal(err)
	}
	winTaskRaw, err := os.ReadFile(repoPath("build", "windows", "Taskfile.yml"))
	if err != nil {
		t.Fatal(err)
	}
	nsiText := string(nsiRaw)
	taskText := string(winTaskRaw)
	if !strings.Contains(nsiText, "OutFile") {
		t.Fatalf("project.nsi missing OutFile")
	}
	// Verify sign:installer path matches project.nsi output location (bin/ or installer pattern)
	if strings.Contains(taskText, `build/windows/nsis/{{.APP_NAME}}-installer.exe`) && strings.Contains(nsiText, `..\..\..\bin\`) {
		t.Fatalf("build/windows/Taskfile.yml sign:installer path does not match project.nsi OutFile")
	}
}

func TestT1_F18_04_MacOSIconConfig(t *testing.T) {
	plistRaw, err := os.ReadFile(repoPath("build", "darwin", "Info.plist"))
	if err != nil {
		t.Fatal(err)
	}
	cfgRaw, err := os.ReadFile(repoPath("build", "config.yml"))
	if err != nil {
		t.Fatal(err)
	}
	// If Assets.car exists in build/darwin, cfBundleIconName / CFBundleIconFile must match or stock Assets.car must be replaced/removed
	plist := string(plistRaw)
	cfg := string(cfgRaw)
	if !strings.Contains(plist, "CFBundleIconFile") && !strings.Contains(cfg, "cfBundleIconName") {
		t.Fatalf("macOS icon configuration missing in Info.plist and build/config.yml")
	}
	if _, err := os.Stat(repoPath("build", "darwin", "Assets.car")); err == nil {
		// If Assets.car is kept, verify it is not the untouched Wails stock 1631800-byte file OR Info.plist explicitly configures custom icon cleanly
		info, _ := os.Stat(repoPath("build", "darwin", "Assets.car"))
		if info != nil && info.Size() == 1631800 && !strings.Contains(plist, "icons.icns") {
			t.Fatalf("stock Wails Assets.car (1631800 bytes) still present without custom icon override fix")
		}
	}
}

func TestT1_F18_05_NfpmLicenseMetadata(t *testing.T) {
	raw, err := os.ReadFile(repoPath("build", "linux", "nfpm", "nfpm.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	// The packaged binary carries both licences: the app is PolyForm Noncommercial, while the model
	// standard it embeds (params.py, the demo project, the skill) stays Apache 2.0.
	for _, want := range []string{"PolyForm-Noncommercial-1.0.0", "Apache-2.0"} {
		if !strings.Contains(text, want) {
			t.Fatalf("nfpm.yaml license field does not mention %q:\n%s", want, text)
		}
	}
}

func TestT1_F18_06_LicensingLayoutAndReleaseDocs(t *testing.T) {
	licRaw, err := os.ReadFile(repoPath("LICENSE"))
	if err != nil {
		t.Fatalf("missing LICENSE: %v", err)
	}
	if !strings.Contains(string(licRaw), "PolyForm Noncommercial License 1.0.0") {
		t.Fatalf("root LICENSE is not PolyForm Noncommercial 1.0.0")
	}
	// The model standard must stay separately and permanently Apache 2.0, so that building a
	// compatible tool never needs permission. These two files are that guarantee.
	for _, dir := range []string{"docs", "examples"} {
		b, err := os.ReadFile(repoPath(dir, "LICENSE"))
		if err != nil {
			t.Fatalf("missing %s/LICENSE: %v", dir, err)
		}
		if !strings.Contains(string(b), "Apache License") || !strings.Contains(string(b), "Version 2.0") {
			t.Fatalf("%s/LICENSE is not Apache-2.0", dir)
		}
	}
	// params.py ships to user libraries and must carry its own SPDX header, since it travels away
	// from any LICENSE file.
	for _, p := range []string{
		repoPath("worker", "params.py"),
		repoPath("examples", "demo_project", "utils", "params.py"),
	} {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.HasPrefix(string(b), "# SPDX-License-Identifier: Apache-2.0") {
			t.Fatalf("%s is missing its Apache-2.0 SPDX header", p)
		}
	}

	for _, parts := range [][]string{
		{"THIRD_PARTY_NOTICES.txt"},
		{"docs", "SECURITY.md"},
		{"LICENSE-EXCEPTIONS.md"},
	} {
		b, err := os.ReadFile(repoPath(parts...))
		if err != nil || len(strings.TrimSpace(string(b))) == 0 {
			t.Fatalf("missing or empty %s: %v", strings.Join(parts, "/"), err)
		}
	}
}

func TestT1_F18_07_CIWorkflowAndDockerfile(t *testing.T) {
	ciRaw, err := os.ReadFile(repoPath(".github", "workflows", "ci.yml"))
	if err != nil {
		t.Fatalf("missing .github/workflows/ci.yml: %v", err)
	}
	ci := string(ciRaw)
	for _, needle := range []string{"ubuntu-24.04", "windows-latest", "pytest", "go test", "npm"} {
		if !strings.Contains(ci, needle) {
			t.Fatalf(".github/workflows/ci.yml missing %q", needle)
		}
	}
	// Assert a macOS runner exists without pinning its label: this test has already broken twice
	// chasing macos-14 -> macos-15 -> macos-latest, and the label is not what it is checking.
	if !strings.Contains(ci, "macos-") {
		t.Fatalf(".github/workflows/ci.yml has no macOS runner")
	}

	dfRaw, err := os.ReadFile(repoPath("build", "docker", "Dockerfile.server"))
	if err != nil {
		t.Fatalf("missing Dockerfile.server: %v", err)
	}
	df := string(dfRaw)
	if !strings.Contains(df, "WAILS_SERVER_HOST") {
		t.Fatalf("Dockerfile.server missing WAILS_SERVER_HOST")
	}
	if strings.Contains(df, "distroless/static") && !strings.Contains(strings.ToLower(df), "python") {
		t.Fatalf("Dockerfile.server uses distroless/static with zero Python/CAD runtime")
	}
}
