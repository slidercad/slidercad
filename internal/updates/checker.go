package updates

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/remote"
)

const (
	// CacheTTL is how long an automatic check reuses an answer before asking
	// GitHub again. Checks run at startup, so this only spares GitHub's rate
	// limit (60 requests an hour per address) when the app restarts often.
	CacheTTL = time.Hour

	releaseOwner = "slidercad"
	releaseRepo  = "slidercad"
	// ReleasePagePrefix is the only place a release link may point.
	ReleasePagePrefix = "https://github.com/slidercad/slidercad/releases/"
)

// Mode says how far a check may go to answer.
type Mode int

const (
	// CachedOnly never touches the network.
	CachedOnly Mode = iota
	// Auto asks GitHub only when the cached answer is older than CacheTTL.
	Auto
	// Force always asks GitHub (still sending the ETag).
	Force
)

// Source is the GitHub API a Checker needs; *remote.GitHub implements it.
type Source interface {
	LatestRelease(ctx context.Context, owner, repo, etag string) (remote.Release, string, bool, error)
	LatestCommit(ctx context.Context, owner, repo, etag string) (remote.Commit, string, bool, error)
}

// ReleaseStatus compares the running build with the latest published release.
//
//ts:export AppUpdateStatus
type ReleaseStatus struct {
	CurrentVersion string `json:"current_version"`
	// LatestVersion has no leading "v", and is empty when nothing is known yet.
	LatestVersion   string    `json:"latest_version"`
	UpdateAvailable bool      `json:"update_available"`
	ReleaseURL      string    `json:"release_url,omitempty"`
	PublishedAt     time.Time `json:"published_at,omitzero"`
	CheckedAt       time.Time `json:"checked_at,omitzero"`
	// IsDev marks a build whose version is not a release version; it never reports an update.
	IsDev bool `json:"is_dev"`
	// Dismissed is filled in by the caller from the user's settings.
	Dismissed bool `json:"dismissed"`
}

// Checker answers "is there a newer SliderCAD?" from the cache or GitHub.
type Checker struct {
	cache  *cache
	source Source
	now    func() time.Time
	// releaseMu and libraryMu serialize release and library checks, so concurrent
	// callers share one request.
	releaseMu sync.Mutex
	libraryMu sync.Mutex
}

// NewChecker returns a Checker caching at cachePath (memory only when empty).
func NewChecker(cachePath string, source Source) *Checker {
	return &Checker{cache: &cache{path: cachePath}, source: source, now: time.Now}
}

// ValidReleaseURL reports whether raw is a link SliderCAD may show or open for
// a release: a strict github.com link under ReleasePagePrefix.
func ValidReleaseURL(raw string) bool {
	clean, err := remote.StrictGitHubURL(raw)
	return err == nil && strings.HasPrefix(clean, ReleasePagePrefix)
}

// LatestRelease reports the latest release against currentVersion. When a
// network check fails it still returns what the cache knows, with the error.
func (c *Checker) LatestRelease(ctx context.Context, currentVersion string, mode Mode) (ReleaseStatus, error) {
	if mode == CachedOnly {
		// Never waits behind an in-flight GitHub request.
		rec, _ := c.cache.appRelease()
		return statusFor(currentVersion, rec), nil
	}

	c.releaseMu.Lock()
	defer c.releaseMu.Unlock()

	rec, cached := c.cache.appRelease()
	if mode == Force || c.stale(cached, rec.CheckedAt) {
		next, err := c.fetchRelease(ctx, rec)
		if err != nil {
			return statusFor(currentVersion, rec), err
		}
		c.cache.setAppRelease(next)
		rec = next
	}
	return statusFor(currentVersion, rec), nil
}

func (c *Checker) fetchRelease(ctx context.Context, prev releaseRecord) (releaseRecord, error) {
	rel, etag, notModified, err := c.source.LatestRelease(ctx, releaseOwner, releaseRepo, prev.ETag)
	now := c.now()
	switch {
	case errors.Is(err, remote.ErrNotFound):
		return releaseRecord{CheckedAt: now}, nil
	case err != nil:
		return releaseRecord{}, err
	case notModified:
		prev.CheckedAt = now
		if etag != "" {
			prev.ETag = etag
		}
		return prev, nil
	}
	next := releaseRecord{ETag: etag, CheckedAt: now}
	// Only a "v<semver>" tag is an app release, and its link must stay on the
	// release pages; anything else is remembered as "no usable release".
	if strings.HasPrefix(rel.TagName, "v") && ValidReleaseURL(rel.HTMLURL) {
		if _, ok := ParseSemver(rel.TagName); ok {
			next.TagName = rel.TagName
			next.HTMLURL = rel.HTMLURL
			next.PublishedAt = rel.PublishedAt
		}
	}
	return next, nil
}

