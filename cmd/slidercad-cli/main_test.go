package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/openmodel"
)

// The test binary doubles as the Python interpreter: with fakePythonEnv set it reports what it
// was started with, then exits with the code named by an "exit=N" argument.
const fakePythonEnv = "SLIDERCAD_CLI_TEST_FAKE_PYTHON"

func TestMain(m *testing.M) {
	if os.Getenv(fakePythonEnv) != "" {
		os.Exit(fakePython(os.Args[1:]))
	}
	os.Exit(m.Run())
}

type fakeReport struct {
	Args       []string `json:"args"`
	Cwd        string   `json:"cwd"`
	PythonPath string   `json:"pythonpath"`
	SafePath   string   `json:"safepath"`
	ConfigPath string   `json:"config_path"`
	OpenModel  *string  `json:"open_model"`
	Version    string   `json:"version"`
	CLIBin     string   `json:"cli_bin"`
}

func fakePython(args []string) int {
	cwd, _ := os.Getwd()
	var openModel *string
	if value, ok := os.LookupEnv("SLIDERCAD_OPEN_MODEL_FILE"); ok {
		openModel = &value
	}
	_ = json.NewEncoder(os.Stdout).Encode(fakeReport{
		Args:       args,
		Cwd:        cwd,
		PythonPath: os.Getenv("PYTHONPATH"),
		SafePath:   os.Getenv("PYTHONSAFEPATH"),
		ConfigPath: os.Getenv("SLIDERCAD_CONFIG_PATH"),
		OpenModel:  openModel,
		Version:    os.Getenv("SLIDERCAD_VERSION"),
		CLIBin:     os.Getenv("SLIDERCAD_CLI_BIN"),
	})
	fmt.Fprintln(os.Stderr, "fake python stderr")
	for _, a := range args {
		if code, ok := strings.CutPrefix(a, "exit="); ok {
			n, _ := strconv.Atoi(code)
			return n
		}
		// Says that it runs by making a file, and stays.
		if started, ok := strings.CutPrefix(a, "wait="); ok {
			_ = os.WriteFile(started, nil, 0o644)
			time.Sleep(20 * time.Second)
		}
	}
	return 0
}

type fixture struct {
	l              launcher
	stdout, stderr *bytes.Buffer
}

// newFixture lays out a config pointing at python and, when withCLI is set, the CLI folder.
func newFixture(t *testing.T, python string, withCLI bool) fixture {
	t.Helper()
	root := t.TempDir()
	cfgPath := filepath.Join(root, "config", "config.json")
	cliDir := filepath.Join(root, "data", "cli")
	if python != "" {
		writeFile(t, cfgPath, fmt.Sprintf(`{"python_path": %q, "onboarding_completed": true}`, python))
	}
	if withCLI {
		writeFile(t, filepath.Join(cliDir, "slidercad_cli", "__main__.py"), "")
	}
	t.Setenv(fakePythonEnv, "1")
	t.Setenv("PYTHONPATH", filepath.Join(root, "user-path"))
	f := fixture{stdout: &bytes.Buffer{}, stderr: &bytes.Buffer{}}
	f.l = launcher{
		configPath:    cfgPath,
		cliDir:        cliDir,
		openModelsDir: filepath.Join(root, "data", "open-models"),
		version:       "v9.9.9",
		executable:    filepath.Join(root, "slidercad-cli"),
		stdin:         strings.NewReader(""),
		stdout:        f.stdout,
		stderr:        f.stderr,
	}
	return f
}

