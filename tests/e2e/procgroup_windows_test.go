//go:build e2e && windows

package e2e_test

import (
	"errors"
	"fmt"
	"os/exec"
	"syscall"
)

// Windows has no process groups in the POSIX sense: the server scopes its children with a Job
// Object instead, and the harness tears a tree down with taskkill. Tests that need to walk the
// process table skip rather than assert on a different mechanism.
const supportsProcessGroups = false

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: syscall.CREATE_NEW_PROCESS_GROUP}
}

// taskkillTree ends pid and everything it spawned. There is no graceful variant for a console
// process without a window, so terminate and kill are the same call here.
func taskkillTree(pid int) error {
	out, err := exec.Command("taskkill", "/PID", fmt.Sprint(pid), "/T", "/F").CombinedOutput()
	if err != nil && !isProcessAlive(pid) {
		// Already gone between the liveness check and the call.
		return nil
	}
	if err != nil {
		return fmt.Errorf("taskkill /PID %d /T /F: %w (%s)", pid, err, out)
	}
	return nil
}

func terminateProcess(pid int) error {
	return taskkillTree(pid)
}

func terminateGroup(pgid int) error {
	return taskkillTree(pgid)
}

func killProcess(pid int) error {
	return taskkillTree(pid)
}

func killGroup(pgid int) error {
	return taskkillTree(pgid)
}

func groupAlive(pgid int) bool {
	return isProcessAlive(pgid)
}

const stillActive = 259

func isProcessAlive(pid int) bool {
	handle, err := syscall.OpenProcess(syscall.PROCESS_QUERY_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer syscall.CloseHandle(handle)
	var code uint32
	if err := syscall.GetExitCodeProcess(handle, &code); err != nil {
		return false
	}
	return code == stillActive
}

type processRow struct {
	pid  int
	ppid int
	pgid int
	args string
}

func listProcesses() ([]processRow, error) {
	return nil, errors.New("process table enumeration is not implemented on Windows")
}
