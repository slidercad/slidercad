// Package libraries installs, tracks and updates model libraries downloaded
// from GitHub. A downloaded library's folder stays byte-identical to upstream;
// where it came from is recorded in config.json as config.LibraryOrigin.
package libraries

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// skippedByHash reports whether a directory entry is left out of TreeHash.
// These are things a library's own archive never contains but that appear in
// a library folder in use: virtual environments, bytecode, Finder litter, and
// dot-directories such as .git, .agents or .claude. An update carries the
// skipped directories across instead of deleting them.
func skippedByHash(name string, isDir bool) bool {
	if isDir {
		return name == "venv" || name == "__pycache__" || strings.HasPrefix(name, ".")
	}
	return name == ".DS_Store" || strings.HasSuffix(name, ".pyc")
}

// TreeHash returns a "sha256:<hex>" digest of a library folder's files, in
// the same form as the agent skill hash: sorted slash-separated paths, line
// endings normalized, each file framed by its path and length. Links are
// hashed by their target and never followed.
func TreeHash(root string) (string, error) {
	type entry struct {
		rel  string
		abs  string
		link bool
	}
	var entries []entry
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		link := fsutil.IsLink(path, info)
		if d.IsDir() && !link && skippedByHash(d.Name(), true) {
			return filepath.SkipDir
		}
		if (d.IsDir() && !link) || skippedByHash(d.Name(), false) {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		entries = append(entries, entry{rel: filepath.ToSlash(rel), abs: path, link: link})
		if link && d.IsDir() {
			return filepath.SkipDir
		}
		return nil
	})
	if err != nil {
		return "", fmt.Errorf("hash library %s: %w", root, err)
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].rel < entries[j].rel })

	h := sha256.New()
	for _, e := range entries {
		var data []byte
		if e.link {
			target, err := os.Readlink(e.abs)
			if err != nil {
				return "", fmt.Errorf("hash library link %s: %w", e.rel, err)
			}
			data = []byte("link:" + filepath.ToSlash(target))
		} else {
			data, err = os.ReadFile(e.abs)
			if err != nil {
				return "", fmt.Errorf("hash library file %s: %w", e.rel, err)
			}
			data = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		}
		fmt.Fprintf(h, "%s\x00%d\x00", e.rel, len(data))
		h.Write(data)
	}
	return "sha256:" + hex.EncodeToString(h.Sum(nil)), nil
}
