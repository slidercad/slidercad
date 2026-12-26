package diagnostics

import (
	"bytes"
	"errors"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// crashEnv makes the test binary act as an app that logs into the named folder and then ends the way
// crashModeEnv says, so that a real crash can be tested.
const (
	crashEnv     = "SLIDERCAD_TEST_DIAGNOSTICS_DIR"
	crashModeEnv = "SLIDERCAD_TEST_DIAGNOSTICS_END"
)

func TestMain(m *testing.M) {
	dir := os.Getenv(crashEnv)
	if dir == "" {
		os.Exit(m.Run())
	}
	d := Start(dir)
	log.Print("child is running")
	switch os.Getenv(crashModeEnv) {
	case "panic":
		go func() { panic("boom from a goroutine") }()
		select {}
	case "fatal":
		d.Fatalf("could not start: %s", "port in use")
	case "kill", "quit":
		if os.Getenv(crashModeEnv) == "quit" {
			d.Quitting()
		}
		// Says it is ready, then waits to be killed.
		os.Stdout.WriteString("ready\n")
		time.Sleep(time.Minute)
	default:
		d.Close()
	}
	os.Exit(0)
}

func child(dir, mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), crashEnv+"="+dir, crashModeEnv+"="+mode)
	return cmd
}

// startForTest is Start with a chosen time, closed when the test ends.
func startForTest(t *testing.T, dir string, at time.Time) *Diagnostics {
	t.Helper()
	d := start(dir, io.Discard, at, os.Getpid())
	t.Cleanup(d.Close)
	return d
}

func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	return out
}

func countSuffix(files []string, suffix string) int {
	n := 0
	for _, f := range files {
		if strings.HasSuffix(f, suffix) {
			n++
		}
	}
	return n
}

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCrashOfAChildProcessIsReportedOnce(t *testing.T) {
	for mode, want := range map[string]string{
		"panic": "panic: boom from a goroutine",
		"fatal": "could not start: port in use",
	} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			out, err := child(dir, mode).CombinedOutput()
			var exit *exec.ExitError
			if !errors.As(err, &exit) {
				t.Fatalf("child should have failed: %v\n%s", err, out)
			}

			first := startForTest(t, dir, time.Now().Add(time.Second))
			if _, crashed := first.PreviousCrash(); !crashed {
				t.Fatalf("no crash found in %v", names(t, dir))
			}
			report := first.report(nil, "{}", func(s string) string { return s })
			for _, part := range []string{"===== Previous crash (", want, "===== Log of the run that crashed =====", "child is running"} {
				if !strings.Contains(report, part) {
					t.Errorf("report lacks %q:\n%s", part, report)
				}
			}
			if strings.Contains(report, "Log of the previous run") {
				t.Error("with a crash, the run before is the one that crashed")
			}
			first.Close()

			second := startForTest(t, dir, time.Now().Add(2*time.Second))
			if _, crashed := second.PreviousCrash(); crashed {
				t.Fatal("the crash was reported twice")
			}
		})
	}
}

// startToKill starts a child that waits, and returns what kills it.
func startToKill(t *testing.T, dir, mode string) (kill func()) {
	t.Helper()
	cmd := child(dir, mode)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	kill = func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}
	if _, err := io.ReadFull(stdout, make([]byte, len("ready\n"))); err != nil {
		kill()
		t.Fatal(err)
	}
	return kill
}

func TestReportSaysWhenThePreviousRunStoppedWithoutQuitting(t *testing.T) {
	// A run that was quitting when its process ended is what every run on macOS looks like.
	for mode, want := range map[string]string{
		"kill": "===== Log of the previous run, which stopped without quitting =====",
		"quit": "===== Log of the previous run =====",
	} {
		t.Run(mode, func(t *testing.T) {
			dir := t.TempDir()
			startToKill(t, dir, mode)()
			d := startForTest(t, dir, time.Now().Add(time.Second))
			if report := d.report(nil, "{}", func(s string) string { return s }); !strings.Contains(report, want) {
				t.Errorf("report lacks %q:\n%s", want, report)
			}
		})
	}
}

