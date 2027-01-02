package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/testutil"
	"github.com/slidercad/slidercad/internal/watcher"
)

// newGitTestServer serves two clones of one remote, "mine" and the read-only "locked", and "plain",
// which is in no repository. It returns the clones' folders.
func newGitTestServer(t *testing.T) (srv *Server, mine, locked string) {
	t.Helper()
	testutil.IsolateGit(t)
	srv = newTestServer(t, &stubDialogs{})
	mine, locked = testutil.GitClones(t, map[string]string{"box.py": "one\n"})
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{
			{ID: "mine", Name: "Mine", Path: mine},
			{ID: "locked", Name: "Locked", Path: locked, ReadOnly: true},
			{ID: "plain", Name: "Plain", Path: t.TempDir()},
		}
	})
	return srv, mine, locked
}

var gitActions = []string{"commit", "fetch", "pull", "push", "sync"}

func wantRefusal(t *testing.T, srv *Server, method, target string, body any, status int, code string) map[string]any {
	t.Helper()
	answer := serveJSON(t, srv, method, target, body, status)
	if answer["code"] != code {
		t.Fatalf("%s %s: code = %v, want %s", method, target, answer["code"], code)
	}
	return answer
}

func gitAction(t *testing.T, srv *Server, library, action string, body any) gitActionResponse {
	t.Helper()
	var answer gitActionResponse
	decode(t, mustServe(t, srv, http.MethodPost, "/api/libraries/"+library+"/git/"+action, body), &answer)
	if !answer.OK || answer.Status.LibraryID != library {
		t.Fatalf("%s: %+v", action, answer)
	}
	return answer
}

func TestGitNeedsTheDesktopApp(t *testing.T) {
	srv := newTestServer(t, nil)
	addTestLibraries(t, srv, map[string]string{"mine": t.TempDir()})
	for _, target := range []string{"/api/git/status", "/api/libraries/mine/git/status", "/api/libraries/mine/git/diff?path=a.py"} {
		wantRefusal(t, srv, http.MethodGet, target, nil, http.StatusBadRequest, "desktop_unavailable")
	}
	for _, action := range append([]string{"discard"}, gitActions...) {
		wantRefusal(t, srv, http.MethodPost, "/api/libraries/mine/git/"+action, "{}", http.StatusBadRequest, "desktop_unavailable")
	}
}

func TestGitUnknownAndPlainLibraries(t *testing.T) {
	srv, _, _ := newGitTestServer(t)
	wantRefusal(t, srv, http.MethodGet, "/api/libraries/nope/git/status", nil, http.StatusNotFound, "library_not_found")
	wantRefusal(t, srv, http.MethodGet, "/api/libraries/nope/git/diff?path=a.py", nil, http.StatusNotFound, "library_not_found")
	wantRefusal(t, srv, http.MethodGet, "/api/libraries/plain/git/diff?path=a.py", nil, http.StatusConflict, "not_git_repo")
	commit := gitCommitRequest{Message: "m", Paths: []string{"box.py"}}
	for _, action := range gitActions {
		wantRefusal(t, srv, http.MethodPost, "/api/libraries/nope/git/"+action, commit, http.StatusNotFound, "library_not_found")
		wantRefusal(t, srv, http.MethodPost, "/api/libraries/plain/git/"+action, commit, http.StatusConflict, "not_git_repo")
	}
	wantBody(t, mustServe(t, srv, http.MethodGet, "/api/libraries/plain/git/status", nil).Body.String(),
		`{"library_id":"plain","library_name":"Plain","read_only":false,"is_git_repo":false,"git_available":false,`+
			`"nested_in_repo":false,"branch":"","detached":false,"unborn":false,"ahead":0,"behind":0,"changes":[],"commits":[]}`)

	changeConfig(t, srv, func(c *config.Config) { c.Libraries = c.Libraries[2:] })
	wantBody(t, mustServe(t, srv, http.MethodGet, "/api/git/status", nil).Body.String(), `{"libraries":[]}`)
}

