package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/testutil"
)

const boxModel = `from dataclasses import dataclass

from slidercad import param


@dataclass
class BoxParams:
    width: float = param(40.0, min=10, max=100)
    height: float = param(10.0)


def create(p: BoxParams):
    return None
`

// findPython returns a Python that the CLI runs on. Its models need no build123d here.
func findPython(t *testing.T) string {
	t.Helper()
	for _, name := range []string{"python3", "python"} {
		path, err := exec.LookPath(name)
		if err == nil && exec.Command(path, "-c", "import sys; sys.exit(sys.version_info < (3, 11))").Run() == nil {
			return path
		}
	}
	t.Skip("needs Python 3.11 or later")
	return ""
}

// The built command runs the real CLI, which calls the same command back to write the presets.
func TestWriteCommandsThroughTheLauncher(t *testing.T) {
	python := findPython(t)
	bin := filepath.Join(t.TempDir(), "slidercad-cli")
	if runtime.GOOS == "windows" {
		bin += ".exe"
	}
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}

	testutil.IsolateHome(t)
	t.Setenv("PYTHONPATH", "")
	t.Setenv("PYTHONDONTWRITEBYTECODE", "1")
	cliDir, err := config.CLIDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range []string{"slidercad_cli", "slidercad_worker", "python/slidercad"} {
		source := os.DirFS(filepath.Join("..", "..", filepath.FromSlash(pkg)))
		if err := os.CopyFS(filepath.Join(cliDir, filepath.Base(pkg)), source); err != nil {
			t.Fatal(err)
		}
	}
	library := filepath.Join(t.TempDir(), "lib")
	model, libraryPresets := filepath.Join(library, "box", "box.py"), filepath.Join(library, "box", "presets.json")
	writeFile(t, model, boxModel)
	writeFile(t, libraryPresets, `{"future": 1, "base": {"label": "Standard", "verification": {"status": "verified", "note": "PLA"}}}`)
	configPath, err := config.FilePath()
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, configPath, fmt.Sprintf(
		`{"python_path": %q, "onboarding_completed": true, "libraries": [{"id": "lib", "path": %q}]}`, python, library))

	run := func(wantCode int, args ...string) map[string]any {
		t.Helper()
		cmd := exec.Command(bin, append(args, "--json")...)
		cmd.Dir = t.TempDir()
		var stderr strings.Builder
		cmd.Stderr = &stderr
		out, _ := cmd.Output()
		if code := cmd.ProcessState.ExitCode(); code != wantCode {
			t.Fatalf("%v = %d, want %d\n%s%s", args, code, wantCode, out, &stderr)
		}
		var answer map[string]any
		if err := json.Unmarshal(out, &answer); err != nil {
			t.Fatalf("%v printed %q: %v", args, out, err)
		}
		return answer
	}
	read := func(path string) string {
		t.Helper()
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	if got := run(0, "defaults", "update", "lib/box", "--with", "width=50"); got["verification_reset"] != true {
		t.Errorf("defaults update = %v", got)
	}
	if got := read(model); !strings.Contains(got, "param(50.0, min=10, max=100)") {
		t.Errorf("the model's code:\n%s", got)
	}
	if got := read(libraryPresets); !strings.Contains(got, `"status": "unverified"`) || !strings.Contains(got, `"future": 1`) {
		t.Errorf("presets.json = %s", got)
	}

	saved := run(0, "preset", "save", "lib/box", "tall", "--with", "height=30")
	userPresets, _ := saved["path"].(string)
	if saved["action"] != "created" || saved["scope"] != "user" || !strings.HasPrefix(userPresets, filepath.Dir(configPath)) {
		t.Errorf("preset save = %v", saved)
	}
	if got := read(userPresets); !strings.Contains(got, `"height": 30`) || strings.Contains(got, "width") {
		t.Errorf("user presets = %s", got)
	}

	before := read(userPresets)
	if got := run(1, "preset", "save", "lib/box", "tall", "--with", "width=500"); got["ok"] != false || got["violations"] == nil {
		t.Errorf("a width past its max: %v", got)
	}
	if got := read(userPresets); got != before {
		t.Errorf("a refused save wrote %s", got)
	}
}
