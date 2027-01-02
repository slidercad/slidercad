package server

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/testutil"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

// modelOfWidth is testParametricModel with another default width.
func modelOfWidth(width string) string {
	return strings.Replace(testParametricModel, "= 1", "= "+width, 1)
}

// comparisonServer is discardServer with temporary folders of its own, so that leftovers show.
func comparisonServer(t *testing.T, files map[string]string, extra ...config.Library) (*Server, string) {
	t.Helper()
	srv, root, _ := discardServer(t, files, extra...)
	ownTempDir(t)
	return srv, root
}

func ownTempDir(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
}

// temporary lists SliderCAD's temporary folders of a kind: "compare" or "worker".
func temporary(t *testing.T, kind string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(os.TempDir(), "slidercad-"+kind+"-*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// wantLeft checks that only the given number of workers, each with a folder, and no copy of a commit are left.
func wantLeft(t *testing.T, srv *Server, workers int) {
	t.Helper()
	if copies, left := temporary(t, "compare"), temporary(t, "worker"); len(copies) != 0 || len(left) != workers {
		t.Errorf("left %v and %v, want no copy and %d workers", copies, left, workers)
	}
	if srv.currentComparison() != nil {
		t.Error("the comparison is still known")
	}
}

func compare(t *testing.T, srv *Server, modelID string) comparisonResponse {
	t.Helper()
	var answer comparisonResponse
	decode(t, mustServe(t, srv, http.MethodPost, modelPath(modelID, "/comparison"), "{}"), &answer)
	return answer
}

func endComparison(t *testing.T, srv *Server, modelID string) {
	t.Helper()
	mustServe(t, srv, http.MethodDelete, modelPath(modelID, "/comparison"), nil)
}

func TestComparisonAnswersWithTheLastCommit(t *testing.T) {
	srv, root := comparisonServer(t, map[string]string{
		"clip/clip.py":      modelOfWidth("3"),
		"clip/presets.json": `{"presets": {"wide": {"label": "Wide", "params": {"width": 30}}}}`,
	})
	writeTestFile(t, filepath.Join(root, "clip", "clip.py"), modelOfWidth("5"))
	writeTestFile(t, filepath.Join(root, "clip", "presets.json"), `{"presets": {"wide": {"label": "Wide", "params": {"width": 50}}}}`)
	startWorker(t, srv)
	saveUserPreset(t, srv, "lib/clip", "Mine")

	answer := compare(t, srv, "lib/clip")
	if answer.Commit.Subject != "first" || answer.Commit.SHA != testutil.Git(t, root, "rev-parse", "HEAD") || answer.Commit.ShortSHA == "" {
		t.Errorf("commit = %+v", answer.Commit)
	}
	if got := answer.Detail.Defaults["width"]; got != 3.0 {
		t.Errorf("default width = %v", got)
	}
	widths := map[string]any{}
	for _, preset := range answer.Detail.Presets {
		widths[preset.Label] = preset.ResolvedParams["width"]
	}
	if widths["Wide"] != 30.0 || widths["Mine"] != 2.0 {
		t.Errorf("widths by preset = %v", widths)
	}
	// The open model is still the current one.
	if body := mustServe(t, srv, http.MethodGet, modelPath("lib/clip"), nil).Body.String(); !strings.Contains(body, `"width":5`) {
		t.Errorf("current model = %s", body)
	}

	endComparison(t, srv, "lib/other")
	if srv.currentComparison() == nil {
		t.Fatal("closing another model's comparison ended this one")
	}
	endComparison(t, srv, "lib/clip")
	wantLeft(t, srv, 1)
	wantRefusal(t, srv, http.MethodPost, modelPath("lib/clip", "/comparison/render"), "{}", http.StatusConflict, "comparison_ended")
	endComparison(t, srv, "lib/clip")
}

func TestComparisonOfARenamedModel(t *testing.T) {
	srv, root := comparisonServer(t, map[string]string{
		"old.py": modelOfWidth("3"), "old.presets.json": `{"presets": {"wide": {"label": "Wide", "params": {"width": 30}}}}`,
	})
	testutil.Git(t, root, "mv", "old.py", "new.py")
	testutil.Git(t, root, "mv", "old.presets.json", "new.presets.json")
	startWorker(t, srv)
	saveUserPreset(t, srv, "lib/new", "Mine")

	detail := compare(t, srv, "lib/new").Detail
	var labels []string
	for _, preset := range detail.Presets {
		labels = append(labels, preset.Label)
	}
	if got := strings.Join(labels, ","); detail.Model.ID != "lib/old" || !strings.Contains(got, "Wide") || !strings.Contains(got, "Mine") {
		t.Errorf("model %s with presets %s", detail.Model.ID, got)
	}
}

func TestComparisonReadsTheUsersPresetsAgain(t *testing.T) {
	srv, root := comparisonServer(t, map[string]string{
		"clip.py": modelOfWidth("3"), "clip.presets.json": `{"presets": {"wide": {"label": "Wide", "params": {"width": 30}}}}`,
	})
	writeTestFile(t, filepath.Join(root, "clip.py"), modelOfWidth("5"))
	startWorker(t, srv)
	wantRefusal(t, srv, http.MethodGet, modelPath("lib/clip", "/comparison"), nil, http.StatusConflict, "comparison_ended")
	started := compare(t, srv, "lib/clip")

	// The user's own preset is part of the answer, and what the library file has by now is not.
	saveUserPreset(t, srv, "lib/clip", "Mine")
	writeTestFile(t, filepath.Join(root, "clip.presets.json"), `{"presets": {"wide": {"label": "Wide", "params": {"width": 50}}}}`)
	var answer comparisonResponse
	decode(t, mustServe(t, srv, http.MethodGet, modelPath("lib/clip", "/comparison"), nil), &answer)
	widths := map[string]any{}
	for _, preset := range answer.Detail.Presets {
		widths[preset.Label] = preset.ResolvedParams["width"]
	}
	if answer.Commit != started.Commit || widths["Wide"] != 30.0 || widths["Mine"] != 2.0 || answer.Detail.Defaults["width"] != 3.0 {
		t.Errorf("commit %+v, widths %v, defaults %v", answer.Commit, widths, answer.Detail.Defaults)
	}
	wantRefusal(t, srv, http.MethodGet, modelPath("lib/other", "/comparison"), nil, http.StatusConflict, "comparison_ended")
}

// Both libraries are in one repository, so the model is built with the sibling as that commit has it.
func TestComparisonTakesSiblingLibrariesFromTheCommit(t *testing.T) {
	const user = "from dataclasses import dataclass\nfrom shared.sizes import WIDTH\n\n" +
		"@dataclass\nclass P:\n    width: int = WIDTH\n\ndef create(params: P): return None\n"
	srv, root := comparisonServer(t, map[string]string{"parts/clip.py": user, "shared/sizes.py": "WIDTH = 3\n"})
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{
			{ID: "parts", Name: "Parts", Path: filepath.Join(root, "parts"), ReadOnly: true},
			{ID: "shared", Name: "Shared", Path: filepath.Join(root, "shared")},
		}
	})
	writeTestFile(t, filepath.Join(root, "shared", "sizes.py"), "WIDTH = 5\n")
	writeTestFile(t, filepath.Join(root, "parts", "clip.py"), user+"# edited\n")
	startWorker(t, srv)
	if got := compare(t, srv, "parts/clip").Detail.Defaults["width"]; got != 3.0 {
		t.Errorf("default width = %v", got)
	}
}