func TestGitInAnEditableLibrary(t *testing.T) {
	srv, mine, locked := newGitTestServer(t)
	writeTestFile(t, filepath.Join(mine, "box.py"), "two\n")

	var overview gitOverviewResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/git/status", nil), &overview)
	if len(overview.Libraries) != 2 || overview.Libraries[0].LibraryID != "mine" || len(overview.Libraries[0].Changes) != 1 ||
		len(overview.Libraries[0].Commits) != 0 || !overview.Libraries[1].ReadOnly || len(overview.Libraries[1].Changes) != 0 {
		t.Fatalf("overview = %+v", overview)
	}
	var diff gitDiffResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/libraries/mine/git/diff?path=box.py", nil), &diff)
	if diff.Path != "box.py" || !strings.HasSuffix(diff.Diff, "-one\n+two\n") {
		t.Fatalf("diff = %+v", diff)
	}

	commit := "/api/libraries/mine/git/commit"
	wantRefusal(t, srv, http.MethodPost, commit, gitCommitRequest{Message: "m", Paths: []string{"../x"}}, http.StatusBadRequest, "invalid_path")
	wantRefusal(t, srv, http.MethodPost, commit, gitCommitRequest{Message: " ", Paths: []string{"box.py"}}, http.StatusBadRequest, "invalid_message")
	st := gitAction(t, srv, "mine", "commit", gitCommitRequest{Message: "taller", Paths: []string{"box.py"}}).Status
	if len(st.Changes) != 0 || st.Ahead != 1 || st.Commits[0].Subject != "taller" || !st.Commits[0].Unpushed {
		t.Fatalf("after the commit: %+v", st)
	}
	if st := gitAction(t, srv, "mine", "push", nil).Status; st.Ahead != 0 || st.Commits[0].Unpushed {
		t.Fatalf("after the push: %+v", st)
	}

	testutil.Git(t, locked, "pull")
	writeTestFile(t, filepath.Join(locked, "box.py"), "three\n")
	testutil.Git(t, locked, "commit", "-am", "theirs")
	testutil.Git(t, locked, "push")
	if st := gitAction(t, srv, "mine", "fetch", nil).Status; st.Behind != 1 || st.LastFetchedAt == "" {
		t.Fatalf("after the fetch: %+v", st)
	}
	if st := gitAction(t, srv, "mine", "sync", nil).Status; st.Behind != 0 {
		t.Fatalf("after the sync: %+v", st)
	}
	wantFileContent(t, filepath.Join(mine, "box.py"), "three\n")

	testutil.Git(t, mine, "remote", "set-url", "origin", filepath.Join(t.TempDir(), "gone"))
	refused := wantRefusal(t, srv, http.MethodPost, "/api/libraries/mine/git/sync", nil, http.StatusUnprocessableEntity, "git_error")
	if refused["stage"] != "pull" || refused["error"] == "" {
		t.Fatalf("sync without a remote: %v", refused)
	}
	writeTestFile(t, filepath.Join(mine, "box.py"), "four\n")
	writeTestFile(t, filepath.Join(mine, ".git", "index.lock"), "")
	wantRefusal(t, srv, http.MethodPost, commit, gitCommitRequest{Message: "m", Paths: []string{"box.py"}}, http.StatusConflict, "index_locked")
}

func TestGitInAReadOnlyLibrary(t *testing.T) {
	srv, mine, locked := newGitTestServer(t)
	rec := &changeRecorder{}
	srv.readOnly.stop()
	srv.readOnly = newReadOnlyChanges(testDebounce, func() []config.Library { return srv.cfgStore.Get().Libraries }, rec.emit)
	client := &sseClient{notify: make(chan struct{}, 1)}
	srv.sseClients[client] = struct{}{}

	writeTestFile(t, filepath.Join(mine, "box.py"), "two\n")
	testutil.Git(t, mine, "commit", "-am", "theirs")
	testutil.Git(t, mine, "push")

	if st := gitAction(t, srv, "locked", "fetch", nil).Status; !st.ReadOnly || st.Behind != 1 {
		t.Fatalf("after the fetch: %+v", st)
	}
	if st := gitAction(t, srv, "locked", "pull", nil).Status; st.Behind != 0 {
		t.Fatalf("after the pull: %+v", st)
	}
	wantFileContent(t, filepath.Join(locked, "box.py"), "two\n")
	// What the watcher says of the pulled file may come late, and is not an edit.
	srv.readOnly.record(watcher.FileChange{Path: filepath.Join(locked, "box.py")})
	time.Sleep(testDebounce * 4)
	if events := rec.snapshot(); len(events) != 0 {
		t.Errorf("the pull was reported as edits: %+v", events)
	}
	reloaded := false
	for _, msg := range client.take() {
		reloaded = reloaded || msg.event == "file-changed" || msg.event == "worker-error"
	}
	if !reloaded {
		t.Error("the page was not told of the pulled files")
	}

	writeTestFile(t, filepath.Join(locked, "box.py"), "edited\n")
	mustServe(t, srv, http.MethodGet, "/api/libraries/locked/git/status", nil)
	mustServe(t, srv, http.MethodGet, "/api/libraries/locked/git/diff?path=box.py", nil)
	commit := gitCommitRequest{Message: "m", Paths: []string{"box.py"}}
	for _, action := range []string{"commit", "push", "sync"} {
		wantRefusal(t, srv, http.MethodPost, "/api/libraries/locked/git/"+action, commit, http.StatusForbidden, "library_read_only")
	}

	// Nor can it be committed from a library around it.
	addTestLibraries(t, srv, map[string]string{"outer": filepath.Dir(locked)})
	inner := gitCommitRequest{Message: "m", Paths: []string{filepath.Base(locked) + "/box.py"}}
	wantRefusal(t, srv, http.MethodPost, "/api/libraries/outer/git/commit", inner, http.StatusForbidden, "library_read_only")
}
