package server

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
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

def create(params: ListDemoParams):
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

def create(params: ListDemoParams):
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
class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized(): return
        if self.path == "/health": return self.send_json({"ok": True})
        if self.path == "/models": return self.send_json({"ok": True, "models": []})
        self.send_json({"ok": False}, 404)
    def do_POST(self):
        if not self.authorized(): return
        body = self.read_json()
        if self.path == "/configure": return self.send_json({"ok": True, "models": [], "library_errors": {}})
        if self.path == "/models/lib%2Fecho/dynamic":
            return self.send_json({"ok": True, "fields": {"w": {"max": 9.1}}, "echo": body})
        if self.path == "/models/lib%2Fbroken/dynamic":
            return self.send_json({"ok": False, "error": "SyntaxError: bad", "traceback": "tb line 1"}, 422)
        if self.path == "/models/lib%2Fcrash/dynamic":
            return self.send_json({"ok": False, "error": "boom"}, 500)
        if self.path == "/models/lib%2Fbad/dynamic":
            return self.send_json({"ok": False, "error": "spec_presets must be an object"}, 400)
        if self.path == "/models/lib%2Fodd/dynamic":
            return self.send_json({"ok": False, "error": "odd"}, 418)
        self.send_json({"ok": False, "error": "Unknown model: missing"}, 404)
`
	mgr := worker.NewManager(workertest.HandlerFS(stubWorker))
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

func TestInspectRelaysWorkerAnswers(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	stubWorker := `
class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized(): return
        if self.path == "/health": return self.send_json({"ok": True})
        if self.path == "/models": return self.send_json({"ok": True, "models": []})
        self.send_json({"ok": False}, 404)
    def do_POST(self):
        if not self.authorized(): return
        body = self.read_json()
        if self.path == "/configure": return self.send_json({"ok": True, "models": [], "library_errors": {}})
        if self.path == "/models/lib%2Fecho/inspect":
            return self.send_json({
                "ok": True,
                "element": {"part": "Box", "part_id": body.get("part_id"), "kind": body.get("kind"), "index": body.get("index"), "geometry": "plane"},
                "echo": body,
            })
        if self.path == "/models/lib%2Fbad/inspect":
            return self.send_json({"ok": False, "error": "kind must be 'face' or 'edge'"}, 400)
        if self.path == "/models/lib%2Fedited/inspect":
            return self.send_json({"ok": False, "error": "changed", "code": "view_outdated"}, 409)
        if self.path == "/models/lib%2Fbroken/inspect":
            return self.send_json({"ok": False, "error": "parse error"}, 422)
        self.send_json({"ok": False, "error": "Unknown part"}, 404)
