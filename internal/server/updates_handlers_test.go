package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/updates"
)

type stubReleaseSource struct {
	mu    sync.Mutex
	calls int
	tag   string
	err   error
}

func (s *stubReleaseSource) LatestRelease(context.Context, string, string, string) (remote.Release, string, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls++
	if s.err != nil {
		return remote.Release{}, "", false, s.err
	}
	return remote.Release{TagName: s.tag, HTMLURL: updates.ReleasePagePrefix + "tag/" + s.tag}, `"etag"`, false, nil
}

func (s *stubReleaseSource) LatestCommit(context.Context, string, string, string) (remote.Commit, string, bool, error) {
	return remote.Commit{}, "", false, errors.New("no commits in this stub")
}

func (s *stubReleaseSource) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

type stubBrowser struct {
	opened []string
}

func (b *stubBrowser) OpenURL(u string) error {
	b.opened = append(b.opened, u)
	return nil
}

func newUpdatesTestServer(t *testing.T, dialogs DesktopDialogs, src *stubReleaseSource) *Server {
	t.Helper()
	srv := newTestServer(t, dialogs)
	srv.SetVersion("v0.3.1")
	srv.updates = updates.NewChecker(filepath.Join(t.TempDir(), updates.CacheFileName), src)
	return srv
}

