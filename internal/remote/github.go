// Package remote holds SliderCAD's outbound network access: the GitHub REST
// client used for update checks, and the safe download and extraction of
// archives. API requests go to a fixed host over HTTPS with a short timeout and
// a capped response size.
package remote

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	githubAPIBase    = "https://api.github.com"
	githubAPIHost    = "api.github.com"
	apiTimeout       = 5 * time.Second
	maxAPIBodyBytes  = 1 << 20 // 1 MiB: a release or commit summary is a few KiB
	githubAPIVersion = "2022-11-28"
)

// ErrNotFound reports a 404: the repository has no published release, or does not exist.
var ErrNotFound = errors.New("not found on GitHub")

// Release is the part of a GitHub release SliderCAD reads.
type Release struct {
	TagName     string    `json:"tag_name"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
}

// GitHub is a minimal unauthenticated GitHub REST client.
type GitHub struct {
	client    *http.Client
	userAgent string
	// baseURL is api.github.com outside tests.
	baseURL string
}

// NewGitHub returns a client that identifies itself with userAgent.
func NewGitHub(userAgent string) *GitHub {
	return &GitHub{
		client: &http.Client{
			Timeout: apiTimeout,
			// The API answers directly; a redirect elsewhere (another host, or
			// another port on the same host) is never followed. Setting
			// CheckRedirect replaces http.Client's 10-redirect cap, so keep it.
			CheckRedirect: func(r *http.Request, via []*http.Request) error {
				if len(via) >= 10 {
					return errors.New("stopped after 10 redirects")
				}
				if r.URL.Scheme != "https" || !strings.EqualFold(r.URL.Host, githubAPIHost) {
					return fmt.Errorf("refusing redirect to %s", r.URL.Redacted())
				}
				return nil
			},
		},
		userAgent: userAgent,
		baseURL:   githubAPIBase,
	}
}

// LatestRelease fetches the repository's latest published, non-prerelease
// release. With a non-empty etag it sends If-None-Match and reports
// notModified on a 304, returning no release.
func (g *GitHub) LatestRelease(ctx context.Context, owner, repo, etag string) (rel Release, newETag string, notModified bool, err error) {
	if err := checkRepoName(owner, repo); err != nil {
		return rel, "", false, err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/releases/latest", g.baseURL, url.PathEscape(owner), url.PathEscape(repo))
	newETag, notModified, err = g.getJSON(ctx, endpoint, etag, &rel)
	return rel, newETag, notModified, err
}

// checkRepoName keeps an empty or dot segment from changing which API path a
// request addresses.
func checkRepoName(owner, repo string) error {
	if !ValidGitHubName(owner) || !ValidGitHubName(repo) {
		return fmt.Errorf("invalid GitHub repository %q/%q", owner, repo)
	}
	return nil
}

// Commit is the latest commit on a repository's default branch.
type Commit struct {
	SHA  string    `json:"sha"`
	Date time.Time `json:"date"`
}

// LatestCommit fetches the newest commit on the default branch. It lists one
// commit rather than reading commits/HEAD, which would also return its diff.
func (g *GitHub) LatestCommit(ctx context.Context, owner, repo, etag string) (c Commit, newETag string, notModified bool, err error) {
	if err := checkRepoName(owner, repo); err != nil {
		return Commit{}, "", false, err
	}
	endpoint := fmt.Sprintf("%s/repos/%s/%s/commits?per_page=1", g.baseURL, url.PathEscape(owner), url.PathEscape(repo))
	var list []struct {
		SHA    string `json:"sha"`
		Commit struct {
			Committer struct {
				Date time.Time `json:"date"`
			} `json:"committer"`
		} `json:"commit"`
	}
	newETag, notModified, err = g.getJSON(ctx, endpoint, etag, &list)
	if err != nil || notModified {
		return Commit{}, newETag, notModified, err
	}
	if len(list) == 0 {
		return Commit{}, "", false, ErrNotFound
	}
	sha := strings.ToLower(list[0].SHA)
	if !ValidCommitSHA(sha) {
		return Commit{}, "", false, fmt.Errorf("GitHub returned an invalid commit ID %q", list[0].SHA)
	}
	return Commit{SHA: sha, Date: list[0].Commit.Committer.Date}, newETag, false, nil
}

func (g *GitHub) getJSON(ctx context.Context, endpoint, etag string, out any) (string, bool, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return "", false, fmt.Errorf("create GitHub request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", githubAPIVersion)
	req.Header.Set("User-Agent", g.userAgent)
	if etag != "" {
		req.Header.Set("If-None-Match", etag)
	}

	resp, err := g.client.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("contact GitHub: %w", err)
	}
	defer resp.Body.Close()

	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNotModified:
		if fresh := resp.Header.Get("ETag"); fresh != "" {
			return fresh, true, nil
		}
		return etag, true, nil
	case http.StatusNotFound:
		return "", false, ErrNotFound
	case http.StatusForbidden, http.StatusTooManyRequests:
		// 429 is always a rate limit (secondary limits omit X-RateLimit-Remaining).
		if resp.StatusCode == http.StatusTooManyRequests || resp.Header.Get("X-RateLimit-Remaining") == "0" {
			return "", false, errors.New("GitHub rate limit reached; try again later")
		}
		return "", false, fmt.Errorf("GitHub refused the request (HTTP %d)", resp.StatusCode)
	default:
		return "", false, fmt.Errorf("GitHub returned HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAPIBodyBytes+1))
	if err != nil {
		return "", false, fmt.Errorf("read GitHub response: %w", err)
	}
	if len(body) > maxAPIBodyBytes {
		return "", false, errors.New("GitHub response is unexpectedly large")
	}
	if err := json.Unmarshal(body, out); err != nil {
		return "", false, fmt.Errorf("decode GitHub response: %w", err)
	}
	return resp.Header.Get("ETag"), false, nil
}
