package watcher

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/slidercad/slidercad/internal/fsutil"
	"github.com/slidercad/slidercad/internal/testutil"
)

// expectEvent waits for the next path a watcher reports, which must be want.
func expectEvent(t *testing.T, events <-chan string, want string) {
	t.Helper()
	select {
	case got := <-events:
		if got != want {
			t.Fatalf("change reported for %q, want %q", got, want)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for a change to %q", want)
	}
}

func TestIsPresetFilename(t *testing.T) {
	cases := []struct {
		name string
		want bool
	}{
		{"presets.json", true},
		{"widget.presets.json", true},
		{"my_part.presets.json", true},
		{".presets.json", false},
		{"presets.json.tmp", false},
		{"widget.presets.json.tmp", false},
		{"presets.json.corrupt.20261123T000000Z", false},
		{".presets.json.123.tmp", false},
		{"other.json", false},
	}
	for _, tc := range cases {
		if got := isPresetFilename(tc.name); got != tc.want {
			t.Errorf("isPresetFilename(%q) = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestWatcherMultiRootAndNestedDirCreation(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	missingRoot := filepath.Join(t.TempDir(), "does-not-exist")

	pyEvents := make(chan string, 16)
	presetEvents := make(chan string, 16)

	w := New(
		func(p string) { pyEvents <- p },
		func(p string) { presetEvents <- p },
	)
	defer w.Stop()

	if err := w.Watch([]string{rootA, rootB, missingRoot}); err != nil {
		t.Fatalf("Watch failed: %v", err)
	}

	// 1. Nested directory creation in rootA followed by writing a .py file inside
	nestedDir := filepath.Join(rootA, "models", "gridfinity", "bin")
	if err := os.MkdirAll(nestedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)

	pyPath := filepath.Join(nestedDir, "bin.py")
	testutil.WriteFile(t, pyPath, "def create(): return None\n")

	select {
	case <-pyEvents:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for py change event in nested newly created dir")
	}

	// 2. Writing presets.json in rootB triggers onPresetChange
	presetPath := filepath.Join(rootB, "presets.json")
	testutil.WriteFile(t, presetPath, "{}\n")

	expectEvent(t, presetEvents, presetPath)

	// 3. Writing <stem>.presets.json in rootB also triggers onPresetChange
	stemPresetPath := filepath.Join(rootB, "standalone.presets.json")
	testutil.WriteFile(t, stemPresetPath, "{}\n")

	expectEvent(t, presetEvents, stemPresetPath)

	// 4. Temp/corrupt preset files must NOT trigger onPresetChange
	testutil.WriteFile(t, filepath.Join(rootB, "presets.json.tmp"), "{}")
	testutil.WriteFile(t, filepath.Join(rootB, "presets.json.corrupt.20261123T000000Z"), "bad")
	select {
	case unexpected := <-presetEvents:
		t.Fatalf("unexpected preset event for ignored temp/corrupt file: %q", unexpected)
	case <-time.After(400 * time.Millisecond):
	}

	// 5. Writing library.json triggers onSourceChange so worker refreshes manifests & namespaces
	manifestPath := filepath.Join(rootB, "library.json")
	testutil.WriteFile(t, manifestPath, `{"id":"root_b"}`+"\n")
	expectEvent(t, pyEvents, manifestPath)
}

func TestWatcherRapidConcurrentWritesNoDataRace(t *testing.T) {
	root := t.TempDir()
	var mu sync.Mutex
	var pySeen []string
	var presetSeen []string

	w := New(
		func(p string) {
			mu.Lock()
			pySeen = append(pySeen, p)
			mu.Unlock()
		},
		func(p string) {
			mu.Lock()
			presetSeen = append(presetSeen, p)
			mu.Unlock()
		},
	)
	defer w.Stop()

	if err := w.Watch([]string{root}); err != nil {
		t.Fatalf("Watch failed: %v", err)
	}

	// Rapidly overwrite .py, presets.json, and <stem>.presets.json across debounce boundaries
	for i := 0; i < 15; i++ {
		testutil.WriteFile(t, filepath.Join(root, "part.py"), fmt.Sprintf("x = %d\n", i))
		testutil.WriteFile(t, filepath.Join(root, "presets.json"), fmt.Sprintf(`{"i":%d}`, i))
		testutil.WriteFile(t, filepath.Join(root, "part.presets.json"), fmt.Sprintf(`{"i":%d}`, i))
		time.Sleep(45 * time.Millisecond)
	}

	// Wait for final debounce timers to fire cleanly
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		gotPy := len(pySeen)
		gotPreset := len(presetSeen)
		mu.Unlock()
		if gotPy > 0 && gotPreset > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(pySeen) == 0 {
		t.Fatalf("expected at least one debounced py callback")
	}
	if len(presetSeen) == 0 {
		t.Fatalf("expected at least one debounced preset callback")
	}
}

func TestWatcherStopWaitsForInFlightCallback(t *testing.T) {
	root := t.TempDir()
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	var callbacks atomic.Int32

	w := New(
		func(p string) {
			callbacks.Add(1)
			once.Do(func() {
				close(entered)
				<-release
			})
		},
		nil,
	)

	if err := w.Watch([]string{root}); err != nil {
		t.Fatalf("Watch failed: %v", err)
	}

	pyFile := filepath.Join(root, "part.py")
	testutil.WriteFile(t, pyFile, "x = 1\n")

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for in-flight watcher callback")
	}

	// Trigger another pending debounce timer while callback is blocked, then call Stop()
	testutil.WriteFile(t, pyFile, "x = 2\n")

	stopDone := make(chan struct{})
	go func() {
		w.Stop()
		close(stopDone)
	}()

	select {
	case <-stopDone:
		t.Fatal("Stop() returned before in-flight callback finished")
	case <-time.After(100 * time.Millisecond):
	}

	close(release)

	select {
	case <-stopDone:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for Stop() to return after callback released")
	}

	countAtStop := callbacks.Load()
	// Wait past the 250ms debounce window to ensure no queued timer fires after Stop()
	time.Sleep(350 * time.Millisecond)
	if got := callbacks.Load(); got != countAtStop {
		t.Fatalf("expected 0 callbacks after Stop(), got %d -> %d", countAtStop, got)
	}
}

func TestIsEditorTempFile(t *testing.T) {
	for name, want := range map[string]bool{
		".#clip.py":    true,
		"#clip.py#":    true,
		"clip.py~":     true,
		".clip.py":     true,
		"clip.py":      false,
		"presets.json": false,
	} {
		if got := isEditorTempFile(name); got != want {
			t.Errorf("isEditorTempFile(%q) = %v, want %v", name, got, want)
		}
	}
}

func TestWatcherReportsAddedAndModifiedFiles(t *testing.T) {
	root := t.TempDir()
	existing := filepath.Join(root, "old.py")
	testutil.WriteFile(t, existing, "x = 1\n")

	var mu sync.Mutex
	got := map[string]bool{}
	seen := make(chan struct{}, 32)
	w := New(nil, nil)
	w.OnFileChange(func(c FileChange) {
		mu.Lock()
		// Added wins over a later write to the same file.
		got[c.Path] = got[c.Path] || c.Added
		mu.Unlock()
		seen <- struct{}{}
	})
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}

	added := filepath.Join(root, "sub", "new.py")
	if err := os.MkdirAll(filepath.Dir(added), 0o755); err != nil {
		t.Fatal(err)
	}
	time.Sleep(80 * time.Millisecond)
	testutil.WriteFile(t, added, "y = 1\n")
	testutil.WriteFile(t, existing, "x = 2\n")
	// Scratch files and non-model files are never reported.
	for _, name := range []string{".#new.py", "#new.py#", "new.py~", "notes.txt"} {
		testutil.WriteFile(t, filepath.Join(root, name), "z")
	}

	deadline := time.After(3 * time.Second)
	for {
		mu.Lock()
		_, haveNew := got[added]
		_, haveOld := got[existing]
		mu.Unlock()
		if haveNew && haveOld {
			break
		}
		select {
		case <-seen:
		case <-deadline:
			t.Fatalf("timed out; saw %v", got)
		}
	}
	time.Sleep(100 * time.Millisecond)
	mu.Lock()
	defer mu.Unlock()
	if !got[added] {
		t.Errorf("new.py should be reported as added: %v", got)
	}
	if got[existing] {
		t.Errorf("old.py existed before watching, so it was modified, not added: %v", got)
	}
	if len(got) != 2 {
		t.Errorf("only the two model files should be reported, got %v", got)
	}
}

func TestWatcherReportsFilesInMovedInFolder(t *testing.T) {
	root := t.TempDir()
	staging := t.TempDir()
	if err := os.MkdirAll(filepath.Join(staging, "clip"), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, filepath.Join(staging, "clip", "clip.py"), "a = 1\n")

	paths := make(chan FileChange, 8)
	w := New(nil, nil)
	w.OnFileChange(func(c FileChange) { paths <- c })
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(staging, "clip"), filepath.Join(root, "clip")); err != nil {
		t.Fatal(err)
	}
	select {
	case c := <-paths:
		if c.Path != filepath.Join(root, "clip", "clip.py") || !c.Added {
			t.Fatalf("unexpected change %+v", c)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("no change reported for a folder moved in")
	}
}

func TestWatcherReportsReadmeChanges(t *testing.T) {
	root := t.TempDir()
	model := filepath.Join(root, "bin")
	if err := os.MkdirAll(model, 0o755); err != nil {
		t.Fatal(err)
	}
	readmes := make(chan string, 4)
	pyEvents := make(chan string, 4)
	w := New(func(p string) { pyEvents <- p }, func(string) {})
	w.OnReadmeChange(func(p string) { readmes <- p })
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}

	readme := filepath.Join(model, "README.md")
	testutil.WriteFile(t, readme, "# Bin\n")
	expectEvent(t, readmes, readme)
	select {
	case p := <-pyEvents:
		t.Fatalf("a README change reloaded models: %q", p)
	case <-time.After(400 * time.Millisecond):
	}
}

// A second Watch of the same roots, as when startup applies the config a request has just saved,
// must keep the running watch: replacing it would miss a change made in between.
func TestWatchKeepsTheWatchWhenTheRootsAreUnchanged(t *testing.T) {
	rootA := t.TempDir()
	rootB := t.TempDir()
	w := New(func(string) {}, func(string) {})
	defer w.Stop()

	if err := w.Watch([]string{rootA}); err != nil {
		t.Fatal(err)
	}
	first := w.session
	if err := w.Watch([]string{rootA + string(os.PathSeparator), rootA}); err != nil {
		t.Fatal(err)
	}
	if w.session != first {
		t.Fatal("watching the same root again replaced the watch")
	}

	if err := w.Watch([]string{rootA, rootB}); err != nil {
		t.Fatal(err)
	}
	if w.session == first || !first.stopped {
		t.Fatal("watching a different set of roots kept the old watch")
	}
}

func TestWatcherReportsUserPresetChanges(t *testing.T) {
	library, userPresets := t.TempDir(), t.TempDir()
	presetEvents := make(chan string, 10)
	pyEvents := make(chan string, 10)
	w := New(func(p string) { pyEvents <- p }, func(p string) { presetEvents <- p })
	w.IncludeUserPresets(userPresets)
	if err := w.Watch([]string{library}); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()

	expectPresets := func(when string) {
		t.Helper()
		select {
		case <-presetEvents:
		case <-time.After(2 * time.Second):
			t.Fatalf("no presets change reported %s", when)
		}
	}

	// A library's first user preset: its folder does not exist yet.
	path := filepath.Join(userPresets, "my-lib", "box--0a1b2c3d.json")
	if err := os.Mkdir(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, path, "{}")
	expectPresets("for a new file in a new folder")
	testutil.WriteFile(t, path, `{"presets":{}}`)
	expectPresets("for an edit")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	expectPresets("for a removed file")

	testutil.WriteFile(t, filepath.Join(userPresets, "my-lib", "notes.py"), "x = 1")
	select {
	case p := <-presetEvents:
		t.Fatalf("a file that holds no presets was reported: %s", p)
	case p := <-pyEvents:
		t.Fatalf("the user presets folder was taken for a library: %s", p)
	case <-time.After(400 * time.Millisecond):
	}
}

// A demo library that is deleted and made again has the path it had before.
func TestWatchRenewsTheWatchOfAFolderMadeAgain(t *testing.T) {
	root := filepath.Join(t.TempDir(), "library")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 16)
	w := New(func(p string) { events <- p }, nil)
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(root); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, events, root)

	model := filepath.Join(root, "part.py")
	testutil.WriteFile(t, model, "x = 1\n")
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}
	testutil.WriteFile(t, model, "x = 2\n")
	expectEvent(t, events, model)
}

