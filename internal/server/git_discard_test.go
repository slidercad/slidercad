package server

import (
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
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

// shownFiles gives changed files of the library "lib" as the page has them.
func shownFiles(t *testing.T, srv *Server, paths ...string) []git.ShownFile {
	t.Helper()
	var st gitLibraryStatus
	decode(t, mustServe(t, srv, http.MethodGet, "/api/libraries/lib/git/status", nil), &st)
	var files []git.ShownFile
	for _, path := range paths {
		i := slices.IndexFunc(st.Changes, func(c git.FileChange) bool { return c.Path == path })
		if i < 0 {
			t.Fatalf("%s has not changed: %+v", path, st.Changes)
		}
		c := st.Changes[i]
		files = append(files, git.ShownFile{
			Path: path, OrigPath: c.OrigPath, MovedFrom: c.MovedFrom, Status: c.Status, Fingerprint: c.Fingerprint,
		})
	}
	return files
}

func mustDiscard(t *testing.T, srv *Server, model string, paths ...string) gitLibraryStatus {
	t.Helper()
	files := shownFiles(t, srv, paths...)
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
	st := mustDiscard(t, srv, "lib/clip", "clip/clip.py", "clip/presets.json")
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

	mustDiscard(t, srv, "lib/shelf/clip", "shelf/clip.py", "shelf/clip.presets.json")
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
	mustDiscard(t, srv, "lib/clip", "peg.py")
	mkdir(t, filepath.Join(root, "sub"))
	if err := os.Rename(filepath.Join(root, "clip.py"), filepath.Join(root, "sub", "clip.py")); err != nil {
		t.Fatal(err)
	}
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/sub/clip"); got != "Mine" {
		t.Errorf("presets = %q, so the model was taken for deleted", got)
	}
}

func TestDiscardedRenameTakesTheUserPresetsBack(t *testing.T) {
	for name, staged := range map[string]bool{"staged": true, "unstaged": false} {
		t.Run(name, func(t *testing.T) {
			srv, root, _ := discardServer(t, map[string]string{
				"shelf/clip.py": testParametricModel, "other/hook.py": testParametricModel,
			})
			paths := []string{"hook.py"}
			if staged {
				testutil.Git(t, root, "mv", "shelf/clip.py", "hook.py")
			} else {
				if err := os.Rename(filepath.Join(root, "shelf", "clip.py"), filepath.Join(root, "hook.py")); err != nil {
					t.Fatal(err)
				}
				paths = append(paths, "shelf/clip.py")
			}
			startWorker(t, srv)
			saveUserPreset(t, srv, "lib/hook", "Mine")
			mustDiscard(t, srv, "lib/hook", paths...)
			if got := userPresetLabels(t, srv, "lib/shelf/clip"); got != "Mine" {
				t.Errorf("presets before reconciliation = %q", got)
			}
			listedModelIDs(t, srv)
			if got := userPresetLabels(t, srv, "lib/other/hook"); got != "" {
				t.Errorf("another model got %q", got)
			}
		})
	}
}

func TestDiscardedRenamePreservesExistingPresets(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{"clip.py": testParametricModel})
	startWorker(t, srv)
	saveUserPreset(t, srv, "lib/clip", "Original")
	testutil.Git(t, root, "mv", "clip.py", "hook.py")
	srv.handleSourceFileChanged(root)
	saveUserPreset(t, srv, "lib/hook", "Mine")
	mustDiscard(t, srv, "lib/hook", "hook.py")
	if got := userPresetLabels(t, srv, "lib/clip"); got != "Original" {
		t.Errorf("original presets = %q", got)
	}
	restoreHook(t, srv, root, trash)
}

func TestDiscardedRenameInterruptedAfterTrash(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{
		"clip.py": testParametricModel, "other/hook.py": testParametricModel,
	})
	testutil.Git(t, root, "mv", "clip.py", "hook.py")
	writeTestFile(t, filepath.Join(root, "notes.txt"), "notes")
	mkdir(t, filepath.Join(trash.dir, "notes.txt")) // The second move to the trash fails.
	startWorker(t, srv)
	saveUserPreset(t, srv, "lib/hook", "Mine")
	files := shownFiles(t, srv, "hook.py", "notes.txt")
	wantRefusal(t, srv, http.MethodPost, discardURL, gitDiscardRequest{Model: "lib/hook", Files: files},
		http.StatusInternalServerError, "trash_failed")
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/other/hook"); got != "" {
		t.Errorf("another model got %q", got)
	}
	restoreHook(t, srv, root, trash)
}

func restoreHook(t *testing.T, srv *Server, root string, trash *fakeTrash) {
	t.Helper()
	if err := os.Rename(filepath.Join(trash.dir, "hook.py"), filepath.Join(root, "hook.py")); err != nil {
		t.Fatal(err)
	}
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/hook"); got != "Mine" {
		t.Errorf("presets after recovery = %q", got)
	}
}

// A model moved in SliderCAD is not staged, so git has a deleted file and a new one.
func TestDiscardedMoveWithoutGitTakesTheUserPresetsBack(t *testing.T) {
	srv, root, trash := discardServer(t, map[string]string{
		"clip/clip.py": testParametricModel, "clip/presets.json": `{"presets": {"wide": {"label": "Wide", "params": {}}}}`,
	})
	startWorker(t, srv)
	mkdir(t, filepath.Join(root, "other"))
	if err := os.Rename(filepath.Join(root, "clip"), filepath.Join(root, "other", "clip")); err != nil {
		t.Fatal(err)
	}
	srv.handleSourceFileChanged(root)
	saveUserPreset(t, srv, "lib/other/clip", "Mine")
	st := mustDiscard(t, srv, "lib/other/clip",
		"clip/clip.py", "clip/presets.json", "other/clip/clip.py", "other/clip/presets.json")
	if got := listedModelIDs(t, srv); got != "lib/clip" || len(trash.moved) != 2 || len(st.Changes) != 0 {
		t.Errorf("models = %s, trashed %v, changes %+v", got, trash.moved, st.Changes)
	}
	if got := userPresetLabels(t, srv, "lib/clip"); got != "Mine" {
		t.Errorf("presets = %q, so the model was taken for deleted", got)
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
	if st := mustDiscard(t, srv, "lib/clip", "notes.md"); len(st.Changes) != 0 || len(trash.moved) != 1 {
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
	modified, fresh := shownFiles(t, srv, "clip.py")[0], shownFiles(t, srv, "new.md")[0]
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
		"shown as something else":   {git.ShownFile{Path: "new.md", Status: git.Added, Fingerprint: fresh.Fingerprint}, http.StatusConflict, "files_changed"},
		"edited since":              {git.ShownFile{Path: "new.md", Status: git.Untracked, Fingerprint: "4-1"}, http.StatusConflict, "files_changed"},
		"shown as changed, but not": {git.ShownFile{Path: "other.py", Status: git.Deleted}, http.StatusConflict, "files_changed"},
	} {
		t.Run(name, func(t *testing.T) {
			wantRefusal(t, srv, http.MethodPost, discardURL,
				gitDiscardRequest{Model: "lib/clip", Files: []git.ShownFile{modified, tc.file}}, tc.status, tc.code)
		})
	}
	one := gitDiscardRequest{Model: "lib/clip", Files: []git.ShownFile{modified, fresh}}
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
