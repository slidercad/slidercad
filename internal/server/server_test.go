package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

func TestSecurityMiddleware(t *testing.T) {
	srv := newTestServer(t, nil)
	staticNext := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("static"))
	})
	desktop, server := srv.DesktopMiddleware(staticNext), srv.ServerMiddleware(staticNext)

	// send makes a request with a host and headers of its own; an empty header is left out.
	send := func(handler http.Handler, method, target, host string, headers map[string]string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, target, strings.NewReader(`{"theme":"light"}`))
		req.Host = host
		for name, value := range headers {
			if value != "" {
				req.Header.Set(name, value)
			}
		}
		rec := httptest.NewRecorder()
		handler.ServeHTTP(rec, req)
		return rec
	}
	const appearance = "/api/config/appearance"
	jsonFrom := func(header, value string) map[string]string {
		return map[string]string{"Content-Type": "application/json", header: value}
	}

	// 1. Disallowed Host rejected with 403
	for _, badHost := range []string{"evil.com", "evil.com:8080", "192.168.1.50:8080", "wails", ""} {
		rec := send(server, http.MethodGet, "/api/config", badHost, nil)
		if rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for Host=%q, got %d", badHost, rec.Code)
		}
		if rec.Header().Get("Content-Security-Policy") == "" || rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Fatalf("expected security headers even on 403 response, got %v", rec.Header())
		}
	}

	// Allowed hosts
	for _, okHost := range []string{"localhost", "localhost:8080", "127.0.0.1:9000", "[::1]", "[::1]:8080", "wails.localhost"} {
		if rec := send(server, http.MethodGet, "/api/config", okHost, nil); rec.Code != http.StatusOK {
			t.Fatalf("expected 200 for Host=%q, got %d (%s)", okHost, rec.Code, rec.Body.String())
		}
	}

	// SLIDERCAD_ALLOWED_HOSTS support
	t.Setenv("SLIDERCAD_ALLOWED_HOSTS", "cad.local, 10.0.0.5")
	if rec := send(server, http.MethodGet, "/api/config", "cad.local:8443", nil); rec.Code != http.StatusOK {
		t.Fatalf("expected 200 for SLIDERCAD_ALLOWED_HOSTS host, got %d", rec.Code)
	}

	// Wails' internal host and origin are allowed in the desktop app only.
	fromWails := jsonFrom("Origin", "wails://wails")
	if rec := send(desktop, http.MethodPost, appearance, "wails", fromWails); rec.Code != http.StatusNoContent {
		t.Fatalf("expected DesktopMiddleware to allow wails host+origin, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := send(server, http.MethodPost, appearance, "wails", fromWails); rec.Code != http.StatusForbidden {
		t.Fatalf("expected ServerMiddleware to reject Host: wails, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec := send(server, http.MethodPost, appearance, "localhost", fromWails); rec.Code != http.StatusForbidden {
		t.Fatalf("expected ServerMiddleware to reject Origin: wails://wails, got %d (%s)", rec.Code, rec.Body.String())
	}

	// Static assets get the security headers too, and may be cached.
	rec := send(desktop, http.MethodGet, "/index.html", "wails.localhost", nil)
	if rec.Code != http.StatusOK || rec.Body.String() != "static" {
		t.Fatalf("expected the static asset, got %d", rec.Code)
	}
	if rec.Header().Get("Content-Security-Policy") != cspPolicy {
		t.Fatalf("unexpected CSP header: %q", rec.Header().Get("Content-Security-Policy"))
	}
	if rec.Header().Get("Referrer-Policy") != "no-referrer" {
		t.Fatalf("unexpected Referrer-Policy: %q", rec.Header().Get("Referrer-Policy"))
	}
	if rec.Header().Get("Cache-Control") != "" {
		t.Fatalf("did not expect no-store Cache-Control on static asset, got %q", rec.Header().Get("Cache-Control"))
	}

	// /api/* gets Cache-Control: no-store
	rec = send(server, http.MethodGet, "/api/config", "localhost", nil)
	if !strings.Contains(rec.Header().Get("Cache-Control"), "no-store") {
		t.Fatalf("expected no-store Cache-Control on /api/config, got %q", rec.Header().Get("Cache-Control"))
	}

	// Cross-site Sec-Fetch-Site & Origin checks on mutating methods
	for _, site := range []string{"cross-site", "same-site"} {
		if rec := send(server, http.MethodPost, appearance, "localhost", jsonFrom("Sec-Fetch-Site", site)); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for Sec-Fetch-Site=%q, got %d", site, rec.Code)
		}
	}
	for _, badOrigin := range []string{"null", "https://evil.example", "wails://wails", "file://"} {
		if rec := send(server, http.MethodPost, appearance, "localhost", jsonFrom("Origin", badOrigin)); rec.Code != http.StatusForbidden {
			t.Fatalf("expected 403 for Origin=%q, got %d", badOrigin, rec.Code)
		}
	}
	rec = send(server, http.MethodDelete, modelPath("test/m", "/presets/foo"), "localhost", map[string]string{"Origin": "https://attacker.test"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 on cross-site DELETE, got %d", rec.Code)
	}

	// Missing or wrong Content-Type on POST/PUT/PATCH -> 415
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodPatch} {
		for _, contentType := range []string{"", "text/plain"} {
			rec := send(server, method, appearance, "localhost", map[string]string{"Content-Type": contentType})
			if rec.Code != http.StatusUnsupportedMediaType {
				t.Fatalf("expected 415 on %s with Content-Type %q, got %d", method, contentType, rec.Code)
			}
		}
	}

	// Oversized JSON body (>2 MiB) -> 413 body_too_large
	huge := `{"theme":"` + strings.Repeat("a", (2<<20)+1024) + `"}`
	if resp := serveJSON(t, srv, http.MethodPost, appearance, huge, http.StatusRequestEntityTooLarge); resp["ok"] != false || resp["code"] != "body_too_large" {
		t.Fatalf("unexpected 413 envelope: %v", resp)
	}
}

