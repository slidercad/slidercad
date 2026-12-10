// Package fsutil holds small filesystem helpers shared across SliderCAD.
package fsutil

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"time"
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

// WriteFileAtomic writes data to path through a temporary file in the same
// directory followed by a rename, creating parent directories as needed. The
// temporary file is fsynced before the rename so a crash leaves either the old
// contents or the complete new ones, never a truncated file.
func WriteFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpName)
		}
	}()

	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Chmod(tmpName, perm); err != nil {
		return err
	}
	if err := RenameWithRetry(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	return nil
}

// WriteFileAtomicIfChanged writes data to path via WriteFileAtomic unless the
// file already holds exactly those bytes, leaving its mtime untouched when the
// contents would not change.
func WriteFileAtomicIfChanged(path string, data []byte, perm os.FileMode) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, data) {
		return nil
	}
	return WriteFileAtomic(path, data, perm)
}

// RenameWithRetry renames src to dst, riding out the transient locks an antivirus
// scanner or indexer holds on Windows, where os.Rename fails with a permission
// error that succeeds moments later.
func RenameWithRetry(src, dst string) error {
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		err = os.Rename(src, dst)
		if err == nil {
			return nil
		}
		if runtime.GOOS != "windows" && !os.IsPermission(err) {
			return err
		}
		time.Sleep(time.Duration(attempt+1) * 15 * time.Millisecond)
	}
	return err
}

// UniquePath returns base when nothing exists there, and otherwise base.1,
// base.2, ... for the first name that is free. Backups are named from a
// timestamp, so two made in the same second must not overwrite each other.
func UniquePath(base string) string {
	candidate := base
	for i := 1; ; i++ {
		if _, err := os.Lstat(candidate); err != nil {
			return candidate
		}
		candidate = fmt.Sprintf("%s.%d", base, i)
	}
}
