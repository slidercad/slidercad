//go:build windows

package proctree

import (
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// Tree is a process and everything it started.
type Tree struct {
	process *os.Process
	mu      sync.Mutex
	job     windows.Handle
}

// Configure prepares cmd for Attach, which needs nothing on Windows, and keeps it from opening a
// console window.
func Configure(cmd *exec.Cmd) {
	HideConsole(cmd)
}

// HideConsole keeps cmd from opening a console window.
func HideConsole(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW,
	}
}

// Detach keeps cmd, made with a context, from opening a console window, which also leaves it no console
// to ask anything in. Windows has no signal to stop it with: ending the context kills it.
func Detach(cmd *exec.Cmd, _ syscall.Signal) {
	HideConsole(cmd)
}

// Attach puts a process that has just started in a job of its own, which ends with SliderCAD.
func Attach(process *os.Process) *Tree {
	t := &Tree{process: process}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return t
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	proc, err := windows.OpenProcess(
		windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE,
		false,
		uint32(process.Pid),
	)
	if err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	defer windows.CloseHandle(proc)

	if err := windows.AssignProcessToJobObject(job, proc); err != nil {
		_ = windows.CloseHandle(job)
		return t
	}
	t.job = job
	return t
}

// End kills the tree: Windows has no way to ask a console program to end that it could not ignore.
func (t *Tree) End(_ <-chan struct{}, _ time.Duration) {
	t.Kill()
}

// Kill ends the tree at once.
func (t *Tree) Kill() {
	if job := t.takeJob(); job != 0 {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	}
	_ = t.process.Kill()
}

// Close releases the tree once its process has exited, which ends whatever that left running.
func (t *Tree) Close() {
	if job := t.takeJob(); job != 0 {
		_ = windows.CloseHandle(job)
	}
}

func (t *Tree) takeJob() windows.Handle {
	t.mu.Lock()
	defer t.mu.Unlock()
	job := t.job
	t.job = 0
	return job
}
