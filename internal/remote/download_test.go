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
		URL:       srv.URL,
		TargetDir: target,
		Label:     "Test Models",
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
		URL:       srv.URL,
		TargetDir: target,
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
			URL:       srv.URL,
			TargetDir: target,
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
			URL:       srv.URL,
			TargetDir: filepath.Join(t.TempDir(), "dest"),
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
			URL:       srv.URL,
			TargetDir: filepath.Join(t.TempDir(), "dest"),
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "too many entries") {
			t.Fatalf("expected maxZipEntries error, got %v", err)
		}
	})

	t.Run("rejects zip entry exceeding maxSingleFileBytes", func(t *testing.T) {
		var buf bytes.Buffer
		zw := zip.NewWriter(&buf)
		w, err := zw.Create("root/models/huge.py")
		if err != nil {
			t.Fatalf("zip create: %v", err)
		}
		chunk := bytes.Repeat([]byte("A"), 1024*1024)
		for i := 0; i < 51; i++ {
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
			URL:       srv.URL,
			TargetDir: filepath.Join(t.TempDir(), "dest"),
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
			URL:       srv.URL,
			TargetDir: target,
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
			URL:       srv.URL,
			TargetDir: target,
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
