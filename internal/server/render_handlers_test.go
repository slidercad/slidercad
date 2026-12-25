package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

func TestWorkerListCoercionAndEmptyStringHandling(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "list_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field
from typing import List, Optional

@dataclass
class SlotsParams:
    z_positions: Optional[List[float]] = None

@dataclass
class ListDemoParams:
    slots: SlotsParams = field(default_factory=SlotsParams)

def export_filename(params: ListDemoParams) -> str:
    if params.slots.z_positions is None:
        return "list_demo_auto"
    return "list_demo_" + "_".join(str(int(v)) for v in params.slots.z_positions)

def create_list_demo(params: ListDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "list_demo.py"), modelSrc)

	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// Empty string must coerce to None (not empty string)
	serve(srv, http.MethodPost, modelPath("test-lib/models/list_demo", "/export"), `{"format":"stl","params":{"slots":{"z_positions":""}}}`)
	if dialogs.lastSave != "list_demo_auto.stl" {
		t.Fatalf("expected empty string to coerce to None -> 'list_demo_auto.stl', got %q", dialogs.lastSave)
	}

	// Comma-separated string must coerce to List[float]
	serve(srv, http.MethodPost, modelPath("test-lib/models/list_demo", "/export"), `{"format":"stl","params":{"slots":{"z_positions":"10, 25.0, 40"}}}`)
	if dialogs.lastSave != "list_demo_10_25_40.stl" {
		t.Fatalf("expected CSV list coercion -> 'list_demo_10_25_40.stl', got %q", dialogs.lastSave)
	}

	// Verify warm reload picks up edited .py without restarting worker
	editedSrc := `from dataclasses import dataclass, field
from typing import List, Optional

@dataclass
class SlotsParams:
    z_positions: Optional[List[float]] = None

@dataclass
class ListDemoParams:
    slots: SlotsParams = field(default_factory=SlotsParams)

def export_filename(params: ListDemoParams) -> str:
    return "list_demo_reloaded"

def create_list_demo(params: ListDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "list_demo.py"), editedSrc)
	if err := srv.worker.Reload(t.Context()); err != nil {
		t.Fatalf("warm Reload failed: %v", err)
	}
	serve(srv, http.MethodPost, modelPath("test-lib/models/list_demo", "/export"), `{"format":"stl","params":{}}`)
	if dialogs.lastSave != "list_demo_reloaded.stl" {
		t.Fatalf("expected warm reload to update module -> 'list_demo_reloaded.stl', got %q", dialogs.lastSave)
	}
}

func TestDynamicRelaysWorkerAnswers(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	// Echoes the request body for lib/echo so the test sees what the worker was sent.
	stubWorker := `
import json, os, socketserver
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOKEN = os.environ.get("SLIDERCAD_WORKER_TOKEN", "")

