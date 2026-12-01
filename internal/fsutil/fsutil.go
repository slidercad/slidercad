// Package fsutil holds small filesystem helpers shared across SliderCAD.
package fsutil

import (
	"io/fs"
	"os"
)

// IsLink reports whether info, the result of os.Lstat(path), describes a symlink
// or a Windows junction. Go reports a junction as an irregular non-directory
// rather than as a symlink. Irregular files without a link target, such as cloud
// storage placeholders, are not links.
func IsLink(path string, info fs.FileInfo) bool {
	if info.Mode()&fs.ModeSymlink != 0 {
		return true
	}
	if info.Mode()&fs.ModeIrregular == 0 || info.IsDir() {
		return false
	}
	_, err := os.Readlink(path)
	return err == nil
}
