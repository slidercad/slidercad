package agent

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
)

// terminalPage is a page that shows the Terminal pane. The page in it reads what both panes' states have.
type terminalPage struct {
	*page
	latest atomic.Pointer[TerminalState]
}

func (p *terminalPage) Send(message []byte) error {
	if message[0] == msgState {
		state := &TerminalState{}
		if err := json.Unmarshal(message[1:], state); err != nil {
			return err
		}
		p.latest.Store(state)
	}
	return p.page.Send(message)
}

func connectTerminal(t *testing.T, m *TerminalManager) *terminalPage {
	t.Helper()
	p := &terminalPage{page: &page{t: t, incoming: make(chan []byte, 16)}}
	serve(p.page, func() { m.Serve(p) })
	return p
}

// newTestTerminal returns a manager whose shell is the fake agent, and how often it looked for PATH.
func newTestTerminal(t *testing.T) (*TerminalManager, *atomic.Int32) {
	t.Helper()
	m := NewTerminalManager(newTestStore(t))
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", program)
	folders := filepath.SplitList(os.Getenv("PATH"))
	if runtime.GOOS == "windows" {
		data, err := os.ReadFile(program)
		if err != nil {
			t.Fatal(err)
		}
		folder := t.TempDir()
		if err := os.WriteFile(filepath.Join(folder, "pwsh.exe"), data, 0o755); err != nil {
			t.Fatal(err)
		}
		folders = append([]string{folder}, folders...)
	}
	looks := &atomic.Int32{}
	m.look = func(context.Context) []string {
		looks.Add(1)
		return folders
	}
	t.Cleanup(m.Close)
	return m, looks
}

func startTerminal(library string) string {
	return fmt.Sprintf(`{"type":"start","library":%q,"cols":90,"rows":30}`, library)
}

// startedTerminal connects a page and starts the fake shell in a library.
func startedTerminal(t *testing.T) (*TerminalManager, *terminalPage) {
	t.Helper()
	m, _ := newTestTerminal(t)
	p := connectTerminal(t, m)
	p.command(startTerminal("mine"))
	p.waitForOutput("started in my models")
	return m, p
}

func TestTerminalStartsNothingUntilAsked(t *testing.T) {
	m, looks := newTestTerminal(t)
	p := connectTerminal(t, m)
	p.waitFor("history", func(State, string) bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return slices.Equal(p.order, []byte{msgState, msgHistory})
	})
	// What needs a shell does nothing without one.
	p.enter("say nothing")
	p.command(`{"type":"resize","cols":100,"rows":30}`)
	p.command(`{"type":"stop"}`)
	p.command(`{"type":"look"}`)
	p.command(`not JSON`)
	time.Sleep(50 * time.Millisecond)
	if looks.Load() != 0 || m.session() != nil || p.latest.Load().Session != nil {
		t.Errorf("something started: %d looks, state %+v", looks.Load(), p.latest.Load())
	}
}

func TestTerminalRunsTheShellInTheLibrary(t *testing.T) {
	m, p := startedTerminal(t)
	s := p.latest.Load().Session
	library, _ := m.store.Get().FindLibrary("mine")
	if !s.Running || s.ShellLabel == "" || s.LibraryID != "mine" || s.LibraryName != "Mine" || s.Folder != library.Path {
		t.Errorf("session %+v", s)
	}
	if age := time.Since(time.UnixMilli(s.StartedAt)); age < 0 || age > time.Minute {
		t.Errorf("the session says it started %v ago", age)
	}
	p.enter("size")
	p.waitForOutput("size is 90x30")
	p.command(`{"type":"resize","cols":120,"rows":40}`)
	p.enter("size")
	p.waitForOutput("size is 120x40")
	p.enter("exit 3")
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running })
	if s := p.latest.Load().Session; s.ExitCode != 3 || s.Stopped {
		t.Errorf("session %+v", s)
	}
}

func TestTerminalTakesNoCommandOrFolderFromThePage(t *testing.T) {
	m, _ := newTestTerminal(t)
	p := connectTerminal(t, m)
	p.command(`{"type":"start","library":"mine","shell":"/bin/false","command":"/bin/false","args":["x"],"folder":"/","agent":"claude","continue":true}`)
	_, output := p.waitFor("shell", func(_ State, output string) bool {
		return strings.Contains(output, "]") && strings.Contains(output, "with [")
	})
	want := "started in my models with []"
	if runtime.GOOS == "windows" {
		want = "started in my models with [-NoLogo]"
	}
	if !strings.Contains(output, want) {
		t.Errorf("output %q, want %q", output, want)
	}
}

