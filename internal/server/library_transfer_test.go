package server

import (
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
)

const transferURL = "/api/libraries/models/transfer-files"

// newTransferTestServer configures a read-only library "models" holding the given files and an
// empty writable library "mine".
func newTransferTestServer(t *testing.T, files map[string]string) (srv *Server, locked, mine string) {
	t.Helper()
	srv = newTestServer(t, &stubDialogs{})
	base := t.TempDir()
	locked, mine = filepath.Join(base, "models"), filepath.Join(base, "mine")
	for rel, content := range files {
		writeTestFile(t, filepath.Join(locked, filepath.FromSlash(rel)), content)
	}
	if err := os.MkdirAll(mine, 0o755); err != nil {
		t.Fatal(err)
	}
	py := findTestPython(t)
	if _, err := srv.cfgStore.Update(func(c *config.Config) {
		c.Libraries = []config.Library{
			{ID: "models", Name: "SliderCAD Models", Path: locked, ReadOnly: true},
			{ID: "mine", Name: "My Models", Path: mine},
		}
		c.PythonPath = py
		c.OnboardingCompleted = true
	}); err != nil {
		t.Fatal(err)
	}
	return srv, locked, mine
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func mustNotExist(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Lstat(path); err == nil {
		t.Fatalf("%s should not exist", path)
	}
}

func filesOf(t *testing.T, out map[string]any) []string {
	t.Helper()
	var files []string
	for _, f := range out["files"].([]any) {
		files = append(files, f.(string))
	}
	return files
}

func TestTransferMovesModelWithPresetsAndRewritesImports(t *testing.T) {
	srv, locked, mine := newTransferTestServer(t, map[string]string{
		"clip/clip.py":      "from components.tab import Y\n",
		"clip/presets.json": `{"presets":{}}`,
		"clip/README.md":    "stays\n",
		"components/tab.py": "Y = 1\n",
	})
	out := postLibraryChange(t, srv, transferURL,
		map[string]any{"paths": []string{"clip/clip.py"}, "to_library_id": "mine", "delete_source": true}, http.StatusOK)
	if got, want := filesOf(t, out), []string{"clip/clip.py", "clip/presets.json"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("files = %v, want %v", got, want)
	}
	if got := readTestFile(t, filepath.Join(mine, "clip", "clip.py")); got != "from models.components.tab import Y\n" {
		t.Fatalf("moved model = %q", got)
	}
	if got := readTestFile(t, filepath.Join(mine, "clip", "presets.json")); got != `{"presets":{}}` {
		t.Fatalf("moved presets = %q", got)
	}
	mustNotExist(t, filepath.Join(locked, "clip", "clip.py"))
	mustNotExist(t, filepath.Join(locked, "clip", "presets.json"))
	if got := readTestFile(t, filepath.Join(locked, "clip", "README.md")); got != "stays\n" {
		t.Fatalf("unrelated file changed: %q", got)
	}
	if got := readTestFile(t, filepath.Join(locked, "components", "tab.py")); got != "Y = 1\n" {
		t.Fatalf("dependency changed: %q", got)
	}
}

func TestTransferCopyKeepsTheOriginalAndRemovesEmptyFoldersOnMove(t *testing.T) {
	srv, locked, mine := newTransferTestServer(t, map[string]string{"deep/er/part.py": "x = 1\n"})
	postLibraryChange(t, srv, transferURL,
		map[string]any{"paths": []string{"deep/er/part.py"}, "to_library_id": "mine"}, http.StatusOK)
	if readTestFile(t, filepath.Join(locked, "deep", "er", "part.py")) != "x = 1\n" ||
		readTestFile(t, filepath.Join(mine, "deep", "er", "part.py")) != "x = 1\n" {
		t.Fatal("a copy should leave both files")
	}

	if err := os.RemoveAll(filepath.Join(mine, "deep")); err != nil {
		t.Fatal(err)
	}
	postLibraryChange(t, srv, transferURL,
		map[string]any{"paths": []string{"deep/er/part.py"}, "to_library_id": "mine", "delete_source": true}, http.StatusOK)
	mustNotExist(t, filepath.Join(locked, "deep"))
}

func TestTransferFilesMovedTogetherKeepPlainImportsOfEachOther(t *testing.T) {
	srv, _, mine := newTransferTestServer(t, map[string]string{
		"clip/clip.py":        "from components.tab import Y\nfrom utils import Z\n",
		"components/tab.py":   "Y = 1\n",
		"utils.py":            "Z = 1\n",
		"components/other.py": "from utils import Z\n",
	})
	postLibraryChange(t, srv, transferURL, map[string]any{
		"paths": []string{"clip/clip.py", "components/tab.py"}, "to_library_id": "mine", "delete_source": true,
	}, http.StatusOK)
	// tab.py moved with clip.py, so clip.py finds it in its new library; utils.py stayed behind.
	if got := readTestFile(t, filepath.Join(mine, "clip", "clip.py")); got != "from components.tab import Y\nfrom models.utils import Z\n" {
		t.Fatalf("moved model = %q", got)
	}
}

func TestTransferRefusals(t *testing.T) {
	srv, locked, mine := newTransferTestServer(t, map[string]string{
		"clip.py":            "x = 1\n",
		"taken.py":           "x = 1\n",
		"notes.txt":          "n\n",
		"fresh.py":           "x = 1\n",
		"fresh.presets.json": "{}",
	})
	writeTestFile(t, filepath.Join(mine, "taken.py"), "mine\n")
	writeTestFile(t, filepath.Join(mine, "fresh.presets.json"), "someone else's\n")

	cases := []struct {
		name string
		body map[string]any
		url  string
		want int
		code string
	}{
		{"parent escape", map[string]any{"paths": []string{"../clip.py"}, "to_library_id": "mine"}, transferURL, 400, "invalid_path"},
		{"nested escape", map[string]any{"paths": []string{"a/../../clip.py"}, "to_library_id": "mine"}, transferURL, 400, "invalid_path"},
		{"absolute", map[string]any{"paths": []string{filepath.Join(locked, "clip.py")}, "to_library_id": "mine"}, transferURL, 400, "invalid_path"},
		{"drive letter", map[string]any{"paths": []string{"C:clip.py"}, "to_library_id": "mine"}, transferURL, 400, "invalid_path"},
		{"not python", map[string]any{"paths": []string{"notes.txt"}, "to_library_id": "mine"}, transferURL, 400, "invalid_path"},
		{"no paths", map[string]any{"paths": []string{}, "to_library_id": "mine"}, transferURL, 400, "invalid_path"},
		{"missing file", map[string]any{"paths": []string{"gone.py"}, "to_library_id": "mine"}, transferURL, 404, "path_not_found"},
		{"unknown destination", map[string]any{"paths": []string{"clip.py"}, "to_library_id": "nope"}, transferURL, 404, "library_not_found"},
		{"unknown source", map[string]any{"paths": []string{"clip.py"}, "to_library_id": "mine"}, "/api/libraries/nope/transfer-files", 404, "library_not_found"},
		{"same library", map[string]any{"paths": []string{"clip.py"}, "to_library_id": "models"}, transferURL, 400, "same_library"},
		{"read-only destination", map[string]any{"paths": []string{"clip.py"}, "to_library_id": "models"}, "/api/libraries/mine/transfer-files", 403, "library_read_only"},
		{"destination exists", map[string]any{"paths": []string{"clip.py", "taken.py"}, "to_library_id": "mine", "delete_source": true}, transferURL, 409, "already_exists"},
		{"destination presets exist", map[string]any{"paths": []string{"fresh.py"}, "to_library_id": "mine", "delete_source": true}, transferURL, 409, "already_exists"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			out := postLibraryChange(t, srv, tc.url, tc.body, tc.want)
			if out["code"] != tc.code {
				t.Fatalf("code = %v, want %s", out["code"], tc.code)
			}
		})
	}
	// Nothing was written or removed by any refusal, including the partly valid request.
	mustNotExist(t, filepath.Join(mine, "clip.py"))
	for _, name := range []string{"clip.py", "taken.py", "fresh.py", "fresh.presets.json"} {
		if _, err := os.Stat(filepath.Join(locked, name)); err != nil {
			t.Fatalf("%s was removed: %v", name, err)
		}
	}
	if got := readTestFile(t, filepath.Join(mine, "taken.py")); got != "mine\n" {
		t.Fatalf("existing destination file was overwritten: %q", got)
	}
}

