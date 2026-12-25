package remote

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// ensureNoSymlink verifies via os.Lstat that neither absDest nor any intermediate
// or final path component up to outPath is an existing symlink or junction.
func ensureNoSymlink(absDest, outPath string) error {
	if info, err := os.Lstat(absDest); err == nil {
		if fsutil.IsLink(absDest, info) {
			return fmt.Errorf("refusing to write through symlink: %s", absDest)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}

	rel, err := filepath.Rel(absDest, outPath)
	if err != nil {
		return err
	}
	if rel == "." {
		return nil
	}
	cur := absDest
	for _, seg := range strings.Split(rel, string(os.PathSeparator)) {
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
			return fmt.Errorf("refusing to write through symlink: %s", cur)
		}
	}
	return nil
}

// extractZip unpacks the archive into absDest, without the archive's single top-level folder if it has
// one. Nothing is written outside absDest or through a link, and the size limits hold whatever sizes the
// archive claims.
func extractZip(ctx context.Context, zipPath, absDest string, emit func(DownloadProgress)) error {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return fmt.Errorf("open zip archive: %w", err)
	}
	defer zr.Close()
	totalFiles := len(zr.File)
	if totalFiles > maxZipEntries {
		return fmt.Errorf("archive contains too many entries (%d > %d)", totalFiles, maxZipEntries)
	}

	if err := ensureNoSymlink(absDest, absDest); err != nil {
		return err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return fmt.Errorf("create target directory: %w", err)
	}

	rootPrefix := detectSingleRootPrefix(zr.File)
	var processed, filesAdded int
	var totalExtracted int64
	lastEmit := time.Now()
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return err
		}
		relName, err := entryName(f, rootPrefix)
		if err != nil {
			return err
		}
		if relName == "" {
			continue
		}
		outPath := filepath.Join(absDest, filepath.FromSlash(relName))
		if !isInside(absDest, outPath) {
			return fmt.Errorf("unsafe archive path detected: %q", f.Name)
		}
		if err := ensureNoSymlink(absDest, outPath); err != nil {
			return err
		}

		processed++
		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(outPath, 0o755); err != nil {
				return fmt.Errorf("create directory %s: %w", relName, err)
			}
			continue
		}
		written, err := extractFile(f, relName, outPath, maxTotalExtractedBytes-totalExtracted)
		if err != nil {
			return err
		}
		totalExtracted += written
		filesAdded++

		if time.Since(lastEmit) >= progressInterval {
			emit(DownloadProgress{
				Stage:          "extracting",
				Message:        fmt.Sprintf("Extracting files (%d / %d)...", processed, totalFiles),
				FilesExtracted: processed,
				TotalFiles:     totalFiles,
			})
			lastEmit = time.Now()
		}
	}

	emit(DownloadProgress{
		Stage:          "extracting",
		Message:        fmt.Sprintf("Extracted %d files.", filesAdded),
		FilesExtracted: processed,
		TotalFiles:     totalFiles,
	})
	return nil
}

// entryName returns an entry's slash-separated path without the archive's root folder, or "" when that
// leaves nothing to extract. It refuses links and paths that lead elsewhere.
func entryName(f *zip.File, rootPrefix string) (string, error) {
	if f.Mode()&os.ModeSymlink != 0 {
		return "", fmt.Errorf("archive contains unsupported symlink entry: %q", f.Name)
	}
	// The zip format uses forward slashes, but not every program that writes one does.
	name := strings.ReplaceAll(f.Name, `\`, "/")
	if err := validateZipEntryPath(name); err != nil {
		return "", err
	}
	name = strings.TrimPrefix(strings.TrimPrefix(name, rootPrefix), "/")
	// What is left could be absolute now, as in "root/C:/file".
	return name, validateZipEntryPath(name)
}

func isInside(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) && !filepath.IsAbs(rel)
}

// extractFile writes one file, of which no more than remaining bytes may be left to extract, and returns its size.
func extractFile(f *zip.File, relName, outPath string, remaining int64) (int64, error) {
	if f.UncompressedSize64 > uint64(maxSingleFileBytes) {
		return 0, fmt.Errorf("archive entry %q exceeds single-file limit (%d bytes)", relName, maxSingleFileBytes)
	}
	if int64(f.UncompressedSize64) > remaining {
		return 0, fmt.Errorf("archive total uncompressed size exceeds limit (%d bytes)", maxTotalExtractedBytes)
	}
	if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
		return 0, fmt.Errorf("create parent directory for %s: %w", relName, err)
	}
	written, err := copyZipEntryToFile(f, outPath, remaining)
	if err != nil {
		return 0, fmt.Errorf("extract %s: %w", relName, err)
	}
	return written, nil
}

func validateZipEntryPath(p string) error {
	if strings.HasPrefix(p, "/") || (len(p) >= 2 && p[1] == ':') {
		return fmt.Errorf("unsafe absolute archive path: %q", p)
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == ".." {
			return fmt.Errorf("unsafe parent traversal in archive path: %q", p)
		}
	}
	return nil
}

func detectSingleRootPrefix(files []*zip.File) string {
	var root string
	for _, f := range files {
		name := strings.ReplaceAll(f.Name, `\`, "/")
		name = strings.TrimPrefix(name, "/")
		if name == "" {
			continue
		}
		idx := strings.Index(name, "/")
		if idx <= 0 {
			// File directly at archive root -> do not strip a prefix
			return ""
		}
		seg := name[:idx+1]
		if root == "" {
			root = seg
		} else if root != seg {
			return ""
		}
	}
	return root
}

func copyZipEntryToFile(f *zip.File, outPath string, remainingTotal int64) (int64, error) {
	rc, err := f.Open()
	if err != nil {
		return 0, err
	}
	defer rc.Close()

	mode := os.FileMode(0o644)
	if f.Mode()&0o111 != 0 {
		mode = 0o755
	}

	out, err := os.OpenFile(outPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return 0, err
	}

	limit := min(maxSingleFileBytes, remainingTotal)
	written, copyErr := io.Copy(out, io.LimitReader(rc, limit+1))
	closeErr := out.Close()

	if copyErr != nil {
		_ = os.Remove(outPath)
		return 0, copyErr
	}
	if written > maxSingleFileBytes {
		_ = os.Remove(outPath)
		return 0, fmt.Errorf("entry exceeds maximum single-file size (%d bytes)", maxSingleFileBytes)
	}
	if written > remainingTotal {
		_ = os.Remove(outPath)
		return 0, fmt.Errorf("archive total uncompressed size exceeds limit (%d bytes)", maxTotalExtractedBytes)
	}
	if closeErr != nil {
		return 0, closeErr
	}
	return written, nil
}
