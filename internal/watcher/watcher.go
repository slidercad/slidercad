package watcher

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/slidercad/slidercad/internal/readme"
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

type watchSession struct {
	roots    []string
	fsw      *fsnotify.Watcher
	stopCh   chan struct{}
	stopped  bool
	loopWG   sync.WaitGroup
	inFlight sync.WaitGroup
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

// addDirRecursive watches targetDir and every folder below it, calling visit with each tracked file found.
func addDirRecursive(fsw *fsnotify.Watcher, rootDir, targetDir string, watchedDirs map[string]bool, visit func(path string)) (hasPy bool, hasPreset bool) {
	_ = filepath.WalkDir(targetDir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		if d.IsDir() {
			name := d.Name()
			if path != rootDir && isSkippedDir(name) {
				return filepath.SkipDir
			}
			clean := filepath.Clean(path)
			if !watchedDirs[clean] {
				if err := fsw.Add(clean); err == nil {
					watchedDirs[clean] = true
				}
			}
			return nil
		}
		name := d.Name()
		if strings.HasSuffix(name, ".py") || isManifestFilename(name) {
			hasPy = true
		} else if isPresetFilename(name) {
			hasPreset = true
		}
		if visit != nil && isTrackedFile(name) {
			visit(filepath.Clean(path))
		}
		return nil
	})
	return hasPy, hasPreset
}

// addUserPresetsDir watches dir, in the user presets folder, and every folder below it. It reports
// whether there is a presets file in them.
func addUserPresetsDir(fsw *fsnotify.Watcher, dir string) (hasPreset bool) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		switch {
		case walkErr != nil:
		case d.IsDir():
			if err := fsw.Add(path); err != nil {
				log.Printf("Not watching user presets in %s: %v", path, err)
			}
		case isUserPresetFilename(d.Name()):
			hasPreset = true
		}
		return nil
	})
	return hasPreset
}

func isUserPresetFilename(name string) bool {
	return strings.HasSuffix(name, ".json") && !isEditorTempFile(name)
}

func isInside(path, dir string) bool {
	return dir != "" && strings.HasPrefix(path, dir+string(os.PathSeparator))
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

// loop turns filesystem events into callbacks until the session ends. known holds the tracked
// files that exist, so a write to one is an edit and a create of any other is an addition.
func (w *Watcher) loop(
	sess *watchSession,
	fsw *fsnotify.Watcher,
	stopCh chan struct{},
	userPresetsDir string,
	watchedDirs map[string]bool,
	known map[string]bool,
	onFile func(FileChange),
	onReadme func(path string),
) {
	var pyTimer *time.Timer
	var presetTimer *time.Timer
	var readmeTimer *time.Timer
	defer func() {
		for _, t := range []*time.Timer{pyTimer, presetTimer, readmeTimer} {
			if t != nil {
				t.Stop()
			}
		}
		sess.loopWG.Done()
	}()

	runCallback := func(fn func(string), p string) {
		if fn == nil {
			return
		}
		w.mu.Lock()
		if w.session != sess || sess.stopped {
			w.mu.Unlock()
			return
		}
		sess.inFlight.Add(1)
		w.mu.Unlock()
		defer sess.inFlight.Done()
		fn(p)
	}

	reportFile := func(p string, added bool) {
		if onFile == nil {
			return
		}
		w.mu.Lock()
		live := w.session == sess && !sess.stopped
		if live {
			sess.inFlight.Add(1)
		}
		w.mu.Unlock()
		if !live {
			return
		}
		defer sess.inFlight.Done()
		onFile(FileChange{Path: p, Added: added})
	}

	schedulePy := func(p string) {
		pathCopy := p
		if pyTimer != nil {
			pyTimer.Stop()
		}
		pyTimer = time.AfterFunc(250*time.Millisecond, func() {
			runCallback(w.onPyChange, pathCopy)
		})
	}
	schedulePreset := func(p string) {
		pathCopy := p
		if presetTimer != nil {
			presetTimer.Stop()
		}
		presetTimer = time.AfterFunc(250*time.Millisecond, func() {
			runCallback(w.onPresetChange, pathCopy)
		})
	}

	scheduleReadme := func(p string) {
		if readmeTimer != nil {
			readmeTimer.Stop()
		}
		readmeTimer = time.AfterFunc(250*time.Millisecond, func() {
			runCallback(onReadme, p)
		})
	}

	for {
		select {
		case <-stopCh:
			return

		case event, ok := <-fsw.Events:
			if !ok {
				return
			}
			cleanName := filepath.Clean(event.Name)

			// The user presets folder holds no models, so none of the rules for libraries apply to it.
			if isInside(cleanName, userPresetsDir) {
				if event.Op == fsnotify.Chmod {
					continue
				}
				if info, err := os.Stat(cleanName); err == nil && info.IsDir() {
					// A library's first user preset creates its folder, with the file already in it.
					if event.Has(fsnotify.Create) && addUserPresetsDir(fsw, cleanName) {
						schedulePreset(cleanName)
					}
				} else if isUserPresetFilename(filepath.Base(cleanName)) {
					schedulePreset(cleanName)
				}
				continue
			}

			// Recursively watch newly created or moved-in directories
			if event.Has(fsnotify.Create) {
				if info, err := os.Stat(cleanName); err == nil && info.IsDir() {
					base := filepath.Base(cleanName)
					if !isSkippedDir(base) {
						// Files that arrive with a moved-in folder are additions.
						hasPy, hasPreset := addDirRecursive(fsw, "", cleanName, watchedDirs, func(p string) {
							if !known[p] {
								known[p] = true
								reportFile(p, true)
							}
						})
						if hasPy {
							schedulePy(cleanName)
						}
						if hasPreset {
							schedulePreset(cleanName)
						}
					}
					continue
				}
			}

			// Detect removal/rename of a watched directory (e.g. moving/deleting a category folder)
			if event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
				if watchedDirs[cleanName] {
					prefix := cleanName + string(os.PathSeparator)
					for dir := range watchedDirs {
						if dir == cleanName || strings.HasPrefix(dir, prefix) {
							delete(watchedDirs, dir)
						}
					}
					for file := range known {
						if strings.HasPrefix(file, prefix) {
							delete(known, file)
						}
					}
					schedulePy(cleanName)
					continue
				}
			}

			if !event.Has(fsnotify.Write) && !event.Has(fsnotify.Create) && !event.Has(fsnotify.Remove) && !event.Has(fsnotify.Rename) {
				continue
			}

			name := filepath.Base(cleanName)
			if isTrackedFile(name) {
				if event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename) {
					delete(known, cleanName)
				} else {
					reportFile(cleanName, !known[cleanName])
					known[cleanName] = true
				}
			}
			if strings.HasSuffix(name, ".py") || isManifestFilename(name) {
				schedulePy(cleanName)
			} else if isPresetFilename(name) {
				schedulePreset(cleanName)
			} else if name == readme.FileName {
				scheduleReadme(cleanName)
			}

		case err, ok := <-fsw.Errors:
			if !ok {
				return
			}
			log.Printf("watcher error: %v", err)
		}
	}
}
