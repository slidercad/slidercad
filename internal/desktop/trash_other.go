//go:build !server && !windows && (!darwin || !cgo) && (!linux || !cgo || gtk3 || purego)

package desktop

import (
	"errors"

	"github.com/slidercad/slidercad/internal/server"
	"github.com/wailsapp/wails/v3/pkg/application"
)

// noTrash stands in where the build has no way to reach the system's trash. It deletes nothing.
type noTrash struct{}

func newTrash(*application.WebviewWindow) server.DesktopTrash { return noTrash{} }

func (noTrash) MoveToTrash(string) error {
	return errors.New("this build of SliderCAD cannot reach the Trash")
}
