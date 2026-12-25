//go:build !windows

package main

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

func TestRunPassesTerminationOn(t *testing.T) {
	f := newFixture(t, testBinary(t), true)
	started := filepath.Join(t.TempDir(), "started")
	code := make(chan int, 1)
	go func() { code <- f.l.run([]string{"export", "wait=" + started}) }()
	for deadline := time.Now().Add(5 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("python did not start")
		}
	}
	if err := syscall.Kill(os.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-code:
		if got != 1 {
			t.Errorf("exit code = %d, want 1", got)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("python went on")
	}
}
