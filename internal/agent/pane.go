package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"os/exec"
	"sync"

	"github.com/slidercad/slidercad/internal/config"
)

// The first byte of every message says what the rest is.
const (
	msgInput   = 'i' // from the page: what the user typed
	msgCommand = 'c' // from the page: a command, as JSON
	msgOutput  = 'o' // to the page: what the program printed
	msgState   = 's' // to the page: the pane's state, as JSON
	msgHistory = 'h' // to the page: what the program printed before the page connected
)

const (
	// historySize is about how much of what a program printed is kept, for a page that reloads.
	historySize = 512 << 10
	// outboxSize is how much may wait for the page before the program has to wait for it too.
	outboxSize = 1 << 20
)

// Conn carries messages between a pane and SliderCAD, each way in the order they were sent. Wails'
// StreamConn is one. A message passed to Send must not be changed afterwards.
type Conn interface {
	Send(message []byte) error
	Receive() ([]byte, error)
}

// outbox is a connection and what waits to be sent on it.
type outbox struct {
	conn     Conn
	messages [][]byte
	// size is that of the messages, with the one being sent.
	size   int
	closed bool
}

type pageCommand struct {
	// Type is "start", "stop" or "resize", or in the AI Agent pane "look" to look for agents again.
	Type string `json:"type"`
	// Library is an ID, for "start".
	Library string `json:"library"`
	// Agent is an ID too, and Continue reopens its last conversation. Only the AI Agent pane has them.
	Agent    string `json:"agent"`
	Continue bool   `json:"continue"`
	size
}

// pane runs the one program of a pane, in a terminal, and connects it to the page. It outlives the page, so
// the program keeps working through a reload. Info is what the page is told of a session.
type pane[Info any] struct {
	// name is the pane's, for the log.
	name string
	// state returns what the page is shown besides the terminal's text. It is called with mu held.
	state func() any
	// replace starts a session in place of the current one, or returns a sentence saying why it could not.
	// It is called with startMu held.
	replace func(pageCommand) (problem string)
	// ended records in a session's info how it ended. It is called with mu held.
	ended func(info *Info, stopped bool, exitCode int)
	// ctx is cancelled when SliderCAD quits.
	ctx    context.Context
	cancel context.CancelFunc

	// startMu keeps one start or stop from overtaking another. It is taken before mu.
	startMu sync.Mutex
	// nextID is the ID of the session that starts next. startMu guards it.
	nextID int

	// mu guards what follows. Nothing waits for the page or a program while holding it, or a page that
	// hangs could keep the user from stopping the program, or SliderCAD from quitting.
	mu sync.Mutex
	// changed is signalled when the outbox fills or empties, and when something ends.
	changed *sync.Cond
	outbox  *outbox
	// current is the session whose terminal is open, or nil.
	current *session
	// ending is set while SliderCAD ends the current session.
	ending bool
	// info is that of the current session, or of the last one until another starts.
	info    *Info
	history []byte
	// problem is a sentence saying why the last start failed.
	problem string
	closed  bool
}

func (p *pane[Info]) init() {
	p.ctx, p.cancel = context.WithCancel(context.Background())
	p.changed = sync.NewCond(&p.mu)
}

// connect makes conn the page's connection. A page that reloads connects again: it gets the state and what
// the program has printed, and the connection before it gets nothing more.
func (p *pane[Info]) connect(conn Conn) *outbox {
	out := &outbox{conn: conn}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeOutbox(p.outbox)
	p.outbox = out
	p.problem = ""
	p.sendState()
	p.send(msgHistory, p.history)
	go p.deliver(out)
	return out
}

// receive takes what the page sends on a connection until it closes, and passes commands to handle.
func (p *pane[Info]) receive(out *outbox, handle func(pageCommand)) {
	for {
		message, err := out.conn.Receive()
		if err != nil {
			break
		}
		if len(message) == 0 {
			continue
		}
		switch message[0] {
		case msgInput:
			if s := p.session(); s != nil {
				s.write(message[1:])
			}
		case msgCommand:
			var cmd pageCommand
			if err := json.Unmarshal(message[1:], &cmd); err != nil {
				log.Printf("%s pane: bad command: %v", p.name, err)
				continue
			}
			handle(cmd)
		}
		// The page gets nothing more on this connection. Ending it has the page connect again.
		if p.isClosed(out) {
			break
		}
	}

	p.mu.Lock()
	defer p.mu.Unlock()
	p.closeOutbox(out)
}

func (p *pane[Info]) isClosed(out *outbox) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return out.closed
}

// deliver sends a connection its messages, in order.
func (p *pane[Info]) deliver(out *outbox) {
	p.mu.Lock()
	defer p.mu.Unlock()
	for {
		for len(out.messages) == 0 && !out.closed {
			p.changed.Wait()
		}
		if out.closed {
			return
		}
		message := out.messages[0]
		out.messages[0] = nil // or the array keeps what was sent in memory
		out.messages = out.messages[1:]
		p.mu.Unlock()
		err := out.conn.Send(message)
		p.mu.Lock()
		if out.closed {
			return
		}
		if err != nil {
			// The next connection gets everything again.
			log.Printf("%s pane: stream send failed: %v", p.name, err)
			p.closeOutbox(out)
			return
		}
		out.size -= len(message)
		p.changed.Broadcast()
	}
}