func writeFile(t *testing.T, path, data string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func testBinary(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return exe
}

func TestRunPassesArgumentsStreamsAndEnvironment(t *testing.T) {
	f := newFixture(t, testBinary(t), true)
	if code := f.l.run([]string{"check", ".", "--json"}); code != 0 {
		t.Fatalf("exit code = %d, stderr: %s", code, f.stderr)
	}
	var got fakeReport
	if err := json.Unmarshal(f.stdout.Bytes(), &got); err != nil {
		t.Fatalf("stdout %q: %v", f.stdout, err)
	}
	if want := []string{"-m", "slidercad_cli", "check", ".", "--json"}; strings.Join(got.Args, " ") != strings.Join(want, " ") {
		t.Fatalf("args = %q, want %q", got.Args, want)
	}
	wd, _ := os.Getwd()
	if got.Cwd != wd {
		t.Fatalf("working directory = %q, want the caller's %q", got.Cwd, wd)
	}
	parts := filepath.SplitList(got.PythonPath)
	if len(parts) != 2 || parts[0] != f.l.cliDir {
		t.Fatalf("PYTHONPATH = %q, want the CLI folder first, then the user's entry", got.PythonPath)
	}
	if got.SafePath != "1" || got.ConfigPath != f.l.configPath || got.Version != "v9.9.9" ||
		got.CLIBin != f.l.executable {
		t.Fatalf("environment = %+v", got)
	}
	if !strings.Contains(f.stderr.String(), "fake python stderr") {
		t.Fatalf("stderr not passed through: %q", f.stderr)
	}
}

// The empty value matters: it is how the CLI tells an app that is not running from a launcher too old to say.
func TestRunSaysWhereTheRunningAppKeepsItsOpenModel(t *testing.T) {
	f := newFixture(t, testBinary(t), true)
	openModel := func() string {
		t.Helper()
		f.stdout.Reset()
		if code := f.l.run([]string{"show", "--current"}); code != 0 {
			t.Fatalf("exit code = %d, stderr: %s", code, f.stderr)
		}
		var got fakeReport
		if err := json.Unmarshal(f.stdout.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.OpenModel == nil {
			t.Fatal("SLIDERCAD_OPEN_MODEL_FILE is not set")
		}
		return *got.OpenModel
	}

	if got := openModel(); got != "" {
		t.Fatalf("with no app running, the file = %q", got)
	}
	app, err := openmodel.Publish(f.l.openModelsDir)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	if got := openModel(); filepath.Dir(got) != f.l.openModelsDir {
		t.Fatalf("the running app's file = %q", got)
	}
}

func TestRunPassesExitCodeThrough(t *testing.T) {
	for _, code := range []int{1, 2, 7} {
		f := newFixture(t, testBinary(t), true)
		if got := f.l.run([]string{"check", fmt.Sprintf("exit=%d", code)}); got != code {
			t.Fatalf("exit code = %d, want %d", got, code)
		}
	}
}

func TestRunAsksForSetupWhenSomethingIsMissing(t *testing.T) {
	cases := map[string]fixture{
		"no config":         newFixture(t, "", true),
		"no CLI folder":     newFixture(t, testBinary(t), false),
		"no interpreter":    newFixture(t, filepath.Join(t.TempDir(), "missing-python"), true),
		"everything absent": newFixture(t, "", false),
		"setup unfinished":  unfinishedSetup(t),
	}
	for name, f := range cases {
		if code := f.l.run([]string{"check", "."}); code != exitSetup {
			t.Errorf("%s: exit code = %d, want %d", name, code, exitSetup)
		}
		if got := strings.TrimSpace(f.stderr.String()); got != "slidercad-cli: "+setupMessage {
			t.Errorf("%s: stderr = %q", name, got)
		}
		if f.stdout.Len() != 0 {
			t.Errorf("%s: wrote to stdout: %q", name, f.stdout)
		}
	}
}

// unfinishedSetup is SliderCAD opened once and closed before setup: a config with no
// libraries and onboarding neither completed nor skipped.
func unfinishedSetup(t *testing.T) fixture {
	t.Helper()
	f := newFixture(t, testBinary(t), true)
	writeFile(t, f.l.configPath, `{}`)
	return f
}

func TestRunReportsAnUnreadableConfig(t *testing.T) {
	f := newFixture(t, testBinary(t), true)
	writeFile(t, f.l.configPath, "{not json")
	if code := f.l.run([]string{"check", "."}); code != exitSetup {
		t.Fatalf("exit code = %d, want %d", code, exitSetup)
	}
	if !strings.Contains(f.stderr.String(), "cannot read "+f.l.configPath) {
		t.Fatalf("stderr = %q", f.stderr)
	}
	if entries, _ := os.ReadDir(filepath.Dir(f.l.configPath)); len(entries) != 1 {
		t.Fatalf("the launcher wrote beside a corrupt config: %d entries", len(entries))
	}
}

func TestVersionNeedsNoSetup(t *testing.T) {
	f := newFixture(t, "", false)
	if code := f.l.run([]string{"--version"}); code != 0 {
		t.Fatalf("exit code = %d", code)
	}
	if got := f.stdout.String(); got != "slidercad-cli v9.9.9\n" {
		t.Fatalf("stdout = %q", got)
	}
}
