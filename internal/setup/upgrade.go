package setup

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/proctree"
)

// UpgradePreview is what uv would change if the CAD packages were upgraded.
type UpgradePreview struct {
	HasUpdates   bool
	SummaryLines []string
}

// PreviewUpgrade runs the upgrade's uv command with --dry-run against the managed venv. A dry
// run changes no files, so it is safe while the worker is running.
func PreviewUpgrade(ctx context.Context, opts InstallOptions) (UpgradePreview, error) {
	venvDir, err := opts.venvDir()
	if err != nil {
		return UpgradePreview{}, err
	}
	venvPython := config.VenvPythonExecutable(venvDir)
	if _, err := os.Stat(venvPython); err != nil {
		return UpgradePreview{}, fmt.Errorf("virtual environment python not found at %s", venvPython)
	}
	uvPath, err := opts.uvPath(ctx, nil)
	if err != nil {
		return UpgradePreview{}, err
	}

	args, dir := cadInstallPlan(venvPython, filepath.Dir(venvDir), true, FindRequirementsFiles(opts.LibraryRoots))
	args = append(args, "--dry-run")
	cmd := exec.CommandContext(ctx, uvPath, args...)
	proctree.HideConsole(cmd)
	if st, err := os.Stat(dir); err == nil && st.IsDir() {
		cmd.Dir = dir
	}
	// uv prints its plan on stderr.
	var out bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &out
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return UpgradePreview{}, ctx.Err()
		}
		return UpgradePreview{}, fmt.Errorf("preview upgrade with uv: %w: %s", err, lastLine(out.String()))
	}
	return parseUpgradePreview(out.String()), nil
}

// parseUpgradePreview picks the package changes (" - name==old", " + name==new") out of uv's
// dry-run output, ignoring progress and summary lines.
func parseUpgradePreview(output string) UpgradePreview {
	preview := UpgradePreview{SummaryLines: []string{}}
	for _, line := range strings.Split(output, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "+ "):
			preview.HasUpdates = true
			preview.SummaryLines = append(preview.SummaryLines, line)
		case strings.HasPrefix(line, "- "):
			preview.SummaryLines = append(preview.SummaryLines, line)
		}
	}
	return preview
}

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(lines[len(lines)-1])
}

// IsLockedFileError reports whether err is uv failing because another process holds a file in the
// environment open, which on Windows is "Access is denied" (os error 5) or a sharing violation.
func IsLockedFileError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, marker := range []string{"access is denied", "os error 5", "os error 32", "used by another process"} {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}
