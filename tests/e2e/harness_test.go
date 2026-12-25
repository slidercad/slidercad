//go:build e2e

package e2e_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

var (
	suiteRepoRoot string
	suiteBinDir   string

	frontendBuildOnce sync.Once
	frontendBuildErr  error

	serverBuildOnce sync.Once
	serverBinPath   string
	serverBuildErr  error
)

func TestMain(m *testing.M) {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: getwd failed: %v\n", err)
		os.Exit(1)
	}
	suiteRepoRoot = filepath.Clean(filepath.Join(wd, "..", ".."))
	if _, err := os.Stat(filepath.Join(suiteRepoRoot, "go.mod")); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: could not locate repo root from %s: %v\n", wd, err)
		os.Exit(1)
	}

	tmpDir, err := os.MkdirTemp("", "slidercad-e2e-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: mkdtemp failed: %v\n", err)
		os.Exit(1)
	}
	suiteBinDir = tmpDir

	code := m.Run()
	_ = os.RemoveAll(tmpDir)
	os.Exit(code)
}

// ensureFrontendDist builds frontend/dist when there is none, for the server to embed, once for
// all the tests running side by side. CI downloads the frontend job's build instead.
func ensureFrontendDist(t *testing.T) {
	t.Helper()
	frontendBuildOnce.Do(func() {
		if _, err := os.Stat(repoPath("frontend", "dist", "index.html")); err == nil {
			return
		}
		cmd := exec.Command("npm", "--prefix", repoPath("frontend"), "run", "build")
		if out, err := cmd.CombinedOutput(); err != nil {
			frontendBuildErr = fmt.Errorf("failed to build frontend/dist prerequisite: %w\n%s", err, out)
		}
	})
	if frontendBuildErr != nil {
		t.Fatalf("%v", frontendBuildErr)
	}
}

func buildServerBinaryOnce(t *testing.T) string {
	t.Helper()
	ensureFrontendDist(t)
	serverBuildOnce.Do(func() {
		outPath := filepath.Join(suiteBinDir, exeName("slidercad-server"))
		cmd := exec.Command("go", "build", "-tags", "server", "-o", outPath, ".")
		cmd.Dir = suiteRepoRoot
		// Without cgo the server links no GTK or WebKit, so the suite needs none installed. The
		// release ships no server binary, and the Go job builds both binaries as they ship.
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			serverBuildErr = fmt.Errorf("go build -tags server failed: %w\n%s", err, string(out))
			return
		}
		serverBinPath = outPath
	})
	if serverBuildErr != nil {
		t.Fatalf("%v", serverBuildErr)
	}
	return serverBinPath
}

// ---------- Python, CAD and the reference library ----------

func resolvePython(t *testing.T) string {
	t.Helper()
	if envPy := strings.TrimSpace(os.Getenv("E2E_PYTHON_PATH")); envPy != "" {
		if !usablePython(envPy) {
			t.Fatalf("E2E_PYTHON_PATH=%q is not a working Python 3.11+ interpreter", envPy)
		}
		return envPy
	}
	home, _ := os.UserHomeDir()
	for _, path := range []string{
		repoPath(".venv", "bin", "python"),
		repoPath(".venv", "Scripts", "python.exe"),
		filepath.Join(home, ".local", "share", "slidercad", "venv", "bin", "python"),
		filepath.Join(home, "Library", "Caches", "slidercad", "venv", "bin", "python"),
		filepath.Join(home, "AppData", "Local", "slidercad", "venv", "Scripts", "python.exe"),
	} {
		if usablePython(path) {
			return path
		}
	}
	for _, name := range []string{"python3.14", "python3.13", "python3.12", "python3.11", "python3", "python"} {
		// A name on PATH is not an interpreter: on Windows "python3" is commonly the Microsoft
		// Store alias stub, which resolves, prints an advert and exits non-zero.
		if path, err := exec.LookPath(name); err == nil && usablePython(path) {
			return path
		}
	}
	t.Fatalf("no working Python 3.11+ interpreter found on host; set E2E_PYTHON_PATH")
	return ""
}

// usablePython reports whether path is an interpreter that runs and is at least 3.11.
func usablePython(path string) bool {
	return exec.Command(path, "-c", "import sys; sys.exit(sys.version_info < (3, 11))").Run() == nil
}

// pythonEnv is the host's environment for a process that runs Python. With mockCAD, the mock CAD
// packages come before anything installed; without it, the host's PYTHONPATH is left out as well.
func pythonEnv(mockCAD bool) []string {
	var env []string
	var hostPath string
	for _, kv := range os.Environ() {
		if value, ok := strings.CutPrefix(kv, "PYTHONPATH="); ok {
			hostPath = value
			continue
		}
		env = append(env, kv)
	}
	if mockCAD {
		path := fixturePath("mock_cad")
		if hostPath != "" {
			path += string(os.PathListSeparator) + hostPath
		}
		env = append(env, "PYTHONPATH="+path)
	}
	return env
}

