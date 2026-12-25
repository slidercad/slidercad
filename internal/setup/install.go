package setup

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/proctree"
)

// InstallOptions configures automated shared SliderCAD virtual environment creation and package setup.
type InstallOptions struct {
	LibraryRoots  []string
	TargetVenvDir string // defaults to config.StudioVenvDir()
	UVPath        string // optional override (primarily for tests); defaults to ensureUV
	SDKFS         fs.FS  // optional embedded python/ FS for installing the bundled slidercad package
	// Upgrade moves build123d and ocp_tessellate to the newest versions that the libraries'
	// requirements.txt files allow. Without it an install never touches packages already present.
	Upgrade bool
}

// InstallEvent reports stage updates and streaming stdout/stderr lines during installation.
type InstallEvent struct {
	Stage   string // bootstrapping_uv, creating_venv, installing_packages, verifying, done
	Message string
	LogLine string
}

// reporter tells whoever started an install what it is doing. A nil one tells nobody.
type reporter func(InstallEvent)

func (r reporter) message(stage, format string, args ...any) {
	if r != nil {
		r(InstallEvent{Stage: stage, Message: fmt.Sprintf(format, args...)})
	}
}

func (r reporter) logLine(stage, line string) {
	if r != nil {
		r(InstallEvent{Stage: stage, LogLine: line})
	}
}

// InstallResult describes the resulting Python virtual environment.
type InstallResult struct {
	PythonPath string
	Candidate  PythonCandidate
}

// InstallEnvironment provisions SliderCAD's shared managed virtual environment (or TargetVenvDir)
// using uv + managed Python 3.14 and installs build123d + ocp_tessellate (plus any library
// requirements.txt files), streaming live output via onEvent.
func InstallEnvironment(
	ctx context.Context,
	opts InstallOptions,
	onEvent func(InstallEvent),
) (InstallResult, error) {
	report := reporter(onEvent)
	venvDir, err := opts.venvDir()
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(venvDir), 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create venv parent directory: %w", err)
	}
	uvPath, err := opts.uvPath(ctx, report)
	if err != nil {
		return InstallResult{}, err
	}

	venvPython := config.VenvPythonExecutable(venvDir)
	if !venvUsable(ctx, venvDir, venvPython, report) {
		if err := createVenv(ctx, uvPath, venvDir, venvPython, report); err != nil {
			return InstallResult{}, err
		}
	}
	if err := installPackages(ctx, opts, uvPath, venvDir, venvPython, report); err != nil {
		return InstallResult{}, err
	}

	report.message("verifying", "Verifying build123d installation...")
	candidate, err := verifyInstalled(ctx, venvPython)
	if err != nil {
		return InstallResult{}, err
	}
	report.message("done", "Python environment is ready!")
	return InstallResult{PythonPath: venvPython, Candidate: candidate}, nil
}

// venvUsable reports whether the environment at venvDir exists and its Python works.
func venvUsable(ctx context.Context, venvDir, venvPython string, report reporter) bool {
	if _, err := os.Stat(venvPython); err != nil {
		return false
	}
	report.message("creating_venv", "Validating existing virtual environment at %s...", venvDir)
	existing := ProbeExecutable(ctx, venvPython, "studio_venv", "")
	if existing.Error != "" || !existing.VersionOK {
		report.message("creating_venv", "Existing virtual environment at %s is broken or incomplete; recreating...", venvDir)
		return false
	}
	report.message("creating_venv", "Using existing virtual environment at %s...", venvDir)
	return true
}

// createVenv makes a new environment at venvDir, in place of a broken one.
func createVenv(ctx context.Context, uvPath, venvDir, venvPython string, report reporter) error {
	// uv refuses to create over an existing environment, including one whose interpreter
	// is missing. Only remove a directory that is ours or is recognisably a venv.
	_, pyErr := os.Stat(venvPython)
	defaultVenv, _ := config.StudioVenvDir()
	_, cfgErr := os.Stat(filepath.Join(venvDir, "pyvenv.cfg"))
	if pyErr == nil || cfgErr == nil || config.SamePath(venvDir, defaultVenv) {
		if err := os.RemoveAll(venvDir); err != nil {
			return fmt.Errorf("remove broken virtual environment: %w", err)
		}
	}

	report.message("creating_venv", "Creating shared SliderCAD virtual environment (Python %s) at %s...", ManagedPythonVersion, venvDir)
	args := []string{
		"venv",
		"--python", ManagedPythonVersion,
		"--python-preference", "only-managed",
		venvDir,
	}
	if err := runStreamingCmd(ctx, filepath.Dir(venvDir), uvPath, args, "creating_venv", report); err != nil {
		return fmt.Errorf("create virtual environment with uv: %w", err)
	}
	if _, err := os.Stat(venvPython); err != nil {
		return fmt.Errorf("virtual environment python not found at %s", venvPython)
	}
	return nil
}

// installPackages installs the CAD packages, the bundled slidercad package and what the libraries require.
func installPackages(ctx context.Context, opts InstallOptions, uvPath, venvDir, venvPython string, report reporter) error {
	report.message("installing_packages", "Installing build123d and ocp_tessellate (this may take a few minutes)...")

	// An upgrade resolves the libraries' requirements in the same uv run, so a pin such as
	// build123d==0.13 holds the upgrade back instead of being broken by it afterwards.
	reqFiles := FindRequirementsFiles(opts.LibraryRoots)
	args, dir := cadInstallPlan(venvPython, filepath.Dir(venvDir), opts.Upgrade, reqFiles)
	if err := runStreamingCmd(ctx, dir, uvPath, args, "installing_packages", report); err != nil {
		return fmt.Errorf("install packages with uv: %w", err)
	}

	if err := installSDKPackage(ctx, uvPath, venvPython, opts.SDKFS, report); err != nil {
		return err
	}
	if opts.Upgrade {
		return nil
	}
	for _, reqFile := range reqFiles {
		libDir := filepath.Dir(reqFile)
		libName := filepath.Base(libDir)
		report.message("installing_packages", "Installing dependencies from %s/requirements.txt...", libName)
		args := []string{"pip", "install", "--python", venvPython, "-r", reqFile}
		if err := runStreamingCmd(ctx, libDir, uvPath, args, "installing_packages", report); err != nil {
			return fmt.Errorf("install %s/requirements.txt with uv: %w", libName, err)
		}
	}
	return nil
}

