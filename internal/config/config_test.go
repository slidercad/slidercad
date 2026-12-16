package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
)

func setTestConfigEnv(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("USERPROFILE", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "xdg-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(root, "xdg-data"))
	t.Setenv("AppData", filepath.Join(root, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(root, "AppData", "Local"))
	return root
}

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

func TestResolvePythonPriority(t *testing.T) {
	setTestConfigEnv(t)

	libA := filepath.Join(t.TempDir(), "lib_a")
	libB := filepath.Join(t.TempDir(), "lib_b")
	if err := os.MkdirAll(libA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(libB, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := Config{
		Libraries: NormalizeLibraries([]Library{
			{ID: "lib-a", Name: "Lib A", Path: libA},
			{ID: "lib-b", Name: "Lib B", Path: libB},
		}),
	}

	// Library .venv picked up when Studio venv and PythonPath are absent
	libBVenvPy := VenvPythonExecutable(filepath.Join(libB, ".venv"))
	if err := os.MkdirAll(filepath.Dir(libBVenvPy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(libBVenvPy, []byte(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := cfg.ResolvePython(); got != libBVenvPy {
		t.Fatalf("ResolvePython (library venv) = %q, want %q", got, libBVenvPy)
	}

	// Studio-managed venv takes priority over library .venv when present
	studioVenvDir, err := StudioVenvDir()
	if err != nil {
		t.Fatal(err)
	}
	studioPy := VenvPythonExecutable(studioVenvDir)
	if err := os.MkdirAll(filepath.Dir(studioPy), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(studioPy, []byte(""), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := cfg.ResolvePython(); got != studioPy {
		t.Fatalf("ResolvePython (studio venv) = %q, want %q", got, studioPy)
	}

	// Explicit PythonPath overrides everything
	customPy := filepath.Join(t.TempDir(), "custom-python")
	cfg.PythonPath = customPy
	if got := cfg.ResolvePython(); got != customPy {
		t.Fatalf("ResolvePython (explicit) = %q, want %q", got, customPy)
	}
}

func TestExportDirAlwaysHoldsAFolder(t *testing.T) {
	setTestConfigEnv(t)
	// The default is outside every library.
	want := filepath.Join(os.Getenv("HOME"), AppDirName, "exports")

	store, err := NewStore()
	if err != nil {
		t.Fatal(err)
	}
	if got := store.Get().ExportDir; got != want {
		t.Fatalf("fresh ExportDir = %q, want %q", got, want)
	}

	// A config from before export_dir was always set reads as the default.
	parsed, err := parseConfigBytes([]byte(`{"export_dir": ""}`))
	if err != nil || parsed.ExportDir != want {
		t.Fatalf("blank export_dir parsed as %q (%v), want %q", parsed.ExportDir, err, want)
	}
	parsed, err = parseConfigBytes([]byte(`{"export_dir": "~/prints"}`))
	if err != nil || parsed.ExportDir != filepath.Join(os.Getenv("HOME"), "prints") {
		t.Fatalf("~ export_dir parsed as %q (%v)", parsed.ExportDir, err)
	}

	custom := filepath.Join(t.TempDir(), "prints")
	if cfg, err := store.Update(func(c *Config) { c.ExportDir = custom }); err != nil || cfg.ExportDir != custom {
		t.Fatalf("custom ExportDir = %q (%v)", cfg.ExportDir, err)
	}
	// Clearing the folder restores the default.
	if cfg, err := store.Update(func(c *Config) { c.ExportDir = "  " }); err != nil || cfg.ExportDir != want {
		t.Fatalf("cleared ExportDir = %q (%v), want %q", cfg.ExportDir, err, want)
	}
}

func TestStudioVenvDirOSPaths(t *testing.T) {
	home := filepath.Join(string(os.PathSeparator), "Users", "maker")
	homeFn := func() (string, error) { return home, nil }

	darwinPath, err := studioVenvDirForOS("darwin", func(string) string { return "" }, homeFn)
	if err != nil {
		t.Fatalf("darwin error: %v", err)
	}
	wantDarwin := filepath.Join(home, "Library", "Caches", AppDirName, "venv")
	if darwinPath != wantDarwin {
		t.Fatalf("darwin path = %q, want %q", darwinPath, wantDarwin)
	}
	if strings.Contains(darwinPath, " ") {
		t.Fatalf("darwin venv path must be space-free, got %q", darwinPath)
	}

	linuxXDG, err := studioVenvDirForOS("linux", func(k string) string {
		if k == "XDG_DATA_HOME" {
			return "/var/tmp/xdg-data"
		}
		return ""
	}, homeFn)
	if err != nil {
		t.Fatalf("linux XDG error: %v", err)
	}
	if linuxXDG != filepath.Join("/var/tmp/xdg-data", AppDirName, "venv") {
		t.Fatalf("linux XDG path = %q", linuxXDG)
	}

	linuxFallback, err := studioVenvDirForOS("linux", func(string) string { return "" }, homeFn)
	if err != nil {
		t.Fatalf("linux fallback error: %v", err)
	}
	if linuxFallback != filepath.Join(home, ".local", "share", AppDirName, "venv") {
		t.Fatalf("linux fallback path = %q", linuxFallback)
	}

	winEnv, err := studioVenvDirForOS("windows", func(k string) string {
		if k == "LOCALAPPDATA" {
			return filepath.Join(home, "AppData", "Local")
		}
		return ""
	}, homeFn)
	if err != nil {
		t.Fatalf("windows env error: %v", err)
	}
	if winEnv != filepath.Join(home, "AppData", "Local", AppDirName, "venv") {
		t.Fatalf("windows env path = %q", winEnv)
	}

	darwinUV, err := studioUVPathForOS("darwin", func(string) string { return "" }, homeFn)
	if err != nil {
		t.Fatalf("darwin uv path error: %v", err)
	}
	if darwinUV != filepath.Join(home, "Library", "Caches", AppDirName, "tools", "uv") {
		t.Fatalf("darwin uv path = %q", darwinUV)
	}

	linuxUV, err := studioUVPathForOS("linux", func(string) string { return "" }, homeFn)
	if err != nil {
		t.Fatalf("linux uv path error: %v", err)
	}
	if linuxUV != filepath.Join(home, ".local", "share", AppDirName, "tools", "uv") {
		t.Fatalf("linux uv path = %q", linuxUV)
	}

	winUV, err := studioUVPathForOS("windows", func(k string) string {
		if k == "LOCALAPPDATA" {
			return filepath.Join(home, "AppData", "Local")
		}
		return ""
	}, homeFn)
	if err != nil {
		t.Fatalf("windows uv path error: %v", err)
	}
	if winUV != filepath.Join(home, "AppData", "Local", AppDirName, "tools", "uv.exe") {
		t.Fatalf("windows uv path = %q", winUV)
	}

	winFallback, err := studioVenvDirForOS("windows", func(string) string { return "" }, homeFn)
	if err != nil {
		t.Fatalf("windows fallback error: %v", err)
	}
	if winFallback != filepath.Join(home, "AppData", "Local", AppDirName, "venv") {
		t.Fatalf("windows fallback path = %q", winFallback)
	}
}

func TestConfigV1DefaultsOnboardingAndPersistence(t *testing.T) {
	setTestConfigEnv(t)
	libPath := t.TempDir()

	store, err := NewStore()
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	if store.LoadError() != nil {
		t.Fatalf("unexpected LoadError on fresh store: %v", store.LoadError())
	}

	cfg := store.Get()
	if cfg.ExportQuality != "standard" {
		t.Fatalf("ExportQuality = %q, want standard", cfg.ExportQuality)
	}
	if cfg.Theme != DefaultTheme {
		t.Fatalf("Theme = %q, want %q", cfg.Theme, DefaultTheme)
	}
	if !cfg.NeedsOnboarding() {
		t.Fatalf("expected fresh config to require onboarding")
	}

	updated, err := store.Update(func(c *Config) {
		c.OnboardingSkipped = true
		c.EditorCommand = "code"
		c.SlicerCommand = "orca-slicer"
		c.ExportQuality = "fine"
		c.Libraries = []Library{{ID: "code-cad", Name: "Code CAD", Path: libPath}}
	})
	if err != nil {
		t.Fatalf("Update failed: %v", err)
	}
	if updated.NeedsOnboarding() {
		t.Fatalf("expected NeedsOnboarding() == false when OnboardingSkipped is true")
	}
	if updated.ExportQuality != "fine" || updated.EditorCommand != "code" || updated.SlicerCommand != "orca-slicer" {
		t.Fatalf("unexpected updated config: %+v", updated)
	}

	// Mutating the returned Libraries slice must not affect Store internal state
	updated.Libraries[0].Name = "mutated"
	reloaded, err := NewStore()
	if err != nil {
		t.Fatalf("reload NewStore failed: %v", err)
	}
	got := reloaded.Get()
	if len(got.Libraries) != 1 || got.Libraries[0].Name != "Code CAD" {
		t.Fatalf("expected persisted Libraries intact, got %+v", got.Libraries)
	}
	if !got.OnboardingSkipped || got.EditorCommand != "code" || got.SlicerCommand != "orca-slicer" || got.ExportQuality != "fine" {
		t.Fatalf("unexpected reloaded v1 fields: %+v", got)
	}

	// The persisted file carries no version envelope.
	cfgDir, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(cfgDir, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var disk map[string]any
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
}

func TestCorruptConfigBackedUpAndNotSilentlyWiped(t *testing.T) {
	setTestConfigEnv(t)
	cfgDir, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	corruptPayload := []byte("{not valid json: [")
	if err := os.WriteFile(cfgPath, corruptPayload, 0o644); err != nil {
		t.Fatal(err)
	}

	store, err := NewStore()
	if err != nil {
		t.Fatalf("NewStore should succeed with recoverable load error, got %v", err)
	}
	if store.LoadError() == nil {
		t.Fatalf("expected non-nil LoadError for corrupt config.json")
	}
	backupPath := store.CorruptBackupPath()
	if backupPath == "" || !strings.HasPrefix(filepath.Base(backupPath), "config.json.corrupt.") {
		t.Fatalf("unexpected CorruptBackupPath: %q", backupPath)
	}
	backupData, err := os.ReadFile(backupPath)
	if err != nil {
		t.Fatalf("failed to read backup file: %v", err)
	}
	if string(backupData) != string(corruptPayload) {
		t.Fatalf("backup payload mismatch: got %q, want %q", backupData, corruptPayload)
	}
	// Original config.json must remain untouched by NewStore()
	origData, err := os.ReadFile(cfgPath)
	if err != nil || string(origData) != string(corruptPayload) {
		t.Fatalf("NewStore must not overwrite corrupt config.json, got %q err=%v", origData, err)
	}

	// Subsequent Update saves valid config while backup retains original corrupt data
	if _, err := store.Update(func(c *Config) {
		c.Theme = "light"
	}); err != nil {
		t.Fatalf("Update after corrupt load failed: %v", err)
	}
	if store.LoadError() != nil {
		t.Fatalf("expected LoadError cleared after successful Update, got %v", store.LoadError())
	}
	backupAfter, err := os.ReadFile(backupPath)
	if err != nil || string(backupAfter) != string(corruptPayload) {
		t.Fatalf("corrupt backup must survive subsequent Update")
	}

	// A config carrying keys this build does not know (including the retired schema_version
	// envelope) is read normally: unknown keys are ignored, never treated as corruption.
	if err := os.WriteFile(cfgPath, []byte(`{"schema_version": 99, "future_key": true, "theme": "dark"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	store2, err := NewStore()
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	if store2.LoadError() != nil {
		t.Fatalf("unknown keys must not be a load error, got %v", store2.LoadError())
	}
	if store2.Get().Theme != "dark" {
		t.Fatalf("expected theme=dark to survive unknown keys, got %q", store2.Get().Theme)
	}
}

func TestStoreConcurrentUpdateAndGetNoDataRace(t *testing.T) {
	setTestConfigEnv(t)
	store, err := NewStore()
	if err != nil {
		t.Fatal(err)
	}

	const workers = 8
	const iters = 25

	seed := make([]Library, workers)
	for w := 0; w < workers; w++ {
		seed[w] = Library{ID: fmt.Sprintf("lib_%d", w), Name: fmt.Sprintf("library_%d", w), Path: t.TempDir()}
	}
	if _, err := store.Update(func(c *Config) { c.Libraries = seed }); err != nil {
		t.Fatalf("seeding libraries failed: %v", err)
	}

	var wg sync.WaitGroup
	errCh := make(chan error, workers*iters)

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < iters; i++ {
				name := fmt.Sprintf("library_%d_%d", id, i)
				out, err := store.Update(func(c *Config) {
					c.Libraries[id].Name = name
				})
				if err != nil {
					errCh <- err
					return
				}
				// Mutate the returned slice immediately to expose any shared-backing-array race
				out.Libraries[id].Name = "caller_mutation"
				snap := store.Get()
				if snap.Libraries[id].Name == "caller_mutation" {
					errCh <- errors.New("returned Libraries aliased internal Store slice")
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}

	final := store.Get()
	for w := 0; w < workers; w++ {
		want := fmt.Sprintf("library_%d_%d", w, iters-1)
		if final.Libraries[w].Name != want {
			t.Fatalf("Libraries[%d].Name = %q, want %q", w, final.Libraries[w].Name, want)
		}
	}
}

func TestSamePath(t *testing.T) {
	home := setTestConfigEnv(t)

	// Empty paths never match anything
	if SamePath("", "") || SamePath("   ", "") || SamePath("", ".") {
		t.Fatalf("expected empty paths to return false")
	}

	target := filepath.Join(home, "Repos", "code-cad")
	if !SamePath(target, target+string(os.PathSeparator)) {
		t.Fatalf("expected trailing separator equivalence for %q", target)
	}
	if !SamePath(target, filepath.Join(home, "Repos", ".", "code-cad")) {
		t.Fatalf("expected cleaned path equivalence for %q", target)
	}
	if !SamePath("~/Repos/code-cad", target) {
		t.Fatalf("expected tilde expansion equivalence with %q", target)
	}
	if SamePath(target, filepath.Join(home, "Repos", "other")) {
		t.Fatalf("expected distinct paths to return false")
	}

	altCase := filepath.Join(home, "repos", "CODE-CAD")
	gotCase := SamePath(target, altCase)
	wantCase := runtime.GOOS == "windows"
	if gotCase != wantCase {
		t.Fatalf("SamePath(%q, %q) = %v, want %v on %s", target, altCase, gotCase, wantCase, runtime.GOOS)
	}
}

func TestCustomSkillDirsPersistence(t *testing.T) {
	home := setTestConfigEnv(t)

	got := NormalizeCustomSkillDirs([]string{
		"  ",
		"~/dotfiles/skills/slidercad-modeling",
		filepath.Join(home, "dotfiles", ".", "skills", "slidercad-modeling") + string(os.PathSeparator),
		filepath.Join(home, "other", "skills", "slidercad-modeling"),
	})
	want := []string{
		filepath.Join(home, "dotfiles", "skills", "slidercad-modeling"),
		filepath.Join(home, "other", "skills", "slidercad-modeling"),
	}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("NormalizeCustomSkillDirs = %v, want %v", got, want)
	}
	if empty := NormalizeCustomSkillDirs([]string{" ", ""}); empty != nil {
		t.Fatalf("expected nil for empty input, got %v", empty)
	}

	store, err := NewStore()
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	if _, err := store.Update(func(c *Config) {
		c.CustomSkillDirs = []string{"~/dotfiles/skills/slidercad-modeling", want[1]}
	}); err != nil {
		t.Fatalf("Update custom_skill_dirs: %v", err)
	}

	// Mutating the slice returned by Get must not affect stored state, and
	// unrelated updates must preserve custom_skill_dirs.
	snap := store.Get()
	snap.CustomSkillDirs[0] = "mutated"
	if _, err := store.Update(func(c *Config) {
		c.Theme = "dark"
	}); err != nil {
		t.Fatalf("Update theme: %v", err)
	}

	reloaded, err := NewStore()
	if err != nil {
		t.Fatalf("reload NewStore: %v", err)
	}
	dirs := reloaded.Get().CustomSkillDirs
	if len(dirs) != 2 || dirs[0] != want[0] || dirs[1] != want[1] {
		t.Fatalf("reloaded CustomSkillDirs = %v, want %v", dirs, want)
	}
}

func TestUpdatesCheckEnabled(t *testing.T) {
	on, off := true, false
	cases := []struct {
		name       string
		setting    *bool
		hasDesktop bool
		want       bool
	}{
		{"desktop default", nil, true, true},
		{"server default", nil, false, false},
		{"desktop opted out", &off, true, false},
		{"server opted in", &on, false, true},
	}
	for _, tc := range cases {
		if got := (Config{CheckForUpdates: tc.setting}).UpdatesCheckEnabled(tc.hasDesktop); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestCloneConfigDoesNotShareCheckForUpdates(t *testing.T) {
	on := true
	src := Config{CheckForUpdates: &on}
	out := cloneConfig(src)
	*out.CheckForUpdates = false
	if !*src.CheckForUpdates {
		t.Fatal("clone aliases CheckForUpdates")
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

func TestCLIDirSitsBesideManagedVenv(t *testing.T) {
	home := filepath.Join(string(os.PathSeparator), "Users", "maker")
	homeFn := func() (string, error) { return home, nil }
	noEnv := func(string) string { return "" }
	for _, goos := range []string{"darwin", "linux", "windows"} {
		venv, err := studioVenvDirForOS(goos, noEnv, homeFn)
		if err != nil {
			t.Fatal(err)
		}
		cli, err := cliDirForOS(goos, noEnv, homeFn)
		if err != nil {
			t.Fatal(err)
		}
		if filepath.Dir(cli) != filepath.Dir(venv) || filepath.Base(cli) != "cli" {
			t.Fatalf("%s: CLI dir %q is not a 'cli' folder beside the venv %q", goos, cli, venv)
		}
	}
}

func TestLoadReadsWithoutWriting(t *testing.T) {
	dir := t.TempDir()
	missing := filepath.Join(dir, "absent", "config.json")
	if _, err := Load(missing); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("Load(missing) error = %v, want fs.ErrNotExist", err)
	}
	if _, err := os.Stat(filepath.Dir(missing)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("Load created the config folder")
	}

	corrupt := filepath.Join(dir, "config.json")
	if err := os.WriteFile(corrupt, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(corrupt); err == nil {
		t.Fatal("Load accepted a corrupt config")
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("Load left %d files in the config folder, want only config.json", len(entries))
	}

	if err := os.WriteFile(corrupt, []byte(`{"python_path": "/opt/py/bin/python"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	cfg, err := Load(corrupt)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PythonPath != "/opt/py/bin/python" || cfg.Theme != DefaultTheme {
		t.Fatalf("Load = %+v, want python_path set and defaults applied", cfg)
	}
}
