//go:build e2e

package e2e_test

import (
	"bufio"
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// sendRaw writes bytes no HTTP client would send to a local port, and returns the open connection.
func sendRaw(t *testing.T, port int, text string) net.Conn {
	t.Helper()
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))
	if _, err := io.WriteString(conn, text); err != nil {
		t.Fatalf("write raw request: %v", err)
	}
	return conn
}

// T2-01: Direct worker POST with Content-Length exceeding cap (50MB) rejected immediately.
func TestT2_01_WorkerContentLengthCap(t *testing.T) {
	t.Parallel()
	w := startMockWorker(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	conn := sendRaw(t, w.port, fmt.Sprintf(
		"POST %s HTTP/1.1\r\nHost: 127.0.0.1:%d\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\nContent-Length: 50000000\r\nConnection: close\r\n\r\n{\"params\":",
		w.modelPath("mylib/stdlib_dataclass", "/render"), w.port, w.token,
	))
	statusLine, err := bufio.NewReader(conn).ReadString('\n')
	if err != nil {
		t.Fatalf("expected immediate 413/400 response without reading 50MB, got err: %v", err)
	}
	if !strings.Contains(statusLine, "413") && !strings.Contains(statusLine, "400") {
		t.Fatalf("status line = %q, want 413 or 400", strings.TrimSpace(statusLine))
	}

	// Worker must remain healthy afterwards
	w.mustGet(t, "/health")
}

// T2-02: Worker rejects missing/empty Host or empty Bearer token.
func TestT2_02_WorkerMissingHostOrEmptyBearerToken(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{})

	resp, raw := w.mustDo(t, request{
		method:  http.MethodGet,
		path:    "/health",
		headers: map[string]string{"Authorization": "Bearer "},
	})
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusForbidden {
		t.Fatalf("empty Bearer token status = %d, want 401/403 (body: %s)", resp.StatusCode, raw)
	}

	conn := sendRaw(t, w.port, fmt.Sprintf("GET /health HTTP/1.1\r\nHost:\r\nAuthorization: Bearer %s\r\nConnection: close\r\n\r\n", w.token))
	answer, _ := io.ReadAll(conn)
	if !bytes.Contains(answer, []byte("400")) && !bytes.Contains(answer, []byte("403")) {
		t.Fatalf("empty Host expected 400/403, got:\n%s", answer)
	}
}

// requireUpdateRefused asks for a new default width, and checks the source file stays as it is.
func requireUpdateRefused(t *testing.T, w *apiClient, pyFile, expectedSHA string) {
	t.Helper()
	before := sha256HexFile(t, pyFile)
	code, body := w.postJSON(t, w.modelPath("mylib/stdlib_dataclass", "/update-defaults"), map[string]any{
		"params":          map[string]any{"width": 99.0},
		"dry_run":         false,
		"expected_sha256": expectedSHA,
	})
	if code == http.StatusOK && body["ok"] == true {
		t.Fatalf("update-defaults with expected_sha256=%q should be refused, got 200: %v", expectedSHA, body)
	}
	if sha256HexFile(t, pyFile) != before {
		t.Fatalf("file on disk changed by a refused update-defaults")
	}
}

// T2-03: update-defaults with dry_run=false and missing/empty expected_sha256 rejected.
func TestT2_03_UpdateDefaultsMissingExpectedSHA256Rejected(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	requireUpdateRefused(t, startMockWorker(t, libDir), filepath.Join(libDir, "stdlib_dataclass.py"), "")
}

// T2-04: update-defaults with stale expected_sha256 rejected (409 / ok=false) and preserves file.
func TestT2_04_UpdateDefaultsStaleSHA256Rejected(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	pyFile := filepath.Join(libDir, "stdlib_dataclass.py")
	staleSHA := sha256HexFile(t, pyFile)
	w := startMockWorker(t, libDir)
	appendToFile(t, pyFile, "\n# external edit\n")
	requireUpdateRefused(t, w, pyFile, staleSHA)
}

// T2-05: update-defaults on UTF-8 BOM model preserves valid UTF-8 and Python AST.
func TestT2_05_UpdateDefaultsUTF8BOMPreservesAST(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"typing_bom.py": fixture})
	pyFile := filepath.Join(libDir, "typing_bom.py")
	w := startMockWorker(t, libDir)
	w.mustPost(t, w.modelPath("mylib/typing_bom", "/update-defaults"), map[string]any{
		"params":          map[string]any{"width": 22.0},
		"dry_run":         false,
		"expected_sha256": sha256HexFile(t, pyFile),
	})
	requireCompiles(t, pyFile)
	requireDefaultWidth(t, w, "mylib/typing_bom", 22.0)
}

