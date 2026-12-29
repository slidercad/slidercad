package agent

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"golang.org/x/term"
)

// roleVariable makes this test program play another part when a test starts it.
const roleVariable = "SLIDERCAD_AGENT_TEST_ROLE"

// A flood is more than may wait for a page or is kept for one. Its lines fit in the terminal of the tests:
// Windows breaks longer ones itself, and draws the character before the break twice.
const (
	floodLines = 1 << 14
	floodWidth = 80
)

func TestMain(m *testing.M) {
	switch os.Getenv(roleVariable) {
	case "agent":
		fakeAgent()
	case "sleep":
		time.Sleep(time.Minute)
	default:
		os.Exit(m.Run())
	}
}

// fakeAgent says how it was started, then does what each line it reads says.
func fakeAgent() {
	folder, _ := os.Getwd()
	fmt.Printf("started in %s with %v\n", filepath.Base(folder), os.Args[1:])
	lines := bufio.NewScanner(os.Stdin)
	for lines.Scan() {
		word, argument, _ := strings.Cut(strings.TrimSpace(lines.Text()), " ")
		switch word {
		case "say":
			fmt.Println("said " + argument)
		case "size":
			cols, rows, _ := term.GetSize(int(os.Stdout.Fd()))
			fmt.Printf("size is %dx%d\n", cols, rows)
		case "child":
			child := exec.Command(os.Args[0])
			child.Env = append(os.Environ(), roleVariable+"=sleep")
			_ = child.Start()
			fmt.Printf("child is %d.\n", child.Process.Pid)
		case "flood":
			for i := range floodLines {
				fmt.Printf("#%d:%s\n", i, strings.Repeat("x", floodWidth))
			}
		case "deaf":
			_, _ = term.MakeRaw(int(os.Stdin.Fd()))
			fmt.Println("not listening")
			time.Sleep(time.Minute)
		case "ignore-hangup":
			signal.Ignore(syscall.SIGHUP)
			fmt.Println("ignoring hangups")
		case "exit":
			code, _ := strconv.Atoi(argument)
			fmt.Println("last words")
			os.Exit(code)
		}
	}
}

// page is a fake page at the other end of a connection.
type page struct {
	t        *testing.T
	incoming chan []byte

	mu     sync.Mutex
	state  State
	output strings.Builder
	// order has the kind of each message received.
	order []byte
}

func (p *page) Send(message []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.order = append(p.order, message[0])
	switch message[0] {
	case msgOutput, msgHistory:
		p.output.Write(message[1:])
	case msgState:
		p.state = State{}
		return json.Unmarshal(message[1:], &p.state)
	}
	return nil
}

func (p *page) Receive() ([]byte, error) {
	message, ok := <-p.incoming
	if !ok {
		return nil, errors.New("closed")
	}
	return message, nil
}

func (p *page) command(command string) { p.incoming <- append([]byte{msgCommand}, command...) }
func (p *page) enter(line string)      { p.incoming <- append([]byte{msgInput}, line+"\r"...) }