func TestTransferRefusesLinksOutOfTheLibrary(t *testing.T) {
	srv, locked, mine := newTransferTestServer(t, map[string]string{"clip.py": "x = 1\n"})
	outside := t.TempDir()
	writeTestFile(t, filepath.Join(outside, "secret.py"), "TOKEN = 1\n")
	if err := os.Symlink(outside, filepath.Join(locked, "linked")); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	if err := os.Symlink(filepath.Join(outside, "secret.py"), filepath.Join(locked, "secret_link.py")); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}

	for _, rel := range []string{"linked/secret.py", "secret_link.py"} {
		out := postLibraryChange(t, srv, transferURL, map[string]any{"paths": []string{rel}, "to_library_id": "mine"}, http.StatusForbidden)
		if out["code"] != "forbidden_path" {
			t.Fatalf("%s: %v", rel, out)
		}
	}
	mustNotExist(t, filepath.Join(mine, "secret.py"))
	mustNotExist(t, filepath.Join(mine, "linked"))

	// A destination folder that is a link out of the destination library.
	if err := os.Symlink(outside, filepath.Join(mine, "escape")); err != nil {
		t.Skipf("cannot create symlinks here: %v", err)
	}
	writeTestFile(t, filepath.Join(locked, "escape", "clip.py"), "x = 1\n")
	out := postLibraryChange(t, srv, transferURL, map[string]any{"paths": []string{"escape/clip.py"}, "to_library_id": "mine"}, http.StatusForbidden)
	if out["code"] != "forbidden_path" {
		t.Fatalf("destination link: %v", out)
	}
	mustNotExist(t, filepath.Join(outside, "clip.py"))
}