// realCAD remembers, by interpreter path, whether it can import the real CAD packages.
var realCAD sync.Map

func hasRealCAD(pythonPath string) bool {
	if known, ok := realCAD.Load(pythonPath); ok {
		return known.(bool)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, pythonPath, "-c", "import build123d, ocp_tessellate")
	cmd.Env = pythonEnv(false)
	ok := cmd.Run() == nil
	realCAD.Store(pythonPath, ok)
	return ok
}

func requireRealCAD(t *testing.T) string {
	t.Helper()
	py := resolvePython(t)
	if !hasRealCAD(py) {
		if os.Getenv("E2E_REQUIRE_CAD") == "1" {
			t.Fatalf("E2E_REQUIRE_CAD=1 set, but build123d/ocp_tessellate unavailable in %s", py)
		}
		t.Skipf("real build123d/ocp_tessellate unavailable in %s; set E2E_PYTHON_PATH and E2E_REQUIRE_CAD=1", py)
	}
	return py
}

// referenceLibraryDir resolves a checkout of the curated slidercad/models library, used wherever a
// test needs a realistic multi-model library rather than the small demo library. Honours
// E2E_LIBRARY_DIR, then a sibling checkout beside this repo.
//
// Skips when no checkout is present, and fails under E2E_REQUIRE_LIBRARY=1 so a release gate cannot
// pass vacuously. Tests using it must assert properties of whatever they find, never a fixed roster
// of model names: the library grows over time, and pinning a roster is what made the tests this
// replaced pass on exactly one machine.
func referenceLibraryDir(t *testing.T) string {
	t.Helper()
	candidates := []string{}
	if env := strings.TrimSpace(os.Getenv("E2E_LIBRARY_DIR")); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates, repoPath("..", "slidercad-models"))
	for _, c := range candidates {
		// Recognised by its library.json id, not by any folder inside it: no folder name carries
		// meaning, and the library dropped its models/ wrapper.
		if raw, err := os.ReadFile(filepath.Join(c, "library.json")); err == nil && strings.Contains(string(raw), `"slidercad_models"`) {
			abs, err := filepath.Abs(c)
			if err != nil {
				t.Fatalf("resolve reference library %q: %v", c, err)
			}
			return abs
		}
	}
	if os.Getenv("E2E_REQUIRE_LIBRARY") == "1" {
		t.Fatalf("E2E_REQUIRE_LIBRARY=1 set, but no slidercad-models checkout found (tried %v)", candidates)
	}
	t.Skipf("no slidercad-models checkout found (tried %v); set E2E_LIBRARY_DIR", candidates)
	return ""
}

// ---------- Files ----------

func repoPath(parts ...string) string {
	return filepath.Join(append([]string{suiteRepoRoot}, parts...)...)
}

func fixturePath(parts ...string) string {
	return repoPath(append([]string{"tests", "e2e", "fixtures"}, parts...)...)
}

// exeName appends the platform's executable suffix, so a freshly built binary can be run.
func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// fixture, as a file's content in setupTempModelLib, copies the one at the same path under
// fixtures/models.
const fixture = ""

// setupTempModelLib writes a model library of these files, by path, and returns its folder.
func setupTempModelLib(t *testing.T, files map[string]string) string {
	t.Helper()
	libDir := filepath.Join(t.TempDir(), "mylib")
	for rel, content := range files {
		if content == fixture {
			raw, err := os.ReadFile(fixturePath("models", rel))
			if err != nil {
				t.Fatalf("read fixture %s: %v", rel, err)
			}
			content = string(raw)
		}
		path := filepath.Join(libDir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", path, err)
		}
		writeFile(t, path, content)
	}
	return libDir
}

// copyLibrary copies a model library without what its owner's tools leave in it.
func copyLibrary(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".venv", "venv", "__pycache__", "exports":
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyLibrary(%s -> %s): %v", src, dst, err)
	}
}

// mkdir creates an empty folder of this name in a temporary one.
func mkdir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendToFile(t *testing.T, path, text string) {
	t.Helper()
	writeFile(t, path, string(readFile(t, path))+text)
}

func readJSONFile(t *testing.T, path string) map[string]any {
	t.Helper()
	raw := readFile(t, path)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s is not a JSON object: %v\n%s", path, err, raw)
	}
	return out
}

func sha256HexFile(t *testing.T, path string) string {
	t.Helper()
	sum := sha256.Sum256(readFile(t, path))
	return hex.EncodeToString(sum[:])
}