// The page reloads the open model for a change that may concern it, and takes no path for any change.
// This runs on a fake clock, without files: on a slow machine, two files written one after the other
// can be noticed too far apart to be one burst.
func TestDebouncedReportsNoPathForABurstOfSeveralFiles(t *testing.T) {
	const within, apart = 200 * time.Millisecond, 300 * time.Millisecond
	cases := []struct {
		name  string
		paths []string
		pause time.Duration
		want  []string
	}{
		{"one file twice", []string{"open.py", "open.py"}, within, []string{"open.py"}},
		{"two files", []string{"open.py", "other.py"}, within, []string{""}},
		{"two files, the last one twice", []string{"open.py", "other.py", "other.py"}, within, []string{""}},
		{"two files apart", []string{"open.py", "other.py"}, apart, []string{"open.py", "other.py"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				var got []string
				d := debounced{report: func(path string) { got = append(got, path) }}
				for _, path := range tc.paths {
					d.schedule(path)
					time.Sleep(tc.pause)
					synctest.Wait()
				}
				time.Sleep(time.Second)
				synctest.Wait()
				if !slices.Equal(got, tc.want) {
					t.Errorf("reported %q, want %q", got, tc.want)
				}
			})
		})
	}
}

func TestWatcherReportsReadmesOfAMovedFolder(t *testing.T) {
	root, outside := t.TempDir(), filepath.Join(t.TempDir(), "clip")
	inside := filepath.Join(root, "clip")
	testutil.WriteFile(t, filepath.Join(outside, "README.md"), "# Clip\n")
	readmes := make(chan string, 4)
	w := New(nil, nil)
	w.OnReadmeChange(func(p string) { readmes <- p })
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}
	for _, move := range [][2]string{{outside, inside}, {inside, outside}} {
		if err := os.Rename(move[0], move[1]); err != nil {
			t.Fatal(err)
		}
		expectEvent(t, readmes, inside)
	}
}