`
	mgr := worker.NewManager(workertest.HandlerFS(stubWorker))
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
		return serve(srv, http.MethodPost, modelPath(id, "/inspect"), body)
	}

	rec := post("lib/echo", `{"params":{"w":10},"layout":"flat","part_id":"/Box/Box","kind":"face","index":3}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("200 relay status = %d (%s)", rec.Code, rec.Body.String())
	}
	var ok struct {
		Element struct {
			Part   string `json:"part"`
			PartID string `json:"part_id"`
			Kind   string `json:"kind"`
			Index  int    `json:"index"`
		} `json:"element"`
		Echo struct {
			Params map[string]any `json:"params"`
			Layout string         `json:"layout"`
			PartID string         `json:"part_id"`
			Kind   string         `json:"kind"`
			Index  int            `json:"index"`
		} `json:"echo"`
	}
	decode(t, rec, &ok)
	if ok.Element.Part != "Box" || ok.Element.PartID != "/Box/Box" || ok.Element.Kind != "face" || ok.Element.Index != 3 {
		t.Fatalf("unexpected element: %+v", ok.Element)
	}
	if ok.Echo.Layout != "flat" {
		t.Fatalf("unexpected forwarded options: %+v", ok.Echo)
	}

	// Malformed JSON returns 400.
	rec = post("lib/echo", "{bad")
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed JSON status = %d, want 400", rec.Code)
	}

	for _, tc := range []struct {
		id     string
		status int
		code   string
	}{
		{"lib/bad", http.StatusBadRequest, "bad_request"},
		{"lib/missing", http.StatusNotFound, "model_not_found"},
		{"lib/edited", http.StatusConflict, "view_outdated"},
		{"lib/broken", http.StatusUnprocessableEntity, "model_error"},
	} {
		rec = post(tc.id, `{"params":{},"part_id":"/Box/Box","kind":"face","index":0}`)
		var env struct {
			Code string `json:"code"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &env)
		if rec.Code != tc.status || env.Code != tc.code {
			t.Errorf("%s: got %d %q, want %d %q (%s)", tc.id, rec.Code, env.Code, tc.status, tc.code, rec.Body.String())
		}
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
OUTPUT = sys.argv[sys.argv.index("--output-file") + 1]
if os.path.exists("no-restart"):
    open(OUTPUT, "wb").close()
    sys.exit(1)

class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized(): return
        if self.path == "/health": return self.send_json({"ok": True})
        if self.path == "/models": return self.send_json({"ok": True, "models": []})
        self.send_json({"ok": False}, 404)
    def do_POST(self):
        if not self.authorized(): return
        body = self.read_json()
        if self.path == "/configure": return self.send_json({"ok": True, "models": [], "library_errors": {}})
        if self.path in ("/models/lib%2Fslow/render", "/models/lib%2Fcrash/render", "/models/lib%2Flast/render"):
            if "last" in self.path: open("no-restart", "wb").close()
            with open(OUTPUT, "wb") as file:
                file.write(f"{body['build_id']}\nreach 40\n".encode())
            if "crash" in self.path: os._exit(3)
            time.sleep(30)
            return self.send_json({"ok": True})
        if self.path == "/models/lib%2Ffast/render":
            return self.send_json({"ok": True, "model_id": "lib/fast", "shapes": {"parts": []}, "raw_marker": 42})
        if self.path == "/models/lib%2Fbroken/render":
            return self.send_json({"ok": False, "error": "SyntaxError: bad", "traceback": "tb line 1", "summary": "A fillet or chamfer failed."}, 422)
        self.send_json({"ok": False, "error": "Unknown model: missing"}, 404)
`
	mgr := worker.NewManager(workertest.HandlerFS(stubWorker))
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
	renderSlowly := func(modelID, buildID string) {
		r := serve(srv, http.MethodPost, modelPath(modelID, "/render"), `{"params":{},"build_id":"`+buildID+`"}`)
		slowDone <- r.Code
	}
	go renderSlowly("lib/slow", "edit-1")

	// What it prints is there while it hangs, under its own ID only.
	outputOf := func(buildID string) string {
		var resp buildOutputResponse
		decode(t, mustServe(t, srv, http.MethodGet, "/api/render/"+buildID+"/output", nil), &resp)
		return resp.Output
	}
	waitForOutput := func(buildID string) {
		for deadline := time.Now().Add(5 * time.Second); outputOf(buildID) == ""; time.Sleep(10 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.Fatalf("no output of %s", buildID)
			}
		}
	}
	waitForOutput("edit-1")
	if got, other := outputOf("edit-1"), outputOf("edit-2"); got != "reach 40\n" || other != "" {
		t.Fatalf("output %q, and %q of another build", got, other)
	}

	rec = mustServe(t, srv, http.MethodPost, "/api/render/cancel", `{"build_id":"edit-1"}`)
	var cancelResp cancelRenderResponse
	decode(t, rec, &cancelResp)
	if want := (cancelRenderResponse{OK: true, Cancelled: true, Output: "reach 40\n"}); cancelResp != want {
		t.Fatalf("unexpected cancel response: %s", rec.Body.String())
	}

	select {
	case <-slowDone:
	case <-time.After(3 * time.Second):
		t.Fatal("slow render did not unblock after /api/render/cancel")
	}

	// Subsequent render succeeds on the respawned worker
	mustServe(t, srv, http.MethodPost, modelPath("lib/fast", "/render"), `{"params":{}}`)

	// A build that takes the worker down fails with what it printed.
	rec = serve(srv, http.MethodPost, modelPath("lib/crash", "/render"), `{"params":{},"build_id":"edit-3"}`)
	var crashed errorResponse
	decode(t, rec, &crashed)
	if rec.Code != http.StatusBadGateway || crashed.Code != "worker_error" || crashed.Output != "reach 40\n" {
		t.Fatalf("crash: %d %s", rec.Code, rec.Body.String())
	}

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodPost, modelPath("lib/fast", "/render"), `{"params":{},"build_id":"two\nlines"}`},
		{http.MethodPost, "/api/render/cancel", `{"build_id":"two\nlines"}`},
		{http.MethodGet, "/api/render/" + strings.Repeat("x", 65) + "/output", ""},
	} {
		if rec = serve(srv, tc.method, tc.path, tc.body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s %s with a bad build ID = %d", tc.method, tc.path, rec.Code)
		}
	}

	// A cancel that leaves no worker running is an error, and still has what the build printed.
	mustServe(t, srv, http.MethodPost, modelPath("lib/fast", "/render"), `{"params":{}}`)
	go renderSlowly("lib/last", "edit-4")
	waitForOutput("edit-4")
	rec = serve(srv, http.MethodPost, "/api/render/cancel", `{"build_id":"edit-4"}`)
	<-slowDone
	var failed errorResponse
	decode(t, rec, &failed)
	if rec.Code != http.StatusBadGateway || failed.Code != "worker_cancel_failed" || failed.Output != "reach 40\n" {
		t.Fatalf("cancel without a restart: %d %s", rec.Code, rec.Body.String())
	}
}

