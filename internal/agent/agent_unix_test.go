//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
)

func processRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }

func TestLoginShellPath(t *testing.T) {
	shell := filepath.Join(t.TempDir(), "shell")
	// Startup files can print anything, and PATH in it is not always the last word.
	script := "#!/bin/sh\necho 'Welcome! PATH=nonsense'\necho PATH=/early\nPATH=/opt/tools:/usr/bin\nexport PATH\nexec \"$4\"\n"
	if err := os.WriteFile(shell, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)
	if got := loginShellPath(t.Context()); got != "/opt/tools:/usr/bin" {
		t.Errorf("got %q", got)
	}
	t.Setenv("SHELL", filepath.Join(t.TempDir(), "missing"))
	logged := captureLog(t)
	if got := loginShellPath(t.Context()); got != "" {
		t.Errorf("a missing shell gave %q", got)
	}
	if !strings.Contains(logged(), "Could not read PATH from login shell "+os.Getenv("SHELL")) {
		t.Errorf("log: %s", logged())
	}
}

func TestFindAgentsSkipsAnInstaller(t *testing.T) {
	root := t.TempDir()
	for _, folder := range []string{"bin", "copilot-shim", "own"} {
		if err := os.Mkdir(filepath.Join(root, folder), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	for _, program := range []string{"copilot-shim/copilot", "own/copilot"} {
		if err := os.WriteFile(filepath.Join(root, program), nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(root, "copilot-shim/copilot"), filepath.Join(root, "bin/copilot")); err != nil {
		t.Fatal(err)
	}
	if found := findAgents([]string{filepath.Join(root, "bin")}, nil); len(found) != 0 {
		t.Errorf("found VS Code's installer: %+v", found)
	}
	real := filepath.Join(root, "own")
	if found := findAgents([]string{filepath.Join(root, "bin"), real}, nil); len(found) != 1 || filepath.Dir(found[0].path) != real {
		t.Errorf("found %+v, want the one in %s", found, real)
	}
}
