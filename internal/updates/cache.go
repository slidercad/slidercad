package updates

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
)

// CacheFileName is the cache's name inside SliderCAD's config folder.
const CacheFileName = "update-cache.json"

// releaseRecord is the last answer GitHub gave about SliderCAD's latest release.
// An empty TagName records that there was no usable release.
type releaseRecord struct {
	TagName     string    `json:"tag_name,omitempty"`
	HTMLURL     string    `json:"html_url,omitempty"`
	PublishedAt time.Time `json:"published_at,omitzero"`
	ETag        string    `json:"etag,omitempty"`
	CheckedAt   time.Time `json:"checked_at"`
}

// headRecord is the last answer GitHub gave about a library's default branch.
// An empty Commit records that the repository has no commits or does not exist.
type headRecord struct {
	Commit    string    `json:"commit,omitempty"`
	Date      time.Time `json:"date,omitzero"`
	ETag      string    `json:"etag,omitempty"`
	CheckedAt time.Time `json:"checked_at"`
}

type cacheFile struct {
	AppRelease *releaseRecord `json:"app_release,omitempty"`
	// Libraries is keyed by "github.com/<owner>/<repo>".
	Libraries map[string]headRecord `json:"libraries,omitempty"`
}

// cache is the only reader and writer of update-cache.json. Its mutex keeps
// concurrent checks from overwriting each other's entries. With an empty path
// it works in memory only.
type cache struct {
	mu     sync.Mutex
	path   string
	loaded bool
	data   cacheFile
}

// loadLocked reads the file once. A corrupt file is moved aside, never
// overwritten, and the cache starts empty: it only saves network requests.
func (c *cache) loadLocked() {
	if c.loaded {
		return
	}
	c.loaded = true
	if c.path == "" {
		return
	}
	raw, err := os.ReadFile(c.path)
	if err != nil {
		if !os.IsNotExist(err) {
			log.Printf("Update cache unreadable, ignoring: %v", err)
		}
		return
	}
	if err := json.Unmarshal(raw, &c.data); err != nil {
		c.data = cacheFile{}
		backup := fsutil.UniquePath(fmt.Sprintf("%s.corrupt.%s", c.path, time.Now().UTC().Format("20060102T150405Z")))
		if rerr := fsutil.RenameWithRetry(c.path, backup); rerr != nil {
			log.Printf("Update cache corrupt (%v); could not move it aside: %v", err, rerr)
		}
	}
}

func (c *cache) appRelease() (releaseRecord, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	if c.data.AppRelease == nil {
		return releaseRecord{}, false
	}
	return *c.data.AppRelease, true
}

func (c *cache) libraryHead(source string) (headRecord, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	rec, ok := c.data.Libraries[source]
	return rec, ok
}

// setAppRelease records rec. A failed write is logged rather than returned:
// the answer is still good, it just will not be remembered.
func (c *cache) setAppRelease(rec releaseRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	c.data.AppRelease = &rec
	c.saveLocked()
}

func (c *cache) setLibraryHead(source string, rec headRecord) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.loadLocked()
	if c.data.Libraries == nil {
		c.data.Libraries = make(map[string]headRecord)
	}
	c.data.Libraries[source] = rec
	c.saveLocked()
}

func (c *cache) saveLocked() {
	if c.path == "" {
		return
	}
	data, err := json.MarshalIndent(c.data, "", "  ")
	if err == nil {
		err = fsutil.WriteFileAtomic(c.path, append(data, '\n'), 0o644)
	}
	if err != nil {
		log.Printf("Update cache write failed: %v", err)
	}
}
