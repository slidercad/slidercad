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
	if home == "" && runtime.GOOS == "windows" {
		home = strings.TrimSpace(os.Getenv("USERPROFILE"))
	}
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
	if lookPath != nil {
		if p, err := lookPath("uv"); err == nil && strings.TrimSpace(p) != "" {
			return p, true
		}
	}

	var candidates []string
	if studioUV != "" {
		candidates = append(candidates, studioUV)
	}
	if goos == "windows" {
		if home != "" {
			candidates = append(candidates,
				filepath.Join(home, ".local", "bin", "uv.exe"),
				filepath.Join(home, ".cargo", "bin", "uv.exe"),
			)
		}
		if localAppData != "" {
			candidates = append(candidates,
				filepath.Join(localAppData, "uv", "uv.exe"),
				filepath.Join(localAppData, "Programs", "uv", "uv.exe"),
			)
		}
		if programFiles != "" {
			candidates = append(candidates, filepath.Join(programFiles, "uv", "uv.exe"))
		}
	} else {
		if home != "" {
			candidates = append(candidates,
				filepath.Join(home, ".local", "bin", "uv"),
				filepath.Join(home, ".cargo", "bin", "uv"),
			)
		}
		candidates = append(candidates,
			"/opt/homebrew/bin/uv",
			"/usr/local/bin/uv",
			"/usr/bin/uv",
		)
	}

	for _, c := range candidates {
		if c == "" {
			continue
		}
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
