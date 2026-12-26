package diagnostics

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"time"

	"github.com/slidercad/slidercad/internal/filelock"
)

const (
	lockSuffix    = ".lock"
	logSuffix     = ".log"
	oldLogSuffix  = ".1.log"
	crashSuffix   = ".crash"
	crashedSuffix = ".crashed"
)

// runFile matches the name of a run's file and captures the part all of its files share.
var runFile = regexp.MustCompile(`^(slidercad-\d{8}-\d{6}-\d+(?:-\d+)?)(?:\.lock|\.log|\.1\.log|\.crash|\.crashed)$`)

// crashedRun is an earlier run that ended unexpectedly.
type crashedRun struct {
	stem string
	time time.Time
}

func filePath(dir, stem, suffix string) string {
	return filepath.Join(dir, stem+suffix)
}

// runs returns the names of the runs that have files in dir, the oldest first.
func runs(dir string) []string {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var stems []string
	for _, entry := range entries {
		if m := runFile.FindStringSubmatch(entry.Name()); m != nil && !entry.IsDir() {
			stems = append(stems, m[1])
		}
	}
	slices.Sort(stems)
	return slices.Compact(stems)
}

// lockEnded locks the run called stem if it has ended. Until release, no other app that is starting
// touches its files. A run that is still going returns false.
func lockEnded(dir, stem string) (release func(), ended bool) {
	f, err := os.OpenFile(filePath(dir, stem, lockSuffix), os.O_RDWR, 0)
	if errors.Is(err, fs.ErrNotExist) {
		return func() {}, true
	}
	if err != nil {
		return nil, false
	}
	if filelock.Exclusive(f, false) != nil {
		_ = f.Close()
		return nil, false
	}
	return func() { closeAndRemove(f) }, true
}

// claimCrashes renames the crash file of every run that has ended, so that only this run reports it,
// and returns the latest of those runs. An empty crash file is no crash and is removed. Being killed
// or a power cut leaves one, but so can a crash in a system library, on a thread Go did not start or
// under a graphics driver that takes the signal, so the latest run to leave one is returned as killed.
func claimCrashes(dir string) (latest *crashedRun, killed string) {
	for _, stem := range runs(dir) {
		release, ended := lockEnded(dir, stem)
		if !ended {
			continue
		}
		crash := filePath(dir, stem, crashSuffix)
		if info, err := os.Stat(crash); err == nil {
			switch {
			case info.Size() == 0:
				_ = os.Remove(crash)
				if lock, err := os.Stat(filePath(dir, stem, lockSuffix)); err == nil && lock.Size() == 0 {
					killed = stem
				}
			case os.Rename(crash, filePath(dir, stem, crashedSuffix)) == nil:
				if latest == nil || info.ModTime().After(latest.time) {
					latest = &crashedRun{stem: stem, time: info.ModTime()}
				}
			}
		}
		release()
	}
	return latest, killed
}

// prune removes the files of all but the latest runs, sparing those in keep and any still going.
// What cannot be removed now is tried again by the next run.
func prune(dir string, keep map[string]bool) {
	stems := runs(dir)
	if len(stems) <= keptLaunches {
		return
	}
	for _, stem := range stems[:len(stems)-keptLaunches] {
		if keep[stem] {
			continue
		}
		release, ended := lockEnded(dir, stem)
		if !ended {
			continue
		}
		for _, suffix := range []string{logSuffix, oldLogSuffix, crashSuffix, crashedSuffix} {
			_ = os.Remove(filePath(dir, stem, suffix))
		}
		release()
	}
}
