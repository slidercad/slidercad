package server

import (
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
)

func itemURL(library, kind, target string) string {
	return "/api/libraries/" + library + "/items/contents?" + url.Values{"kind": {kind}, "target": {target}}.Encode()
}

func itemContents(t *testing.T, srv *Server, kind, target string) itemContentsResponse {
	t.Helper()
	var resp itemContentsResponse
	decode(t, mustServe(t, srv, http.MethodGet, itemURL("lib", kind, target), nil), &resp)
	return resp
}

func deleteItem(srv *Server, library, kind, target, fingerprint string) (int, string) {
	rec := serve(srv, http.MethodPost, "/api/libraries/"+library+"/items/delete",
		deleteItemRequest{Kind: kind, Target: target, Fingerprint: fingerprint})
	return rec.Code, rec.Body.String()
}

// mustDeleteItem looks at an item in "lib" and deletes it.
func mustDeleteItem(t *testing.T, srv *Server, kind, target string) {
	t.Helper()
	if code, body := deleteItem(srv, "lib", kind, target, itemContents(t, srv, kind, target).Fingerprint); code != http.StatusOK {
		t.Fatalf("delete %s = %d %s", target, code, body)
	}
}

func TestDeletedModelComesBackWithItsPresets(t *testing.T) {
	srv, root, trash := folderServer(t)
	own := filepath.Join(root, "shelf", "clip")
	writeTestFile(t, filepath.Join(own, "clip.py"), testParametricModel)
	writeTestFile(t, filepath.Join(own, "README.md"), "# Clip\n")
	// It would get the presets if the deleted model were taken for one that moved.
	writeTestFile(t, filepath.Join(root, "other", "clip.py"), testParametricModel)
	writeTestFile(t, filepath.Join(root, "user.py"), "from shelf.clip import clip\n")
	saveUserPreset(t, srv, "lib/shelf/clip", "Mine")

	contents := itemContents(t, srv, "model", "lib/shelf/clip")
	if !contents.IsFolder || !contents.UserPresets || !contents.TrashAvailable || contents.FileCount != 2 ||
		contents.Path != "shelf/clip" || len(contents.ImportedBy) != 1 || contents.ImportedBy[0].Path != "user.py" {
		t.Fatalf("contents = %+v", contents)
	}
	wantOwn, err := resolvePath(own)
	if err != nil {
		t.Fatal(err)
	}
	mustDeleteItem(t, srv, "model", "lib/shelf/clip")
	if len(trash.moved) != 1 || !config.SamePath(trash.moved[0], wantOwn) {
		t.Errorf("trashed %v, want only %s", trash.moved, wantOwn)
	}
	if got := listedModelIDs(t, srv); got != "lib/other/clip" {
		t.Errorf("models = %s", got)
	}
	if got := userPresetLabels(t, srv, "lib/other/clip"); got != "" {
		t.Errorf("another model got the presets %q", got)
	}

	if err := os.Rename(filepath.Join(trash.dir, "clip"), own); err != nil {
		t.Fatal(err)
	}
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/shelf/clip"); got != "Mine" {
		t.Errorf("presets of the restored model = %q", got)
	}
	// Once restored they are as good as any other: they follow the model when it moves.
	moved := filepath.Join(root, "elsewhere", "clip")
	mkdir(t, filepath.Dir(moved))
	if err := errors.Join(os.Rename(own, moved), os.RemoveAll(filepath.Join(root, "other"))); err != nil {
		t.Fatal(err)
	}
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/elsewhere/clip"); got != "Mine" {
		t.Errorf("presets after a move = %q", got)
	}
}

func TestDeleteItemBesideOthersTakesOnlyItsFiles(t *testing.T) {
	srv, root, trash := folderServer(t)
	for _, name := range []string{"clip.py", "clip.presets.json", "peg.py"} {
		writeTestFile(t, filepath.Join(root, "shelf", name), map[bool]string{true: testModel, false: "{}"}[strings.HasSuffix(name, ".py")])
	}
	writeTestFile(t, filepath.Join(root, "shelf", "maths.py"), "X = 1\n")

	mustDeleteItem(t, srv, "model", "lib/shelf/clip")
	mustDeleteItem(t, srv, "helper", "shelf/maths.py")
	var names []string
	for _, path := range trash.moved {
		names = append(names, filepath.Base(path))
	}
	if want := []string{"clip.py", "clip.presets.json", "maths.py"}; !slices.Equal(names, want) {
		t.Errorf("trashed %v, want %v", names, want)
	}
	wantExists(t, filepath.Join(root, "shelf", "peg.py"))
}

func TestDeleteFolderKeepsPresetsForItsModels(t *testing.T) {
	srv, root, _ := folderServer(t)
	writeTestFile(t, filepath.Join(root, "shelf", "clip.py"), testParametricModel)
	writeTestFile(t, filepath.Join(root, "other", "clip.py"), testParametricModel)
	saveUserPreset(t, srv, "lib/shelf/clip", "Mine")

	if code, body := deleteFolder(srv, "lib", "shelf", folderContents(t, srv, "shelf").Fingerprint); code != http.StatusOK {
		t.Fatalf("delete = %d %s", code, body)
	}
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/other/clip"); got != "" {
		t.Errorf("another model got the presets %q", got)
	}
	writeTestFile(t, filepath.Join(root, "shelf", "clip.py"), testParametricModel)
	listedModelIDs(t, srv)
	if got := userPresetLabels(t, srv, "lib/shelf/clip"); got != "Mine" {
		t.Errorf("presets of the restored model = %q", got)
	}
}

