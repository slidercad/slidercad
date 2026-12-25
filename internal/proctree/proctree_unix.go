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

// End asks the tree to end, as closing its terminal would, and kills what is left once done closes or
// the grace period is over.
func (t *Tree) End(done <-chan struct{}, grace time.Duration) {
	if err := syscall.Kill(-t.process.Pid, syscall.SIGHUP); err == nil {
		select {
		case <-done:
		case <-time.After(grace):
		}
	}
	t.Kill()
}

// Kill ends the tree at once.
func (t *Tree) Kill() {
	if err := syscall.Kill(-t.process.Pid, syscall.SIGKILL); err != nil {
		_ = t.process.Kill()
	}
}

// Close releases the tree once its process has exited.
func (t *Tree) Close() {}