func statusFor(currentVersion string, rec releaseRecord) ReleaseStatus {
	st := ReleaseStatus{
		CurrentVersion: currentVersion,
		CheckedAt:      rec.CheckedAt,
	}
	current, currentOK := ParseSemver(currentVersion)
	st.IsDev = !currentOK
	// The cache file is re-checked too: it is plain JSON on disk, and the link
	// ends up in an <a href> in server mode.
	latest, latestOK := ParseSemver(rec.TagName)
	if !latestOK || !strings.HasPrefix(rec.TagName, "v") || !ValidReleaseURL(rec.HTMLURL) {
		return st
	}
	st.LatestVersion = latest.String()
	st.ReleaseURL = rec.HTMLURL
	st.PublishedAt = rec.PublishedAt
	st.UpdateAvailable = currentOK && CompareSemver(latest, current) > 0
	return st
}

// stale reports whether a cached answer needs asking again. A CheckedAt in the
// future means the clock moved back, so it counts as stale too.
func (c *Checker) stale(cached bool, checkedAt time.Time) bool {
	age := c.now().Sub(checkedAt)
	return !cached || age < 0 || age >= CacheTTL
}

// LibraryHead is the latest commit on a library's default branch.
type LibraryHead struct {
	// Commit is empty when the repository has no commits or does not exist.
	Commit    string
	Date      time.Time
	CheckedAt time.Time
}

// LibraryHeads reports the latest commit for each "github.com/<owner>/<repo>"
// source, under the same Mode and cache rules as releases. Sources that could
// not be checked are left out, with the first error returned.
func (c *Checker) LibraryHeads(ctx context.Context, sources []string, mode Mode) (map[string]LibraryHead, error) {
	out := make(map[string]LibraryHead, len(sources))
	if mode != CachedOnly {
		c.libraryMu.Lock()
		defer c.libraryMu.Unlock()
	}
	var firstErr error
	seen := make(map[string]bool, len(sources))
	for _, source := range sources {
		owner, repo, ok := remote.ParseGitHubSource(source)
		if !ok {
			continue
		}
		key := remote.SourceFor(owner, repo)
		if seen[key] {
			continue // several libraries from one repository share one request
		}
		seen[key] = true
		rec, known, err := c.libraryHead(ctx, owner, repo, mode)
		if err != nil && firstErr == nil {
			firstErr = fmt.Errorf("%s: %w", key, err)
		}
		if known {
			out[key] = LibraryHead{Commit: rec.Commit, Date: rec.Date, CheckedAt: rec.CheckedAt}
		}
	}
	return out, firstErr
}

// libraryHead answers for one repository. When GitHub does not, it still returns what the cache knows,
// with the error.
func (c *Checker) libraryHead(ctx context.Context, owner, repo string, mode Mode) (rec headRecord, known bool, err error) {
	key := remote.SourceFor(owner, repo)
	rec, known = c.cache.libraryHead(key)
	// The cache file is plain JSON on disk and its commit ends up in URLs.
	if rec.Commit != "" && !remote.ValidCommitSHA(rec.Commit) {
		rec, known = headRecord{}, false
	}
	if mode == Force || (mode == Auto && c.stale(known, rec.CheckedAt)) {
		next, err := c.fetchHead(ctx, owner, repo, rec)
		if err != nil {
			return rec, known, err
		}
		c.cache.setLibraryHead(key, next)
		return next, true, nil
	}
	return rec, known, nil
}

// RecordLibraryHead stores a library's latest commit that the caller has just read
// from GitHub, such as the commit a download is about to install. Without it a
// cached head from before that read would differ from the installed commit and be
// offered as an update, which would in fact move the library backwards.
func (c *Checker) RecordLibraryHead(source string, commit remote.Commit) {
	owner, repo, ok := remote.ParseGitHubSource(source)
	if !ok || !remote.ValidCommitSHA(commit.SHA) {
		return
	}
	c.libraryMu.Lock()
	defer c.libraryMu.Unlock()
	c.cache.setLibraryHead(remote.SourceFor(owner, repo), headRecord{Commit: commit.SHA, Date: commit.Date, CheckedAt: c.now()})
}

func (c *Checker) fetchHead(ctx context.Context, owner, repo string, prev headRecord) (headRecord, error) {
	commit, etag, notModified, err := c.source.LatestCommit(ctx, owner, repo, prev.ETag)
	now := c.now()
	switch {
	case errors.Is(err, remote.ErrNotFound):
		return headRecord{CheckedAt: now}, nil
	case err != nil:
		return headRecord{}, err
	case notModified:
		prev.CheckedAt = now
		if etag != "" {
			prev.ETag = etag
		}
		return prev, nil
	}
	return headRecord{Commit: commit.SHA, Date: commit.Date, ETag: etag, CheckedAt: now}, nil
}
