// Package testutil holds the set-up that tests of several packages share.
package testutil

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/proctree"
)

// IsolateHome points every folder SliderCAD keeps files in at a temporary home for the length of the
// test, on every system, and returns that home.
func IsolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "xdg-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(home, "xdg-data"))
	t.Setenv("AppData", filepath.Join(home, "AppData", "Roaming"))
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "AppData", "Local"))
	return home
}

// WriteFile writes content to path, making its folder first.
func WriteFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// FindPython returns a Python interpreter that runs, or skips the test when there is none.
func FindPython(t *testing.T) string {
	t.Helper()
	candidates := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		candidates = []string{"python", "python3"}
	}
	for _, name := range candidates {
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		// Windows puts a stub on PATH that opens the Microsoft Store instead of running Python.
		if strings.Contains(strings.ToLower(filepath.ToSlash(path)), "/microsoft/windowsapps/") {
			continue
		}
		cmd := exec.Command(path, "--version")
		proctree.Configure(cmd)
		if cmd.Run() == nil {
			return path
		}
	}
	t.Skip("python interpreter not available")
	return ""
}
