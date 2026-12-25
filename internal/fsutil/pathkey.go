package fsutil

import (
	"path/filepath"
	"runtime"
	"strings"
)

// PathKey returns path in the form to compare or deduplicate paths by: cleaned, and in lower case
// on Windows, where names differing only in case are the same file.
func PathKey(path string) string {
	clean := filepath.Clean(path)
	if runtime.GOOS == "windows" {
		return strings.ToLower(clean)
	}
	return clean
}
