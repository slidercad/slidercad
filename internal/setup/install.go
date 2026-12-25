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
	"runtime"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
)

// InstallOptions configures automated shared SliderCAD virtual environment creation and package setup.
type InstallOptions struct {
	LibraryRoots  []string
	TargetVenvDir string // defaults to config.StudioVenvDir()
	UVPath        string // optional override (primarily for tests); defaults to EnsureUV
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
	venvDir, err := opts.venvDir()
	if err != nil {
		return InstallResult{}, err
	}
	if err := os.MkdirAll(filepath.Dir(venvDir), 0o755); err != nil {
		return InstallResult{}, fmt.Errorf("create venv parent directory: %w", err)
	}

	workDir := filepath.Dir(venvDir)
	emit := func(ev InstallEvent) {
		if onEvent != nil {
			onEvent(ev)
		}
	}

	// Step 0: Ensure uv is available (reuse existing uv or download pinned release).
	uvPath, err := opts.uvPath(ctx, emit)
	if err != nil {
		return InstallResult{}, err
	}

	// Step 1: Validate existing virtual environment before reuse, or create a clean one.
	venvPython := config.VenvPythonExecutable(venvDir)
	needCreate := true
	if _, err := os.Stat(venvPython); err == nil {
		emit(InstallEvent{
			Stage:   "creating_venv",
			Message: fmt.Sprintf("Validating existing virtual environment at %s...", venvDir),
		})
		existing := ProbeExecutable(ctx, venvPython, "studio_venv", "")
		if existing.Error == "" && existing.VersionOK {
			needCreate = false
			emit(InstallEvent{
				Stage:   "creating_venv",
				Message: fmt.Sprintf("Using existing virtual environment at %s...", venvDir),
			})
		} else {
			emit(InstallEvent{
				Stage:   "creating_venv",
				Message: fmt.Sprintf("Existing virtual environment at %s is broken or incomplete; recreating...", venvDir),
			})
		}
	}

	if needCreate {
		// uv refuses to create over an existing environment, including one whose interpreter
		// is missing. Only remove a directory that is ours or is recognisably a venv.
		_, pyErr := os.Stat(venvPython)
		defaultVenv, _ := config.StudioVenvDir()
		_, cfgErr := os.Stat(filepath.Join(venvDir, "pyvenv.cfg"))
		if pyErr == nil || cfgErr == nil || config.SamePath(venvDir, defaultVenv) {
			if err := os.RemoveAll(venvDir); err != nil {
				return InstallResult{}, fmt.Errorf("remove broken virtual environment: %w", err)
			}
		}

		emit(InstallEvent{
			Stage:   "creating_venv",
			Message: fmt.Sprintf("Creating shared SliderCAD virtual environment (Python %s) at %s...", ManagedPythonVersion, venvDir),
		})
		args := []string{
			"venv",
			"--python", ManagedPythonVersion,
			"--python-preference", "only-managed",
			venvDir,
		}
		if err := runStreamingCmd(ctx, workDir, uvPath, args, "creating_venv", emit); err != nil {
			return InstallResult{}, fmt.Errorf("create virtual environment with uv: %w", err)
		}
	}

	if _, err := os.Stat(venvPython); err != nil {
		return InstallResult{}, fmt.Errorf("virtual environment python not found at %s", venvPython)
	}

	// Step 2: Install pinned build123d + ocp_tessellate ranges
	emit(InstallEvent{
		Stage:   "installing_packages",
		Message: "Installing build123d and ocp_tessellate (this may take a few minutes)...",
	})

	// An upgrade resolves the libraries' requirements in the same uv run, so a pin such as
	// build123d==0.13 holds the upgrade back instead of being broken by it afterwards.
	reqFiles := FindRequirementsFiles(opts.LibraryRoots)
	installArgs, installDir := cadInstallPlan(venvPython, workDir, opts.Upgrade, reqFiles)
	if err := runStreamingCmd(ctx, installDir, uvPath, installArgs, "installing_packages", emit); err != nil {
		return InstallResult{}, fmt.Errorf("install packages with uv: %w", err)
	}

	if opts.SDKFS != nil {
		if err := InstallSDKPackage(ctx, uvPath, venvPython, opts.SDKFS, emit); err != nil {
			return InstallResult{}, err
		}
	}

	if !opts.Upgrade {
		// Optional: install requirements.txt from any configured library
		for _, reqFile := range reqFiles {
			libName := filepath.Base(filepath.Dir(reqFile))
			emit(InstallEvent{
				Stage:   "installing_packages",
				Message: fmt.Sprintf("Installing dependencies from %s/requirements.txt...", libName),
			})
			reqWorkDir := filepath.Dir(reqFile)
			args := []string{"pip", "install", "--python", venvPython, "-r", reqFile}
			if err := runStreamingCmd(ctx, reqWorkDir, uvPath, args, "installing_packages", emit); err != nil {
				return InstallResult{}, fmt.Errorf("install %s/requirements.txt with uv: %w", libName, err)
			}
		}
	}

	// Step 3: Verify installation
	emit(InstallEvent{
		Stage:   "verifying",
		Message: "Verifying build123d installation...",
	})
	cand := ProbeExecutable(ctx, venvPython, "studio_venv", "")
	if cand.Error != "" {
		return InstallResult{}, fmt.Errorf("verify installed python: %s", cand.Error)
	}
	if !cand.HasBuild123d {
		return InstallResult{}, errors.New("installation completed, but build123d was not detected in the new virtual environment")
	}
	if !cand.Build123dSupported() {
		return InstallResult{}, fmt.Errorf("installation completed, but build123d %s is below the minimum required version %s", cand.Build123dVersion, MinBuild123dVersion)
	}
	if !cand.HasOCPTessellate {
		return InstallResult{}, errors.New("installation completed, but ocp_tessellate was not detected in the new virtual environment")
	}

	emit(InstallEvent{
		Stage:   "done",
		Message: "Python environment is ready!",
	})

	return InstallResult{
		PythonPath: venvPython,
		Candidate:  cand,
	}, nil
}

