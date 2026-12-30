package agent

import (
	"context"
	"os"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/shellpath"
)

// TerminalState is what the Terminal pane shows besides the terminal's text.
//
//ts:export TerminalState
type TerminalState struct {
	// Session is the one running, or the last one until another starts.
	Session *TerminalSessionInfo `json:"session"`
	// Error is a sentence saying why the last start failed.
	Error string `json:"error,omitempty"`
}

// TerminalSessionInfo is the shell session that runs, or ran last.
//
//ts:export TerminalSessionInfo
type TerminalSessionInfo struct {
	// ID tells sessions apart. Output belongs to the session of the last TerminalState before it.
	ID         int    `json:"id"`
	ShellLabel string `json:"shell_label"`
	// The library is left out when the shell started in the home folder.
	LibraryID   string `json:"library_id,omitempty"`
	LibraryName string `json:"library_name,omitempty"`
	// Folder is where the shell started.
	Folder string `json:"folder"`
	// StartedAt is in Unix milliseconds.
	StartedAt int64 `json:"started_at"`
	Running   bool  `json:"running"`
	// How it ended: stopped by SliderCAD, or by itself with an exit code.
	Stopped  bool `json:"stopped"`
	ExitCode int  `json:"exit_code"`
}

// shell is the program the Terminal pane runs. SliderCAD chooses it, never the page.
type shell struct {
	path  string
	args  []string
	label string
}

// TerminalManager runs the user's shell in the one Terminal pane.
type TerminalManager struct {
	pane[TerminalSessionInfo]
	store *config.Store
	// look finds the folders for PATH. It runs the user's shell, so only a start calls it.
	look func(context.Context) []string
	// folders is what look found, once a start has needed it. The pane's startMu guards it.
	folders []string
}

func NewTerminalManager(store *config.Store) *TerminalManager {
	m := &TerminalManager{store: store, look: func(ctx context.Context) []string {
		return searchFolders(shellpath.LoginPATH(ctx))
	}}
	m.name, m.replace = "Terminal", m.replaceSession
	m.state = func() any { return TerminalState{Session: m.info, Error: m.problem} }
	m.ended = func(info *TerminalSessionInfo, stopped bool, exitCode int) {
		info.Running, info.Stopped, info.ExitCode = false, stopped, exitCode
	}
	m.init()
	return m
}

// Serve runs the pane's end of a connection until it closes. It starts nothing until the page asks.
func (m *TerminalManager) Serve(conn Conn) {
	m.receive(m.connect(conn), m.handle)
}

// replaceSession starts a shell in place of the current one, or returns a sentence saying why it could
// not. Call it with startMu held.
func (m *TerminalManager) replaceSession(cmd pageCommand) (problem string) {
	library, problem := m.startLibrary(cmd.Library)
	if problem != "" {
		return problem
	}
	if m.folders == nil {
		m.folders = m.look(m.ctx)
	}
	sh := findShell(m.folders)
	m.end()

	process := command(sh.path, sh.args)
	process.Dir = library.Path
	process.Env = environment(os.Environ(), m.folders)
	return m.run(process, cmd.size, program{name: sh.label, path: sh.path}, &TerminalSessionInfo{
		ID:          m.nextID,
		ShellLabel:  sh.label,
		LibraryID:   library.ID,
		LibraryName: library.Name,
		Folder:      library.Path,
		StartedAt:   time.Now().UnixMilli(),
		Running:     true,
	})
}

// startLibrary returns the library to start in, or a sentence saying why it cannot. With no ID that is the
// first one whose folder exists, or else the home folder, as a library with only a path.
func (m *TerminalManager) startLibrary(id string) (library config.Library, problem string) {
	if id != "" {
		return findLibrary(m.store, id)
	}
	for _, library := range m.store.Get().Libraries {
		if isFolder(library.Path) {
			return library, ""
		}
	}
	home, err := os.UserHomeDir()
	if err != nil || !isFolder(home) {
		return config.Library{}, "Your home folder was not found."
	}
	return config.Library{Path: home}, ""
}