func TestTransferRollsBackEverythingWhenAFileCannotBeMoved(t *testing.T) {
	srv, locked, mine := newTransferTestServer(t, map[string]string{
		"a/a.py":         "from utils import Z\n",
		"a/presets.json": "{}",
		"utils.py":       "Z = 1\n",
		"b/b.py":         "from utils import (\n", // does not parse, so its imports cannot be rewritten
	})
	out := postLibraryChange(t, srv, transferURL, map[string]any{
		"paths": []string{"a/a.py", "b/b.py"}, "to_library_id": "mine", "delete_source": true,
	}, http.StatusUnprocessableEntity)
	if out["code"] != "import_rewrite_failed" {
		t.Fatalf("got %v", out)
	}
	// a/a.py was already copied when b/b.py failed: the copy, its folder and its presets are gone.
	entries, err := os.ReadDir(mine)
	if err != nil || len(entries) != 0 {
		t.Fatalf("destination should be empty again, has %v (err %v)", entries, err)
	}
	for _, rel := range []string{"a/a.py", "a/presets.json", "utils.py", "b/b.py"} {
		if _, err := os.Stat(filepath.Join(locked, filepath.FromSlash(rel))); err != nil {
			t.Fatalf("%s was lost: %v", rel, err)
		}
	}
}

func TestRemovingOriginalsIsUndoneWhenOneCannotBeRemoved(t *testing.T) {
	dir := t.TempDir()
	writeTestFile(t, filepath.Join(dir, "a.py"), "x = 1\n")
	writeTestFile(t, filepath.Join(dir, "a.presets.json"), "{}")
	items := []transferItem{
		{rel: "a.py", src: filepath.Join(dir, "a.py"), srcContent: []byte("x = 1\n"),
			srcSidecar: filepath.Join(dir, "a.presets.json"), sidecarData: []byte("{}")},
		// Already gone, so removing it fails after the first item's files are deleted.
		{rel: "b.py", src: filepath.Join(dir, "b.py"), srcContent: []byte("y = 1\n")},
	}
	j := &transferJournal{}
	if err := removeTransferredSources(j, items); err == nil {
		t.Fatal("expected the removal to fail")
	}
	mustNotExist(t, filepath.Join(dir, "a.py"))
	j.rollback()
	if readTestFile(t, filepath.Join(dir, "a.py")) != "x = 1\n" || readTestFile(t, filepath.Join(dir, "a.presets.json")) != "{}" {
		t.Fatal("the removed originals were not restored")
	}
}

func TestCleanLibraryRelPath(t *testing.T) {
	for in, want := range map[string]string{
		"clip.py":       "clip.py",
		"a/b/clip.py":   "a/b/clip.py",
		`a\b\clip.py`:   "a/b/clip.py",
		"./a/./clip.py": "a/clip.py",
		"a/../clip.py":  "clip.py",
		" clip.py ":     "clip.py",
	} {
		if got, ok := cleanLibraryRelPath(in); !ok || got != want {
			t.Errorf("cleanLibraryRelPath(%q) = %q, %v; want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"", ".", "..", "../x.py", "a/../../x.py", "/x.py", "C:x.py", "x.txt", "x.py\x00", "dir/"} {
		if got, ok := cleanLibraryRelPath(in); ok {
			t.Errorf("cleanLibraryRelPath(%q) = %q; want a refusal", in, got)
		}
	}
}
