package updates

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/remote"
)

func TestParseSemverRejectsMalformedBuildMetadata(t *testing.T) {
	for _, in := range []string{"1.0.0+", "1.0.0+a..b", "1.0.0+.a", "1.0.0+a.", "1.0.0+a b", "1.0.0+a_b", "1.0.0-rc.1+"} {
		if _, ok := ParseSemver(in); ok {
			t.Errorf("ParseSemver(%q) accepted", in)
		}
	}
	for _, in := range []string{"1.0.0+a", "1.0.0+001", "1.0.0-rc.1+build.5-x"} {
		if _, ok := ParseSemver(in); !ok {
			t.Errorf("ParseSemver(%q) rejected", in)
		}
	}
}

// rotatingETagSource answers 304 with a fresh ETag, as GitHub may do.
type rotatingETagSource struct {
	fakeSource
	next string
}

func (r *rotatingETagSource) LatestRelease(_ context.Context, _, _, etag string) (remote.Release, string, bool, error) {
	r.etags = append(r.etags, etag)
	if etag != "" {
		return remote.Release{}, r.next, true, nil
	}
	return release("v0.4.0"), `"e1"`, false, nil
}

func TestReleaseNotModifiedAdoptsTheNewETag(t *testing.T) {
	src := &rotatingETagSource{next: `"e2"`}
	c, clk, _ := newTestChecker(t, src)
	ctx := context.Background()

	if _, err := c.LatestRelease(ctx, "0.3.1", Force); err != nil {
		t.Fatal(err)
	}
	clk.t = clk.t.Add(time.Minute)
	if _, err := c.LatestRelease(ctx, "0.3.1", Force); err != nil {
		t.Fatal(err)
	}
	if rec, _ := c.cache.appRelease(); rec.ETag != `"e2"` {
		t.Fatalf("ETag after a 304 = %q, want the one GitHub sent", rec.ETag)
	}
}

func TestLibraryHeadsIgnoreTamperedCachedCommit(t *testing.T) {
	good := strings.Repeat("a", 40)
	src := &headSource{
		fakeSource: fakeSource{rel: release("v0.4.0")},
		heads:      map[string]remote.Commit{"slidercad/models": {SHA: good}},
	}
	c, clk, path := newTestChecker(t, src)
	tampered := fmt.Sprintf(`{"libraries":{"github.com/slidercad/models":{"commit":"../../evil","checked_at":%q}}}`,
		clk.t.Format(time.RFC3339))
	if err := os.WriteFile(path, []byte(tampered), 0o644); err != nil {
		t.Fatal(err)
	}
	sources := []string{"github.com/slidercad/models"}

	if heads, _ := c.LibraryHeads(context.Background(), sources, CachedOnly); len(heads) != 0 {
		t.Fatalf("tampered commit served from the cache: %+v", heads)
	}
	// Treated as a miss, so an automatic check replaces it even though it is fresh.
	heads, err := c.LibraryHeads(context.Background(), sources, Auto)
	if err != nil || heads["github.com/slidercad/models"].Commit != good {
		t.Fatalf("heads = %+v, err = %v", heads, err)
	}
}

func TestLibraryHeadsAsksOncePerRepository(t *testing.T) {
	src := &headSource{
		fakeSource: fakeSource{rel: release("v0.4.0")},
		heads:      map[string]remote.Commit{"slidercad/models": {SHA: strings.Repeat("a", 40)}},
	}
	c, _, _ := newTestChecker(t, src)
	sources := []string{"github.com/slidercad/models", "https://github.com/SliderCAD/Models.git", "github.com/slidercad/models"}

	heads, err := c.LibraryHeads(context.Background(), sources, Force)
	if err != nil || len(heads) != 1 {
		t.Fatalf("heads = %+v, err = %v", heads, err)
	}
	if src.calls["slidercad/models"] != 1 {
		t.Fatalf("GitHub was asked %d times for one repository", src.calls["slidercad/models"])
	}
}

func TestRecordLibraryHeadReplacesAnOlderCachedHead(t *testing.T) {
	older, newer := strings.Repeat("a", 40), strings.Repeat("b", 40)
	src := &headSource{
		fakeSource: fakeSource{rel: release("v0.4.0")},
		heads:      map[string]remote.Commit{"slidercad/models": {SHA: older}},
	}
	c, _, _ := newTestChecker(t, src)
	sources := []string{"github.com/slidercad/models"}
	if _, err := c.LibraryHeads(context.Background(), sources, Force); err != nil {
		t.Fatal(err)
	}

	// A download then reads a newer head straight from GitHub and installs it.
	c.RecordLibraryHead("https://github.com/slidercad/models", remote.Commit{SHA: newer})

	heads, err := c.LibraryHeads(context.Background(), sources, Auto)
	if err != nil || heads["github.com/slidercad/models"].Commit != newer {
		t.Fatalf("heads = %+v, err = %v; want the recorded head", heads, err)
	}
	if src.calls["slidercad/models"] != 1 {
		t.Fatalf("GitHub was asked %d times; the recorded head is fresh", src.calls["slidercad/models"])
	}
}
