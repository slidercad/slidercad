package config

import (
	"cmp"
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

// venvPython returns the Python executable inside a venv directory if present.
func venvPython(venvDir string) string {
	candidates := []string{VenvPythonExecutable(venvDir)}
	if runtime.GOOS != "windows" {
		candidates = append(candidates, filepath.Join(venvDir, "bin", "python3"))
	}
	for _, cand := range candidates {
		if st, err := os.Stat(cand); err == nil && !st.IsDir() {
			return cand
		}
	}
	return ""
}

// StudioVenvPython returns the Python executable inside SliderCAD's shared managed venv if present.
func StudioVenvPython() string {
	venvDir, err := StudioVenvDir()
	if err != nil {
		return ""
	}
	return venvPython(venvDir)
}

// FindDirVenvPython returns the Python executable inside <dir>/.venv or <dir>/venv if present.
func FindDirVenvPython(dir string) string {
	root := ExpandPath(dir)
	if root == "" {
		return ""
	}
	return cmp.Or(venvPython(filepath.Join(root, ".venv")), venvPython(filepath.Join(root, "venv")))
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
