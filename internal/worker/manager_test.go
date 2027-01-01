package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/testutil"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

// supervisedStub writes very long lines, hangs on a render of lib/loop, and echoes export options.
const supervisedStub = `
from urllib.parse import unquote

# Emit >128 KiB single lines before READY to prove unbounded pipe readers never deadlock.
for stream in (sys.stderr, sys.stdout):
    stream.write("E" * (256 * 1024) + "\n")
    stream.flush()

class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized():
            return
        if self.path == "/health":
            return self.send_json({"ok": True, "python": sys.executable, "libraries": []})
        self.send_json({"ok": False, "error": "not found"}, 404)

    def do_POST(self):
        if not self.authorized():
            return
        body = self.read_json()
        _, _, escaped_id, action = self.path.split("/")
        model_id = unquote(escaped_id)
        if action == "render":
            return self.render(model_id, body["params"])
        if action == "export":
            return self.send_json({"model_id": model_id, **body})
        self.send_json({"ok": False, "error": "not found"}, 404)

    def render(self, model_id, params):
        if model_id == "lib/loop":
            with open(params["marker_file"], "w", encoding="utf-8") as fh:
                fh.write("started")
            while True:
                time.sleep(0.1)
        if model_id == "lib/big_logs":
            for stream in (sys.stderr, sys.stdout):
                stream.write("S" * (256 * 1024) + "\n")
                stream.flush()
        self.send_json({"ok": True, "model_id": model_id, "shapes": []})
`

// startStub starts a manager on a stub worker (see workertest.HandlerFS), and stops it with the test.
func startStub(t *testing.T, script string, libraries ...LibrarySpec) (mgr *Manager, python string) {
	t.Helper()
	python = testutil.FindPython(t)
	mgr = NewManager(workertest.HandlerFS(script))
	t.Cleanup(mgr.Stop)
	if err := mgr.EnsureStarted(python, libraries); err != nil {
		t.Fatalf("EnsureStarted: %v", err)
	}
	return mgr, python
}

// waitForFile waits until a stub worker has written path.
func waitForFile(t *testing.T, path string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		if _, err := os.Stat(path); err == nil {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for the stub worker to write %s", path)
		}
		time.Sleep(15 * time.Millisecond)
	}
}

