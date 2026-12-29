// Package agent runs the user's own AI coding agent in a terminal for the AI Agent pane. The agent is
// the one already installed, with its own sign-in, settings and history: SliderCAD finds it, starts
// it in a library's folder, and passes what it prints and what the user types back and forth. The
// Terminal pane runs the user's shell the same way.
//
// A session can run anything the user can, so nothing here is reachable over HTTP. The desktop shell
// connects the panes through the webview, and server builds do not compile this package at all.
package agent

import (
	"os/exec"
	"path/filepath"
	"slices"
)

// Agent is a coding agent SliderCAD knows how to start.
type Agent struct {
	ID    string
	Label string
	// command is the name the agent is installed under.
	command string
	// continueArgs reopen its last conversation in the folder it starts in. None when it cannot, or
	// when how to is not documented.
	continueArgs []string
	// reloadsSkills is set for one that is documented to notice a changed skill while it runs. The
	// others need a new session.
	reloadsSkills bool
}

// known is every agent the pane can start. The page names one by ID and never sends a command.
var known = []Agent{
	{ID: "claude", Label: "Claude Code", command: "claude", continueArgs: []string{"--continue"}, reloadsSkills: true},
	{ID: "codex", Label: "Codex", command: "codex", continueArgs: []string{"resume", "--last"}, reloadsSkills: true},
	{ID: "gemini", Label: "Gemini CLI", command: "gemini", continueArgs: []string{"--resume", "latest"}},
	{ID: "antigravity", Label: "Antigravity", command: "agy", continueArgs: []string{"--continue"}},
	{ID: "copilot", Label: "GitHub Copilot", command: "copilot", continueArgs: []string{"--continue"}},
	{ID: "cursor", Label: "Cursor", command: "cursor-agent"},
	{ID: "opencode", Label: "OpenCode", command: "opencode"},
}

// installed is an agent found on this computer.
type installed struct {
	Agent
	// path is its program, in full.
	path string
}

// findAgents returns the known agents whose program is in one of the folders, the first folder first.
func findAgents(folders []string) []installed {
	var found []installed
	for _, agent := range known {
		if path := findProgram(folders, agent.command); path != "" {
			found = append(found, installed{Agent: agent, path: path})
		}
	}
	return found
}

// findProgram returns the program of that name in the first folder that has it, in full, or "".
func findProgram(folders []string, name string) string {
	for _, folder := range folders {
		if !filepath.IsAbs(folder) {
			continue
		}
		// With a full path LookPath only checks the file, adding .exe or .cmd on Windows.
		if path, err := exec.LookPath(filepath.Join(folder, name)); err == nil && !isInstaller(path) {
			return path
		}
	}
	return ""
}

// isInstaller reports whether a program only offers to install the agent it is named after. VS Code puts
// one for GitHub Copilot on PATH, for people who may never have heard of it.
func isInstaller(path string) bool {
	target, err := filepath.EvalSymlinks(path)
	return err == nil && filepath.Base(filepath.Dir(target)) == "copilot-shim"
}

func findByID(agents []installed, id string) (installed, bool) {
	i := slices.IndexFunc(agents, func(a installed) bool { return a.ID == id })
	if i < 0 {
		return installed{}, false
	}
	return agents[i], true
}