// T2-06: bool | None coercion across "", "true", "false", true, null.
func TestT2_06_BoolUnionCoercionMatrix(t *testing.T) {
	t.Parallel()
	w := startMockWorker(t, setupTempModelLib(t, map[string]string{"typing_bom.py": fixture}))
	for _, tc := range []struct {
		input    any
		wantStem string
	}{
		{"", "flag_none"},
		{nil, "flag_none"},
		{"true", "flag_true"},
		{true, "flag_true"},
		{"false", "flag_false"},
		{false, "flag_false"},
	} {
		resp := w.mustPost(t, w.modelPath("mylib/typing_bom", "/export-name"), map[string]any{
			"params": map[string]any{"opt_bool": tc.input},
		})
		if stem := jsonStr(resp, "export_filename"); !strings.Contains(stem, tc.wantStem) {
			t.Fatalf("opt_bool=%#v -> export_filename=%q, want substring %q", tc.input, stem, tc.wantStem)
		}
	}
}

// T2-07: Render 25+ distinct parameterized geometries exceeding _render_cache budget.
func TestT2_07_RenderCacheEvictionAndMemoryBound(t *testing.T) {
	t.Parallel()
	w := startMockWorker(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	for i := range 30 {
		w.mustRender(t, "mylib/stdlib_dataclass", map[string]any{"width": float64(10 + i)})
	}
	// Oldest entry (width=10.0) should have been evicted from bounded cache
	if again := w.mustRender(t, "mylib/stdlib_dataclass", map[string]any{"width": 10.0}); again["cached"] == true {
		t.Fatalf("expected oldest entry (width=10.0) to be evicted after 30 distinct renders, got cached=true")
	}
}

// T2-08: SyntaxError vs RuntimeError (ZeroDivisionError) isolation.
func TestT2_08_SyntaxErrorVsRuntimeErrorIsolation(t *testing.T) {
	t.Parallel()
	w := startMockWorker(t, setupTempModelLib(t, map[string]string{
		"syntax_error.py":  fixture,
		"runtime_error.py": fixture,
	}))
	if broken := w.modelsByID(t)["mylib/syntax_error"]; broken["parametric"] != nil || jsonStr(broken, "parse_error") == "" {
		t.Fatalf("syntax_error should be listed with a parse_error and no interface: %v", broken)
	}

	_, failed := w.postJSON(t, w.modelPath("mylib/runtime_error", "/render"), map[string]any{
		"params": map[string]any{"divisor": 0.0},
	})
	if failed["ok"] == true || jsonStr(failed, "error") == "" || jsonStr(failed, "traceback") == "" {
		t.Fatalf("ZeroDivisionError expected ok=false with an error and traceback, got %v", failed)
	}

	// Worker stays healthy for valid params on same model
	w.mustRender(t, "mylib/runtime_error", map[string]any{"divisor": 2.0})
}

// T2-09: Empty library directory & non-existent library directory.
func TestT2_09_EmptyAndMissingLibraryDirs(t *testing.T) {
	t.Parallel()
	w := startWorker(t, resolvePython(t), workerOpts{libraries: append(
		oneLibrary("empty", mkdir(t, "empty")),
		oneLibrary("missing", filepath.Join(t.TempDir(), "does_not_exist"))...,
	)})
	resp := w.mustGet(t, "/models")
	if models := jsonSlice(t, resp["models"], "models"); len(models) != 0 {
		t.Fatalf("expected 0 models, got %v", models)
	}
	if errors := jsonMap(t, resp["library_errors"], "library_errors"); jsonStr(errors, "missing") == "" {
		t.Fatalf("expected missing library recorded in library_errors, got %v", errors)
	}
}

// T2-10: Path-traversal / illegal modelID rejected on both Go and Python routes.
func TestT2_10_IllegalModelIDRejected(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	w := startMockWorker(t, libDir)
	srv := startMockServer(t, libDir)
	for _, id := range []string{"../etc/passwd", "lib/a:b", `lib\a`, "lib//a", "lib/\x00bad"} {
		resp, raw := w.mustDo(t, request{method: http.MethodGet, path: w.modelPath(id, "/schema")})
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
			t.Fatalf("worker illegal id %q status = %d, want 400/404 (body: %s)", id, resp.StatusCode, raw)
		}
		resp, raw = srv.mustDo(t, request{method: http.MethodGet, path: srv.modelPath(id, "")})
		if resp.StatusCode != http.StatusBadRequest && resp.StatusCode != http.StatusNotFound {
			t.Fatalf("server illegal id %q status = %d, want 400/404 (body: %s)", id, resp.StatusCode, raw)
		}
	}
}