func (p *page) waitFor(what string, done func(State, string) bool) (State, string) {
	p.t.Helper()
	deadline := time.Now().Add(15 * time.Second)
	for {
		p.mu.Lock()
		state, output := p.state, p.output.String()
		p.mu.Unlock()
		if done(state, output) {
			return state, output
		}
		if time.Now().After(deadline) {
			p.t.Fatalf("no %s; state %+v, session %+v, output %q", what, state, state.Session, output)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func (p *page) waitForOutput(text string) {
	p.t.Helper()
	p.waitFor(text, func(_ State, output string) bool { return strings.Contains(output, text) })
}

func connect(t *testing.T, m *Manager) *page {
	t.Helper()
	p := &page{t: t, incoming: make(chan []byte, 16)}
	serve(p, func() { m.Serve(p) })
	return p
}

// serve runs a manager's end of a page's connection until the test ends.
func serve(p *page, run func()) {
	served := make(chan struct{})
	go func() {
		run()
		close(served)
	}()
	p.t.Cleanup(func() {
		close(p.incoming)
		<-served
	})
}

const startCommand = `{"type":"start","agent":"claude","library":"mine","cols":90,"rows":30}`

// newTestStore returns settings of the test's own, with a library whose folder exists and one whose does not.
// Programs the test starts are fake agents.
func newTestStore(t *testing.T) *config.Store {
	t.Helper()
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "XDG_CONFIG_HOME", "APPDATA", "LOCALAPPDATA"} {
		t.Setenv(name, home)
	}
	t.Setenv(roleVariable, "agent")
	store, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	library := filepath.Join(t.TempDir(), "my models")
	if err := os.Mkdir(library, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Update(func(c *config.Config) {
		c.Libraries = []config.Library{
			{ID: "mine", Name: "Mine", Path: library},
			{ID: "gone", Name: "Gone", Path: filepath.Join(home, "gone")},
		}
	}); err != nil {
		t.Fatal(err)
	}
	return store
}

func newTestManager(t *testing.T) *Manager {
	t.Helper()
	store := newTestStore(t)
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	m := NewManager(store)
	m.look = func(context.Context) ([]installed, []string) {
		return []installed{{Agent: known[0], path: program}}, filepath.SplitList(os.Getenv("PATH"))
	}
	t.Cleanup(m.Close)
	return m
}

// started connects a page and starts the fake agent.
func started(t *testing.T) (*Manager, *page) {
	t.Helper()
	m := newTestManager(t)
	p := connect(t, m)
	p.waitFor("agents", func(s State, _ string) bool { return !s.Looking && len(s.Agents) == 1 })
	p.command(startCommand)
	p.waitForOutput("started in")
	return m, p
}

func TestSessionRunsInTheLibraryAndIsRemembered(t *testing.T) {
	m, p := started(t)
	state, output := p.waitFor("session", func(s State, _ string) bool { return s.Session != nil })
	if !strings.Contains(output, "started in my models with []") {
		t.Errorf("output %q", output)
	}
	if s := state.Session; !s.Running || s.AgentLabel != "Claude Code" || s.LibraryName != "Mine" || !s.CanContinue {
		t.Errorf("session %+v", s)
	}
	if age := time.Since(time.UnixMilli(state.Session.StartedAt)); age < 0 || age > time.Minute {
		t.Errorf("the session says it started %v ago", age)
	}
	p.mu.Lock()
	if first := slices.Index(p.order, msgOutput); first < 1 || p.order[first-1] != msgState {
		t.Errorf("output came before its session: %q", p.order)
	}
	p.mu.Unlock()
	p.waitFor("remembered agent", func(State, string) bool { return slices.Equal(m.store.Get().RecentAgents, []string{"claude"}) })
}

func TestInputAndSizeReachTheAgent(t *testing.T) {
	_, p := started(t)
	p.enter("say héllo")
	p.waitForOutput("said héllo")
	p.enter("size")
	p.waitForOutput("size is 90x30")
	p.command(`{"type":"resize","cols":120,"rows":40}`)
	p.enter("size")
	p.waitForOutput("size is 120x40")
}

func TestAgentThatExitsLeavesItsLastWordsAndCode(t *testing.T) {
	_, p := started(t)
	p.enter("exit 3")
	state, output := p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running })
	if state.Session.ExitCode != 3 || state.Session.Stopped {
		t.Errorf("session %+v", state.Session)
	}
	if !strings.Contains(output, "last words") {
		t.Errorf("lost the last output: %q", output)
	}
}

// startChild has the agent start a program, and returns its process ID.
func startChild(p *page) int {
	p.t.Helper()
	p.enter("child")
	_, output := p.waitFor("child", func(_ State, output string) bool {
		_, after, found := strings.Cut(output, "child is ")
		return found && strings.Contains(after, ".")
	})
	_, after, _ := strings.Cut(output, "child is ")
	number, _, _ := strings.Cut(after, ".")
	child, err := strconv.Atoi(number)
	if err != nil {
		p.t.Fatal(err)
	}
	if !processRuns(child) {
		p.t.Fatal("the child did not start")
	}
	return child
}

func TestAgentThatExitsTakesWhatItStartedWithIt(t *testing.T) {
	_, p := started(t)
	// The child inherits this. Otherwise the terminal's end would do.
	p.enter("ignore-hangup")
	p.waitForOutput("ignoring hangups")
	child := startChild(p)
	p.enter("exit 0")
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running })
	p.waitFor("end of the child", func(State, string) bool { return !processRuns(child) })
}

func TestStopEndsWhatTheAgentStarted(t *testing.T) {
	_, p := started(t)
	child := startChild(p)
	p.command(`{"type":"stop"}`)
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running && s.Session.Stopped })
	p.waitFor("end of the child", func(State, string) bool { return !processRuns(child) })
}

func TestStartReplacesTheSessionAndCanContinue(t *testing.T) {
	_, p := started(t)
	p.command(`{"type":"start","agent":"claude","library":"mine","continue":true,"cols":90,"rows":30}`)
	state, _ := p.waitFor("second session", func(s State, _ string) bool { return s.Session.ID == 1 })
	if !state.Session.Running {
		t.Errorf("session %+v", state.Session)
	}
	p.waitForOutput("with [--continue]")
	p.enter("say still here")
	p.waitForOutput("said still here")
}

