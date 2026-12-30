//go:build production && !server

package desktop

// isDevMode is always false in production builds, whatever the environment says.
func isDevMode() bool { return false }