func TestCleanAndKilledRunsAreNotCrashes(t *testing.T) {
	dir := t.TempDir()
	if out, err := child(dir, "close").CombinedOutput(); err != nil {
		t.Fatalf("child: %v\n%s", err, out)
	}
	files := names(t, dir)
	if countSuffix(files, crashSuffix) != 0 || countSuffix(files, lockSuffix) != 0 || countSuffix(files, logSuffix) != 1 {
		t.Fatalf("a clean run should leave only its log: %v", files)
	}

	kill := startToKill(t, dir, "kill")
	// While it runs, another run leaves its files alone.
	running := startForTest(t, dir, time.Now().Add(time.Second))
	running.Close()
	if countSuffix(names(t, dir), crashSuffix) != 1 {
		t.Fatalf("the running app's crash file is gone: %v", names(t, dir))
	}
	kill()

	d := startForTest(t, dir, time.Now().Add(2*time.Second))
	if _, crashed := d.PreviousCrash(); crashed {
		t.Fatal("an empty crash file is not a crash")
	}
	d.Close()
	if files := names(t, dir); countSuffix(files, crashSuffix)+countSuffix(files, crashedSuffix) != 0 {
		t.Fatalf("empty crash file left behind: %v", files)
	}
}

func TestPruneKeepsTheLatestRunsAndTheRunningOnes(t *testing.T) {
	dir := t.TempDir()
	base := time.Date(2026, 1, 1, 12, 0, 0, 0, time.Local)
	running := startForTest(t, dir, base)
	for _, day := range []string{"02", "03", "04", "05", "06", "07", "08"} {
		stem := "slidercad-202601" + day + "-120000-1"
		write(t, filePath(dir, stem, logSuffix), "old\n")
		write(t, filePath(dir, stem, oldLogSuffix), "older\n")
	}
	write(t, filepath.Join(dir, "notes.txt"), "not ours")

	// Another run starts while the first is still going.
	latest := start(dir, io.Discard, base.AddDate(0, 0, 30), os.Getpid())
	defer latest.Close()

	var days []string
	for _, stem := range runs(dir) {
		days = append(days, stem[len("slidercad-202601"):len("slidercad-20260101")])
	}
	// The oldest is still running; then this run and the four before it.
	want := []string{"01", "05", "06", "07", "08", "31"}
	if !slices.Equal(days, want) {
		t.Fatalf("runs kept = %v, want %v", days, want)
	}
	if !slices.Contains(names(t, dir), "notes.txt") {
		t.Fatal("another file in the folder was removed")
	}
	running.Close()
}

func TestLogRotatesIntoOnePreviousPart(t *testing.T) {
	dir := t.TempDir()
	path, old := filepath.Join(dir, "a.log"), filepath.Join(dir, "a.1.log")
	f, err := openRotating(path, old, 100)
	if err != nil {
		t.Fatal(err)
	}
	defer f.close()
	for i := range 50 {
		line := strings.Repeat(string(rune('a'+i%26)), 29) + "\n"
		if n, err := f.Write([]byte(line)); n != len(line) || err != nil {
			t.Fatalf("write = %d, %v", n, err)
		}
	}
	current, previous := read(t, path), read(t, old)
	if len(current) > 100 || len(previous) != 90 || len(names(t, dir)) != 2 {
		t.Fatalf("parts of %d and %d bytes in %v", len(current), len(previous), names(t, dir))
	}
	if !strings.HasSuffix(current, strings.Repeat("x", 29)+"\n") {
		t.Fatalf("the newest line is missing: %q", current)
	}

	big := strings.Repeat("y", 250) + "\n"
	if n, err := f.Write([]byte(big)); n != len(big) || err != nil {
		t.Fatalf("write = %d, %v", n, err)
	}
	if got := read(t, path); got != big[len(big)-100:] {
		t.Fatalf("an oversized entry should keep its end, got %d bytes", len(got))
	}
}

