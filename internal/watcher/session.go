package watcher

import (
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/fsnotify/fsnotify"
	"github.com/slidercad/slidercad/internal/readme"
)

type watchSession struct {
	roots    []string
	fsw      *fsnotify.Watcher
	stopCh   chan struct{}
	stopped  bool
	loopWG   sync.WaitGroup
	inFlight sync.WaitGroup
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

func isInside(path, dir string) bool {
	return dir != "" && strings.HasPrefix(path, dir+string(os.PathSeparator))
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