func TestExportServerDownloadAndQualityValidation(t *testing.T) {
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}

	stubWorker := `
class Handler(StubHandler):
    def do_POST(self):
        if not self.authorized(): return
        body = self.read_json()
        if self.path == "/configure": return self.send_json({"ok": True, "models": [], "library_errors": {}})
        if self.path.endswith("/render"):
            return self.send_json({"ok": True, "echo_include_preview": body.get("include_preview", "omitted")})
        if self.path.endswith("/export-name"):
            return self.send_json({"ok": True, "export_filename": "bracket_part", "library_id": "lib"})
        if self.path.endswith("/export"):
            payload = ("MESH:" + str(body.get("quality")) + ":" + str(body.get("format"))).encode()
            self.send_response(200)
            self.send_header("Content-Type", "application/octet-stream")
            if body.get("format") == "3mf": self.send_header("X-SliderCAD-View-Outdated", "1")
            self.send_header("Content-Length", str(len(payload)))
            self.end_headers()
            self.wfile.write(payload)
            return
        self.send_json({"ok": False}, 404)
`
	mgr := worker.NewManager(workertest.HandlerFS(stubWorker))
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
	for format, want := range map[string]string{"stl": "", "3mf": "1"} {
		rec = serve(srv, http.MethodPost, modelPath("lib/bracket", "/export"), `{"format":"`+format+`","params":{}}`)
		if got := rec.Header().Get(worker.ViewOutdatedHeader); got != want {
			t.Errorf("%s export: %s = %q, want %q", format, worker.ViewOutdatedHeader, got, want)
		}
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

// newLayoutServer serves lib/clamp from a stub worker that answers with the request it got, except for
// the layout "broken", which fails, and "again", whose files are there already.
func newLayoutServer(t *testing.T, dialogs DesktopDialogs, exportDir string) *Server {
	t.Helper()
	pyExe := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	stubWorker := `
class Handler(StubHandler):
    def do_POST(self):
        if not self.authorized(): return
        body = self.read_json()
        action = self.path.rsplit("/", 1)[-1]
        if action == "configure": return self.send_json({"ok": True, "models": [], "library_errors": {}})
        if action == "export-name":
            return self.send_json({"ok": True, "export_filename": "clamp_" + body.get("layout", "assembled")})
        if body.get("layout") == "broken":
            return self.send_json({"ok": False, "stage": "layout", "error": "no such side", "traceback": "tb", "summary": "sum", "output": "said"}, 500)
        if "Nut" in body.get("parts", []):
            return self.send_json({"ok": False, "error": "No part named 'Nut'"}, 400)
        if body.get("layout") == "again" and not body.get("replace_existing"):
            return self.send_json({"ok": False, "error": "already there", "existing": ["clamp_jaw.stl"]}, 409)
        if action == "export" and "output_dir" in body:
            files = [{"part": p, "path": json.dumps(body), "size": 7} for p in body.get("parts", ["Jaw", "Lug"])]
            return self.send_json({"ok": True, "output_dir": body["output_dir"], "files": files})
        outdated = {"view_outdated": True} if body.get("format") == "3mf" else {}
        self.send_json({"ok": True, "path": body.get("output_path", ""), "size": 7, "echo": body, **outdated})
`
	srv := New(cfgStore, worker.NewManager(workertest.HandlerFS(stubWorker)), dialogs)
	t.Cleanup(func() { srv.Shutdown() })
	libDir := t.TempDir()
	if _, err := cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
		c.ExportDir = exportDir
	}); err != nil {
		t.Fatal(err)
	}
	return srv
}

