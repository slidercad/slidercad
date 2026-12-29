//go:build darwin

package proctree

import "golang.org/x/sys/unix"

// processes returns the IDs of all processes.
func processes() []int {
	all, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil
	}
	ids := make([]int, 0, len(all))
	for _, process := range all {
		ids = append(ids, int(process.Proc.P_pid))
	}
	return ids
}
