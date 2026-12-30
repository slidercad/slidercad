//go:build windows && !server

package desktop

import (
	"errors"
	"log"
	"sync"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
	"github.com/wailsapp/wails/v3/pkg/w32"
	"golang.org/x/sys/windows"
)

const (
	wmNCLButtonDown = 0x00A1

	devAppUserModelID = "com.slidercad.app.dev"
	devWindowClass    = "SliderCADDev"
)

var (
	winUser32                = windows.NewLazySystemDLL("user32.dll")
	winProcGetForegroundHwnd = winUser32.NewProc("GetForegroundWindow")

	winShell32               = windows.NewLazySystemDLL("shell32.dll")
	winProcSetAppUserModelID = winShell32.NewProc("SetCurrentProcessExplicitAppUserModelID")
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

func configureWindowsOptions(opts *application.Options, devMode bool) {
	opts.Windows.WndProcInterceptor = func(hwnd uintptr, msg uint32, _, lParam uintptr) (uintptr, bool) {
		return 0, shouldSuppressInactiveSyntheticNCClick(msg, lParam, hwnd, getForegroundWindow())
	}
	if devMode {
		setAppUserModelID(devAppUserModelID)
		opts.Windows.WndClass = devWindowClass
	}
}

// setAppUserModelID sets the ID Windows groups this process's windows by in the taskbar. Without it a dev
// window is only grouped with an installed SliderCAD, so a failure is ignored.
func setAppUserModelID(id string) {
	ptr, err := windows.UTF16PtrFromString(id)
	if err != nil || winProcSetAppUserModelID.Find() != nil {
		return
	}
	_, _, _ = winProcSetAppUserModelID.Call(uintptr(unsafe.Pointer(ptr)))
}

// applyDevWindowIcon gives win the dev icon once it is first shown. Wails prefers the icon built into the
// executable to the one in its options, and dev builds have the release icon built in.
func applyDevWindowIcon(win *application.WebviewWindow, iconPNG []byte) {
	var once sync.Once
	win.OnWindowEvent(events.Common.WindowShow, func(*application.WindowEvent) {
		once.Do(func() { setWindowIcons(w32.HWND(win.NativeWindow()), iconPNG) })
	})
}

func setWindowIcons(hwnd w32.HWND, iconPNG []byte) {
	if hwnd == 0 {
		return
	}
	bigIcon, bigErr := w32.CreateLargeHIconFromImage(iconPNG)
	smallIcon, smallErr := w32.CreateSmallHIconFromImage(iconPNG)
	if bigErr != nil || smallErr != nil {
		log.Printf("slidercad: failed to create dev window icons: %v", errors.Join(bigErr, smallErr))
	}
	if bigIcon != 0 {
		w32.SendMessage(hwnd, w32.WM_SETICON, w32.ICON_BIG, uintptr(bigIcon))
	}
	if smallIcon != 0 {
		w32.SendMessage(hwnd, w32.WM_SETICON, w32.ICON_SMALL, uintptr(smallIcon))
	}
}
