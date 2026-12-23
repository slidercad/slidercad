package agent

import (
	"context"
	"fmt"
	"os/exec"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/xpty"
	"github.com/slidercad/slidercad/internal/proctree"
)

const (
	readSize = 32 << 10
	// stopGrace is how long an agent has to save its work after it is asked to end.
	stopGrace = 2 * time.Second
	// The last output can arrive just after the agent exits. It is all here once none has come for
	// drainQuiet, and what comes after drainLimit is from something else the agent left running.
	drainQuiet = 60 * time.Millisecond
	drainLimit = time.Second
)

// size is a terminal's, in characters.
type size struct {
	Cols int `json:"cols"`
	Rows int `json:"rows"`
}

// clamped keeps a size to what a terminal can have. A pane that is not laid out yet reports none.
func (s size) clamped() size {
	return size{Cols: min(max(s.Cols, 20), 1000), Rows: min(max(s.Rows, 5), 1000)}
}

// session is one agent running in a terminal of its own.
type session struct {
	pty  xpty.Pty
	cmd  *exec.Cmd
	tree *proctree.Tree
	// lastOutput is when the agent last printed something, in Unix nanoseconds.
	lastOutput atomic.Int64
	// done closes once the agent has exited and all it printed was passed on.
	done     chan struct{}
	exitCode int
	// stopped is set when SliderCAD ended it.
	stopped atomic.Bool
}

// startSession runs cmd in a new terminal. output gets what it prints, from one goroutine, and may keep
// the slice.
func startSession(cmd *exec.Cmd, dimensions size, output func([]byte)) (*session, error) {
	dimensions = dimensions.clamped()
	pty, err := xpty.NewPty(dimensions.Cols, dimensions.Rows)
	if err != nil {
		return nil, fmt.Errorf("open a terminal: %w", err)
	}
	if err := pty.Start(cmd); err != nil {
		_ = pty.Close()
		return nil, err
	}
	s := &session{pty: pty, cmd: cmd, tree: proctree.Attach(cmd.Process), done: make(chan struct{})}
	s.lastOutput.Store(time.Now().UnixNano())
	go s.read(output)
	go s.wait()
	return s, nil
}

func (s *session) read(output func([]byte)) {
	for {
		chunk := make([]byte, readSize)
		n, err := s.pty.Read(chunk)
		if n > 0 {
			output(chunk[:n])
			s.lastOutput.Store(time.Now().UnixNano())
		}
		if err != nil {
			return
		}
	}
}

// wait closes the terminal once the agent has exited. Its output does not end by itself: SliderCAD holds
// the terminal open too.
func (s *session) wait() {
	_ = xpty.WaitProcess(context.Background(), s.cmd)
	if state := s.cmd.ProcessState; state != nil {
		s.exitCode = state.ExitCode()
	}
	s.tree.Close()
	exited := time.Now()
	for time.Since(exited) < drainLimit {
		quiet := time.Since(time.Unix(0, s.lastOutput.Load()))
		if quiet >= drainQuiet && time.Since(exited) >= drainQuiet {
			break
		}
		time.Sleep(drainQuiet / 4)
	}
	_ = s.pty.Close()
	close(s.done)
}

func (s *session) running() bool {
	select {
	case <-s.done:
		return false
	default:
		return true
	}
}

func (s *session) write(input []byte) {
	// It fails only once the agent has gone, which the page is told of anyway.
	_, _ = s.pty.Write(input)
}

func (s *session) resize(dimensions size) {
	dimensions = dimensions.clamped()
	_ = s.pty.Resize(dimensions.Cols, dimensions.Rows)
}

// stop ends the agent and everything it started, and returns when they have gone.
func (s *session) stop() {
	if !s.running() {
		return
	}
	s.stopped.Store(true)
	s.tree.End(s.done, stopGrace)
	<-s.done
}