func TestDeleteItemRefusals(t *testing.T) {
	readOnly := filepath.Join(t.TempDir(), "ro")
	writeTestFile(t, filepath.Join(readOnly, "clip.py"), testModel)
	srv, root, trash := folderServer(t, config.Library{ID: "ro", Name: "RO", Path: readOnly, ReadOnly: true})
	writeTestFile(t, filepath.Join(root, "clip.py"), testModel)
	writeTestFile(t, filepath.Join(root, "maths.py"), "X = 1\n")

	for _, tc := range []struct {
		library, kind, target string
		status                int
		code                  string
	}{
		{"ro", "model", "ro/clip", http.StatusForbidden, "library_read_only"},
		{"lib", "model", "ro/clip", http.StatusNotFound, "model_not_found"},
		{"nope", "model", "nope/clip", http.StatusNotFound, "library_not_found"},
		{"lib", "helper", "../ro/clip.py", http.StatusNotFound, "helper_not_found"},
		{"lib", "helper", "clip.py", http.StatusNotFound, "helper_not_found"},
		{"lib", "folder", "shelf", http.StatusBadRequest, "invalid_request"},
	} {
		rec := serve(srv, http.MethodGet, itemURL(tc.library, tc.kind, tc.target), nil)
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
			t.Errorf("contents of %+v = %d %s", tc, rec.Code, rec.Body)
		}
		if code, body := deleteItem(srv, tc.library, tc.kind, tc.target, "any"); code != tc.status || !strings.Contains(body, tc.code) {
			t.Errorf("delete of %+v = %d %s", tc, code, body)
		}
	}

	fingerprint := itemContents(t, srv, "helper", "maths.py").Fingerprint
	writeTestFile(t, filepath.Join(root, "maths.py"), "X = 2\n")
	if code, body := deleteItem(srv, "lib", "helper", "maths.py", fingerprint); code != http.StatusConflict ||
		!strings.Contains(body, "item_changed") {
		t.Errorf("delete of a changed file = %d %s, want 409 item_changed", code, body)
	}

	// Server builds have no trash, and nothing is ever deleted without one.
	srv.SetTrash(nil)
	contents := itemContents(t, srv, "helper", "maths.py")
	if code, body := deleteItem(srv, "lib", "helper", "maths.py", contents.Fingerprint); contents.TrashAvailable ||
		code != http.StatusBadRequest || !strings.Contains(body, "desktop_unavailable") {
		t.Errorf("delete without a trash = %d %s, want 400 desktop_unavailable", code, body)
	}
	srv.SetTrash(&fakeTrash{err: errors.New("no trash on this drive")})
	if code, body := deleteItem(srv, "lib", "helper", "maths.py", contents.Fingerprint); code != http.StatusInternalServerError ||
		!strings.Contains(body, "trash_failed") {
		t.Errorf("delete with a failing trash = %d %s, want 500 trash_failed", code, body)
	}
	wantExists(t, filepath.Join(root, "maths.py"))
	if len(trash.moved) != 0 {
		t.Errorf("trashed %v", trash.moved)
	}
}

func TestDeleteItemRefusesLinksAndLibraries(t *testing.T) {
	base := t.TempDir()
	root, nested := filepath.Join(base, "lib"), filepath.Join(base, "lib", "clip", "nested")
	writeTestFile(t, filepath.Join(root, "clip", "clip.py"), testModel)
	mkdir(t, nested)
	srv := newTestServer(t, nil)
	trash := &fakeTrash{dir: t.TempDir()}
	srv.SetTrash(trash)
	serveLibraries(t, srv,
		config.Library{ID: "lib", Name: "Lib", Path: root},
		config.Library{ID: "nested", Name: "Nested", Path: nested})
	if code, body := deleteItem(srv, "lib", "model", "lib/clip", "any"); code != http.StatusConflict ||
		!strings.Contains(body, "folder_holds_library") {
		t.Errorf("delete of a folder holding a library = %d %s", code, body)
	}

	outside := filepath.Join(base, "real.py")
	writeTestFile(t, outside, testModel)
	if err := os.Symlink(outside, filepath.Join(root, "linked.py")); err != nil {
		t.Skipf("symlinks unsupported on this platform: %v", err)
	}
	if code, _ := deleteItem(srv, "lib", "model", "lib/linked", "any"); code != http.StatusForbidden {
		t.Errorf("delete of a link out of the library = %d, want 403", code)
	}
	wantExists(t, outside)
	if len(trash.moved) != 0 {
		t.Errorf("trashed %v", trash.moved)
	}
}

// A list of models made while files were going says nothing about whose presets are left over.
func TestPresetsAreNotMatchedUpDuringAChange(t *testing.T) {
	srv, root, _ := folderServer(t)
	writeTestFile(t, filepath.Join(root, "shelf", "clip.py"), testParametricModel)
	saveUserPreset(t, srv, "lib/shelf/clip", "Mine")
	list := []worker.ModelInfo{{ID: "lib/other/clip"}}

	before := srv.presetEpoch()
	srv.libraryOpMu.Lock()
	release := srv.holdLibraryFiles()
	srv.reconcileUserPresets(list, before)
	release()
	srv.libraryOpMu.Unlock()
	srv.reconcileUserPresets(list, before)
	if got := userPresetLabels(t, srv, "lib/shelf/clip"); got != "Mine" {
		t.Fatalf("a stale list moved the presets: %q left", got)
	}
	srv.reconcileUserPresets(list, srv.presetEpoch())
	if got := userPresetLabels(t, srv, "lib/shelf/clip"); got != "" {
		t.Errorf("a current list left the presets %q", got)
	}
}