// verifyInstalled checks that the environment can now render models.
func verifyInstalled(ctx context.Context, venvPython string) (PythonCandidate, error) {
	cand := ProbeExecutable(ctx, venvPython, "studio_venv", "")
	switch {
	case cand.Error != "":
		return cand, fmt.Errorf("verify installed python: %s", cand.Error)
	case !cand.HasBuild123d:
		return cand, errors.New("installation completed, but build123d was not detected in the new virtual environment")
	case !cand.Build123dSupported():
		return cand, fmt.Errorf("installation completed, but build123d %s is below the minimum required version %s", cand.Build123dVersion, MinBuild123dVersion)
	case !cand.HasOCPTessellate:
		return cand, errors.New("installation completed, but ocp_tessellate was not detected in the new virtual environment")
	}
	return cand, nil
}

// venvDir is the virtual environment this run targets.
func (o InstallOptions) venvDir() (string, error) {
	if dir := config.ExpandPath(o.TargetVenvDir); dir != "" {
		return dir, nil
	}
	dir, err := config.StudioVenvDir()
	if err != nil {
		return "", fmt.Errorf("resolve studio venv directory: %w", err)
	}
	return dir, nil
}

// uvPath is the uv executable to run, bootstrapping it when none is installed.
func (o InstallOptions) uvPath(ctx context.Context, report reporter) (string, error) {
	if uv := config.ExpandPath(o.UVPath); uv != "" {
		return uv, nil
	}
	uv, err := ensureUV(ctx, report)
	if err != nil {
		return "", fmt.Errorf("ensure uv: %w", err)
	}
	return uv, nil
}

// cadInstallPlan returns the uv arguments and working directory that install the CAD packages.
// Preview and real upgrade both use it, so a dry run shows exactly what the upgrade will do.
//
// An upgrade names only the CAD packages with -P (--upgrade-package) and never --upgrade, which
// would move every installed package; their dependencies move only when the new version needs it.
// The libraries' requirements files join the same run as -r so their pins constrain the result.
//
// uv reads a requirements file's nested "-r other.txt" relative to that file, but a bare local path
// such as "./pkg" relative to the working directory. A single requirements file therefore runs from
// its own folder, as a separate per-library install would; with several, only a bare relative path
// in the second or later file can fail to resolve.
func cadInstallPlan(venvPython, defaultDir string, upgrade bool, reqFiles []string) ([]string, string) {
	args := []string{"pip", "install", "--python", venvPython}
	dir := defaultDir
	if upgrade {
		args = append(args, "-P", "build123d", "-P", "ocp_tessellate")
	}
	args = append(args, cadPackages...)
	if upgrade {
		for _, f := range reqFiles {
			args = append(args, "-r", f)
		}
		if len(reqFiles) == 1 {
			dir = filepath.Dir(reqFiles[0])
		}
	}
	return args, dir
}

// runStreamingCmd runs a program in workDir, reporting each line it prints. When it fails, the error
// ends with the last of them.
func runStreamingCmd(
	ctx context.Context,
	workDir string,
	binary string,
	args []string,
	stage string,
	report reporter,
) error {
	cmd := exec.CommandContext(ctx, binary, args...)
	proctree.HideConsole(cmd)
	cmd.Dir = workDir
	// Encourage unbuffered output from Python/pip/uv
	cmd.Env = append(os.Environ(), "PYTHONUNBUFFERED=1", "PIP_NO_INPUT=1")

	pr, pw := io.Pipe()
	cmd.Stdout = pw
	cmd.Stderr = pw

	if err := cmd.Start(); err != nil {
		_ = pw.Close()
		_ = pr.Close()
		return err
	}

	var lastLine string
	readDone := make(chan struct{})
	go func() {
		defer close(readDone)
		scanner := bufio.NewScanner(pr)
		scanner.Buffer(make([]byte, 0, 64*1024), 512*1024)
		scanner.Split(scanLinesOrCR)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" {
				continue
			}
			lastLine = line
			report.logLine(stage, line)
		}
		_, _ = io.Copy(io.Discard, pr)
	}()

	waitErr := cmd.Wait()
	_ = pw.Close()
	<-readDone
	_ = pr.Close()

	if waitErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if lastLine != "" {
			return fmt.Errorf("%w: %s", waitErr, lastLine)
		}
		return waitErr
	}
	return nil
}

// scanLinesOrCR is a bufio.SplitFunc that also ends a line at a carriage return, as progress bars do.
func scanLinesOrCR(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}

// FindRequirementsFiles returns deduplicated requirements.txt files present in libraryRoots.
func FindRequirementsFiles(libraryRoots []string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, root := range libraryRoots {
		clean := config.ExpandPath(root)
		if clean == "" {
			continue
		}
		reqFile := filepath.Join(clean, "requirements.txt")
		key := fsutil.PathKey(reqFile)
		if seen[key] {
			continue
		}
		if st, err := os.Stat(reqFile); err == nil && !st.IsDir() {
			seen[key] = true
			out = append(out, reqFile)
		}
	}
	return out
}