class _Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class H(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def _send(self, obj, code=200):
        b = json.dumps(obj, separators=(",", ":")).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_GET(self):
        if self.headers.get("Authorization") != f"Bearer {TOKEN}": return self._send({"ok": False}, 401)
        if self.path == "/health": return self._send({"ok": True})
        if self.path == "/models": return self._send({"ok": True, "models": []})
        self._send({"ok": False}, 404)
    def do_POST(self):
        if self.headers.get("Authorization") != f"Bearer {TOKEN}": return self._send({"ok": False}, 401)
        n = int(self.headers.get("Content-Length", "0") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        if self.path == "/configure": return self._send({"ok": True, "models": [], "library_errors": {}})
        if self.path == "/models/lib%2Fecho/dynamic":
            return self._send({"ok": True, "fields": {"w": {"max": 9.1}}, "echo": body})
        if self.path == "/models/lib%2Fbroken/dynamic":
            return self._send({"ok": False, "error": "SyntaxError: bad", "traceback": "tb line 1"}, 422)
        if self.path == "/models/lib%2Fcrash/dynamic":
            return self._send({"ok": False, "error": "boom"}, 500)
        if self.path == "/models/lib%2Fbad/dynamic":
            return self._send({"ok": False, "error": "spec_presets must be an object"}, 400)
        if self.path == "/models/lib%2Fodd/dynamic":
            return self._send({"ok": False, "error": "odd"}, 418)
        self._send({"ok": False, "error": "Unknown model: missing"}, 404)

srv = _Server(("127.0.0.1", 0), H)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`
	mgr := worker.NewManager(workertest.StubFS(stubWorker))
	srv := New(cfgStore, mgr, nil)
	t.Cleanup(func() { srv.Shutdown() })

	libDir := t.TempDir()
	if _, err := cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
	}); err != nil {
		t.Fatal(err)
	}

	post := func(id, body string) *httptest.ResponseRecorder {
		return serve(srv, http.MethodPost, modelPath(id, "/dynamic"), body)
	}

	rec := post("lib/echo", `{"params":{"a":1},"spec_presets":{"screw":{"m5":{"d":5}}}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("200 relay status = %d (%s)", rec.Code, rec.Body.String())
	}
	var ok struct {
		Fields map[string]map[string]float64 `json:"fields"`
		Echo   struct {
			Params      map[string]any `json:"params"`
			SpecPresets map[string]any `json:"spec_presets"`
		} `json:"echo"`
	}
	decode(t, rec, &ok)
	if ok.Fields["w"]["max"] != 9.1 {
		t.Fatalf("worker body was not relayed unchanged: %s", rec.Body.String())
	}
	if ok.Echo.Params["a"] != 1.0 || ok.Echo.SpecPresets["screw"] == nil {
		t.Fatalf("worker did not get params and spec_presets: %s", rec.Body.String())
	}

	// Both request keys are optional: the worker still gets objects.
	rec = post("lib/echo", `{}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"echo":{"params":{},"spec_presets":{}}`)) {
		t.Fatalf("empty request should send empty objects: %d %s", rec.Code, rec.Body.String())
	}

	cases := []struct {
		id     string
		status int
		code   string
	}{
		{"lib/missing", http.StatusNotFound, "model_not_found"},
		{"lib/bad", http.StatusBadRequest, "bad_request"},
		{"lib/broken", http.StatusUnprocessableEntity, "model_error"},
		{"lib/crash", http.StatusUnprocessableEntity, "model_error"},
		{"lib/odd", http.StatusBadGateway, "worker_error"},
	}
	for _, tc := range cases {
		rec = post(tc.id, `{"params":{}}`)
		var env struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if rec.Code != tc.status || env.Code != tc.code {
			t.Errorf("%s: got %d %q, want %d %q (%s)", tc.id, rec.Code, env.Code, tc.status, tc.code, rec.Body.String())
		}
	}
	if rec = post("lib/broken", `{}`); !bytes.Contains(rec.Body.Bytes(), []byte("tb line 1")) {
		t.Errorf("422 should carry the traceback: %s", rec.Body.String())
	}
}

