package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/git"
	"github.com/slidercad/slidercad/internal/testutil"
)

const discardURL = "/api/libraries/lib/git/discard"

// discardServer serves a library "lib" in a git repository with one commit of the given files, and
// returns its folder and the server's trash.
func discardServer(t *testing.T, files map[string]string, extra ...config.Library) (*Server, string, *fakeTrash) {
	t.Helper()
	testutil.IsolateGit(t)
	srv := newTestServer(t, &stubDialogs{})
	trash := &fakeTrash{dir: t.TempDir()}
	srv.SetTrash(trash)
	root := filepath.Join(t.TempDir(), "lib")
	for name, content := range files {
		writeTestFile(t, filepath.Join(root, name), content)
	}
	testutil.Git(t, root, "init")
	testutil.Git(t, root, "add", ".")
	testutil.Git(t, root, "commit", "-m", "first")
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = append([]config.Library{{ID: "lib", Name: "Lib", Path: root}}, extra...)
	})
	return srv, root, trash
}

// startWorker has the worker read the libraries as they are configured.
func startWorker(t *testing.T, srv *Server) {
	t.Helper()
	serveLibraries(t, srv, srv.cfgStore.Get().Libraries...)
}

func mustDiscard(t *testing.T, srv *Server, model string, files ...git.ShownFile) gitLibraryStatus {
	t.Helper()
	return gitAction(t, srv, "lib", "discard", gitDiscardRequest{Model: model, Files: files}).Status
}

func TestDiscardBringsBackSourceAndPresets(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{
		"clip/clip.py":      testParametricModel,
		"clip/presets.json": `{"presets": {"wide": {"label": "Wide", "params": {}}}}`,
	})
	startWorker(t, srv)
	detail := func() string {
		t.Helper()
		return mustServe(t, srv, http.MethodGet, modelPath("lib/clip"), nil).Body.String()
	}
	before := detail()
	if !strings.Contains(before, "Wide") {
		t.Fatalf("detail = %s", before)
	}
	writeTestFile(t, filepath.Join(root, "clip", "clip.py"), strings.Replace(testParametricModel, "= 1", "= 5", 1))
	writeTestFile(t, filepath.Join(root, "clip", "presets.json"), `{"presets": {}}`)
	srv.handleSourceFileChanged(root)
	if detail() == before {
		t.Fatal("the edits are not seen")
	}

	events, _ := readEvents(t, srv)
	waitForEvent(t, events, "connected")
	st := mustDiscard(t, srv, "lib/clip",
		git.ShownFile{Path: "clip/clip.py", Status: git.Modified}, git.ShownFile{Path: "clip/presets.json", Status: git.Modified})
	waitForEvent(t, events, "file-changed")
	if len(st.Changes) != 0 || len(trash.moved) != 0 {
		t.Errorf("changes = %+v, trashed %v", st.Changes, trash.moved)
	}
	if got := detail(); got != before {
		t.Errorf("detail = %s\nwant %s", got, before)
	}
}

func TestDiscardedNewModelKeepsItsPresetsForItself(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{"other/clip.py": testParametricModel})
	writeTestFile(t, filepath.Join(root, "shelf", "clip.py"), testParametricModel)
	writeTestFile(t, filepath.Join(root, "shelf", "clip.presets.json"), "{}")
	startWorker(t, srv)
	saveUserPreset(t, srv, "lib/shelf/clip", "Mine")

	mustDiscard(t, srv, "lib/shelf/clip",
		git.ShownFile{Path: "shelf/clip.py", Status: git.Untracked}, git.ShownFile{Path: "shelf/clip.presets.json", Status: git.Untracked})
	if len(trash.moved) != 2 {
		t.Errorf("trashed %v", trash.moved)
	}
	if got := listedModelIDs(t, srv); got != "lib/other/clip" {
		t.Errorf("models = %s", got)
	}
	if got := userPresetLabels(t, srv, "lib/other/clip"); got != "" {
		t.Errorf("another model got the presets %q", got)
	}
	if err := os.Rename(filepath.Join(trash.dir, "clip.py"), filepath.Join(root, "shelf", "clip.py")); err != nil {
		t.Fatal(err)
	}
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/shelf/clip"); got != "Mine" {
		t.Errorf("presets of the restored model = %q", got)
	}
}

// The page's word is not enough to take a model for deleted.
func TestDiscardOfAnotherModelsFileLeavesThePresetsOfTheNamedOne(t *testing.T) {
	srv, root, _ := discardServer(t, map[string]string{"clip.py": testParametricModel})
	writeTestFile(t, filepath.Join(root, "peg.py"), testParametricModel)
	startWorker(t, srv)
	saveUserPreset(t, srv, "lib/clip", "Mine")
	mustDiscard(t, srv, "lib/clip", git.ShownFile{Path: "peg.py", Status: git.Untracked})
	mkdir(t, filepath.Join(root, "sub"))
	if err := os.Rename(filepath.Join(root, "clip.py"), filepath.Join(root, "sub", "clip.py")); err != nil {
		t.Fatal(err)
	}
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/sub/clip"); got != "Mine" {
		t.Errorf("presets = %q, so the model was taken for deleted", got)
	}
}

