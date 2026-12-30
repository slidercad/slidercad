//go:build !server

package desktop

const (
	desktopAppName     = "slidercad"
	desktopDisplayName = "SliderCAD"

	devDesktopAppName     = "slidercad-dev"
	devDesktopDisplayName = "SliderCAD (Dev)"
)

// identity is what the operating system knows the app by.
type identity struct {
	// displayName is the app's name as people read it. Wails also derives the Linux application ID from it.
	displayName string
	// appName is the Linux program name, which is also the name of the .desktop file and its icon.
	appName string
	iconPNG []byte
}

// desktopIdentity returns the app's identity. Dev mode has one of its own, so that a dev window has an
// orange icon and is not grouped with an installed SliderCAD in the taskbar.
func desktopIdentity(devMode bool, iconPNG []byte) identity {
	if devMode {
		return identity{displayName: devDesktopDisplayName, appName: devDesktopAppName, iconPNG: devIconPNG(iconPNG)}
	}
	return identity{displayName: desktopDisplayName, appName: desktopAppName, iconPNG: iconPNG}
}