func TestReloadedPageGetsTheSessionBack(t *testing.T) {
	m, first := started(t)
	first.enter("say before")
	first.waitForOutput("said before")
	second := connect(t, m)
	second.waitForOutput("said before")
	second.enter("say after")
	second.waitForOutput("said after")
	first.mu.Lock()
	defer first.mu.Unlock()
	if strings.Contains(first.output.String(), "said after") {
		t.Error("the page before still gets output")
	}
}

func TestStartSaysWhyItCannot(t *testing.T) {
	m := newTestManager(t)
	p := connect(t, m)
	p.waitFor("agents", func(s State, _ string) bool { return len(s.Agents) == 1 })
	p.command(`{"type":"start","agent":"codex","library":"mine"}`)
	p.waitFor("unknown agent", func(s State, _ string) bool { return strings.Contains(s.Error, "not found") })
	for library, problem := range map[string]string{"none": "no longer in SliderCAD", "gone": "is missing"} {
		p.command(fmt.Sprintf(`{"type":"start","agent":"claude","library":%q}`, library))
		state, _ := p.waitFor(problem, func(s State, _ string) bool { return strings.Contains(s.Error, problem) })
		if state.Session != nil {
			t.Errorf("%s: session %+v", library, state.Session)
		}
	}
}

// stuckPage stops taking messages, like a webview that hangs.
type stuckPage struct{ *page }

func (p stuckPage) Send([]byte) error {
	<-p.t.Context().Done()
	return nil
}

// floodStuckPage has the agent print more than may wait for a page, to one that takes nothing.
func floodStuckPage(t *testing.T, m *Manager, first *page, then ...string) {
	t.Helper()
	stuck := stuckPage{&page{t: t, incoming: make(chan []byte, 16)}}
	go m.Serve(stuck)
	t.Cleanup(func() { close(stuck.incoming) })
	stuck.enter("flood")
	for _, line := range then {
		stuck.enter(line)
	}
	first.waitFor("full outbox", func(State, string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return m.outbox.size > outboxSize
	})
}

func TestPageThatHangsDoesNotHoldUpTheRest(t *testing.T) {
	m, first := started(t)
	floodStuckPage(t, m, first)
	closed := make(chan struct{})
	go func() {
		m.Close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("SliderCAD could not quit")
	}
}

func TestPageThatHangsLeavesTheAgentTimeToEnd(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ends an agent at once")
	}
	m, first := started(t)
	first.enter("ignore-hangup")
	first.waitForOutput("ignoring hangups")
	floodStuckPage(t, m, first, "exit 7")
	m.Close()
	first.waitFor("end", func(State, string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return !m.info.Running
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.info.ExitCode != 7 {
		t.Errorf("the agent was killed before it had finished: %+v", m.info)
	}
	if limit := outboxSize + 2*readSize; m.outbox.size > limit {
		t.Errorf("%d bytes wait for the page, more than %d", m.outbox.size, limit)
	}
}

// What an agent prints just before it exits is still in its terminal when the page has fallen behind.
func TestAgentThatExitsLeavesItsLastWordsForASlowPage(t *testing.T) {
	m, first := started(t)
	stuck := stuckPage{&page{t: t, incoming: make(chan []byte, 16)}}
	go m.Serve(stuck)
	t.Cleanup(func() { close(stuck.incoming) })
	first.waitFor("connection", func(State, string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		if m.outbox == nil || m.outbox.conn != Conn(stuck) {
			return false
		}
		m.outbox.size += 2 * outboxSize
		return true
	})
	stuck.enter("exit 3")
	first.waitFor("end", func(State, string) bool {
		m.mu.Lock()
		defer m.mu.Unlock()
		return !m.info.Running
	})
	m.mu.Lock()
	defer m.mu.Unlock()
	if !strings.Contains(string(m.history), "last words") {
		t.Errorf("lost the last output: %q", m.history)
	}
}

func TestStopEndsAnAgentThatDoesNotReadItsInput(t *testing.T) {
	_, p := started(t)
	p.enter("deaf")
	p.waitForOutput("not listening")
	p.enter(strings.Repeat("x", 1<<20))
	p.command(`{"type":"stop"}`)
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running })
}

func TestCloseEndsTheSearchForAgents(t *testing.T) {
	m := newTestManager(t)
	searching, ended := make(chan struct{}), make(chan struct{})
	m.look = func(ctx context.Context) ([]installed, []string) {
		close(searching)
		select {
		case <-ctx.Done():
		case <-time.After(5 * time.Second):
		}
		close(ended)
		return nil, nil
	}
	connect(t, m)
	<-searching
	m.Close()
	select {
	case <-ended:
	default:
		t.Error("the search went on after SliderCAD quit")
	}
}

