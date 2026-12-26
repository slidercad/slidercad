package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/slidercad/slidercad/internal/config"
)

// The first byte of every message says what the rest is.
const (
	msgInput   = 'i' // from the page: what the user typed
	msgCommand = 'c' // from the page: a command, as JSON
	msgOutput  = 'o' // to the page: what the agent printed
	msgState   = 's' // to the page: a State, as JSON
	msgHistory = 'h' // to the page: what the agent printed before the page connected
)

const (
	// historySize is about how much of what an agent printed is kept, for a page that reloads.
	historySize = 512 << 10
	// outboxSize is how much may wait for the page before the agent has to wait for it too.
	outboxSize = 1 << 20
)

// Conn carries messages between the pane and SliderCAD, each way in the order they were sent. Wails'
// StreamConn is one. A message passed to Send must not be changed afterwards.
type Conn interface {
	Send(message []byte) error
	Receive() ([]byte, error)
}

// State is what the pane shows besides the terminal's text.
//
//ts:export AgentState
type State struct {
	// Looking is set until the agents on this computer are known.
	Looking bool `json:"looking"`
	// Agents are those found on this computer.
	Agents []AgentInfo `json:"agents"`
	// Recent has the IDs of the agents the user has run, the latest first.
	Recent []string `json:"recent"`
	// Session is the one running, or the last one until another starts.
	Session *SessionInfo `json:"session"`
	// Error is a sentence saying why the last start failed.
	Error string `json:"error,omitempty"`
}

// outbox is a connection and what waits to be sent on it.
type outbox struct {
	conn     Conn
	messages [][]byte
	// size is that of the messages, with the one being sent.
	size   int
	closed bool
}

// AgentInfo is one agent found on this computer.
//
//ts:export
type AgentInfo struct {
	ID    string `json:"id"`
	Label string `json:"label"`
	// CanContinue is set when it can reopen its last conversation.
	CanContinue bool `json:"can_continue"`
	// ReloadsSkills is set when a running session notices a changed skill.
	ReloadsSkills bool `json:"reloads_skills"`
}

// SessionInfo is the agent that runs, or ran last.
//
//ts:export AgentSessionInfo
type SessionInfo struct {
	// ID tells sessions apart. Output belongs to the session of the last State before it.
	ID          int    `json:"id"`
	AgentID     string `json:"agent_id"`
	AgentLabel  string `json:"agent_label"`
	CanContinue bool   `json:"can_continue"`
	LibraryID   string `json:"library_id"`
	LibraryName string `json:"library_name"`
	// Folder is where the agent started: the library's.
	Folder string `json:"folder"`
	// StartedAt is in Unix milliseconds.
	StartedAt int64 `json:"started_at"`
	Running   bool  `json:"running"`
	// Stopped and ExitCode say how it ended: by SliderCAD, or by itself with a code.
	Stopped  bool `json:"stopped"`
	ExitCode int  `json:"exit_code"`
}

type pageCommand struct {
	// Type is "start", "stop", "resize", or "look" to look for agents again.
	Type string `json:"type"`
	// Agent and Library are IDs, for "start". Continue reopens the agent's last conversation there.
	Agent    string `json:"agent"`
	Library  string `json:"library"`
	Continue bool   `json:"continue"`
	size
}

// Manager runs the agent of the one AI Agent pane. It outlives the page, so an agent keeps working
// through a reload.
type Manager struct {
	store *config.Store
	// ctx is cancelled when SliderCAD quits.
	ctx    context.Context
	cancel context.CancelFunc
	// look finds the agents and the folders they need on PATH.
	look func(context.Context) ([]installed, []string)

	// startMu keeps one start or stop from overtaking another. It is taken before mu.
	startMu sync.Mutex

	// mu guards what follows. Nothing waits for the page or an agent while holding it, or a page that
	// hangs could keep the user from stopping the agent, or SliderCAD from quitting.
	mu sync.Mutex
	// changed is signalled when the outbox fills or empties, and when something ends.
	changed *sync.Cond
	outbox  *outbox
	looked  bool
	looking bool
	agents  []installed
	folders []string
	// current is the session whose terminal is open, or nil.
	current *session
	// ending is set while SliderCAD ends the current session.
	ending  bool
	info    *SessionInfo
	history []byte
	problem string
	closed  bool
}

func NewManager(store *config.Store) *Manager {
	m := &Manager{store: store, look: func(ctx context.Context) ([]installed, []string) {
		folders := searchFolders(loginShellPath(ctx))
		return findAgents(folders), folders
	}}
	m.ctx, m.cancel = context.WithCancel(context.Background())
	m.changed = sync.NewCond(&m.mu)
	return m
}

