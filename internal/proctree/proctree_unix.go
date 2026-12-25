//go:build !windows

package proctree

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

// Tree is a process and everything it started.
type Tree struct {
	process *os.Process
}

// Attach returns the tree of a process that leads its own group, as Configure and a new session both make it.
func Attach(process *os.Process) *Tree {
	return &Tree{process: process}
}

// HideConsole does nothing: only Windows opens a console window for a program.
func HideConsole(*exec.Cmd) {}

// End asks the tree to end, as closing its terminal would, and kills it when the grace period is over.
// done closes once its process has exited and Close was called.
func (t *Tree) End(done <-chan struct{}, grace time.Duration) {
	switch err := syscall.Kill(-t.process.Pid, syscall.SIGHUP); err {
	case nil:
		select {
		case <-done:
			return
		case <-time.After(grace):
		}
	case syscall.ESRCH:
		// Nothing is left of it, and its ID may be another's soon.
		return
	}
	t.Kill()
}

// Kill ends the tree at once.
func (t *Tree) Kill() {
	if err := syscall.Kill(-t.process.Pid, syscall.SIGKILL); err != nil {
		_ = t.process.Kill()
	}
}

// Close ends whatever the process left running. Call it as soon as that has exited: its ID stays taken only
// while something is left in its group.
func (t *Tree) Close() {
	_ = syscall.Kill(-t.process.Pid, syscall.SIGKILL)
}