// notText is what a terminal acts on instead of showing. Windows adds some of its own to what an agent prints.
var notText = regexp.MustCompile(`\x1b\[[0-?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\s`)

func TestLongOutputArrivesWhole(t *testing.T) {
	_, p := started(t)
	p.enter("flood")
	p.enter("say done")
	_, output := p.waitFor("end of the flood", func(_ State, output string) bool { return strings.Contains(output, "said done") })
	lines := regexp.MustCompile(`#(\d+):(x*)`).FindAllStringSubmatch(notText.ReplaceAllString(output, ""), -1)
	if len(lines) != floodLines {
		t.Errorf("got %d lines of %d", len(lines), floodLines)
	}
	for i, line := range lines {
		if line[1] != strconv.Itoa(i) || len(line[2]) != floodWidth {
			at := strings.Index(output, "#"+line[1]+":")
			t.Fatalf("line %d is number %s with %d characters, in %q", i, line[1], len(line[2]), output[max(0, at-300):min(len(output), at+500)])
		}
	}
}

func TestCloseStopsTheAgentAndRefusesAnother(t *testing.T) {
	m, p := started(t)
	m.Close()
	p.waitFor("end", func(s State, _ string) bool { return !s.Session.Running })
	p.command(startCommand)
	p.waitFor("refusal", func(s State, _ string) bool { return s.Error == "SliderCAD is closing." })
}

func TestLookingAgainFindsANewAgent(t *testing.T) {
	m, p := started(t)
	m.look = func(context.Context) ([]installed, []string) {
		return []installed{{Agent: known[0]}, {Agent: known[1]}}, nil
	}
	p.command(`{"type":"look"}`)
	state, _ := p.waitFor("second agent", func(s State, _ string) bool { return len(s.Agents) == 2 && !s.Looking })
	if state.Session == nil || !state.Session.Running {
		t.Errorf("looking ended the session: %+v", state.Session)
	}
}

func TestRecentAgentsHaveTheLatestFirst(t *testing.T) {
	m, p := started(t)
	for _, id := range []string{"codex", "claude"} {
		m.remember(id)
	}
	p.waitFor("both", func(s State, _ string) bool { return slices.Equal(s.Recent, []string{"claude", "codex"}) })
}

func TestFindAgents(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	extension := ""
	if runtime.GOOS == "windows" {
		extension = ".cmd"
	}
	write := func(folder, name string, mode os.FileMode) {
		if err := os.WriteFile(filepath.Join(folder, name), nil, mode); err != nil {
			t.Fatal(err)
		}
	}
	write(second, "claude"+extension, 0o755)
	write(first, "codex"+extension, 0o755)
	write(second, "codex"+extension, 0o755)
	write(first, "gemini.txt", 0o644) // not a program

	found := findAgents([]string{"relative", first, second})
	if len(found) != 2 || found[0].ID != "claude" || found[1].ID != "codex" {
		t.Fatalf("found %+v", found)
	}
	if filepath.Dir(found[1].path) != first {
		t.Errorf("codex came from %s, not the first folder", found[1].path)
	}
}

func TestEnvironmentLeavesOutOtherTerminals(t *testing.T) {
	env := environment([]string{
		"PATH=/old", "TERM=dumb", "TERM_PROGRAM=other", "TERM_PROGRAM_VERSION=1", "TMUX=/tmp/x", "CLAUDECODE=1",
		"KITTY_WINDOW_ID=3", "HOME=/home/me", "STYLE=kept", "Path=old",
	}, []string{"/a", "/b"})
	want := []string{
		"HOME=/home/me", "STYLE=kept", "PATH=/a" + string(os.PathListSeparator) + "/b", "TERM=xterm-256color", "COLORTERM=truecolor",
	}
	if !slices.Equal(env, want) {
		t.Errorf("got  %q\nwant %q", env, want)
	}
}

func TestCloseWaitsForAnAgentThatHasJustExited(t *testing.T) {
	m, p := started(t)
	s := m.session()
	p.enter("exit 3")
	<-s.exited
	time.Sleep(5 * time.Millisecond)
	m.Close()
	select {
	case <-s.done:
	default:
		t.Error("Close returned before the terminal was closed")
	}
}

func TestWhatPrintsAfterTheAgentHasEndedDoesNotPileUp(t *testing.T) {
	m := newTestManager(t)
	m.info, m.outbox = &SessionInfo{}, &outbox{}
	for range 200 {
		m.print(m.info, make([]byte, readSize))
	}
	if m.outbox.size > 2*outboxSize+2*readSize {
		t.Errorf("%d bytes wait for the page", m.outbox.size)
	}
}