// Serve runs the pane's end of a connection until it closes. A page that reloads connects again: it gets
// the state and what the agent has printed, and the connection before it gets nothing more.
func (m *Manager) Serve(conn Conn) {
	out := &outbox{conn: conn}
	m.mu.Lock()
	m.closeOutbox(m.outbox)
	m.outbox = out
	m.problem = ""
	m.sendState()
	m.send(msgHistory, m.history)
	looked := m.looked
	m.mu.Unlock()
	go m.deliver(out)
	if !looked {
		go m.findAgents()
	}

	for {
		message, err := conn.Receive()
		if err != nil {
			break
		}
		if len(message) == 0 {
			continue
		}
		switch message[0] {
		case msgInput:
			if s := m.session(); s != nil {
				s.write(message[1:])
			}
		case msgCommand:
			var cmd pageCommand
			if err := json.Unmarshal(message[1:], &cmd); err != nil {
				log.Printf("AI Agent pane: bad command: %v", err)
				continue
			}
			m.handle(cmd)
		}
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.closeOutbox(out)
}

// deliver sends a connection its messages, in order.
func (m *Manager) deliver(out *outbox) {
	m.mu.Lock()
	defer m.mu.Unlock()
	for {
		for len(out.messages) == 0 && !out.closed {
			m.changed.Wait()
		}
		if out.closed {
			return
		}
		message := out.messages[0]
		out.messages[0] = nil // or the array keeps what was sent in memory
		out.messages = out.messages[1:]
		m.mu.Unlock()
		// It fails only once the page has gone, and the next one gets everything again.
		_ = out.conn.Send(message)
		m.mu.Lock()
		out.size -= len(message)
		m.changed.Broadcast()
	}
}

// closeOutbox drops what waits for a page that has gone. Call it with mu held.
func (m *Manager) closeOutbox(out *outbox) {
	if out == nil {
		return
	}
	out.closed, out.messages = true, nil
	if m.outbox == out {
		m.outbox = nil
	}
	m.changed.Broadcast()
}

func (m *Manager) handle(cmd pageCommand) {
	switch cmd.Type {
	case "look":
		go m.findAgents()
	case "resize":
		if s := m.session(); s != nil {
			s.resize(cmd.size)
		}
	case "stop":
		go m.stop()
	case "start":
		// Not here: it may wait for the last agent to end, and the page still has to be heard.
		go m.start(cmd)
	}
}

// session returns the agent that is running, or nil.
func (m *Manager) session() *session {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current
}

func (m *Manager) findAgents() {
	m.mu.Lock()
	if m.looking || m.closed {
		m.mu.Unlock()
		return
	}
	m.looking = true
	m.sendState()
	m.mu.Unlock()

	agents, folders := m.look(m.ctx)

	m.mu.Lock()
	defer m.mu.Unlock()
	m.agents, m.folders = agents, folders
	m.looking, m.looked = false, true
	m.changed.Broadcast()
	m.sendState()
}

// start replaces the session with a new one, or tells the page why it could not.
func (m *Manager) start(cmd pageCommand) {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	problem := m.replaceSession(cmd)
	if problem == "" {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.problem = problem
	m.sendState()
}

// replaceSession starts a session in place of the current one, or returns a sentence saying why it could
// not. Call it with startMu held.
func (m *Manager) replaceSession(cmd pageCommand) (problem string) {
	m.mu.Lock()
	m.problem = ""
	agent, found := findByID(m.agents, cmd.Agent)
	folders := m.folders
	m.mu.Unlock()
	if !found {
		return "That agent was not found on this computer."
	}
	library, ok := m.store.Get().FindLibrary(cmd.Library)
	if !ok {
		return "That library is no longer in SliderCAD."
	}
	if info, err := os.Stat(library.Path); err != nil || !info.IsDir() {
		return fmt.Sprintf("The folder of %s is missing: %s", library.Name, library.Path)
	}
	var args []string
	if cmd.Continue {
		args = agent.continueArgs
	}
	m.end()

	process := command(agent.path, args)
	process.Dir = library.Path
	process.Env = environment(os.Environ(), folders)

	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return "SliderCAD is closing."
	}
	info := &SessionInfo{
		AgentID:     agent.ID,
		AgentLabel:  agent.Label,
		CanContinue: len(agent.continueArgs) > 0,
		LibraryID:   library.ID,
		LibraryName: library.Name,
		Folder:      library.Path,
		StartedAt:   time.Now().UnixMilli(),
		Running:     true,
	}
	if m.info != nil {
		info.ID = m.info.ID + 1
	}
	// Its output waits for mu, so the page hears of the session first.
	s, err := startSession(process, cmd.size, func(output []byte) { m.print(info, output) })
	if err != nil {
		return fmt.Sprintf("Could not start %s: %v", agent.Label, err)
	}
	m.current, m.info, m.history, m.problem = s, info, nil, ""
	m.sendState()
	go m.watch(s, info)
	go m.remember(agent.ID)
	return ""
}

// remember puts an agent first among those the user has run, so it starts by itself next time.
func (m *Manager) remember(id string) {
	if recent := m.store.Get().RecentAgents; len(recent) > 0 && recent[0] == id {
		return
	}
	_, err := m.store.Update(func(c *config.Config) {
		others := slices.DeleteFunc(c.RecentAgents, func(other string) bool { return other == id })
		c.RecentAgents = append([]string{id}, others...)
	})
	if err != nil {
		log.Printf("AI Agent pane: could not save the choice of agent: %v", err)
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sendState()
}

// print passes on what a session's agent printed.
func (m *Manager) print(info *SessionInfo, output []byte) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.info != info {
		return
	}
	m.history = append(m.history, output...)
	if len(m.history) > 2*historySize {
		m.history = append([]byte(nil), m.history[len(m.history)-historySize:]...)
	}
	over := func(limit int) bool { return m.outbox != nil && m.outbox.size > limit }
	// The page gets the last lines of an agent that exits even when it is behind, but not all that something
	// the agent left running may print.
	if m.ending && over(outboxSize) || over(2*outboxSize) {
		return
	}
	m.send(msgOutput, output)
	// An agent that prints faster than the page can show waits, as in any terminal.
	for over(outboxSize) && m.current != nil && !m.current.hasExited() && !m.ending && m.info == info {
		m.changed.Wait()
	}
}

// watch tells the page when a session ends.
func (m *Manager) watch(s *session, info *SessionInfo) {
	<-s.exited
	m.mu.Lock()
	// Its last output must be read before its terminal closes, however far behind the page is.
	m.changed.Broadcast()
	m.mu.Unlock()

	<-s.done
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == s {
		m.current = nil
	}
	info.Running, info.Stopped, info.ExitCode = false, s.stopped.Load(), s.exitCode
	if m.info == info {
		m.sendState()
	}
}

func (m *Manager) stop() {
	m.startMu.Lock()
	defer m.startMu.Unlock()
	m.end()
}

// end ends the current session, if there is one, and returns when it has gone. Call it with startMu held.
//
// Meanwhile what the agent prints is read even if the page takes none of it, and dropped once too much
// waits. The agent could not finish otherwise, and on macOS not even be killed: a program there is not
// gone until its terminal's output has been read.
func (m *Manager) end() {
	s := m.session()
	if s == nil {
		return
	}
	m.setEnding(true)
	s.stop()
	m.setEnding(false)
}

func (m *Manager) setEnding(ending bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ending = ending
	m.changed.Broadcast()
}

// Close stops the agent for good, and a search for agents with the shell it runs, when SliderCAD quits.
func (m *Manager) Close() {
	m.cancel()
	m.mu.Lock()
	m.closed = true
	m.mu.Unlock()
	m.stop()

	m.mu.Lock()
	defer m.mu.Unlock()
	for m.looking {
		m.changed.Wait()
	}
}

// sendState sends the pane its State. Call it with mu held.
func (m *Manager) sendState() {
	state := State{
		Looking: m.looking || !m.looked,
		Agents:  make([]AgentInfo, 0, len(m.agents)),
		Recent:  append([]string{}, m.store.Get().RecentAgents...),
		Session: m.info,
		Error:   m.problem,
	}
	for _, agent := range m.agents {
		state.Agents = append(state.Agents, AgentInfo{
			ID:            agent.ID,
			Label:         agent.Label,
			CanContinue:   len(agent.continueArgs) > 0,
			ReloadsSkills: agent.reloadsSkills,
		})
	}
	data, err := json.Marshal(state)
	if err != nil {
		log.Printf("AI Agent pane: %v", err)
		return
	}
	m.send(msgState, data)
}

// send puts a message in the page's outbox, if there is one to hear it. Call it with mu held.
func (m *Manager) send(kind byte, data []byte) {
	if m.outbox == nil {
		return
	}
	message := append(append(make([]byte, 0, len(data)+1), kind), data...)
	m.outbox.messages = append(m.outbox.messages, message)
	m.outbox.size += len(message)
	m.changed.Broadcast()
}
