//go:build darwin && cgo && !server

package desktop

/*
#cgo CFLAGS: -x objective-c
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>
#include <string.h>

// Returns NULL once the file is in the Trash, else why it is not, which the caller frees.
static char *move_to_trash(const char *path) {
	@autoreleasepool {
		NSFileManager *manager = [NSFileManager defaultManager];
		NSString *name = [manager stringWithFileSystemRepresentation:path length:strlen(path)];
		NSError *error = nil;
		if ([manager trashItemAtURL:[NSURL fileURLWithPath:name] resultingItemURL:nil error:&error]) {
			return NULL;
		}
		const char *reason = error.localizedDescription.UTF8String;
		return strdup(reason ? reason : "unknown error");
	}
}
*/
import "C"

import (
	"errors"
	"unsafe"

	"github.com/slidercad/slidercad/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// finderTrash is the macOS Trash, which refuses where a volume has none.
type finderTrash struct{}

func newTrash(*application.WebviewWindow) server.DesktopTrash { return finderTrash{} }

func (finderTrash) MoveToTrash(path string) error {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	reason := C.move_to_trash(cPath)
	if reason == nil {
		return nil
	}
	defer C.free(unsafe.Pointer(reason))
	return errors.New(C.GoString(reason))
}
