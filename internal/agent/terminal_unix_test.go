//go:build !windows

package agent

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"testing"
)

func TestFindShell(t *testing.T) {
	folder := t.TempDir()
	own, notAProgram := filepath.Join(folder, "myshell"), filepath.Join(folder, "notes")
	if err := os.WriteFile(own, nil, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(notAProgram, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", own)
	if got := findShell(nil); got.path != own || got.label != "myshell" || got.args != nil {
		t.Errorf("got %+v", got)
	}
	for _, unusable := range []string{"", "sh", folder, notAProgram, filepath.Join(folder, "missing")} {
		t.Setenv("SHELL", unusable)
		got := findShell(nil)
		if !slices.Contains([]string{"/bin/zsh", "/bin/bash", "/bin/sh"}, got.path) || got.label != filepath.Base(got.path) {
			t.Errorf("SHELL=%q gave %+v", unusable, got)
		}
	}
}

func TestShellArgs(t *testing.T) {
	for _, test := range []struct {
		system, name string
		login        bool
	}{
		{"darwin", "zsh", true}, {"darwin", "fish", true}, {"darwin", "nu", false}, {"linux", "zsh", false},
	} {
		if got := slices.Equal(shellArgs(test.system, test.name), []string{"-l"}); got != test.login {
			t.Errorf("%s on %s: login shell is %v", test.name, test.system, got)
		}
	}
}

// An interactive shell gives each job a process group of its own, so ending the shell's is not enough.
func TestTerminalStopEndsAJobThatIgnoresHangups(t *testing.T) {
	m, _ := newTestTerminal(t)
	t.Setenv("SHELL", "/bin/sh")
	p := connectTerminal(t, m)
	p.command(startTerminal("mine"))
	p.waitFor("prompt", func(_ State, output string) bool { return output != "" })
	// On macOS sh is an old bash, which looks in its history for what follows a "!", unless that is a space.
	p.enter(`(trap '' HUP; exec sleep 60) & echo job is $! .`)
	job := regexp.MustCompile(`job is (\d+) \.`)
	_, output := p.waitFor("job", func(_ State, output string) bool { return job.MatchString(output) })
	pid, err := strconv.Atoi(job.FindStringSubmatch(output)[1])
	if err != nil {
		t.Fatal(err)
	}
	p.command(`{"type":"stop"}`)
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running && s.Session.Stopped })
	p.waitFor("end of the job", func(State, string) bool { return !processRuns(pid) })
}
