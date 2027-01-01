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
// for lib/crash.
const printingStub = `
OUTPUT = sys.argv[sys.argv.index("--output-file") + 1]

class Handler(StubHandler):
    def do_POST(self):
        if not self.authorized():
            return
        body = self.read_json()
        with open(OUTPUT, "w", encoding="utf-8") as file:
            file.write(body["build_id"] + "\nbefore it hangs\n")
        if "crash" in self.path:
            os._exit(3)
        time.sleep(60)
`

func waitForOutput(t *testing.T, mgr *Manager, buildID string) string {
	t.Helper()
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
		if output := mgr.BuildOutput(buildID); output != "" {
			return output
		}
	}
	t.Fatalf("no output of build %q", buildID)
	return ""
}

func TestBuildOutputOfAHungBuildOutlivesItsWorker(t *testing.T) {
	mgr, _ := startStub(t, printingStub)
	done := make(chan error, 1)
	render := func(modelID, buildID string) {
		_, _, err := mgr.RenderRaw(context.Background(), modelID, nil, RenderOptions{BuildID: buildID})
		done <- err
	}
	go render("lib/hang", "one")
	if got := waitForOutput(t, mgr, "one"); got != "before it hangs\n" {
		t.Errorf("while it hangs: %q", got)
	}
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
