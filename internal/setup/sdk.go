package setup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/proctree"
)

var sdkVersionRe = regexp.MustCompile(`(?m)^__version__\s*=\s*"([^"]+)"`)

// SDKVersion reads the slidercad Python package version from an embedded python/
// filesystem. __version__ is the package's only version; pyproject.toml reads it too.
func SDKVersion(sdkFS fs.FS) (string, error) {
	if sdkFS == nil {
		return "", errors.New("embedded slidercad Python package is not configured")
	}
	raw, err := fs.ReadFile(sdkFS, "slidercad/__init__.py")
	if err != nil {
		return "", fmt.Errorf("read embedded slidercad/__init__.py: %w", err)
	}
	match := sdkVersionRe.FindSubmatch(raw)
	if len(match) < 2 || strings.TrimSpace(string(match[1])) == "" {
		return "", errors.New("__version__ not found in embedded slidercad/__init__.py")
	}
	return strings.TrimSpace(string(match[1])), nil
}

// BuildSDKWheel packages the embedded pure-Python slidercad module into a PEP 427
// py3-none-any wheel inside outDir so uv/pip can install it completely offline without
// fetching a PEP 517 build backend.
func BuildSDKWheel(sdkFS fs.FS, outDir string) (wheelPath, version string, err error) {
	version, err = SDKVersion(sdkFS)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", "", fmt.Errorf("create wheel output dir: %w", err)
	}
	files, err := sdkPackageFiles(sdkFS)
	if err != nil {
		return "", "", err
	}

	wheelPath = filepath.Join(outDir, fmt.Sprintf("slidercad-%s-py3-none-any.whl", version))
	f, err := os.OpenFile(wheelPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", fmt.Errorf("create wheel file: %w", err)
	}
	if err := writeWheel(f, sdkFS, files, version); err != nil {
		_ = f.Close()
		return "", "", err
	}
	if err := f.Close(); err != nil {
		return "", "", fmt.Errorf("close wheel file: %w", err)
	}
	return wheelPath, version, nil
}

// sdkPackageFiles lists the files of the embedded slidercad package in sorted order.
func sdkPackageFiles(sdkFS fs.FS) ([]string, error) {
	var files []string
	err := fs.WalkDir(sdkFS, "slidercad", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return nil
		}
		files = append(files, p)
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk embedded slidercad package: %w", err)
	}
	if len(files) == 0 {
		return nil, errors.New("embedded slidercad package contains no files")
	}
	slices.Sort(files)
	return files, nil
}

// writeWheel writes the wheel archive: the package files, then the metadata PEP 427 asks for, ending
// with RECORD, which lists the hash and size of everything before it.
func writeWheel(out io.Writer, sdkFS fs.FS, files []string, version string) error {
	zw := zip.NewWriter(out)
	var records []string
	writeEntry := func(name string, data []byte) error {
		w, err := zw.Create(name)
		if err != nil {
			return err
		}
		if _, err := w.Write(data); err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		records = append(records, fmt.Sprintf("%s,sha256=%s,%d", name, base64.RawURLEncoding.EncodeToString(sum[:]), len(data)))
		return nil
	}

	for _, rel := range files {
		data, err := fs.ReadFile(sdkFS, rel)
		if err != nil {
			return fmt.Errorf("read embedded %s: %w", rel, err)
		}
		if err := writeEntry(rel, data); err != nil {
			return fmt.Errorf("write %s to wheel: %w", rel, err)
		}
	}

	distInfo := fmt.Sprintf("slidercad-%s.dist-info", version)
	metadata := fmt.Sprintf(
		"Metadata-Version: 2.1\n"+
			"Name: slidercad\n"+
			"Version: %s\n"+
			"Summary: Parameter metadata, cross-library imports, and standalone export helpers for SliderCAD build123d models.\n"+
			"License: Apache-2.0\n"+
			"Requires-Python: >=3.11\n",
		version,
	)
	if err := writeEntry(distInfo+"/METADATA", []byte(metadata)); err != nil {
		return fmt.Errorf("write METADATA to wheel: %w", err)
	}
	wheelMeta := "Wheel-Version: 1.0\nGenerator: slidercad\nRoot-Is-Purelib: true\nTag: py3-none-any\n"
	if err := writeEntry(distInfo+"/WHEEL", []byte(wheelMeta)); err != nil {
		return fmt.Errorf("write WHEEL to wheel: %w", err)
	}
	// RECORD lists itself without a hash, which it cannot know.
	recordName := distInfo + "/RECORD"
	if err := writeEntry(recordName, []byte(strings.Join(append(records, recordName+",,"), "\n")+"\n")); err != nil {
		return fmt.Errorf("write RECORD to wheel: %w", err)
	}
	if err := zw.Close(); err != nil {
		return fmt.Errorf("close wheel archive: %w", err)
	}
	return nil
}

// installSDKPackage builds and installs the bundled slidercad wheel into pythonPath
// via uv pip install (offline, --no-deps --force-reinstall). It does nothing without an sdkFS.
func installSDKPackage(
	ctx context.Context,
	uvPath string,
	pythonPath string,
	sdkFS fs.FS,
	report reporter,
) error {
	if sdkFS == nil {
		return nil
	}
	tmpDir, err := os.MkdirTemp("", "slidercad-sdk-wheel-*")
	if err != nil {
		return fmt.Errorf("create temporary wheel dir: %w", err)
	}
	defer os.RemoveAll(tmpDir)

	wheelPath, version, err := BuildSDKWheel(sdkFS, tmpDir)
	if err != nil {
		return err
	}
	report.message("installing_packages", "Installing bundled slidercad %s package...", version)
	args := []string{
		"pip", "install",
		"--python", pythonPath,
		"--no-deps",
		"--force-reinstall",
		wheelPath,
	}
	if err := runStreamingCmd(ctx, tmpDir, uvPath, args, "installing_packages", report); err != nil {
		return fmt.Errorf("install bundled slidercad package with uv: %w", err)
	}
	return nil
}

// EnsureManagedVenvSDK ensures SliderCAD's shared managed virtual environment has the
// bundled version of the slidercad package installed (so VS Code / Pylance and standalone
// CLI runs match the running app). Unmanaged user environments are never modified.
func EnsureManagedVenvSDK(ctx context.Context, pythonPath string, sdkFS fs.FS) error {
	if sdkFS == nil || strings.TrimSpace(pythonPath) == "" {
		return nil
	}
	managedPy := config.StudioVenvPython()
	if managedPy == "" || !config.SamePath(pythonPath, managedPy) {
		return nil
	}
	if _, err := os.Stat(managedPy); err != nil {
		return nil
	}

	wantVer, err := SDKVersion(sdkFS)
	if err != nil {
		return err
	}

	cmd := exec.CommandContext(ctx, managedPy, "-c", "import slidercad; print(getattr(slidercad, '__version__', ''))")
	proctree.HideConsole(cmd)
	if out, err := cmd.Output(); err == nil && strings.TrimSpace(string(out)) == wantVer {
		return nil
	}

	uvPath, ok := FindUV()
	if !ok {
		return nil
	}
	return installSDKPackage(ctx, uvPath, managedPy, sdkFS, nil)
}
