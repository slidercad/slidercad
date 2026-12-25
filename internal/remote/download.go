package remote

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

const (
	maxArchiveBytes int64 = 100 * 1024 * 1024 // 100 MiB
	maxZipEntries   int   = 5000

	// progressInterval keeps progress reports from outrunning whoever shows them.
	progressInterval = 100 * time.Millisecond
)

// Variables rather than constants so tests can lower them instead of writing
// hundreds of megabytes to prove they hold.
var (
	maxSingleFileBytes     int64 = 50 * 1024 * 1024  // 50 MiB
	maxTotalExtractedBytes int64 = 250 * 1024 * 1024 // 250 MiB
)

var defaultAllowedArchiveHosts = []string{
	"github.com",
	"codeload.github.com",
	"objects.githubusercontent.com",
}

// DownloadOptions configures one archive download.
type DownloadOptions struct {
	URL string
	// TargetDir must not exist or be empty: a downloaded library gets a folder of its own, so it
	// is never mixed into the user's files.
	TargetDir    string
	AllowedHosts []string
	// AllowLoopback also accepts http or https URLs on a loopback host, so tests
	// can serve archives locally. Production code never sets it: a loopback
	// target reached through a redirect would be a request to the user's own
	// machine.
	AllowLoopback bool
	// UserAgent is sent with the request; it defaults to "SliderCAD".
	UserAgent string
	// Label names what is downloading in progress messages, e.g. "SliderCAD Models".
	Label string
}

// DownloadProgress reports progress while downloading and extracting an archive.
type DownloadProgress struct {
	Stage           string // downloading, extracting, done
	Message         string
	BytesDownloaded int64
	TotalBytes      int64
	FilesExtracted  int
	TotalFiles      int
}

func isLoopbackHost(host string) bool {
	h := strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]"))
	if h == "localhost" || h == "127.0.0.1" || h == "::1" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

// UserAgent is the User-Agent SliderCAD sends for a given app version.
func UserAgent(version string) string {
	return "SliderCAD/" + version
}

// ValidateDownloadURL accepts HTTPS URLs on an allowlisted host (GitHub's
// archive hosts by default) with no credentials and the default port. With
// allowLoopback, http and https URLs on a loopback host are accepted as well.
func ValidateDownloadURL(rawURL string, allowedHosts []string, allowLoopback bool) error {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil {
		return fmt.Errorf("invalid download URL: %w", err)
	}
	scheme := strings.ToLower(parsed.Scheme)
	host := strings.TrimSuffix(strings.ToLower(parsed.Hostname()), ".")
	if host == "" {
		return errors.New("download URL missing host")
	}
	if parsed.User != nil {
		return errors.New("download URL must not contain credentials")
	}

	if allowLoopback && isLoopbackHost(host) {
		if scheme != "http" && scheme != "https" {
			return fmt.Errorf("unsupported URL scheme %q for loopback host", parsed.Scheme)
		}
		return nil
	}

	if scheme != "https" {
		return fmt.Errorf("refusing non-HTTPS archive URL %q", rawURL)
	}
	if parsed.Port() != "" {
		return fmt.Errorf("refusing archive URL with a non-default port: %q", rawURL)
	}

	allowlist := allowedHosts
	if len(allowlist) == 0 {
		allowlist = defaultAllowedArchiveHosts
	}
	for _, allowed := range allowlist {
		if strings.EqualFold(strings.TrimSpace(allowed), host) {
			return nil
		}
	}
	return fmt.Errorf("archive host %q is not in allowlist", host)
}

// OpenDownload requests rawURL if ValidateDownloadURL accepts it, and follows redirects only to URLs it
// accepts too. The caller checks the status of the response and closes its body.
func OpenDownload(ctx context.Context, rawURL string, allowedHosts []string, allowLoopback bool, userAgent string) (*http.Response, error) {
	if err := ValidateDownloadURL(rawURL, allowedHosts, allowLoopback); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	if userAgent == "" {
		userAgent = "SliderCAD"
	}
	req.Header.Set("User-Agent", userAgent)

	client := &http.Client{
		Timeout: 5 * time.Minute,
		CheckRedirect: func(r *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			return ValidateDownloadURL(r.URL.String(), allowedHosts, allowLoopback)
		},
	}
	return client.Do(req)
}