type failingWriter struct{}

func (failingWriter) Write([]byte) (int, error) { return 0, errors.New("no stderr here") }

func TestLogReachesTheFileWhenStderrFails(t *testing.T) {
	dir := t.TempDir()
	d := start(dir, failingWriter{}, time.Now(), os.Getpid())
	defer d.Close()
	log.Print("first")
	log.Print("second")
	if got := read(t, filePath(dir, d.stem, logSuffix)); !strings.Contains(got, "first") || !strings.Contains(got, "second") {
		t.Fatalf("log = %q", got)
	}
}

func TestStartWithoutAFolderStillWorks(t *testing.T) {
	blocked := filepath.Join(t.TempDir(), "file")
	write(t, blocked, "")
	for _, dir := range []string{"", filepath.Join(blocked, "logs")} {
		var stderr bytes.Buffer
		d := start(dir, &stderr, time.Now(), os.Getpid())
		log.Print("still logging")
		log.SetOutput(os.Stderr)
		if !strings.Contains(stderr.String(), "Logs are not being saved") || !strings.Contains(stderr.String(), "still logging") {
			t.Fatalf("stderr = %q", stderr.String())
		}
		d.RecordCrash("noted nowhere")
		if d.Dir() != "" || !strings.Contains(d.report(nil, "", func(s string) string { return s }), "No log is being saved") {
			t.Fatal("expected a report without logs")
		}
		d.Close()
	}

	var none *Diagnostics
	if _, crashed := none.PreviousCrash(); crashed || none.Dir() != "" {
		t.Fatal("nil Diagnostics should be empty")
	}
	if !strings.Contains(none.Report([]Field{{"Version", "1"}}, "{}"), "Version: 1") {
		t.Fatal("nil Diagnostics should still report")
	}
	none.Close()
}

func TestReportIncludesThePreviousRunAndCapsItsParts(t *testing.T) {
	dir := t.TempDir()
	before := startForTest(t, dir, time.Date(2026, 1, 1, 0, 0, 0, 0, time.Local))
	log.Print("from the run before")
	before.Close()

	d := startForTest(t, dir, time.Date(2026, 1, 2, 0, 0, 0, 0, time.Local))
	line := strings.Repeat("z", 99) + "\n"
	for range (maxLogPartBytes + maxLogPartBytes/2) / len(line) {
		log.Print(line)
	}
	log.Print("the last line")

	report := d.report([]Field{{"Version", "1.2.3"}}, strings.Repeat("{}\n", maxSettingsBytes), func(s string) string { return s })
	for _, part := range []string{"Version: 1.2.3", "Log of this run", "the last line", "Log of the previous run", "from the run before", "(earlier lines are left out)", "(the rest is left out)"} {
		if !strings.Contains(report, part) {
			t.Errorf("report lacks %q", part)
		}
	}
	if len(report) > maxSettingsBytes+2*maxLogBytes+4096 {
		t.Errorf("report is %d bytes", len(report))
	}
}

func TestCutsFallOnLines(t *testing.T) {
	text := "one\ntwo\nthree\n"
	if got := keepEnd(text, 8); got != "(earlier lines are left out)\nthree\n" {
		t.Errorf("keepEnd = %q", got)
	}
	if got := keepEnd(text, 6); got != "(earlier lines are left out)\nthree\n" {
		t.Errorf("keepEnd at a line's start = %q", got)
	}
	if got := keepStart(text, 9); got != "one\ntwo\n\n(the rest is left out)\n" {
		t.Errorf("keepStart = %q", got)
	}
	if got := keepEnd("ééééé", 3); got != "(earlier lines are left out)\né" {
		t.Errorf("keepEnd in one long line = %q", got)
	}
	if got := keepStart("ééééé", 3); got != "é\n(the rest is left out)\n" {
		t.Errorf("keepStart in one long line = %q", got)
	}
}
