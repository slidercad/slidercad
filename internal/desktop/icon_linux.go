//go:build linux && !server

package desktop

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

const managedDesktopHeader = "# Managed by SliderCAD\n"

// ensureDesktopIcon ensures a user-local .desktop file and PNG icon exist so
// Wayland compositors resolve the SliderCAD app icon for dev and standalone
// binary runs without requiring a system package installation. desktopName names
// both files and is the window class they match; displayName is the app's name.
func ensureDesktopIcon(iconPNG []byte, desktopName, displayName string) {
	dataHome := os.Getenv("XDG_DATA_HOME")
	if dataHome == "" || !filepath.IsAbs(dataHome) {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return
		}
		dataHome = filepath.Join(home, ".local", "share")
	}

	dataDirs := os.Getenv("XDG_DATA_DIRS")
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}

	exePath, err := os.Executable()
	if err != nil || exePath == "" {
		exePath = desktopAppName
	}

	if err := ensureDesktopIconIn(iconPNG, desktopName, displayName, exePath, dataHome, dataDirs); err != nil {
		log.Printf("slidercad: failed to ensure Linux desktop icon: %v", err)
	}
}

func ensureDesktopIconIn(iconPNG []byte, desktopName, displayName, exePath, dataHome, dataDirs string) error {
	if len(iconPNG) == 0 || dataHome == "" {
		return nil
	}

	cleanDataHome := filepath.Clean(dataHome)
	userDesktopPath := filepath.Join(cleanDataHome, "applications", desktopName+".desktop")

	if hasSystemDesktopEntry(dataDirs, cleanDataHome, desktopName) {
		if existing, err := os.ReadFile(userDesktopPath); err == nil && bytes.HasPrefix(existing, []byte(managedDesktopHeader)) {
			if err := os.Remove(userDesktopPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove shadowed desktop file: %w", err)
			}
		}
		return nil
	}

	iconPath := filepath.Join(cleanDataHome, "icons", "hicolor", "512x512", "apps", desktopName+".png")
	if err := fsutil.WriteFileAtomicIfChanged(iconPath, iconPNG, 0o644); err != nil {
		return fmt.Errorf("write desktop icon: %w", err)
	}

	if existing, err := os.ReadFile(userDesktopPath); err == nil && !bytes.HasPrefix(existing, []byte(managedDesktopHeader)) {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read desktop file: %w", err)
	}

	desktopContent := fmt.Sprintf(
		"%s[Desktop Entry]\nType=Application\nName=%s\nComment=Local-first parametric 3D CAD studio for build123d\nExec=%s\nIcon=%s\nStartupWMClass=%s\nCategories=Development;Graphics;3DGraphics;\nTerminal=false\nNoDisplay=true\n",
		managedDesktopHeader,
		displayName,
		formatDesktopExec(exePath),
		iconPath,
		desktopName,
	)

	if err := fsutil.WriteFileAtomicIfChanged(userDesktopPath, []byte(desktopContent), 0o644); err != nil {
		return fmt.Errorf("write desktop file: %w", err)
	}
	return nil
}

func hasSystemDesktopEntry(dataDirs, cleanDataHome, desktopName string) bool {
	for _, dir := range strings.Split(dataDirs, ":") {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if cleanDir == cleanDataHome {
			continue
		}
		candidate := filepath.Join(cleanDir, "applications", desktopName+".desktop")
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return true
		}
	}
	return false
}

// formatDesktopExec formats an executable path for the Freedesktop Desktop Entry Exec key.
func formatDesktopExec(exe string) string {
	const reserved = " \t\n\"'\\><~|&;$*?#()`"
	if !strings.ContainsAny(exe, reserved) {
		return exe
	}
	var b strings.Builder
	b.Grow(len(exe) + 2)
	b.WriteByte('"')
	for i := 0; i < len(exe); i++ {
		switch exe[i] {
		case '\\', '"', '$', '`':
			b.WriteByte('\\')
		}
		b.WriteByte(exe[i])
	}
	b.WriteByte('"')
	return b.String()
}