func TestComparisonRendersWithEditsOutsideTheCommit(t *testing.T) {
	// Report the imported value before tessellation so the test runs without CAD dependencies.
	const model = "from shared.sizes import WIDTH\n\ndef create(): raise ValueError(f'width={WIDTH}')\n"
	shared := t.TempDir()
	code := filepath.Join(shared, "sizes.py")
	data := filepath.Join(shared, "width.txt")
	writeTestFile(t, code, "WIDTH = 3\n")
	srv, root := comparisonServer(t, map[string]string{"clip.py": model},
		config.Library{ID: "shared", Name: "Shared", Path: shared})
	writeTestFile(t, filepath.Join(root, "clip.py"), model+"# edited\n")
	startWorker(t, srv)
	compare(t, srv, "lib/clip")
	check := func(width string) {
		t.Helper()
		answer := wantRefusal(t, srv, http.MethodPost, modelPath("lib/clip", "/comparison/render"),
			"{}", http.StatusUnprocessableEntity, codeComparedModel)
		if !strings.Contains(answer["error"].(string), "width="+width) {
			t.Fatalf("render = %v, want width %s", answer, width)
		}
	}
	check("3")
	// The worker detects loaded Python files itself, even before a watcher notification.
	writeTestFile(t, data, "5")
	writeTestFile(t, code, "from pathlib import Path\nWIDTH = int(Path(__file__).with_name('width.txt').read_text())\n")
	check("5")
	writeTestFile(t, data, "7")
	srv.handleSourceFileChanged(data)
	check("7")
}

