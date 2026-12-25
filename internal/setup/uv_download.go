package setup

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/remote"
)

const (
	uvReleaseBaseURL  = "https://github.com/astral-sh/uv/releases/download/" + PinnedUVVersion
	maxUVArchiveBytes = 100 * 1024 * 1024 // 100 MiB
	maxUVBinaryBytes  = 128 * 1024 * 1024 // 128 MiB
)

var uvAllowedArchiveHosts = []string{
	"github.com",
	"release-assets.githubusercontent.com",
	"objects.githubusercontent.com",
}

type uvReleaseAsset struct {
	ArchiveName string
	SHA256      string
	IsZip       bool
}

// uvReleaseAssets maps "<goos>/<goarch>" to the official astral-sh/uv release archive
// and its verified SHA-256 digest from sha256.sum.
var uvReleaseAssets = map[string]uvReleaseAsset{
	"darwin/arm64": {
		ArchiveName: "uv-aarch64-apple-darwin.tar.gz",
		SHA256:      "e419bf07533bdbf48795fc793601c834dd79db57a8c49ce8e25cfe3a8639958d",
	},
	"darwin/amd64": {
		ArchiveName: "uv-x86_64-apple-darwin.tar.gz",
		SHA256:      "153e03197588204c04fc4c81cc4bafbfa4280222a385e4ee36a87aeec0ae63b4",
	},
	"linux/amd64": {
		ArchiveName: "uv-x86_64-unknown-linux-gnu.tar.gz",
		SHA256:      "bf65ac1a0af10f92c522d91ac096c7c0a39657647b155577e7836c2cbbb4526c",
	},
	"linux/arm64": {
		ArchiveName: "uv-aarch64-unknown-linux-gnu.tar.gz",
		SHA256:      "14590f644805a6234ffe071154340669e38137f38e60aa9629690119704107d2",
	},
	"windows/amd64": {
		ArchiveName: "uv-x86_64-pc-windows-msvc.zip",
		SHA256:      "297b3881fe1adfb922becc2c1613202abb41dc83ea5ff43d472aa087ca1f8683",
		IsZip:       true,
	},
	"windows/arm64": {
		ArchiveName: "uv-aarch64-pc-windows-msvc.zip",
		SHA256:      "f223bcd3fa010174ffeeb885cc1d5334bb81388640c65baa5b8b42b47017337e",
		IsZip:       true,
	},
}

// uvDownload is one uv release to install, at targetPath.
type uvDownload struct {
	baseURL    string
	asset      uvReleaseAsset
	targetPath string
	// allowLoopback lets tests serve the archive from a local server.
	allowLoopback bool
}

func uvAssetForPlatform(goos, goarch string) (uvReleaseAsset, error) {
	key := goos + "/" + goarch
	asset, ok := uvReleaseAssets[key]
	if !ok {
		return uvReleaseAsset{}, fmt.Errorf("automatic uv download is not supported on %s/%s; install uv manually and retry", goos, goarch)
	}
	return asset, nil
}

// downloadUV fetches a uv release, checks its SHA-256 digest and puts the program at its target path.
func downloadUV(ctx context.Context, d uvDownload, report reporter) error {
	archiveURL := d.baseURL + "/" + d.asset.ArchiveName
	if err := remote.ValidateDownloadURL(archiveURL, uvAllowedArchiveHosts, d.allowLoopback); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(d.targetPath), 0o755); err != nil {
		return fmt.Errorf("create studio tools directory: %w", err)
	}

	report.message("bootstrapping_uv", "Downloading uv %s...", PinnedUVVersion)
	archivePath, err := fetchUVArchive(ctx, archiveURL, d)
	if err != nil {
		return err
	}
	defer os.Remove(archivePath)

	report.message("bootstrapping_uv", "Verifying and extracting uv...")
	if err := installUVBinary(archivePath, d.asset.IsZip, d.targetPath); err != nil {
		return err
	}
	report.message("bootstrapping_uv", "uv %s ready.", PinnedUVVersion)
	return nil
}