func TestTerminalWithoutALibraryFallsBack(t *testing.T) {
	m, _ := newTestTerminal(t)
	setLibraries := func(ids ...string) {
		t.Helper()
		var libraries []config.Library
		for _, id := range ids {
			library := config.Library{ID: id, Name: id, Path: filepath.Join(t.TempDir(), id)}
			if id != "gone" {
				if err := os.Mkdir(library.Path, 0o755); err != nil {
					t.Fatal(err)
				}
			}
			libraries = append(libraries, library)
		}
		if _, err := m.store.Update(func(c *config.Config) { c.Libraries = libraries }); err != nil {
			t.Fatal(err)
		}
	}
	setLibraries("gone", "first", "second")
	p := connectTerminal(t, m)
	p.command(startTerminal(""))
	p.waitForOutput("started in first")
	if s := p.latest.Load().Session; s.LibraryID != "first" {
		t.Errorf("session %+v", s)
	}

	setLibraries("gone")
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	p.command(startTerminal(""))
	p.waitForOutput("started in " + filepath.Base(home) + " ")
	if s := p.latest.Load().Session; s.LibraryID != "" || s.LibraryName != "" || s.Folder != home {
		t.Errorf("session %+v, want one in %s", s, home)
	}
}

func TestTerminalSaysWhyItCannotStart(t *testing.T) {
	m, looks := newTestTerminal(t)
	p := connectTerminal(t, m)
	for library, problem := range map[string]string{"none": "no longer in SliderCAD", "gone": "is missing"} {
		p.command(startTerminal(library))
		p.waitFor(problem, func(s State, _ string) bool { return strings.Contains(s.Error, problem) })
	}
	if state := p.latest.Load(); state.Session != nil || looks.Load() != 0 {
		t.Errorf("%d looks, state %+v", looks.Load(), state)
	}
	p.command(startTerminal("mine"))
	p.waitFor("session", func(s State, _ string) bool { return s.Session != nil && s.Error == "" })
}

func TestTerminalStartReplacesTheShellAndLooksForPathOnce(t *testing.T) {
	m, looks := newTestTerminal(t)
	p := connectTerminal(t, m)
	p.command(startTerminal("mine"))
	p.waitForOutput("started in")
	child := startChild(p.page)
	p.command(startTerminal("mine"))
	state, _ := p.waitFor("second session", func(s State, _ string) bool { return s.Session.ID == 1 })
	if !state.Session.Running {
		t.Errorf("session %+v", state.Session)
	}
	p.waitFor("end of the child", func(State, string) bool { return !processRuns(child) })
	p.enter("say still here")
	p.waitForOutput("said still here")
	if looks.Load() != 1 {
		t.Errorf("looked for PATH %d times", looks.Load())
	}
}

func TestTerminalOutlivesAReload(t *testing.T) {
	m, first := startedTerminal(t)
	first.enter("say before")
	first.waitForOutput("said before")
	second := connectTerminal(t, m)
	second.waitForOutput("said before")
	second.enter("say after")
	second.waitForOutput("said after")
	if s := second.latest.Load().Session; s.ID != 0 || !s.Running {
		t.Errorf("session %+v", s)
	}
}

func TestTerminalStopEndsWhatTheShellStarted(t *testing.T) {
	_, p := startedTerminal(t)
	child := startChild(p.page)
	p.command(`{"type":"stop"}`)
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running && s.Session.Stopped })
	p.waitFor("end of the child", func(State, string) bool { return !processRuns(child) })
}

func TestTerminalCloseStopsTheShellAndRefusesAnother(t *testing.T) {
	m, p := startedTerminal(t)
	m.Close()
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running })
	p.command(startTerminal("mine"))
	p.waitFor("refusal", func(s State, _ string) bool { return s.Error == "SliderCAD is closing." })
}

func TestTerminalCloseEndsTheSearchForPath(t *testing.T) {
	m, _ := newTestTerminal(t)
	searching := make(chan struct{})
	m.look = func(ctx context.Context) []string {
		close(searching)
		<-ctx.Done()
		return []string{}
	}
	p := connectTerminal(t, m)
	p.command(startTerminal("mine"))
	<-searching
	m.Close()
	p.waitFor("refusal", func(s State, _ string) bool { return s.Error == "SliderCAD is closing." })
	if m.session() != nil {
		t.Error("a shell started after SliderCAD quit")
	}
}
