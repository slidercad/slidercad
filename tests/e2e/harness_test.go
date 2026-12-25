//go:build e2e

package e2e_test

import (
	"archive/zip"
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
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

var (
	suiteRepoRoot string
	suiteBinDir   string

	frontendBuildOnce sync.Once
	frontendBuildErr  error

	serverBuildOnce sync.Once
	serverBinPath   string
	serverBuildErr  error
)

func TestMain(m *testing.M) {
	wd, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: getwd failed: %v\n", err)
		os.Exit(1)
	}
	suiteRepoRoot = filepath.Clean(filepath.Join(wd, "..", ".."))
	if _, err := os.Stat(filepath.Join(suiteRepoRoot, "go.mod")); err != nil {
		fmt.Fprintf(os.Stderr, "e2e: could not locate repo root from %s: %v\n", wd, err)
		os.Exit(1)
	}

	tmpDir, err := os.MkdirTemp("", "slidercad-e2e-bin-*")
	if err != nil {
		fmt.Fprintf(os.Stderr, "e2e: mkdtemp failed: %v\n", err)
		os.Exit(1)
	}
	suiteBinDir = tmpDir

	code := m.Run()
	_ = os.RemoveAll(tmpDir)
	os.Exit(code)
}

// ensureFrontendDist builds frontend/dist when there is none, for the server to embed, once for
// all the tests running side by side. CI downloads the frontend job's build instead.
func ensureFrontendDist(t *testing.T) {
	t.Helper()
	frontendBuildOnce.Do(func() {
		if _, err := os.Stat(repoPath("frontend", "dist", "index.html")); err == nil {
			return
		}
		cmd := exec.Command("npm", "--prefix", repoPath("frontend"), "run", "build")
		if out, err := cmd.CombinedOutput(); err != nil {
			frontendBuildErr = fmt.Errorf("failed to build frontend/dist prerequisite: %w\n%s", err, out)
		}
	})
	if frontendBuildErr != nil {
		t.Fatalf("%v", frontendBuildErr)
	}
}

func buildServerBinaryOnce(t *testing.T) string {
	t.Helper()
	ensureFrontendDist(t)
	serverBuildOnce.Do(func() {
		outPath := filepath.Join(suiteBinDir, exeName("slidercad-server"))
		cmd := exec.Command("go", "build", "-tags", "server", "-o", outPath, ".")
		cmd.Dir = suiteRepoRoot
		// Without cgo the server links no GTK or WebKit, so the suite needs none installed. The
		// release ships no server binary, and the Go job builds both binaries as they ship.
		cmd.Env = append(os.Environ(), "CGO_ENABLED=0")
		out, err := cmd.CombinedOutput()
		if err != nil {
			serverBuildErr = fmt.Errorf("go build -tags server failed: %w\n%s", err, string(out))
			return
		}
		serverBinPath = outPath
	})
	if serverBuildErr != nil {
		t.Fatalf("%v", serverBuildErr)
	}
	return serverBinPath
}

// ---------- Python, CAD and the reference library ----------

func resolvePython(t *testing.T) string {
	t.Helper()
	if envPy := strings.TrimSpace(os.Getenv("E2E_PYTHON_PATH")); envPy != "" {
		if !usablePython(envPy) {
			t.Fatalf("E2E_PYTHON_PATH=%q is not a working Python 3.11+ interpreter", envPy)
		}
		return envPy
	}
	home, _ := os.UserHomeDir()
	for _, path := range []string{
		repoPath(".venv", "bin", "python"),
		repoPath(".venv", "Scripts", "python.exe"),
		filepath.Join(home, ".local", "share", "slidercad", "venv", "bin", "python"),
		filepath.Join(home, "Library", "Caches", "slidercad", "venv", "bin", "python"),
		filepath.Join(home, "AppData", "Local", "slidercad", "venv", "Scripts", "python.exe"),
	} {
		if usablePython(path) {
			return path
		}
	}
	for _, name := range []string{"python3.14", "python3.13", "python3.12", "python3.11", "python3", "python"} {
		// A name on PATH is not an interpreter: on Windows "python3" is commonly the Microsoft
		// Store alias stub, which resolves, prints an advert and exits non-zero.
		if path, err := exec.LookPath(name); err == nil && usablePython(path) {
			return path
		}
	}
	t.Fatalf("no working Python 3.11+ interpreter found on host; set E2E_PYTHON_PATH")
	return ""
}

// usablePython reports whether path is an interpreter that runs and is at least 3.11.
func usablePython(path string) bool {
	return exec.Command(path, "-c", "import sys; sys.exit(sys.version_info < (3, 11))").Run() == nil
}

