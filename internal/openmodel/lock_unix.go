//go:build !windows

package openmodel

import (
	"errors"
	"os"
	"syscall"
)

// errHeld is returned when another process holds the lock.
var errHeld = syscall.EWOULDBLOCK

// lockExclusive takes the lock an app holds while it runs, waiting for it if wait is set.
func lockExclusive(f *os.File, wait bool) error {
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	return flock(f, how)
}

func lockShared(f *os.File) error {
	return flock(f, syscall.LOCK_SH|syscall.LOCK_NB)
}

func flock(f *os.File, how int) error {
	for {
		if err := syscall.Flock(int(f.Fd()), how); !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}