func TestWatcherReportsAUserPresetFolderMovedAway(t *testing.T) {
	userPresets := t.TempDir()
	folder := filepath.Join(userPresets, "my-lib")
	testutil.WriteFile(t, filepath.Join(folder, "box--0a1b2c3d.json"), "{}")
	events := make(chan string, 4)
	w := New(nil, func(p string) { events <- p })
	w.IncludeUserPresets(userPresets)
	defer w.Stop()
	if err := w.Watch([]string{t.TempDir()}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(folder, filepath.Join(t.TempDir(), "trash")); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, events, folder)
}

// skipIfWatchedFoldersStayPut skips a test that renames a folder with a watched one in it. Windows refuses that.
func skipIfWatchedFoldersStayPut(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Windows does not rename a folder while one inside it is watched")
	}
}

func TestWatcherFollowsARenamedFolder(t *testing.T) {
	skipIfWatchedFoldersStayPut(t)
	root := t.TempDir()
	before, after := filepath.Join(root, "clips"), filepath.Join(root, "hooks")
	testutil.WriteFile(t, filepath.Join(before, "small", "clip.py"), "A = 1\n")
	events := make(chan string, 4)
	w := New(func(p string) { events <- p }, nil)
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(before, after); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, events, "")
	for _, model := range []string{filepath.Join(after, "small", "clip.py"), filepath.Join(after, "hook.py")} {
		testutil.WriteFile(t, model, "A = 2\n")
		expectEvent(t, events, model)
	}
}