// T2-11: Export with invalid format or invalid quality rejected with 400.
func TestT2_11_InvalidExportFormatOrQualityRejected(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	for _, payload := range []map[string]any{
		{"params": map[string]any{}, "format": "obj"},
		{"params": map[string]any{}, "format": "stl", "quality": "ultra"},
	} {
		code, body := srv.postJSON(t, srv.modelPath("mylib/stdlib_dataclass", "/export"), payload)
		if code != http.StatusBadRequest || body["ok"] != false {
			t.Fatalf("invalid export %v = %d %v, want 400 and ok=false", payload, code, body)
		}
	}
}

// T2-12: Corrupt config.json is backed up to config.json.corrupt.<ts>, never silently wiped.
func TestT2_12_CorruptConfigBackedUpNotWiped(t *testing.T) {
	t.Parallel()
	corrupt := "{broken_json"
	srv := startServer(t, serverOpts{configJSON: corrupt})
	srv.postJSON(t, "/api/config", map[string]any{"libraries": []any{}, "export_dir": srv.exportsDir})

	backups, err := filepath.Glob(srv.configPath + ".corrupt.*")
	if err != nil {
		t.Fatal(err)
	}
	for _, backup := range backups {
		if string(readFile(t, backup)) == corrupt {
			return
		}
	}
	t.Fatalf("corrupt config.json was not backed up to config.json.corrupt.<ts>; found %v", backups)
}

// T2-13: 20 concurrent goroutines GET + POST /api/config updating a UX field.
func TestT2_13_ConcurrentConfigGetAndPost(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			for _, r := range []request{
				{method: http.MethodPost, path: "/api/config", json: map[string]any{
					"libraries":      []any{},
					"export_dir":     srv.exportsDir,
					"slicer_command": fmt.Sprintf("slicer-%d", i),
				}},
				{method: http.MethodGet, path: "/api/config"},
			} {
				resp, raw, err := srv.do(r)
				if err != nil {
					t.Errorf("concurrent %s failed: %v", r.method, err)
				} else if resp.StatusCode != http.StatusOK || !json.Valid(raw) {
					t.Errorf("concurrent %s = %d: %s", r.method, resp.StatusCode, raw)
				}
			}
		})
	}
	wg.Wait()
	readJSONFile(t, srv.configPath)
}

// T2-14: Malformed presets.json returns explicit error and preserves original bytes on disk.
func TestT2_14_MalformedPresetsNotWiped(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"box/box.py": boxModel, "box/presets.json": "{bad"})
	srv := startMockServer(t, libDir)
	for _, r := range []request{
		{method: http.MethodGet},
		{method: http.MethodPost, json: map[string]any{
			"label": "Overwrite Attempt", "scope": "library", "params": map[string]any{"width": 20.0},
		}},
	} {
		r.path = srv.modelPath("mylib/box", "/presets")
		if code, body := srv.callJSON(t, r); code < 400 && body["ok"] != false {
			t.Fatalf("%s presets on malformed file expected error, got %d: %v", r.method, code, body)
		}
	}
	if after := readFile(t, filepath.Join(libDir, "box", "presets.json")); string(after) != "{bad" {
		t.Fatalf("malformed presets.json was overwritten: got %q", after)
	}
}

