//go:build !linux && !server

package desktop

func ensureDesktopIcon(_ []byte, _, _ string) {}
