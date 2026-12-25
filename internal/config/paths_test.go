package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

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
