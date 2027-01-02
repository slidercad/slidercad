package watcher

import (
	"log"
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
	mu                sync.Mutex
	session           *watchSession
	userPresetsDir    string
	userVariablesPath string
	onSourceChange    func(path string)
	onPresetChange    func(path string)
	onVariablesChange func(path string)
	onFileChange      func(FileChange)
	onReadmeChange    func(path string)
	onFolderChange    func(path string)
	exportDir         func() string
}

// New returns a Watcher that calls onSourceChange and onPresetChange with the path that changed, or "" for
// several at once.
func New(onSourceChange, onPresetChange func(path string)) *Watcher {
	return &Watcher{
		onSourceChange: onSourceChange,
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

// OnFolderChange registers fn to hear, after a short quiet period, of a folder that appeared
// with no file in it that reloads models. A folder that is removed, or arrives with such files,
// is reported to onSourceChange instead. Call it before Watch.
func (w *Watcher) OnFolderChange(fn func(path string)) {
	w.mu.Lock()
	w.onFolderChange = fn
	w.mu.Unlock()
}

// IgnoreExports leaves out the files, other than Python's, in the folder that dir names at the time: SliderCAD
// writes them there, and no model reads them. Call it before Watch.
func (w *Watcher) IgnoreExports(dir func() string) {
	w.mu.Lock()
	w.exportDir = dir
	w.mu.Unlock()
}

// IncludeUserPresets also watches dir, the folder of the user's own preset files, whenever libraries
// are watched. Every .json file in it is a presets file, whatever its name. Call it before Watch.
func (w *Watcher) IncludeUserPresets(dir string) {
	w.mu.Lock()
	w.userPresetsDir = filepath.Clean(dir)
	w.mu.Unlock()
}

// IncludeUserVariables also watches path (e.g. <config>/variables.json) by watching its parent
// directory and filtering for events matching path, so atomic tmp+rename writes and creation
// from scratch are detected. Call it before Watch.
func (w *Watcher) IncludeUserVariables(path string) {
	w.mu.Lock()
	if strings.TrimSpace(path) == "" {
		w.userVariablesPath = ""
	} else {
		w.userVariablesPath = filepath.Clean(path)
	}
	w.mu.Unlock()
}

// OnVariablesChange registers fn to hear, after a short quiet period, that a library or user variables
// file was created, edited, replaced, or removed. Call it before Watch.
func (w *Watcher) OnVariablesChange(fn func(path string)) {
	w.mu.Lock()
	w.onVariablesChange = fn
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

// reloadsModels reports whether a change to a file means asking the worker for the models again, and building
// the open one anew. Nothing says which files a model reads as it builds, such as a STEP file, a font or a
// table, so that is any file but presets, which have a report of their own, notes and leftovers.
func reloadsModels(name string) bool {
	// A file that SliderCAD could not read is set aside as "presets.json.corrupt.<time>".
	if isPresetFilename(name) || isEditorTempFile(name) || strings.Contains(name, ".corrupt.") {
		return false
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case "", ".log", ".md", ".pyc", ".tmp":
		return false
	}
	return true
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
// it already watches, it keeps that watch: replacing it would miss changes made in between. A root that
// was removed is no longer watched, even if there is a folder there again.
func (w *Watcher) Watch(roots []string) error {
	roots = availableRoots(roots)

	w.mu.Lock()
	current, userPresetsDir, userVariablesPath := w.session, w.userPresetsDir, w.userVariablesPath
	unchanged := current != nil && !current.stopped && !current.rootLost && slices.Equal(current.roots, roots)
	w.mu.Unlock()
	if unchanged {
		return nil
	}
	w.Stop()

	if len(roots) == 0 {
		return nil
	}

	fsw, err := fsnotify.NewWatcher()
	if err != nil {
		return err
	}

	userVariablesDir := ""
	if userVariablesPath != "" {
		userVariablesDir = filepath.Dir(userVariablesPath)
	}
	sess := &watchSession{
		watcher:           w,
		roots:             roots,
		userPresetsDir:    userPresetsDir,
		userVariablesPath: userVariablesPath,
		userVariablesDir:  userVariablesDir,
		fsw:               fsw,
		stopCh:            make(chan struct{}),
		watchedDirs:       make(map[string]bool),
		known:             make(map[string]bool),
	}
	for _, root := range roots {
		sess.watchTree(root, func(path string) {
			if isTrackedFile(filepath.Base(path)) {
				sess.known[path] = true
			}
		})
	}
	if userPresetsDir != "" {
		sess.watchUserPresets(userPresetsDir)
	}
	if userVariablesDir != "" {
		if err := sess.fsw.Add(userVariablesDir); err != nil {
			log.Printf("Not watching user variables in %s: %v", userVariablesDir, err)
		}
	}

	w.mu.Lock()
	sess.onFile = w.onFileChange
	sess.sources = sess.callback(w.onSourceChange)
	sess.presets = sess.callback(w.onPresetChange)
	sess.variables = sess.callback(w.onVariablesChange)
	sess.readmes = sess.callback(w.onReadmeChange)
	sess.folders = sess.callback(w.onFolderChange)
	sess.exportDir = w.exportDir
	prev := w.session // set by a Watch that ran at the same time
	w.stopSessionLocked(prev)
	w.session = sess
	sess.loopWG.Add(1)
	w.mu.Unlock()

	if prev != nil {
		prev.wait()
	}

	go sess.loop()
	log.Printf("Watching %d library root(s) for changes: %s", len(roots), strings.Join(roots, ", "))
	return nil
}

// availableRoots cleans roots and drops duplicates and folders that are not there.
func availableRoots(roots []string) []string {
	available := make([]string, 0, len(roots))
	for _, root := range roots {
		if strings.TrimSpace(root) == "" {
			continue
		}
		clean := filepath.Clean(strings.TrimSpace(root))
		if slices.Contains(available, clean) {
			continue
		}
		if !isDir(clean) {
			log.Printf("Skipping watch on unavailable library root: %s", clean)
			continue
		}
		available = append(available, clean)
	}
	return available
}

func (w *Watcher) stopSessionLocked(sess *watchSession) {
	if sess == nil || sess.stopped {
		return
	}
	sess.stopped = true
	close(sess.stopCh)
	_ = sess.fsw.Close()
}

// Stop tears down the active watcher and waits until its event loop and any in-flight callbacks finish.
func (w *Watcher) Stop() {
	w.mu.Lock()
	sess := w.session
	w.session = nil
	w.stopSessionLocked(sess)
	w.mu.Unlock()

	if sess != nil {
		sess.wait()
	}
}
