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
	"strings"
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
	// path is its program, in full, and shownPath the same with the home folder as "~", for the page.
	path, shownPath string
	// version is what it says of its version, or "" when it does not.
	version string
}

// program describes a program for the log and the diagnostics report.
type program struct {
	name, version, path string
}

func (p program) String() string {
	name := p.name
	if p.version != "" {
		name += " " + p.version
	}
	return name + " (" + p.path + ")"
}

// describeAgents lists agents for the log and the diagnostics report.
func describeAgents(agents []installed) string {
	if len(agents) == 0 {
		return "none found"
	}
	described := make([]string, len(agents))
	for i, agent := range agents {
		described[i] = program{name: agent.ID, version: agent.version, path: agent.path}.String()
	}
	return strings.Join(described, ", ")
}

// findAgents returns the known agents whose program is in one of the folders, the first folder first. For
// an agent in none of them it tries its bundled programs, listed in full by agent ID. It runs nothing.
func findAgents(folders []string, bundled map[string][]string) []installed {
	var found []installed
	for _, agent := range known {
		path := findProgram(folders, agent.command)
		for _, candidate := range bundled[agent.ID] {
			if path == "" {
				path = usableProgram(candidate)
			}
		}
		if path != "" {
			found = append(found, installed{Agent: agent, path: path})
		}
	}
	return found
}

// bundledPrograms returns where desktop apps keep an agent's program of their own. Only that program is used:
// the folders must not get on PATH, where the other programs in them would hide the user's.
func bundledPrograms(system, home string) map[string][]string {
	if system != "darwin" {
		return nil
	}
	var codex []string
	for _, program := range []string{
		"Applications/ChatGPT.app/Contents/Resources/codex-cli/CodexCLI.app/Contents/MacOS/codex",
		"Applications/Codex.app/Contents/Resources/codex",
	} {
		codex = append(codex, "/"+program)
		if home != "" {
			codex = append(codex, filepath.Join(home, program))
		}
	}
	return map[string][]string{"codex": codex}
}

// findProgram returns the program of that name in the first folder that has it, in full, or "".
func findProgram(folders []string, name string) string {
	for _, folder := range folders {
		if !filepath.IsAbs(folder) {
			continue
		}
		if path := usableProgram(filepath.Join(folder, name)); path != "" {
			return path
		}
	}
	return ""
}

// usableProgram returns the program at a full path, or "" when there is none that can be run as an agent.
func usableProgram(path string) string {
	// With a full path LookPath only checks the file, adding .exe or .cmd on Windows.
	found, err := exec.LookPath(path)
	if err != nil || isInstaller(found) {
		return ""
	}
	return found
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
