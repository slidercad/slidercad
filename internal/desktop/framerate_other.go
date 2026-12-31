//go:build (!linux || !cgo || gtk3 || purego) && !server

package desktop

// Only WebKitGTK needs its frame rate raised.
func uncapFrameRate() {}
