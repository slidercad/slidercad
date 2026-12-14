package server

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/watcher"
)

// An AI agent or a person edits the files of a read-only library directly, and SliderCAD
// replaces that library when it updates. readOnlyChanges gathers the files that appear or change
// inside such a library and reports them once per burst, so the app can offer to move them.

const (
	// readOnlyChangeDebounce is how long a library must stay quiet before its changes are
	// reported. It spans the several writes an editor or agent makes for one file, and a run of files.
	readOnlyChangeDebounce = 1500 * time.Millisecond
	// maxReportedChanges bounds the files one event lists; the total is always reported.
	maxReportedChanges = 50
)

// Kinds of change a read-only library event reports.
const (
	changeAdded    = "added"
	changeModified = "modified"
)

// readOnlyChange is one file in a "readonly-library-changed" event.
type readOnlyChange struct {
	// Path is relative to the library root, with forward slashes.
	Path string `json:"path"`
	// Change is changeAdded or changeModified.
	Change string `json:"change"`
}

// readOnlyChangeEvent is the payload of the "readonly-library-changed" SSE event: one per
// library per burst of changes.
type readOnlyChangeEvent struct {
	LibraryID   string           `json:"library_id"`
	LibraryName string           `json:"library_name"`
	Files       []readOnlyChange `json:"files"`
	// Total counts every changed file, which may be more than Files lists.
	Total int `json:"total"`
}

type pendingLibraryChanges struct {
	libraryID string
	changes   map[string]string // relative path -> change
	timer     *time.Timer
}

// quietRoot is a library folder whose changes are SliderCAD's own, and so not reported.
type quietRoot struct {
	root string
	// holds counts the changes in progress; until is when the last one ended and its late
	// filesystem events are still expected.
	holds int
	until time.Time
}

type readOnlyChanges struct {
	debounce time.Duration
	// libraries reads the configured libraries when a change arrives or is about to be reported.
	libraries func() []config.Library
	emit      func(readOnlyChangeEvent)

	mu      sync.Mutex
	pending map[string]*pendingLibraryChanges // by library root
	quiet   []*quietRoot
	closed  bool
}

func newReadOnlyChanges(debounce time.Duration, libraries func() []config.Library, emit func(readOnlyChangeEvent)) *readOnlyChanges {
	return &readOnlyChanges{
		debounce:  debounce,
		libraries: libraries,
		emit:      emit,
		pending:   make(map[string]*pendingLibraryChanges),
	}
}

// readOnlyLibraryHolding finds the read-only library that holds path (the innermost if libraries
// nest) and path's slash-separated location inside it.
func readOnlyLibraryHolding(libs []config.Library, path string) (config.Library, string, bool) {
	var best config.Library
	bestRel := ""
	found := false
	for _, lib := range libs {
		if !lib.ReadOnly || lib.Path == "" {
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(lib.Path), filepath.Clean(path))
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		if !found || len(lib.Path) > len(best.Path) {
			best, bestRel, found = lib, filepath.ToSlash(rel), true
		}
	}
	return best, bestRel, found
}

