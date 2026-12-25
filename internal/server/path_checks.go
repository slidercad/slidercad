package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

var validLibraryIDPattern = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)

func isWindowsReservedDeviceName(name string) bool {
	head, _, _ := strings.Cut(name, ".")
	switch strings.ToUpper(head) {
	case "CON", "PRN", "AUX", "NUL",
		"COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9":
		return true
	default:
		return false
	}
}

func refuseSymlink(path string) *refusal {
	return refuse(http.StatusConflict, "symlink_not_allowed", "refusing to write through symlink: %s", path)
}

// rejectSymlinkTarget refuses a target that is a link, or whose nearest existing parent is one.
func rejectSymlinkTarget(target string) error {
	cur := filepath.Clean(target)
	for {
		info, err := os.Lstat(cur)
		if err == nil {
			if fsutil.IsLink(cur, info) {
				return refuseSymlink(cur)
			}
			return nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return nil
		}
		cur = parent
	}
}

// ensureNoSymlinkTree refuses a link anywhere from root down to outPath.
func ensureNoSymlinkTree(root, outPath string) error {
	if err := rejectSymlinkTarget(root); err != nil {
		return err
	}
	rel, err := filepath.Rel(root, outPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	cur := root
	for _, seg := range strings.Split(rel, string(filepath.Separator)) {
		if seg == "" || seg == "." {
			continue
		}
		cur = filepath.Join(cur, seg)
		info, err := os.Lstat(cur)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil
			}
			return err
		}
		if fsutil.IsLink(cur, info) {
			return refuseSymlink(cur)
		}
	}
	return nil
}
