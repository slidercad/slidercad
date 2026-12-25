package updates

import (
	"cmp"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/remote"
)

func TestParseSemver(t *testing.T) {
	valid := map[string]string{
		"0.3.1":            "0.3.1",
		"v0.10.0":          "0.10.0",
		"v1.2.3-rc.1":      "1.2.3-rc.1",
		"1.0.0-alpha+b.42": "1.0.0-alpha",
		" v0.0.0 ":         "0.0.0",
	}
	for in, want := range valid {
		v, ok := ParseSemver(in)
		if !ok || v.String() != want {
			t.Errorf("ParseSemver(%q) = %q, %v; want %q", in, v.String(), ok, want)
		}
	}
	for _, in := range []string{"", "dev", "dev-1a2b3c4", "py-v0.3.1", "0.3", "01.2.3", "1.2.3-", "1.2.3-01", "1.2.3-a..b", "1.2.x"} {
		if _, ok := ParseSemver(in); ok {
			t.Errorf("ParseSemver(%q) accepted", in)
		}
	}
}

func TestCompareSemver(t *testing.T) {
	ordered := []string{"0.3.0", "0.3.1", "0.4.0-alpha", "0.4.0-alpha.1", "0.4.0-alpha.beta", "0.4.0-beta.2", "0.4.0-beta.11", "0.4.0-rc.1", "0.4.0", "0.10.0", "1.0.0"}
	for i := range ordered {
		for j := range ordered {
			a, _ := ParseSemver(ordered[i])
			b, _ := ParseSemver(ordered[j])
			want := cmp.Compare(i, j)
			if got := CompareSemver(a, b); got != want {
				t.Errorf("CompareSemver(%s, %s) = %d, want %d", ordered[i], ordered[j], got, want)
			}
		}
	}
}

type fakeSource struct {
	mu    sync.Mutex
	calls int
	etags []string
	rel   remote.Release
	etag  string
	// notModified answers 304 whenever the caller sends this ETag.
	notModified bool
	err         error
}

func (f *fakeSource) LatestRelease(_ context.Context, owner, repo, etag string) (remote.Release, string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls++
	f.etags = append(f.etags, etag)
	if owner != "slidercad" || repo != "slidercad" {
		return remote.Release{}, "", false, errors.New("wrong repo")
	}
	if f.err != nil {
		return remote.Release{}, "", false, f.err
	}
	if f.notModified && etag != "" && etag == f.etag {
		return remote.Release{}, etag, true, nil
	}
	return f.rel, f.etag, false, nil
}

func (f *fakeSource) LatestCommit(context.Context, string, string, string) (remote.Commit, string, bool, error) {
	return remote.Commit{}, "", false, errors.New("not used")
}

func release(tag string) remote.Release {
	return remote.Release{
		TagName:     tag,
		HTMLURL:     ReleasePagePrefix + "tag/" + tag,
		PublishedAt: time.Date(2026, 12, 11, 0, 0, 0, 0, time.UTC),
	}
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newTestChecker(t *testing.T, src Source) (*Checker, *clock, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), CacheFileName)
	c := NewChecker(path, src)
	clk := &clock{t: time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)}
	c.now = clk.now
	return c, clk, path
}

func TestLatestReleaseReportsUpdate(t *testing.T) {
	src := &fakeSource{rel: release("v0.10.0"), etag: `"e1"`}
	c, _, _ := newTestChecker(t, src)
	st, err := c.LatestRelease(context.Background(), "v0.3.1", Auto)
	if err != nil {
		t.Fatal(err)
	}
	if !st.UpdateAvailable || st.LatestVersion != "0.10.0" || st.IsDev || st.ReleaseURL == "" || st.CheckedAt.IsZero() {
		t.Fatalf("status = %+v", st)
	}
	if st, _ := c.LatestRelease(context.Background(), "0.10.0", Auto); st.UpdateAvailable {
		t.Fatal("same version reported as an update")
	}
	if st, _ := c.LatestRelease(context.Background(), "0.11.0-rc.1", Auto); st.UpdateAvailable {
		t.Fatal("newer prerelease reported as outdated")
	}
}

