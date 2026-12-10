package server

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

// captureSSE registers a client that records every event the server broadcasts.
func captureSSE(srv *Server) func() []string {
	c := &sseClient{notify: make(chan struct{}, 1)}
	srv.sseMu.Lock()
	srv.sseClients[c] = struct{}{}
	srv.sseMu.Unlock()
	return func() []string {
		c.mu.Lock()
		defer c.mu.Unlock()
		events := make([]string, len(c.queue))
		for i, m := range c.queue {
			events[i] = m.event
		}
		return events
	}
}

func boxIsV1(t *testing.T, root string) {
	t.Helper()
	if data, _ := os.ReadFile(filepath.Join(root, "box", "box.py")); string(data) != "v = 1\n" {
		t.Fatalf("library content = %q, want it untouched", data)
	}
}

func TestWorkerPythonInside(t *testing.T) {
	srv, _, root := newLibraryTestServer(t, &stubDialogs{}, true)
	setPython := func(py string) {
		t.Helper()
		if _, err := srv.cfgStore.Update(func(c *config.Config) { c.PythonPath = py }); err != nil {
			t.Fatal(err)
		}
	}
	setPython(filepath.Join(root, ".venv", "bin", "python"))
	if !srv.workerPythonInside(root) {
		t.Fatal("a Python inside the library was not detected")
	}
	setPython(filepath.Join(filepath.Dir(root), "elsewhere", "python"))
	if srv.workerPythonInside(root) {
		t.Fatal("a Python outside the library was reported inside it")
	}
}

func TestSweepLibraryLeftoversMovesInterruptedUpdateIntoBackups(t *testing.T) {
	srv, _, root := newLibraryTestServer(t, &stubDialogs{}, true)
	leftover := filepath.Join(filepath.Dir(root), ".slidercad-old-models-abc123")
	if err := os.MkdirAll(leftover, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(leftover, "mine.py"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	configDir, err := config.ConfigDir()
	if err != nil {
		t.Fatal(err)
	}

	srv.sweepLibraryLeftovers(srv.cfgStore.Get())

	if _, err := os.Stat(leftover); !os.IsNotExist(err) {
		t.Fatalf("leftover still beside the library (err=%v)", err)
	}
	if _, err := os.Stat(filepath.Join(configDir, libraryBackupDirName, "models-abc123", "mine.py")); err != nil {
		t.Fatalf("leftover not kept in backups: %v", err)
	}
}

func TestLibraryUpdateAbortsWhenLibraryChangesDuringDownload(t *testing.T) {
	tests := []struct {
		name     string
		change   func(c *config.Config, root string)
		wantCode string
		wantHTTP int
	}{
		{"removed", func(c *config.Config, _ string) { c.Libraries = nil }, "library_change_failed", http.StatusUnprocessableEntity},
		{"moved", func(c *config.Config, root string) {
			c.Libraries[0].Path = filepath.Join(filepath.Dir(root), "elsewhere")
		}, "library_change_failed", http.StatusUnprocessableEntity},
		{"became writable", func(c *config.Config, _ string) { c.Libraries[0].ReadOnly = false }, "library_writable", http.StatusConflict},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			srv, _, root := newLibraryTestServer(t, &stubDialogs{}, true)
			archive := srv.archiveURL
			srv.archiveURL = func(owner, repo, ref string) string {
				if _, err := srv.cfgStore.Update(func(c *config.Config) { tc.change(c, root) }); err != nil {
					t.Fatal(err)
				}
				return archive(owner, repo, ref)
			}
			out := postLibraryChange(t, srv, "/api/libraries/models/update", map[string]any{"commit": libV2}, tc.wantHTTP)
			if out["code"] != tc.wantCode {
				t.Fatalf("response = %v", out)
			}
			boxIsV1(t, root)
			if !srv.libraryOpMu.TryLock() {
				t.Fatal("library lock was not released")
			}
			srv.libraryOpMu.Unlock()
		})
	}
}

func TestLibraryUpdateInUseDoesNotAnnounceChange(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows refuses to rename a folder another process has open")
	}
	srv, _, root := newLibraryTestServer(t, &stubDialogs{}, true)
	held, err := os.Open(filepath.Join(root, "box", "box.py"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { held.Close() })
	events := captureSSE(srv)

	out := postLibraryChange(t, srv, "/api/libraries/models/update", map[string]any{"commit": libV2}, http.StatusConflict)
	if out["code"] != "library_in_use" {
		t.Fatalf("response = %v", out)
	}
	for _, name := range events() {
		if name == "file-changed" {
			t.Fatal("an update that changed nothing announced a file change")
		}
	}
	boxIsV1(t, root)
}