// record notes a file change; it reports nothing until the library has been quiet for the debounce.
func (c *readOnlyChanges) record(change watcher.FileChange) {
	lib, rel, ok := readOnlyLibraryHolding(c.libraries(), change.Path)
	if !ok {
		return
	}
	kind := changeModified
	if change.Added {
		kind = changeAdded
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed || c.isQuietLocked(lib.Path) {
		return
	}
	p := c.pending[lib.Path]
	if p == nil {
		p = &pendingLibraryChanges{libraryID: lib.ID, changes: make(map[string]string)}
		c.pending[lib.Path] = p
	}
	// A file added and then edited within the burst is still one the library did not have.
	if p.changes[rel] != changeAdded {
		p.changes[rel] = kind
	}
	if p.timer != nil {
		p.timer.Stop()
	}
	root := lib.Path
	p.timer = time.AfterFunc(c.debounce, func() { c.flush(root, p) })
}

func (c *readOnlyChanges) flush(root string, p *pendingLibraryChanges) {
	c.mu.Lock()
	if c.closed || c.pending[root] != p {
		c.mu.Unlock()
		return
	}
	delete(c.pending, root)
	c.mu.Unlock()

	// The library may have been removed or unlocked while the burst settled.
	var lib config.Library
	found := false
	for _, l := range c.libraries() {
		if l.ID == p.libraryID && l.ReadOnly && config.SamePath(l.Path, root) {
			lib, found = l, true
		}
	}
	if !found {
		return
	}
	files := foldPresetSidecars(p.changes)
	if len(files) == 0 {
		return
	}
	total := len(files)
	if len(files) > maxReportedChanges {
		files = files[:maxReportedChanges]
	}
	c.emit(readOnlyChangeEvent{LibraryID: lib.ID, LibraryName: lib.Name, Files: files, Total: total})
}

// foldPresetSidecars lists the changes by path, leaving out a presets file whose model is
// in the same burst: it is part of that model, not another file to mention.
func foldPresetSidecars(changes map[string]string) []readOnlyChange {
	files := make([]readOnlyChange, 0, len(changes))
	for rel, kind := range changes {
		if model, ok := sidecarModel(rel); ok {
			if _, listed := changes[model]; listed {
				continue
			}
		}
		files = append(files, readOnlyChange{Path: rel, Change: kind})
	}
	sort.Slice(files, func(i, j int) bool { return files[i].Path < files[j].Path })
	return files
}

// sidecarModel names the model file a presets file belongs to (docs/MODEL_CONTRACT.md, file
// scoping): <dir>/presets.json for <dir>/<dir>.py, and <dir>/<stem>.presets.json for <dir>/<stem>.py.
func sidecarModel(rel string) (string, bool) {
	dir, name := filepath.ToSlash(filepath.Dir(rel)), filepath.Base(rel)
	if dir == "." {
		dir = ""
	}
	join := func(stem string) string {
		if dir == "" {
			return stem + ".py"
		}
		return dir + "/" + stem + ".py"
	}
	switch {
	case name == "presets.json":
		if dir == "" {
			return "", false
		}
		return join(filepath.Base(dir)), true
	case strings.HasSuffix(name, ".presets.json"):
		return join(strings.TrimSuffix(name, ".presets.json")), true
	}
	return "", false
}

// hold stops reporting changes inside root, for the library changes SliderCAD makes there
// (an install or an update). Call the returned function when the change is over; events that
// are still on their way then are covered by one more debounce.
func (c *readOnlyChanges) hold(root string) (release func()) {
	c.mu.Lock()
	defer c.mu.Unlock()
	q := c.quietRootLocked(root)
	q.holds++
	if p := c.pending[root]; p != nil {
		if p.timer != nil {
			p.timer.Stop()
		}
		delete(c.pending, root)
	}
	var once sync.Once
	return func() {
		once.Do(func() {
			c.mu.Lock()
			defer c.mu.Unlock()
			q.holds--
			q.until = time.Now().Add(c.debounce)
		})
	}
}

func (c *readOnlyChanges) quietRootLocked(root string) *quietRoot {
	for _, q := range c.quiet {
		if config.SamePath(q.root, root) {
			return q
		}
	}
	q := &quietRoot{root: root}
	c.quiet = append(c.quiet, q)
	return q
}

func (c *readOnlyChanges) isQuietLocked(root string) bool {
	now := time.Now()
	for _, q := range c.quiet {
		if config.SamePath(q.root, root) && (q.holds > 0 || now.Before(q.until)) {
			return true
		}
	}
	return false
}

// stop drops what is waiting to be reported.
func (c *readOnlyChanges) stop() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	for root, p := range c.pending {
		if p.timer != nil {
			p.timer.Stop()
		}
		delete(c.pending, root)
	}
}
