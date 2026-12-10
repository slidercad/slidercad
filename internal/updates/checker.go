package updates

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/remote"
)

const (
	// CacheTTL is how long a release answer is reused before asking GitHub again.
	CacheTTL = 6 * time.Hour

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

// ReleaseSource is the GitHub call a Checker needs; *remote.GitHub implements it.
type ReleaseSource interface {
	LatestRelease(ctx context.Context, owner, repo, etag string) (remote.Release, string, bool, error)
}

// ReleaseStatus compares the running build with the latest published release.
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
	source ReleaseSource
	now    func() time.Time
	// checkMu serializes checks, so concurrent callers share one request.
	checkMu sync.Mutex
}

// NewChecker returns a Checker caching at cachePath (memory only when empty).
func NewChecker(cachePath string, source ReleaseSource) *Checker {
	return &Checker{cache: &cache{path: cachePath}, source: source, now: time.Now}
}

// LatestRelease reports the latest release against currentVersion. When a
// network check fails it still returns what the cache knows, with the error.
func (c *Checker) LatestRelease(ctx context.Context, currentVersion string, mode Mode) (ReleaseStatus, error) {
	c.checkMu.Lock()
	defer c.checkMu.Unlock()

	rec, cached := c.cache.appRelease()
	stale := !cached || c.now().Sub(rec.CheckedAt) >= CacheTTL
	if mode == Force || (mode == Auto && stale) {
		next, err := c.fetch(ctx, rec)
		if err != nil {
			return statusFor(currentVersion, rec), err
		}
		c.cache.setAppRelease(next)
		rec = next
	}
	return statusFor(currentVersion, rec), nil
}

func (c *Checker) fetch(ctx context.Context, prev releaseRecord) (releaseRecord, error) {
	rel, etag, notModified, err := c.source.LatestRelease(ctx, releaseOwner, releaseRepo, prev.ETag)
	now := c.now()
	switch {
	case errors.Is(err, remote.ErrNotFound):
		return releaseRecord{CheckedAt: now}, nil
	case err != nil:
		return releaseRecord{}, err
	case notModified:
		prev.CheckedAt = now
		return prev, nil
	}
	next := releaseRecord{ETag: etag, CheckedAt: now}
	// Only a "v<semver>" tag is an app release, and its link must stay on the
	// release pages; anything else is remembered as "no usable release".
	if strings.HasPrefix(rel.TagName, "v") && strings.HasPrefix(rel.HTMLURL, ReleasePagePrefix) {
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
	latest, latestOK := ParseSemver(rec.TagName)
	if !latestOK {
		return st
	}
	st.LatestVersion = latest.String()
	st.ReleaseURL = rec.HTMLURL
	st.PublishedAt = rec.PublishedAt
	st.UpdateAvailable = currentOK && CompareSemver(latest, current) > 0
	return st
}