// wantLayoutFailure checks that a request for the layout "broken" says which stage failed, and how.
func wantLayoutFailure(t *testing.T, srv *Server, action, body, code string) {
	t.Helper()
	got := serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", action), body, http.StatusUnprocessableEntity)
	want := map[string]any{
		"ok": false, "code": code, "stage": "layout", "error": "no such side", "traceback": "tb", "summary": "sum",
		"output": "said",
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%s of a broken layout = %v, want %v", action, got, want)
	}
}

func TestRenderForwardsLayout(t *testing.T) {
	srv := newLayoutServer(t, nil, "")
	for body, want := range map[string]any{
		`{"params":{}}`:                           nil,
		`{"params":{},"layout":""}`:               nil,
		`{"params":{},"layout":"assembled"}`:      "assembled",
		`{"params":{},"layout":"print_flat"}`:     "print_flat",
		`{"params":{},"layout":"no such layout"}`: "no such layout",
	} {
		echo := serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/render"), body, http.StatusOK)["echo"]
		if got := echo.(map[string]any)["layout"]; got != want {
			t.Errorf("render of %s sent the worker layout %v, want %v", body, got, want)
		}
	}
	wantLayoutFailure(t, srv, "/render", `{"params":{},"layout":"broken"}`, "model_build_error")
}

func TestRenderForwardsWhatThePageHas(t *testing.T) {
	srv := newLayoutServer(t, nil, "")
	render := func(body string) map[string]any {
		t.Helper()
		return serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/render"), body, http.StatusOK)["echo"].(map[string]any)
	}
	echo := render(`{"params":{},"defer_reference":true,"known_meshes":["a","b"]}`)
	if echo["defer_reference"] != true || !reflect.DeepEqual(echo["known_meshes"], []any{"a", "b"}) {
		t.Errorf("the worker got %v", echo)
	}
	if echo = render(`{"params":{},"from_scratch":true}`); echo["from_scratch"] != true {
		t.Errorf("the worker got %v", echo)
	}
	if echo = render(`{"params":{}}`); len(echo) != 1 {
		t.Errorf("a plain render sent the worker %v, want only its params", echo)
	}
}

