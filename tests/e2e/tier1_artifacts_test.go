//go:build e2e

package e2e_test

import (
	"errors"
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

func TestT1_F11_04_ReferenceLibraryDiscoversCleanly(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{
		libraries:  oneLibrary("ref", referenceLibraryDir(t)),
		useMockCAD: true,
	})
	models := w.modelsByID(t)
	var parametric, components int
	for id, model := range models {
		if problem := jsonStr(model, "parse_error"); problem != "" {
			t.Errorf("model %q failed to parse: %s", id, problem)
			continue
		}
		if !strings.HasPrefix(id, "ref/") {
			t.Errorf("model id %q is not namespaced under its library", id)
		}
		if model["parametric"] == true {
			parametric++
		}
		if jsonStr(model, "role") == "component" {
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

// Checks the frontend build the server embeds: in CI the frontend job's, locally the one in
// frontend/dist (ensureFrontendDist builds it when there is none).
// builtSymbolsFont is the file name of the terminals' symbols font in frontend/dist/assets, taken from the
// stylesheet that loads it. Only the lazy terminal chunk may: in the entry CSS, it would be there for everyone.
func builtSymbolsFont(t *testing.T) string {
	t.Helper()
	ensureFrontendDist(t)
	assetsDir := repoPath("frontend", "dist", "assets")
	sheets, err := filepath.Glob(filepath.Join(assetsDir, "*.css"))
	if err != nil {
		t.Fatal(err)
	}
	fontURL := regexp.MustCompile(`url\(["']?/assets/(SymbolsNerdFontMono-Regular-[^"')]+\.woff2)["']?\)`)
	font := ""
	for _, sheet := range sheets {
		css, err := os.ReadFile(sheet)
		if err != nil {
			t.Fatal(err)
		}
		name := filepath.Base(sheet)
		if !strings.HasPrefix(name, "PtyTerminal-") {
			if strings.Contains(string(css), "SymbolsNerdFontMono") {
				t.Fatalf("%s loads the terminal symbols font, which only the PtyTerminal chunk may", name)
			}
			continue
		}
		if match := fontURL.FindStringSubmatch(string(css)); match != nil {
			font = match[1]
		}
	}
	if font == "" {
		t.Fatalf("no PtyTerminal-*.css in %s loads the symbols font from a file of its own", assetsDir)
	}
	return font
}

func TestT1_F15_04_05_FrontendBuildChunkingAndCSP(t *testing.T) {
	t.Parallel()
	ensureFrontendDist(t)

	// The daisyUI theme allowlist in styles.css is what keeps the entry CSS small. Assert the
	// allowlist itself rather than a byte ceiling: a ceiling fires on ordinary style work and says
	// nothing about why, while dropping the allowlist is the actual regression and multiplies the
	// shipped CSS by every theme daisyUI has.
	stylesRaw, err := os.ReadFile(repoPath("frontend", "src", "styles.css"))
	if err != nil {
		t.Fatal(err)
	}
	pluginBlock := regexp.MustCompile(`(?s)@plugin\s+["']daisyui["']\s*\{(.*?)\}`).FindStringSubmatch(string(stylesRaw))
	if len(pluginBlock) < 2 {
		t.Fatalf("frontend/src/styles.css has no @plugin \"daisyui\" block to read the theme allowlist from")
	}
	themesLine := regexp.MustCompile(`themes:\s*([^;]+);`).FindStringSubmatch(pluginBlock[1])
	if len(themesLine) < 2 {
		t.Fatalf("@plugin \"daisyui\" declares no themes allowlist, so every built-in theme ships:\n%s", pluginBlock[1])
	}
	if strings.Contains(themesLine[1], "all") {
		t.Fatalf("@plugin \"daisyui\" themes allowlist is %q, which ships every built-in theme", strings.TrimSpace(themesLine[1]))
	}

	assetsDir := repoPath("frontend", "dist", "assets")
	entries, err := os.ReadDir(assetsDir)
	if err != nil {
		t.Fatalf("readdir %s: %v", assetsDir, err)
	}
	var indexCSS, cadViewerCSS int64
	var jsFiles []string
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		info, err := e.Info()
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case strings.HasPrefix(e.Name(), "index-") && strings.HasSuffix(e.Name(), ".css"):
			indexCSS += info.Size()
		case strings.HasPrefix(e.Name(), "cadViewer-") && strings.HasSuffix(e.Name(), ".css"):
			cadViewerCSS += info.Size()
		case strings.HasSuffix(e.Name(), ".js"):
			jsFiles = append(jsFiles, e.Name())
		}
	}
	if indexCSS == 0 {
		t.Fatalf("no entry CSS (index-*.css) was built in %s", assetsDir)
	}
	// The viewer's CSS must stay in its own chunk so the entry bundle never pulls it in.
	if cadViewerCSS == 0 {
		t.Fatalf("expected separately chunked lazy viewer CSS (cadViewer-*.css) with size > 0, got 0")
	}
	if _, err := os.Stat(filepath.Join(assetsDir, builtSymbolsFont(t))); err != nil {
		t.Fatalf("the terminal's CSS loads a symbols font that was not built: %v", err)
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

func TestT1_F16_03_ServerServesBuiltSPAAssets(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	resp, body := srv.mustDo(t, request{method: http.MethodGet, path: "/"})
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
		aResp, _ := srv.mustDo(t, request{method: http.MethodGet, path: assetURL})
		if aResp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s status = %d, want 200", assetURL, aResp.StatusCode)
		}
	}

	fontURL := "/assets/" + builtSymbolsFont(t)
	fontResp, _ := srv.mustDo(t, request{method: http.MethodGet, path: fontURL})
	if fontResp.StatusCode != http.StatusOK {
		t.Fatalf("GET %s status = %d, want 200", fontURL, fontResp.StatusCode)
	}
	if got := fontResp.Header.Get("Content-Type"); got != "font/woff2" {
		t.Errorf("GET %s Content-Type = %q, want font/woff2", fontURL, got)
	}
	if csp := fontResp.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "font-src 'self' data:;") {
		t.Errorf("GET %s Content-Security-Policy = %q, want fonts from SliderCAD only", fontURL, csp)
	}
}

