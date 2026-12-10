package remote

import (
	"archive/zip"
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func buildTestZip(t *testing.T, entries map[string]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range entries {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatalf("zip create %q: %v", name, err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatalf("zip write %q: %v", name, err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatalf("zip close: %v", err)
	}
	return buf.Bytes()
}

func TestDownloadArchive(t *testing.T) {
	zipBytes := buildTestZip(t, map[string]string{
		"code-cad-main/README.md":         "# code-cad\n",
		"code-cad-main/models/box/box.py": "from build123d import Box\n",
		"code-cad-main/utils/params.py":   "pass\n",
	})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/zip")
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "my-code-cad")
	var messages []string
	added, err := DownloadArchive(context.Background(), DownloadOptions{
		URL:           srv.URL,
		AllowLoopback: true,
		TargetDir:     target,
		Label:         "Test Models",
	}, func(p DownloadProgress) {
		messages = append(messages, p.Message)
	})
	if err != nil {
		t.Fatalf("DownloadArchive: %v", err)
	}
	if added != 3 {
		t.Fatalf("files added = %d, want 3", added)
	}
	for _, rel := range []string{"README.md", "models/box/box.py", "utils/params.py"} {
		if _, err := os.Stat(filepath.Join(target, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("expected root-stripped %s: %v", rel, err)
		}
	}
	if len(messages) == 0 || !strings.HasPrefix(messages[len(messages)-1], "Extracted 3 files") {
		t.Fatalf("progress messages = %v", messages)
	}

	// Re-downloading into a non-empty target must fail cleanly: a library gets a folder of its own
	if _, err := DownloadArchive(context.Background(), DownloadOptions{
		URL:           srv.URL,
		AllowLoopback: true,
		TargetDir:     target,
	}, nil); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Fatalf("expected non-empty directory error, got %v", err)
	}
}

func TestDownloadArchiveSecurityHardening(t *testing.T) {
	t.Run("rejects zip-slip", func(t *testing.T) {
		zipBytes := buildTestZip(t, map[string]string{
			"code-cad-main/../../evil.txt": "pwned",
		})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(zipBytes)
		}))
		defer srv.Close()

		target := filepath.Join(t.TempDir(), "safe-dir")
		if _, err := DownloadArchive(context.Background(), DownloadOptions{
			URL:           srv.URL,
			AllowLoopback: true,
			TargetDir:     target,
		}, nil); err == nil {
			t.Fatalf("expected zip-slip error, got nil")
		}
	})

	t.Run("rejects non-loopback HTTP and untrusted HTTPS hosts", func(t *testing.T) {
		cases := []string{
			"http://github.com/slidercad/models/archive/refs/heads/main.zip",
			"https://evil.example.com/archive.zip",
			"file:///etc/passwd",
		}
		for _, u := range cases {
			_, err := DownloadArchive(context.Background(), DownloadOptions{
				URL:       u,
				TargetDir: filepath.Join(t.TempDir(), "dest"),
			}, nil)
			if err == nil {
				t.Fatalf("expected URL %q to be rejected", u)
			}
		}
	})

	t.Run("rejects redirect to non-loopback HTTP or untrusted host", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://github.com/evil.zip", http.StatusFound)
		}))
		defer srv.Close()

		_, err := DownloadArchive(context.Background(), DownloadOptions{
			URL:           srv.URL,
			AllowLoopback: true,
			TargetDir:     filepath.Join(t.TempDir(), "dest"),
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "non-HTTPS") {
			t.Fatalf("expected redirect rejection for non-HTTPS URL, got %v", err)
		}
	})
	t.Run("rejects zip entry count exceeding maxZipEntries", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		for i := 0; i <= maxZipEntries; i++ {
			w, err := zw.Create(fmt.Sprintf("root/models/m_%04d.py", i))
			if err != nil {
				t.Fatalf("zip create: %v", err)
			}
			_, _ = w.Write([]byte("x"))
		}
		_ = zw.Close()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(buf.Bytes())
		}))
		defer srv.Close()

		_, err := DownloadArchive(context.Background(), DownloadOptions{
			URL:           srv.URL,
			AllowLoopback: true,
			TargetDir:     filepath.Join(t.TempDir(), "dest"),
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "too many entries") {
			t.Fatalf("expected maxZipEntries error, got %v", err)
		}
	})

	t.Run("rejects zip entry exceeding maxSingleFileBytes", func(t *testing.T) {
		lowerExtractLimits(t, 2<<20, 8<<20)
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("root/models/huge.py")
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		chunk := bytes.Repeat([]byte("A"), 1024*1024)
		for i := 0; i < 3; i++ {
			if _, err := w.Write(chunk); err != nil {
				t.Fatalf("zip write: %v", err)
			}
		}
		_ = zw.Close()

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(buf.Bytes())
		}))
		defer srv.Close()

		_, err = DownloadArchive(context.Background(), DownloadOptions{
			URL:           srv.URL,
			AllowLoopback: true,
			TargetDir:     filepath.Join(t.TempDir(), "dest"),
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "single-file limit") {
			t.Fatalf("expected single-file limit error, got %v", err)
		}
	})

	t.Run("rejects symlink entry inside zip archive", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		hdr := &zip.FileHeader{
			Name:   "code-cad-main/models/evil_link",
			Method: zip.Deflate,
		}
		hdr.SetMode(os.ModeSymlink | 0o777)
		w, err := zw.CreateHeader(hdr)
		if err != nil {
			t.Fatalf("CreateHeader: %v", err)
		}
		if _, err := w.Write([]byte("/etc/passwd")); err != nil {
			t.Fatalf("write symlink target: %v", err)
		}
		if err := zw.Close(); err != nil {
			t.Fatalf("zip close: %v", err)
		}

		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write(buf.Bytes())
		}))
		defer srv.Close()

		target := filepath.Join(t.TempDir(), "dest")
		_, err = DownloadArchive(context.Background(), DownloadOptions{
			URL:           srv.URL,
			AllowLoopback: true,
			TargetDir:     target,
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "symlink") {
			t.Fatalf("expected symlink zip entry error, got %v", err)
		}
		if _, statErr := os.Lstat(filepath.Join(target, "models", "evil_link")); !os.IsNotExist(statErr) {
			t.Fatalf("expected symlink entry not to be extracted, statErr=%v", statErr)
		}
	})
}