func TestDiscardedMoveTakesTheUserPresetsBack(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{"shelf/clip.py": testParametricModel})
	mkdir(t, filepath.Join(root, "other"))
	testutil.Git(t, root, "mv", "shelf/clip.py", "other/clip.py")
	startWorker(t, srv)
	saveUserPreset(t, srv, "lib/other/clip", "Mine")
	mustDiscard(t, srv, "lib/other/clip", git.ShownFile{Path: "other/clip.py", OrigPath: "shelf/clip.py", Status: git.Renamed})
	if got := listedModelIDs(t, srv); got != "lib/shelf/clip" || len(trash.moved) != 1 {
		t.Errorf("models = %s, trashed %v", got, trash.moved)
	}
	if got := userPresetLabels(t, srv, "lib/shelf/clip"); got != "Mine" {
		t.Errorf("presets = %q", got)
	}
}

func TestDiscardThroughALinkToTheLibrary(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{"clip.py": testModel})
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(root, link); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}
	changeConfig(t, srv, func(c *config.Config) { c.Libraries[0].Path = link })
	writeTestFile(t, filepath.Join(root, "notes.md"), "n\n")
	if st := mustDiscard(t, srv, "lib/clip", git.ShownFile{Path: "notes.md", Status: git.Untracked}); len(st.Changes) != 0 || len(trash.moved) != 1 {
		t.Errorf("changes = %+v, trashed %v", st.Changes, trash.moved)
	}
}

func TestDiscardRefusals(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{"clip.py": "one\n", "locked/peg.py": "one\n"})
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = append(c.Libraries,
			config.Library{ID: "locked", Name: "Locked", Path: filepath.Join(root, "locked"), ReadOnly: true})
	})
	for _, name := range []string{"clip.py", "locked/peg.py", "new.md", "locked/new.md"} {
		writeTestFile(t, filepath.Join(root, name), "two\n")
	}
	modified := git.ShownFile{Path: "clip.py", Status: git.Modified}
	for name, tc := range map[string]struct {
		file   git.ShownFile
		status int
		code   string
	}{
		"nested read-only":          {git.ShownFile{Path: "locked/peg.py", Status: git.Modified}, http.StatusForbidden, "library_read_only"},
		"new in nested read-only":   {git.ShownFile{Path: "locked/new.md", Status: git.Untracked}, http.StatusForbidden, "library_read_only"},
		"moved out of a read-only":  {git.ShownFile{Path: "a.py", OrigPath: "locked/peg.py", Status: git.Renamed}, http.StatusForbidden, "library_read_only"},
		"outside":                   {git.ShownFile{Path: "../x.md", Status: git.Untracked}, http.StatusBadRequest, "invalid_path"},
		"old path outside":          {git.ShownFile{Path: "new.md", OrigPath: "../x.md", Status: git.Renamed}, http.StatusBadRequest, "invalid_path"},
		"in .git":                   {git.ShownFile{Path: ".git/config", Status: git.Untracked}, http.StatusBadRequest, "invalid_path"},
		"a new file that is gone":   {git.ShownFile{Path: "gone.md", Status: git.Untracked}, http.StatusConflict, "files_changed"},
		"shown as something else":   {git.ShownFile{Path: "new.md", Status: git.Added}, http.StatusConflict, "files_changed"},
		"shown as changed, but not": {git.ShownFile{Path: "other.py", Status: git.Deleted}, http.StatusConflict, "files_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, srv, http.MethodPost, discardURL,
				gitDiscardRequest{Model: "lib/clip", Files: []git.ShownFile{modified, tc.file}}, tc.status, tc.code)
		})
	}
	one := gitDiscardRequest{Model: "lib/clip", Files: []git.ShownFile{modified, {Path: "new.md", Status: git.Untracked}}}
	wantRefusal(t, srv, http.MethodPost, "/api/libraries/locked/git/discard", one, http.StatusForbidden, "library_read_only")
	wantRefusal(t, srv, http.MethodPost, "/api/libraries/nope/git/discard", one, http.StatusNotFound, "library_not_found")

	srv.SetTrash(nil)
	wantRefusal(t, srv, http.MethodPost, discardURL, one, http.StatusBadRequest, "desktop_unavailable")
	// The trash comes first, so when that fails nothing has been lost.
	srv.SetTrash(&fakeTrash{err: errors.New("no trash on this drive")})
	refused := wantRefusal(t, srv, http.MethodPost, discardURL, one, http.StatusInternalServerError, "trash_failed")
	if !strings.Contains(refused["error"].(string), "no trash on this drive") {
		t.Errorf("error = %v", refused["error"])
	}
	for _, name := range []string{"clip.py", "locked/peg.py", "new.md", "locked/new.md"} {
		wantFileContent(t, filepath.Join(root, name), "two\n")
	}
	if len(trash.moved) != 0 {
		t.Errorf("trashed %v", trash.moved)
	}
}
