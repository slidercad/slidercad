//go:build e2e && !windows

package e2e_test

import (
	"errors"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
)

// On POSIX the harness puts each child in its own process group so a stuck worker tree can be
// torn down in one signal, which is what the server itself does in production.
const supportsProcessGroups = true

func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func terminateProcess(pid int) error {
	return syscall.Kill(pid, syscall.SIGTERM)
}

func terminateGroup(pgid int) error {
	return syscall.Kill(-pgid, syscall.SIGTERM)
}

func killProcess(pid int) error {
	return syscall.Kill(pid, syscall.SIGKILL)
}

func killGroup(pgid int) error {
	return syscall.Kill(-pgid, syscall.SIGKILL)
}

func groupAlive(pgid int) bool {
	return syscall.Kill(-pgid, 0) == nil
}

func isProcessAlive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

// processRow is one line of the process table, used to find the worker children a server spawned.
type processRow struct {
	pid  int
	ppid int
	pgid int
	args string
}

func listProcesses() ([]processRow, error) {
	out, err := exec.Command("ps", "-eo", "pid=,ppid=,pgid=,args=").Output()
	if err != nil {
		return nil, err
	}
	var rows []processRow
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		pid, err1 := strconv.Atoi(fields[0])
		ppid, err2 := strconv.Atoi(fields[1])
		pgid, err3 := strconv.Atoi(fields[2])
		if err1 != nil || err2 != nil || err3 != nil {
			continue
		}
		rows = append(rows, processRow{pid: pid, ppid: ppid, pgid: pgid, args: strings.Join(fields[3:], " ")})
	}
	return rows, nil
}
