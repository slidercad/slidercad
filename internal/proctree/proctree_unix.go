//go:build !windows

package proctree

import (
	"os"
	"os/exec"
	"slices"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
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

// Detach gives cmd, made with a context, a session of its own: it has no terminal to ask anything in, and
// ending the context sends stop to everything it started too.
func Detach(cmd *exec.Cmd, stop syscall.Signal) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, stop) }
}

// End asks the tree to end, as closing its terminal would, and kills it when the grace period is over.
// done closes once its process has exited and Close was called.
func (t *Tree) End(done <-chan struct{}, grace time.Duration) {
	deadline := time.Now().Add(grace)
	switch err := syscall.Kill(-t.process.Pid, syscall.SIGHUP); err {
	case nil:
		select {
		case <-done:
		case <-time.After(grace):
			t.Kill()
		}
	case syscall.ESRCH:
		// Nothing is left of its group, and its ID may be another's soon.
		return
	default:
		t.Kill()
	}
	t.endJobs(deadline)
}

// endJobs ends what is left of the session the process led, if it led one, by the deadline. A shell gives
// each job a group of its own, which signals to the shell's do not reach.
func (t *Tree) endJobs(deadline time.Time) {
	signalAll(t.jobs(), syscall.SIGHUP)
	for time.Now().Before(deadline) {
		if len(t.jobs()) == 0 {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	signalAll(t.jobs(), syscall.SIGKILL)
}

// jobs returns the processes in the session the process led, without itself.
func (t *Tree) jobs() []int {
	return slices.DeleteFunc(processes(), func(id int) bool {
		session, err := unix.Getsid(id)
		return err != nil || session != t.process.Pid || id == t.process.Pid
	})
}

func signalAll(ids []int, signal syscall.Signal) {
	for _, id := range ids {
		_ = syscall.Kill(id, signal)
	}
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
