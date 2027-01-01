package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

// schemaStubWorker serves one model, lib/box. Its schema holds the stub's current defaults
// (the file named by STUB_DEFAULTS) and, while the file STUB_BLOCK exists, waits, as the
// real worker does behind a running build. Presets calls take no lock, as in the real one.
const schemaStubWorker = `
MODEL_DIR = os.environ["STUB_MODEL_DIR"]
DEFAULTS = os.environ["STUB_DEFAULTS"]
BLOCK = os.environ["STUB_BLOCK"]

class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized(): return
        if self.path == "/health": return self.send_json({"ok": True})
        if self.path == "/models": return self.send_json({"ok": True, "models": []})
        if self.path == "/models/lib%2Fbox/schema":
            while os.path.exists(BLOCK):
                time.sleep(0.02)
            defaults = json.load(open(DEFAULTS))
            fields = [{"name": k, "path": k, "label": k, "type": "float", "default": v, "description": ""} for k, v in defaults.items()]
            return self.send_json({"ok": True, "model": {"id": "lib/box", "dir": MODEL_DIR}, "description": "", "fields": fields, "defaults": defaults})
        self.send_json({"ok": False}, 404)
    def do_POST(self):
        if not self.authorized(): return
        body = self.read_json()
        if self.path in ("/configure", "/reload"): return self.send_json({"ok": True, "models": []})
        if self.path == "/presets/prepare-save":
            return self.send_json({"ok": True, "params": body.get("params", {}), "baseline": body.get("defaults", {}), "component_presets": {}})
        if self.path == "/presets/resolve":
            return self.send_json({"ok": True, "presets": {}, "components": {}})
        self.send_json({"ok": False}, 404)
`

type schemaStub struct {
	srv      *Server
	defaults string
	block    string
	modelDir string
}

func newSchemaStub(t *testing.T) *schemaStub {
	t.Helper()
	py := findTestPython(t)
	setIsolatedTestEnv(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	ctl := t.TempDir()
	st := &schemaStub{
		defaults: filepath.Join(ctl, "defaults.json"),
		block:    filepath.Join(ctl, "block"),
		modelDir: t.TempDir(),
	}
	st.setDefaults(t, `{"width":10}`)
	t.Setenv("STUB_MODEL_DIR", st.modelDir)
	t.Setenv("STUB_DEFAULTS", st.defaults)
	t.Setenv("STUB_BLOCK", st.block)

	mgr := worker.NewManager(workertest.HandlerFS(schemaStubWorker))
	st.srv = New(cfgStore, mgr, nil)
	t.Cleanup(func() { st.srv.Shutdown() })
	if _, err := cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: t.TempDir()}}
		c.PythonPath = py
	}); err != nil {
		t.Fatal(err)
	}
	return st
}

func (st *schemaStub) setDefaults(t *testing.T, js string) {
	t.Helper()
	writeTestFile(t, st.defaults, js)
}

func (st *schemaStub) setBlocked(t *testing.T, blocked bool) {
	t.Helper()
	if blocked {
		writeTestFile(t, st.block, "")
	} else if err := os.Remove(st.block); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func (st *schemaStub) do(method, path, body string) *httptest.ResponseRecorder {
	return serve(st.srv, method, path, body)
}

// savePreset saves a preset and returns the response, failing if it takes longer than a build would.
func (st *schemaStub) savePreset(t *testing.T, label string) *httptest.ResponseRecorder {
	t.Helper()
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		done <- st.do(http.MethodPost, modelPath("lib/box", "/presets"), `{"label":"`+label+`","params":{"width":12}}`)
	}()
	select {
	case rec := <-done:
		return rec
	case <-time.After(5 * time.Second):
		t.Fatal("preset save waited on the worker's schema")
		return nil
	}
}

func TestPresetSaveDoesNotWaitForBlockedSchema(t *testing.T) {
	st := newSchemaStub(t)

	// Opening the model fetches the schema fresh and fills the cache.
	if rec := st.do(http.MethodGet, modelPath("lib/box"), ""); rec.Code != http.StatusOK {
		t.Fatalf("open model: %d %s", rec.Code, rec.Body.String())
	}

	st.setBlocked(t, true)
	t.Cleanup(func() { st.setBlocked(t, false) })

	rec := st.savePreset(t, "Wide")
	if rec.Code != http.StatusOK {
		t.Fatalf("save preset while schema blocked: %d %s", rec.Code, rec.Body.String())
	}
	if rec := st.do(http.MethodGet, modelPath("lib/box", "/presets"), ""); rec.Code != http.StatusOK {
		t.Fatalf("list presets while schema blocked: %d %s", rec.Code, rec.Body.String())
	}
}

func TestPresetRoutesSeeNewSchemaAfterPyChange(t *testing.T) {
	st := newSchemaStub(t)
	if rec := st.do(http.MethodGet, modelPath("lib/box"), ""); rec.Code != http.StatusOK {
		t.Fatalf("open model: %d %s", rec.Code, rec.Body.String())
	}

	// The model gains a field on disk; the watcher reports it.
	st.setDefaults(t, `{"width":10,"depth":4}`)
	st.srv.handleSourceFileChanged(filepath.Join(st.modelDir, "box.py"))

	rec := st.do(http.MethodGet, modelPath("lib/box", "/presets"), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list presets: %d %s", rec.Code, rec.Body.String())
	}
	cached, err := st.srv.worker.CachedSchema(context.Background(), "lib/box")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := cached.Defaults["depth"]; !ok {
		var got map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		t.Fatalf("schema after .py change lacks the new field: %+v", cached.Defaults)
	}
}
