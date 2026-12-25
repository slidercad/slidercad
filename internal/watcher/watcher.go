package watcher

import (
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/fsnotify/fsnotify"
)

var skipDirs = map[string]bool{
	".git":          true,
	".venv":         true,
	"venv":          true,
	"__pycache__":   true,
	"node_modules":  true,
	".mypy_cache":   true,
	".pytest_cache": true,
	".ruff_cache":   true,
	"dist":          true,
	"build":         true,
	"exports":       true,
}

// FileChange says a model or presets file appeared or changed on disk.
type FileChange struct {
	Path string
	// Added is true for a file that did not exist when watching began or since it was last
	// removed, and false for an edit to one that did.
	Added bool
}

// Watcher monitors one or more library roots recursively for .py, presets.json, and *.presets.json changes.
type Watcher struct {
	mu             sync.Mutex
	session        *watchSession
	userPresetsDir string
	onPyChange     func(path string)
	onPresetChange func(path string)
	onFileChange   func(FileChange)
	onReadmeChange func(path string)
}

func New(onPyChange, onPresetChange func(path string)) *Watcher {
	return &Watcher{
		onPyChange:     onPyChange,
		onPresetChange: onPresetChange,
	}
}

// OnFileChange registers fn to hear of every model or presets file that is created or written,
// as it happens (the other callbacks wait out a short quiet period first). Call it before Watch.
// fn runs on the watcher's event loop, so it must return quickly.
func (w *Watcher) OnFileChange(fn func(FileChange)) {
	w.mu.Lock()
	w.onFileChange = fn
	w.mu.Unlock()
}

// OnReadmeChange registers fn to hear, after a short quiet period, that a
// README.md was written, created or removed. Call it before Watch.
func (w *Watcher) OnReadmeChange(fn func(path string)) {
	w.mu.Lock()
	w.onReadmeChange = fn
	w.mu.Unlock()
}

// IncludeUserPresets also watches dir, the folder of the user's own preset files, whenever libraries
// are watched. Every .json file in it is a presets file, whatever its name. Call it before Watch.
func (w *Watcher) IncludeUserPresets(dir string) {
	w.mu.Lock()
	w.userPresetsDir = filepath.Clean(dir)
	w.mu.Unlock()
}

func isSkippedDir(name string) bool {
	return skipDirs[name] || strings.HasPrefix(name, ".")
}

func isPresetFilename(name string) bool {
	if name == "presets.json" {
		return true
	}
	return strings.HasSuffix(name, ".presets.json") && len(name) > len(".presets.json") && !strings.HasPrefix(name, ".")
}

func isManifestFilename(name string) bool {
	return name == "library.json"
}

// isEditorTempFile spots the scratch files editors keep beside the file being saved
// (Emacs's .#x.py lock and #x.py# autosave, a backup x.py~), which are never the user's work.
func isEditorTempFile(name string) bool {
	return strings.HasPrefix(name, ".") || strings.HasPrefix(name, "#") || strings.HasSuffix(name, "~")
}

// isTrackedFile reports whether a file is one whose changes OnFileChange reports.
func isTrackedFile(name string) bool {
	return (strings.HasSuffix(name, ".py") || isPresetFilename(name)) && !isEditorTempFile(name)
}

func isUserPresetFilename(name string) bool {
	return strings.HasSuffix(name, ".json") && !isEditorTempFile(name)
}

// Watch watches every available folder in roots, replacing any earlier watch. Asked for the roots
// it already watches, it keeps that watch: replacing it would miss changes made in between.
func (w *Watcher) Watch(roots []string) error {
	cleanRoots := make([]string, 0, len(roots))
	seen := make(map[string]struct{}, len(roots))
	for _, r := range roots {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		clean := filepath.Clean(r)
		if _, dup := seen[clean]; dup {
			continue
		}
		st, err := os.Stat(clean)
		if err != nil || !st.IsDir() {
			log.Printf("Skipping watch on unavailable library root: %s", clean)
			continue
		}
		seen[clean] = struct{}{}
		cleanRoots = append(cleanRoots, clean)
	}

	w.mu.Lock()
	current, userPresetsDir := w.session, w.userPresetsDir
	unchanged := current != nil && !current.stopped && slices.Equal(current.roots, cleanRoots)
	w.mu.Unlock()
	if unchanged {
		return nil
	}
	w.Stop()

	if len(cleanRoots) == 0 {
		return nil
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}

	watchedDirs := make(map[string]bool)
	known := make(map[string]bool)
	for _, root := range cleanRoots {
		addDirRecursive(fsw, root, root, watchedDirs, func(p string) { known[p] = true })
	}

	stopCh := make(chan struct{})
	sess := &watchSession{
		roots:  cleanRoots,
		fsw:    fsw,
		stopCh: stopCh,
	}

	if userPresetsDir != "" {
		addUserPresetsDir(fsw, userPresetsDir)
	}

	w.mu.Lock()
	onFile := w.onFileChange
	onReadme := w.onReadmeChange
	prev := w.session
	if prev != nil {
		w.stopSessionLocked(prev)
	}
	w.session = sess
	sess.loopWG.Add(1)
	w.mu.Unlock()

	if prev != nil {
		prev.loopWG.Wait()
		prev.inFlight.Wait()
	}

	go w.loop(sess, fsw, stopCh, userPresetsDir, watchedDirs, known, onFile, onReadme)
	log.Printf("Watching %d library root(s) for changes: %s", len(cleanRoots), strings.Join(cleanRoots, ", "))
	return nil
}

func (w *Watcher) stopSessionLocked(sess *watchSession) {
	if sess == nil || sess.stopped {
		return
	}
	sess.stopped = true
	if sess.stopCh != nil {
		close(sess.stopCh)
	}
	if sess.fsw != nil {
		_ = sess.fsw.Close()
	}
}

// Stop tears down the active watcher and waits until its event loop and any in-flight callbacks finish.
func (w *Watcher) Stop() {
	w.mu.Lock()
	sess := w.session
	w.session = nil
	w.stopSessionLocked(sess)
	w.mu.Unlock()

	if sess != nil {
		sess.loopWG.Wait()
		sess.inFlight.Wait()
	}
}