func TestCloseEventStreamsLetsTheServerStop(t *testing.T) {
	srv := newTestServer(t, nil)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	resp, err := ts.Client().Get(ts.URL + "/events")
	if err != nil {
		t.Fatalf("connect /events: %v", err)
	}
	defer resp.Body.Close()

	srv.CloseEventStreams()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := ts.Config.Shutdown(ctx); err != nil {
		t.Fatalf("the server still waits for the event stream: %v", err)
	}
}

func TestSSEKeepsControlEventsUnderALogBurst(t *testing.T) {
	srv := newTestServer(t, nil)
	srv.sseKeepaliveTimeout = 30 * time.Millisecond
	events, keepalives := readEvents(t, srv)

	first := waitConnected(t, events)
	prevID, err := strconv.Atoi(first.id)
	if err != nil {
		t.Fatalf("unexpected initial SSE frame: %+v", first)
	}
	select {
	case <-keepalives:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for SSE keepalive")
	}

	// Flood 500 setup-log lines, then send critical control events
	for i := range 500 {
		srv.broadcastSSE("setup-log", map[string]any{"line": i})
	}
	srv.broadcastSSE("setup-progress", map[string]string{"stage": "done"})
	srv.broadcastSSE("file-changed", map[string]string{"path": "/tmp/box.py"})
	srv.broadcastSSE("worker-error", map[string]string{"error": "boom"})

	seen := map[string]int{}
	deadline := time.After(3 * time.Second)
	for seen["setup-progress"] == 0 || seen["file-changed"] == 0 || seen["worker-error"] == 0 {
		select {
		case f := <-events:
			id, err := strconv.Atoi(f.id)
			if err != nil || id <= prevID {
				t.Fatalf("expected strictly increasing SSE id > %d, got %q (frame %+v)", prevID, f.id, f)
			}
			prevID = id
			seen[f.event]++
		case <-deadline:
			t.Fatalf("dropped control events under log burst; seen=%v", seen)
		}
	}
}

func TestWorkerCrashIsBroadcast(t *testing.T) {
	// This worker answers any GET and dies shortly after it is ready.
	crashWorker := `
import os, socketserver, threading
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

class Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def do_GET(self):
        self.send_response(200)
        self.end_headers()

srv = Server(("127.0.0.1", 0), Handler)
print(f"READY {srv.server_address[1]}", flush=True)
threading.Timer(0.15, lambda: os._exit(1)).start()
srv.serve_forever()
`
	py := findTestPython(t)
	mgr := worker.NewManager(workertest.StubFS(crashWorker))
	srv := New(newTestServer(t, nil).cfgStore, mgr, nil)
	t.Cleanup(srv.Shutdown)
	events, _ := readEvents(t, srv)

	if err := mgr.EnsureStarted(py, nil); err != nil {
		t.Fatalf("start crash worker: %v", err)
	}
	if f := waitForEvent(t, events, "worker-error"); !strings.Contains(f.data, "exited unexpectedly") {
		t.Fatalf("worker-error after an unexpected exit = %q", f.data)
	}
}

func TestServerShutdownWithActiveWatcherEdits(t *testing.T) {
	srv := newTestServer(t, nil)

	libDir := t.TempDir()
	pyFile := filepath.Join(libDir, "box.py")
	writeTestFile(t, pyFile, "def create_box(): return None\n")

	serveLibraries(t, srv, config.Library{ID: "lib", Name: "Lib", Path: libDir})

	// Trigger watcher edits right before and concurrently with Shutdown()
	for i := 0; i < 5; i++ {
		writeTestFile(t, pyFile, "x = "+strconv.Itoa(i)+"\n")
		time.Sleep(30 * time.Millisecond)
	}

	// Wait just past one debounce tick so handlePyFileChanged may be in-flight during Shutdown()
	time.Sleep(240 * time.Millisecond)
	srv.Shutdown()

	// Wait past another debounce window to verify no callback respawns the worker after Shutdown()
	time.Sleep(350 * time.Millisecond)
	running, _ := srv.worker.Status()
	if running {
		t.Fatal("expected worker to remain stopped after Server.Shutdown() despite active watcher edits")
	}
}
