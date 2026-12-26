//go:build !windows

// Package filelock locks files between processes. The system releases a lock however its holder
// ends, so a locked file says that whoever made it is still running.
package filelock

import (
	"errors"
	"os"
	"syscall"
)

// ErrHeld is returned when another process holds the lock.
var ErrHeld error = syscall.EWOULDBLOCK

// Exclusive takes the only lock on f, waiting for it if wait is set.
func Exclusive(f *os.File, wait bool) error {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	return flock(f, how)
}

// Shared takes a lock on f that others can share, or fails at once with ErrHeld.
func Shared(f *os.File) error {
	return flock(f, syscall.LOCK_SH|syscall.LOCK_NB)
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
