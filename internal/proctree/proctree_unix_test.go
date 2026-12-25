//go:build !windows

package proctree

import (
	"bufio"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// startTree runs a shell that prints the ID of a child it leaves in the background, then runs last. Neither
// ends when asked to.
func startTree(t *testing.T, last string) (tree *Tree, child int, exited chan struct{}) {
	t.Helper()
	cmd := exec.Command("/bin/sh", "-c", "trap '' HUP; sleep 30 </dev/null >/dev/null 2>&1 & echo $!; "+last)
	Configure(cmd)
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	tree = Attach(cmd.Process)
	line, _ := bufio.NewReader(output).ReadString('\n')
	if child, err = strconv.Atoi(strings.TrimSpace(line)); err != nil {
		t.Fatal(err)
	}
	exited = make(chan struct{})
	go func() {
		_ = cmd.Wait()
		tree.Close()
		close(exited)
	}()
	return tree, child, exited
}

func expectEnd(t *testing.T, child int, exited chan struct{}) {
	t.Helper()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		t.Fatal("the process still runs")
	}
	for deadline := time.Now().Add(5 * time.Second); syscall.Kill(child, 0) == nil; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("what it started still runs")
		}
	}
}

func TestCloseEndsWhatAProcessLeftRunning(t *testing.T) {
	_, child, exited := startTree(t, "exit")
	expectEnd(t, child, exited)
}

func TestEndKillsATreeThatDoesNotEndWhenAsked(t *testing.T) {
	tree, child, exited := startTree(t, "sleep 30")
	tree.End(exited, 50*time.Millisecond)
	expectEnd(t, child, exited)
}
