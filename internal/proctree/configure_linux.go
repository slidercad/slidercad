//go:build linux

package proctree

import (
	"os/exec"
	"syscall"
)

// Configure starts cmd in a process group of its own, for Attach, and has it end when SliderCAD does.
func Configure(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		Setpgid:   true,
		Pdeathsig: syscall.SIGKILL,
	}
}
