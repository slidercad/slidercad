package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"os/exec"
	"sync"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/x/xpty"
	"github.com/slidercad/slidercad/internal/proctree"
)

const (
	readSize = 32 << 10
	// stopGrace is how long a program has to save its work after it is asked to end.
	stopGrace = 2 * time.Second
	// The last output can arrive just after the program exits. It is all here once none has come for
	// drainQuiet, and what comes after drainLimit is from something else the program left running.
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

// session is one program, an agent or the user's shell, running in a terminal of its own.
type session struct {
	// name is that of its pane, for the log. What is typed and printed never goes there.
	name string
	pty  xpty.Pty
	cmd  *exec.Cmd
	tree *proctree.Tree
	// lastOutput is when the program last printed something, in Unix nanoseconds.
	lastOutput atomic.Int64
	// exited closes once the program and what it started have ended. Its last output may still be on its way.
	exited chan struct{}
	// inputDone and outputDone close once the terminal is no longer written to, and no longer read.
	inputDone, outputDone chan struct{}
	// done closes once the program has exited and all it printed was passed on.
	done     chan struct{}
	exitCode int
	// stopped is set when SliderCAD ended it.
	stopped atomic.Bool

	// mu guards what follows, and keeps the terminal from closing during a resize.
	mu sync.Mutex
	// changed is signalled when there is input, and when the program has exited.
	changed *sync.Cond
	// input is what the user typed that the program has not been given yet.
	input []byte
	// closing is set before the terminal closes. On Windows a closed one must not be used again.
	closing bool
}

// startSession runs cmd in a new terminal, for the pane of that name. output gets what it prints, from one goroutine, and may keep
// the slice.
func startSession(name string, cmd *exec.Cmd, dimensions size, output func([]byte)) (*session, error) {
	dimensions = dimensions.clamped()
	pty, err := xpty.NewPty(dimensions.Cols, dimensions.Rows)
	if err != nil {
		return nil, fmt.Errorf("open a terminal: %w", err)
	}
	if err := pty.Start(cmd); err != nil {
		_ = pty.Close()
		return nil, err
	}
	s := &session{
		name:       name,
		pty:        pty,
		cmd:        cmd,
		tree:       proctree.Attach(cmd.Process),
		exited:     make(chan struct{}),
		inputDone:  make(chan struct{}),
		outputDone: make(chan struct{}),
		done:       make(chan struct{}),
	}
	s.changed = sync.NewCond(&s.mu)
	s.lastOutput.Store(time.Now().UnixNano())
	go s.read(output)
	go s.passInput()
	go s.wait()
	return s, nil
}

func (s *session) read(output func([]byte)) {
	defer close(s.outputDone)
	for {
		chunk := make([]byte, readSize)
		n, err := s.pty.Read(chunk)
		if n > 0 {
			output(chunk[:n])
			s.lastOutput.Store(time.Now().UnixNano())
		}
		if err != nil {
			expected := errors.Is(err, io.EOF) || isHangup(err)
			if !expected && !s.isClosing() && !s.hasExited() {
				log.Printf("%s pane: could not read from the terminal: %v", s.name, err)
			}
			return
		}
	}
}

// wait closes the terminal once the program has exited. Its output does not end by itself: SliderCAD holds
// the terminal open too.
func (s *session) wait() {
	err := xpty.WaitProcess(context.Background(), s.cmd)
	if state := s.cmd.ProcessState; state != nil {
		s.exitCode = state.ExitCode()
	} else if err != nil {
		log.Printf("%s pane: could not wait for the program: %v", s.name, err)
	}
	s.tree.Close()
	s.mu.Lock()
	s.closing = true
	s.changed.Broadcast()
	s.mu.Unlock()
	close(s.exited)
	exited := time.Now()
	for time.Since(exited) < drainLimit {
		quiet := time.Since(time.Unix(0, s.lastOutput.Load()))
		if quiet >= drainQuiet && time.Since(exited) >= drainQuiet {
			break
		}
		time.Sleep(drainQuiet / 4)
	}
	// Something that got away from the program may hold the terminal open. Closing it ends a write that is
	// stuck, and usually a read.
	waitAtMost(drainLimit, s.inputDone)
	_ = s.pty.Close()
	waitAtMost(drainLimit, s.outputDone)
	close(s.done)
}

func waitAtMost(limit time.Duration, done <-chan struct{}) {
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// write takes what the user typed, for passInput. It does not wait for the program to read it.
func (s *session) write(input []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.input = append(s.input, input...)
	s.changed.Signal()
}

// passInput gives the program what the user typed, until it exits.
func (s *session) passInput() {
	defer close(s.inputDone)
	for {
		s.mu.Lock()
		for len(s.input) == 0 && !s.closing {
			s.changed.Wait()
		}
		input, closing := s.input, s.closing
		s.input = nil
		s.mu.Unlock()
		if closing {
			return
		}
		if _, err := s.pty.Write(input); err != nil && !s.isClosing() {
			log.Printf("%s pane: could not write to the terminal: %v", s.name, err)
		}
	}
}

// isClosing reports whether the terminal is being closed, when using it may fail.
func (s *session) isClosing() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closing
}

func (s *session) resize(dimensions size) {
	dimensions = dimensions.clamped()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closing {
		return
	}
	if err := s.pty.Resize(dimensions.Cols, dimensions.Rows); err != nil {
		log.Printf("%s pane: could not resize the terminal: %v", s.name, err)
	}
}

// hasExited reports whether the program has ended. Its last output may still be on its way.
func (s *session) hasExited() bool {
	select {
	case <-s.exited:
		return true
	default:
		return false
	}
}

// stop ends the program and everything it started, and returns when they have gone.
func (s *session) stop() {
	if !s.hasExited() {
		s.stopped.Store(true)
		s.tree.End(s.exited, stopGrace)
	}
	<-s.done
}
