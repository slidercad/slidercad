package agent

import (
	"context"
	"log"
	"os"
	"runtime"
	"slices"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/diagnostics"
	"github.com/slidercad/slidercad/internal/shellpath"
)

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
	// Path is its program, with the home folder as "~".
	Path string `json:"path,omitempty"`
	// Version is what the program says of its version. Left out when it does not say.
	Version string `json:"version,omitempty"`
}

// SessionInfo is the agent that runs, or ran last.
//
//ts:export AgentSessionInfo
type SessionInfo struct {
	// ID tells sessions apart. Output belongs to the session of the last State before it.
	ID         int    `json:"id"`
	AgentID    string `json:"agent_id"`
	AgentLabel string `json:"agent_label"`
	// AgentPath is the program that was started, as in AgentInfo.
	AgentPath string `json:"agent_path,omitempty"`
	// AgentVersion is that program's, as in AgentInfo.
	AgentVersion string `json:"agent_version,omitempty"`
	CanContinue  bool   `json:"can_continue"`
	LibraryID    string `json:"library_id"`
	LibraryName  string `json:"library_name"`
	// Folder is where the agent started: the library's.
	Folder string `json:"folder"`
	// StartedAt is in Unix milliseconds.
	StartedAt int64 `json:"started_at"`
	Running   bool  `json:"running"`
	// How it ended: stopped by SliderCAD, or by itself with an exit code.
	Stopped  bool `json:"stopped"`
	ExitCode int  `json:"exit_code"`
}

// Manager runs the agent of the one AI Agent pane.
type Manager struct {
	pane[SessionInfo]
	store *config.Store
	// look finds the agents and the folders they need on PATH.
	look func(context.Context) ([]installed, []string)

	// The pane's mu guards what follows.
	looked  bool
	looking bool
	agents  []installed
	folders []string
}

func NewManager(store *config.Store) *Manager {
	m := &Manager{store: store, look: func(ctx context.Context) ([]installed, []string) {
		folders := searchFolders(shellpath.LoginPATH(ctx))
		home, _ := os.UserHomeDir()
		agents := findAgents(folders, bundledPrograms(runtime.GOOS, home))
		probeVersions(ctx, agents, folders)
		return agents, folders
	}}
	m.name, m.state, m.replace = "AI Agent", m.currentState, m.replaceSession
	m.ended = func(info *SessionInfo, stopped bool, exitCode int) {
		info.Running, info.Stopped, info.ExitCode = false, stopped, exitCode
	}
	m.init()
	return m
}

// Serve runs the pane's end of a connection until it closes.
func (m *Manager) Serve(conn Conn) {
	out := m.connect(conn)
	m.mu.Lock()
	looked := m.looked
	m.mu.Unlock()
	if !looked {
		go m.findAgents()
	}
	m.receive(out, m.handle)
}

func (m *Manager) handle(cmd pageCommand) {
	if cmd.Type == "look" {
		go m.findAgents()
		return
	}
	m.pane.handle(cmd)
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
	for i := range agents {
		agents[i].shownPath = diagnostics.RedactHome(agents[i].path)
	}
	if m.ctx.Err() == nil {
		log.Printf("%s pane: agents: %s", m.name, describeAgents(agents))
	}

	m.mu.Lock()
	defer m.mu.Unlock()
	m.agents, m.folders = agents, folders
	m.looking, m.looked = false, true
	m.changed.Broadcast()
	m.sendState()
}

// DiagnosticFields returns the agents found so far, for the diagnostics report. It never looks for any.
func (m *Manager) DiagnosticFields() []diagnostics.Field {
	m.mu.Lock()
	defer m.mu.Unlock()
	value := "not checked yet"
	if m.looked {
		value = describeAgents(m.agents)
	}
	return []diagnostics.Field{{Name: "AI agents", Value: value}}
}

// replaceSession starts an agent in place of the current one, or returns a sentence saying why it could
// not. Call it with startMu held.
func (m *Manager) replaceSession(cmd pageCommand) (problem string) {
	m.mu.Lock()
	agent, found := findByID(m.agents, cmd.Agent)
	folders := m.folders
	m.mu.Unlock()
	if !found {
		return "That agent was not found on this computer."
	}
	library, problem := findLibrary(m.store, cmd.Library)
	if problem != "" {
		return problem
	}
	var args []string
	if cmd.Continue {
		args = agent.continueArgs
	}
	m.end()

	process := command(agent.path, args)
	process.Dir = library.Path
	process.Env = environment(os.Environ(), folders)

	started := program{name: agent.Label, version: agent.version, path: agent.path}
	problem = m.run(process, cmd.size, started, &SessionInfo{
		ID:           m.nextID,
		AgentID:      agent.ID,
		AgentLabel:   agent.Label,
		AgentPath:    agent.shownPath,
		AgentVersion: agent.version,
		CanContinue:  len(agent.continueArgs) > 0,
		LibraryID:    library.ID,
		LibraryName:  library.Name,
		Folder:       library.Path,
		StartedAt:    time.Now().UnixMilli(),
		Running:      true,
	})
	if problem == "" {
		go m.remember(agent.ID)
	}
	return problem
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

// Close stops the agent for good, and a search for agents with the shell it runs, when SliderCAD quits.
func (m *Manager) Close() {
	m.pane.Close()
	m.mu.Lock()
	defer m.mu.Unlock()
	for m.looking {
		m.changed.Wait()
	}
}

// currentState returns the pane's State. Call it with mu held.
func (m *Manager) currentState() any {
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
			Path:          agent.shownPath,
			Version:       agent.version,
		})
	}
	return state
}
