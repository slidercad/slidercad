package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/remote"
	"github.com/slidercad/slidercad/internal/updates"
)

// blockingReleaseSource holds LatestRelease until released, so a test can act
// while the handler is waiting on GitHub.
type blockingReleaseSource struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockingReleaseSource) LatestRelease(context.Context, string, string, string) (remote.Release, string, bool, error) {
	close(b.entered)
	<-b.release
	return remote.Release{TagName: "v0.4.0", HTMLURL: updates.ReleasePagePrefix + "tag/v0.4.0"}, `"etag"`, false, nil
}

func (b *blockingReleaseSource) LatestCommit(context.Context, string, string, string) (remote.Commit, string, bool, error) {
	return remote.Commit{}, "", false, remote.ErrNotFound
}

func TestUpdatesStatusSeesDismissalMadeDuringTheGitHubCall(t *testing.T) {
	src := &blockingReleaseSource{entered: make(chan struct{}), release: make(chan struct{})}
	srv := newTestServer(t, &stubDialogs{})
	srv.SetVersion("v0.3.1")
	srv.updates = updates.NewChecker(filepath.Join(t.TempDir(), updates.CacheFileName), src)

	done := make(chan *httptest.ResponseRecorder, 1)
	go func() {
		rec := httptest.NewRecorder()
		srv.Handler().ServeHTTP(rec, newAPIRequest(http.MethodGet, "/api/updates/status?force=1", nil))
		done <- rec
	}()
	<-src.entered

	if _, err := srv.cfgStore.Update(func(c *config.Config) { c.DismissedAppVersion = "0.4.0" }); err != nil {
		t.Fatal(err)
	}
	close(src.release)

	rec := <-done
	var st updates.ReleaseStatus
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &st) != nil {
		t.Fatalf("status %d, body %s", rec.Code, rec.Body.String())
	}
	if st.LatestVersion != "0.4.0" || !st.Dismissed {
		t.Fatalf("the dismissal was lost: %+v", st)
	}
}

func TestLibraryStatusCompareURLNeedsFullCommitIDs(t *testing.T) {
	srv, gh, _ := newLibraryTestServer(t, &stubDialogs{}, true)
	gh.setHead(libV2)

	if got := libraryStatusOf(t, srv, "?check_remote=1"); !got.UpdateAvailable ||
		got.CompareURL != "https://github.com/slidercad/models/compare/"+libV1+"..."+libV2 {
		t.Fatalf("valid commits: update=%v compare=%q", got.UpdateAvailable, got.CompareURL)
	}

	// An origin edited by hand must not reach a link.
	if _, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries[0].Origin.Commit = "../../evil"
	}); err != nil {
		t.Fatal(err)
	}
	if got := libraryStatusOf(t, srv, ""); got.CompareURL != "" {
		t.Fatalf("compare URL built from a malformed commit: %q", got.CompareURL)
	}
}

func TestLibraryStatusOffersNoUpdateWhenNotUpdatable(t *testing.T) {
	srv, gh, root := newLibraryTestServer(t, &stubDialogs{}, true)
	gh.setHead(libV2)
	// A git checkout is never replaced, so it must not be told an update exists.
	if err := os.MkdirAll(filepath.Join(root, ".git"), 0o755); err != nil {
		t.Fatal(err)
	}

	got := libraryStatusOf(t, srv, "?check_remote=1")
	if got.Updatable || got.UpdateAvailable {
		t.Fatalf("updatable=%v update_available=%v for a git checkout", got.Updatable, got.UpdateAvailable)
	}
}

func TestCompareURLRejectsUnsafeInput(t *testing.T) {
	good := libV1
	for _, tc := range []struct{ source, from, to string }{
		{"github.com/slidercad/models", "main", libV2},
		{"github.com/slidercad/models", good, "HEAD"},
		{"github.com/slidercad/models", good, ""},
		{"not a source", good, libV2},
	} {
		if got := compareURL(tc.source, tc.from, tc.to); got != "" {
			t.Errorf("compareURL(%q, %q, %q) = %q", tc.source, tc.from, tc.to, got)
		}
	}
	if compareURL("github.com/slidercad/models", good, libV2) == "" {
		t.Error("a valid comparison was refused")
	}
}