func TestWatcherLetsGoOfAFolderMovedAway(t *testing.T) {
	skipIfWatchedFoldersStayPut(t)
	root, trash := t.TempDir(), filepath.Join(t.TempDir(), "clips")
	folder := filepath.Join(root, "clips")
	testutil.WriteFile(t, filepath.Join(folder, "small", "clip.py"), "A = 1\n")
	events := make(chan string, 4)
	w := New(func(p string) { events <- p }, nil)
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(folder, trash); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, events, folder)
	testutil.WriteFile(t, filepath.Join(trash, "small", "clip.py"), "A = 2\n")
	select {
	case path := <-events:
		t.Errorf("reported %s, which is no longer in the library", path)
	case <-time.After(600 * time.Millisecond):
	}
}

// A new folder with nothing to reload in it changes only what the Explorer lists.
func TestWatcherReportsNewFolderWithoutModels(t *testing.T) {
	root := t.TempDir()
	pyEvents := make(chan string, 16)
	folderEvents := make(chan string, 16)
	w := New(func(p string) { pyEvents <- p }, func(string) {})
	w.OnFolderChange(func(p string) { folderEvents <- p })
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatalf("Watch failed: %v", err)
	}

	dir := filepath.Join(root, "empty")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, folderEvents, dir)

	// Removing it is a change to reload, as for any watched folder.
	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, pyEvents, dir)

	// One moved in with a model is reported as that model arriving, not as a folder.
	moved := filepath.Join(t.TempDir(), "parts")
	testutil.WriteFile(t, filepath.Join(moved, "bin.py"), "def create(): return None\n")
	if err := os.Rename(moved, filepath.Join(root, "parts")); err != nil {
		t.Skipf("cannot move across volumes: %v", err)
	}
	expectEvent(t, pyEvents, filepath.Join(root, "parts"))
	select {
	case p := <-folderEvents:
		t.Fatalf("also reported as a folder: %q", p)
	case <-time.After(500 * time.Millisecond):
	}
}

