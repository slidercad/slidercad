package setup

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/fsutil"
)

// SyncCLIFiles makes dst hold exactly the Python packages in trees: slidercad-cli runs
// `python -m slidercad_cli` with dst on PYTHONPATH, so the CLI, the worker it drives and the
// bundled slidercad package must sit side by side there and match the app that wrote them.
// Each tree holds packages at its top level (slidercad_cli/, slidercad_worker/, slidercad/).
// Unchanged files keep their mtime, and anything else in dst, such as a module a newer
// release dropped, is removed so it cannot be imported by mistake. The entry point comes last:
// slidercad-cli may run meanwhile, and takes it for the sign that the rest is there.
func SyncCLIFiles(dst string, trees ...fs.FS) error {
	want := map[string]bool{}
	var entryPoint []byte
	for _, tree := range trees {
		err := fs.WalkDir(tree, ".", func(p string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if d.Name() == "__pycache__" {
					return fs.SkipDir
				}
				return nil
			}
			data, err := fs.ReadFile(tree, p)
			if err != nil {
				return err
			}
			rel := filepath.FromSlash(p)
			want[rel] = true
			if p == config.CLIEntryPoint {
				entryPoint = data
				return nil
			}
			return fsutil.WriteFileAtomicIfChanged(filepath.Join(dst, rel), data, 0o644)
		})
		if err != nil {
			return fmt.Errorf("write CLI files to %s: %w", dst, err)
		}
	}
	if err := removeUnwanted(dst, want); err != nil {
		return err
	}
	if entryPoint == nil {
		return nil
	}
	return fsutil.WriteFileAtomicIfChanged(filepath.Join(dst, filepath.FromSlash(config.CLIEntryPoint)), entryPoint, 0o644)
}

// removeUnwanted deletes every file under dst whose relative path is not in want, and every
// folder left with nothing wanted in it.
func removeUnwanted(dst string, want map[string]bool) error {
	keepDirs := map[string]bool{}
	for rel := range want {
		for dir := filepath.Dir(rel); dir != "."; dir = filepath.Dir(dir) {
			keepDirs[dir] = true
		}
	}
	return filepath.WalkDir(dst, func(p string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(dst, p)
		if err != nil || rel == "." {
			return err
		}
		if d.IsDir() {
			if keepDirs[rel] {
				return nil
			}
			if err := os.RemoveAll(p); err != nil {
				return fmt.Errorf("remove stale CLI folder %s: %w", p, err)
			}
			return fs.SkipDir
		}
		if want[rel] {
			return nil
		}
		if err := os.Remove(p); err != nil {
			return fmt.Errorf("remove stale CLI file %s: %w", p, err)
		}
		return nil
	})
}
