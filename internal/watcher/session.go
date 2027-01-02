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
	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/readme"
)

// watchSession is one watch over a fixed set of folders, from Watch until Stop or the next Watch.
type watchSession struct {
	watcher           *Watcher
	roots             []string
	userPresetsDir    string
	userVariablesPath string
	userVariablesDir  string
	fsw               *fsnotify.Watcher
	stopCh            chan struct{}
	stopped           bool // guarded by Watcher.mu
	rootLost          bool // guarded by Watcher.mu; set once one of roots was removed or renamed
	loopWG            sync.WaitGroup
	inFlight          sync.WaitGroup

	// The rest is the event loop's own once it runs.

	watchedDirs map[string]bool
	// known holds the tracked files that exist, so a write to one is an edit and a create of any
	// other is an addition.
	known     map[string]bool
	onFile    func(FileChange)
	exportDir func() string // may be nil
	sources   debounced
	presets   debounced
	variables debounced
	readmes   debounced
	folders   debounced
}

// debounced reports a burst of changes once, when they have stopped for a short while: with their path, or
// "" when they have several.
type debounced struct {
	timer  *time.Timer
	path   string
	report func(path string)
}

func (d *debounced) schedule(path string) {
	if d.timer != nil && d.timer.Stop() && path != d.path {
		path = ""
	}
	d.path = path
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
		s.sources.cancel()
		s.presets.cancel()
		s.variables.cancel()
		s.readmes.cancel()
		s.folders.cancel()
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
	case s.isVariablesFile(path):
		if event.Op != fsnotify.Chmod {
			s.variables.schedule(path)
		}
	case isInside(path, s.userPresetsDir):
		// The user presets folder holds no models, so none of the rules for libraries apply to it.
		if event.Op != fsnotify.Chmod {
			s.handleUserPreset(path, created)
		}
	case s.isOtherConfigDirEvent(path):
		// Watching the config directory for variables.json also surfaces events for sibling files
		// such as config.json or atomic temp files; ignore them unless they lie inside a library root.
		return
	case created && isDir(path):
		s.addFolder(path)
	case gone && s.watchedDirs[path]:
		s.dropFolder(path)
	case created || gone || event.Has(fsnotify.Write):
		s.handleFile(path, gone)
	}
}

func (s *watchSession) isVariablesFile(path string) bool {
	key := fsutil.PathKey(path)
	if s.userVariablesPath != "" && key == fsutil.PathKey(s.userVariablesPath) {
		return true
	}
	for _, root := range s.roots {
		if key == fsutil.PathKey(filepath.Join(root, "variables.json")) {
			return true
		}
	}
	return false
}

func (s *watchSession) isOtherConfigDirEvent(path string) bool {
	if s.userVariablesDir == "" {
		return false
	}
	if fsutil.PathKey(filepath.Dir(path)) != fsutil.PathKey(s.userVariablesDir) {
		return false
	}
	return !s.inAnyRoot(path)
}

func (s *watchSession) inAnyRoot(path string) bool {
	key := fsutil.PathKey(path)
	for _, root := range s.roots {
		if key == fsutil.PathKey(root) || isInside(path, root) {
			return true
		}
	}
	return false
}

func (s *watchSession) handleUserPreset(path string, created bool) {
	switch {
	case isDir(path):
		// A library's first user preset creates its folder, with the file already in it.
		if created && s.watchUserPresets(path) {
			s.presets.schedule(path)
		}
	case s.watchedDirs[path]:
		s.forgetFolder(path)
		s.presets.schedule(path)
	case isUserPresetFilename(filepath.Base(path)):
		s.presets.schedule(path)
	}
}

// addFolder watches a folder that was created or moved in. The files that arrive with it are additions.
func (s *watchSession) addFolder(dir string) {
	if isSkippedDir(filepath.Base(dir)) {
		return
	}
	reloads := false
	s.watchTree(dir, func(path string) {
		name := filepath.Base(path)
		if isTrackedFile(name) && !s.known[path] {
			s.known[path] = true
			s.reportFile(path, true)
		}
		reloads = reloads || s.reloadsModels(path)
		s.scheduleFor(path, dir)
	})
	if !reloads {
		s.folders.schedule(dir)
	}
}

// dropFolder forgets a watched folder that was removed or renamed, with everything in it.
func (s *watchSession) dropFolder(dir string) {
	if slices.Contains(s.roots, dir) {
		s.watcher.mu.Lock()
		s.rootLost = true
		s.watcher.mu.Unlock()
	}
	s.forgetFolder(dir)
	s.sources.schedule(dir)
	s.readmes.schedule(dir)
}

func (s *watchSession) forgetFolder(dir string) {
	for watched := range s.watchedDirs {
		if watched == dir || isInside(watched, dir) {
			// On Linux the watch of a folder in one that moved goes along with it, and keeps the old path.
			_ = s.fsw.Remove(watched)
			delete(s.watchedDirs, watched)
		}
	}
	for file := range s.known {
		if isInside(file, dir) {
			delete(s.known, file)
		}
	}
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
	s.scheduleFor(path, path)
}

// scheduleFor schedules the report that a change to file calls for, with reported as its path.
func (s *watchSession) scheduleFor(file, reported string) {
	name := filepath.Base(file)
	switch {
	case s.reloadsModels(file):
		s.sources.schedule(reported)
	case isPresetFilename(name):
		s.presets.schedule(reported)
	case name == readme.FileName:
		s.readmes.schedule(reported)
	}
}

func (s *watchSession) reloadsModels(file string) bool {
	if !reloadsModels(filepath.Base(file)) {
		return false
	}
	return strings.HasSuffix(file, ".py") || s.exportDir == nil || !isInside(file, filepath.Clean(s.exportDir()))
}

// watchTree watches dir and every folder below it, calling visit with each file found.
func (s *watchSession) watchTree(dir string, visit func(path string)) {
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
		visit(path)
		return nil
	})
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
			} else if path != s.userPresetsDir {
				s.watchedDirs[path] = true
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
