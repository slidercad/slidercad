package server

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/setup"
	"github.com/slidercad/slidercad/internal/worker"
)

// The page's types (frontend/src/lib/apiTypes.gen.ts) promise which keys are always there, and
// that a list is never null. These pin both where the value is empty.

func wantBody(t *testing.T, got string, want string) {
	t.Helper()
	if strings.TrimSpace(got) != want {
		t.Fatalf("answer = %s, want %s", strings.TrimSpace(got), want)
	}
}

func TestModelListWithNoLibraries(t *testing.T) {
	srv := newTestServer(t, nil)
	rec := mustServe(t, srv, http.MethodGet, "/api/models", nil)
	wantBody(t, rec.Body.String(), `{"ok":true,"libraries":[],"models":[],"library_errors":{},"empty_folders":[],"helpers":[]}`)
}

func TestVariablesListWhenEmpty(t *testing.T) {
	srv := newTestServer(t, nil)
	rec := mustServe(t, srv, http.MethodGet, "/api/variables", nil)
	wantBody(t, rec.Body.String(), `{"ok":true,"variables":[],"libraries":[]}`)
}

func TestErrorWithoutTraceback(t *testing.T) {
	srv := newTestServer(t, nil)
	rec := serve(srv, http.MethodPost, "/api/models/scaffold", `{"mode":"other"}`)
	wantBody(t, rec.Body.String(), `{"ok":false,"code":"invalid_mode","error":"Scaffold mode must be 'demo' or 'new'"}`)
}

func TestModelSummaryListsFoldersEvenWithoutAny(t *testing.T) {
	m := worker.ModelInfo{}
	attachModelSummary(&m, newTestServer(t, nil).variableCatalog())
	if m.Folders == nil || m.FolderLabels == nil {
		t.Fatalf("folders = %v, labels = %v, want empty lists", m.Folders, m.FolderLabels)
	}
}

func TestUpgradePreviewWithNothingToChange(t *testing.T) {
	srv, _ := newUpgradeTestServer(t, nil)
	srv.envOps.previewUpgrade = func(context.Context, setup.InstallOptions) (setup.UpgradePreview, error) {
		return setup.UpgradePreview{}, nil
	}
	rec := postSetup(t, srv, "/api/setup/upgrade-preview", map[string]any{"library_roots": []string{}})
	wantBody(t, rec.Body.String(), `{"ok":true,"has_updates":false,"summary_lines":[]}`)
}

func TestCancelledSetupTaskAnswer(t *testing.T) {
	srv, _ := newUpgradeTestServer(t, context.Canceled)
	rec := postSetup(t, srv, "/api/setup/install-env", map[string]any{"library_roots": []string{}})
	wantBody(t, rec.Body.String(), `{"ok":false,"cancelled":true,"error":"Installation cancelled"}`)
}

// An install reports no counts; a download reports all of them, zeros included.
func TestSetupProgressCounts(t *testing.T) {
	srv, _ := newUpgradeTestServer(t, nil)
	srv.envOps.install = func(_ context.Context, _ setup.InstallOptions, report func(setup.InstallEvent)) (setup.InstallResult, error) {
		report(setup.InstallEvent{Stage: "venv", Message: "Creating"})
		return setup.InstallResult{}, nil
	}
	client := &sseClient{notify: make(chan struct{}, 1)}
	srv.sseClients[client] = struct{}{}
	postSetup(t, srv, "/api/setup/install-env", map[string]any{"library_roots": []string{}})
	srv.libraryProgressBroadcaster("download")(remote.DownloadProgress{Stage: "start"})

	var events []string
	for _, msg := range client.take() {
		events = append(events, msg.data)
	}
	got := strings.Join(events, "\n")
	for _, want := range []string{
		`{"task":"install","stage":"venv","message":"Creating"}`,
		`{"task":"download","stage":"start","message":"","bytes_downloaded":0,"total_bytes":0,"files_extracted":0,"total_files":0}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("events lack %s:\n%s", want, got)
		}
	}
}