// expectRender renders modelID on a supervisedStub worker.
func expectRender(ctx context.Context, t *testing.T, mgr *Manager, modelID string) {
	t.Helper()
	status, raw, err := mgr.RenderRaw(ctx, modelID, nil, RenderOptions{IncludePreview: true})
	if err != nil {
		t.Fatalf("render of %s: %v", modelID, err)
	}
	var resp struct {
		OK      bool   `json:"ok"`
		ModelID string `json:"model_id"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil || status != http.StatusOK || !resp.OK || resp.ModelID != modelID {
		t.Fatalf("render of %s: HTTP %d %s", modelID, status, raw)
	}
}

func TestWorkerTokenAuthAgainstRealWorker(t *testing.T) {
	py := testutil.FindPython(t)
	// The repository root holds slidercad_worker/, as the embedded filesystem does, and the
	// worker imports the bundled SDK, which main.go always supplies.
	mgr := NewManager(os.DirFS(filepath.Join("..", "..")))
	mgr.SetSDKAssets(os.DirFS(filepath.Join("..", "..", "python")))
	defer mgr.Stop()

	if err := mgr.EnsureStarted(py, nil); err != nil {
		t.Fatalf("start real worker: %v", err)
	}

	// Authenticated Go client request succeeds
	answer, err := health(mgr)
	if err != nil {
		t.Fatalf("Health with valid token failed: %v", err)
	}
	if !answer.OK {
		t.Fatalf("expected Health OK=true, got %+v", answer)
	}

	proc, err := mgr.runningProcess()
	if err != nil {
		t.Fatalf("runningProcess: %v", err)
	}
	baseURL, token := proc.baseURL, proc.token
	if len(token) != 64 {
		t.Fatalf("expected 64-char hex token, got len=%d", len(token))
	}

	httpClient := &http.Client{Timeout: 5 * time.Second}

	// Missing Authorization header must be rejected with 401
	respNoAuth, err := httpClient.Get(baseURL + "/models")
	if err != nil {
		t.Fatalf("GET /models without token: %v", err)
	}
	_ = respNoAuth.Body.Close()
	if respNoAuth.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without Authorization header, got %d", respNoAuth.StatusCode)
	}

	// Wrong Bearer token must be rejected with 401
	reqWrong, _ := http.NewRequest(http.MethodGet, baseURL+"/models", nil)
	reqWrong.Header.Set("Authorization", "Bearer deadbeef")
	respWrong, err := httpClient.Do(reqWrong)
	if err != nil {
		t.Fatalf("GET /models wrong token: %v", err)
	}
	_ = respWrong.Body.Close()
	if respWrong.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 with wrong token, got %d", respWrong.StatusCode)
	}

	// Valid Bearer token succeeds with 200
	reqValid, _ := http.NewRequest(http.MethodGet, baseURL+"/models", nil)
	reqValid.Header.Set("Authorization", "Bearer "+token)
	respValid, err := httpClient.Do(reqValid)
	if err != nil {
		t.Fatalf("GET /models valid token: %v", err)
	}
	_ = respValid.Body.Close()
	if respValid.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 with valid token, got %d", respValid.StatusCode)
	}
}

func TestWorkerCrashDetectionAndAutoRecovery(t *testing.T) {
	mgr, py := startStub(t, supervisedStub)
	unexpectedCh := make(chan string, 1)
	mgr.SetOnUnexpectedExit(func(errMsg string) {
		select {
		case unexpectedCh <- errMsg:
		default:
		}
	})

	running, lastErr := mgr.Status()
	if !running || lastErr != "" {
		t.Fatalf("expected running=(true, ''), got (%v, %q)", running, lastErr)
	}

	// Grab underlying process and kill it mid-session
	proc, err := mgr.runningProcess()
	if err != nil {
		t.Fatal(err)
	}
	if err := proc.cmd.Process.Kill(); err != nil {
		t.Fatalf("kill worker: %v", err)
	}

	select {
	case msg := <-unexpectedCh:
		if msg == "" {
			t.Fatalf("expected non-empty crash message")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for crash monitor to detect worker exit")
	}

	running, lastErr = mgr.Status()
	if running || lastErr == "" {
		t.Fatalf("expected running=(false, non-empty) after crash, got (%v, %q)", running, lastErr)
	}

	// Subsequent EnsureStarted auto-recovers cleanly
	if err := mgr.EnsureStarted(py, nil); err != nil {
		t.Fatalf("EnsureStarted recovery failed: %v", err)
	}
	running, lastErr = mgr.Status()
	if !running || lastErr != "" {
		t.Fatalf("expected running=(true, '') after recovery, got (%v, %q)", running, lastErr)
	}
	if _, err := health(mgr); err != nil {
		t.Fatalf("Health after recovery failed: %v", err)
	}
}

func TestWorkerLargeOutputLinesDoNotDeadlock(t *testing.T) {
	// The stub writes 256 KiB single lines to stdout and stderr before READY, and again in this render.
	mgr, _ := startStub(t, supervisedStub)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	expectRender(ctx, t, mgr, "lib/big_logs")
}

func TestWorkerCancelAndRestartKillsInfiniteLoop(t *testing.T) {
	mgr, _ := startStub(t, supervisedStub)

	markerFile := filepath.Join(t.TempDir(), "loop_started.txt")
	renderErrCh := make(chan error, 1)
	go func() {
		_, _, err := mgr.RenderRaw(context.Background(), "lib/loop", map[string]any{
			"marker_file": markerFile,
		}, RenderOptions{IncludePreview: true})
		renderErrCh <- err
	}()

	waitForFile(t, markerFile)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	if err := mgr.CancelAndRestart(ctx); err != nil {
		t.Fatalf("CancelAndRestart failed: %v", err)
	}

	select {
	case err := <-renderErrCh:
		if err == nil {
			t.Fatalf("expected aborted render to return an error after worker kill")
		}
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for cancelled RenderRaw goroutine to unblock")
	}

	// Subsequent render succeeds cleanly on the respawned worker
	expectRender(ctx, t, mgr, "lib/fast")
}

func TestWorkerStopRemovesTempScriptDir(t *testing.T) {
	mgr, _ := startStub(t, supervisedStub)

	mgr.lifecycleMu.Lock()
	scriptDir := mgr.extractDir
	mgr.lifecycleMu.Unlock()

	if scriptDir == "" {
		t.Fatalf("expected non-empty scriptDir while running")
	}
	if _, err := os.Stat(scriptDir); err != nil {
		t.Fatalf("expected scriptDir %q to exist: %v", scriptDir, err)
	}

	mgr.Stop()

	if _, err := os.Stat(scriptDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected scriptDir %q to be deleted on Stop(), got err=%v", scriptDir, err)
	}
}

func TestWorkerExportForwardsItsOptions(t *testing.T) {
	mgr, _ := startStub(t, supervisedStub)

	lin := 0.0025
	ang := 0.15
	raw, _, err := mgr.ExportBytes(context.Background(), "code-cad/sub/part", map[string]any{"x": 1}, ExportOptions{
		Format:            "stl",
		Quality:           "custom",
		LinearDeflection:  &lin,
		AngularDeflection: &ang,
	})
	if err != nil {
		t.Fatalf("ExportBytes: %v", err)
	}
	var echoed struct {
		ModelID           string   `json:"model_id"`
		Format            string   `json:"format"`
		Quality           string   `json:"quality"`
		LinearDeflection  *float64 `json:"linear_deflection"`
		AngularDeflection *float64 `json:"angular_deflection"`
	}
	if err := json.Unmarshal(raw, &echoed); err != nil {
		t.Fatalf("unmarshal echoed export: %v", err)
	}
	if echoed.ModelID != "code-cad/sub/part" || echoed.Quality != "custom" ||
		echoed.LinearDeflection == nil || *echoed.LinearDeflection != lin ||
		echoed.AngularDeflection == nil || *echoed.AngularDeflection != ang {
		t.Fatalf("unexpected export options forwarded: %+v", echoed)
	}
}

func TestWorkerConcurrentConfigureOrRestartAndCancelAndRestart(t *testing.T) {
	stateDir := t.TempDir()
	hangFlag := filepath.Join(stateDir, "hang_once")
	enteredFlag := filepath.Join(stateDir, "entered_configure")
	testutil.WriteFile(t, hangFlag, "1")
	initialLibs := []LibrarySpec{{ID: "init", Name: "Init", Path: filepath.Join(stateDir, "init")}}
	targetLibs := []LibrarySpec{{ID: "updated", Name: "Updated", Path: filepath.Join(stateDir, "updated")}}

	// A stub that hangs in its first /configure. A quoted Go string is a Python one too.
	mgr, py := startStub(t, fmt.Sprintf(`
HANG_FLAG, ENTERED_FLAG = %q, %q
LIBS = json.loads(sys.argv[sys.argv.index("--libraries-json") + 1])

class Handler(StubHandler):
    def do_GET(self):
        if self.authorized():
            self.send_json({"ok": True, "python": sys.executable, "libraries": LIBS})

    def do_POST(self):
        global LIBS
        if not self.authorized():
            return
        body = self.read_json()
        if os.path.exists(HANG_FLAG):
            os.remove(HANG_FLAG)
            with open(ENTERED_FLAG, "w", encoding="utf-8") as fh:
                fh.write("1")
            time.sleep(10.0)
        LIBS = body["libraries"]
        self.send_json({"ok": True, "models": [], "library_errors": {}})
`, hangFlag, enteredFlag), initialLibs...)

	cfgErrCh := make(chan error, 1)
	go func() {
		cfgErrCh <- mgr.ConfigureOrRestart(context.Background(), py, targetLibs)
	}()

	waitForFile(t, enteredFlag)

	// CancelAndRestart must NOT deadlock on the wedged /configure, and must not leave stale libraries
	cancelCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := mgr.CancelAndRestart(cancelCtx); err != nil {
		t.Fatalf("CancelAndRestart failed: %v", err)
	}

	select {
	case err := <-cfgErrCh:
		if err != nil {
			t.Fatalf("ConfigureOrRestart failed: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("timed out waiting for ConfigureOrRestart to complete")
	}

	answer, err := health(mgr)
	if err != nil {
		t.Fatalf("Health: %v", err)
	}
	if len(answer.Libraries) != 1 || answer.Libraries[0].ID != "updated" {
		t.Fatalf("expected worker libraries to be updated=%v, got %+v", targetLibs, answer.Libraries)
	}

	mgr.stateMu.RLock()
	mgrLibs := slices.Clone(mgr.libraries)
	mgr.stateMu.RUnlock()
	if len(mgrLibs) != 1 || mgrLibs[0].ID != "updated" {
		t.Fatalf("expected manager libraries to be updated=%v, got %+v", targetLibs, mgrLibs)
	}
}

func TestConfigureOrRestartSparesBusyWorker(t *testing.T) {
	// A stub whose POSTs never answer, standing in for a worker busy with a long build.
	mgr, py := startStub(t, `
class Handler(StubHandler):
    def do_POST(self):
        time.sleep(30)
`)
	before, err := mgr.runningProcess()
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	if err := mgr.ConfigureOrRestart(ctx, py, nil); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("expected deadline error, got %v", err)
	}
	if after, err := mgr.runningProcess(); err != nil || after != before {
		t.Fatalf("worker was restarted (%v)", err)
	}
}

// A request cut off by the worker dying returns only once the manager knows the worker is gone,
// so the server starts a new one for the next request instead of sending it to a dead port.
func TestRequestCutOffByWorkerDeathReturnsOnceTheExitIsKnown(t *testing.T) {
	// A stub that dies part-way through answering a render, as a crash in a build would.
	mgr, _ := startStub(t, `
class Handler(StubHandler):
    def do_POST(self):
        os._exit(1)
`)

	if _, _, err := mgr.RenderRaw(context.Background(), "lib/box", nil, RenderOptions{}); err == nil {
		t.Fatal("render succeeded although the worker died answering it")
	}
	if running, _ := mgr.Status(); running {
		t.Fatal("the render returned while the manager still took the dead worker for running")
	}
}

type healthAnswer struct {
	OK        bool          `json:"ok"`
	Libraries []LibrarySpec `json:"libraries"`
}

// health asks the worker how it is, which shows that it answers and which libraries it has.
func health(mgr *Manager) (*healthAnswer, error) {
	return fetch[healthAnswer](context.Background(), mgr, http.MethodGet, "/health", nil)
}
