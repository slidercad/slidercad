//go:build linux && !server

package desktop

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestEnsureDesktopIconFreshInstall(t *testing.T) {
	dataHome := t.TempDir()
	sysDir := t.TempDir()
	iconBytes := []byte("fake-png-data")
	exePath := "/opt/slidercad/bin/slidercad"

	if err := ensureDesktopIconIn(iconBytes, exePath, dataHome, sysDir); err != nil {
		t.Fatalf("ensureDesktopIconIn failed: %v", err)
	}

	iconPath := filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps", "slidercad.png")
	gotIcon, err := os.ReadFile(iconPath)
	if err != nil {
		t.Fatalf("read icon: %v", err)
	}
	if string(gotIcon) != string(iconBytes) {
		t.Fatalf("icon content = %q, want %q", gotIcon, iconBytes)
	}

	desktopPath := filepath.Join(dataHome, "applications", "slidercad.desktop")
	gotDesktop, err := os.ReadFile(desktopPath)
	if err != nil {
		t.Fatalf("read desktop file: %v", err)
	}
	content := string(gotDesktop)
	for _, want := range []string{
		managedDesktopHeader,
		"Name=SliderCAD\n",
		"Exec=/opt/slidercad/bin/slidercad\n",
		"Icon=" + iconPath + "\n",
		"StartupWMClass=slidercad\n",
		"NoDisplay=true\n",
	} {
		if !strings.Contains(content, want) {
			t.Errorf("desktop file missing %q; got:\n%s", want, content)
		}
	}
}

func TestEnsureDesktopIconIdempotent(t *testing.T) {
	dataHome := t.TempDir()
	sysDir := t.TempDir()
	iconBytes := []byte("fake-png-data")
	exePath := "/usr/local/bin/slidercad"

	if err := ensureDesktopIconIn(iconBytes, exePath, dataHome, sysDir); err != nil {
		t.Fatalf("first ensureDesktopIconIn failed: %v", err)
	}

	iconPath := filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps", "slidercad.png")
	desktopPath := filepath.Join(dataHome, "applications", "slidercad.desktop")

	past := time.Now().Add(-10 * time.Second).Truncate(time.Second)
	if err := os.Chtimes(iconPath, past, past); err != nil {
		t.Fatalf("chtimes icon: %v", err)
	}
	if err := os.Chtimes(desktopPath, past, past); err != nil {
		t.Fatalf("chtimes desktop: %v", err)
	}

	if err := ensureDesktopIconIn(iconBytes, exePath, dataHome, sysDir); err != nil {
		t.Fatalf("second ensureDesktopIconIn failed: %v", err)
	}

	iconInfo, err := os.Stat(iconPath)
	if err != nil {
		t.Fatalf("stat icon: %v", err)
	}
	if !iconInfo.ModTime().Equal(past) {
		t.Errorf("icon was rewritten on idempotent call: mtime = %v, want %v", iconInfo.ModTime(), past)
	}

	desktopInfo, err := os.Stat(desktopPath)
	if err != nil {
		t.Fatalf("stat desktop: %v", err)
	}
	if !desktopInfo.ModTime().Equal(past) {
		t.Errorf("desktop file was rewritten on idempotent call: mtime = %v, want %v", desktopInfo.ModTime(), past)
	}
}

func TestEnsureDesktopIconExecWithSpaces(t *testing.T) {
	dataHome := t.TempDir()
	sysDir := t.TempDir()
	iconBytes := []byte("fake-png-data")
	exePath := `/tmp/my "slider" cad/slidercad`

	if err := ensureDesktopIconIn(iconBytes, exePath, dataHome, sysDir); err != nil {
		t.Fatalf("ensureDesktopIconIn failed: %v", err)
	}

	desktopPath := filepath.Join(dataHome, "applications", "slidercad.desktop")
	gotDesktop, err := os.ReadFile(desktopPath)
	if err != nil {
		t.Fatalf("read desktop file: %v", err)
	}
	wantLine := `Exec="/tmp/my \"slider\" cad/slidercad"` + "\n"
	if !strings.Contains(string(gotDesktop), wantLine) {
		t.Errorf("desktop file missing %q; got:\n%s", wantLine, string(gotDesktop))
	}
}

