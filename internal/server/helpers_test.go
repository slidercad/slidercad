package server

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

// --- Requests ---

// Handler serves the API as a server build does, with no page behind it.
func (s *Server) Handler() http.Handler {
	return s.ServerMiddleware(http.NotFoundHandler())
}

func newAPIRequest(method, target string, body io.Reader) *http.Request {
	req := httptest.NewRequest(method, target, body)
	req.Host = "localhost"
	if method == http.MethodPost || method == http.MethodPut || method == http.MethodPatch {
		req.Header.Set("Content-Type", "application/json")
	}
	return req
}

func modelPath(modelID string, suffix ...string) string {
	return "/api/models/" + url.PathEscape(modelID) + strings.Join(suffix, "")
}

// serve sends the API one request as the page would and returns the answer. body is JSON text or a
// value to send as JSON; nil sends none. Bytes are sent as they are.
func serve(srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	var raw []byte
	switch b := body.(type) {
	case nil:
	case string:
		raw = []byte(b)
	case []byte:
		raw = b
	default:
		var err error
		if raw, err = json.Marshal(b); err != nil {
			panic(err)
		}
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(method, target, bytes.NewReader(raw)))
	return rec
}

// mustServe is serve for a request that has to succeed.
func mustServe(t *testing.T, srv *Server, method, target string, body any) *httptest.ResponseRecorder {
	t.Helper()
	rec := serve(srv, method, target, body)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s = %d, want 200: %s", method, target, rec.Code, rec.Body.String())
	}
	return rec
}

// serveJSON sends a request that has to get the given status, and returns the JSON object it answers.
func serveJSON(t *testing.T, srv *Server, method, target string, body any, want int) map[string]any {
	t.Helper()
	rec := serve(srv, method, target, body)
	if rec.Code != want {
		t.Fatalf("%s %s = %d, want %d: %s", method, target, rec.Code, want, rec.Body.String())
	}
	var out map[string]any
	decode(t, rec, &out)
	return out
}

func decode(t *testing.T, rec *httptest.ResponseRecorder, into any) {
	t.Helper()
	if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
}

// --- Files ---

func mkdir(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
}

// writeTestFile writes content to path, making its folder first.
func writeTestFile(t *testing.T, path, content string) {
	t.Helper()
	mkdir(t, filepath.Dir(path))
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantFileContent(t *testing.T, path, want string) {
	t.Helper()
	if got := readTestFile(t, path); got != want {
		t.Fatalf("unexpected content in %s: %q", path, got)
	}
}

func wantNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected %s to not exist, err=%v", path, err)
	}
}

func wantEmptyDir(t *testing.T, dir string) {
	t.Helper()
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatalf("expected %s to stay empty, entries=%v err=%v", dir, entries, err)
	}
}

// linkKinds creates each kind of directory link that writes must not follow.
var linkKinds = map[string]func(t *testing.T, targetDir, link string){
	"symlink": func(t *testing.T, targetDir, link string) {
		t.Helper()
		if err := os.Symlink(targetDir, link); err != nil {
			t.Skipf("symlinks unsupported on this platform: %v", err)
		}
	},
	"junction": func(t *testing.T, targetDir, link string) {
		t.Helper()
		if runtime.GOOS != "windows" {
			t.Skip("junctions are Windows-only")
		}
		// Creating a junction needs no elevation.
		if out, err := exec.Command("cmd", "/c", "mklink", "/J", link, targetDir).CombinedOutput(); err != nil {
			t.Skipf("junctions unavailable: %v: %s", err, out)
		}
	},
}

// --- Servers ---

func setIsolatedTestEnv(t *testing.T) string {
	t.Helper()
	base := t.TempDir()
	t.Setenv("HOME", base)
	t.Setenv("USERPROFILE", base)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(base, "xdg-config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(base, "xdg-data"))
	t.Setenv("AppData", filepath.Join(base, "appdata"))
	t.Setenv("LOCALAPPDATA", filepath.Join(base, "localappdata"))
	return base
}

// testHomeDir is the home folder newTestServer redirected the test to.
func testHomeDir(t *testing.T) string {
	t.Helper()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatalf("UserHomeDir: %v", err)
	}
	return home
}

