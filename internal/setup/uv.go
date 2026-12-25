package setup

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
)

const (
	// ManagedPythonVersion is the Python minor version provisioned by uv for SliderCAD's shared venv.
	ManagedPythonVersion = "3.14"

	// PinnedUVVersion is the verified astral-sh/uv release downloaded when uv is not already installed.
	PinnedUVVersion = "0.13.10"
)

// ensureUV returns the path to an existing uv executable if found on PATH, in standard
// user locations, or in SliderCAD's managed tools directory. If uv is not installed, it
// downloads the pinned astral-sh/uv release, verifies its SHA-256 digest, and installs
// it atomically into SliderCAD's managed tools directory.
func ensureUV(ctx context.Context, report reporter) (string, error) {
	if existing, ok := FindUV(); ok {
		return existing, nil
	}
	asset, err := uvAssetForPlatform(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	targetPath, err := config.StudioUVPath()
	if err != nil {
		return "", fmt.Errorf("resolve studio uv path: %w", err)
	}
	d := uvDownload{baseURL: uvReleaseBaseURL, asset: asset, targetPath: targetPath}
	if err := downloadUV(ctx, d, report); err != nil {
		return "", err
	}
	return targetPath, nil
}

// FindUV locates the `uv` executable on PATH, in SliderCAD's managed tools directory,
// or in standard per-OS installation directories.
func FindUV() (string, bool) {
	home, _ := os.UserHomeDir()
	studioUV, _ := config.StudioUVPath()
	return findUVForOS(
		runtime.GOOS,
		home,
		strings.TrimSpace(os.Getenv("LOCALAPPDATA")),
		strings.TrimSpace(os.Getenv("ProgramFiles")),
		studioUV,
		exec.LookPath,
	)
}

func findUVForOS(
	goos string,
	home string,
	localAppData string,
	programFiles string,
	studioUV string,
	lookPath func(string) (string, error),
) (string, bool) {
	if p, err := lookPath("uv"); err == nil && strings.TrimSpace(p) != "" {
		return p, true
	}

	name := "uv"
	if goos == "windows" {
		name = "uv.exe"
	}
	candidates := []string{studioUV}
	if home != "" {
		candidates = append(candidates,
			filepath.Join(home, ".local", "bin", name),
			filepath.Join(home, ".cargo", "bin", name),
		)
	}
	if goos == "windows" {
		if localAppData != "" {
			candidates = append(candidates,
				filepath.Join(localAppData, "uv", name),
				filepath.Join(localAppData, "Programs", "uv", name),
			)
		}
		if programFiles != "" {
			candidates = append(candidates, filepath.Join(programFiles, "uv", name))
		}
	} else {
		candidates = append(candidates,
			"/opt/homebrew/bin/uv",
			"/usr/local/bin/uv",
			"/usr/bin/uv",
		)
	}

	for _, c := range candidates {
		if isExecutableFile(c, goos) {
			return c, true
		}
	}
	return "", false
}

func isExecutableFile(p, goos string) bool {
	st, err := os.Stat(p)
	if err != nil || st.IsDir() {
		return false
	}
	if goos == "windows" {
		return true
	}
	return st.Mode()&0o111 != 0
}
