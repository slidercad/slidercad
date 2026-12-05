// Package workertest builds worker filesystems for tests that start a stub Python worker.
package workertest

import (
	"io/fs"
	"testing/fstest"
)

// StubFS returns a worker filesystem whose slidercad_worker package runs script as its
// __main__, the way the Manager launches the real worker (`python -m slidercad_worker`).
func StubFS(script string) fs.FS {
	return fstest.MapFS{
		"slidercad_worker/__init__.py": {Data: nil},
		"slidercad_worker/__main__.py": {Data: []byte(script)},
	}
}
