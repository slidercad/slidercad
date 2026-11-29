//go:build linux && !server

package main

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"
)

const (
	managedDesktopHeader = "# Managed by SliderCAD\n"
	desktopAppName       = "slidercad"
)

// ensureDesktopIcon ensures a user-local .desktop file and PNG icon exist so
// Wayland compositors resolve the SliderCAD app icon for dev and standalone
// binary runs without requiring a system package installation.
func ensureDesktopIcon(iconPNG []byte) {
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

	if err := ensureDesktopIconIn(iconPNG, exePath, dataHome, dataDirs); err != nil {
		log.Printf("slidercad: failed to ensure Linux desktop icon: %v", err)
	}
}

func ensureDesktopIconIn(iconPNG []byte, exePath, dataHome, dataDirs string) error {
	if len(iconPNG) == 0 || dataHome == "" {
		return nil
	}

	cleanDataHome := filepath.Clean(dataHome)
	userDesktopPath := filepath.Join(cleanDataHome, "applications", desktopAppName+".desktop")

	if hasSystemDesktopEntry(dataDirs, cleanDataHome) {
		if existing, err := os.ReadFile(userDesktopPath); err == nil && bytes.HasPrefix(existing, []byte(managedDesktopHeader)) {
			if err := os.Remove(userDesktopPath); err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("remove shadowed desktop file: %w", err)
			}
		}
		return nil
	}

	iconPath := filepath.Join(cleanDataHome, "icons", "hicolor", "512x512", "apps", desktopAppName+".png")
	if err := atomicWriteFileIfChanged(iconPath, iconPNG, 0o644); err != nil {
		return fmt.Errorf("write desktop icon: %w", err)
	}

	if existing, err := os.ReadFile(userDesktopPath); err == nil && !bytes.HasPrefix(existing, []byte(managedDesktopHeader)) {
		return nil
	} else if err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("read desktop file: %w", err)
	}

	desktopContent := fmt.Sprintf(
		"%s[Desktop Entry]\nType=Application\nName=SliderCAD\nComment=Local-first parametric 3D CAD studio for build123d\nExec=%s\nIcon=%s\nStartupWMClass=%s\nCategories=Development;Graphics;3DGraphics;\nTerminal=false\nNoDisplay=true\n",
		managedDesktopHeader,
		formatDesktopExec(exePath),
		iconPath,
		desktopAppName,
	)

	if err := atomicWriteFileIfChanged(userDesktopPath, []byte(desktopContent), 0o644); err != nil {
		return fmt.Errorf("write desktop file: %w", err)
	}
	return nil
}

func hasSystemDesktopEntry(dataDirs, cleanDataHome string) bool {
	for _, dir := range strings.Split(dataDirs, ":") {
		if dir == "" || !filepath.IsAbs(dir) {
			continue
		}
		cleanDir := filepath.Clean(dir)
		if cleanDir == cleanDataHome {
			continue
		}
		candidate := filepath.Join(cleanDir, "applications", desktopAppName+".desktop")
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

func atomicWriteFileIfChanged(path string, data []byte, perm os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create directory %s: %w", dir, err)
	}

	tmp, err := os.CreateTemp(dir, ".tmp-*")
	if err != nil {
		return fmt.Errorf("create temp file: %w", err)
	}
	tmpPath := tmp.Name()
	cleanup := func() {
		_ = tmp.Close()
		_ = os.Remove(tmpPath)
	}

	if _, err := tmp.Write(data); err != nil {
		cleanup()
		return fmt.Errorf("write temp file: %w", err)
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("close temp file: %w", err)
	}
	if err := os.Chmod(tmpPath, perm); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("chmod temp file: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		_ = os.Remove(tmpPath)
		return fmt.Errorf("rename temp file: %w", err)
	}
	return nil
}
