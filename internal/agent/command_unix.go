//go:build !windows

package agent

import (
	"os/exec"
	"syscall"
)

// command runs an agent or a shell as the leader of a new session, with the pane's terminal as its own. Without
// that, neither Ctrl+C nor a new size reaches it.
func command(path string, args []string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	return cmd
}
