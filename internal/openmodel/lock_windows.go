//go:build windows

package openmodel

import (
	"os"

	"golang.org/x/sys/windows"
)

// errHeld is returned when another process holds the lock.
var errHeld = windows.ERROR_LOCK_VIOLATION

// lockExclusive takes the lock an app holds while it runs, waiting for it if wait is set.
func lockExclusive(f *os.File, wait bool) error {
	flags := uint32(windows.LOCKFILE_EXCLUSIVE_LOCK)
	if !wait {
		flags |= windows.LOCKFILE_FAIL_IMMEDIATELY
	}
	return lockFile(f, flags)
}

func lockShared(f *os.File) error {
	return lockFile(f, windows.LOCKFILE_FAIL_IMMEDIATELY)
}

func lockFile(f *os.File, flags uint32) error {
	return windows.LockFileEx(windows.Handle(f.Fd()), flags, 0, 1, 0, new(windows.Overlapped))
}
