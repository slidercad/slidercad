package watcher

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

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
	if err := os.WriteFile(pyPath, []byte("def create_bin(): return None\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-pyEvents:
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for py change event in nested newly created dir")
	}

	// 2. Writing presets.json in rootB triggers onPresetChange
	presetPath := filepath.Join(rootB, "presets.json")
	if err := os.WriteFile(presetPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-presetEvents:
		if got != presetPath {
			t.Fatalf("expected preset event %q, got %q", presetPath, got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for preset change event in second root")
	}

	// 3. Writing <stem>.presets.json in rootB also triggers onPresetChange
	stemPresetPath := filepath.Join(rootB, "standalone.presets.json")
	if err := os.WriteFile(stemPresetPath, []byte("{}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case got := <-presetEvents:
		if got != stemPresetPath {
			t.Fatalf("expected stem preset event %q, got %q", stemPresetPath, got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for <stem>.presets.json change event")
	}

	// 4. Temp/corrupt preset files must NOT trigger onPresetChange
	if err := os.WriteFile(filepath.Join(rootB, "presets.json.tmp"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootB, "presets.json.corrupt.20261123T000000Z"), []byte("bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case unexpected := <-presetEvents:
		t.Fatalf("unexpected preset event for ignored temp/corrupt file: %q", unexpected)
	case <-time.After(400 * time.Millisecond):
	}

	// 5. Writing library.json triggers onPyChange so worker refreshes manifests & namespaces
	manifestPath := filepath.Join(rootB, "library.json")
	if err := os.WriteFile(manifestPath, []byte(`{"id":"root_b"}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-pyEvents:
		if got != manifestPath {
			t.Fatalf("expected library.json py event %q, got %q", manifestPath, got)
		}
	case <-time.After(2 * time.Second):
		t.Fatalf("timed out waiting for library.json change event")
	}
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
		if err := os.WriteFile(filepath.Join(root, "part.py"), []byte(fmt.Sprintf("x = %d\n", i)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "presets.json"), []byte(fmt.Sprintf(`{"i":%d}`, i)), 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "part.presets.json"), []byte(fmt.Sprintf(`{"i":%d}`, i)), 0o644); err != nil {
			t.Fatal(err)
		}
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
	if err := os.WriteFile(pyFile, []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for in-flight watcher callback")
	}

	// Trigger another pending debounce timer while callback is blocked, then call Stop()
	if err := os.WriteFile(pyFile, []byte("x = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}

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
	if err := os.WriteFile(existing, []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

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
	if err := os.WriteFile(added, []byte("y = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(existing, []byte("x = 2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Scratch files and non-model files are never reported.
	for _, name := range []string{".#new.py", "#new.py#", "new.py~", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("z"), 0o644); err != nil {
			t.Fatal(err)
		}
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
	if err := os.WriteFile(filepath.Join(staging, "clip", "clip.py"), []byte("a = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}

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
	if err := os.WriteFile(readme, []byte("# Bin\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-readmes:
		if got != readme {
			t.Fatalf("README event %q, want %q", got, readme)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for README change")
	}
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
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	expectPresets("for a new file in a new folder")
	if err := os.WriteFile(path, []byte(`{"presets":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	expectPresets("for an edit")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	expectPresets("for a removed file")

	if err := os.WriteFile(filepath.Join(userPresets, "my-lib", "notes.py"), []byte("x = 1"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case p := <-presetEvents:
		t.Fatalf("a file that holds no presets was reported: %s", p)
	case p := <-pyEvents:
		t.Fatalf("the user presets folder was taken for a library: %s", p)
	case <-time.After(400 * time.Millisecond):
	}
}