func doUpdatesRequest(t *testing.T, srv *Server, method, target, body string, wantStatus int) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	var req *http.Request
	if body == "" {
		req = newAPIRequest(method, target, nil)
	} else {
		req = newAPIRequest(method, target, strings.NewReader(body))
	}
	srv.Handler().ServeHTTP(rec, req)
	if rec.Code != wantStatus {
		t.Fatalf("%s %s: status %d, want %d: %s", method, target, rec.Code, wantStatus, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	return out
}

func TestUpdatesStatusAndDismissOnDesktop(t *testing.T) {
	src := &stubReleaseSource{tag: "v0.4.0"}
	srv := newUpdatesTestServer(t, &stubDialogs{}, src)

	cfg := doUpdatesRequest(t, srv, http.MethodGet, "/api/config", "", http.StatusOK)
	if cfg["updates_check_enabled"] != true {
		t.Fatalf("desktop should check by default: %v", cfg["updates_check_enabled"])
	}

	// Without ?check nothing reaches GitHub, even with automatic checks on.
	st := doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status", "", http.StatusOK)
	if src.callCount() != 0 || st["latest_version"] != "" {
		t.Fatalf("plain status reached GitHub: calls=%d status=%v", src.callCount(), st)
	}

	st = doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=auto", "", http.StatusOK)
	if st["update_available"] != true || st["latest_version"] != "0.4.0" || st["current_version"] != "v0.3.1" || st["dismissed"] != false {
		t.Fatalf("status = %v", st)
	}

	st = doUpdatesRequest(t, srv, http.MethodPost, "/api/updates/dismiss", `{"version":"v0.4.0"}`, http.StatusOK)
	if st["dismissed"] != true || st["update_available"] != true {
		t.Fatalf("dismiss response = %v", st)
	}
	if got := srv.cfgStore.Get().DismissedAppVersion; got != "0.4.0" {
		t.Fatalf("persisted dismissed version = %q", got)
	}

	// Within the cache TTL an automatic check reuses the answer, still dismissed.
	st = doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=auto", "", http.StatusOK)
	if st["dismissed"] != true || src.callCount() != 1 {
		t.Fatalf("status=%v calls=%d", st, src.callCount())
	}

	// A newer release is not covered by the old dismissal.
	src.tag = "v0.5.0"
	st = doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=now", "", http.StatusOK)
	if st["dismissed"] != false || st["latest_version"] != "0.5.0" || src.callCount() != 2 {
		t.Fatalf("status=%v calls=%d", st, src.callCount())
	}

	doUpdatesRequest(t, srv, http.MethodPost, "/api/updates/dismiss", `{"version":"dev"}`, http.StatusBadRequest)
}

func TestUpdatesServerModeChecksOnlyWhenAsked(t *testing.T) {
	src := &stubReleaseSource{tag: "v0.4.0"}
	srv := newUpdatesTestServer(t, nil, src)

	cfg := doUpdatesRequest(t, srv, http.MethodGet, "/api/config", "", http.StatusOK)
	if cfg["updates_check_enabled"] != false {
		t.Fatalf("server mode should not check by default: %v", cfg["updates_check_enabled"])
	}
	st := doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=auto", "", http.StatusOK)
	if src.callCount() != 0 || st["latest_version"] != "" {
		t.Fatalf("server mode reached GitHub unasked: calls=%d status=%v", src.callCount(), st)
	}
	doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=now", "", http.StatusOK)
	if src.callCount() != 1 {
		t.Fatalf("manual check calls = %d", src.callCount())
	}

	cfg = doUpdatesRequest(t, srv, http.MethodPost, "/api/config", `{"check_for_updates":true}`, http.StatusOK)
	if cfg["updates_check_enabled"] != true {
		t.Fatalf("opt-in not applied: %v", cfg)
	}
	if v := srv.cfgStore.Get().CheckForUpdates; v == nil || !*v {
		t.Fatalf("check_for_updates not persisted: %v", v)
	}
}

func TestUpdatesStatusReportsFailure(t *testing.T) {
	src := &stubReleaseSource{err: errors.New("offline")}
	srv := newUpdatesTestServer(t, &stubDialogs{}, src)
	out := doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=now", "", http.StatusBadGateway)
	if out["code"] != "update_check_failed" {
		t.Fatalf("response = %v", out)
	}
}

func TestDesktopOpenURL(t *testing.T) {
	srv := newUpdatesTestServer(t, &stubDialogs{}, &stubReleaseSource{})
	release := updates.ReleasePagePrefix + "tag/v0.4.0"

	out := doUpdatesRequest(t, srv, http.MethodPost, "/api/desktop/open-url", `{"url":"`+release+`"}`, http.StatusBadRequest)
	if out["code"] != "desktop_unavailable" {
		t.Fatalf("without a browser: %v", out)
	}

	browser := &stubBrowser{}
	srv.SetBrowser(browser)
	doUpdatesRequest(t, srv, http.MethodPost, "/api/desktop/open-url", `{"url":"`+release+`"}`, http.StatusOK)
	out = doUpdatesRequest(t, srv, http.MethodPost, "/api/desktop/open-url", `{"url":"https://example.com/"}`, http.StatusBadRequest)
	if out["code"] != "url_not_allowed" {
		t.Fatalf("foreign URL: %v", out)
	}
	if len(browser.opened) != 1 || browser.opened[0] != release {
		t.Fatalf("opened = %v", browser.opened)
	}
}

func TestAllowedExternalURL(t *testing.T) {
	for _, ok := range []string{
		"https://github.com/slidercad/slidercad/releases/tag/v0.4.0",
		" https://github.com/slidercad/slidercad/releases/latest ",
		"https://github.com/slidercad/slidercad/blob/main/docs/AI_AGENTS.md",
	} {
		if _, err := allowedExternalURL(ok, nil); err != nil {
			t.Errorf("rejected %q: %v", ok, err)
		}
	}
	// The strict link rules themselves are covered by remote.TestStrictGitHubURL.
	for _, bad := range []string{
		"https://github.com/slidercad/slidercad/issues",
		"https://github.com/slidercad/slidercadx/releases/",
		"https://github.com/slidercad/slidercad/releases/../../../evil",
		"https://example.com/slidercad/slidercad/releases/",
		"https://github.com/slidercad/slidercad/blob/main/docs/",
		"https://github.com/slidercad/slidercad/blob/main/docs/../../evil.md",
		"https://github.com/slidercad/slidercad/blob/main/docs/AI_AGENTS.md#install",
		"https://github.com/slidercad/slidercad/blob/feature/docs/AI_AGENTS.md",
	} {
		if got, err := allowedExternalURL(bad, nil); err == nil {
			t.Errorf("accepted %q as %q", bad, got)
		}
	}
}

func TestUpdatesStatusFallsBackToCacheWhenOffline(t *testing.T) {
	src := &stubReleaseSource{tag: "v0.4.0", err: errors.New("offline")}
	srv := newTestServer(t, &stubDialogs{})
	srv.SetVersion("v0.3.1")
	cachePath := filepath.Join(t.TempDir(), updates.CacheFileName)
	srv.updates = updates.NewChecker(cachePath, src)

	// Nothing cached yet: a failing background check is an error.
	doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=auto", "", http.StatusBadGateway)

	src.err = nil
	doUpdatesRequest(t, srv, http.MethodGet, "/api/updates/status?check=now", "", http.StatusOK)

	// Age the cached answer past the TTL, as after a restart days later, then go offline.
	raw, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	var file map[string]map[string]any
	if err := json.Unmarshal(raw, &file); err != nil {
		t.Fatal(err)
	}
	file["app_release"]["checked_at"] = time.Now().Add(-7 * time.Hour).UTC().Format(time.RFC3339)
	raw, _ = json.Marshal(file)
	if err := os.WriteFile(cachePath, raw, 0o644); err != nil {
		t.Fatal(err)
	}
	srv2 := newTestServer(t, &stubDialogs{})
	srv2.SetVersion("v0.3.1")
	srv2.updates = updates.NewChecker(cachePath, src)
	src.err = errors.New("offline")

	st := doUpdatesRequest(t, srv2, http.MethodGet, "/api/updates/status?check=auto", "", http.StatusOK)
	if st["latest_version"] != "0.4.0" || st["update_available"] != true {
		t.Fatalf("cached release lost offline: %v", st)
	}
	// The user's own check still reports the failure.
	doUpdatesRequest(t, srv2, http.MethodGet, "/api/updates/status?check=now", "", http.StatusBadGateway)
}

// offlineGitHub answers every GitHub call as if the network were down.
type offlineGitHub struct{}

func (offlineGitHub) LatestRelease(context.Context, string, string, string) (remote.Release, string, bool, error) {
	return remote.Release{}, "", false, errors.New("offline (test)")
}

func (offlineGitHub) LatestCommit(context.Context, string, string, string) (remote.Commit, string, bool, error) {
	return remote.Commit{}, "", false, errors.New("offline (test)")
}