// venvDir is the virtual environment this run targets.
func (o InstallOptions) venvDir() (string, error) {
	if dir := ExpandPath(o.TargetVenvDir); dir != "" {
		return dir, nil
	}
	dir, err := config.StudioVenvDir()
	if err != nil {
		return "", fmt.Errorf("resolve studio venv directory: %w", err)
	}
	return dir, nil
}

// uvPath is the uv executable to run, bootstrapping it when none is installed.
func (o InstallOptions) uvPath(ctx context.Context, emit func(InstallEvent)) (string, error) {
	if uv := ExpandPath(o.UVPath); uv != "" {
		return uv, nil
	}
	uv, err := EnsureUV(ctx, emit)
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

func runStreamingCmd(
	ctx context.Context,
	workDir string,
	binary string,
	args []string,
	stage string,
	emit func(InstallEvent),
) error {
	cmd := exec.CommandContext(ctx, binary, args...)
	configureCmd(cmd)
	if workDir != "" {
		if st, err := os.Stat(workDir); err == nil && st.IsDir() {
			cmd.Dir = workDir
		}
	}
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

	var lastLines []string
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
			lastLines = append(lastLines, line)
			if len(lastLines) > 12 {
				lastLines = lastLines[len(lastLines)-12:]
			}
			if emit != nil {
				emit(InstallEvent{
					Stage:   stage,
					LogLine: line,
				})
			}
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
		if len(lastLines) > 0 {
			return fmt.Errorf("%w: %s", waitErr, lastLines[len(lastLines)-1])
		}
		return waitErr
	}
	return nil
}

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
	seen := map[string]struct{}{}
	for _, root := range libraryRoots {
		clean := ExpandPath(root)
		if clean == "" {
			continue
		}
		reqFile := filepath.Join(clean, "requirements.txt")
		key := reqFile
		if runtime.GOOS == "windows" {
			key = strings.ToLower(key)
		}
		if _, dup := seen[key]; dup {
			continue
		}
		if st, err := os.Stat(reqFile); err == nil && !st.IsDir() {
			seen[key] = struct{}{}
			out = append(out, reqFile)
		}
	}
	return out
}