func TestExportSaysWhenTheViewWasOutdated(t *testing.T) {
	out := t.TempDir()
	srv := newLayoutServer(t, &stubDialogs{savePath: filepath.Join(out, "clamp.stl")}, out)
	for format, want := range map[string]any{"stl": nil, "3mf": true} {
		body := `{"format":"` + format + `","params":{}}`
		got := serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/export"), body, http.StatusOK)
		if got["view_outdated"] != want {
			t.Errorf("%s export: view_outdated = %v, want %v", format, got["view_outdated"], want)
		}
	}
}

func TestCloseModel(t *testing.T) {
	srv := newLayoutServer(t, nil, "")
	closing := func(status int) map[string]any {
		t.Helper()
		return serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/close"), `{}`, status)
	}
	// With no worker running there is nothing to free, and none is started for it.
	closing(http.StatusOK)
	if running, _ := srv.worker.Status(); running {
		t.Fatal("closing a model started the worker")
	}
	mustServe(t, srv, http.MethodPost, modelPath("lib/clamp", "/render"), `{"params":{}}`)
	closing(http.StatusOK)
}

func TestExportLayoutToTheDesktop(t *testing.T) {
	exportDir := filepath.Join(t.TempDir(), "exports")
	outDir := t.TempDir()
	dialogs := &stubDialogs{dirPath: outDir}
	srv := newLayoutServer(t, dialogs, exportDir)
	export := func(body string, status int) map[string]any {
		t.Helper()
		return serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/export"), body, status)
	}

	got := export(`{"format":"stl","params":{},"layout":"print_flat","parts":["Lug"],"separate_files":true}`, http.StatusOK)
	if dialogs.lastDirStart != exportDir {
		t.Fatalf("the folder dialog started in %q, want %q", dialogs.lastDirStart, exportDir)
	}
	if _, err := os.Stat(exportDir); err != nil {
		t.Fatalf("the export folder should be there to start in: %v", err)
	}
	files, _ := got["files"].([]any)
	if got["output_dir"] != outDir || len(files) != 1 || got["path"] != nil {
		t.Fatalf("one file per part answered %v", got)
	}
	file := files[0].(map[string]any)
	if file["part"] != "Lug" || file["size"] != 7.0 {
		t.Fatalf("exported file = %v", file)
	}
	var sent worker.ExportOptions
	if err := json.Unmarshal([]byte(file["path"].(string)), &sent); err != nil {
		t.Fatal(err)
	}
	want := worker.ExportOptions{
		Format: "stl", Quality: "standard", Layout: "print_flat", Parts: []string{"Lug"},
		SeparateFiles: true, OutputDir: outDir, StemOverride: "clamp_print_flat",
	}
	if !reflect.DeepEqual(sent, want) {
		t.Fatalf("the worker was asked for %+v, want %+v", sent, want)
	}

	wantLayoutFailure(t, srv, "/export", `{"format":"stl","params":{},"layout":"broken","separate_files":true}`, "export_failed")
	if got := export(`{"format":"stl","params":{},"parts":["Nut"],"separate_files":true}`, http.StatusBadRequest); got["code"] != "bad_request" {
		t.Fatalf("a part that is not there answered %v", got)
	}

	dialogs.dirPath = ""
	if got := export(`{"format":"stl","params":{},"separate_files":true}`, http.StatusOK); got["cancelled"] != true || got["files"] != nil {
		t.Fatalf("a cancelled folder dialog answered %v", got)
	}
	dialogs.dirErr = errors.New("no portal")
	if got := export(`{"format":"stl","params":{},"separate_files":true}`, http.StatusInternalServerError); got["code"] != "dialog_error" {
		t.Fatalf("a failed folder dialog answered %v", got)
	}

	// A single file is still saved under the name of its layout.
	export(`{"format":"stl","params":{},"layout":"mill_back"}`, http.StatusOK)
	if dialogs.lastSave != "clamp_mill_back.stl" {
		t.Fatalf("a layout was saved as %q", dialogs.lastSave)
	}
}