func findTestPython(t *testing.T) string {
	t.Helper()
	candidates := []string{"python3", "python"}
	if runtime.GOOS == "windows" {
		candidates = []string{"python", "python3"}
	}
	for _, name := range candidates {
		p, err := exec.LookPath(name)
		if err != nil || p == "" {
			continue
		}
		norm := strings.ToLower(strings.ReplaceAll(p, `\`, "/"))
		if strings.Contains(norm, "/microsoft/windowsapps/") {
			continue
		}
		if err := exec.Command(p, "--version").Run(); err == nil {
			return p
		}
	}
	t.Skip("python interpreter not available for server tests")
	return ""
}

func newTestServer(t *testing.T, dialogs DesktopDialogs) *Server {
	t.Helper()
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	sdkFS := os.DirFS(filepath.Join("..", "..", "python"))
	mgr := worker.NewManager(os.DirFS(filepath.Join("..", "..")))
	mgr.SetSDKAssets(sdkFS)
	srv := New(cfgStore, mgr, dialogs)
	// Unit tests never reach GitHub; tests that need answers replace this.
	srv.github = offlineGitHub{}
	srv.SetScaffoldAssets(os.DirFS(filepath.Join("..", "..", "examples", "demo_library")))
	srv.SetSDKAssets(sdkFS)
	srv.SetSkillAssets(os.DirFS(filepath.Join("..", "..", "skills", "slidercad-modeling")))
	t.Cleanup(srv.Shutdown)
	return srv
}

// stubWorkerStart and stubWorkerEnd surround the routes a test's stub worker answers. The routes
// are Python: get(h) and post(h, body) for what the stub does not answer itself, by h.path.
const stubWorkerStart = `
import json, os, socketserver, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOKEN = os.environ.get("SLIDERCAD_WORKER_TOKEN", "")

class Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class Handler(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def authorized(self):
        return self.headers.get("Authorization") == f"Bearer {TOKEN}"
    def send(self, obj, code=200):
        self.send_raw(json.dumps(obj, separators=(",", ":")).encode(), "application/json", code)
    def send_raw(self, body, content_type, code=200):
        self.send_response(code)
        self.send_header("Content-Type", content_type)
        self.send_header("Content-Length", str(len(body)))
        self.end_headers()
        self.wfile.write(body)
    def do_GET(self):
        if not self.authorized(): return self.send({"ok": False}, 401)
        if self.path == "/health": return self.send({"ok": True})
        if self.path == "/models": return self.send({"ok": True, "models": []})
        get(self)
    def do_POST(self):
        if not self.authorized(): return self.send({"ok": False}, 401)
        n = int(self.headers.get("Content-Length", "0") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        if self.path in ("/configure", "/reload"): return self.send({"ok": True, "models": [], "library_errors": {}})
        post(self, body)

def get(h): h.send({"ok": False}, 404)
`

const stubWorkerEnd = `
srv = Server(("127.0.0.1", 0), Handler)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`

// newStubWorkerServer is a server build with one library, "lib", whose worker answers with routes.
func newStubWorkerServer(t *testing.T, routes string) *Server {
	t.Helper()
	py := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(cfgStore, worker.NewManager(workertest.StubFS(stubWorkerStart+routes+stubWorkerEnd)), nil)
	t.Cleanup(srv.Shutdown)
	libDir := t.TempDir()
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = py
	})
	return srv
}

func changeConfig(t *testing.T, srv *Server, change func(*config.Config)) {
	t.Helper()
	if _, err := srv.cfgStore.Update(change); err != nil {
		t.Fatalf("update config: %v", err)
	}
}

// addTestLibraries configures one library per ID, each rooted at the given path.
func addTestLibraries(t *testing.T, srv *Server, paths map[string]string) {
	t.Helper()
	changeConfig(t, srv, func(c *config.Config) {
		for id, path := range paths {
			c.Libraries = append(c.Libraries, config.Library{ID: id, Name: id, Path: path})
		}
	})
}

// serveLibraries saves the libraries as the page does and starts the worker on them, or skips the
// test when there is no Python.
func serveLibraries(t *testing.T, srv *Server, libs ...config.Library) configResponse {
	t.Helper()
	var resp configResponse
	decode(t, mustServe(t, srv, http.MethodPost, "/api/config", map[string]any{
		"libraries":   libs,
		"python_path": findTestPython(t),
	}), &resp)
	return resp
}

// --- Event streams ---

// sseFrame is one event as it goes over the wire.
type sseFrame struct{ id, event, data string }

// readEvents opens an event stream and returns its events, and its keepalives, as they arrive.
func readEvents(t *testing.T, srv *Server) (<-chan sseFrame, <-chan struct{}) {
	t.Helper()
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/events", nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := ts.Client().Do(req)
	if err != nil {
		t.Fatalf("connect /events: %v", err)
	}
	t.Cleanup(func() { resp.Body.Close() })
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("SSE status = %d", resp.StatusCode)
	}

	events := make(chan sseFrame, 128)
	keepalives := make(chan struct{}, 1)
	go func() {
		var cur sseFrame
		for sc := bufio.NewScanner(resp.Body); sc.Scan(); {
			switch field, value, _ := strings.Cut(sc.Text(), ": "); field {
			case "id":
				cur.id = value
			case "event":
				cur.event = value
			case "data":
				cur.data = value
			case "":
				if value == "keepalive" {
					select {
					case keepalives <- struct{}{}:
					default:
					}
				} else if cur.event != "" {
					events <- cur
					cur = sseFrame{}
				}
			}
		}
	}()
	return events, keepalives
}

// waitConnected returns a stream's first event, which has to be "connected".
func waitConnected(t *testing.T, events <-chan sseFrame) sseFrame {
	t.Helper()
	select {
	case f := <-events:
		if f.event != "connected" {
			t.Fatalf("expected connected frame first, got %+v", f)
		}
		return f
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for connected SSE event")
		return sseFrame{}
	}
}

// waitForEvent reads events up to the next one with the given name.
func waitForEvent(t *testing.T, events <-chan sseFrame, name string) sseFrame {
	t.Helper()
	deadline := time.After(3 * time.Second)
	for {
		select {
		case f := <-events:
			if f.event == name {
				return f
			}
		case <-deadline:
			t.Fatalf("timed out waiting for a %q event", name)
		}
	}
}

// --- Desktop stand-ins ---

type stubDialogs struct {
	dirPath      string
	dirErr       error
	lastDirStart string
	filePath     string
	fileErr      error
	saveErr      error
	lastSaveDir  string
	lastSave     string
}

func (d *stubDialogs) ChooseDirectory(title, startDir string) (string, error) {
	d.lastDirStart = startDir
	if d.dirErr != nil {
		return "", d.dirErr
	}
	return d.dirPath, nil
}

func (d *stubDialogs) ChooseFile(title, startDir string) (string, error) {
	if d.fileErr != nil {
		return "", d.fileErr
	}
	return d.filePath, nil
}

func (d *stubDialogs) SaveFile(title, defaultDir, defaultFilename, filterName, filterPattern string) (string, error) {
	d.lastSaveDir = defaultDir
	d.lastSave = defaultFilename
	return "", d.saveErr
}

type stubWindow struct {
	mu        sync.Mutex
	maximised bool
}

func (w *stubWindow) Minimise() {}

func (w *stubWindow) ToggleMaximise() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.maximised = !w.maximised
	return w.maximised
}

func (w *stubWindow) IsMaximised() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.maximised
}

func (w *stubWindow) Close() {}