// SaveDownload copies the body of an archive download to dst and returns its size. It fails once the
// archive proves larger than maxBytes, whatever size the server claimed. kind says in error messages
// what sort of archive it is, such as "uv ", and may be empty. onProgress may be nil.
func SaveDownload(ctx context.Context, dst io.Writer, resp *http.Response, maxBytes int64, kind string, onProgress func(downloaded int64)) (int64, error) {
	tooLarge := fmt.Errorf("%sarchive exceeds maximum allowed size (%d bytes)", kind, maxBytes)
	if resp.ContentLength > maxBytes {
		return 0, tooLarge
	}
	body := io.LimitReader(resp.Body, maxBytes+1)
	buf := make([]byte, 32*1024)
	var downloaded int64
	for {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		n, readErr := body.Read(buf)
		if n > 0 {
			downloaded += int64(n)
			if downloaded > maxBytes {
				return 0, tooLarge
			}
			if _, err := dst.Write(buf[:n]); err != nil {
				return 0, fmt.Errorf("write temp %sarchive: %w", kind, err)
			}
			if onProgress != nil {
				onProgress(downloaded)
			}
		}
		if errors.Is(readErr, io.EOF) {
			return downloaded, nil
		}
		if readErr != nil {
			return 0, fmt.Errorf("read %sdownload stream: %w", kind, readErr)
		}
	}
}