// closeOutbox drops what waits for a page that has gone. Call it with mu held.
func (p *pane[Info]) closeOutbox(out *outbox) {
	if out == nil {
		return
	}
	out.closed, out.messages = true, nil
	if p.outbox == out {
		p.outbox = nil
	}
	p.changed.Broadcast()
}

// handle carries out the commands every pane has.
func (p *pane[Info]) handle(cmd pageCommand) {
	switch cmd.Type {
	case "resize":
		if s := p.session(); s != nil {
			s.resize(cmd.size)
		}
	case "stop":
		go p.stop()
	case "start":
		// Not here: it may wait for the last session to end, and the page still has to be heard.
		go p.start(cmd)
	}
}

// session returns the one that is running, or nil.
func (p *pane[Info]) session() *session {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.current
}

// start replaces the session with a new one, or tells the page why it could not.
func (p *pane[Info]) start(cmd pageCommand) {
	p.startMu.Lock()
	defer p.startMu.Unlock()
	p.mu.Lock()
	p.problem = ""
	p.mu.Unlock()
	problem := p.replace(cmd)
	if problem == "" {
		return
	}
	log.Printf("%s pane: %s", p.name, problem)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.problem = problem
	p.sendState()
}

// run starts process as the pane's session, or returns a sentence saying why it could not. started
// describes the program in it. Call it with startMu held, once the session before has ended.
func (p *pane[Info]) run(process *exec.Cmd, dimensions size, started program, info *Info) (problem string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return "SliderCAD is closing."
	}
	// Its output waits for mu, so the page hears of the session first.
	s, err := startSession(p.name, process, dimensions, func(output []byte) { p.print(info, output) })
	if err != nil {
		return fmt.Sprintf("Could not start %s: %v", started.name, err)
	}
	log.Printf("%s pane: started %s", p.name, started)
	p.nextID++
	p.current, p.info, p.history = s, info, nil
	p.sendState()
	go p.watch(s, started, info)
	return ""
}

// print passes on what a session's program printed.
func (p *pane[Info]) print(info *Info, output []byte) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.info != info {
		return
	}
	p.history = append(p.history, output...)
	if len(p.history) > 2*historySize {
		p.history = append([]byte(nil), p.history[len(p.history)-historySize:]...)
	}
	over := func(limit int) bool { return p.outbox != nil && p.outbox.size > limit }
	// The page gets the last lines of a program that exits even when it is behind, but not all that something
	// the program left running may print.
	if p.ending && over(outboxSize) || over(2*outboxSize) {
		return
	}
	p.send(msgOutput, output)
	// A program that prints faster than the page can show waits, as in any terminal.
	for over(outboxSize) && p.current != nil && !p.current.hasExited() && !p.ending && p.info == info {
		p.changed.Wait()
	}
}

// watch tells the page when a session ends.
func (p *pane[Info]) watch(s *session, started program, info *Info) {
	<-s.exited
	p.mu.Lock()
	// Its last output must be read before its terminal closes, however far behind the page is.
	p.changed.Broadcast()
	p.mu.Unlock()

	<-s.done
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.current == s {
		p.current = nil
	}
	stopped := s.stopped.Load()
	if s.exitCode != 0 && !stopped {
		log.Printf("%s pane: %s ended with exit code %d", p.name, started, s.exitCode)
	}
	p.ended(info, stopped, s.exitCode)
	if p.info == info {
		p.sendState()
	}
}

func (p *pane[Info]) stop() {
	p.startMu.Lock()
	defer p.startMu.Unlock()
	p.end()
}

// end ends the current session, if there is one, and returns when it has gone. Call it with startMu held.
//
// Meanwhile what the program prints is read even if the page takes none of it, and dropped once too much
// waits. The program could not finish otherwise, and on macOS not even be killed: a program there is not
// gone until its terminal's output has been read.
func (p *pane[Info]) end() {
	s := p.session()
	if s == nil {
		return
	}
	p.setEnding(true)
	s.stop()
	p.setEnding(false)
}

func (p *pane[Info]) setEnding(ending bool) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.ending = ending
	p.changed.Broadcast()
}

// Close stops the program for good, when SliderCAD quits.
func (p *pane[Info]) Close() {
	p.cancel()
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.stop()
}

// sendState sends the page the pane's state. Call it with mu held.
func (p *pane[Info]) sendState() {
	data, err := json.Marshal(p.state())
	if err != nil {
		log.Printf("%s pane: %v", p.name, err)
		return
	}
	p.send(msgState, data)
}

// send puts a message in the page's outbox, if there is one to hear it. Call it with mu held.
func (p *pane[Info]) send(kind byte, data []byte) {
	if p.outbox == nil {
		return
	}
	message := append(append(make([]byte, 0, len(data)+1), kind), data...)
	p.outbox.messages = append(p.outbox.messages, message)
	p.outbox.size += len(message)
	p.changed.Broadcast()
}

// findLibrary returns the library a session is to start in, or a sentence saying why it cannot.
func findLibrary(store *config.Store, id string) (library config.Library, problem string) {
	library, ok := store.Get().FindLibrary(id)
	if !ok {
		return library, "That library is no longer in SliderCAD."
	}
	if !isFolder(library.Path) {
		return library, fmt.Sprintf("The folder of %s is missing: %s", library.Name, library.Path)
	}
	return library, ""
}

func isFolder(path string) bool {
	info, err := os.Stat(path)
	return err == nil && info.IsDir()
}
