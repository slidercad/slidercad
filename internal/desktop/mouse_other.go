//go:build (!linux || !cgo || gtk3 || purego) && !server

package desktop

import "github.com/wailsapp/wails/v3/pkg/application"

// The webviews on Windows and macOS are left to report a mouse's back and forward buttons themselves.
func forwardMouseNavigation(_ *application.WebviewWindow) {}
