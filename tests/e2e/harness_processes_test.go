//go:build e2e

package e2e_test

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// ---------- Child processes ----------

type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// childProcess is a program a test started, in a process group of its own: its ID is the group's.
type childProcess struct {
	pid      int
	stdout   syncBuffer
	stderr   syncBuffer
	exited   chan struct{} // closed once it has ended and all its output is read
	exitErr  error         // set before exited closes
	stopOnce sync.Once
}

func startProcess(t *testing.T, cmd *exec.Cmd) *childProcess {
	t.Helper()
	p := &childProcess{exited: make(chan struct{})}
	cmd.Stdout = &p.stdout
	cmd.Stderr = &p.stderr
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start %s: %v", cmd.Path, err)
	}
	p.pid = cmd.Process.Pid
	go func() {
		p.exitErr = cmd.Wait()
		close(p.exited)
	}()
	t.Cleanup(p.stop)
	return p
}

// stop asks the process to end, then kills it and whatever it left running.
func (p *childProcess) stop() {
	p.stopOnce.Do(func() {
		if !p.exitsWithin(0) {
			_ = terminateProcess(p.pid)
			if !p.exitsWithin(5 * time.Second) {
				_ = killGroup(p.pid)
				p.exitsWithin(2 * time.Second)
			}
		}
		if groupAlive(p.pid) {
			_ = killGroup(p.pid)
			time.Sleep(100 * time.Millisecond)
		}
	})
}

func (p *childProcess) exitsWithin(d time.Duration) bool {
	select {
	case <-p.exited:
		return true
	default:
	}
	select {
	case <-p.exited:
		return true
	case <-time.After(d):
		return false
	}
}

func (p *childProcess) output() string {
	return fmt.Sprintf("stdout:\n%s\nstderr:\n%s", p.stdout.String(), p.stderr.String())
}

// processRow is one line of the process table, used to find the worker children a server spawned.
type processRow struct {
	pid  int
	ppid int
	pgid int
	args string
}

// ---------- JSON API client ----------

// apiClient calls the JSON API of a process a test started: the server, or a worker directly.
type apiClient struct {
	*childProcess
	port       int
	baseURL    string
	modelsPath string // where the API has its models
	token      string // sent as a bearer token when set
	client     *http.Client
}

func newAPIClient(p *childProcess, port int, modelsPath, token string) *apiClient {
	return &apiClient{
		childProcess: p,
		port:         port,
		baseURL:      fmt.Sprintf("http://127.0.0.1:%d", port),
		modelsPath:   modelsPath,
		token:        token,
		client:       &http.Client{Timeout: 30 * time.Second},
	}
}

// modelPath is the path of one model's route: its schema, say, or with no suffix the model itself.
func (c *apiClient) modelPath(modelID, suffix string) string {
	return c.modelsPath + "/" + url.PathEscape(modelID) + suffix
}

type request struct {
	method  string
	path    string
	json    any               // the body, sent as JSON
	rawBody []byte            // the body as it is, when json is nil
	headers map[string]string // on top of the usual ones; an empty value removes one
	host    string            // sent instead of the real host
}

