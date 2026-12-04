//go:build windows && !server

package desktop

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

const wmNCLButtonDown = 0x00A1

var (
	winUser32                = windows.NewLazySystemDLL("user32.dll")
	winProcGetForegroundHwnd = winUser32.NewProc("GetForegroundWindow")
)

func getForegroundWindow() uintptr {
	ret, _, _ := winProcGetForegroundHwnd.Call()
	return ret
}

// shouldSuppressInactiveSyntheticNCClick reports whether msg is a synthetic
// non-client button-down (lParam == 0, as posted by Wails' wails:drag / wails:resize
// handlers) arriving while hwnd is not the active foreground window. Allowing such
// messages on an inactive window causes Windows to block focus stealing and flash
// the taskbar icon.
func shouldSuppressInactiveSyntheticNCClick(msg uint32, lParam, hwnd, fgHwnd uintptr) bool {
	return msg == wmNCLButtonDown && lParam == 0 && hwnd != 0 && fgHwnd != hwnd
}

func configureWindowsOptions(opts *application.Options) {
	if opts == nil {
		return
	}
	prevInterceptor := opts.Windows.WndProcInterceptor
	opts.Windows.WndProcInterceptor = func(hwnd uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool) {
		if shouldSuppressInactiveSyntheticNCClick(msg, lParam, hwnd, getForegroundWindow()) {
			return 0, true
		}
		if prevInterceptor != nil {
			return prevInterceptor(hwnd, msg, wParam, lParam)
		}
		return 0, false
	}
}
