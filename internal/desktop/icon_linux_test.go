//go:build linux && !server

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const testIcon = "fake-png-data"

func ensureIcon(t *testing.T, exePath, dataHome, sysDir string) {
	t.Helper()
	ensureIconAs(t, desktopAppName, desktopDisplayName, exePath, dataHome, sysDir)
}

func ensureDevIcon(t *testing.T, dataHome, sysDir string) {
	t.Helper()
	ensureIconAs(t, devDesktopAppName, devDesktopDisplayName, "/tmp/slidercad", dataHome, sysDir)
}

func ensureIconAs(t *testing.T, desktopName, displayName, exePath, dataHome, sysDir string) desktopIconResult {
	t.Helper()
	res, err := ensureDesktopIconIn([]byte(testIcon), desktopName, displayName, exePath, dataHome, sysDir)
	if err != nil {
		t.Fatalf("ensureDesktopIconIn failed: %v", err)
	}
	return res
}

func desktopFile(dataDir string) string { return desktopFileNamed(dataDir, "slidercad") }

func devDesktopFile(dataDir string) string { return desktopFileNamed(dataDir, devDesktopAppName) }

func desktopFileNamed(dataDir, name string) string {
	return filepath.Join(dataDir, "applications", name+".desktop")
}

func iconFile(dataDir string) string { return iconFileNamed(dataDir, "slidercad") }

func devIconFile(dataDir string) string { return iconFileNamed(dataDir, devDesktopAppName) }

func iconFileNamed(dataDir, name string) string {
	return filepath.Join(dataDir, "icons", "hicolor", "512x512", "apps", name+".png")
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureDesktopIconFreshInstall(t *testing.T) {
	dataHome := t.TempDir()
	ensureIcon(t, "/opt/slidercad/bin/slidercad", dataHome, t.TempDir())

	if got := readFile(t, iconFile(dataHome)); got != testIcon {
		t.Fatalf("icon content = %q, want %q", got, testIcon)
	}
	content := readFile(t, desktopFile(dataHome))
	for _, want := range []string{
		managedDesktopHeader,
		"Name=SliderCAD\n",
		"Exec=/opt/slidercad/bin/slidercad\n",
		"Icon=" + iconFile(dataHome) + "\n",
		"StartupWMClass=slidercad\n",
		"NoDisplay=true\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("desktop file missing %q; got:\n%s", want, content)
		}
	}
}

func TestEnsureDesktopIconIdempotent(t *testing.T) {
	dataHome, sysDir := t.TempDir(), t.TempDir()
	const exePath = "/usr/local/bin/slidercad"
	ensureIcon(t, exePath, dataHome, sysDir)

	past := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	written := []string{iconFile(dataHome), desktopFile(dataHome)}
	for _, path := range written {
		if err := os.Chtimes(path, past, past); err != nil {
			t.Fatal(err)
		}
	}
	ensureIcon(t, exePath, dataHome, sysDir)

	for _, path := range written {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if !info.ModTime().Equal(past) {
			t.Errorf("%s was rewritten on idempotent call: mtime = %v, want %v", path, info.ModTime(), past)
		}
	}
}

func TestEnsureDesktopIconExecWithSpaces(t *testing.T) {
	dataHome := t.TempDir()
	ensureIcon(t, `/tmp/my "slider" cad/slidercad`, dataHome, t.TempDir())

	wantLine := `Exec="/tmp/my \"slider\" cad/slidercad"` + "\n"
	if got := readFile(t, desktopFile(dataHome)); !strings.Contains(got, wantLine) {
		t.Errorf("desktop file missing %q; got:\n%s", wantLine, got)
	}
}

func TestEnsureDesktopIconPreservesCustomDesktopFile(t *testing.T) {
	dataHome := t.TempDir()
	const custom = "[Desktop Entry]\nName=Custom SliderCAD\nExec=/custom/slidercad\n"
	writeFile(t, desktopFile(dataHome), custom)
	ensureIcon(t, "/other/slidercad", dataHome, t.TempDir())

	if got := readFile(t, desktopFile(dataHome)); got != custom {
		t.Errorf("custom desktop file was modified:\ngot:  %q\nwant: %q", got, custom)
	}
	if _, err := os.Stat(iconFile(dataHome)); err != nil {
		t.Errorf("expected icon file to still be ensured: %v", err)
	}
}

