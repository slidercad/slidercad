// Package desktop holds the platform shells that host the web-portable
// internal/server core: Wails v3 desktop bindings for default builds and
// headless HTTP/SSE wiring under the `server` build tag. It is the only
// package permitted to import Wails.
package desktop

import (
	"io/fs"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/diagnostics"
	"github.com/slidercad/slidercad/internal/server"
)

// Options carries the root package's embedded assets and server wiring into the
// platform-specific application constructors. `//go:embed` cannot reach a parent
// directory, so the frontend bundle and app icon are embedded in the root package
// and passed in here.
type Options struct {
	// Server is the web-portable REST/SSE core the shell serves.
	Server *server.Server
	// Config is the user's settings, for the AI Agent pane. Unused in server builds, which have none.
	Config *config.Store
	// Dialogs is the value returned by NewDialogs, handed back so the shell can
	// finish wiring it to the application it creates. Nil in server builds.
	Dialogs server.DesktopDialogs
	// Assets is the embedded frontend/dist bundle.
	Assets fs.FS
	// Icon is the embedded build/appicon.png. Unused in server builds.
	Icon []byte
	// Diagnostics is this run's log, which also takes what Wails reports.
	Diagnostics *diagnostics.Diagnostics
}
