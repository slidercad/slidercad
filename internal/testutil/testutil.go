// Package testutil holds the set-up that tests of several packages share.
package testutil

import (
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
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

// CaptureLog keeps what is logged until the test ends, and returns a function that reads it.
func CaptureLog(t *testing.T) func() string {
	t.Helper()
	var logged syncBuffer
	before := log.Writer()
	log.SetOutput(&logged)
	t.Cleanup(func() { log.SetOutput(before) })
	return logged.String
}

type syncBuffer struct {
	mu   sync.Mutex
	text strings.Builder
}

func (b *syncBuffer) Write(data []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.Write(data)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.text.String()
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

// IsolateGit gives git a configuration of the test's own in place of the user's and the system's, or
// skips the test when git is not installed.
func IsolateGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not available")
	}
	config := filepath.Join(t.TempDir(), "gitconfig")
	WriteFile(t, config, "[user]\n\tname = Test\n\temail = test@example.com\n[init]\n\tdefaultBranch = main\n")
	t.Setenv("GIT_CONFIG_GLOBAL", config)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
}

// Git runs git in a folder and returns what it printed.
func Git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	proctree.Configure(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimRight(string(out), "\r\n")
}

// GitClones makes a remote whose branch main has the given files, and two clones of it.
func GitClones(t *testing.T, files map[string]string) (first, second string) {
	t.Helper()
	base := t.TempDir()
	bare := filepath.Join(base, "remote.git")
	Git(t, base, "init", "--bare", bare)
	first, second = filepath.Join(base, "first"), filepath.Join(base, "second")
	Git(t, base, "clone", bare, first)
	for name, content := range files {
		WriteFile(t, filepath.Join(first, filepath.FromSlash(name)), content)
	}
	Git(t, first, "add", ".")
	Git(t, first, "commit", "-m", "first")
	Git(t, first, "push", "-u", "origin", "main")
	Git(t, base, "clone", bare, second)
	return first, second
}
