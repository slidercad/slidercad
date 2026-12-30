package server

import (
	"context"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/diagnostics"
	"github.com/slidercad/slidercad/internal/setup"
)

// newDiagnosticsServer is a test server with a log of its own, in an isolated home folder.
func newDiagnosticsServer(t *testing.T, dialogs DesktopDialogs) *Server {
	t.Helper()
	srv := newTestServer(t, dialogs)
	dir, err := config.LogsDir()
	if err != nil {
		t.Fatal(err)
	}
	d := diagnostics.Start(dir)
	t.Cleanup(d.Close)
	srv.SetDiagnostics(d)
	srv.diag.probePython = func(context.Context, string) setup.PythonCandidate {
		return setup.PythonCandidate{Version: "3.14.0", HasBuild123d: true, Build123dVersion: "0.13.0"}
	}
	return srv
}

func report(t *testing.T, srv *Server) diagnosticsReportResponse {
	t.Helper()
	var out diagnosticsReportResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/diagnostics/report", nil), &out)
	return out
}

func TestDiagnosticsReport(t *testing.T) {
	srv := newDiagnosticsServer(t, &stubDialogs{})
	srv.SetVersion("9.9.9")
	home := testHomeDir(t)
	changeConfig(t, srv, func(c *config.Config) { c.ExportDir = filepath.Join(home, "parts") })
	log.Printf("Watching %s", filepath.Join(home, "models"))
	srv.SetExtraReportFields(func() []diagnostics.Field {
		return []diagnostics.Field{{Name: "AI agents", Value: "codex 0.180.0 (" + filepath.Join(home, "codex") + ")"}}
	})

	got := report(t, srv)
	if !got.OK || got.ID == "" || !strings.HasPrefix(got.Filename, "slidercad-diagnostics-") || !strings.HasSuffix(got.Filename, ".txt") {
		t.Fatalf("report = %+v", got)
	}
	for _, part := range []string{
		"SliderCAD: 9.9.9", "Mode: desktop", "Python version: 3.14.0", "build123d: 0.13.0", "ocp_tessellate: not installed",
		"Worker: not running", "===== Settings (config.json) =====", `"export_dir": "~`, "===== Log of this run =====", "Watching ~",
		"AI agents: codex 0.180.0 (~",
	} {
		if !strings.Contains(got.Text, part) {
			t.Errorf("report lacks %q:\n%s", part, got.Text)
		}
	}
	if strings.Contains(got.Text, home) {
		t.Errorf("report shows the home folder:\n%s", got.Text)
	}
}

func TestDiagnosticsSave(t *testing.T) {
	dialogs := &stubDialogs{}
	srv := newDiagnosticsServer(t, dialogs)

	serveJSON(t, srv, http.MethodPost, "/api/diagnostics/save", `{"id":""}`, http.StatusConflict)
	first, second := report(t, srv), report(t, srv)
	out := serveJSON(t, srv, http.MethodPost, "/api/diagnostics/save", map[string]string{"id": first.ID}, http.StatusConflict)
	if out["code"] != "stale_report" {
		t.Fatalf("code = %v", out["code"])
	}

	out = serveJSON(t, srv, http.MethodPost, "/api/diagnostics/save", map[string]string{"id": second.ID}, http.StatusOK)
	if out["cancelled"] != true || out["ok"] != false {
		t.Fatalf("a cancelled dialog answered %v", out)
	}
	if dialogs.lastSave != second.Filename {
		t.Fatalf("suggested name = %q, want %q", dialogs.lastSave, second.Filename)
	}

	dialogs.savePath = filepath.Join(t.TempDir(), "report.txt")
	out = serveJSON(t, srv, http.MethodPost, "/api/diagnostics/save", map[string]string{"id": second.ID}, http.StatusOK)
	if out["ok"] != true || out["path"] != dialogs.savePath {
		t.Fatalf("save answered %v", out)
	}
	wantFileContent(t, dialogs.savePath, second.Text)
}

