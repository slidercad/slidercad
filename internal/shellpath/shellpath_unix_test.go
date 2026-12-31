//go:build !windows

package shellpath

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

func TestLoginPATH(t *testing.T) {
	shell := filepath.Join(t.TempDir(), "shell")
	// Startup files can print anything, and PATH in it is not always the last word.
	script := "#!/bin/sh\necho 'Welcome! PATH=nonsense'\necho PATH=/early\nPATH=/opt/tools:/usr/bin\nexport PATH\nexec \"$4\"\n"
	if err := os.WriteFile(shell, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", shell)
	if got := LoginPATH(t.Context()); got != "/opt/tools:/usr/bin" {
		t.Errorf("got %q", got)
	}
	t.Setenv("SHELL", filepath.Join(t.TempDir(), "missing"))
	logged := testutil.CaptureLog(t)
	if got := LoginPATH(t.Context()); got != "" {
		t.Errorf("a missing shell gave %q", got)
	}
	if !strings.Contains(logged(), "Could not read PATH from login shell "+os.Getenv("SHELL")) {
		t.Errorf("log: %s", logged())
	}
}
