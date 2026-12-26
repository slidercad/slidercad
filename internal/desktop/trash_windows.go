//go:build windows && !server

package desktop

import (
	"errors"
	"fmt"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"github.com/slidercad/slidercad/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
)

var procSHFileOperation = windows.NewLazySystemDLL("shell32.dll").NewProc("SHFileOperationW")

// From shellapi.h.
const (
	foDelete = 0x3

	fofSilent         = 0x4
	fofNoConfirmation = 0x10
	fofAllowUndo      = 0x40 // to the Recycle Bin
	fofNoErrorUI      = 0x400
	// Where Windows would delete for good instead (a drive with no Recycle Bin, or an item too
	// big for it), it asks the user first, despite fofNoConfirmation.
	fofWantNukeWarning = 0x4000
)

// shFileOpStruct is SHFILEOPSTRUCTW as 64-bit Windows lays it out.
type shFileOpStruct struct {
	hwnd                 uintptr
	function             uint32
	from                 *uint16
	to                   *uint16
	flags                uint16
	anyOperationsAborted int32
	nameMappings         uintptr
	progressTitle        *uint16
}

// recycleBin is the Windows Recycle Bin. Its window owns the warning Windows may show.
type recycleBin struct {
	window *application.WebviewWindow
}

func newTrash(win *application.WebviewWindow) server.DesktopTrash { return recycleBin{window: win} }

func (b recycleBin) MoveToTrash(path string) error {
	// The shell reads wildcards, and resolves a relative path against whatever the current folder is.
	if !filepath.IsAbs(path) || strings.ContainsAny(path, "*?") {
		return fmt.Errorf("not a full path: %s", path)
	}
	from, err := windows.UTF16FromString(filepath.Clean(path))
	if err != nil {
		return err
	}
	// Network shares and removable drives may have no Recycle Bin, where only the shell's warning
	// would stand between this and a permanent delete.
	if err := requireFixedDrive(&from[0]); err != nil {
		return err
	}
	from = append(from, 0) // a list of paths ends with a second NUL

	// The shell uses COM, which belongs to a thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	const alreadyInitialised = syscall.Errno(1) // S_FALSE
	err = windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED|windows.COINIT_DISABLE_OLE1DDE)
	if err == nil || errors.Is(err, alreadyInitialised) {
		defer windows.CoUninitialize()
	}

	op := shFileOpStruct{
		function: foDelete,
		from:     &from[0],
		flags:    fofAllowUndo | fofNoConfirmation | fofNoErrorUI | fofSilent | fofWantNukeWarning,
	}
	if b.window != nil {
		op.hwnd = uintptr(b.window.NativeWindow())
	}
	result, _, _ := procSHFileOperation.Call(uintptr(unsafe.Pointer(&op)))
	switch {
	case result != 0:
		// Its own codes, not GetLastError's.
		return fmt.Errorf("Windows error 0x%X. Something may be using the folder", result)
	case op.anyOperationsAborted != 0:
		return errors.New("Windows stopped before it was moved")
	}
	return nil
}

func requireFixedDrive(path *uint16) error {
	root := make([]uint16, windows.MAX_PATH+1)
	if err := windows.GetVolumePathName(path, &root[0], uint32(len(root))); err != nil {
		return fmt.Errorf("could not tell which drive it is on: %w", err)
	}
	if windows.GetDriveType(&root[0]) != windows.DRIVE_FIXED {
		return errors.New("it is on a network or removable drive, which may have no Recycle Bin")
	}
	return nil
}