// DownloadArchive fetches a zip archive and safely extracts it into an empty or
// missing TargetDir, stripping a single top-level folder. The caller reports
// the final "done" stage, since only it knows what was downloaded.
func DownloadArchive(ctx context.Context, opts DownloadOptions, onProgress func(DownloadProgress)) (filesAdded int, err error) {
	rawURL := strings.TrimSpace(opts.URL)
	if err := ValidateDownloadURL(rawURL, opts.AllowedHosts, opts.AllowLoopback); err != nil {
		return 0, err
	}
	label := strings.TrimSpace(opts.Label)
	if label == "" {
		label = "library"
	}

	dest := strings.TrimSpace(opts.TargetDir)
	if dest == "" {
		return 0, errors.New("target directory is required")
	}
	absDest, err := filepath.Abs(dest)
	if err != nil {
		return 0, fmt.Errorf("resolve target directory: %w", err)
	}

	if info, lerr := os.Lstat(absDest); lerr == nil {
		if fsutil.IsLink(absDest, info) {
			return 0, fmt.Errorf("refusing to extract into symlinked target directory: %s", absDest)
		}
	}

	if st, err := os.Stat(absDest); err == nil {
		if !st.IsDir() {
			return 0, fmt.Errorf("target path exists and is not a directory: %s", absDest)
		}
		entries, rerr := os.ReadDir(absDest)
		if rerr != nil {
			return 0, fmt.Errorf("read target directory: %w", rerr)
		}
		if len(entries) > 0 {
			return 0, fmt.Errorf("target directory is not empty: %s", absDest)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return 0, fmt.Errorf("check target directory: %w", err)
	}

	emit := func(p DownloadProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	emit(DownloadProgress{
		Stage:   "downloading",
		Message: "Connecting to GitHub...",
	})

	resp, err := OpenDownload(ctx, rawURL, opts.AllowedHosts, opts.AllowLoopback, opts.UserAgent)
	if err != nil {
		return 0, fmt.Errorf("download archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("download failed with HTTP %d (%s)", resp.StatusCode, resp.Status)
	}

	tmpFile, err := os.CreateTemp("", "slidercad-archive-*.zip")
	if err != nil {
		return 0, fmt.Errorf("create temp archive file: %w", err)
	}
	tmpPath := tmpFile.Name()
	defer func() {
		_ = tmpFile.Close()
		_ = os.Remove(tmpPath)
	}()

	totalBytes := resp.ContentLength
	lastEmit := time.Now()
	downloaded, err := SaveDownload(ctx, tmpFile, resp, maxArchiveBytes, "", func(downloaded int64) {
		if time.Since(lastEmit) < progressInterval {
			return
		}
		emit(DownloadProgress{
			Stage:           "downloading",
			Message:         fmt.Sprintf("Downloading %s...", label),
			BytesDownloaded: downloaded,
			TotalBytes:      totalBytes,
		})
		lastEmit = time.Now()
	})
	if err != nil {
		return 0, err
	}

	emit(DownloadProgress{
		Stage:           "downloading",
		Message:         "Download complete. Extracting files...",
		BytesDownloaded: downloaded,
		TotalBytes:      totalBytes,
	})

	if err := tmpFile.Close(); err != nil {
		return 0, fmt.Errorf("close temp archive: %w", err)
	}
	return extractZipSafe(ctx, tmpPath, absDest, emit)
}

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

func extractZipSafe(
	ctx context.Context,
	zipPath string,
	absDest string,
	emit func(DownloadProgress),
) (filesAdded int, err error) {
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return 0, fmt.Errorf("open zip archive: %w", err)
	}
	defer zr.Close()

	if len(zr.File) > maxZipEntries {
		return 0, fmt.Errorf("archive contains too many entries (%d > %d)", len(zr.File), maxZipEntries)
	}

	stripPrefix := detectSingleRootPrefix(zr.File)

	if err := ensureNoSymlink(absDest, absDest); err != nil {
		return 0, err
	}
	if err := os.MkdirAll(absDest, 0o755); err != nil {
		return 0, fmt.Errorf("create target directory: %w", err)
	}

	totalFiles := len(zr.File)
	processed := 0
	var totalExtracted int64
	lastEmit := time.Now()

	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return filesAdded, err
		}

		// Reject symlink entries inside the zip
		if f.Mode()&os.ModeSymlink != 0 {
			return filesAdded, fmt.Errorf("archive contains unsupported symlink entry: %q", f.Name)
		}

		// Normalize zip entry name (zip spec uses forward slashes)
		rawName := strings.ReplaceAll(f.Name, `\`, "/")
		if err := validateZipEntryPath(rawName); err != nil {
			return filesAdded, err
		}

		relName := rawName
		if stripPrefix != "" {
			if !strings.HasPrefix(relName, stripPrefix) {
				continue
			}
			relName = strings.TrimPrefix(relName, stripPrefix)
		}
		relName = strings.TrimPrefix(relName, "/")
		if relName == "" {
			continue
		}
		if err := validateZipEntryPath(relName); err != nil {
			return filesAdded, err
		}

		outPath := filepath.Join(absDest, filepath.FromSlash(relName))
		relCheck, err := filepath.Rel(absDest, outPath)
		if err != nil || relCheck == ".." || strings.HasPrefix(relCheck, ".."+string(os.PathSeparator)) || filepath.IsAbs(relCheck) {
			return filesAdded, fmt.Errorf("unsafe archive path detected: %q", f.Name)
		}

		// Unconditionally verify no component in absDest..outPath is an on-disk symlink.
		if err := ensureNoSymlink(absDest, outPath); err != nil {
			return filesAdded, err
		}

		if f.FileInfo().IsDir() {
			if err := os.MkdirAll(outPath, 0o755); err != nil {
				return filesAdded, fmt.Errorf("create directory %s: %w", relName, err)
			}
			processed++
			continue
		}

		if f.UncompressedSize64 > uint64(maxSingleFileBytes) {
			return filesAdded, fmt.Errorf("archive entry %q exceeds single-file limit (%d bytes)", relName, maxSingleFileBytes)
		}
		if totalExtracted+int64(f.UncompressedSize64) > maxTotalExtractedBytes {
			return filesAdded, fmt.Errorf("archive total uncompressed size exceeds limit (%d bytes)", maxTotalExtractedBytes)
		}

		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			return filesAdded, fmt.Errorf("create parent directory for %s: %w", relName, err)
		}

		written, err := copyZipEntryToFile(f, outPath, maxTotalExtractedBytes-totalExtracted)
		if err != nil {
			return filesAdded, fmt.Errorf("extract %s: %w", relName, err)
		}
		totalExtracted += written
		filesAdded++
		processed++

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
	return filesAdded, nil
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

	limit := maxSingleFileBytes
	if remainingTotal < limit {
		limit = remainingTotal
	}
	lr := io.LimitReader(rc, limit+1)
	written, copyErr := io.Copy(out, lr)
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
