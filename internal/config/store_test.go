package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

func TestExportDirAlwaysHoldsAFolder(t *testing.T) {
	testutil.IsolateHome(t)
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

func TestConfigV1DefaultsOnboardingAndPersistence(t *testing.T) {
	testutil.IsolateHome(t)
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
	testutil.IsolateHome(t)
	cfgDir, err := ConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	corruptPayload := "{not valid json: ["
	testutil.WriteFile(t, cfgPath, corruptPayload)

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
	if string(backupData) != corruptPayload {
		t.Fatalf("backup payload mismatch: got %q, want %q", backupData, corruptPayload)
	}
	// Original config.json must remain untouched by NewStore()
	origData, err := os.ReadFile(cfgPath)
	if err != nil || string(origData) != corruptPayload {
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
	if err != nil || string(backupAfter) != corruptPayload {
		t.Fatalf("corrupt backup must survive subsequent Update")
	}

	// A config carrying keys this build does not know (including the retired schema_version
	// envelope) is read normally: unknown keys are ignored, never treated as corruption.
	testutil.WriteFile(t, cfgPath, `{"schema_version": 99, "future_key": true, "theme": "dark"}`)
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
	testutil.IsolateHome(t)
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

func TestCustomSkillDirsPersistence(t *testing.T) {
	home := testutil.IsolateHome(t)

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
	testutil.WriteFile(t, corrupt, "{not json")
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

	testutil.WriteFile(t, corrupt, `{"python_path": "/opt/py/bin/python"}`)
	cfg, err := Load(corrupt)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PythonPath != "/opt/py/bin/python" || cfg.Theme != DefaultTheme {
		t.Fatalf("Load = %+v, want python_path set and defaults applied", cfg)
	}
}
