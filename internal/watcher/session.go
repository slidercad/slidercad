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

// watchSession is one watch over a fixed set of folders, from Watch until Stop or the next Watch.
type watchSession struct {
	watcher        *Watcher
	roots          []string
	userPresetsDir string
	fsw            *fsnotify.Watcher
	stopCh         chan struct{}
	stopped        bool // guarded by Watcher.mu
	loopWG         sync.WaitGroup
	inFlight       sync.WaitGroup

	// The rest is the event loop's own once it runs.

	watchedDirs map[string]bool
	// known holds the tracked files that exist, so a write to one is an edit and a create of any
	// other is an addition.
	known    map[string]bool
	onFile   func(FileChange)
	pyChange debounced
	presets  debounced
	readmes  debounced
}

// debounced reports the last of a burst of changes, once they have stopped for a short while.
type debounced struct {
	timer  *time.Timer
	report func(path string)
}

func (d *debounced) schedule(path string) {
	d.cancel()
	d.timer = time.AfterFunc(250*time.Millisecond, func() { d.report(path) })
}

func (d *debounced) cancel() {
	if d.timer != nil {
		d.timer.Stop()
	}
}

// run calls fn unless the session has ended, and makes Stop wait for it.
func (s *watchSession) run(fn func()) {
	s.watcher.mu.Lock()
	live := s.watcher.session == s && !s.stopped
	if live {
		s.inFlight.Add(1)
	}
	s.watcher.mu.Unlock()
	if live {
		defer s.inFlight.Done()
		fn()
	}
}

// callback returns a debounced call of fn, which may be nil.
func (s *watchSession) callback(fn func(path string)) debounced {
	return debounced{report: func(path string) {
		if fn != nil {
			s.run(func() { fn(path) })
		}
	}}
}

func (s *watchSession) reportFile(path string, added bool) {
	if s.onFile != nil {
		s.run(func() { s.onFile(FileChange{Path: path, Added: added}) })
	}
}

// wait returns once the event loop and any callback still running have finished.
func (s *watchSession) wait() {
	s.loopWG.Wait()
	s.inFlight.Wait()
}

// loop turns filesystem events into callbacks until the session ends.
func (s *watchSession) loop() {
	defer s.loopWG.Done()
	defer func() {
		s.pyChange.cancel()
		s.presets.cancel()
		s.readmes.cancel()
	}()
	for {
		select {
		case <-s.stopCh:
			return
		case event, ok := <-s.fsw.Events:
			if !ok {
				return
			}
			s.handle(event)
		case err, ok := <-s.fsw.Errors:
			if !ok {
				return
			}
			log.Printf("watcher error: %v", err)
		}
	}
}

func (s *watchSession) handle(event fsnotify.Event) {
	path := filepath.Clean(event.Name)
	created := event.Has(fsnotify.Create)
	gone := event.Has(fsnotify.Remove) || event.Has(fsnotify.Rename)
	switch {
	case isInside(path, s.userPresetsDir):
		// The user presets folder holds no models, so none of the rules for libraries apply to it.
		if event.Op != fsnotify.Chmod {
			s.handleUserPreset(path, created)
		}
	case created && isDir(path):
		s.addFolder(path)
	case gone && s.watchedDirs[path]:
		s.dropFolder(path)
	case created || gone || event.Has(fsnotify.Write):
		s.handleFile(path, gone)
	}
}

func (s *watchSession) handleUserPreset(path string, created bool) {
	if isDir(path) {
		// A library's first user preset creates its folder, with the file already in it.
		if created && s.watchUserPresets(path) {
			s.presets.schedule(path)
		}
	} else if isUserPresetFilename(filepath.Base(path)) {
		s.presets.schedule(path)
	}
}

// addFolder watches a folder that was created or moved in. The files that arrive with it are additions.
func (s *watchSession) addFolder(dir string) {
	if isSkippedDir(filepath.Base(dir)) {
		return
	}
	hasPy, hasPreset := s.watchTree(dir, func(path string) {
		if !s.known[path] {
			s.known[path] = true
			s.reportFile(path, true)
		}
	})
	if hasPy {
		s.pyChange.schedule(dir)
	}
	if hasPreset {
		s.presets.schedule(dir)
	}
}

// dropFolder forgets a watched folder that was removed or renamed, with everything in it.
func (s *watchSession) dropFolder(dir string) {
	for watched := range s.watchedDirs {
		if watched == dir || isInside(watched, dir) {
			delete(s.watchedDirs, watched)
		}
	}
	for file := range s.known {
		if isInside(file, dir) {
			delete(s.known, file)
		}
	}
	s.pyChange.schedule(dir)
}

func (s *watchSession) handleFile(path string, gone bool) {
	name := filepath.Base(path)
	if isTrackedFile(name) {
		if gone {
			delete(s.known, path)
		} else {
			s.reportFile(path, !s.known[path])
			s.known[path] = true
		}
	}
	switch {
	case reloadsModels(name):
		s.pyChange.schedule(path)
	case isPresetFilename(name):
		s.presets.schedule(path)
	case name == readme.FileName:
		s.readmes.schedule(path)
	}
}

// watchTree watches dir and every folder below it, calling visit with each tracked file found. It
// reports whether there is a file in them that reloads models, and a presets file.
func (s *watchSession) watchTree(dir string, visit func(path string)) (hasPy, hasPreset bool) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return nil
		}
		name := d.Name()
		if d.IsDir() {
			if path != dir && isSkippedDir(name) {
				return filepath.SkipDir
			}
			if !s.watchedDirs[path] && s.fsw.Add(path) == nil {
				s.watchedDirs[path] = true
			}
			return nil
		}
		if reloadsModels(name) {
			hasPy = true
		} else if isPresetFilename(name) {
			hasPreset = true
		}
		if isTrackedFile(name) {
			visit(path)
		}
		return nil
	})
	return hasPy, hasPreset
}

// watchUserPresets watches dir, in the user presets folder, and every folder below it. It reports
// whether there is a presets file in them.
func (s *watchSession) watchUserPresets(dir string) (hasPreset bool) {
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, walkErr error) error {
		switch {
		case walkErr != nil:
		case d.IsDir():
			if err := s.fsw.Add(path); err != nil {
				log.Printf("Not watching user presets in %s: %v", path, err)
			}
		case isUserPresetFilename(d.Name()):
			hasPreset = true
		}
		return nil
	})
	return hasPreset
}

func isDir(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}

func isInside(path, dir string) bool {
	return dir != "" && strings.HasPrefix(path, dir+string(os.PathSeparator))
}