func TestCancelRenderAndRenderRawStreaming(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	stubWorker := `
import json, os, socketserver, sys, time
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from urllib.parse import unquote

TOKEN = os.environ.get("SLIDERCAD_WORKER_TOKEN", "")

class _Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class H(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def _ok(self):
        return self.headers.get("Authorization") == f"Bearer {TOKEN}"
    def _send(self, obj, code=200):
        b = json.dumps(obj, separators=(",", ":")).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_GET(self):
        if not self._ok(): return self._send({"ok": False}, 401)
        if self.path == "/health": return self._send({"ok": True})
        if self.path == "/models": return self._send({"ok": True, "models": []})
        self._send({"ok": False}, 404)
    def do_POST(self):
        if not self._ok(): return self._send({"ok": False}, 401)
        n = int(self.headers.get("Content-Length", "0") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        if self.path == "/configure": return self._send({"ok": True, "models": [], "library_errors": {}})
        if self.path == "/models/lib%2Fslow/render":
            time.sleep(30)
            return self._send({"ok": True})
        if self.path == "/models/lib%2Ffast/render":
            return self._send({"ok": True, "model_id": "lib/fast", "shapes": {"parts": []}, "raw_marker": 42})
        if self.path == "/models/lib%2Fbroken/render":
            return self._send({"ok": False, "error": "SyntaxError: bad", "traceback": "tb line 1", "summary": "A fillet or chamfer failed."}, 422)
        self._send({"ok": False, "error": "Unknown model: missing"}, 404)

srv = _Server(("127.0.0.1", 0), H)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`
	mgr := worker.NewManager(workertest.StubFS(stubWorker))
	srv := New(cfgStore, mgr, nil)
	t.Cleanup(func() { srv.Shutdown() })

	libDir := t.TempDir()
	_, err = cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
	})
	if err != nil {
		t.Fatal(err)
	}

	// RenderRaw streams raw JSON directly including custom fields without re-marshaling
	rec := serve(srv, http.MethodPost, modelPath("lib/fast", "/render"), `{"params":{}}`)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte(`"raw_marker":42`)) {
		t.Fatalf("expected raw streamed JSON, got %d %s", rec.Code, rec.Body.String())
	}

	// Model error returns 422 with standardized error envelope & traceback
	rec = serve(srv, http.MethodPost, modelPath("lib/broken", "/render"), `{"params":{}}`)
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 on model error, got %d (%s)", rec.Code, rec.Body.String())
	}
	var errResp struct {
		OK        bool   `json:"ok"`
		Code      string `json:"code"`
		Error     string `json:"error"`
		Traceback string `json:"traceback"`
		Summary   string `json:"summary"`
	}
	decode(t, rec, &errResp)
	if errResp.OK || errResp.Code != "model_build_error" || errResp.Traceback != "tb line 1" || errResp.Summary != "A fillet or chamfer failed." {
		t.Fatalf("unexpected 422 envelope: %s", rec.Body.String())
	}

	// Start slow render in background and cancel it via POST /api/render/cancel
	slowDone := make(chan int, 1)
	go func() {
		r := serve(srv, http.MethodPost, modelPath("lib/slow", "/render"), `{"params":{}}`)
		slowDone <- r.Code
	}()
	time.Sleep(100 * time.Millisecond)

	rec = mustServe(t, srv, http.MethodPost, "/api/render/cancel", `{}`)
	var cancelResp struct {
		OK        bool `json:"ok"`
		Cancelled bool `json:"cancelled"`
	}
	decode(t, rec, &cancelResp)
	if !cancelResp.OK || !cancelResp.Cancelled {
		t.Fatalf("unexpected cancel response: %s", rec.Body.String())
	}

	select {
	case <-slowDone:
	case <-time.After(3 * time.Second):
		t.Fatal("slow render did not unblock after /api/render/cancel")
	}

	// Subsequent render succeeds on the respawned worker
	mustServe(t, srv, http.MethodPost, modelPath("lib/fast", "/render"), `{"params":{}}`)
}

