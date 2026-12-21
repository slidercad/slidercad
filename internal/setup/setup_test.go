package setup

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
)

func setTestHomeEnv(t *testing.T, home string) {
	t.Helper()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, ".local", "share"))
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
}

func findTestPython(t *testing.T) string {
	t.Helper()
	candidates := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		candidates = []string{"python", "python3"}
	}
	for _, name := range candidates {
		p, err := exec.LookPath(name)
		if err != nil || p == "" || isWindowsStoreStub(p) {
			continue
		}
		cmd := exec.Command(p, "--version")
		configureCmd(cmd)
		if err := cmd.Run(); err == nil {
			return p
		}
	}
	t.Skip("python interpreter not available")
	return ""
}

func TestInspectProjectDirAndDefaults(t *testing.T) {
	home := t.TempDir()
	setTestHomeEnv(t, home)

	// Fresh home with Documents folder -> suggests ~/Documents/slidercad/slidercad-models as default download dir
	docsDir := filepath.Join(home, "Documents")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatalf("mkdir Documents: %v", err)
	}

	def := Defaults()
	wantDownload := filepath.Join(docsDir, "slidercad", "slidercad-models")
	if def.DefaultDownloadDir != wantDownload {
		t.Fatalf("DefaultDownloadDir = %q, want %q", def.DefaultDownloadDir, wantDownload)
	}
	if def.StudioVenvDir == "" {
		t.Fatalf("expected non-empty StudioVenvDir")
	}
	if len(def.DetectedProjects) != 0 {
		t.Fatalf("expected 0 detected projects, got %d", len(def.DetectedProjects))
	}

	// Create an existing ~/slidercad-models with flat + nested models, a utils/ helper (counted like
	// any other folder), a root tests/ suite (skipped, as discovery does), requirements.txt, and .venv
	existing := filepath.Join(home, "slidercad-models")
	if err := os.MkdirAll(filepath.Join(existing, "models", "widget"), 0o755); err != nil {
		t.Fatalf("mkdir models/widget: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existing, "models", "widget", "widget.py"), []byte("# model\n"), 0o644); err != nil {
		t.Fatalf("write widget.py: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(existing, "models", "gridfinity", "bin"), 0o755); err != nil {
		t.Fatalf("mkdir models/gridfinity/bin: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existing, "models", "gridfinity", "bin", "bin.py"), []byte("# nested model\n"), 0o644); err != nil {
		t.Fatalf("write bin.py: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existing, "root_model.py"), []byte("# root model\n"), 0o644); err != nil {
		t.Fatalf("write root_model.py: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(existing, "utils"), 0o755); err != nil {
		t.Fatalf("mkdir utils: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existing, "utils", "params.py"), []byte("# helper\n"), 0o644); err != nil {
		t.Fatalf("write params.py: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(existing, "tests"), 0o755); err != nil {
		t.Fatalf("mkdir tests: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existing, "tests", "check_models.py"), []byte("# test suite\n"), 0o644); err != nil {
		t.Fatalf("write check_models.py: %v", err)
	}
	if err := os.WriteFile(filepath.Join(existing, "requirements.txt"), []byte("build123d\n"), 0o644); err != nil {
		t.Fatalf("write requirements.txt: %v", err)
	}
	venvPy := VenvPythonPath(filepath.Join(existing, ".venv"))
	if err := os.MkdirAll(filepath.Dir(venvPy), 0o755); err != nil {
		t.Fatalf("mkdir venv bin: %v", err)
	}
	if err := os.WriteFile(venvPy, []byte(""), 0o755); err != nil {
		t.Fatalf("write venv python: %v", err)
	}

	info := InspectProjectDir(existing)
	if !info.Exists || !info.IsDir || info.IsEmpty {
		t.Fatalf("unexpected info existence flags: %+v", info)
	}
	if !info.HasModels || info.ModelCount != 4 {
		t.Fatalf("expected 4 models (flat + nested + root + utils, excluding tests), got %+v", info)
	}
	if !info.HasVenv || info.VenvPython != venvPy {
		t.Fatalf("expected venv python %q, got %+v", venvPy, info)
	}
	if !info.HasRequirements {
		t.Fatalf("expected HasRequirements=true")
	}
	if info.HasAgentsMD {
		t.Fatalf("expected HasAgentsMD=false, got %+v", info)
	}

	// Defaults should now detect ~/slidercad-models with canonical resolved path
	wantExisting := existing
	if resolved, err := filepath.EvalSymlinks(existing); err == nil && resolved != "" {
		wantExisting = resolved
	}
	def2 := Defaults()
	if len(def2.DetectedProjects) != 1 || def2.DetectedProjects[0].Path != wantExisting || def2.DetectedProjects[0].ModelCount != 4 {
		t.Fatalf("expected detected project %q with 4 models, got %+v", wantExisting, def2.DetectedProjects)
	}
	if def2.DetectedProjects[0].HasAgentsMD {
		t.Fatalf("expected detected project without AGENTS.md, got %+v", def2.DetectedProjects[0])
	}

	if err := os.WriteFile(filepath.Join(existing, "AGENTS.md"), []byte("# agents\n"), 0o644); err != nil {
		t.Fatalf("write AGENTS.md: %v", err)
	}
	if got := InspectProjectDir(existing); !got.HasAgentsMD {
		t.Fatalf("expected HasAgentsMD=true, got %+v", got)
	}
	if def3 := Defaults(); len(def3.DetectedProjects) != 1 || !def3.DetectedProjects[0].HasAgentsMD {
		t.Fatalf("expected detected project with AGENTS.md, got %+v", def3.DetectedProjects)
	}
}

func TestInspectProjectDirContextFilesMustBeRegularFiles(t *testing.T) {
	dir := t.TempDir()
	// A directory named AGENTS.md does not count as a context file.
	if err := os.MkdirAll(filepath.Join(dir, "AGENTS.md"), 0o755); err != nil {
		t.Fatalf("mkdir AGENTS.md: %v", err)
	}
	if info := InspectProjectDir(dir); info.HasAgentsMD {
		t.Fatalf("expected no context files detected, got %+v", info)
	}
}

func TestDefaultWorkspaceDirAndDefaultsDetection(t *testing.T) {
	home := t.TempDir()
	setTestHomeEnv(t, home)

	// Without Documents folder -> falls back to <home>/slidercad
	wantFallbackBase := filepath.Join(home, "slidercad")
	if got := config.DefaultWorkspaceDir(); got != wantFallbackBase {
		t.Fatalf("config.DefaultWorkspaceDir() without Documents = %q, want %q", got, wantFallbackBase)
	}
	defNoDocs := Defaults()
	if defNoDocs.DefaultDownloadDir != filepath.Join(wantFallbackBase, "slidercad-models") {
		t.Fatalf("DefaultDownloadDir without Documents = %q, want %q", defNoDocs.DefaultDownloadDir, filepath.Join(wantFallbackBase, "slidercad-models"))
	}
	if defNoDocs.DefaultMyModelsDir != filepath.Join(wantFallbackBase, "my-models") {
		t.Fatalf("DefaultMyModelsDir without Documents = %q, want %q", defNoDocs.DefaultMyModelsDir, filepath.Join(wantFallbackBase, "my-models"))
	}

	// With Documents folder -> <home>/Documents/slidercad
	docsDir := filepath.Join(home, "Documents")
	if err := os.MkdirAll(docsDir, 0o755); err != nil {
		t.Fatalf("mkdir Documents: %v", err)
	}
	wantDocsBase := filepath.Join(docsDir, "slidercad")
	if got := config.DefaultWorkspaceDir(); got != wantDocsBase {
		t.Fatalf("config.DefaultWorkspaceDir() with Documents = %q, want %q", got, wantDocsBase)
	}
	defDocs := Defaults()
	if defDocs.DefaultDownloadDir != filepath.Join(wantDocsBase, "slidercad-models") {
		t.Fatalf("DefaultDownloadDir = %q, want %q", defDocs.DefaultDownloadDir, filepath.Join(wantDocsBase, "slidercad-models"))
	}

	// Populate ~/Documents/slidercad/slidercad-models (non-empty) -> fallback to slidercad-models-2
	managedStarter := filepath.Join(wantDocsBase, "slidercad-models")
	if err := os.MkdirAll(filepath.Join(managedStarter, "models", "box"), 0o755); err != nil {
		t.Fatalf("mkdir managed models: %v", err)
	}
	if err := os.WriteFile(filepath.Join(managedStarter, "models", "box", "box.py"), []byte("# box\n"), 0o644); err != nil {
		t.Fatalf("write box.py: %v", err)
	}
	// Add a second managed subdir (demo) inside DefaultWorkspaceDir
	managedDemo := filepath.Join(wantDocsBase, "demo")
	if err := os.MkdirAll(filepath.Join(managedDemo, "models", "spool"), 0o755); err != nil {
		t.Fatalf("mkdir managed demo: %v", err)
	}
	if err := os.WriteFile(filepath.Join(managedDemo, "models", "spool", "spool.py"), []byte("# spool\n"), 0o644); err != nil {
		t.Fatalf("write spool.py: %v", err)
	}

	// Create ~/Repos/slidercad-models (capital R) — Defaults() checks both repos/slidercad-models and Repos/slidercad-models;
	// on Windows case-insensitive dedup + EvalSymlinks must keep only one entry with exact on-disk casing.
	reposCheckout := filepath.Join(home, "Repos", "slidercad-models")
	if err := os.MkdirAll(filepath.Join(reposCheckout, "models", "bracket"), 0o755); err != nil {
		t.Fatalf("mkdir Repos/slidercad-models: %v", err)
	}
	if err := os.WriteFile(filepath.Join(reposCheckout, "models", "bracket", "bracket.py"), []byte("# bracket\n"), 0o644); err != nil {
		t.Fatalf("write bracket.py: %v", err)
	}

	defPopulated := Defaults()
	wantStarterFallback := filepath.Join(wantDocsBase, "slidercad-models-2")
	if defPopulated.DefaultDownloadDir != wantStarterFallback {
		t.Fatalf("DefaultDownloadDir when models non-empty = %q, want %q", defPopulated.DefaultDownloadDir, wantStarterFallback)
	}

	resolveOrSelf := func(p string) string {
		if r, err := filepath.EvalSymlinks(p); err == nil && r != "" {
			return r
		}
		return p
	}
	wantPaths := map[string]bool{
		resolveOrSelf(managedStarter): true,
		resolveOrSelf(managedDemo):    true,
		resolveOrSelf(reposCheckout):  true,
	}
	if len(defPopulated.DetectedProjects) != len(wantPaths) {
		t.Fatalf("expected %d unique detected projects, got %d: %+v", len(wantPaths), len(defPopulated.DetectedProjects), defPopulated.DetectedProjects)
	}
	for _, dp := range defPopulated.DetectedProjects {
		if !wantPaths[dp.Path] {
			t.Fatalf("unexpected or non-canonical detected project path %q (want one of %v)", dp.Path, wantPaths)
		}
	}
}

func TestCandidateRanking(t *testing.T) {
	candidates := []PythonCandidate{
		{Path: "/usr/bin/python3", Source: "path", Version: "3.14.0", VersionOK: true, HasBuild123d: false},
		{Path: "/global/python3", Source: "path", Version: "3.14.0", VersionOK: true, HasBuild123d: true, HasOCPTessellate: false},
		{Path: "/proj/.venv/bin/python", Source: "library_venv", SourceDetail: "proj", Version: "3.14.0", VersionOK: true, HasBuild123d: true, HasOCPTessellate: true},
		{Path: "/studio/venv/bin/python", Source: "studio_venv", Version: "3.14.0", VersionOK: true, HasBuild123d: true, HasOCPTessellate: true},
		{Path: "/old/python3.9", Source: "system", Version: "3.9.18", VersionOK: false, HasBuild123d: true},
	}

	rankCandidates(candidates)
	rec := pickRecommended(candidates)
	if rec == nil || rec.Path != "/studio/venv/bin/python" {
		t.Fatalf("expected studio_venv with build123d+ocp_tessellate first, got %+v", rec)
	}

	// Prefer managed target minor 3.14 over older/untargeted minors
	noB3D := []PythonCandidate{
		{Path: "/old/python3.9", Source: "path", Version: "3.9.18", VersionOK: false},
		{Path: "/usr/bin/python3.15", Source: "path", Version: "3.15.2", VersionOK: true},
		{Path: "/usr/bin/python3.12", Source: "path", Version: "3.12.4", VersionOK: true},
		{Path: "/usr/bin/python3.14", Source: "path", Version: "3.14.1", VersionOK: true},
	}
	rankCandidates(noB3D)
	rec2 := pickRecommended(noB3D)
	if rec2 == nil || rec2.Path != "/usr/bin/python3.14" {
		t.Fatalf("expected python 3.14.1, got %+v", rec2)
	}
}

func TestBuild123dVersionFloor(t *testing.T) {
	cases := []struct {
		version string
		want    bool
	}{
		{"0.11.1", false},
		{"0.11.9", false},
		{"0.12", true},
		{"0.12.0", true},
		{"0.12.0rc1", true},
		{"0.13.0.dev0", true},
		{"1.0.0", true},
	}
	for _, tc := range cases {
		if got := isBuild123dVersionOK(tc.version); got != tc.want {
			t.Errorf("isBuild123dVersionOK(%q) = %v, want %v", tc.version, got, tc.want)
		}
		cand := PythonCandidate{
			Version:          "3.14.0",
			VersionOK:        true,
			HasBuild123d:     true,
			Build123dVersion: tc.version,
			HasOCPTessellate: true,
		}
		if cand.Build123dSupported() != tc.want || cand.CanRender() != tc.want {
			t.Errorf("candidate %q: Build123dSupported=%v CanRender=%v, want %v",
				tc.version, cand.Build123dSupported(), cand.CanRender(), tc.want)
		}
	}

	unversioned := PythonCandidate{
		Version:          "3.14.0",
		VersionOK:        true,
		HasBuild123d:     true,
		Build123dVersion: "",
		HasOCPTessellate: true,
	}
	if !unversioned.Build123dSupported() || !unversioned.CanRender() {
		t.Fatalf("expected unversioned editable/stub build123d install to be supported")
	}

	candidates := []PythonCandidate{
		{Path: "/old/python", Source: "studio_venv", Version: "3.14.0", VersionOK: true, HasBuild123d: true, Build123dVersion: "0.11.1", HasOCPTessellate: true},
		{Path: "/new/python", Source: "path", Version: "3.14.0", VersionOK: true, HasBuild123d: true, Build123dVersion: "0.12.0", HasOCPTessellate: false},
	}
	rankCandidates(candidates)
	if candidates[0].Path != "/new/python" {
		t.Fatalf("expected supported 0.12.0 candidate to rank above 0.11.1, got %+v", candidates)
	}
	rec := pickRecommended(candidates)
	if rec == nil || rec.Path != "/new/python" {
		t.Fatalf("expected pickRecommended to pick 0.12.0 over outdated 0.11.1, got %+v", rec)
	}
}

func TestPythonVersionOKFollowsTheFloor(t *testing.T) {
	for version, want := range map[string]bool{
		"3.10.14": false,
		"3.11.0":  true,
		"3.14.2":  true,
		"4.0.0":   true,
		"2.7.18":  false,
		"":        false,
	} {
		if got := pythonVersionOK(version); got != want {
			t.Errorf("pythonVersionOK(%q) = %v, want %v", version, got, want)
		}
	}
}

func TestFindVersionedPythons(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"python3.9", "python3.10", "python3.11", "python3.12", "python3.13", "python3.14", "python3.15", "python3.14-config", "python3"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(""), 0o755); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	got := findVersionedPythons([]string{dir})
	want := []string{
		filepath.Join(dir, "python3.14"),
		filepath.Join(dir, "python3.13"),
		filepath.Join(dir, "python3.12"),
		filepath.Join(dir, "python3.11"),
		filepath.Join(dir, "python3.15"),
	}
	if len(got) != len(want) {
		t.Fatalf("findVersionedPythons = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got[%d] = %q, want %q", i, got[i], want[i])
		}
	}
}

func TestFindUVStandardLocations(t *testing.T) {
	t.Run("windows", testFindUVWindowsLocations)

	// Non-Windows lookup requires the executable bit, which Windows file
	// modes cannot represent.
	if runtime.GOOS == "windows" {
		return
	}

	home := t.TempDir()
	localUV := filepath.Join(home, ".local", "bin", "uv")
	if err := os.MkdirAll(filepath.Dir(localUV), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(localUV, []byte("uv"), 0o755); err != nil {
		t.Fatalf("write uv: %v", err)
	}

	got, ok := findUVForOS("linux", home, "", "", "", func(string) (string, error) {
		return "", errors.New("not on PATH")
	})
	if !ok || got != localUV {
		t.Fatalf("findUVForOS linux = (%q, %v), want (%q, true)", got, ok, localUV)
	}

	// Studio-managed uv is discovered when not on PATH
	studioUV := filepath.Join(home, ".local", "share", "slidercad", "tools", "uv")
	if err := os.MkdirAll(filepath.Dir(studioUV), 0o755); err != nil {
		t.Fatalf("mkdir studio uv: %v", err)
	}
	if err := os.WriteFile(studioUV, []byte("uv"), 0o755); err != nil {
		t.Fatalf("write studio uv: %v", err)
	}
	gotStudio, okStudio := findUVForOS("linux", home, "", "", studioUV, func(string) (string, error) {
		return "", errors.New("not on PATH")
	})
	if !okStudio || gotStudio != studioUV {
		t.Fatalf("findUVForOS studio = (%q, %v), want (%q, true)", gotStudio, okStudio, studioUV)
	}
}

func testFindUVWindowsLocations(t *testing.T) {
	winHome := t.TempDir()
	localAppData := filepath.Join(winHome, "AppData", "Local")
	winUV := filepath.Join(localAppData, "uv", "uv.exe")
	if err := os.MkdirAll(filepath.Dir(winUV), 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	if err := os.WriteFile(winUV, []byte("uv"), 0o755); err != nil {
		t.Fatalf("write uv.exe: %v", err)
	}
	gotWin, okWin := findUVForOS("windows", winHome, localAppData, "", "", func(string) (string, error) {
		return "", errors.New("not on PATH")
	})
	if !okWin || gotWin != winUV {
		t.Fatalf("findUVForOS windows = (%q, %v), want (%q, true)", gotWin, okWin, winUV)
	}
}

func TestWindowsStoreStubAndPyLauncherParsing(t *testing.T) {
	if !isWindowsStoreStub(`C:\Users\Alice\AppData\Local\Microsoft\WindowsApps\python3.exe`) {
		t.Fatalf("expected WindowsApps stub to be detected")
	}
	if !isWindowsStoreStub(`/c/Users/Alice/AppData/Local/Microsoft/WindowsApps/python.exe`) {
		t.Fatalf("expected normalized WindowsApps stub to be detected")
	}
	if isWindowsStoreStub(`C:\Python312\python.exe`) {
		t.Fatalf("did not expect standard Python312 install to be flagged as stub")
	}

	sample := strings.Join([]string{
		` -V:3.12 *        C:\Users\Alice\AppData\Local\Programs\Python\Python312\python.exe`,
		` -V:3.11          C:\Program Files\Python 3.11\python.exe`,
	}, "\n")
	parsed := parsePyLauncherOutput(sample)
	if len(parsed) != 2 ||
		parsed[0] != `C:\Users\Alice\AppData\Local\Programs\Python\Python312\python.exe` ||
		parsed[1] != `C:\Program Files\Python 3.11\python.exe` {
		t.Fatalf("parsePyLauncherOutput = %#v", parsed)
	}
}

func TestProbeExecutableReportsTimeout(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses a shell script as the fake interpreter")
	}
	fakePython := filepath.Join(t.TempDir(), "python3")
	if err := os.WriteFile(fakePython, []byte("#!/bin/sh\nsleep 10\n"), 0o755); err != nil {
		t.Fatalf("write fake python: %v", err)
	}
	saved := probeTimeout
	probeTimeout = 100 * time.Millisecond
	t.Cleanup(func() { probeTimeout = saved })

	start := time.Now()
	cand := ProbeExecutable(context.Background(), fakePython, "path", "")
	if elapsed := time.Since(start); elapsed > 5*time.Second {
		t.Fatalf("probe took %s, want it to stop soon after the timeout", elapsed)
	}
	if !strings.Contains(cand.Error, "did not respond within") {
		t.Fatalf("Error = %q, want a timeout message", cand.Error)
	}
}

func TestProbeExecutablePopulatesEnsurePipAndBrokenVenvIsRecreated(t *testing.T) {
	py := findTestPython(t)
	cand := ProbeExecutable(context.Background(), py, "path", "")
	if cand.Error != "" {
		t.Fatalf("ProbeExecutable(%q) failed: %s", py, cand.Error)
	}
	if cand.Version == "" || !cand.VersionOK {
		t.Fatalf("expected valid Python 3.11+ version, got %+v", cand)
	}

	// Create a broken venv directory containing a sentinel marker file and an empty/invalid python binary
	venvDir := filepath.Join(t.TempDir(), "broken_venv")
	venvPy := VenvPythonPath(venvDir)
	if err := os.MkdirAll(filepath.Dir(venvPy), 0o755); err != nil {
		t.Fatalf("mkdir venv: %v", err)
	}
	if err := os.WriteFile(venvPy, []byte(""), 0o755); err != nil {
		t.Fatalf("write broken python: %v", err)
	}
	staleMarker := filepath.Join(venvDir, "stale_marker.txt")
	if err := os.WriteFile(staleMarker, []byte("old"), 0o644); err != nil {
		t.Fatalf("write stale marker: %v", err)
	}

	// Running InstallEnvironment with a non-existent uv binary must still detect and remove the broken venv
	_, err := InstallEnvironment(context.Background(), InstallOptions{
		TargetVenvDir: venvDir,
		UVPath:        filepath.Join(t.TempDir(), "missing-uv"),
	}, nil)
	if err == nil {
		t.Fatalf("expected error with missing uv binary")
	}
	if _, statErr := os.Stat(staleMarker); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected broken venv (and stale_marker.txt) to be removed before recreation, got statErr=%v", statErr)
	}
}

func TestInstallEnvironmentRemovesVenvMissingItsInterpreter(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("fake uv is a shell script")
	}
	dir := t.TempDir()
	venvDir := filepath.Join(dir, "venv")
	if err := os.MkdirAll(venvDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(venvDir, "pyvenv.cfg"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	// Stands in for uv: reports whether the target still existed, then stops the install.
	fakeUV := filepath.Join(dir, "uv")
	script := "#!/bin/sh\nfor last; do :; done\nif [ -e \"$last\" ]; then echo still-there; else echo removed; fi\nexit 1\n"
	if err := os.WriteFile(fakeUV, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	_, err := InstallEnvironment(t.Context(), InstallOptions{TargetVenvDir: venvDir, UVPath: fakeUV}, nil)
	if err == nil || !strings.Contains(err.Error(), "removed") {
		t.Fatalf("expected the broken venv to be removed before uv ran, got %v", err)
	}
}

func TestInspectProjectDirReadsPublishedSource(t *testing.T) {
	dir := t.TempDir()
	if got := InspectProjectDir(dir).Source; got != "" {
		t.Fatalf("no library.json: Source = %q, want empty", got)
	}
	for body, want := range map[string]string{
		`{"id": "mine"}`: "",
		`{"id": "slidercad_models", "source": " github.com/slidercad/models "}`: "github.com/slidercad/models",
		`not json`: "",
	} {
		if err := os.WriteFile(filepath.Join(dir, "library.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		if got := InspectProjectDir(dir).Source; got != want {
			t.Fatalf("library.json %s: Source = %q, want %q", body, got, want)
		}
	}
}

func TestFreeDirSkipsTakenPaths(t *testing.T) {
	base := t.TempDir()
	if got := FreeDir(base, "lib"); got != filepath.Join(base, "lib") {
		t.Fatalf("nothing there: got %q", got)
	}
	// An empty real directory is free.
	if err := os.Mkdir(filepath.Join(base, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := FreeDir(base, "lib"); got != filepath.Join(base, "lib") {
		t.Fatalf("empty dir: got %q", got)
	}
	// A folder with anything in it is taken, and so is a file.
	writeTestFileSetup(t, filepath.Join(base, "lib", "x.txt"))
	writeTestFileSetup(t, filepath.Join(base, "lib-2"))
	// A broken link is taken too: the download refuses to extract through it.
	if err := os.Symlink(filepath.Join(base, "missing"), filepath.Join(base, "lib-3")); err != nil {
		t.Skipf("symlinks unsupported: %v", err)
	}
	if got := FreeDir(base, "lib"); got != filepath.Join(base, "lib-4") {
		t.Fatalf("got %q, want lib-4", got)
	}

	// If base itself is a regular file (ENOTDIR on Lstat), freeDir stops instead of looping.
	fileBase := filepath.Join(base, "not-a-dir")
	writeTestFileSetup(t, fileBase)
	if got := FreeDir(fileBase, "lib"); got != filepath.Join(fileBase, "lib") {
		t.Fatalf("file base: got %q, want %q", got, filepath.Join(fileBase, "lib"))
	}
}

func writeTestFileSetup(t *testing.T, path string) {
	t.Helper()
	if err := os.WriteFile(path, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
}