func TestExportDirect(t *testing.T) {
	exportDir := filepath.Join(t.TempDir(), "exports")
	dialogs := &stubDialogs{savePath: filepath.Join(t.TempDir(), "asked.3mf")}
	srv := newLayoutServer(t, dialogs, exportDir)
	slicerDir, err := config.SlicerCacheDir()
	if err != nil {
		t.Fatalf("SlicerCacheDir: %v", err)
	}
	export := func(body string, status int) map[string]any {
		t.Helper()
		return serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/export"), body, status)
	}

	for body, file := range map[string]string{
		`{"format":"3mf","params":{},"layout":"print_flat","direct":true}`:       "clamp_print_flat.3mf",
		`{"format":"stl","params":{},"filename":"../../my clamp","direct":true}`: "my_clamp.stl",
	} {
		got := export(body, http.StatusOK)
		wantPath := filepath.Join(slicerDir, file)
		if got["ok"] != true || got["path"] != wantPath || got["size"] != 7.0 {
			t.Errorf("direct export of %s answered %v (want path %s)", body, got, wantPath)
		}
	}
	if dialogs.lastSave != "" {
		t.Fatalf("a direct export asked where to save %q", dialogs.lastSave)
	}
	if _, err := os.Stat(exportDir); !os.IsNotExist(err) {
		t.Fatalf("direct export should not write into or create the user's export folder: err=%v", err)
	}

	// The slicer cache directory is allowed by /api/desktop/open-slicer.
	cachedPath := filepath.Join(slicerDir, "clamp_print_flat.3mf")
	if err := os.WriteFile(cachedPath, []byte("3mfdata"), 0o644); err != nil {
		t.Fatal(err)
	}
	var launched []string
	srv.desktopRunner = func(name string, args ...string) error {
		launched = append([]string{name}, args...)
		return nil
	}
	openBody, _ := json.Marshal(map[string]string{"path": cachedPath})
	rec := mustServe(t, srv, http.MethodPost, "/api/desktop/open-slicer", string(openBody))
	if rec.Code != http.StatusOK || len(launched) == 0 {
		t.Fatalf("open-slicer on cached file failed: code=%d launched=%v", rec.Code, launched)
	}

	wantLayoutFailure(t, srv, "/export", `{"format":"3mf","params":{},"layout":"broken","direct":true}`, "export_failed")

	separate := `{"format":"3mf","params":{},"direct":true,"separate_files":true}`
	if got := export(separate, http.StatusBadRequest); got["code"] != "invalid_export" {
		t.Errorf("a direct export of separate files answered %v", got)
	}
}

func TestPruneSlicerCache(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	touch := func(name string, age time.Duration) {
		t.Helper()
		p := filepath.Join(dir, name)
		if err := os.WriteFile(p, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		mt := now.Add(-age)
		if err := os.Chtimes(p, mt, mt); err != nil {
			t.Fatal(err)
		}
	}

	touch("expired.3mf", 48*time.Hour)
	for i := 0; i < 12; i++ {
		touch(fmt.Sprintf("recent_%02d.3mf", i), time.Duration(i+1)*time.Minute)
	}
	touch("incoming.3mf", 72*time.Hour) // kept by keepName

	pruneSlicerCache(dir, "incoming.3mf", now)

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	// Expect incoming.3mf + the 9 newest recent_00..recent_08 files (10 total including incoming).
	want := []string{
		"incoming.3mf",
		"recent_00.3mf", "recent_01.3mf", "recent_02.3mf",
		"recent_03.3mf", "recent_04.3mf", "recent_05.3mf",
		"recent_06.3mf", "recent_07.3mf", "recent_08.3mf",
	}
	if !slices.Equal(names, want) {
		t.Fatalf("remaining cache files = %v, want %v", names, want)
	}
}

func TestExportDirectNeedsTheDesktop(t *testing.T) {
	srv := newLayoutServer(t, nil, t.TempDir())
	got := serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/export"),
		`{"format":"3mf","params":{},"direct":true}`, http.StatusBadRequest)
	if got["code"] != "desktop_unavailable" {
		t.Fatalf("a direct export from a server answered %v", got)
	}
}