func TestDiagnosticsOpenFolder(t *testing.T) {
	srv := newDiagnosticsServer(t, &stubDialogs{})
	var opened []string
	srv.desktopRunner = func(_ string, args ...string) error {
		opened = args
		return nil
	}
	// The page cannot say what to open.
	mustServe(t, srv, http.MethodPost, "/api/diagnostics/open-folder", `{"path":"/etc"}`)
	dir, err := config.LogsDir()
	if err != nil {
		t.Fatal(err)
	}
	if len(opened) != 1 || opened[0] != dir {
		t.Fatalf("opened %v, want %s", opened, dir)
	}
}

func TestDiagnosticsInServerMode(t *testing.T) {
	srv := newDiagnosticsServer(t, nil)
	got := report(t, srv)
	if !strings.Contains(got.Text, "Mode: server") {
		t.Errorf("report = %s", got.Text)
	}
	for _, path := range []string{"/api/diagnostics/save", "/api/diagnostics/open-folder"} {
		out := serveJSON(t, srv, http.MethodPost, path, map[string]string{"id": got.ID}, http.StatusBadRequest)
		if out["code"] != "desktop_unavailable" {
			t.Errorf("%s: code = %v", path, out["code"])
		}
	}
}

func TestDiagnosticsWithoutALog(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	srv.diag.probePython = func(context.Context, string) setup.PythonCandidate {
		return setup.PythonCandidate{Error: "no such interpreter"}
	}
	got := report(t, srv)
	for _, part := range []string{"Python check failed: no such interpreter", "No log is being saved."} {
		if !strings.Contains(got.Text, part) {
			t.Errorf("report lacks %q:\n%s", part, got.Text)
		}
	}
	serveJSON(t, srv, http.MethodPost, "/api/diagnostics/open-folder", `{}`, http.StatusNotFound)
	mustServe(t, srv, http.MethodPost, "/api/diagnostics/page-error", `{"message":"m"}`)
	mustServe(t, srv, http.MethodPost, "/api/diagnostics/dismiss-crash", `{}`)
}

func TestPageErrorsAreBounded(t *testing.T) {
	srv := newDiagnosticsServer(t, &stubDialogs{})
	send := func(message, stack string) {
		mustServe(t, srv, http.MethodPost, "/api/diagnostics/page-error", map[string]string{"message": message, "stack": stack})
	}
	send("boom\n2026/01/01 00:00:00 forged\x1b[31m"+strings.Repeat("m", 2000), "at a\r\n2026/01/01 forged\u2028"+strings.Repeat("s", 9000))

	logged := func() string {
		dir, _ := config.LogsDir()
		files, _ := filepath.Glob(filepath.Join(dir, "*.log"))
		data, err := os.ReadFile(files[0])
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	text := logged()
	if !strings.Contains(text, "[page] boom 2026/01/01 00:00:00 forged [31m") {
		t.Fatalf("message not on one line:\n%.300s", text)
	}
	if strings.ContainsAny(text, "\x1b\r\u2028") || strings.Contains(text, "\n2026/01/01 forged") {
		t.Fatal("control characters or a forged line reached the log")
	}
	if len(text) > maxPageMessageBytes+maxPageStackBytes+1024 {
		t.Fatalf("logged %d bytes", len(text))
	}

	for range maxPageErrors + 10 {
		send("repeated", "")
	}
	if got := strings.Count(logged(), "[page] repeated"); got != maxPageErrors-1 {
		t.Fatalf("logged %d of the repeats, want %d", got, maxPageErrors-1)
	}
}

func TestPreviousCrashInConfig(t *testing.T) {
	srv := newTestServer(t, &stubDialogs{})
	dir, err := config.LogsDir()
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(dir, "slidercad-20260101-000000-1.crash"), "panic: boom\n")
	d := diagnostics.Start(dir)
	t.Cleanup(d.Close)
	srv.SetDiagnostics(d)

	out := serveJSON(t, srv, http.MethodGet, "/api/config", nil, http.StatusOK)
	crash, ok := out["previous_crash"].(map[string]any)
	if !ok || crash["time"] == "" {
		t.Fatalf("previous_crash = %v", out["previous_crash"])
	}
	mustServe(t, srv, http.MethodPost, "/api/diagnostics/dismiss-crash", `{}`)
	out = serveJSON(t, srv, http.MethodGet, "/api/config", nil, http.StatusOK)
	if _, still := out["previous_crash"]; still {
		t.Fatal("a dismissed crash is still reported")
	}
}
