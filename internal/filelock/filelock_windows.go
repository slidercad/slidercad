//go:build windows

package filelock

import (
	"os"

	"golang.org/x/sys/windows"
)

// ErrHeld is returned when another process holds the lock.
var ErrHeld error = windows.ERROR_LOCK_VIOLATION

// Exclusive takes the only lock on f, waiting for it if wait is set.
func Exclusive(f *os.File, wait bool) error {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	return lockFile(f, flags)
}

// Shared takes a lock on f that others can share, or fails at once with ErrHeld.
func Shared(f *os.File) error {
	return lockFile(f, windows.LOCKFILE_FAIL_IMMEDIATELY)
}

func lockFile(f *os.File, flags uint32) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, new(windows.Overlapped))
}
