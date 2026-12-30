//go:build !windows

package agent

import (
	"bytes"
	"context"
	"log"
	"os"
	"os/exec"
	"strings"
	"syscall"
	"time"
)

// shellPathTimeout is how long the shell may take to start. Some set up a lot, and one that waits for
// an answer never finishes.
const shellPathTimeout = 10 * time.Second

// loginShellPath asks the user's own shell for its PATH, which an app opened from the desktop does not
// have. It returns "" when the shell does not say.
func loginShellPath(ctx context.Context) string {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return ""
	}
	ctx, cancel := context.WithTimeout(ctx, shellPathTimeout)
	defer cancel()
	// Startup files set PATH for login shells in some setups and for interactive ones in others.
	// `env` prints it the same way whatever the shell's own syntax for lists is.
	cmd := exec.CommandContext(ctx, shell, "-l", "-i", "-c", "/usr/bin/env")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
	// Something a startup file left running may hold the output open.
	cmd.WaitDelay = time.Second
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		log.Printf("Could not read PATH from login shell %s: %v", shell, err)
	}
	return pathFromEnv(out.String())
}

// pathFromEnv returns PATH from what `env` printed, after whatever the startup files print.
func pathFromEnv(output string) string {
	path := ""
	for line := range strings.Lines(output) {
		if value, ok := strings.CutPrefix(strings.TrimRight(line, "\r\n"), "PATH="); ok {
			path = value
		}
	}
	return path
}