func TestExportServerDownloadAndQualityValidation(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	stubWorker := `
import json, os, socketserver, sys
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer

TOKEN = os.environ.get("SLIDERCAD_WORKER_TOKEN", "")

class _Server(ThreadingHTTPServer):
    def server_bind(self):
        socketserver.TCPServer.server_bind(self)
        host, port = self.server_address[:2]
        self.server_name = str(host)
        self.server_port = int(port)

class H(BaseHTTPRequestHandler):
    def log_message(self, *args): pass
    def _ok(self):
        return self.headers.get("Authorization") == f"Bearer {TOKEN}"
    def _send(self, obj, code=200):
        b = json.dumps(obj).encode()
        self.send_response(code)
        self.send_header("Content-Type", "application/json")
        self.send_header("Content-Length", str(len(b)))
        self.end_headers()
        self.wfile.write(b)
    def do_POST(self):
        if not self._ok(): return self._send({"ok": False}, 401)
        n = int(self.headers.get("Content-Length", "0") or 0)
        body = json.loads(self.rfile.read(n)) if n else {}
        if self.path == "/configure": return self._send({"ok": True, "models": [], "library_errors": {}})
        if self.path.endswith("/render"):
            return self._send({"ok": True, "echo_include_preview": body.get("include_preview", "omitted")})
        if self.path.endswith("/export-name"):
            return self._send({"ok": True, "export_filename": "bracket_part", "library_id": "lib"})
        if self.path.endswith("/export"):
            payload = ("MESH:" + str(body.get("quality")) + ":" + str(body.get("format"))).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        self._send({"ok": False}, 404)

srv = _Server(("127.0.0.1", 0), H)
print(f"READY {srv.server_address[1]}", flush=True)
srv.serve_forever()
`
	mgr := worker.NewManager(workertest.StubFS(stubWorker))
	srv := New(cfgStore, mgr, nil) // nil dialogs simulates -tags server mode
	t.Cleanup(func() { srv.Shutdown() })

	libDir := t.TempDir()
	_, _ = cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
	})

	// Server mode download streams attachment with sanitized Content-Disposition
	rec := serve(srv, http.MethodPost, modelPath("lib/bracket", "/export"), `{"format":"stl","quality":"fine","filename":"../../evil\"; hack.stl","params":{}}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 browser download, got %d (%s)", rec.Code, rec.Body.String())
	}
	if rec.Header().Get("Content-Type") != "application/octet-stream" {
		t.Fatalf("unexpected Content-Type: %q", rec.Header().Get("Content-Type"))
	}
	disp := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(disp, "attachment;") || strings.Contains(disp, "..") || strings.Contains(disp, "/") {
		t.Fatalf("unsafe Content-Disposition header: %q", disp)
	}
	if rec.Body.String() != "MESH:fine:stl" {
		t.Fatalf("unexpected exported bytes: %q", rec.Body.String())
	}

	// Validation rejections (400)
	badPayloads := []string{
		`{"format":"obj","params":{}}`,
		`{"format":"stl","quality":"ultra","params":{}}`,
		`{"format":"stl","quality":"custom","params":{}}`,
		`{"format":"stl","quality":"custom","linear_deflection":-0.1,"angular_deflection":0.2,"params":{}}`,
		`{"format":"stl","quality":"custom","linear_deflection":0.1,"angular_deflection":9.9,"params":{}}`,
	}
	for _, body := range badPayloads {
		rec = serve(srv, http.MethodPost, modelPath("lib/bracket", "/export"), body)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400 for export payload %s, got %d (%s)", body, rec.Code, rec.Body.String())
		}
	}

	// Render forwards include_preview: false when disabled and omits it by default
	recRenderDefault := serve(srv, http.MethodPost, modelPath("lib/bracket", "/render"), `{"params":{}}`)
	var renderResp struct {
		EchoIncludePreview any `json:"echo_include_preview"`
	}
	if recRenderDefault.Code != http.StatusOK || json.Unmarshal(recRenderDefault.Body.Bytes(), &renderResp) != nil || renderResp.EchoIncludePreview != "omitted" {
		t.Fatalf("default render include_preview forwarding failed: %d %s", recRenderDefault.Code, recRenderDefault.Body.String())
	}
	recRenderNoPrev := serve(srv, http.MethodPost, modelPath("lib/bracket", "/render"), `{"params":{},"include_preview":false}`)
	renderResp = struct {
		EchoIncludePreview any `json:"echo_include_preview"`
	}{}
	if recRenderNoPrev.Code != http.StatusOK || json.Unmarshal(recRenderNoPrev.Body.Bytes(), &renderResp) != nil || renderResp.EchoIncludePreview != false {
		t.Fatalf("include_preview=false render forwarding failed: %d %s", recRenderNoPrev.Code, recRenderNoPrev.Body.String())
	}
}

func TestSanitizeExportStem(t *testing.T) {
	// Windows reserved device names (case-insensitive, with or without extension/sub-extension)
	for _, reserved := range []string{"CON", "con", "CON.stl", "prn", "AUX.step", "nul.3mf", "COM1", "com9", "LPT1", "lpt9.stl", "CON.part"} {
		got := sanitizeExportStem(reserved, "model")
		if !strings.HasPrefix(got, "export_") {
			t.Errorf("sanitizeExportStem(%q) = %q, expected 'export_' prefix", reserved, got)
		}
	}

	// Non-reserved names remain unprefixed
	for in, want := range map[string]string{
		"CON0":        "CON0",
		"COM10":       "COM10",
		"config":      "config",
		"bracket.stl": "bracket",
		"../../a/b":   "b",
		"...":         "model",
	} {
		if got := sanitizeExportStem(in, "model"); got != want {
			t.Errorf("sanitizeExportStem(%q) = %q, want %q", in, got, want)
		}
	}

	// Length clamped to <= 120 chars
	long := strings.Repeat("a", 400)
	gotLong := sanitizeExportStem(long, "model")
	if len(gotLong) != 120 {
		t.Fatalf("expected length 120, got %d (%q)", len(gotLong), gotLong)
	}

	longReserved := "CON." + strings.Repeat("x", 150)
	gotLongReserved := sanitizeExportStem(longReserved, "model")
	if !strings.HasPrefix(gotLongReserved, "export_CON.") || len(gotLongReserved) > 120 {
		t.Fatalf("expected prefixed and <=120 chars for %q, got len=%d (%q)", longReserved, len(gotLongReserved), gotLongReserved)
	}
}