func TestT1_F17_04_ExportQualityPresetsAcceptedByServer(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"curved_export.py": fixture}))
	for _, quality := range []string{"standard", "fine"} {
		srv.mustExport(t, "mylib/curved_export", map[string]any{"format": "stl", "quality": quality})
	}
	srv.mustExport(t, "mylib/curved_export", map[string]any{
		"format": "stl", "quality": "custom", "linear_deflection": 0.01, "angular_deflection": 0.1,
	})
	header, _ := srv.mustExport(t, "mylib/curved_export", map[string]any{
		"format": "stl", "quality": "draft", "filename": "custom_draft",
	})
	if cd := header.Get("Content-Disposition"); !strings.Contains(cd, "custom_draft") {
		t.Fatalf("expected the requested filename in Content-Disposition %q", cd)
	}
}

// ---------- Area I: Cross-Platform Packaging, Licensing & CI (F18) ----------

// The app is PolyForm Noncommercial while the model standard and Python helper package stay
// permanently Apache 2.0. Nothing else enforces that split, and losing it by accident relicenses
// the standard, so these files and the SPDX headers on python/slidercad/*.py are checked by
// licence family rather than by prose, which is free to change.
func TestT1_F18_06_LicensingLayout(t *testing.T) {
	t.Parallel()
	licRaw, err := os.ReadFile(repoPath("LICENSE"))
	if err != nil {
		t.Fatalf("missing LICENSE: %v", err)
	}
	if !strings.Contains(string(licRaw), "PolyForm Noncommercial License 1.0.0") {
		t.Errorf("root LICENSE is not PolyForm Noncommercial 1.0.0")
	}
	for _, dir := range []string{"docs", "examples", "python"} {
		b, err := os.ReadFile(repoPath(dir, "LICENSE"))
		if err != nil {
			t.Errorf("missing %s/LICENSE, which keeps the model standard Apache-2.0: %v", dir, err)
			continue
		}
		if !strings.Contains(string(b), "Apache License") || !strings.Contains(string(b), "Version 2.0") {
			t.Errorf("%s/LICENSE is not Apache-2.0", dir)
		}
	}
	sdkFiles, err := filepath.Glob(repoPath("python", "slidercad", "*.py"))
	if err != nil || len(sdkFiles) == 0 {
		t.Fatalf("missing python/slidercad/*.py files: err=%v count=%d", err, len(sdkFiles))
	}
	for _, p := range sdkFiles {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Errorf("read %s: %v", p, err)
			continue
		}
		if !strings.HasPrefix(string(b), "# SPDX-License-Identifier: Apache-2.0") {
			t.Errorf("%s is missing its Apache-2.0 SPDX header", p)
		}
	}
	// The commercial-use grant is referenced from LICENSE and is not boilerplate anyone can restate.
	if b, err := os.ReadFile(repoPath("LICENSE-EXCEPTIONS.md")); err != nil || len(strings.TrimSpace(string(b))) == 0 {
		t.Errorf("missing or empty LICENSE-EXCEPTIONS.md: %v", err)
	}
	if b, err := os.ReadFile(repoPath("THIRD_PARTY_NOTICES.txt")); err != nil || len(strings.TrimSpace(string(b))) == 0 {
		t.Errorf("missing or empty THIRD_PARTY_NOTICES.txt: %v", err)
	}
}

