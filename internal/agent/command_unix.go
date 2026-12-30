//go:build !windows

package agent

import (
	"context"
	"os/exec"
	"syscall"

	"github.com/slidercad/slidercad/internal/proctree"
)

// command runs an agent or a shell as the leader of a new session, with the pane's terminal as its own. Without
// that, neither Ctrl+C nor a new size reaches it.
func command(path string, args []string) *exec.Cmd {
	cmd := exec.Command(path, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	return cmd
}

// quietCommand runs an agent without a terminal, for proctree.Attach.
func quietCommand(ctx context.Context, path string, args []string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	proctree.Configure(cmd)
	return cmd
}
