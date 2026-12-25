package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/setup"
)

// upgradeCalls records what the faked environment operations were asked to do.
type upgradeCalls struct {
	events   []string
	upgrade  bool
	reloaded []bool
}

// newUpgradeTestServer fakes uv and the worker lifecycle, and points the worker at the managed venv.
func newUpgradeTestServer(t *testing.T, installErr error) (*Server, *upgradeCalls) {
	t.Helper()
	srv := newTestServer(t, &stubDialogs{})
	venvDir, err := config.StudioVenvDir()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := srv.cfgStore.Update(func(c *config.Config) {
		c.PythonPath = config.VenvPythonExecutable(venvDir)
	}); err != nil {
		t.Fatal(err)
	}
	calls := &upgradeCalls{}
	srv.envOps = envOps{
		install: func(_ context.Context, opts setup.InstallOptions, _ func(setup.InstallEvent)) (setup.InstallResult, error) {
			calls.events = append(calls.events, "install")
			calls.upgrade = opts.Upgrade
			return setup.InstallResult{}, installErr
		},
		previewUpgrade: func(context.Context, setup.InstallOptions) (setup.UpgradePreview, error) {
			calls.events = append(calls.events, "preview")
			return setup.UpgradePreview{HasUpdates: true, SummaryLines: []string{"- build123d==0.13.0", "+ build123d==0.14.0"}}, nil
		},
		stopWorker: func() { calls.events = append(calls.events, "stop") },
		restartWorker: func(upgraded bool, _ string) {
			calls.events = append(calls.events, "restart")
			calls.reloaded = append(calls.reloaded, upgraded)
		},
	}
	return srv, calls
}

func postSetup(t *testing.T, srv *Server, path string, body map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	raw, _ := json.Marshal(body)
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodPost, path, bytes.NewReader(raw)))
	return rec
}

func equalEvents(got []string, want ...string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func TestUpgradePreviewLeavesWorkerRunning(t *testing.T) {
	srv, calls := newUpgradeTestServer(t, nil)
	rec := postSetup(t, srv, "/api/setup/upgrade-preview", map[string]any{"library_roots": []string{}})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		OK           bool     `json:"ok"`
		HasUpdates   bool     `json:"has_updates"`
		SummaryLines []string `json:"summary_lines"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if !resp.OK || !resp.HasUpdates || len(resp.SummaryLines) != 2 {
		t.Fatalf("unexpected response %s", rec.Body.String())
	}
	if !equalEvents(calls.events, "preview") {
		t.Fatalf("preview must not touch the worker, got %v", calls.events)
	}
}

func TestUpgradeStopsWorkerAndRestartsItAfterSuccess(t *testing.T) {
	srv, calls := newUpgradeTestServer(t, nil)
	rec := postSetup(t, srv, "/api/setup/install-env", map[string]any{"upgrade": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if !equalEvents(calls.events, "stop", "install", "restart") || !calls.upgrade || !calls.reloaded[0] {
		t.Fatalf("events %v upgrade=%v reloaded=%v", calls.events, calls.upgrade, calls.reloaded)
	}
}

func TestUpgradeRestartsWorkerAfterFailure(t *testing.T) {
	srv, calls := newUpgradeTestServer(t, errors.New("No solution found"))
	rec := postSetup(t, srv, "/api/setup/install-env", map[string]any{"upgrade": true})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if !equalEvents(calls.events, "stop", "install", "restart") || calls.reloaded[0] {
		t.Fatalf("events %v reloaded=%v", calls.events, calls.reloaded)
	}
}

func TestUpgradeReportsLockedEnvironmentFriendly(t *testing.T) {
	srv, _ := newUpgradeTestServer(t, errors.New("exit status 2: Access is denied. (os error 5)"))
	rec := postSetup(t, srv, "/api/setup/install-env", map[string]any{"upgrade": true})
	if rec.Code != http.StatusUnprocessableEntity || !bytes.Contains(rec.Body.Bytes(), []byte(msgEnvironmentBusy)) {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
}

func TestPlainInstallLeavesWorkerAlone(t *testing.T) {
	srv, calls := newUpgradeTestServer(t, nil)
	rec := postSetup(t, srv, "/api/setup/install-env", map[string]any{})
	if rec.Code != http.StatusOK || !equalEvents(calls.events, "install") || calls.upgrade {
		t.Fatalf("status %d events %v upgrade=%v", rec.Code, calls.events, calls.upgrade)
	}
}

func TestUpgradeSkipsWorkerStopOutsideManagedVenv(t *testing.T) {
	srv, calls := newUpgradeTestServer(t, nil)
	other := filepath.Join(t.TempDir(), "venv", "python")
	if _, err := srv.cfgStore.Update(func(c *config.Config) { c.PythonPath = other }); err != nil {
		t.Fatal(err)
	}
	rec := postSetup(t, srv, "/api/setup/install-env", map[string]any{"upgrade": true})
	if rec.Code != http.StatusOK || !equalEvents(calls.events, "install") {
		t.Fatalf("status %d events %v", rec.Code, calls.events)
	}
}

func TestUpgradeBlocksWorkerStartUntilItFinishes(t *testing.T) {
	srv, _ := newUpgradeTestServer(t, nil)
	var startErr error
	srv.envOps.install = func(context.Context, setup.InstallOptions, func(setup.InstallEvent)) (setup.InstallResult, error) {
		startErr = srv.ensureWorkerRunning(context.Background())
		return setup.InstallResult{}, nil
	}
	rec := postSetup(t, srv, "/api/setup/install-env", map[string]any{"upgrade": true})
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
	}
	if !errors.Is(startErr, errEnvironmentUpgrading) {
		t.Fatalf("worker start during upgrade returned %v", startErr)
	}
	if srv.envUpgrading.Load() {
		t.Fatal("upgrade flag still set after the upgrade finished")
	}
}
