package worker

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/worker/workertest"
)

// printingStub writes what a build prints to the output file as the worker does, and then hangs, or exits
// for lib/crash. After lib/last no other worker starts, though one tries and empties the file.
const printingStub = `
OUTPUT = sys.argv[sys.argv.index("--output-file") + 1]
if os.path.exists("no-restart"):
    open(OUTPUT, "wb").close()
    sys.exit(1)

class Handler(StubHandler):
    def do_POST(self):
        if not self.authorized():
            return
        body = self.read_json()
        if "last" in self.path:
            open("no-restart", "wb").close()
        with open(OUTPUT, "wb") as file:
            file.write(f"{body['build_id']}\n{body['params'].get('say', 'before it hangs')}\n".encode())
        if "crash" in self.path:
            os._exit(3)
        time.sleep(60)
`

func waitForOutput(t *testing.T, mgr *Manager, buildID, want string) {
	t.Helper()
	var got string
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if got = mgr.BuildOutput(buildID); got == want {
			return
		}
	}
	t.Fatalf("output of build %q: got %q, want %q", buildID, got, want)
}

func TestBuildOutputOfAHungBuildOutlivesItsWorker(t *testing.T) {
	mgr, _ := startStub(t, printingStub)
	done := make(chan error, 1)
	render := func(modelID, buildID string) {
		_, _, err := mgr.RenderRaw(context.Background(), modelID, nil, RenderOptions{BuildID: buildID})
		done <- err
	}
	go render("lib/hang", "one")
	waitForOutput(t, mgr, "one", "before it hangs\n")
	for _, other := range []string{"two", "on", ""} {
		if got := mgr.BuildOutput(other); got != "" {
			t.Errorf("build %q has the output of another: %q", other, got)
		}
	}

	if err := mgr.CancelAndRestart(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err == nil {
		t.Error("the cancelled render should fail")
	}
	if got := mgr.BuildOutput("one"); got != "before it hangs\n" {
		t.Errorf("after it was cancelled: %q", got)
	}

	go render("lib/crash", "two")
	if err := <-done; err == nil {
		t.Error("a render that takes the worker down should fail")
	}
	if got := mgr.BuildOutput("two"); got != "before it hangs\n" {
		t.Errorf("after a crash: %q", got)
	}
	if got := mgr.BuildOutput("one"); got != "" {
		t.Errorf("the build before the crash still has %q", got)
	}
}

func TestBuildOutputIsOfTheRunningWorkerFirst(t *testing.T) {
	mgr, python := startStub(t, printingStub)
	render := func(modelID, say string) error {
		_, _, err := mgr.RenderRaw(context.Background(), modelID, map[string]any{"say": say}, RenderOptions{BuildID: "one"})
		return err
	}
	// The parts and their reference geometry are two requests for one build.
	if err := render("lib/crash", "parts"); err == nil {
		t.Fatal("a render that takes the worker down should fail")
	}
	if err := mgr.EnsureStarted(python, nil); err != nil {
		t.Fatal(err)
	}
	if got := mgr.BuildOutput("one"); got != "parts\n" {
		t.Errorf("before the next worker has printed anything: %q", got)
	}

	done := make(chan error, 1)
	go func() { done <- render("lib/hang", "reference") }()
	waitForOutput(t, mgr, "one", "reference\n")
	mgr.Stop()
	<-done
	if got := mgr.BuildOutput("one"); got != "reference\n" {
		t.Errorf("once that worker has ended too: %q", got)
	}
}

func TestBuildOutputOutlivesAFailedRestart(t *testing.T) {
	mgr, _ := startStub(t, printingStub)
	done := make(chan error, 1)
	go func() {
		_, _, err := mgr.RenderRaw(context.Background(), "lib/last", nil, RenderOptions{BuildID: "one"})
		done <- err
	}()
	waitForOutput(t, mgr, "one", "before it hangs\n")
	for range 2 {
		if err := mgr.CancelAndRestart(context.Background()); err == nil {
			t.Fatal("the restart should fail")
		}
		if got := mgr.BuildOutput("one"); got != "before it hangs\n" {
			t.Errorf("after a failed restart: %q", got)
		}
	}
	<-done
}

func TestBuildOutputNeedsNoWorker(t *testing.T) {
	if got := NewManager(workertest.StubFS("")).BuildOutput("one"); got != "" {
		t.Errorf("got %q", got)
	}
}

func TestReadBuildOutput(t *testing.T) {
	path := filepath.Join(t.TempDir(), outputFile)
	if got := readBuildOutput(path); got != (buildOutput{}) {
		t.Errorf("without a file: %+v", got)
	}
	for _, tc := range []struct {
		content string
		want    buildOutput
	}{
		{"", buildOutput{}},
		{"half an id", buildOutput{}},
		{"\n", buildOutput{}},
		{"one\n", buildOutput{"one", ""}},
		{"one\nwidth 3\ngrö\xc3", buildOutput{"one", "width 3\ngrö"}},
		{"one\n" + strings.Repeat("x", 2*maxOutputBytes), buildOutput{"one", strings.Repeat("x", maxOutputBytes-4)}},
	} {
		if err := os.WriteFile(path, []byte(tc.content), 0o600); err != nil {
			t.Fatal(err)
		}
		if got := readBuildOutput(path); got != tc.want {
			t.Errorf("%.20q: got %.60q, want %.60q", tc.content, got.text, tc.want.text)
		}
	}
}