func TestEnsureDesktopIconSkipsAndCleansWhenSystemDesktopExists(t *testing.T) {
	dataHome, sysDir := t.TempDir(), t.TempDir()
	writeFile(t, desktopFile(sysDir), "[Desktop Entry]\nName=SliderCAD\n")

	// A user desktop file SliderCAD manages should be removed when a system package is present.
	writeFile(t, desktopFile(dataHome), managedDesktopHeader+"[Desktop Entry]\nName=SliderCAD\n")
	ensureIcon(t, "/tmp/slidercad", dataHome, sysDir)
	if _, err := os.Stat(desktopFile(dataHome)); !os.IsNotExist(err) {
		t.Errorf("expected managed user desktop file to be removed, stat err = %v", err)
	}

	// One it does not manage should be left untouched even then.
	const custom = "[Desktop Entry]\nName=Custom\n"
	writeFile(t, desktopFile(dataHome), custom)
	ensureIcon(t, "/tmp/slidercad", dataHome, sysDir)
	if got := readFile(t, desktopFile(dataHome)); got != custom {
		t.Errorf("unmanaged user desktop file was modified: %q", got)
	}
}

func TestEnsureDesktopIconDevIdentity(t *testing.T) {
	dataHome := t.TempDir()
	ensureDevIcon(t, dataHome, t.TempDir())

	if got := readFile(t, devIconFile(dataHome)); got != testIcon {
		t.Fatalf("icon content = %q, want %q", got, testIcon)
	}
	content := readFile(t, devDesktopFile(dataHome))
	for _, want := range []string{
		managedDesktopHeader,
		"Name=SliderCAD (Dev)\n",
		"Icon=" + devIconFile(dataHome) + "\n",
		"StartupWMClass=" + devDesktopAppName + "\n",
		"NoDisplay=true\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("desktop file missing %q; got:\n%s", want, content)
		}
	}
	if _, err := os.Stat(desktopFile(dataHome)); !os.IsNotExist(err) {
		t.Errorf("dev mode touched the release desktop file, stat err = %v", err)
	}
}

func TestEnsureDesktopIconDevIgnoresSystemRelease(t *testing.T) {
	dataHome, sysDir := t.TempDir(), t.TempDir()
	writeFile(t, desktopFile(sysDir), "[Desktop Entry]\nName=SliderCAD\n")

	// The second run must not clean up what the first wrote.
	for range 2 {
		ensureDevIcon(t, dataHome, sysDir)
		for _, path := range []string{devDesktopFile(dataHome), devIconFile(dataHome)} {
			if _, err := os.Stat(path); err != nil {
				t.Errorf("an installed release blocked %s: %v", path, err)
			}
		}
	}
}

func TestEnsureDesktopIconDevCleansWhenSystemDevDesktopExists(t *testing.T) {
	dataHome, sysDir := t.TempDir(), t.TempDir()
	writeFile(t, devDesktopFile(sysDir), "[Desktop Entry]\nName=SliderCAD (Dev)\n")
	writeFile(t, devDesktopFile(dataHome), managedDesktopHeader+"[Desktop Entry]\nName=SliderCAD (Dev)\n")
	ensureDevIcon(t, dataHome, sysDir)

	for _, path := range []string{devDesktopFile(dataHome), devIconFile(dataHome)} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("expected no %s, stat err = %v", path, err)
		}
	}
}

func TestIsIconThemeCacheStale(t *testing.T) {
	dataHome := t.TempDir()
	res := ensureIconAs(t, devDesktopAppName, devDesktopDisplayName, "/tmp/slidercad", dataHome, t.TempDir())
	if !res.iconWritten || !res.desktopWritten {
		t.Fatalf("first write reported iconWritten=%v desktopWritten=%v, want both true", res.iconWritten, res.desktopWritten)
	}
	res2 := ensureIconAs(t, devDesktopAppName, devDesktopDisplayName, "/tmp/slidercad", dataHome, t.TempDir())
	if res2.iconWritten || res2.desktopWritten {
		t.Fatalf("idempotent write reported iconWritten=%v desktopWritten=%v, want both false", res2.iconWritten, res2.desktopWritten)
	}

	if isIconThemeCacheStale(res.hicolorDir, res.iconPath) {
		t.Fatal("reported stale when icon-theme.cache does not exist")
	}
	cachePath := filepath.Join(res.hicolorDir, "icon-theme.cache")
	writeFile(t, cachePath, "cache")
	older := time.Now().Add(-1 * time.Minute)
	if err := os.Chtimes(cachePath, older, older); err != nil {
		t.Fatal(err)
	}
	if !isIconThemeCacheStale(res.hicolorDir, res.iconPath) {
		t.Fatal("expected stale when icon-theme.cache is older than icon")
	}
	newer := time.Now().Add(1 * time.Minute)
	if err := os.Chtimes(cachePath, newer, newer); err != nil {
		t.Fatal(err)
	}
	if isIconThemeCacheStale(res.hicolorDir, res.iconPath) {
		t.Fatal("expected fresh when icon-theme.cache is newer than icon")
	}
}