func TestLatestReleaseDevBuildsNeverUpdate(t *testing.T) {
	src := &fakeSource{rel: release("v9.9.9")}
	c, _, _ := newTestChecker(t, src)
	for _, v := range []string{"dev", "dev-1a2b3c4"} {
		st, err := c.LatestRelease(context.Background(), v, Force)
		if err != nil {
			t.Fatal(err)
		}
		if !st.IsDev || st.UpdateAvailable || st.LatestVersion != "9.9.9" {
			t.Fatalf("%s: status = %+v", v, st)
		}
	}
}

func TestLatestReleaseCachesForTTLAndSendsETag(t *testing.T) {
	src := &fakeSource{rel: release("v0.4.0"), etag: `"e1"`, notModified: true}
	c, clk, path := newTestChecker(t, src)
	ctx := context.Background()

	if _, err := c.LatestRelease(ctx, "0.3.1", Auto); err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(CacheTTL - time.Minute)
	if _, err := c.LatestRelease(ctx, "0.3.1", Auto); err != nil {
		t.Fatal(err)
	}
	if src.calls != 1 {
		t.Fatalf("calls within TTL = %d, want 1", src.calls)
	}

	clk.t = clk.t.Add(2 * time.Minute)
	st, err := c.LatestRelease(ctx, "0.3.1", Auto)
	if err != nil {
		t.Fatal(err)
	}
	if src.calls != 2 || src.etags[1] != `"e1"` {
		t.Fatalf("stale check: calls=%d etags=%q", src.calls, src.etags)
	}
	if !st.UpdateAvailable || !st.CheckedAt.Equal(clk.t) {
		t.Fatalf("304 should keep the release and refresh checked_at: %+v", st)
	}

	// A fresh Checker reads the persisted cache instead of asking again.
	c2 := NewChecker(path, src)
	c2.now = clk.now
	if st, _ := c2.LatestRelease(ctx, "0.3.1", Auto); !st.UpdateAvailable || src.calls != 2 {
		t.Fatalf("persisted cache not reused: calls=%d status=%+v", src.calls, st)
	}
}

func TestLatestReleaseModes(t *testing.T) {
	src := &fakeSource{rel: release("v0.4.0")}
	c, _, _ := newTestChecker(t, src)
	ctx := context.Background()

	if st, _ := c.LatestRelease(ctx, "0.3.1", CachedOnly); src.calls != 0 || st.LatestVersion != "" {
		t.Fatalf("CachedOnly reached the network: calls=%d", src.calls)
	}
	_, _ = c.LatestRelease(ctx, "0.3.1", Auto)
	_, _ = c.LatestRelease(ctx, "0.3.1", Force)
	if src.calls != 2 {
		t.Fatalf("Force should bypass the TTL: calls=%d", src.calls)
	}
}

func TestLatestReleaseIgnoresUnusableReleases(t *testing.T) {
	for name, rel := range map[string]remote.Release{
		"python package tag": release("py-v0.5.0"),
		"foreign link":       {TagName: "v0.5.0", HTMLURL: "https://example.com/slidercad/releases/v0.5.0"},
		"not a version":      release("vNext"),
	} {
		t.Run(name, func(t *testing.T) {
			c, _, _ := newTestChecker(t, &fakeSource{rel: rel})
			st, err := c.LatestRelease(context.Background(), "0.3.1", Force)
			if err != nil {
				t.Fatal(err)
			}
			if st.UpdateAvailable || st.LatestVersion != "" || st.ReleaseURL != "" || st.CheckedAt.IsZero() {
				t.Fatalf("status = %+v", st)
			}
		})
	}
}