func TestComparisonRefusals(t *testing.T) {
	srv, root := comparisonServer(t, map[string]string{
		"broken.py": "from dataclasses import dataclass\nimport no_such_module\n\n@dataclass\nclass P:\n    width: int = 1\n\n" +
			"def create(params: P): return None\n",
		"helper.py": "SIZE = 1\n",
	})
	for _, name := range []string{"broken.py", "helper.py", "fresh.py"} {
		writeTestFile(t, filepath.Join(root, name), testParametricModel)
	}
	startWorker(t, srv)

	for _, c := range []struct {
		model   string
		status  int
		code    string
		message string
	}{
		{"lib/nope", http.StatusNotFound, "model_not_found", "nope"},
		{"lib/fresh", http.StatusConflict, "not_in_last_commit", "The last commit does not have this model"},
		{"lib/helper", http.StatusUnprocessableEntity, codeComparedModel, "The last commit has helper.py"},
		{"lib/broken", http.StatusUnprocessableEntity, codeComparedModel, "The last commit's version of this model does not load"},
	} {
		answer := wantRefusal(t, srv, http.MethodPost, modelPath(c.model, "/comparison"), "{}", c.status, c.code)
		if message, _ := answer["error"].(string); !strings.Contains(message, c.message) {
			t.Errorf("%s: message = %q", c.model, message)
		}
		if traceback, _ := answer["traceback"].(string); c.model == "lib/broken" && !strings.Contains(traceback, "no_such_module") {
			t.Errorf("traceback = %q", traceback)
		}
		wantLeft(t, srv, 1)
	}

	unborn := t.TempDir()
	testutil.Git(t, unborn, "init")
	writeTestFile(t, filepath.Join(unborn, "clip.py"), testParametricModel)
	plain := t.TempDir()
	writeTestFile(t, filepath.Join(plain, "clip.py"), testParametricModel)
	serveLibraries(t, srv, config.Library{ID: "unborn", Name: "Unborn", Path: unborn}, config.Library{ID: "plain", Name: "Plain", Path: plain})
	wantRefusal(t, srv, http.MethodPost, modelPath("unborn/clip", "/comparison"), "{}", http.StatusConflict, "no_commit_yet")
	wantRefusal(t, srv, http.MethodPost, modelPath("plain/clip", "/comparison"), "{}", http.StatusConflict, "not_git_repo")
	wantLeft(t, srv, 1)
}

func TestComparisonNeedsTheDesktopApp(t *testing.T) {
	srv := newTestServer(t, nil)
	wantRefusal(t, srv, http.MethodPost, modelPath("lib/clip", "/comparison"), "{}", http.StatusBadRequest, "desktop_unavailable")
	wantRefusal(t, srv, http.MethodPost, modelPath("lib/clip", "/comparison/render"), "{}", http.StatusBadRequest, "desktop_unavailable")
	wantRefusal(t, srv, http.MethodGet, modelPath("lib/clip", "/comparison"), nil, http.StatusBadRequest, "desktop_unavailable")
	wantRefusal(t, srv, http.MethodDelete, modelPath("lib/clip", "/comparison"), nil, http.StatusBadRequest, "desktop_unavailable")
}

func TestComparisonEndsWithWhatItWasMadeFrom(t *testing.T) {
	for name, c := range map[string]struct {
		end     func(t *testing.T, srv *Server)
		workers int
	}{
		"shutdown": {func(_ *testing.T, srv *Server) { srv.Shutdown() }, 0},
		"libraries changed": {func(t *testing.T, srv *Server) {
			serveLibraries(t, srv, append(srv.cfgStore.Get().Libraries, config.Library{ID: "more", Name: "More", Path: t.TempDir()})...)
		}, 1},
		"environment upgrade": {func(_ *testing.T, srv *Server) { srv.envOps.stopWorker() }, 0},
	} {
		t.Run(name, func(t *testing.T) {
			srv, _ := comparisonServer(t, map[string]string{"clip.py": testParametricModel})
			startWorker(t, srv)
			compare(t, srv, "lib/clip")
			if len(temporary(t, "compare")) != 1 || len(temporary(t, "worker")) != 2 {
				t.Fatal("no comparison is running")
			}
			c.end(t, srv)
			wantLeft(t, srv, c.workers)
		})
	}
}

func TestSecondComparisonTakesThePlaceOfTheFirst(t *testing.T) {
	srv, _ := comparisonServer(t, map[string]string{"a.py": testParametricModel, "b.py": testParametricModel})
	startWorker(t, srv)
	compare(t, srv, "lib/a")
	first := srv.currentComparison()
	if got := compare(t, srv, "lib/b").Detail.Model.ID; got != "lib/b" {
		t.Errorf("model = %s", got)
	}
	if running, _ := first.worker.Status(); running {
		t.Error("the first comparison's worker still runs")
	}
	if len(temporary(t, "compare")) != 1 || len(temporary(t, "worker")) != 2 {
		t.Errorf("left %v and %v", temporary(t, "compare"), temporary(t, "worker"))
	}
	wantRefusal(t, srv, http.MethodPost, modelPath("lib/a", "/comparison/render"), "{}", http.StatusConflict, "comparison_ended")
}

