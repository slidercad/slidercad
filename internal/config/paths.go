package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// ExpandPath expands a leading "~" to the user's home directory and cleans the path.
func ExpandPath(p string) string {
	trimmed := strings.TrimSpace(p)
	if trimmed == "" {
		return ""
	}
	if trimmed == "~" || strings.HasPrefix(trimmed, "~/") || strings.HasPrefix(trimmed, `~\`) {
		if home, err := os.UserHomeDir(); err == nil && home != "" {
			if trimmed == "~" {
				trimmed = home
			} else {
				trimmed = filepath.Join(home, trimmed[2:])
			}
		}
	}
	return filepath.Clean(trimmed)
}

func pathDedupeKey(p string) string {
	clean := filepath.Clean(p)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}

// SamePath reports whether two filesystem paths refer to the same location after
// expanding leading "~" and cleaning separators (case-insensitive on Windows).
func SamePath(a, b string) bool {
	ea := ExpandPath(a)
	eb := ExpandPath(b)
	if ea == "" || eb == "" {
		return false
	}
	return pathDedupeKey(ea) == pathDedupeKey(eb)
}

// ConfigDir returns ~/.config/slidercad (or OS equivalent), creating it if needed.
func ConfigDir() (string, error) {
	dir, err := configDirPath()
	if err != nil {
		return "", err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	return dir, nil
}

func configDirPath() (string, error) {
	base, err := os.UserConfigDir()
	if err != nil {
		home, herr := os.UserHomeDir()
		if herr != nil {
			return "", err
		}
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, AppDirName), nil
}

// FilePath returns the path of config.json without creating anything.
func FilePath() (string, error) {
	dir, err := configDirPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

func studioDataDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	switch goos {
	case "darwin":
		home, err := userHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "Library", "Caches", AppDirName), nil
	case "windows":
		if local := strings.TrimSpace(getenv("LOCALAPPDATA")); local != "" {
			return filepath.Join(local, AppDirName), nil
		}
		home, err := userHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "AppData", "Local", AppDirName), nil
	default:
		if xdg := strings.TrimSpace(getenv("XDG_DATA_HOME")); xdg != "" {
			return filepath.Join(xdg, AppDirName), nil
		}
		home, err := userHome()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, ".local", "share", AppDirName), nil
	}
}

// StudioVenvDir returns the space-free OS-native path to SliderCAD's shared managed virtual environment:
// - darwin: ~/Library/Caches/slidercad/venv
// - windows: %LOCALAPPDATA%\slidercad\venv
// - linux/other: $XDG_DATA_HOME/slidercad/venv or ~/.local/share/slidercad/venv
func StudioVenvDir() (string, error) {
	return studioVenvDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func studioVenvDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	base, err := studioDataDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "venv"), nil
}

// CLIDir returns the folder slidercad-cli runs its Python from. The app writes the CLI, the
// worker it drives and the bundled slidercad package there on startup, beside the managed venv,
// so the launcher finds a stable copy rather than the worker's per-launch temp folder.
func CLIDir() (string, error) {
	return cliDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func cliDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	base, err := studioDataDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "cli"), nil
}

// OpenModelsDir returns the folder where running apps say which model they have open, for
// slidercad-cli to read (see internal/openmodel).
func OpenModelsDir() (string, error) {
	base, err := studioDataDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "open-models"), nil
}

// StudioToolsDir returns the OS-native path to SliderCAD's managed helper binaries directory (e.g. uv).
func StudioToolsDir() (string, error) {
	return studioToolsDirForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func studioToolsDirForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	base, err := studioDataDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "tools"), nil
}

// StudioUVPath returns the OS-native path to SliderCAD's managed uv binary.
func StudioUVPath() (string, error) {
	return studioUVPathForOS(runtime.GOOS, os.Getenv, os.UserHomeDir)
}

func studioUVPathForOS(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	toolsDir, err := studioToolsDirForOS(goos, getenv, userHome)
	if err != nil {
		return "", err
	}
	name := "uv"
	if goos == "windows" {
		name = "uv.exe"
	}
	return filepath.Join(toolsDir, name), nil
}

// DefaultWorkspaceDir returns the managed parent directory for what SliderCAD
// creates on the user's behalf: <Documents>/slidercad when ~/Documents exists, or
// <home>/slidercad otherwise. Empty when there is no home directory.
func DefaultWorkspaceDir() string {
	home, err := os.UserHomeDir()
	if err != nil || strings.TrimSpace(home) == "" {
		return ""
	}
	baseDir := home
	docsDir := filepath.Join(home, "Documents")
	if st, err := os.Stat(docsDir); err == nil && st.IsDir() {
		baseDir = docsDir
	}
	return filepath.Join(baseDir, AppDirName)
}

// DefaultExportDir is the export folder a new config starts with. It is
// deliberately outside every model library.
func DefaultExportDir() string {
	base := DefaultWorkspaceDir()
	if base == "" {
		return ""
	}
	return filepath.Join(base, "exports")
}
