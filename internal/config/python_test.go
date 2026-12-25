package config

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

func TestResolvePythonPriority(t *testing.T) {
	testutil.IsolateHome(t)

	libA := filepath.Join(t.TempDir(), "lib_a")
	libB := filepath.Join(t.TempDir(), "lib_b")
	if err := os.MkdirAll(libA, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(libB, 0o755); err != nil {
		t.Fatal(err)
	}

	cfg := Config{
		Libraries: NormalizeLibraries([]Library{
			{ID: "lib-a", Name: "Lib A", Path: libA},
			{ID: "lib-b", Name: "Lib B", Path: libB},
		}),
	}

	// Library .venv picked up when Studio venv and PythonPath are absent
	libBVenvPy := VenvPythonExecutable(filepath.Join(libB, ".venv"))
	testutil.WriteFile(t, libBVenvPy, "")
	if got := cfg.ResolvePython(); got != libBVenvPy {
		t.Fatalf("ResolvePython (library venv) = %q, want %q", got, libBVenvPy)
	}

	// Studio-managed venv takes priority over library .venv when present
	studioVenvDir, err := StudioVenvDir()
	if err != nil {
		t.Fatal(err)
	}
	studioPy := VenvPythonExecutable(studioVenvDir)
	testutil.WriteFile(t, studioPy, "")
	if got := cfg.ResolvePython(); got != studioPy {
		t.Fatalf("ResolvePython (studio venv) = %q, want %q", got, studioPy)
	}

	// Explicit PythonPath overrides everything
	customPy := filepath.Join(t.TempDir(), "custom-python")
	cfg.PythonPath = customPy
	if got := cfg.ResolvePython(); got != customPy {
		t.Fatalf("ResolvePython (explicit) = %q, want %q", got, customPy)
	}
}
