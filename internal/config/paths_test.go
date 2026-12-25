package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

func TestDataDirOnEverySystem(t *testing.T) {
	home := filepath.Join(string(os.PathSeparator), "Users", "maker")
	elsewhere := filepath.Join(string(os.PathSeparator), "var", "tmp", "data")
	for _, c := range []struct{ goos, variable, want string }{
		{"darwin", "", filepath.Join(home, "Library", "Caches", AppDirName)},
		{"darwin", "XDG_DATA_HOME", filepath.Join(home, "Library", "Caches", AppDirName)},
		{"linux", "XDG_DATA_HOME", filepath.Join(elsewhere, AppDirName)},
		{"linux", "", filepath.Join(home, ".local", "share", AppDirName)},
		{"windows", "LOCALAPPDATA", filepath.Join(elsewhere, AppDirName)},
		{"windows", "", filepath.Join(home, "AppData", "Local", AppDirName)},
	} {
		getenv := func(name string) string {
			if name == c.variable {
				return elsewhere
			}
			return ""
		}
		got, err := dataDir(c.goos, getenv, func() (string, error) { return home, nil })
		if err != nil || got != c.want {
			t.Errorf("%s with %q set: %q (%v), want %q", c.goos, c.variable, got, err, c.want)
		}
		if strings.Contains(got, " ") {
			t.Errorf("%s: the managed venv needs a path without spaces, got %q", c.goos, got)
		}
	}
}

func TestFoldersInTheDataDir(t *testing.T) {
	testutil.IsolateHome(t)
	base, err := dataDir(runtime.GOOS, os.Getenv, os.UserHomeDir)
	if err != nil {
		t.Fatal(err)
	}
	uv := filepath.Join("tools", "uv")
	if runtime.GOOS == "windows" {
		uv += ".exe"
	}
	for want, get := range map[string]func() (string, error){
		"venv":        StudioVenvDir,
		"cli":         CLIDir,
		"open-models": OpenModelsDir,
		uv:            StudioUVPath,
	} {
		if got, err := get(); err != nil || got != filepath.Join(base, want) {
			t.Errorf("%s is at %q (%v), want it in %q", want, got, err, base)
		}
	}
}

func TestSamePath(t *testing.T) {
	home := testutil.IsolateHome(t)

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
