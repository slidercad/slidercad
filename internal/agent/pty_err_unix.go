//go:build !windows

package agent

import (
	"errors"
	"syscall"
)

// isHangup reports whether reading a terminal failed because the last program in it has gone.
func isHangup(err error) bool { return errors.Is(err, syscall.EIO) }
