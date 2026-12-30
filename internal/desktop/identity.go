//go:build !server

package desktop

const (
	desktopAppName     = "slidercad"
	desktopDisplayName = "SliderCAD"

	// Reverse-DNS ID shared by Linux GTK ApplicationID, ProgramName, .desktop file, and icon name
	// so GTK4/Wayland compositors match the dev entry directly instead of falling back to the
	// release binary's slidercad.desktop.
	devDesktopAppName     = "com.slidercad.app.dev"
	devDesktopDisplayName = "SliderCAD (Dev)"
)

// identity is what the operating system knows the app by.
type identity struct {
	// displayName is the app's name as people read it.
	displayName string
	// appName is the Linux program name, which is also the name of the .desktop file and its icon.
	appName string
	// applicationID overrides the Linux GTK/D-Bus application ID when non-empty so it matches appName.
	applicationID string
	iconPNG       []byte
}

// desktopIdentity returns the app's identity. Dev mode has one of its own, so that a dev window has an
// orange icon and is not grouped with an installed SliderCAD in the taskbar.
func desktopIdentity(devMode bool, iconPNG []byte) identity {
	if devMode {
		return identity{
			displayName:   devDesktopDisplayName,
			appName:       devDesktopAppName,
			applicationID: devDesktopAppName,
			iconPNG:       devIconPNG(iconPNG),
		}
	}
	return identity{displayName: desktopDisplayName, appName: desktopAppName, iconPNG: iconPNG}
}
