//go:build !windows

package agent

import (
	"os"
	"path/filepath"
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
	if got := loginShellPath(t.Context()); got != "" {
		t.Errorf("a missing shell gave %q", got)
	}
}
