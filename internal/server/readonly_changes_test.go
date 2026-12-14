package server

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"sync"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/watcher"
)

const testDebounce = 40 * time.Millisecond

type changeRecorder struct {
	mu     sync.Mutex
	events []readOnlyChangeEvent
}

func (r *changeRecorder) emit(ev readOnlyChangeEvent) {
	r.mu.Lock()
	r.events = append(r.events, ev)
	r.mu.Unlock()
}

func (r *changeRecorder) snapshot() []readOnlyChangeEvent {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]readOnlyChangeEvent(nil), r.events...)
}

func newChangeFixture(t *testing.T) (*readOnlyChanges, *changeRecorder, string, string) {
	t.Helper()
	base := t.TempDir()
	locked := filepath.Join(base, "models")
	mine := filepath.Join(base, "mine")
	libs := []config.Library{
		{ID: "models", Name: "SliderCAD Models", Path: locked, ReadOnly: true},
		{ID: "mine", Name: "My Models", Path: mine},
	}
	rec := &changeRecorder{}
	return newReadOnlyChanges(testDebounce, func() []config.Library { return libs }, rec.emit), rec, locked, mine
}

func TestReadOnlyChangesDebounceIntoOneEvent(t *testing.T) {
	c, rec, locked, _ := newChangeFixture(t)
	defer c.stop()

	c.record(watcher.FileChange{Path: filepath.Join(locked, "clip.py"), Added: true})
	c.record(watcher.FileChange{Path: filepath.Join(locked, "clip.py")}) // edited after being added
	c.record(watcher.FileChange{Path: filepath.Join(locked, "parts", "hook.py")})
	time.Sleep(testDebounce / 2)
	c.record(watcher.FileChange{Path: filepath.Join(locked, "parts", "arm.py"), Added: true})

	time.Sleep(testDebounce * 4)
	got := rec.snapshot()
	if len(got) != 1 {
		t.Fatalf("want one event for the burst, got %d: %+v", len(got), got)
	}
	want := readOnlyChangeEvent{
		LibraryID: "models", LibraryName: "SliderCAD Models", Total: 3,
		Files: []readOnlyChange{
			{Path: "clip.py", Change: "added"},
			{Path: "parts/arm.py", Change: "added"},
			{Path: "parts/hook.py", Change: "modified"},
		},
	}
	if !reflect.DeepEqual(got[0], want) {
		t.Fatalf("event = %+v, want %+v", got[0], want)
	}
}

func TestReadOnlyChangesIgnoresWritableLibrariesAndOutsiders(t *testing.T) {
	c, rec, _, mine := newChangeFixture(t)
	defer c.stop()

	c.record(watcher.FileChange{Path: filepath.Join(mine, "clip.py"), Added: true})
	c.record(watcher.FileChange{Path: filepath.Join(t.TempDir(), "elsewhere.py"), Added: true})
	time.Sleep(testDebounce * 4)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("want no events, got %+v", got)
	}
}

func TestReadOnlyChangesHoldSuppressesInstallAndUpdate(t *testing.T) {
	c, rec, locked, _ := newChangeFixture(t)
	defer c.stop()

	// A change already waiting is dropped when an update starts...
	c.record(watcher.FileChange{Path: filepath.Join(locked, "before.py"), Added: true})
	release := c.hold(locked)
	// ...and nothing is reported while it runs...
	c.record(watcher.FileChange{Path: filepath.Join(locked, "box", "box.py"), Added: true})
	release()
	// ...nor for the late events that follow it.
	c.record(watcher.FileChange{Path: filepath.Join(locked, "box", "box.py")})
	time.Sleep(testDebounce * 4)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("want nothing reported for SliderCAD's own changes, got %+v", got)
	}

	// Afterwards the library reports again.
	c.record(watcher.FileChange{Path: filepath.Join(locked, "clip.py"), Added: true})
	time.Sleep(testDebounce * 4)
	if got := rec.snapshot(); len(got) != 1 || got[0].Files[0].Path != "clip.py" {
		t.Fatalf("want the later change reported, got %+v", got)
	}
}