// T2-15: Invalid verification.status or invalid preset key rejected with 400; presets.json untouched.
func TestT2_15_InvalidPresetVerificationOrKeyRejected(t *testing.T) {
	t.Parallel()
	initial := `{"schema_version":1,"presets":{"valid":{"label":"Valid","params":{"width":12}}}}`
	libDir := setupTempModelLib(t, map[string]string{"box/box.py": boxModel, "box/presets.json": initial})
	srv := startMockServer(t, libDir)

	resp, raw := srv.mustDo(t, request{
		method: http.MethodPut,
		path:   srv.modelPath("mylib/box", "/presets/base/verification"),
		json:   map[string]any{"scope": "base", "status": "bogus", "note": ""},
	})
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid verification status returned %d, want 400 (%s)", resp.StatusCode, raw)
	}

	resp, raw = srv.mustDo(t, request{
		method: http.MethodPut,
		path:   srv.modelPath("mylib/box", "/presets/../../evil/verification"),
		json:   map[string]any{"scope": "library", "status": "verified", "note": ""},
	})
	if resp.StatusCode < 400 {
		t.Fatalf("invalid preset key returned %d, want 4xx (%s)", resp.StatusCode, raw)
	}

	if after := readFile(t, filepath.Join(libDir, "box", "presets.json")); string(after) != initial {
		t.Fatalf("presets.json modified on invalid input:\n%s", after)
	}
}

// T2-16: Burst-write 30 edits across .py and *.presets.json within 200ms while SSE connected.
func TestT2_16_BurstWatcherEditsWithSSE(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	srv := startMockServer(t, libDir)
	sse := srv.connectSSE(t)

	pyFile := filepath.Join(libDir, "stdlib_dataclass.py")
	source := string(readFile(t, pyFile))
	for i := range 15 {
		writeFile(t, pyFile, fmt.Sprintf("%s\n# burst %d\n", source, i))
		writeFile(t, filepath.Join(libDir, "stdlib_dataclass.presets.json"),
			fmt.Sprintf(`{"schema_version":1,"presets":{"p%d":{"label":"P%d","params":{"width":%d}}}}`, i, i, 10+i))
		time.Sleep(10 * time.Millisecond)
	}

	missing := map[string]bool{"file-changed": true, "presets-changed": true}
	deadline := time.After(6 * time.Second)
	for len(missing) > 0 {
		select {
		case event := <-sse.events:
			delete(missing, event.Event)
		case <-deadline:
			t.Fatalf("debounced SSE events missing after burst: %v", missing)
		}
	}

	// Final state healthy
	srv.modelsByID(t)
}

// T2-17: 256 KB single line to stdout AND stderr never deadlocks worker pipe.
func TestT2_17_LargeStdoutStderrLinesNoDeadlock(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdout_flood.py": fixture}))
	start := time.Now()
	srv.mustRender(t, "mylib/stdout_flood", nil)
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("rendering with 256 KB stdout/stderr lines took %v, want under 10s", took)
	}
}

// T2-18: SIGKILL worker during active render -> error returned (no hang) + next render auto-respawns.
func TestT2_18_SIGKILLDuringActiveRenderRecovers(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{
		"infinite_loop.py":    fixture,
		"stdlib_dataclass.py": fixture,
	}))
	pids := srv.findWorkerPIDs(t)
	requireReturned := srv.startEndlessRender(t)
	time.Sleep(300 * time.Millisecond)
	for _, pid := range pids {
		_ = killProcess(pid)
	}
	requireReturned()
	srv.mustRender(t, "mylib/stdlib_dataclass", nil)
}

// T2-19: POST /api/render/cancel when idle returns 200/204 cleanly.
func TestT2_19_CancelWhenIdleSafe(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	resp, raw := srv.mustDo(t, request{method: http.MethodPost, path: "/api/render/cancel", json: map[string]any{}})
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusNoContent {
		t.Fatalf("idle cancel status = %d, want 200/204 (body: %s)", resp.StatusCode, raw)
	}
	srv.mustRender(t, "mylib/stdlib_dataclass", nil)
}

// T2-23: Cross-site Origin / Sec-Fetch-Site rejected 403.
func TestT2_23_CrossSiteOriginAndSecFetchSiteRejected403(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	for _, headers := range []map[string]string{
		{"Origin": "https://evil.example"},
		{"Sec-Fetch-Site": "cross-site"},
	} {
		resp, raw := srv.mustDo(t, request{
			method:  http.MethodPost,
			path:    "/api/config",
			json:    map[string]any{"libraries": []any{}},
			headers: headers,
		})
		if resp.StatusCode != http.StatusForbidden {
			t.Fatalf("headers %v status = %d, want 403 (body: %s)", headers, resp.StatusCode, raw)
		}
	}
}