func TestLatestReleaseErrorsKeepCachedAnswer(t *testing.T) {
	src := &fakeSource{rel: release("v0.4.0")}
	c, _, _ := newTestChecker(t, src)
	ctx := context.Background()
	if _, err := c.LatestRelease(ctx, "0.3.1", Force); err != nil {
		t.Fatal(err)
	}
	src.err = errors.New("offline")
	st, err := c.LatestRelease(ctx, "0.3.1", Force)
	if err == nil || !st.UpdateAvailable || st.LatestVersion != "0.4.0" {
		t.Fatalf("err=%v status=%+v", err, st)
	}

	// No release published yet is an answer, not an error.
	src.err = remote.ErrNotFound
	st, err = c.LatestRelease(ctx, "0.3.1", Force)
	if err != nil || st.LatestVersion != "" || st.UpdateAvailable {
		t.Fatalf("not found: err=%v status=%+v", err, st)
	}
}

func TestCorruptCacheIsMovedAside(t *testing.T) {
	src := &fakeSource{rel: release("v0.4.0")}
	c, _, path := newTestChecker(t, src)
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.LatestRelease(context.Background(), "0.3.1", Auto); err != nil {
		t.Fatal(err)
	}
	matches, _ := filepath.Glob(path + ".corrupt.*")
	if len(matches) != 1 {
		t.Fatalf("corrupt backups = %v", matches)
	}
	if data, _ := os.ReadFile(matches[0]); string(data) != "{not json" {
		t.Fatalf("backup content = %q", data)
	}
	if data, _ := os.ReadFile(path); !strings.Contains(string(data), "v0.4.0") {
		t.Fatalf("cache not rewritten: %q", data)
	}
}

func TestConcurrentChecksShareOneRequest(t *testing.T) {
	src := &fakeSource{rel: release("v0.4.0")}
	c, _, _ := newTestChecker(t, src)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() { _, _ = c.LatestRelease(context.Background(), "0.3.1", Auto) })
	}
	wg.Wait()
	if src.calls != 1 {
		t.Fatalf("calls = %d, want 1", src.calls)
	}
}

func TestCompareSemverLongNumericPrerelease(t *testing.T) {
	a, okA := ParseSemver("1.0.0-rc.9999999999")
	b, okB := ParseSemver("1.0.0-rc.10000000000")
	if !okA || !okB || CompareSemver(a, b) != -1 || CompareSemver(b, a) != 1 {
		t.Fatalf("long numeric identifiers compared as strings: %v %v", okA, okB)
	}
}

// blockingSource holds a request open until released, like a slow GitHub call.
type blockingSource struct {
	started chan struct{}
	release chan struct{}
}

func (b *blockingSource) LatestRelease(context.Context, string, string, string) (remote.Release, string, bool, error) {
	close(b.started)
	<-b.release
	return release("v0.4.0"), "", false, nil
}

func (b *blockingSource) LatestCommit(context.Context, string, string, string) (remote.Commit, string, bool, error) {
	return remote.Commit{}, "", false, errors.New("not used")
}

func TestCachedOnlyDoesNotWaitForAnInFlightCheck(t *testing.T) {
	src := &blockingSource{started: make(chan struct{}), release: make(chan struct{})}
	c, _, _ := newTestChecker(t, src)
	done := make(chan struct{})
	go func() {
		_, _ = c.LatestRelease(context.Background(), "0.3.1", Force)
		close(done)
	}()
	<-src.started
	finished := make(chan struct{})
	go func() {
		_, _ = c.LatestRelease(context.Background(), "0.3.1", CachedOnly)
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(2 * time.Second):
		t.Fatal("CachedOnly blocked behind a network check")
	}
	close(src.release)
	<-done
}

func TestFutureCheckedAtCountsAsStale(t *testing.T) {
	src := &fakeSource{rel: release("v0.4.0")}
	c, clk, _ := newTestChecker(t, src)
	_, _ = c.LatestRelease(context.Background(), "0.3.1", Auto)
	clk.t = clk.t.Add(-48 * time.Hour) // the clock moved back
	_, _ = c.LatestRelease(context.Background(), "0.3.1", Auto)
	if src.calls != 2 {
		t.Fatalf("calls = %d, want a re-check after the clock moved back", src.calls)
	}
}

