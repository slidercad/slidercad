package setup

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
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
func BuildSDKWheel(sdkFS fs.FS, outDir string) (string, string, error) {
	version, err := SDKVersion(sdkFS)
	if err != nil {
		return "", "", err
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		return "", "", fmt.Errorf("create wheel output dir: %w", err)
	}

	var pkgFiles []string
	err = fs.WalkDir(sdkFS, "slidercad", func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if d.IsDir() {
			if d.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return nil
		}
		pkgFiles = append(pkgFiles, p)
		return nil
	})
	if err != nil {
		return "", "", fmt.Errorf("walk embedded slidercad package: %w", err)
	}
	if len(pkgFiles) == 0 {
		return "", "", errors.New("embedded slidercad package contains no files")
	}
	sort.Strings(pkgFiles)

	wheelName := fmt.Sprintf("slidercad-%s-py3-none-any.whl", version)
	wheelPath := filepath.Join(outDir, wheelName)
	f, err := os.OpenFile(wheelPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return "", "", fmt.Errorf("create wheel file: %w", err)
	}

	zw := zip.NewWriter(f)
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
		digest := base64.RawURLEncoding.EncodeToString(sum[:])
		records = append(records, fmt.Sprintf("%s,sha256=%s,%s", name, digest, strconv.Itoa(len(data))))
		return nil
	}

	for _, rel := range pkgFiles {
		data, err := fs.ReadFile(sdkFS, rel)
		if err != nil {
			_ = zw.Close()
			_ = f.Close()
			return "", "", fmt.Errorf("read embedded %s: %w", rel, err)
		}
		if err := writeEntry(path.Clean(rel), data); err != nil {
			_ = zw.Close()
			_ = f.Close()
			return "", "", fmt.Errorf("write %s to wheel: %w", rel, err)
		}
	}

	distInfo := fmt.Sprintf("slidercad-%s.dist-info", version)
	metadata := fmt.Sprintf(
		"Metadata-Version: 2.1\n"+
			"Name: slidercad\n"+
			"Version: %s\n"+
			"Summary: Parameter metadata, cross-library imports, and standalone export helpers for SliderCAD build123d models.\n"+
			"License: Apache-2.0\n"+
			"Requires-Python: >=3.10\n",
		version,
	)
	if err := writeEntry(distInfo+"/METADATA", []byte(metadata)); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", "", fmt.Errorf("write METADATA to wheel: %w", err)
	}

	wheelMeta := "Wheel-Version: 1.0\nGenerator: slidercad\nRoot-Is-Purelib: true\nTag: py3-none-any\n"
	if err := writeEntry(distInfo+"/WHEEL", []byte(wheelMeta)); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", "", fmt.Errorf("write WHEEL to wheel: %w", err)
	}

	recordName := distInfo + "/RECORD"
	records = append(records, recordName+",,")
	recordWriter, err := zw.Create(recordName)
	if err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", "", fmt.Errorf("create RECORD in wheel: %w", err)
	}
	if _, err := recordWriter.Write([]byte(strings.Join(records, "\n") + "\n")); err != nil {
		_ = zw.Close()
		_ = f.Close()
		return "", "", fmt.Errorf("write RECORD to wheel: %w", err)
	}

	if err := zw.Close(); err != nil {
		_ = f.Close()
		return "", "", fmt.Errorf("close wheel archive: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", "", fmt.Errorf("close wheel file: %w", err)
	}
	return wheelPath, version, nil
}

// InstallSDKPackage builds and installs the bundled slidercad wheel into pythonPath
// via uv pip install (offline, --no-deps --force-reinstall).
func InstallSDKPackage(
	ctx context.Context,
	uvPath string,
	pythonPath string,
	sdkFS fs.FS,
	emit func(InstallEvent),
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
	if emit != nil {
		emit(InstallEvent{
			Stage:   "installing_packages",
			Message: fmt.Sprintf("Installing bundled slidercad %s package...", version),
		})
	}
	args := []string{
		"pip", "install",
		"--python", pythonPath,
		"--no-deps",
		"--force-reinstall",
		wheelPath,
	}
	if err := runStreamingCmd(ctx, tmpDir, uvPath, args, "installing_packages", emit); err != nil {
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
	configureCmd(cmd)
	if out, err := cmd.Output(); err == nil && strings.TrimSpace(string(out)) == wantVer {
		return nil
	}

	uvPath, ok := FindUV()
	if !ok {
		return nil
	}
	return InstallSDKPackage(ctx, uvPath, managedPy, sdkFS, nil)
}
