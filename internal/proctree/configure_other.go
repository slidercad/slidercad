//go:build !windows && !linux

package proctree

import (
	"os/exec"
	"syscall"
)

// Configure starts cmd in a process group of its own, for Attach.
func Configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}