// T2-24: JSON POST with wrong or omitted Content-Type rejected 415.
func TestT2_24_InvalidContentTypeRejected415(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	for _, contentType := range []string{"text/plain", ""} {
		resp, raw := srv.mustDo(t, request{
			method:  http.MethodPost,
			path:    "/api/config",
			json:    map[string]any{"libraries": []any{}},
			headers: map[string]string{"Content-Type": contentType},
		})
		if resp.StatusCode != http.StatusUnsupportedMediaType {
			t.Fatalf("Content-Type=%q status = %d, want 415 (body: %s)", contentType, resp.StatusCode, raw)
		}
	}
}

// T2-25: > 2 MiB JSON body rejected 413.
func TestT2_25_OversizedBodyRejected413(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{})
	resp, raw := srv.mustDo(t, request{
		method: http.MethodPost,
		path:   "/api/config",
		json:   map[string]any{"libraries": []any{}, "editor_command": strings.Repeat("a", 2560*1024)},
	})
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("2.5 MiB body status = %d, want 413 (body: %s)", resp.StatusCode, raw)
	}
}

// T2-26: Export Content-Disposition filename injection sanitized.
func TestT2_26_ExportContentDispositionSanitized(t *testing.T) {
	t.Parallel()
	srv := startMockServer(t, setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture}))
	header, _ := srv.mustExport(t, "mylib/stdlib_dataclass", map[string]any{
		"format":   "stl",
		"filename": "../../bad\"\r\nX-Evil: 1",
	})
	if header.Get("X-Evil") != "" {
		t.Fatalf("CRLF header injection succeeded!")
	}
	if cd := header.Get("Content-Disposition"); strings.Contains(cd, "..") || strings.ContainsAny(cd, "/\r\n") {
		t.Fatalf("unsafe Content-Disposition header: %q", cd)
	}
}

// T2-27: Stalled SSE subscriber alongside rapid events still delivers file-changed control event.
func TestT2_27_StalledSSESubscriberDoesNotDropControlEvent(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	srv := startMockServer(t, libDir)

	// Stalled subscriber: connect and read initial bytes only, then stop draining
	stalled := sendRaw(t, srv.port, fmt.Sprintf("GET /events HTTP/1.1\r\nHost: 127.0.0.1:%d\r\n\r\n", srv.port))
	_, _ = stalled.Read(make([]byte, 256))
	sse := srv.connectSSE(t)

	// Generate rapid preset/setup burst
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Go(func() {
			_, _, _ = srv.do(request{
				method: http.MethodPost,
				path:   "/api/setup/probe",
				json:   map[string]any{"library_roots": []string{libDir}},
			})
			_ = os.WriteFile(
				filepath.Join(libDir, "stdlib_dataclass.presets.json"),
				fmt.Appendf(nil, `{"schema_version":1,"presets":{"k%d":{"label":"K%d","params":{"width":%d}}}}`, i%5, i, 10+i),
				0o644,
			)
		})
	}
	wg.Wait()

	// Now trigger file-changed control event
	appendToFile(t, filepath.Join(libDir, "stdlib_dataclass.py"), "\n# control-event\n")
	changed := sse.waitFor(t, 6*time.Second, "file-changed")
	if _, err := strconv.Atoi(changed.ID); err != nil {
		t.Fatalf("expected integer id on delivered file-changed event, got %+v", changed)
	}
}

// T2-28: __proto__ and constructor keys, which could pollute the page's objects, are ignored.
func TestT2_28_PrototypePollutionPayloadIgnored(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	srv := startMockServer(t, libDir)
	params := `{"width":15,"__proto__":{"polluted":true},"constructor":{"prototype":{"x":1}}}`
	for suffix, body := range map[string]string{
		"/render":  `{"params":` + params + `}`,
		"/presets": `{"label":"Proto Test","scope":"library","params":` + params + `}`,
	} {
		resp, raw := srv.mustDo(t, request{
			method:  http.MethodPost,
			path:    srv.modelPath("mylib/stdlib_dataclass", suffix),
			rawBody: []byte(body),
		})
		if resp.StatusCode >= 500 {
			t.Fatalf("%s = %d on a __proto__ payload: %s", suffix, resp.StatusCode, raw)
		}
	}
	saved, err := os.ReadFile(filepath.Join(libDir, "stdlib_dataclass.presets.json"))
	if err == nil && bytes.Contains(saved, []byte("polluted")) {
		t.Fatalf("__proto__ keys persisted into presets.json: %s", saved)
	}
}