func TestReadOnlyChangesSkipsLibraryUnlockedMeanwhile(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "models")
	var mu sync.Mutex
	lib := config.Library{ID: "models", Name: "Models", Path: root, ReadOnly: true}
	rec := &changeRecorder{}
	c := newReadOnlyChanges(testDebounce, func() []config.Library {
		mu.Lock()
		defer mu.Unlock()
		return []config.Library{lib}
	}, rec.emit)
	defer c.stop()

	c.record(watcher.FileChange{Path: filepath.Join(root, "clip.py"), Added: true})
	mu.Lock()
	lib.ReadOnly = false
	mu.Unlock()
	time.Sleep(testDebounce * 4)
	if got := rec.snapshot(); len(got) != 0 {
		t.Fatalf("an unlocked library needs no warning, got %+v", got)
	}
}

func TestReadOnlyChangesFoldsPresetSidecarsIntoTheirModel(t *testing.T) {
	c, rec, locked, _ := newChangeFixture(t)
	defer c.stop()

	for _, p := range []string{
		"clip/clip.py", "clip/presets.json", // canonical model folder
		"parts/hook.py", "parts/hook.presets.json", // shared folder
		"lone/presets.json", // presets edited without their model
	} {
		c.record(watcher.FileChange{Path: filepath.Join(locked, filepath.FromSlash(p)), Added: true})
	}
	time.Sleep(testDebounce * 4)
	got := rec.snapshot()
	if len(got) != 1 {
		t.Fatalf("got %+v", got)
	}
	var paths []string
	for _, f := range got[0].Files {
		paths = append(paths, f.Path)
	}
	want := []string{"clip/clip.py", "lone/presets.json", "parts/hook.py"}
	if !reflect.DeepEqual(paths, want) {
		t.Fatalf("files = %v, want %v", paths, want)
	}
}

func TestReadOnlyChangesCapsListedFiles(t *testing.T) {
	c, rec, locked, _ := newChangeFixture(t)
	defer c.stop()
	for i := 0; i < maxReportedChanges+5; i++ {
		c.record(watcher.FileChange{Path: filepath.Join(locked, "m"+string(rune('a'+i%26))+string(rune('a'+i/26))+".py"), Added: true})
	}
	time.Sleep(testDebounce * 4)
	got := rec.snapshot()
	if len(got) != 1 || len(got[0].Files) != maxReportedChanges || got[0].Total != maxReportedChanges+5 {
		t.Fatalf("got %d events, files/total %d/%d", len(got), len(got[0].Files), got[0].Total)
	}
}

func countEvents(events []string, name string) int {
	n := 0
	for _, e := range events {
		if e == name {
			n++
		}
	}
	return n
}

func waitForEvents(t *testing.T, events func() []string, name string, want int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for countEvents(events(), name) < want {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %d %q event(s); got %v", want, name, events())
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// A file dropped into a read-only library reaches SSE clients as one event; the library's own
// update, which rewrites the folder, reaches them as none.
func TestReadOnlyLibraryChangeReachesSSEButUpdateDoesNot(t *testing.T) {
	srv, _, root := newLibraryTestServer(t, &stubDialogs{}, true)
	srv.readOnly.debounce = testDebounce
	events := captureSSE(srv)
	if err := srv.watcher.Watch(srv.cfgStore.Get().LibraryRoots()); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(filepath.Join(root, "clip.py"), []byte("x = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	waitForEvents(t, events, "readonly-library-changed", 1)

	postLibraryChange(t, srv, "/api/libraries/models/update", map[string]any{"commit": libV2, "discard_modified": true}, http.StatusOK)
	time.Sleep(testDebounce * 8)
	if n := countEvents(events(), "readonly-library-changed"); n != 1 {
		t.Fatalf("the update was reported as a change to the library (%d events)", n)
	}
}
