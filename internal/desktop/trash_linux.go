//go:build linux && cgo && !gtk3 && !purego && !server

package desktop

/*
#cgo pkg-config: gio-2.0
#include <gio/gio.h>
#include <stdlib.h>

// Returns NULL once the file is in the trash, else why it is not, which the caller frees with g_free.
static char *move_to_trash(const char *path) {
	GFile *file = g_file_new_for_path(path);
	GError *error = NULL;
	char *reason = NULL;
	if (!g_file_trash(file, NULL, &error)) {
		reason = g_strdup(error->message);
		g_error_free(error);
	}
	g_object_unref(file);
	return reason;
}
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/slidercad/slidercad/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// gioTrash is the freedesktop.org Trash, by way of GIO, which refuses where a drive has none.
type gioTrash struct{}

func newTrash(*application.WebviewWindow) server.DesktopTrash { return gioTrash{} }

func (gioTrash) MoveToTrash(path string) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	reason := C.move_to_trash(cPath)
	if reason == nil {
		return nil
	}
	defer C.g_free(C.gpointer(reason))
	return errors.New(C.GoString(reason))
}