func TestTamperedCachedLinkIsNotServed(t *testing.T) {
	src := &fakeSource{rel: release("v0.4.0")}
	c, _, path := newTestChecker(t, src)
	tampered := `{"app_release":{"tag_name":"v0.4.0","html_url":"https://github.com/slidercad/slidercad/releases/../../evil","checked_at":"2999-01-01T00:00:00Z"}}`
	if err := os.WriteFile(path, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	st, err := c.LatestRelease(context.Background(), "0.3.1", CachedOnly)
	if err != nil || st.ReleaseURL != "" || st.UpdateAvailable {
		t.Fatalf("tampered cache served: %+v err=%v", st, err)
	}
}

// headSource answers LatestCommit per "owner/repo", counting calls.
type headSource struct {
	fakeSource
	heads map[string]remote.Commit
	errs  map[string]error
	calls map[string]int
	etags map[string]string
}

func (h *headSource) LatestCommit(_ context.Context, owner, repo, etag string) (remote.Commit, string, bool, error) {
	key := owner + "/" + repo
	if h.calls == nil {
		h.calls = map[string]int{}
	}
	h.calls[key]++
	if err := h.errs[key]; err != nil {
		return remote.Commit{}, "", false, err
	}
	if etag != "" && etag == h.etags[key] {
		return remote.Commit{}, etag, true, nil
	}
	c, ok := h.heads[key]
	if !ok {
		return remote.Commit{}, "", false, remote.ErrNotFound
	}
	return c, h.etags[key], false, nil
}

func TestLibraryHeads(t *testing.T) {
	shaA, shaB := strings.Repeat("a", 40), strings.Repeat("b", 40)
	src := &headSource{
		fakeSource: fakeSource{rel: release("v0.4.0")},
		heads:      map[string]remote.Commit{"slidercad/models": {SHA: shaA}, "me/lib": {SHA: shaB}},
		etags:      map[string]string{"slidercad/models": `"m1"`},
	}
	c, clk, path := newTestChecker(t, src)
	ctx := context.Background()
	sources := []string{"github.com/slidercad/models", "git@github.com:Me/Lib.git", "github.com/gone/away", "not a source"}

	if heads, _ := c.LibraryHeads(ctx, sources, CachedOnly); len(heads) != 0 || len(src.calls) != 0 {
		t.Fatalf("CachedOnly reached GitHub: %v %v", heads, src.calls)
	}
	heads, err := c.LibraryHeads(ctx, sources, Auto)
	if err != nil {
		t.Fatal(err)
	}
	if heads["github.com/slidercad/models"].Commit != shaA || heads["github.com/me/lib"].Commit != shaB {
		t.Fatalf("heads = %+v", heads)
	}
	if h, ok := heads["github.com/gone/away"]; !ok || h.Commit != "" {
		t.Fatalf("a missing repository is an answer, not an error: %+v %v", h, ok)
	}

	// Within the TTL nothing is asked again; after it, the ETag is sent.
	_, _ = c.LibraryHeads(ctx, sources, Auto)
	if src.calls["slidercad/models"] != 1 {
		t.Fatalf("calls within TTL = %v", src.calls)
	}
	clk.t = clk.t.Add(CacheTTL + time.Minute)
	src.errs = map[string]error{"me/lib": errors.New("offline")}
	heads, err = c.LibraryHeads(ctx, sources, Auto)
	if err == nil || !strings.Contains(err.Error(), "github.com/me/lib") {
		t.Fatalf("err = %v", err)
	}
	if heads["github.com/me/lib"].Commit != shaB || heads["github.com/slidercad/models"].Commit != shaA {
		t.Fatalf("a failed check should keep the cached answer: %+v", heads)
	}

	// App and library answers share the file without overwriting each other.
	if _, err := c.LatestRelease(ctx, "0.3.1", Force); err != nil {
		t.Fatal(err)
	}
	c2 := NewChecker(path, src)
	c2.now = clk.now
	st, _ := c2.LatestRelease(ctx, "0.3.1", CachedOnly)
	heads, _ = c2.LibraryHeads(ctx, sources, CachedOnly)
	if st.LatestVersion != "0.4.0" || heads["github.com/slidercad/models"].Commit != shaA {
		t.Fatalf("cache lost an entry: release=%+v heads=%+v", st, heads)
	}
}
