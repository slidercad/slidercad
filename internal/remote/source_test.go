package remote

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

func TestParseGitHubSource(t *testing.T) {
	for _, raw := range []string{
		"github.com/SliderCAD/Models",
		"https://github.com/slidercad/models",
		"https://github.com/slidercad/models.git",
		"https://github.com/slidercad/models/",
		"HTTP://github.com/slidercad/models",
		"ssh://git@github.com/slidercad/models.git",
		"git://github.com/slidercad/models",
		"git@github.com:slidercad/models.git",
		"GIT@github.com:slidercad/models",
		"slidercad/models",
		"  github.com/slidercad/models  ",
	} {
		owner, repo, ok := ParseGitHubSource(raw)
		if !ok || owner != "slidercad" || repo != "models" {
			t.Errorf("ParseGitHubSource(%q) = %q, %q, %v", raw, owner, repo, ok)
		}
	}
	for _, raw := range []string{
		"",
		"models",
		"gitlab.com/slidercad/models",
		"github.com.evil.com/slidercad/models",
		"github.com/slidercad/models/tree/main",
		"github.com/slidercad",
		"github.com/../models",
		"github.com/slidercad/..",
		"github.com/slidercad/models?x=1",
		"github.com/slidercad/models#readme",
		"github.com/slider cad/models",
		"https://user@github.com/slidercad/models",
		"https://gitea/models",
		"git@gitserver:models.git",
		"ssh://git@intranet/cad-lib",
	} {
		if owner, repo, ok := ParseGitHubSource(raw); ok {
			t.Errorf("ParseGitHubSource(%q) accepted as %s/%s", raw, owner, repo)
		}
	}
	if got, ok := NormalizeGitHubSource("git@github.com:SliderCAD/Models.git"); !ok || got != "github.com/slidercad/models" {
		t.Errorf("NormalizeGitHubSource = %q, %v", got, ok)
	}
}

func TestRepositoryPages(t *testing.T) {
	if got, err := StrictGitHubURL(PullRequestsURL("me", "models")); err != nil || got != "https://github.com/me/models/pulls" {
		t.Errorf("pull requests = %q, %v", got, err)
	}
	for branch, want := range map[string]string{
		"main":           "https://github.com/me/models/tree/main",
		"feat/lid@2_v.1": "https://github.com/me/models/tree/feat/lid@2_v.1",
		"fix#12":         "",
		"50%":            "",
		"a b":            "",
		"größe":          "",
		"../../evil":     "",
	} {
		if got, err := StrictGitHubURL(BranchURL("me", "models", branch)); got != want || (err != nil) != (want == "") {
			t.Errorf("branch %q = %q, %v", branch, got, err)
		}
	}
}

func TestValidCommitSHA(t *testing.T) {
	if !ValidCommitSHA(strings.Repeat("a1", 20)) {
		t.Error("rejected a valid SHA")
	}
	for _, bad := range []string{"", "abc", strings.Repeat("A", 40), strings.Repeat("g", 40), strings.Repeat("a", 41), "main"} {
		if ValidCommitSHA(bad) {
			t.Errorf("accepted %q", bad)
		}
	}
}

func TestLatestCommit(t *testing.T) {
	sha := strings.Repeat("ab", 20)
	g := testGitHub(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/repos/slidercad/models/commits" || r.URL.Query().Get("per_page") != "1" {
			t.Errorf("request = %s", r.URL)
		}
		w.Header().Set("ETag", `"c1"`)
		_, _ = w.Write([]byte(`[{"sha":"` + strings.ToUpper(sha) + `","commit":{"committer":{"date":"2026-12-10T08:00:00Z"}}}]`))
	})
	c, etag, notModified, err := g.LatestCommit(context.Background(), "slidercad", "models", "")
	if err != nil || notModified || etag != `"c1"` || c.SHA != sha || c.Date.IsZero() {
		t.Fatalf("commit=%+v etag=%q notModified=%v err=%v", c, etag, notModified, err)
	}

	g = testGitHub(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[{"sha":"not-a-sha"}]`)) })
	if _, _, _, err := g.LatestCommit(context.Background(), "o", "r", ""); err == nil {
		t.Fatal("accepted an invalid SHA")
	}
	g = testGitHub(t, func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`[]`)) })
	if _, _, _, err := g.LatestCommit(context.Background(), "o", "r", ""); err != ErrNotFound {
		t.Fatalf("empty repo: %v", err)
	}
}
