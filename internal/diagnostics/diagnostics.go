// Package diagnostics keeps what a bug report needs after something goes wrong: a log and any crash
// output from each run of SliderCAD, in its own folder, and the one plain-text report built from
// them. Nothing here sends anything anywhere.
//
// Each run has its own files, as several copies of the app can run at once, and Windows cannot
// rename a file another copy has open:
//
//	slidercad-<date>-<time>-<pid>.lock     held locked for as long as the run lasts, empty until it quits
//	slidercad-<date>-<time>-<pid>.log      its log
//	slidercad-<date>-<time>-<pid>.1.log    the part before, once the log has filled up
//	slidercad-<date>-<time>-<pid>.crash    what ended it, empty when nothing did
//	slidercad-<date>-<time>-<pid>.crashed  a crash file a later run has taken note of
package diagnostics

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"runtime/debug"
	"time"

	"github.com/slidercad/slidercad/internal/filelock"
)

const (
	// maxLogPartBytes is how large a run's log grows before it starts over, keeping one full part.
	maxLogPartBytes = 1 << 20
	// keptLaunches is how many runs keep their files, this one included.
	keptLaunches = 5
)

// Diagnostics is this run's log and crash file. Every method works on a nil Diagnostics, and on one
// that could not open its files.
type Diagnostics struct {
	dir  string // empty when no log is being saved
	stem string // what this run's file names start with
	lock *os.File
	log  *rotatingFile
	// crash also takes what RecordCrash writes, beside what the Go runtime does.
	crash *os.File
	// previous is the run that this one found had ended unexpectedly, if any.
	previous *crashedRun
	// killed is the latest earlier run that stopped without quitting or leaving a trace, if any.
	killed string
}

// Start sends Go's log to this run's log file in dir as well as to stderr, has crashes written
// beside it, and takes note of an earlier run that crashed. It always returns a usable value: an app
// that cannot save its log must still start.
func Start(dir string) *Diagnostics {
	return start(dir, os.Stderr, time.Now(), os.Getpid())
}

func start(dir string, stderr io.Writer, now time.Time, pid int) *Diagnostics {
	d := &Diagnostics{}
	if err := d.open(dir, now, pid); err != nil {
		log.SetOutput(stderr)
		log.Printf("Logs are not being saved: %v", err)
		return d
	}
	log.SetOutput(tee{file: d.log, stderr: stderr})
	return d
}

func (d *Diagnostics) open(dir string, now time.Time, pid int) error {
	if dir == "" {
		return errors.New("there is no folder for them")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	// Before this run makes its own files, which a run that reused its name would otherwise overwrite.
	d.previous, d.killed = claimCrashes(dir)

	stem, lock, err := createLock(dir, fmt.Sprintf("slidercad-%s-%d", now.Format("20060102-150405"), pid))
	if err != nil {
		return err
	}
	logFile, err := openRotating(filePath(dir, stem, logSuffix), filePath(dir, stem, oldLogSuffix), maxLogPartBytes)
	if err != nil {
		closeAndRemove(lock)
		return err
	}
	d.dir, d.stem, d.lock, d.log = dir, stem, lock, logFile

	keep := map[string]bool{stem: true}
	if d.previous != nil {
		keep[d.previous.stem] = true
	}
	prune(dir, keep)

	// The log is worth having even when the crash file cannot be.
	if err := d.openCrashFile(); err != nil {
		fmt.Fprintf(logFile, "Crashes will not be saved: %v\n", err)
	}
	return nil
}

func (d *Diagnostics) openCrashFile() error {
	f, err := os.OpenFile(filePath(d.dir, d.stem, crashSuffix), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return err
	}
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		_ = f.Close()
		return err
	}
	d.crash = f
	return nil
}

// createLock makes and locks the lock file of a new run named base, or base with a number when that
// name is taken. The lock is nil on a filesystem that cannot lock files.
func createLock(dir, base string) (stem string, lock *os.File, err error) {
	stem = base
	for n := 2; n < 20; n++ {
		lock, err = os.OpenFile(filePath(dir, stem, lockSuffix), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
		if errors.Is(err, fs.ErrExist) {
			stem = fmt.Sprintf("%s-%d", base, n)
			continue
		}
		if err != nil {
			return "", nil, err
		}
		if err := filelock.Exclusive(lock, true); err != nil {
			closeAndRemove(lock)
			return stem, nil, nil
		}
		// Until it was locked, another app that is starting could take it for a leftover and remove it.
		if _, statErr := os.Stat(lock.Name()); !errors.Is(statErr, fs.ErrNotExist) {
			return stem, lock, nil
		}
		_ = lock.Close()
	}
	return "", nil, fmt.Errorf("no free name for %s", base)
}

func closeAndRemove(f *os.File) {
	if f == nil {
		return
	}
	// Closed first: Windows cannot remove a file that is open.
	_ = f.Close()
	_ = os.Remove(f.Name())
}

// Dir is the folder the logs are in, or empty when none are being saved.
func (d *Diagnostics) Dir() string {
	if d == nil {
		return ""
	}
	return d.dir
}

// PreviousCrash returns when an earlier run ended unexpectedly, and false if none did since the run
// before this one.
func (d *Diagnostics) PreviousCrash() (time.Time, bool) {
	if d == nil || d.previous == nil {
		return time.Time{}, false
	}
	return d.previous.time, true
}

// RecordCrash notes why the app is about to end, for the next run to report. A panic needs no call:
// the Go runtime writes it to the crash file itself.
func (d *Diagnostics) RecordCrash(message string) {
	log.Print(message)
	if d != nil && d.crash != nil {
		_, _ = fmt.Fprintf(d.crash, "%s %s\n", time.Now().Format("2006/01/02 15:04:05"), message)
	}
}

// Fatalf is log.Fatalf for a failure the next run should report. Deferred calls do not run.
func (d *Diagnostics) Fatalf(format string, args ...any) {
	d.RecordCrash(fmt.Sprintf(format, args...))
	os.Exit(1)
}

// Quitting notes that the app is closing as it should. On macOS that ends the process before Close.
func (d *Diagnostics) Quitting() {
	if d != nil && d.lock != nil {
		_, _ = d.lock.WriteString("quit")
	}
}

// Close ends a run that is not crashing. Never defer it: deferred calls run before the runtime
// writes a panic, which would then be lost.
func (d *Diagnostics) Close() {
	if d == nil || d.dir == "" {
		return
	}
	log.SetOutput(os.Stderr)
	if d.crash != nil {
		_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
		info, err := d.crash.Stat()
		_ = d.crash.Close()
		if err == nil && info.Size() == 0 {
			_ = os.Remove(d.crash.Name())
		}
		d.crash = nil
	}
	d.log.close()
	closeAndRemove(d.lock)
	d.lock, d.dir = nil, ""
}
