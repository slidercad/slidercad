// Command slidercad-cli runs SliderCAD's headless CLI (the slidercad_cli Python package) with
// the interpreter SliderCAD itself uses, so users need no Python setup of their own. It only
// passes arguments, streams and the exit code through; every check lives in Python.
//
// The app writes the Python it runs to config.CLIDir() on startup, which is why the command
// asks for SliderCAD to be opened once when that folder or the interpreter is missing.
package main

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/openmodel"
)

// appVersion is stamped with the same -ldflags "-X main.appVersion=..." as the app.
var appVersion = "dev"

const (
	exitSetup    = 2
	setupMessage = "Open SliderCAD once to finish setup."
)

// launcher holds everything run reads from the machine, so tests can point it at a temp folder.
type launcher struct {
	configPath    string
	cliDir        string
	openModelsDir string
	version       string
	environ       []string
	stdin         io.Reader
	stdout        io.Writer
	stderr        io.Writer
}

func main() {
	// Ctrl+C reaches the Python child as well; let it stop on its own and report its exit code.
	signal.Notify(make(chan os.Signal, 1), os.Interrupt)

	l := launcher{
		version: appVersion,
		environ: os.Environ(),
		stdin:   os.Stdin,
		stdout:  os.Stdout,
		stderr:  os.Stderr,
	}
	var err error
	if l.configPath, err = config.FilePath(); err == nil {
		l.cliDir, err = config.CLIDir()
	}
	if err == nil {
		l.openModelsDir, err = config.OpenModelsDir()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "slidercad-cli: %v\n", err)
		os.Exit(exitSetup)
	}
	os.Exit(l.run(os.Args[1:]))
}

func (l launcher) run(args []string) int {
	// Answered here so the command can say which release it is before setup has finished.
	if len(args) > 0 && args[0] == "--version" {
		fmt.Fprintf(l.stdout, "slidercad-cli %s\n", l.version)
		return 0
	}

	cfg, err := config.Load(l.configPath)
	if errors.Is(err, fs.ErrNotExist) {
		return l.fail(setupMessage)
	}
	if err != nil {
		return l.fail(fmt.Sprintf("cannot read %s: %v", l.configPath, err))
	}
	// Until setup is done, ResolvePython would fall back to whatever python is on PATH.
	if cfg.NeedsOnboarding() {
		return l.fail(setupMessage)
	}
	if _, err := os.Stat(filepath.Join(l.cliDir, "slidercad_cli", "__main__.py")); err != nil {
		return l.fail(setupMessage)
	}
	python, err := exec.LookPath(cfg.ResolvePython())
	if err != nil {
		return l.fail(setupMessage)
	}

	cmd := exec.Command(python, append([]string{"-m", "slidercad_cli"}, args...)...)
	cmd.Env = l.pythonEnv()
	cmd.Stdin, cmd.Stdout, cmd.Stderr = l.stdin, l.stdout, l.stderr
	err = cmd.Run()
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		if code := exitErr.ExitCode(); code >= 0 {
			return code
		}
		return 1 // killed by a signal
	}
	if err != nil {
		return l.fail(fmt.Sprintf("cannot run %s: %v", python, err))
	}
	return 0
}

func (l launcher) fail(msg string) int {
	fmt.Fprintf(l.stderr, "slidercad-cli: %s\n", msg)
	return exitSetup
}

// pythonEnv puts the CLI folder on the import path without changing the working directory,
// so paths in the arguments stay relative to where the user ran the command. PYTHONSAFEPATH
// (Python 3.11+) keeps that working directory off sys.path, so a library folder cannot shadow
// the CLI. Python also reads config.json from the very file checked above, and the open model
// from the running app's file: only this side can tell that the app is still running, and an
// empty value says that it is not.
func (l launcher) pythonEnv() []string {
	pythonPath := l.cliDir
	if existing := lookupEnv(l.environ, "PYTHONPATH"); existing != "" {
		pythonPath += string(os.PathListSeparator) + existing
	}
	env := l.environ
	for _, kv := range [][2]string{
		{"PYTHONPATH", pythonPath},
		{"PYTHONSAFEPATH", "1"},
		{"SLIDERCAD_SDK_DIR", l.cliDir},
		{"SLIDERCAD_CONFIG_PATH", l.configPath},
		{"SLIDERCAD_OPEN_MODEL_FILE", openmodel.Latest(l.openModelsDir)},
		{"SLIDERCAD_VERSION", l.version},
	} {
		env = setEnv(env, kv[0], kv[1])
	}
	return env
}

func envKeyMatches(entry, key string) bool {
	name, _, ok := strings.Cut(entry, "=")
	if !ok {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(name, key)
	}
	return name == key
}

func lookupEnv(env []string, key string) string {
	for _, entry := range env {
		if envKeyMatches(entry, key) {
			_, value, _ := strings.Cut(entry, "=")
			return value
		}
	}
	return ""
}

func setEnv(env []string, key, value string) []string {
	out := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if !envKeyMatches(entry, key) {
			out = append(out, entry)
		}
	}
	return append(out, key+"="+value)
}
