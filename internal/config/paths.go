package config

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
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

// SamePath reports whether two filesystem paths refer to the same location after
// expanding leading "~" and cleaning separators (case-insensitive on Windows).
func SamePath(a, b string) bool {
	ea := ExpandPath(a)
	eb := ExpandPath(b)
	if ea == "" || eb == "" {
		return false
	}
	return fsutil.PathKey(ea) == fsutil.PathKey(eb)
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

// VariablesFilePath returns the path of variables.json beside config.json without creating anything.
func VariablesFilePath() (string, error) {
	dir, err := configDirPath()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "variables.json"), nil
}

// dataDir returns the space-free folder SliderCAD keeps its own files in, on the given system:
// - darwin: ~/Library/Caches/slidercad
// - windows: %LOCALAPPDATA%\slidercad
// - linux/other: $XDG_DATA_HOME/slidercad or ~/.local/share/slidercad
func dataDir(goos string, getenv func(string) string, userHome func() (string, error)) (string, error) {
	variable, underHome := "XDG_DATA_HOME", filepath.Join(".local", "share")
	switch goos {
	case "darwin":
		variable, underHome = "", filepath.Join("Library", "Caches")
	case "windows":
		variable, underHome = "LOCALAPPDATA", filepath.Join("AppData", "Local")
	}
	if variable != "" {
		if base := strings.TrimSpace(getenv(variable)); base != "" {
			return filepath.Join(base, AppDirName), nil
		}
	}
	home, err := userHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, underHome, AppDirName), nil
}

func dataSubdir(name string) (string, error) {
	base, err := dataDir(runtime.GOOS, os.Getenv, os.UserHomeDir)
	if err != nil {
		return "", err
	}
	return filepath.Join(base, name), nil
}

// StudioVenvDir returns SliderCAD's shared managed virtual environment.
func StudioVenvDir() (string, error) {
	return dataSubdir("venv")
}

// CLIEntryPoint is the file in CLIDir that slidercad-cli runs. The app writes it last, so the rest is there too.
const CLIEntryPoint = "slidercad_cli/__main__.py"

// CLIDir returns the folder slidercad-cli runs its Python from. The app writes the CLI, the
// worker it drives and the bundled slidercad package there on startup, beside the managed venv,
// so the launcher finds a stable copy rather than the worker's per-launch temp folder.
func CLIDir() (string, error) {
	return dataSubdir("cli")
}

// OpenModelsDir returns the folder where running apps say which model they have open, for
// slidercad-cli to read (see internal/openmodel).
func OpenModelsDir() (string, error) {
	return dataSubdir("open-models")
}

// LogsDir returns the folder each run of the app writes its log to (see internal/diagnostics).
func LogsDir() (string, error) {
	return dataSubdir("logs")
}

// SlicerCacheDir returns SliderCAD's disposable cache folder for temporary files opened directly
// in a slicer, kept under the user's cache directory (and under $HOME so sandboxed Linux slicers
// can read it without /tmp isolation issues).
func SlicerCacheDir() (string, error) {
	if base, err := os.UserCacheDir(); err == nil && strings.TrimSpace(base) != "" {
		return filepath.Join(base, AppDirName, "slicer"), nil
	}
	return dataSubdir("slicer")
}

// StudioUVPath returns SliderCAD's managed uv binary.
func StudioUVPath() (string, error) {
	toolsDir, err := dataSubdir("tools")
	if err != nil {
		return "", err
	}
	if runtime.GOOS == "windows" {
		return filepath.Join(toolsDir, "uv.exe"), nil
	}
	return filepath.Join(toolsDir, "uv"), nil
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
