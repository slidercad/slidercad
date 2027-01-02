package fsutil

import (
	"errors"
	"fmt"
	"os"
)

// Rollback keeps originals for a sequence of atomic writes, including writes
// made by the worker. The caller serializes access and defers Finish(&err).
type Rollback struct {
	originals []originalFile
}

type originalFile struct {
	path    string
	data    []byte
	mode    os.FileMode
	existed bool
}

// Capture records a file immediately before it may be changed.
func (r *Rollback) Capture(path string) error {
	original := originalFile{path: path}
	info, err := os.Lstat(path)
	if err == nil {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%s is not a regular file", path)
		}
		original.mode = info.Mode().Perm()
		original.existed = true
		original.data, err = os.ReadFile(path)
		if err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}
	r.originals = append(r.originals, original)
	return nil
}

// Finish restores the files in reverse order if the operation failed.
func (r *Rollback) Finish(result *error) {
	if *result == nil {
		return
	}
	for i := len(r.originals) - 1; i >= 0; i-- {
		f := r.originals[i]
		var err error
		if f.existed {
			err = WriteFileAtomicIfChanged(f.path, f.data, f.mode)
		} else {
			err = os.Remove(f.path)
			if os.IsNotExist(err) {
				err = nil
			}
		}
		if err != nil {
			*result = errors.Join(*result, fmt.Errorf("restore %s: %w", f.path, err))
		}
	}
}