func TestDownloadArchiveRejectsJunctions(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("junctions are Windows-only")
	}
	zipBytes := buildTestZip(t, map[string]string{"models-main/models/box/box.py": "# box\n"})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(zipBytes)
	}))
	defer srv.Close()

	junction := func(t *testing.T, targetDir, link string) {
		t.Helper()
		// Creating a junction needs no elevation.
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, targetDir).CombinedOutput(); err != nil {
			t.Skipf("junctions unavailable: %v: %s", err, out)
		}
	}
	download := func(t *testing.T, target, outside string) {
		t.Helper()
		_, err := DownloadArchive(context.Background(), DownloadOptions{
			URL:           srv.URL,
			AllowLoopback: true,
			TargetDir:     target,
		}, nil)
		// A linked target is refused as a link; a link inside one makes it non-empty.
		if err == nil || !(strings.Contains(err.Error(), "symlink") || strings.Contains(err.Error(), "not empty")) {
			t.Fatalf("expected link rejection, got %v", err)
		}
		if entries, err := os.ReadDir(outside); err != nil || len(entries) != 0 {
			t.Fatalf("expected outside directory to remain untouched, entries=%v err=%v", entries, err)
		}
	}

	t.Run("target", func(t *testing.T) {
		outside := t.TempDir()
		target := filepath.Join(t.TempDir(), "linked")
		junction(t, outside, target)
		download(t, target, outside)
	})
	t.Run("inside target", func(t *testing.T) {
		outside := t.TempDir()
		target := t.TempDir()
		junction(t, outside, filepath.Join(target, "models"))
		download(t, target, outside)
	})
}

func TestValidateDownloadURL(t *testing.T) {
	valid := []string{
		"https://github.com/slidercad/models/archive/HEAD.zip",
		"https://CODELOAD.github.com/slidercad/models/zip/HEAD",
		"https://github.com./slidercad/models/archive/HEAD.zip",
	}
	for _, u := range valid {
		if err := ValidateDownloadURL(u, nil, false); err != nil {
			t.Errorf("ValidateDownloadURL(%q) = %v", u, err)
		}
	}
	rejected := []string{
		"http://github.com/slidercad/models/archive/HEAD.zip",
		"https://github.com:8443/slidercad/models/archive/HEAD.zip",
		"https://github.com:443/slidercad/models/archive/HEAD.zip",
		"https://user:pass@github.com/slidercad/models/archive/HEAD.zip",
		"https://user@github.com/slidercad/models/archive/HEAD.zip",
		"https://github.com@evil.example.com/archive.zip",
		"https://evil.example.com/archive.zip",
		"https:///archive.zip",
		"file:///etc/passwd",
	}
	for _, u := range rejected {
		if err := ValidateDownloadURL(u, nil, false); err == nil {
			t.Errorf("ValidateDownloadURL(%q) accepted", u)
		}
	}
}