func TestWatcherReportsFilesThatAModelMayRead(t *testing.T) {
	root := t.TempDir()
	exports := filepath.Join(root, "out")
	if err := os.Mkdir(exports, 0o755); err != nil {
		t.Fatal(err)
	}
	events := make(chan string, 16)
	w := New(func(p string) { events <- p }, func(string) {})
	w.IgnoreExports(func() string { return exports })
	defer w.Stop()
	if err := w.Watch([]string{root}); err != nil {
		t.Fatalf("Watch failed: %v", err)
	}

	for _, name := range []string{"bracket.step", "Own.TTF", "sizes.csv", "library.json"} {
		path := filepath.Join(root, name)
		testutil.WriteFile(t, path, "x")
		expectEvent(t, events, path)
	}
	// Notes, leftovers and SliderCAD's own exports are not read by a model.
	for _, name := range []string{"NOTES.md", "LICENSE", ".bracket.step.swp", "bracket.step~", "out/part.stl"} {
		testutil.WriteFile(t, filepath.Join(root, name), "x")
	}
	select {
	case p := <-events:
		t.Fatalf("reported %q", p)
	case <-time.After(500 * time.Millisecond):
	}
	code := filepath.Join(exports, "jig.py")
	testutil.WriteFile(t, code, "x = 1\n")
	expectEvent(t, events, code)
}

func TestWatcherReportsVariables(t *testing.T) {
	for _, scope := range []string{"user", "library"} {
		t.Run(scope, func(t *testing.T) { testVariablesWatch(t, scope) })
	}
}

