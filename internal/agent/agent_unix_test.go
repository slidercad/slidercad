//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

func processRuns(pid int) bool { return syscall.Kill(pid, 0) == nil }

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