// pythonEnv is the host's environment for a process that runs Python. With mockCAD, the mock CAD
// packages come before anything installed; without it, the host's PYTHONPATH is left out as well.
func pythonEnv(mockCAD bool) []string {
	var env []string
	var hostPath string
	for _, kv := range os.Environ() {
		if value, ok := strings.CutPrefix(kv, "PYTHONPATH="); ok {
			hostPath = value
			continue
		}
		env = append(env, kv)
	}
	if mockCAD {
		path := fixturePath("mock_cad")
		if hostPath != "" {
			path += string(os.PathListSeparator) + hostPath
		}
		env = append(env, "PYTHONPATH="+path)
	}
	return env
}

// realCAD remembers, by interpreter path, whether it can import the real CAD packages.
var realCAD sync.Map

func hasRealCAD(pythonPath string) bool {
	if known, ok := realCAD.Load(pythonPath); ok {
		return known.(bool)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, pythonPath, "-c", "import build123d, ocp_tessellate")
	cmd.Env = pythonEnv(false)
	ok := cmd.Run() == nil
	realCAD.Store(pythonPath, ok)
	return ok
}

func requireRealCAD(t *testing.T) string {
	t.Helper()
	py := resolvePython(t)
	if !hasRealCAD(py) {
		if os.Getenv("E2E_REQUIRE_CAD") == "1" {
			t.Fatalf("E2E_REQUIRE_CAD=1 set, but build123d/ocp_tessellate unavailable in %s", py)
		}
		t.Skipf("real build123d/ocp_tessellate unavailable in %s; set E2E_PYTHON_PATH and E2E_REQUIRE_CAD=1", py)
	}
	return py
}

// referenceLibraryDir resolves a checkout of the curated slidercad/models library, used wherever a
// test needs a realistic multi-model library rather than the small demo library. Honours
// E2E_LIBRARY_DIR, then a sibling checkout beside this repo.
//
// Skips when no checkout is present, and fails under E2E_REQUIRE_LIBRARY=1 so a release gate cannot
// pass vacuously. Tests using it must assert properties of whatever they find, never a fixed roster
// of model names: the library grows over time, and pinning a roster is what made the tests this
// replaced pass on exactly one machine.
func referenceLibraryDir(t *testing.T) string {
	t.Helper()
	candidates := []string{}
	if env := strings.TrimSpace(os.Getenv("E2E_LIBRARY_DIR")); env != "" {
		candidates = append(candidates, env)
	}
	candidates = append(candidates, repoPath("..", "slidercad-models"))
	for _, c := range candidates {
		// Recognised by its library.json id, not by any folder inside it: no folder name carries
		// meaning, and the library dropped its models/ wrapper.
		if raw, err := os.ReadFile(filepath.Join(c, "library.json")); err == nil && strings.Contains(string(raw), `"slidercad_models"`) {
			abs, err := filepath.Abs(c)
			if err != nil {
				t.Fatalf("resolve reference library %q: %v", c, err)
			}
			return abs
		}
	}
	if os.Getenv("E2E_REQUIRE_LIBRARY") == "1" {
		t.Fatalf("E2E_REQUIRE_LIBRARY=1 set, but no slidercad-models checkout found (tried %v)", candidates)
	}
	t.Skipf("no slidercad-models checkout found (tried %v); set E2E_LIBRARY_DIR", candidates)
	return ""
}

// ---------- Files ----------

func repoPath(parts ...string) string {
	return filepath.Join(append([]string{suiteRepoRoot}, parts...)...)
}

func fixturePath(parts ...string) string {
	return repoPath(append([]string{"tests", "e2e", "fixtures"}, parts...)...)
}

// exeName appends the platform's executable suffix, so a freshly built binary can be run.
func exeName(base string) string {
	if runtime.GOOS == "windows" {
		return base + ".exe"
	}
	return base
}

// fixture, as a file's content in setupTempModelLib, copies the one at the same path under
// fixtures/models.
const fixture = ""

// setupTempModelLib writes a model library of these files, by path, and returns its folder.
func setupTempModelLib(t *testing.T, files map[string]string) string {
	t.Helper()
	libDir := filepath.Join(t.TempDir(), "mylib")
	for rel, content := range files {
		if content == fixture {
			raw, err := os.ReadFile(fixturePath("models", rel))
			if err != nil {
				t.Fatalf("read fixture %s: %v", rel, err)
			}
			content = string(raw)
		}
		path := filepath.Join(libDir, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("mkdir for %s: %v", path, err)
		}
		writeFile(t, path, content)
	}
	return libDir
}