func testVariablesWatch(t *testing.T, scope string) {
	library, cfgDir := t.TempDir(), t.TempDir()
	varsPath := filepath.Join(cfgDir, "variables.json")

	varEvents := make(chan string, 10)
	pyEvents := make(chan string, 10)
	presetEvents := make(chan string, 10)
	w := New(func(p string) { pyEvents <- p }, func(p string) { presetEvents <- p })
	w.IncludeUserVariables(varsPath)
	if scope == "library" {
		varsPath = filepath.Join(library, "variables.json")
	}
	w.OnVariablesChange(func(p string) { varEvents <- p })
	nested := filepath.Join(library, "nested", "variables.json")
	testutil.WriteFile(t, nested, "{}")
	if err := w.Watch([]string{t.TempDir(), library}); err != nil {
		t.Fatal(err)
	}
	defer w.Stop()

	// 1. Creation from scratch (file did not exist when Watch started).
	testutil.WriteFile(t, varsPath, `{"global":{"gap":{"value":0.1}}}`+"\n")
	expectEvent(t, varEvents, varsPath)

	// 2. Direct edit.
	testutil.WriteFile(t, varsPath, `{"global":{"gap":{"value":0.2}}}`+"\n")
	expectEvent(t, varEvents, varsPath)

	// 3. Atomic tmp + rename write.
	if err := fsutil.WriteFileAtomic(varsPath, []byte(`{"global":{"gap":{"value":0.3}}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, varEvents, varsPath)

	moved := varsPath + ".tmp"
	if err := os.Rename(varsPath, moved); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, varEvents, varsPath)
	if err := os.Rename(moved, varsPath); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, varEvents, varsPath)

	// 4. Deletion.
	if err := os.Remove(varsPath); err != nil {
		t.Fatal(err)
	}
	expectEvent(t, varEvents, varsPath)

	// 5. Sibling files in config dir (config.json, temp files, backups) must not trigger any callback.
	testutil.WriteFile(t, filepath.Join(cfgDir, "config.json"), `{"libraries":[]}`+"\n")
	testutil.WriteFile(t, filepath.Join(cfgDir, "variables.json.corrupt.20260101T000000Z"), "{")
	select {
	case p := <-varEvents:
		t.Fatalf("unexpected variables event for sibling file: %s", p)
	case p := <-pyEvents:
		t.Fatalf("config dir sibling file triggered source reload: %s", p)
	case p := <-presetEvents:
		t.Fatalf("config dir sibling file triggered preset reload: %s", p)
	case <-time.After(450 * time.Millisecond):
	}
	// A nested file can be model input, but never defines library variables.
	testutil.WriteFile(t, nested, "{}\n")
	expectEvent(t, pyEvents, nested)
	w.Stop()
	if len(varEvents) != 0 {
		t.Fatal("nested variables file triggered a variables event")
	}
}

func TestIsVariablesFileUsesPathKey(t *testing.T) {
	rootA := filepath.Join(t.TempDir(), "LibA")
	rootB := filepath.Join(t.TempDir(), "LibB")
	userVars := filepath.Join(t.TempDir(), "Config", "variables.json")
	s := &watchSession{
		roots:             []string{rootA + string(os.PathSeparator), rootB},
		userVariablesPath: userVars,
	}

	rootAVars := filepath.Join(rootA, "variables.json")
	rootBVars := filepath.Join(rootB, "variables.json")
	upperRootAVars := filepath.Join(strings.ToUpper(rootA), "VARIABLES.JSON")
	cases := []struct {
		name string
		path string
		want bool
	}{
		{"library root variables.json", rootAVars, true},
		{"second root variables.json", rootBVars, true},
		{"uncleaned library variables.json", filepath.Join(rootA, "sub", "..", "variables.json"), true},
		{"dot segment library variables.json", rootB + string(os.PathSeparator) + "." + string(os.PathSeparator) + "variables.json", true},
		{"user variables.json", userVars, true},
		{"uncleaned user variables.json", filepath.Join(filepath.Dir(userVars), ".", "variables.json"), true},
		{"nested variables.json", filepath.Join(rootA, "nested", "variables.json"), false},
		{"sibling preset file", filepath.Join(rootA, "presets.json"), false},
		{"unrelated variables.json", filepath.Join(t.TempDir(), "variables.json"), false},
		{"case variant matches PathKey", upperRootAVars, fsutil.PathKey(upperRootAVars) == fsutil.PathKey(rootAVars)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := s.isVariablesFile(tc.path); got != tc.want {
				t.Errorf("isVariablesFile(%q) = %v, want %v", tc.path, got, tc.want)
			}
		})
	}
}