func TestExportAsksBeforeReplacingFiles(t *testing.T) {
	dialogs := &stubDialogs{dirPath: filepath.Join(t.TempDir(), "prints")}
	srv := newLayoutServer(t, dialogs, t.TempDir())
	export := func() map[string]any {
		t.Helper()
		body := `{"format":"stl","params":{},"layout":"again","separate_files":true}`
		return serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/export"), body, http.StatusOK)
	}

	if got := export(); got["cancelled"] != true || got["files"] != nil {
		t.Fatalf("keeping the files answered %v", got)
	}
	dialogs.confirm = true
	if got := export(); got["cancelled"] != false || len(got["files"].([]any)) != 2 {
		t.Fatalf("replacing the files answered %v", got)
	}
	question := "This file is already in prints:\n\nclamp_jaw.stl"
	if want := []string{question, question}; !slices.Equal(dialogs.questions, want) {
		t.Fatalf("asked %q, want %q", dialogs.questions, want)
	}
}

func TestReplaceQuestionNamesTheFirstFiles(t *testing.T) {
	files := []string{"a.stl", "b.stl", "c.stl", "d.stl", "e.stl", "f.stl", "g.stl"}
	want := "These files are already in out:\n\na.stl\nb.stl\nc.stl\nd.stl\ne.stl\nand 2 more"
	if got := replaceQuestion(files, filepath.Join("some", "out")); got != want {
		t.Fatalf("replaceQuestion = %q, want %q", got, want)
	}
}

func TestExportLayoutDownload(t *testing.T) {
	srv := newLayoutServer(t, nil, "")
	export := func(body string) (*httptest.ResponseRecorder, worker.ExportOptions) {
		t.Helper()
		rec := mustServe(t, srv, http.MethodPost, modelPath("lib/clamp", "/export"), body)
		var sent struct {
			Echo worker.ExportOptions `json:"echo"`
		}
		decode(t, rec, &sent)
		return rec, sent.Echo
	}

	rec, sent := export(`{"format":"3mf","params":{},"layout":"print_flat","separate_files":true,"filename":"my clamp.3mf"}`)
	if got := rec.Header().Get("Content-Type"); got != "application/zip" {
		t.Errorf("one file per part has Content-Type %q", got)
	}
	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename=my_clamp.zip" {
		t.Errorf("one file per part has Content-Disposition %q", got)
	}
	if !sent.SeparateFiles || sent.StemOverride != "my_clamp" || sent.Layout != "print_flat" || sent.OutputDir != "" {
		t.Errorf("the worker was asked for %+v", sent)
	}

	rec, sent = export(`{"format":"3mf","params":{},"parts":["Jaw","Lug"]}`)
	if got := rec.Header().Get("Content-Disposition"); got != "attachment; filename=clamp_assembled.3mf" {
		t.Errorf("a single file has Content-Disposition %q", got)
	}
	if sent.SeparateFiles || sent.StemOverride != "" || sent.Layout != "" || len(sent.Parts) != 2 {
		t.Errorf("the worker was asked for %+v", sent)
	}

	wantLayoutFailure(t, srv, "/export", `{"format":"stl","params":{},"layout":"broken"}`, "export_failed")
	for _, parts := range []string{`[]`, `[""]`, `["Jaw"," "]`} {
		got := serveJSON(t, srv, http.MethodPost, modelPath("lib/clamp", "/export"),
			`{"format":"stl","params":{},"parts":`+parts+`}`, http.StatusBadRequest)
		if got["code"] != "invalid_export_parts" {
			t.Errorf("parts %s answered %v", parts, got)
		}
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