// fetchUVArchive downloads the archive to a temporary file, which the caller removes. It returns one
// only when its digest is the pinned one.
func fetchUVArchive(ctx context.Context, archiveURL string, d uvDownload) (archivePath string, err error) {
	resp, err := remote.OpenDownload(ctx, archiveURL, uvAllowedArchiveHosts, d.allowLoopback, "")
	if err != nil {
		return "", fmt.Errorf("download uv archive: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("download uv archive failed with HTTP %d (%s)", resp.StatusCode, resp.Status)
	}

	archive, err := os.CreateTemp("", "slidercad-uv-*")
	if err != nil {
		return "", fmt.Errorf("create temp uv archive: %w", err)
	}
	defer func() {
		_ = archive.Close()
		if err != nil {
			_ = os.Remove(archive.Name())
		}
	}()

	hasher := sha256.New()
	if _, err := remote.SaveDownload(ctx, io.MultiWriter(archive, hasher), resp, maxUVArchiveBytes, "uv ", nil); err != nil {
		return "", err
	}
	if got := hex.EncodeToString(hasher.Sum(nil)); got != d.asset.SHA256 {
		return "", fmt.Errorf("uv archive SHA-256 mismatch: got %s, want %s", got, d.asset.SHA256)
	}
	if err := archive.Close(); err != nil {
		return "", fmt.Errorf("close temp uv archive: %w", err)
	}
	return archive.Name(), nil
}

// installUVBinary extracts the program named like targetPath from the archive and moves it there in one step.
func installUVBinary(archivePath string, isZip bool, targetPath string) (err error) {
	tmp, err := os.CreateTemp(filepath.Dir(targetPath), ".uv-tmp-*")
	if err != nil {
		return fmt.Errorf("create temp uv binary: %w", err)
	}
	defer func() {
		if err != nil {
			_ = tmp.Close()
			_ = os.Remove(tmp.Name())
		}
	}()

	extract := extractUVFromTarGz
	if isZip {
		extract = extractUVFromZip
	}
	if err := extract(archivePath, filepath.Base(targetPath), tmp); err != nil {
		return err
	}
	if err := tmp.Chmod(0o755); err != nil {
		return fmt.Errorf("chmod uv binary: %w", err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close uv binary: %w", err)
	}
	if err := fsutil.RenameWithRetry(tmp.Name(), targetPath); err != nil {
		return fmt.Errorf("install uv binary: %w", err)
	}
	return nil
}

func extractUVFromTarGz(archivePath, binaryName string, dst io.Writer) error {
	f, err := os.Open(archivePath)
	if err != nil {
		return fmt.Errorf("open uv tar.gz archive: %w", err)
	}
	defer f.Close()

	gzr, err := gzip.NewReader(f)
	if err != nil {
		return fmt.Errorf("decompress uv tar.gz archive: %w", err)
	}
	defer gzr.Close()

	tr := tar.NewReader(gzr)
	for {
		hdr, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("read uv tar archive: %w", err)
		}
		if hdr.Typeflag != tar.TypeReg {
			continue
		}
		if path.Base(strings.ReplaceAll(hdr.Name, `\`, "/")) != binaryName {
			continue
		}
		return copyLimitedBinary(tr, dst, binaryName)
	}
	return fmt.Errorf("uv binary %q not found in tar.gz archive", binaryName)
}

func extractUVFromZip(archivePath, binaryName string, dst io.Writer) error {
	zr, err := zip.OpenReader(archivePath)
	if err != nil {
		return fmt.Errorf("open uv zip archive: %w", err)
	}
	defer zr.Close()

	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.Mode()&os.ModeSymlink != 0 {
			continue
		}
		if !strings.EqualFold(path.Base(strings.ReplaceAll(f.Name, `\`, "/")), binaryName) {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("open %s in uv zip archive: %w", binaryName, err)
		}
		copyErr := copyLimitedBinary(rc, dst, binaryName)
		_ = rc.Close()
		return copyErr
	}
	return fmt.Errorf("uv binary %q not found in zip archive", binaryName)
}

func copyLimitedBinary(src io.Reader, dst io.Writer, binaryName string) error {
	n, err := io.Copy(dst, io.LimitReader(src, maxUVBinaryBytes+1))
	if err != nil {
		return fmt.Errorf("extract %s: %w", binaryName, err)
	}
	if n > maxUVBinaryBytes {
		return fmt.Errorf("extracted %s exceeds maximum allowed size (%d bytes)", binaryName, maxUVBinaryBytes)
	}
	if n == 0 {
		return fmt.Errorf("extracted %s is empty", binaryName)
	}
	return nil
}