// The slidercad-cli launcher finds what the app set up: the cli folder it writes on startup and
// the interpreter in config.json. The test runs the built launcher the way a user or an agent
// would, from another folder with a relative path, against a server sharing its home folders.
func TestT1_F18_07_CLILauncherChecksDemoLibrary(t *testing.T) {
	t.Parallel()
	py := requireRealCAD(t)

	launcher := filepath.Join(t.TempDir(), exeName("slidercad-cli"))
	build := exec.Command("go", "build", "-ldflags", "-X main.appVersion=v0.0.0-e2e", "-o", launcher, "./cmd/slidercad-cli")
	build.Dir = suiteRepoRoot
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/slidercad-cli: %v\n%s", err, out)
	}

	workDir := t.TempDir()
	demoDir := filepath.Join(workDir, "demo_library")
	copyLibrary(t, repoPath("examples", "demo_library"), demoDir)

	srv := startServer(t, serverOpts{})
	srv.configure(t, oneLibrary("demo", demoDir), py)

	run := func(args ...string) (int, string) {
		cmd := exec.Command(launcher, args...)
		cmd.Dir = workDir
		cmd.Env = append(pythonEnv(false), srv.homeEnv...)
		out, err := cmd.CombinedOutput()
		var exitErr *exec.ExitError
		if err != nil && !errors.As(err, &exitErr) {
			t.Fatalf("run slidercad-cli %v: %v", args, err)
		}
		return cmd.ProcessState.ExitCode(), string(out)
	}

	if code, out := run("--version"); code != 0 || strings.TrimSpace(out) != "slidercad-cli v0.0.0-e2e" {
		t.Fatalf("--version = %d %q", code, out)
	}

	// The app writes the cli folder as it starts; give it a moment rather than racing it. Building
	// the models would only repeat the CLI's own real-CAD test: this is about the launcher.
	var code int
	var out string
	deadline := time.Now().Add(30 * time.Second)
	for {
		code, out = run("check", "--no-build", "demo_library")
		if code != 2 || time.Now().After(deadline) {
			break
		}
		time.Sleep(250 * time.Millisecond)
	}
	if code != 0 || !strings.Contains(out, "PASS:") {
		t.Fatalf("slidercad-cli check demo_library = %d, want 0:\n%s", code, out)
	}
}