// copyLibrary copies a model library without what its owner's tools leave in it.
func copyLibrary(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			switch d.Name() {
			case ".git", ".venv", "venv", "__pycache__", "exports":
				return filepath.SkipDir
			}
			return os.MkdirAll(target, 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(target, data, 0o644)
	})
	if err != nil {
		t.Fatalf("copyLibrary(%s -> %s): %v", src, dst, err)
	}
}

// mkdir creates an empty folder of this name in a temporary one.
func mkdir(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func readFile(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func appendToFile(t *testing.T, path, text string) {
	t.Helper()
	writeFile(t, path, string(readFile(t, path))+text)
}

func readJSONFile(t *testing.T, path string) map[string]any {
	t.Helper()
	raw := readFile(t, path)
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("%s is not a JSON object: %v\n%s", path, err, raw)
	}
	return out
}

func sha256HexFile(t *testing.T, path string) string {
	t.Helper()
	sum := sha256.Sum256(readFile(t, path))
	return hex.EncodeToString(sum[:])
}

// ---------- JSON values ----------

func jsonMap(t *testing.T, v any, name string) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("expected %s to be JSON object, got %T (%v)", name, v, v)
	}
	return m
}

func jsonSlice(t *testing.T, v any, name string) []any {
	t.Helper()
	s, ok := v.([]any)
	if !ok {
		t.Fatalf("expected %s to be JSON array, got %T (%v)", name, v, v)
	}
	return s
}

func jsonStr(m map[string]any, key string) string {
	s, _ := m[key].(string)
	return s
}

// ---------- Schemas, geometry and exported files ----------

// findField returns the schema field or group with this path or name, at any depth.
func findField(fields []any, id string) map[string]any {
	for _, f := range fields {
		field, ok := f.(map[string]any)
		if !ok {
			continue
		}
		if jsonStr(field, "path") == id || jsonStr(field, "name") == id {
			return field
		}
		if children, ok := field["children"].([]any); ok {
			if hit := findField(children, id); hit != nil {
				return hit
			}
		}
	}
	return nil
}

// renderParts returns the parts a render drew, of which there must be some.
func renderParts(t *testing.T, render map[string]any) []any {
	t.Helper()
	parts := jsonSlice(t, jsonMap(t, render["shapes"], "shapes")["parts"], "shapes.parts")
	if len(parts) == 0 {
		t.Fatalf("expected at least 1 part in shapes.parts")
	}
	return parts
}

func countEdgesInRender(t *testing.T, render map[string]any) int {
	t.Helper()
	total := 0
	for _, p := range renderParts(t, render) {
		shape := jsonMap(t, jsonMap(t, p, "part")["shape"], "part.shape")
		switch segments := shape["segments_per_edge"].(type) {
		case map[string]any: // base64 of one uint32 per edge
			raw, err := base64.StdEncoding.DecodeString(jsonStr(segments, "buffer"))
			if err != nil {
				t.Fatalf("decode segments_per_edge b64: %v", err)
			}
			if len(raw)%4 != 0 {
				t.Fatalf("segments_per_edge uint32 byte length %d not divisible by 4", len(raw))
			}
			total += len(raw) / 4
		case []any:
			total += len(segments)
		default:
			t.Fatalf("unexpected segments_per_edge type %T", segments)
		}
	}
	return total
}

func stlTriangleCount(t *testing.T, data []byte) int {
	t.Helper()
	text := bytes.TrimSpace(data)
	if bytes.HasPrefix(text, []byte("solid")) && bytes.Contains(text, []byte("endsolid")) && bytes.Contains(text, []byte("facet")) {
		return bytes.Count(text, []byte("facet normal"))
	}
	if len(data) < 84 {
		t.Fatalf("binary STL too short: %d bytes", len(data))
	}
	count := int(binary.LittleEndian.Uint32(data[80:84]))
	if want := 84 + count*50; len(data) != want {
		t.Fatalf("binary STL length %d != 84 + 50*%d (%d)", len(data), count, want)
	}
	return count
}

func requireValidExport(t *testing.T, format string, data []byte) {
	t.Helper()
	switch format {
	case "stl":
		if stlTriangleCount(t, data) == 0 {
			t.Fatalf("STL has 0 triangles")
		}
	case "step":
		text := strings.TrimSpace(string(data))
		if !strings.HasPrefix(text, "ISO-10303-21;") || !strings.Contains(text, "END-ISO-10303-21;") {
			t.Fatalf("invalid STEP payload (len=%d)", len(data))
		}
	case "3mf":
		archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("invalid 3MF ZIP: %v", err)
		}
		if _, err := fs.Stat(archive, "3D/3dmodel.model"); err != nil {
			t.Fatalf("3MF has no model: %v", err)
		}
	default:
		t.Fatalf("no check for the %s format", format)
	}
}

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
			json:   map[string]any{"params": map[string]any{"loop": true}},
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
