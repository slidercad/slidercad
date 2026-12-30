//go:build !production && !server

package desktop

import (
	"bytes"
	"image/color"
	"testing"
)

func TestIsDevMode(t *testing.T) {
	for url, want := range map[string]bool{
		"":                      false,
		"  \t":                  false,
		"http://localhost:9245": true,
	} {
		t.Setenv("FRONTEND_DEVSERVER_URL", url)
		if got := isDevMode(); got != want {
			t.Errorf("isDevMode() with FRONTEND_DEVSERVER_URL=%q = %v, want %v", url, got, want)
		}
	}
}

func TestDesktopIdentity(t *testing.T) {
	icon := encodePNG(t, brandBlue)

	release := desktopIdentity(false, icon)
	if release.displayName != "SliderCAD" || release.appName != "slidercad" || release.applicationID != "" || !bytes.Equal(release.iconPNG, icon) {
		t.Errorf("release identity = %q, %q, %q, icon unchanged: %v",
			release.displayName, release.appName, release.applicationID, bytes.Equal(release.iconPNG, icon))
	}

	dev := desktopIdentity(true, icon)
	if dev.displayName != "SliderCAD (Dev)" || dev.appName != "com.slidercad.app.dev" || dev.applicationID != "com.slidercad.app.dev" {
		t.Errorf("dev identity = %q, %q, %q", dev.displayName, dev.appName, dev.applicationID)
	}
	if got := nrgbaAt(decodePNG(t, dev.iconPNG), 0, 0); got != (color.NRGBA{R: 251, G: 141, B: 52, A: 255}) {
		t.Errorf("dev icon colour = %v, want orange", got)
	}
}