// comparedWorker stands in for both workers and says in its answers whether it reads a copy of a commit.
// On one holding a file named never_ready it does not get ready.
const comparedWorker = `
LIBRARIES = json.loads(sys.argv[sys.argv.index("--libraries-json") + 1])
COPIED = any("slidercad-compare-" in library["path"] for library in LIBRARIES)
if COPIED and os.path.exists(os.path.join(LIBRARIES[0]["path"], "never_ready")):
    time.sleep(60)
MODEL = {"id": "lib/clip", "library_id": "lib", "rel_path": "clip.py", "name": "Clip"}

class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized():
            return
        if self.path == "/models":
            self.send_json({"ok": True, "models": [MODEL]})
        else:
            self.send_json({"ok": True, "model": MODEL, "defaults": {"width": 1}})

    def do_POST(self):
        if not self.authorized():
            return
        body = self.read_json()
        if self.path == "/presets/resolve":
            self.send_json({"ok": True, "presets": {}, "components": {}})
        elif body.get("params", {}).get("width") == 13:
            self.send_json({"ok": False, "error": "ValueError: too thin", "summary": "Too thin", "traceback": "Traceback"}, 422)
        else:
            self.send_json({"ok": True, "copied": COPIED, "asked": body})
`

func stubComparisonServer(t *testing.T, files map[string]string) *Server {
	t.Helper()
	testutil.IsolateGit(t)
	setIsolatedTestEnv(t)
	ownTempDir(t)
	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	srv := New(cfgStore, worker.NewManager(workertest.HandlerFS(comparedWorker)), &stubDialogs{})
	t.Cleanup(srv.Shutdown)
	root := t.TempDir()
	for name, content := range files {
		writeTestFile(t, filepath.Join(root, name), content)
	}
	testutil.Git(t, root, "init")
	testutil.Git(t, root, "add", ".")
	testutil.Git(t, root, "commit", "-m", "first")
	changeConfig(t, srv, func(c *config.Config) {
		c.PythonPath = findTestPython(t)
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: root}}
	})
	return srv
}

func TestComparisonRender(t *testing.T) {
	srv := stubComparisonServer(t, map[string]string{"clip.py": testParametricModel})
	compare(t, srv, "lib/clip")
	target := modelPath("lib/clip", "/comparison/render")
	answer := serveJSON(t, srv, http.MethodPost, target, comparisonRenderRequest{Params: map[string]any{"width": 2}, Layout: "print"}, http.StatusOK)
	asked, _ := answer["asked"].(map[string]any)
	if answer["copied"] != true || asked["layout"] != "print" || asked["include_preview"] != false {
		t.Errorf("answer = %v", answer)
	}
	if answer := serveJSON(t, srv, http.MethodPost, modelPath("lib/clip", "/render"), "{}", http.StatusOK); answer["copied"] != false {
		t.Errorf("the model itself was built from the copy: %v", answer)
	}

	failure := wantRefusal(t, srv, http.MethodPost, target, comparisonRenderRequest{Params: map[string]any{"width": 13}},
		http.StatusUnprocessableEntity, codeComparedModel)
	if failure["error"] != "The last commit's version of this model does not build: ValueError: too thin" ||
		failure["summary"] != "Too thin" || failure["traceback"] != "Traceback" {
		t.Errorf("failure = %v", failure)
	}
}

func TestComparisonStoppedWhileItStarts(t *testing.T) {
	for name, stop := range map[string]func(t *testing.T, srv *Server){
		"closed":   func(t *testing.T, srv *Server) { endComparison(t, srv, "lib/clip") },
		"shutdown": func(_ *testing.T, srv *Server) { srv.Shutdown() },
	} {
		t.Run(name, func(t *testing.T) {
			srv := stubComparisonServer(t, map[string]string{"clip.py": testParametricModel, "never_ready": ""})
			answered := make(chan *httptest.ResponseRecorder, 1)
			go func() { answered <- serve(srv, http.MethodPost, modelPath("lib/clip", "/comparison"), "{}") }()
			for deadline := time.Now().Add(20 * time.Second); len(temporary(t, "worker")) < 2; time.Sleep(10 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.Fatal("the second worker was not started")
				}
			}
			began := time.Now()
			stop(t, srv)
			if took := time.Since(began); took > 10*time.Second {
				t.Errorf("stopping took %s", took)
			}
			if rec := <-answered; rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "comparison_ended") {
				t.Errorf("start answered %d: %s", rec.Code, rec.Body.String())
			}
			left := 1
			if name == "shutdown" {
				left = 0
			}
			wantLeft(t, srv, left)
		})
	}
}