func TestEnsureDesktopIconPreservesCustomDesktopFile(t *testing.T) {
	dataHome := t.TempDir()
	sysDir := t.TempDir()
	appsDir := filepath.Join(dataHome, "applications")
	if err := os.MkdirAll(appsDir, 0o755); err != nil {
		t.Fatalf("mkdir applications: %v", err)
	}
	customContent := "[Desktop Entry]\nName=Custom SliderCAD\nExec=/custom/slidercad\n"
	desktopPath := filepath.Join(appsDir, "slidercad.desktop")
	if err := os.WriteFile(desktopPath, []byte(customContent), 0o644); err != nil {
		t.Fatalf("write custom desktop: %v", err)
	}

	iconBytes := []byte("fake-png-data")
	if err := ensureDesktopIconIn(iconBytes, "/other/slidercad", dataHome, sysDir); err != nil {
		t.Fatalf("ensureDesktopIconIn failed: %v", err)
	}

	gotDesktop, err := os.ReadFile(desktopPath)
	if err != nil {
		t.Fatalf("read desktop: %v", err)
	}
	if string(gotDesktop) != customContent {
		t.Errorf("custom desktop file was modified:\ngot:  %q\nwant: %q", string(gotDesktop), customContent)
	}

	iconPath := filepath.Join(dataHome, "icons", "hicolor", "512x512", "apps", "slidercad.png")
	if _, err := os.Stat(iconPath); err != nil {
		t.Errorf("expected icon file to still be ensured: %v", err)
	}
}

func TestEnsureDesktopIconSkipsAndCleansWhenSystemDesktopExists(t *testing.T) {
	dataHome := t.TempDir()
	sysDir := t.TempDir()
	sysAppsDir := filepath.Join(sysDir, "applications")
	if err := os.MkdirAll(sysAppsDir, 0o755); err != nil {
		t.Fatalf("mkdir sys apps: %v", err)
	}
	if err := os.WriteFile(filepath.Join(sysAppsDir, "slidercad.desktop"), []byte("[Desktop Entry]\nName=SliderCAD\n"), 0o644); err != nil {
		t.Fatalf("write sys desktop: %v", err)
	}

	// Managed user desktop file should be removed when system package is present.
	userAppsDir := filepath.Join(dataHome, "applications")
	if err := os.MkdirAll(userAppsDir, 0o755); err != nil {
		t.Fatalf("mkdir user apps: %v", err)
	}
	userDesktopPath := filepath.Join(userAppsDir, "slidercad.desktop")
	if err := os.WriteFile(userDesktopPath, []byte(managedDesktopHeader+"[Desktop Entry]\nName=SliderCAD\n"), 0o644); err != nil {
		t.Fatalf("write managed user desktop: %v", err)
	}

	if err := ensureDesktopIconIn([]byte("fake-png-data"), "/tmp/slidercad", dataHome, sysDir); err != nil {
		t.Fatalf("ensureDesktopIconIn failed: %v", err)
	}

	if _, err := os.Stat(userDesktopPath); !os.IsNotExist(err) {
		t.Errorf("expected managed user desktop file to be removed, stat err = %v", err)
	}

	// Unmanaged user desktop file should be left untouched even when system package is present.
	customContent := "[Desktop Entry]\nName=Custom\n"
	if err := os.WriteFile(userDesktopPath, []byte(customContent), 0o644); err != nil {
		t.Fatalf("write custom user desktop: %v", err)
	}
	if err := ensureDesktopIconIn([]byte("fake-png-data"), "/tmp/slidercad", dataHome, sysDir); err != nil {
		t.Fatalf("ensureDesktopIconIn failed: %v", err)
	}
	got, err := os.ReadFile(userDesktopPath)
	if err != nil {
		t.Fatalf("read custom user desktop: %v", err)
	}
	if string(got) != customContent {
		t.Errorf("unmanaged user desktop file was modified: %q", string(got))
	}
}
