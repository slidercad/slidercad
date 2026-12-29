//go:build !windows

package agent

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

// findShell returns the user's own shell, or one the system comes with.
func findShell([]string) shell {
	candidates := []string{os.Getenv("SHELL")}
	if runtime.GOOS == "darwin" {
		candidates = append(candidates, "/bin/zsh")
	}
	path := "/bin/sh"
	for _, candidate := range append(candidates, "/bin/bash") {
		// With a full path LookPath only checks that the file is a program.
		if _, err := exec.LookPath(candidate); err == nil && filepath.IsAbs(candidate) {
			path = candidate
			break
		}
	}
	label := filepath.Base(path)
	return shell{path: path, args: shellArgs(runtime.GOOS, label), label: label}
}

// shellArgs makes a login shell of one on macOS, as its own Terminal does: an app opened from Finder has
// none of what the login files set up.
func shellArgs(system, name string) []string {
	if system == "darwin" {
		switch name {
		case "zsh", "bash", "fish", "sh":
			return []string{"-l"}
		}
	}
	return nil
}
