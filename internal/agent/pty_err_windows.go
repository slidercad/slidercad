//go:build windows

package agent

import (
	"errors"

	"golang.org/x/sys/windows"
)

// isHangup reports whether reading a terminal failed because the last program in it has gone.
func isHangup(err error) bool { return errors.Is(err, windows.ERROR_BROKEN_PIPE) }
