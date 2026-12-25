package remote

import (
	"cmp"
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
	TargetDir string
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
	req.Header.Set("User-Agent", cmp.Or(userAgent, "SliderCAD"))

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
func DownloadArchive(ctx context.Context, opts DownloadOptions, onProgress func(DownloadProgress)) error {
	opts.URL = strings.TrimSpace(opts.URL)
	if err := ValidateDownloadURL(opts.URL, nil, opts.AllowLoopback); err != nil {
		return err
	}
	absDest, err := checkTargetDir(strings.TrimSpace(opts.TargetDir))
	if err != nil {
		return err
	}
	emit := func(p DownloadProgress) {
		if onProgress != nil {
			onProgress(p)
		}
	}

	archivePath, err := fetchArchive(ctx, opts, emit)
	if err != nil {
		return err
	}
	defer os.Remove(archivePath)
	return extractZip(ctx, archivePath, absDest, emit)
}

// checkTargetDir returns the absolute path of the folder to extract into, which must be missing or
// empty, and not a link.
func checkTargetDir(dir string) (string, error) {
	if dir == "" {
		return "", errors.New("target directory is required")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", fmt.Errorf("resolve target directory: %w", err)
	}
	if info, err := os.Lstat(absDir); err == nil && fsutil.IsLink(absDir, info) {
		return "", fmt.Errorf("refusing to extract into symlinked target directory: %s", absDir)
	}

	st, err := os.Stat(absDir)
	if errors.Is(err, os.ErrNotExist) {
		return absDir, nil
	}
	if err != nil {
		return "", fmt.Errorf("check target directory: %w", err)
	}
	if !st.IsDir() {
		return "", fmt.Errorf("target path exists and is not a directory: %s", absDir)
	}
	entries, err := os.ReadDir(absDir)
	if err != nil {
		return "", fmt.Errorf("read target directory: %w", err)
	}
	if len(entries) > 0 {
		return "", fmt.Errorf("target directory is not empty: %s", absDir)
	}
	return absDir, nil
}

// fetchArchive downloads the archive to a temporary file, which the caller removes.
func fetchArchive(ctx context.Context, opts DownloadOptions, emit func(DownloadProgress)) (archivePath string, err error) {
	emit(DownloadProgress{Stage: "downloading", Message: "Connecting to GitHub..."})
	resp, err := OpenDownload(ctx, opts.URL, nil, opts.AllowLoopback, opts.UserAgent)
	if err != nil {
		return "", fmt.Errorf("download archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download failed with HTTP %d (%s)", resp.StatusCode, resp.Status)
	}

	archive, err := os.CreateTemp("", "slidercad-archive-*.zip")
	if err != nil {
		return "", fmt.Errorf("create temp archive file: %w", err)
	}
	defer func() {
		_ = archive.Close()
		if err != nil {
			_ = os.Remove(archive.Name())
		}
	}()

	label := cmp.Or(strings.TrimSpace(opts.Label), "library")
	report := func(message string, downloaded int64) {
		emit(DownloadProgress{
			Stage:           "downloading",
			Message:         message,
			BytesDownloaded: downloaded,
			TotalBytes:      resp.ContentLength,
		})
	}
	lastReport := time.Now()
	downloaded, err := SaveDownload(ctx, archive, resp, maxArchiveBytes, "", func(downloaded int64) {
		if time.Since(lastReport) >= progressInterval {
			report(fmt.Sprintf("Downloading %s...", label), downloaded)
			lastReport = time.Now()
		}
	})
	if err != nil {
		return "", err
	}
	report("Download complete. Extracting files...", downloaded)
	if err := archive.Close(); err != nil {
		return "", fmt.Errorf("close temp archive: %w", err)
	}
	return archive.Name(), nil
}