func TestValidateDownloadURLLoopbackNeedsTestOption(t *testing.T) {
	for _, u := range []string{
		"http://127.0.0.1:8080/archive.zip",
		"https://localhost/archive.zip",
		"http://[::1]:9/archive.zip",
	} {
		if err := ValidateDownloadURL(u, nil, false); err == nil {
			t.Errorf("loopback %q accepted in production mode", u)
		}
		if err := ValidateDownloadURL(u, nil, true); err != nil {
			t.Errorf("loopback %q rejected with the test option: %v", u, err)
		}
	}
	if err := ValidateDownloadURL("ftp://127.0.0.1/archive.zip", nil, true); err == nil {
		t.Error("ftp loopback accepted")
	}
	if err := ValidateDownloadURL("http://user@127.0.0.1/archive.zip", nil, true); err == nil {
		t.Error("loopback URL with credentials accepted")
	}
}

func TestDownloadArchiveRefusesLoopbackInProduction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		t.Error("a loopback server was contacted")
	}))
	defer srv.Close()

	_, err := DownloadArchive(context.Background(), DownloadOptions{
		URL:       srv.URL,
		TargetDir: filepath.Join(t.TempDir(), "dest"),
	}, nil)
	if err == nil {
		t.Fatal("expected loopback URL to be rejected")
	}
}

// A redirect target is vetted by the same check as the first URL, so with no
// test option a redirect to the user's own machine is refused.
func TestDownloadRedirectToLoopbackIsRefused(t *testing.T) {
	if err := ValidateDownloadURL("http://127.0.0.1:8080/internal", nil, false); err == nil {
		t.Fatal("redirect to loopback would be followed")
	}
}

// lowerExtractLimits shrinks the extraction caps for one test, so proving they
// hold does not mean writing hundreds of megabytes.
func lowerExtractLimits(t *testing.T, single, total int64) {
	t.Helper()
	prevSingle, prevTotal := maxSingleFileBytes, maxTotalExtractedBytes
	maxSingleFileBytes, maxTotalExtractedBytes = single, total
	t.Cleanup(func() { maxSingleFileBytes, maxTotalExtractedBytes = prevSingle, prevTotal })
}

func TestDownloadArchiveEnforcesTotalSize(t *testing.T) {
	lowerExtractLimits(t, 2<<20, 5<<20)
	// Each entry is under the single-file limit; only the sum is too large.
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	chunk := make([]byte, 1<<20)
	entrySizeMiB := int(maxSingleFileBytes>>20) - 1
	entries := int(maxTotalExtractedBytes>>20)/entrySizeMiB + 1
	for i := 0; i < entries; i++ {
		w, err := zw.Create(fmt.Sprintf("root/big_%d.bin", i))
		if err != nil {
			t.Fatal(err)
		}
		for j := 0; j < entrySizeMiB; j++ {
			if _, err := w.Write(chunk); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if int64(buf.Len()) > maxArchiveBytes {
		t.Fatalf("test archive is %d bytes, over the download limit", buf.Len())
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(buf.Bytes())
	}))
	defer srv.Close()

	_, err := DownloadArchive(context.Background(), DownloadOptions{
		URL:           srv.URL,
		TargetDir:     filepath.Join(t.TempDir(), "dest"),
		AllowLoopback: true,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "total uncompressed size") {
		t.Fatalf("expected total size error, got %v", err)
	}
}

// An entry may claim a small size in its header while inflating to far more;
// the copy is limited by what is actually written, not by what is declared.
func TestDownloadArchiveEnforcesSizeDespiteSpoofedHeader(t *testing.T) {
	lowerExtractLimits(t, 2<<20, 8<<20)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	w, err := zw.Create("root/huge.bin")
	if err != nil {
		t.Fatal(err)
	}
	chunk := make([]byte, 1<<20)
	for i := 0; i < int(maxSingleFileBytes>>20)+2; i++ {
		if _, err := w.Write(chunk); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	// Rewrite the central directory's uncompressed size (offset 24 in the record) to 10 bytes.
	cd := bytes.LastIndex(data, []byte{'P', 'K', 1, 2})
	if cd < 0 {
		t.Fatal("central directory not found")
	}
	copy(data[cd+24:cd+28], []byte{10, 0, 0, 0})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(data)
	}))
	defer srv.Close()

	target := filepath.Join(t.TempDir(), "dest")
	if _, err := DownloadArchive(context.Background(), DownloadOptions{
		URL: srv.URL, TargetDir: target, AllowLoopback: true,
	}, nil); err == nil {
		t.Fatal("expected the oversized entry to be rejected")
	}
	if info, err := os.Stat(filepath.Join(target, "huge.bin")); err == nil && info.Size() > maxSingleFileBytes {
		t.Fatalf("extracted %d bytes past the %d-byte limit", info.Size(), maxSingleFileBytes)
	}
}
