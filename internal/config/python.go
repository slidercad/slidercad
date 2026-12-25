package config

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// VenvPythonExecutable returns the expected Python executable inside a venv directory.
func VenvPythonExecutable(venvDir string) string {
	if runtime.GOOS == "windows" {
		return filepath.Join(venvDir, "Scripts", "python.exe")
	}
	return filepath.Join(venvDir, "bin", "python")
}

// StudioVenvPython returns the Python executable inside SliderCAD's shared managed venv if present.
func StudioVenvPython() string {
	venvDir, err := StudioVenvDir()
	if err != nil {
		return ""
	}
	candidates := []string{
		filepath.Join(venvDir, "bin", "python"),
		filepath.Join(venvDir, "bin", "python3"),
	}
	if runtime.GOOS == "windows" {
		candidates = []string{
			filepath.Join(venvDir, "Scripts", "python.exe"),
		}
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

// FindDirVenvPython returns the Python executable inside <dir>/.venv or <dir>/venv if present.
func FindDirVenvPython(dir string) string {
	root := ExpandPath(dir)
	if root == "" {
		return ""
	}
	candidates := []string{
		filepath.Join(root, ".venv", "bin", "python"),
		filepath.Join(root, ".venv", "bin", "python3"),
		filepath.Join(root, "venv", "bin", "python"),
		filepath.Join(root, "venv", "bin", "python3"),
	}
	if runtime.GOOS == "windows" {
		candidates = []string{
			filepath.Join(root, ".venv", "Scripts", "python.exe"),
			filepath.Join(root, "venv", "Scripts", "python.exe"),
		}
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

// ResolvePython determines the shared Python executable to use:
// 1. Explicit PythonPath if set
// 2. Shared SliderCAD-managed venv (StudioVenvDir()) if present
// 3. First configured library containing a .venv or venv Python executable
// 4. Fallback to "python3" (or "python" on Windows)
func (c Config) ResolvePython() string {
	if py := strings.TrimSpace(c.PythonPath); py != "" {
		return ExpandPath(py)
	}
	if studioPy := StudioVenvPython(); studioPy != "" {
		return studioPy
	}
	for _, lib := range c.Libraries {
		if libPy := FindDirVenvPython(lib.Path); libPy != "" {
			return libPy
		}
	}
	if runtime.GOOS == "windows" {
		return "python"
	}
	if _, err := exec.LookPath("python3"); err == nil {
		return "python3"
	}
	if _, err := exec.LookPath("python"); err == nil {
		return "python"
	}
	return "python3"
}
