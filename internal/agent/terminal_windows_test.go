//go:build windows

package agent

import (
	"os"
	"path/filepath"
	"testing"
)

func TestFindShell(t *testing.T) {
	older, newer := t.TempDir(), t.TempDir()
	for _, path := range []string{filepath.Join(older, "powershell.exe"), filepath.Join(newer, "pwsh.exe")} {
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("ComSpec", `C:\cmd.exe`)
	for _, test := range []struct {
		folders []string
		label   string
		args    int
	}{
		{[]string{older, newer}, "PowerShell", 1},
		{[]string{older}, "Windows PowerShell", 1},
		{nil, "Command Prompt", 0},
	} {
		if got := findShell(test.folders); got.label != test.label || len(got.args) != test.args {
			t.Errorf("%v gave %+v, want %s", test.folders, got, test.label)
		}
	}
}
