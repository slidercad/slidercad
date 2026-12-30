//go:build linux && !server

package desktop

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

const managedDesktopHeader = "# Managed by SliderCAD\n"

type desktopIconResult struct {
	hicolorDir     string
	iconPath       string
	iconWritten    bool
	desktopWritten bool
}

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

	res, err := ensureDesktopIconIn(iconPNG, desktopName, displayName, exePath, dataHome, dataDirs)
	if err != nil {
		log.Printf("slidercad: failed to ensure Linux desktop icon: %v", err)
		return
	}
	refreshDesktopCaches(res)
}

func ensureDesktopIconIn(iconPNG []byte, desktopName, displayName, exePath, dataHome, dataDirs string) (desktopIconResult, error) {
	var res desktopIconResult
	if len(iconPNG) == 0 || dataHome == "" {
		return res, nil
	}

	cleanDataHome := filepath.Clean(dataHome)
	userDesktopPath := filepath.Join(cleanDataHome, "applications", desktopName+".desktop")

	if hasSystemDesktopEntry(dataDirs, cleanDataHome, desktopName) {
		if existing, err := os.ReadFile(userDesktopPath); err == nil && bytes.HasPrefix(existing, []byte(managedDesktopHeader)) {
			if err := os.Remove(userDesktopPath); err != nil && !os.IsNotExist(err) {
				return res, fmt.Errorf("remove shadowed desktop file: %w", err)
			}
			res.desktopWritten = true
		}
		return res, nil
	}

	hicolorDir := filepath.Join(cleanDataHome, "icons", "hicolor")
	iconPath := filepath.Join(hicolorDir, "512x512", "apps", desktopName+".png")
	res.hicolorDir = hicolorDir
	res.iconPath = iconPath

	iconWritten, err := writeFileIfChanged(iconPath, iconPNG)
	if err != nil {
		return res, fmt.Errorf("write desktop icon: %w", err)
	}
	res.iconWritten = iconWritten

	if existing, err := os.ReadFile(userDesktopPath); err == nil && !bytes.HasPrefix(existing, []byte(managedDesktopHeader)) {
		return res, nil
	} else if err != nil && !os.IsNotExist(err) {
		return res, fmt.Errorf("read desktop file: %w", err)
	}

	desktopContent := fmt.Sprintf(
		"%s[Desktop Entry]\nType=Application\nName=%s\nComment=Local-first parametric 3D CAD studio for build123d\nExec=%s\nIcon=%s\nStartupWMClass=%s\nCategories=Development;Graphics;3DGraphics;\nTerminal=false\nNoDisplay=true\n",
		managedDesktopHeader,
		displayName,
		formatDesktopExec(exePath),
		iconPath,
		desktopName,
	)

	desktopWritten, err := writeFileIfChanged(userDesktopPath, []byte(desktopContent))
	if err != nil {
		return res, fmt.Errorf("write desktop file: %w", err)
	}
	res.desktopWritten = desktopWritten
	return res, nil
}

func writeFileIfChanged(path string, data []byte) (bool, error) {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return false, nil
	}
	if err := fsutil.WriteFileAtomic(path, data, 0o644); err != nil {
		return false, err
	}
	return true, nil
}

// refreshDesktopCaches updates user icon and desktop-entry caches before the
// window maps so compositors do not miss a newly written icon or .desktop file
// on first launch.
func refreshDesktopCaches(res desktopIconResult) {
	if res.hicolorDir != "" && (res.iconWritten || isIconThemeCacheStale(res.hicolorDir, res.iconPath)) {
		refreshHicolorIconCache(res.hicolorDir)
	}
	if res.desktopWritten {
		runDesktopHelper("kbuildsycoca6")
	}
}

// isIconThemeCacheStale reports whether hicolor/icon-theme.cache exists and is
// older than iconPath, which causes icon loaders to miss the icon.
func isIconThemeCacheStale(hicolorDir, iconPath string) bool {
	cacheInfo, err := os.Stat(filepath.Join(hicolorDir, "icon-theme.cache"))
	if err != nil {
		return false
	}
	iconInfo, err := os.Stat(iconPath)
	if err != nil {
		return false
	}
	return cacheInfo.ModTime().Before(iconInfo.ModTime())
}

func refreshHicolorIconCache(hicolorDir string) {
	if _, err := os.Stat(filepath.Join(hicolorDir, "icon-theme.cache")); err != nil {
		return
	}
	if runDesktopHelper("gtk-update-icon-cache", "-f", "-t", hicolorDir) ||
		runDesktopHelper("gtk4-update-icon-cache", "-f", "-t", hicolorDir) {
		return
	}
	// Fallback: bumping hicolor's mtime past icon-theme.cache invalidates it per the GTK cache spec.
	now := time.Now()
	_ = os.Chtimes(hicolorDir, now, now)
}

func runDesktopHelper(name string, args ...string) bool {
	bin, err := exec.LookPath(name)
	if err != nil {
		return false
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	return exec.CommandContext(ctx, bin, args...).Run() == nil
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