// do sends a request. Unlike mustDo, it is safe to call from a goroutine a test starts.
func (c *apiClient) do(r request) (*http.Response, []byte, error) {
	body := r.rawBody
	if r.json != nil {
		var err error
		if body, err = json.Marshal(r.json); err != nil {
			return nil, nil, err
		}
	}
	req, err := http.NewRequest(r.method, c.baseURL+r.path, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	for name, value := range r.headers {
		if value == "" {
			req.Header.Del(name)
		} else {
			req.Header.Set(name, value)
		}
	}
	if r.host != "" {
		req.Host = r.host
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(resp.Body)
	return resp, raw, err
}

func (c *apiClient) mustDo(t *testing.T, r request) (*http.Response, []byte) {
	t.Helper()
	resp, raw, err := c.do(r)
	if err != nil {
		t.Fatalf("%s %s failed: %v\n%s", r.method, r.path, err, c.output())
	}
	return resp, raw
}

// callJSON sends a request whose answer is a JSON object, whatever its status.
func (c *apiClient) callJSON(t *testing.T, r request) (int, map[string]any) {
	t.Helper()
	resp, raw := c.mustDo(t, r)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s %s invalid JSON (%d): %v\nbody: %s", r.method, r.path, resp.StatusCode, err, raw)
	}
	return resp.StatusCode, out
}

func (c *apiClient) getJSON(t *testing.T, path string) (int, map[string]any) {
	t.Helper()
	return c.callJSON(t, request{method: http.MethodGet, path: path})
}

func (c *apiClient) postJSON(t *testing.T, path string, payload any) (int, map[string]any) {
	t.Helper()
	return c.callJSON(t, request{method: http.MethodPost, path: path, json: payload})
}

// mustSucceed is callJSON for a request that has to answer 200 with "ok": true.
func (c *apiClient) mustSucceed(t *testing.T, r request) map[string]any {
	t.Helper()
	code, body := c.callJSON(t, r)
	if code != http.StatusOK || body["ok"] != true {
		t.Fatalf("%s %s = %d, want 200 and ok: %v", r.method, r.path, code, body)
	}
	return body
}

func (c *apiClient) mustGet(t *testing.T, path string) map[string]any {
	t.Helper()
	return c.mustSucceed(t, request{method: http.MethodGet, path: path})
}

func (c *apiClient) mustPost(t *testing.T, path string, payload any) map[string]any {
	t.Helper()
	return c.mustSucceed(t, request{method: http.MethodPost, path: path, json: payload})
}

// mustRender builds a model with these parameter values, or its defaults for nil.
func (c *apiClient) mustRender(t *testing.T, modelID string, params map[string]any) map[string]any {
	t.Helper()
	if params == nil {
		params = map[string]any{}
	}
	return c.mustPost(t, c.modelPath(modelID, "/render"), map[string]any{"params": params})
}

// modelsByID lists every model the API reports, by its ID.
func (c *apiClient) modelsByID(t *testing.T) map[string]map[string]any {
	t.Helper()
	byID := map[string]map[string]any{}
	for _, item := range jsonSlice(t, c.mustGet(t, c.modelsPath)["models"], "models") {
		model := jsonMap(t, item, "model")
		byID[jsonStr(model, "id")] = model
	}
	return byID
}

// oneLibrary is a library list, as the server and the worker take it, of just this folder.
func oneLibrary(id, path string) []map[string]string {
	return []map[string]string{{"id": id, "name": id, "path": path}}
}

// ---------- Direct Python worker harness ----------

type workerOpts struct {
	libraries  []map[string]string
	useMockCAD bool
}

// startMockWorker starts a worker on the mock CAD packages, with libDir as its library "mylib".
func startMockWorker(t *testing.T, libDir string) *apiClient {
	t.Helper()
	return startWorker(t, resolvePython(t), workerOpts{libraries: oneLibrary("mylib", libDir), useMockCAD: true})
}

// workerReady is the line a worker prints once it listens.
var workerReady = regexp.MustCompile(`(?m)^READY (\d+)\r?\n`)

func startWorker(t *testing.T, pythonPath string, opts workerOpts) *apiClient {
	t.Helper()
	args := []string{"-m", "slidercad_worker"}
	if len(opts.libraries) > 0 {
		rawLibs, err := json.Marshal(opts.libraries)
		if err != nil {
			t.Fatalf("marshal worker libraries: %v", err)
		}
		args = append(args, "--libraries-json", string(rawLibs))
	}
	var secret [32]byte
	if _, err := rand.Read(secret[:]); err != nil {
		t.Fatalf("crypto/rand: %v", err)
	}
	token := hex.EncodeToString(secret[:])

	cmd := exec.Command(pythonPath, args...)
	// `python -m` imports the package from the working directory.
	cmd.Dir = suiteRepoRoot
	cmd.Env = append(pythonEnv(opts.useMockCAD), "SLIDERCAD_WORKER_TOKEN="+token, "PYTHONUNBUFFERED=1")
	p := startProcess(t, cmd)

	deadline := time.Now().Add(15 * time.Second)
	for {
		if m := workerReady.FindStringSubmatch(p.stdout.String()); m != nil {
			port, err := strconv.Atoi(m[1])
			if err != nil {
				t.Fatalf("worker announced a port that is not a number: %q", m[0])
			}
			return newAPIClient(p, port, "/models", token)
		}
		if p.exitsWithin(20 * time.Millisecond) {
			t.Fatalf("worker exited before READY (%v)\n%s", p.exitErr, p.output())
		}
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for worker READY\n%s", p.output())
		}
	}
}

// ---------- Go -tags server harness ----------

type serverOpts struct {
	useMockCAD bool
	configJSON string // written as config.json before the server starts
}

type serverHandle struct {
	*apiClient
	root       string // holds everything the server may read or write of the user's
	homeEnv    []string
	configDir  string
	configPath string
	exportsDir string
}

// startMockServer starts a server on the mock CAD packages, with libDir as its library "mylib".
func startMockServer(t *testing.T, libDir string) *serverHandle {
	t.Helper()
	srv := startServer(t, serverOpts{useMockCAD: true})
	srv.configure(t, oneLibrary("mylib", libDir), "")
	return srv
}

func startServer(t *testing.T, opts serverOpts) *serverHandle {
	t.Helper()
	return startServerInRoot(t, t.TempDir(), opts)
}

