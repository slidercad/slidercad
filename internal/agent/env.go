package agent

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
)

// usualFolders are where installers put agents, relative to the home folder. They are searched last,
// for when PATH leaves them out: an app opened from the desktop does not always have the shell's.
var usualFolders = []string{
	".local/bin",
	".claude/local",
	".npm-global/bin",
	".bun/bin",
	".volta/bin",
	".opencode/bin",
}

// searchFolders returns where to look for agents: what the user's shell has on PATH, what SliderCAD
// itself was started with, and the usual folders.
func searchFolders(shellPath string) []string {
	folders := append(filepath.SplitList(shellPath), filepath.SplitList(os.Getenv("PATH"))...)
	if home, err := os.UserHomeDir(); err == nil {
		for _, folder := range usualFolders {
			folder = filepath.Join(home, filepath.FromSlash(folder))
			if info, err := os.Stat(folder); err == nil && info.IsDir() {
				folders = append(folders, folder)
			}
		}
	}
	switch runtime.GOOS {
	case "darwin":
		folders = append(folders, "/opt/homebrew/bin", "/usr/local/bin")
	case "windows":
		if appData := os.Getenv("APPDATA"); appData != "" {
			folders = append(folders, filepath.Join(appData, "npm"))
		}
	}
	if folder := cliFolder(); folder != "" {
		folders = append(folders, folder)
	}
	seen := make(map[string]bool, len(folders))
	return slices.DeleteFunc(folders, func(folder string) bool {
		repeated := folder == "" || seen[folder]
		seen[folder] = true
		return repeated
	})
}

// cliFolder returns the folder of the slidercad-cli that ships with this app, so an agent finds the
// command by name even where no installer put it on PATH. Empty in a build without one.
func cliFolder() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	name := "slidercad-cli"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	folder := filepath.Dir(exe)
	if info, err := os.Stat(filepath.Join(folder, name)); err != nil || info.IsDir() {
		return ""
	}
	return folder
}

// otherTerminals are the variables, or with a trailing * their beginnings, by which a program knows
// the terminal it is in or the agent that started it. They describe wherever SliderCAD was started
// from, not the pane.
var otherTerminals = []string{
	"TERM_PROGRAM*", "LC_TERMINAL*", "TMUX*", "STY", "VTE_VERSION", "WINDOWID", "COLORFGBG",
	"KITTY_*", "GHOSTTY_*", "WEZTERM_*", "ALACRITTY_*", "KONSOLE_*", "ITERM_*", "WT_*", "VSCODE_*",
	"CLAUDECODE", "CLAUDE_CODE_ENTRYPOINT", "CLAUDE_CODE_SESSION_ID",
}

// environment is what an agent starts with: SliderCAD's own environment, in the pane's terminal and
// with the folders that were searched for agents on PATH.
func environment(base []string, folders []string) []string {
	env := slices.DeleteFunc(slices.Clone(base), func(entry string) bool {
		name, _, _ := strings.Cut(entry, "=")
		name = strings.ToUpper(name)
		return name == "PATH" || name == "TERM" || name == "COLORTERM" || slices.ContainsFunc(otherTerminals, func(other string) bool {
			prefix, isPrefix := strings.CutSuffix(other, "*")
			return name == other || isPrefix && strings.HasPrefix(name, prefix)
		})
	})
	return append(env,
		"PATH="+strings.Join(folders, string(os.PathListSeparator)),
		"TERM=xterm-256color",
		"COLORTERM=truecolor",
	)
}
