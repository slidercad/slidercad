package remote

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func testGitHub(t *testing.T, h http.HandlerFunc) *GitHub {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	g := NewGitHub("SliderCAD/test")
	g.baseURL = srv.URL
	return g
}

func TestLatestReleaseDecodesAndSendsHeaders(t *testing.T) {
	g := testGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/slidercad/slidercad/releases/latest" {
			t.Errorf("path = %q", r.URL.Path)
		}
		if got := r.Header.Get("User-Agent"); got != "SliderCAD/test" {
			t.Errorf("User-Agent = %q", got)
		}
		if got := r.Header.Get("If-None-Match"); got != "" {
			t.Errorf("unexpected If-None-Match %q", got)
		}
		w.Header().Set("ETag", `"abc"`)
		_, _ = w.Write([]byte(`{"tag_name":"v0.4.0","html_url":"https://github.com/slidercad/slidercad/releases/tag/v0.4.0","published_at":"2026-12-11T10:00:00Z"}`))
	})
	rel, etag, notModified, err := g.LatestRelease(context.Background(), "slidercad", "slidercad", "")
	if err != nil {
		t.Fatal(err)
	}
	if notModified || etag != `"abc"` || rel.TagName != "v0.4.0" || rel.PublishedAt.IsZero() {
		t.Fatalf("got rel=%+v etag=%q notModified=%v", rel, etag, notModified)
	}
}

func TestLatestReleaseNotModified(t *testing.T) {
	g := testGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("If-None-Match") != `"abc"` {
			t.Errorf("If-None-Match = %q", r.Header.Get("If-None-Match"))
		}
		w.WriteHeader(http.StatusNotModified)
	})
	_, etag, notModified, err := g.LatestRelease(context.Background(), "o", "r", `"abc"`)
	if err != nil || !notModified || etag != `"abc"` {
		t.Fatalf("etag=%q notModified=%v err=%v", etag, notModified, err)
	}
}

func TestLatestReleaseErrors(t *testing.T) {
	cases := []struct {
		name    string
		handler http.HandlerFunc
		check   func(error) bool
	}{
		{
			name:    "not found",
			handler: func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotFound) },
			check:   func(err error) bool { return errors.Is(err, ErrNotFound) },
		},
		{
			name: "rate limited",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("X-RateLimit-Remaining", "0")
				w.WriteHeader(http.StatusForbidden)
			},
			check: func(err error) bool { return err != nil && strings.Contains(err.Error(), "rate limit") },
		},
		{
			name: "oversized body",
			handler: func(w http.ResponseWriter, _ *http.Request) {
				_, _ = w.Write([]byte(`{"tag_name":"` + strings.Repeat("x", maxAPIBodyBytes) + `"}`))
			},
			check: func(err error) bool { return err != nil && strings.Contains(err.Error(), "large") },
		},
		{
			name: "redirect off api host",
			handler: func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, "http://example.com/elsewhere", http.StatusFound)
			},
			check: func(err error) bool { return err != nil && strings.Contains(err.Error(), "refusing redirect") },
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			g := testGitHub(t, tc.handler)
			_, _, _, err := g.LatestRelease(context.Background(), "o", "r", "")
			if !tc.check(err) {
				t.Fatalf("unexpected error: %v", err)
			}
		})
	}
}

func TestLatestReleaseSecondaryRateLimitAndFreshETag(t *testing.T) {
	g := testGitHub(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusTooManyRequests) })
	if _, _, _, err := g.LatestRelease(context.Background(), "o", "r", ""); err == nil || !strings.Contains(err.Error(), "rate limit") {
		t.Fatalf("429 without X-RateLimit-Remaining: %v", err)
	}

	g = testGitHub(t, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("ETag", `"new"`)
		w.WriteHeader(http.StatusNotModified)
	})
	if _, etag, notModified, err := g.LatestRelease(context.Background(), "o", "r", `"old"`); err != nil || !notModified || etag != `"new"` {
		t.Fatalf("etag=%q notModified=%v err=%v", etag, notModified, err)
	}
}

func TestRedirectPolicy(t *testing.T) {
	check := NewGitHub("SliderCAD/test").client.CheckRedirect
	req := func(raw string) *http.Request {
		r, err := http.NewRequest(http.MethodGet, raw, nil)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	if err := check(req("https://api.github.com/repos/o/r/releases/latest"), nil); err != nil {
		t.Fatalf("same host refused: %v", err)
	}
	for _, bad := range []string{
		"https://api.github.com:8443/repos/o/r",
		"http://api.github.com/repos/o/r",
		"https://evil.example/repos/o/r",
	} {
		if err := check(req(bad), nil); err == nil {
			t.Errorf("followed redirect to %s", bad)
		}
	}
	if err := check(req("https://api.github.com/x"), make([]*http.Request, 10)); err == nil {
		t.Fatal("redirect cap not enforced")
	}
}

func TestStrictGitHubURL(t *testing.T) {
	for _, ok := range []string{
		"https://github.com/slidercad/slidercad/releases/tag/v0.4.0",
		"https://github.com/slidercad/models",
		"https://github.com/o/r/compare/aaa...bbb",
	} {
		if _, err := StrictGitHubURL(ok); err != nil {
			t.Errorf("rejected %q", ok)
		}
	}
	for _, bad := range []string{
		"",
		" https://github.com/o/r",
		"http://github.com/o/r",
		"https://github.com.evil.com/o/r",
		"https://evil.com@github.com/o/r",
		"https://github.com:444/o/r",
		"https://GITHUB.com/o/r",
		"https://github.com",
		"https://github.com/o/../../evil",
		"https://github.com/o/./r",
		"https://github.com/o/%2e%2e/evil",
		"https://github.com/o/r?x=1",
		"https://github.com/o/r?",
		"https://github.com/o/r#frag",
		"https://github.com/o/r#",
		`https://github.com/o\..\evil`,
		"javascript:alert(1)",
		"file:///etc/passwd",
		"//github.com/o/r",
	} {
		if _, err := StrictGitHubURL(bad); err == nil {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestLatestReleaseAndCommitRejectUnsafeNames(t *testing.T) {
	g := testGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request to %s", r.URL.Path)
	})
	for _, name := range [][2]string{{"", "repo"}, {"owner", ""}, {".", "repo"}, {"owner", ".."}, {"own/er", "repo"}, {"owner", "re po"}} {
		if _, _, _, err := g.LatestRelease(context.Background(), name[0], name[1], ""); err == nil {
			t.Errorf("LatestRelease accepted %q/%q", name[0], name[1])
		}
		if _, _, _, err := g.LatestCommit(context.Background(), name[0], name[1], ""); err == nil {
			t.Errorf("LatestCommit accepted %q/%q", name[0], name[1])
		}
	}
}