// restart stops the server and starts another with the same home folders.
func (h *serverHandle) restart(t *testing.T, opts serverOpts) *serverHandle {
	t.Helper()
	h.stop()
	return startServerInRoot(t, h.root, opts)
}

func startServerInRoot(t *testing.T, root string, opts serverOpts) *serverHandle {
	t.Helper()
	bin := buildServerBinaryOnce(t)
	h := &serverHandle{root: root, exportsDir: filepath.Join(root, "exports")}
	dirs := []string{h.exportsDir}
	for _, home := range [][2]string{
		{"HOME", "home"},
		{"XDG_CONFIG_HOME", "xdg_config"},
		{"XDG_DATA_HOME", "xdg_data"},
		{"XDG_CACHE_HOME", "xdg_cache"},
		{"APPDATA", "appdata"},
		{"LOCALAPPDATA", "localappdata"},
	} {
		dir := filepath.Join(root, home[1])
		dirs = append(dirs, dir)
		h.homeEnv = append(h.homeEnv, home[0]+"="+dir)
	}
	// Where the server's os.UserConfigDir points in that environment.
	h.configDir = filepath.Join(root, "xdg_config", "slidercad")
	switch runtime.GOOS {
	case "windows":
		h.configDir = filepath.Join(root, "appdata", "slidercad")
	case "darwin":
		h.configDir = filepath.Join(root, "home", "Library", "Application Support", "slidercad")
	}
	h.configPath = filepath.Join(h.configDir, "config.json")
	if opts.configJSON != "" {
		dirs = append(dirs, h.configDir)
	}
	for _, dir := range dirs {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if opts.configJSON != "" {
		writeFile(t, h.configPath, opts.configJSON)
	}

	env := pythonEnv(opts.useMockCAD)
	if os.Getenv("PYTHONUSERBASE") == "" {
		// Moving HOME would otherwise hide packages installed for the user.
		if hostHome := strings.TrimSpace(os.Getenv("HOME")); hostHome != "" {
			env = append(env, "PYTHONUSERBASE="+filepath.Join(hostHome, ".local"))
		}
	}
	env = append(env, h.homeEnv...)
	env = append(env, "WAILS_SERVER_HOST=127.0.0.1")

	const attempts = 4
	for range attempts {
		port := reserveFreePort(t)
		cmd := exec.Command(bin)
		cmd.Dir = suiteRepoRoot
		cmd.Env = slices.Concat(env, []string{fmt.Sprintf("WAILS_SERVER_PORT=%d", port)})
		h.apiClient = newAPIClient(startProcess(t, cmd), port, "/api/models", "")
		if h.waitUntilServing(t) {
			return h
		}
		// Another process took the port between reserving and using it.
	}
	t.Fatalf("server found its port taken %d times", attempts)
	return nil
}

func reserveFreePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen 127.0.0.1:0: %v", err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}

// waitUntilServing returns once the server answers, or false if its port was already in use.
func (h *serverHandle) waitUntilServing(t *testing.T) bool {
	t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for time.Now().Before(deadline) {
		if h.exitsWithin(0) {
			if strings.Contains(strings.ToLower(h.output()), "address already in use") {
				return false
			}
			t.Fatalf("server exited prematurely (%v)\n%s", h.exitErr, h.output())
		}
		if resp, _, err := h.do(request{method: http.MethodGet, path: "/api/config"}); err == nil && resp.StatusCode == http.StatusOK {
			return true
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for server at %s\n%s", h.baseURL, h.output())
	return false
}

// configure saves the libraries and interpreter, the one resolvePython finds when it is empty.
func (h *serverHandle) configure(t *testing.T, libraries any, pythonPath string) {
	t.Helper()
	if pythonPath == "" {
		pythonPath = resolvePython(t)
	}
	code, resp := h.postJSON(t, "/api/config", map[string]any{
		"libraries":   libraries,
		"python_path": pythonPath,
		"export_dir":  h.exportsDir,
	})
	if code != http.StatusOK {
		t.Fatalf("POST /api/config returned %d: %v", code, resp)
	}
}

// config returns the settings GET /api/config reports.
func (h *serverHandle) config(t *testing.T) map[string]any {
	t.Helper()
	code, resp := h.getJSON(t, "/api/config")
	if code != http.StatusOK {
		t.Fatalf("GET /api/config = %d: %v", code, resp)
	}
	return jsonMap(t, resp["config"], "config")
}

// mustExport downloads a model's export, at its defaults unless the options give params.
func (h *serverHandle) mustExport(t *testing.T, modelID string, options map[string]any) (http.Header, []byte) {
	t.Helper()
	if options["params"] == nil {
		options["params"] = map[string]any{}
	}
	resp, raw := h.mustDo(t, request{method: http.MethodPost, path: h.modelPath(modelID, "/export"), json: options})
	if resp.StatusCode != http.StatusOK || len(raw) == 0 {
		t.Fatalf("export %s %v = %d with %d bytes: %s", modelID, options, resp.StatusCode, len(raw), raw)
	}
	return resp.Header, raw
}

// endlessBuildID is what startEndlessRender calls its build.
const endlessBuildID = "endless"

// startEndlessRender builds the infinite_loop fixture, which only ends when it is cancelled or its
// worker dies. The function it returns fails the test unless the request then comes back.
func (h *serverHandle) startEndlessRender(t *testing.T) (requireReturned func()) {
	t.Helper()
	returned := make(chan struct{})
	go func() {
		defer close(returned)
		_, _, _ = h.do(request{
			method: http.MethodPost,
			path:   h.modelPath("mylib/infinite_loop", "/render"),
			json:   map[string]any{"params": map[string]any{"loop": true}, "build_id": endlessBuildID},
		})
	}()
	return func() {
		t.Helper()
		select {
		case <-returned:
		case <-time.After(5 * time.Second):
			t.Fatalf("the infinite_loop render was still waiting after 5s")
		}
	}
}

// findWorkerPIDs returns the Python processes the server runs, which there must be.
func (h *serverHandle) findWorkerPIDs(t *testing.T) []int {
	t.Helper()
	if !supportsProcessGroups {
		t.Skip("process-table enumeration is POSIX-only; worker reaping is asserted on Linux and macOS")
	}
	rows, err := listProcesses()
	if err != nil {
		t.Fatalf("list processes: %v", err)
	}
	var pids []int
	for _, row := range rows {
		if (row.ppid == h.pid || row.pgid == h.pid) && strings.Contains(row.args, "python") {
			pids = append(pids, row.pid)
		}
	}
	if len(pids) == 0 {
		t.Fatalf("expected the server to run a Python worker")
	}
	return pids
}

// ---------- SSE client ----------

type sseEvent struct {
	ID    string
	Event string
	Data  string
}

type sseClient struct {
	events chan sseEvent
	errs   chan error
	server *serverHandle
}

// connectSSE subscribes to the server's events, and returns once it is connected.
func (h *serverHandle) connectSSE(t *testing.T) *sseClient {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.baseURL+"/events", nil)
	if err != nil {
		t.Fatalf("new SSE request: %v", err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("connect SSE: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		_ = resp.Body.Close()
		t.Fatalf("SSE status = %d, want 200", resp.StatusCode)
	}

	sc := &sseClient{events: make(chan sseEvent, 128), errs: make(chan error, 1), server: h}
	go func() {
		defer resp.Body.Close()
		sc.errs <- sc.read(ctx, bufio.NewReader(resp.Body))
	}()
	sc.waitFor(t, 5*time.Second, "connected")
	return sc
}

// read passes on each event until the stream ends. The server writes one data line per event, and
// keep-alive comments between them, which are ignored.
func (sc *sseClient) read(ctx context.Context, stream *bufio.Reader) error {
	var event sseEvent
	for {
		line, err := stream.ReadString('\n')
		if err != nil {
			return err
		}
		name, value, _ := strings.Cut(strings.TrimRight(line, "\r\n"), ":")
		value = strings.TrimSpace(value)
		switch name {
		case "id":
			event.ID = value
		case "event":
			event.Event = value
		case "data":
			event.Data = value
		}
		if strings.TrimSpace(line) == "" && event != (sseEvent{}) {
			select {
			case sc.events <- event:
			case <-ctx.Done():
				return ctx.Err()
			}
			event = sseEvent{}
		}
	}
}

// waitFor returns the next event of this name. On failure it reports the events it skipped and the
// server's output, so a missed event in CI can be diagnosed from the log.
func (sc *sseClient) waitFor(t *testing.T, timeout time.Duration, name string) sseEvent {
	t.Helper()
	deadline := time.After(timeout)
	var skipped []sseEvent
	for {
		select {
		case event := <-sc.events:
			if event.Event == name {
				return event
			}
			skipped = append(skipped, event)
		case err := <-sc.errs:
			t.Fatalf("SSE stream ended while waiting for %s: %v\nskipped events: %+v\n%s", name, err, skipped, sc.server.output())
		case <-deadline:
			t.Fatalf("no %s event within %v\nskipped events: %+v\n%s", name, timeout, skipped, sc.server.output())
		}
	}
}

// expectNone fails if an event of this name arrives in the given time.
func (sc *sseClient) expectNone(t *testing.T, duration time.Duration, name string) {
	t.Helper()
	deadline := time.After(duration)
	for {
		select {
		case event := <-sc.events:
			if event.Event == name {
				t.Fatalf("unexpected %s event: %+v", name, event)
			}
		case <-deadline:
			return
		}
	}
}
