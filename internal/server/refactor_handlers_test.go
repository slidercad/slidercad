package server

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
)

const testParametricModel = "from dataclasses import dataclass\n\n@dataclass\nclass P:\n    width: int = 1\n\n" +
	"def create(params: P): return None\n"

func ptr[T any](v T) *T { return &v }

func refactorURL(library, action string) string {
	return "/api/libraries/" + library + "/refactor/" + action
}

func previewRefactor(t *testing.T, srv *Server, change worker.RefactorChange) refactorPreviewResponse {
	t.Helper()
	var preview refactorPreviewResponse
	decode(t, mustServe(t, srv, http.MethodPost, refactorURL("lib", "preview"), refactorRequest{change}), &preview)
	return preview
}

// applyChange previews a change in "lib" and makes it.
func applyChange(t *testing.T, srv *Server, change worker.RefactorChange) (refactorPreviewResponse, worker.RefactorResult) {
	t.Helper()
	preview := previewRefactor(t, srv, change)
	if !preview.CanApply {
		t.Fatalf("cannot apply: %+v", preview.Unrewritable)
	}
	var result worker.RefactorResult
	decode(t, mustServe(t, srv, http.MethodPost, refactorURL("lib", "apply"),
		applyRefactorRequest{RefactorChange: change, Fingerprint: preview.Fingerprint}), &result)
	return preview, result
}

func wantRefactorRefused(t *testing.T, srv *Server, library string, change worker.RefactorChange, status int, code string) {
	t.Helper()
	for action, body := range map[string]any{
		"preview": refactorRequest{change},
		"apply":   applyRefactorRequest{RefactorChange: change, Fingerprint: "any"},
	} {
		rec := serve(srv, http.MethodPost, refactorURL(library, action), body)
		if rec.Code != status || !strings.Contains(rec.Body.String(), `"`+code+`"`) {
			t.Errorf("%s of %+v = %d %s, want %d %s", action, change, rec.Code, rec.Body, status, code)
		}
	}
}

func saveUserPreset(t *testing.T, srv *Server, modelID, label string) {
	t.Helper()
	mustServe(t, srv, http.MethodPost, modelPath(modelID, "/presets"),
		map[string]any{"label": label, "params": map[string]any{"width": 2}, "scope": "user"})
}

// userPresetLabels lists the user's own presets of a model.
func userPresetLabels(t *testing.T, srv *Server, modelID string) string {
	t.Helper()
	var resp struct {
		Presets []struct{ Label, Source string }
	}
	decode(t, mustServe(t, srv, http.MethodGet, modelPath(modelID, "/presets"), nil), &resp)
	var labels []string
	for _, preset := range resp.Presets {
		if preset.Source == "user" {
			labels = append(labels, preset.Label)
		}
	}
	return strings.Join(labels, ",")
}

func listedModelIDs(t *testing.T, srv *Server) string {
	t.Helper()
	var resp modelsResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/models", nil), &resp)
	var ids []string
	for _, m := range resp.Models {
		ids = append(ids, m.ID)
	}
	return strings.Join(ids, ",")
}

func TestRefactorRenamesAModelWithItsPresetsAndImports(t *testing.T) {
	srv, root, _ := folderServer(t)
	writeTestFile(t, filepath.Join(root, "parts", "clip", "clip.py"), testParametricModel)
	writeTestFile(t, filepath.Join(root, "user.py"), "from parts.clip.clip import create\n")
	saveUserPreset(t, srv, "lib/parts/clip", "Mine")

	preview, result := applyChange(t, srv, worker.RefactorChange{
		Kind: "model", ModelID: "lib/parts/clip", NewName: ptr("hook"), Name: ptr("Big Hook"),
	})
	want := worker.MovedModel{OldID: "lib/parts/clip", NewID: "lib/parts/hook", Name: "Big Hook", HasUserPresets: true}
	if preview.UserPresetsCount != 1 || len(preview.MovedModels) != 1 || preview.MovedModels[0] != want {
		t.Errorf("preview = %+v", preview)
	}
	if !result.Changed || result.NewModelID != "lib/parts/hook" || result.NewPath != "parts/hook" ||
		len(result.RewrittenFiles) != 1 || result.RewrittenFiles[0].Path != "user.py" || result.MovedModels[0] != want {
		t.Errorf("result = %+v", result)
	}
	wantFileContent(t, filepath.Join(root, "user.py"), "from parts.hook.hook import create\n")
	if got := userPresetLabels(t, srv, "lib/parts/hook"); got != "Mine" {
		t.Errorf("presets after the rename = %q", got)
	}
}

func TestRefactorMovesAFolderToAnotherLibrary(t *testing.T) {
	other := filepath.Join(t.TempDir(), "other")
	mkdir(t, filepath.Join(other, "shelf"))
	srv, root, _ := folderServer(t, config.Library{ID: "other", Name: "Other", Path: other})
	writeTestFile(t, filepath.Join(root, "parts", "clip.py"), testParametricModel)
	writeTestFile(t, filepath.Join(root, "parts", "peg.py"), testParametricModel)
	writeTestFile(t, filepath.Join(root, "maths.py"), "from parts import peg\n")
	saveUserPreset(t, srv, "lib/parts/clip", "Mine")
	saveUserPreset(t, srv, "lib/parts/peg", "Ours")

	preview, _ := applyChange(t, srv, worker.RefactorChange{
		Kind: "folder", RelPath: "parts", TargetLibraryID: "other", TargetFolder: ptr("shelf"),
	})
	if preview.UserPresetsCount != 2 || preview.TargetLibraryName != "Other" {
		t.Errorf("preview = %+v", preview)
	}
	wantNotExist(t, filepath.Join(root, "parts"))
	wantFileContent(t, filepath.Join(root, "maths.py"), "from other.shelf.parts import peg\n")
	if got := listedModelIDs(t, srv); got != "other/shelf/parts/clip,other/shelf/parts/peg" {
		t.Errorf("models = %s", got)
	}
	for id, want := range map[string]string{"other/shelf/parts/clip": "Mine", "other/shelf/parts/peg": "Ours"} {
		if got := userPresetLabels(t, srv, id); got != want {
			t.Errorf("presets of %s = %q, want %q", id, got, want)
		}
	}
}

func TestRefactorRefusesWhatHasChanged(t *testing.T) {
	srv, root, _ := folderServer(t)
	writeTestFile(t, filepath.Join(root, "maths.py"), "X = 1\n")
	change := worker.RefactorChange{Kind: "helper", RelPath: "maths.py", NewName: ptr("sums")}
	preview := previewRefactor(t, srv, change)
	writeTestFile(t, filepath.Join(root, "user.py"), "import maths\n")

	rec := serve(srv, http.MethodPost, refactorURL("lib", "apply"),
		applyRefactorRequest{RefactorChange: change, Fingerprint: preview.Fingerprint})
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "refactor_changed") {
		t.Errorf("apply = %d %s, want 409 refactor_changed", rec.Code, rec.Body)
	}
	wantExists(t, filepath.Join(root, "maths.py"))
	wantFileContent(t, filepath.Join(root, "user.py"), "import maths\n")
}

func TestRefactorRefusals(t *testing.T) {
	base := t.TempDir()
	readOnly, nested := filepath.Join(base, "ro"), filepath.Join(base, "lib", "holder", "nested")
	mkdir(t, filepath.Join(readOnly, "folder"))
	srv := newTestServer(t, nil)
	root := filepath.Join(base, "lib")
	writeTestFile(t, filepath.Join(root, "clip.py"), testModel)
	mkdir(t, filepath.Join(root, "parts"))
	mkdir(t, nested)
	serveLibraries(t, srv,
		config.Library{ID: "lib", Name: "Lib", Path: root},
		config.Library{ID: "nested", Name: "Nested", Path: nested},
		config.Library{ID: "ro", Name: "RO", Path: readOnly, ReadOnly: true})

	model := func(change worker.RefactorChange) worker.RefactorChange {
		change.Kind, change.ModelID = "model", "lib/clip"
		return change
	}
	folder := func(path, name string) worker.RefactorChange {
		return worker.RefactorChange{Kind: "folder", RelPath: path, NewName: ptr(name)}
	}
	for _, tc := range []struct {
		library string
		change  worker.RefactorChange
		status  int
		code    string
	}{
		{"ro", folder("folder", "x"), 403, "library_read_only"},
		{"nope", folder("parts", "x"), 404, "library_not_found"},
		{"lib", model(worker.RefactorChange{TargetLibraryID: "ro", TargetFolder: ptr("")}), 403, "library_read_only"},
		{"lib", model(worker.RefactorChange{TargetLibraryID: "nope"}), 404, "library_not_found"},
		{"lib", model(worker.RefactorChange{TargetFolder: ptr("../ro")}), 400, "invalid_folder"},
		{"lib", model(worker.RefactorChange{NewName: ptr("not a name")}), 400, "invalid_name"},
		{"lib", worker.RefactorChange{Kind: "model", ModelID: "lib/none"}, 404, "model_not_found"},
		{"lib", worker.RefactorChange{Kind: "helper", RelPath: "../x.py"}, 404, "helper_not_found"},
		{"lib", folder("", "x"), 400, "invalid_folder"},
		{"lib", folder("../ro", "x"), 400, "invalid_folder"},
		{"lib", folder("holder", "x"), 409, "folder_holds_library"},
		{"lib", folder("parts", "a/b"), 400, "invalid_name"},
		{"lib", folder("parts", "exports"), 400, "invalid_name"},
		{"lib", folder("parts", "holder"), 409, "already_exists"},
	} {
		wantRefactorRefused(t, srv, tc.library, tc.change, tc.status, tc.code)
	}
	wantExists(t, filepath.Join(root, "clip.py"))
	wantExists(t, filepath.Join(root, "parts"))
}

func TestRefactorRefusesLinks(t *testing.T) {
	for kind, link := range linkKinds {
		t.Run(kind, func(t *testing.T) {
			srv, root, _ := folderServer(t)
			outside := t.TempDir()
			mkdir(t, filepath.Join(outside, "inner"))
			writeTestFile(t, filepath.Join(root, "clip.py"), testModel)
			link(t, outside, filepath.Join(root, "linked"))

			wantRefactorRefused(t, srv, "lib", worker.RefactorChange{
				Kind: "folder", RelPath: "linked", NewName: ptr("x"),
			}, http.StatusConflict, "symlink_not_allowed")
			wantRefactorRefused(t, srv, "lib", worker.RefactorChange{
				Kind: "model", ModelID: "lib/clip", TargetFolder: ptr("linked/inner"),
			}, http.StatusConflict, "symlink_not_allowed")
			wantExists(t, filepath.Join(root, "clip.py"))
		})
	}
}

// The worker keeps its own list of which libraries are read-only, so it must hear of a change.
func TestRefactorFollowsTheReadOnlySwitch(t *testing.T) {
	srv, root, _ := folderServer(t)
	writeTestFile(t, filepath.Join(root, "clip.py"), testModel)
	change := worker.RefactorChange{Kind: "model", ModelID: "lib/clip", NewName: ptr("hook")}
	lib := config.Library{ID: "lib", Name: "Lib", Path: root, ReadOnly: true}
	serveLibraries(t, srv, lib)
	wantRefactorRefused(t, srv, "lib", change, http.StatusForbidden, "library_read_only")
	lib.ReadOnly = false
	serveLibraries(t, srv, lib)
	applyChange(t, srv, change)
	wantExists(t, filepath.Join(root, "hook.py"))
}

func TestRenameModelRewritesImportsAndTakesPresets(t *testing.T) {
	srv, root, _ := folderServer(t)
	writeTestFile(t, filepath.Join(root, "clip", "clip.py"), testParametricModel)
	writeTestFile(t, filepath.Join(root, "user.py"), "from clip.clip import create\n")
	saveUserPreset(t, srv, "lib/clip", "Mine")

	rename := func(id string, body renameModelRequest) worker.RenameModelResponse {
		t.Helper()
		var resp worker.RenameModelResponse
		decode(t, mustServe(t, srv, http.MethodPost, modelPath(id, "/rename"), body), &resp)
		return resp
	}
	if got := rename("lib/clip", renameModelRequest{Name: ptr("Cable Clip")}); got.ModelID != "lib/clip" || got.Name != "Cable Clip" {
		t.Errorf("display name = %+v", got)
	}
	if got := rename("lib/clip", renameModelRequest{FileStem: ptr("hook")}); got.ModelID != "lib/hook" || !got.Changed {
		t.Errorf("file name = %+v", got)
	}
	wantFileContent(t, filepath.Join(root, "user.py"), "from hook.hook import create\n")
	if got := userPresetLabels(t, srv, "lib/hook"); got != "Mine" {
		t.Errorf("presets after the rename = %q", got)
	}

	writeTestFile(t, filepath.Join(root, "peg.py"), testModel)
	for _, tc := range []struct {
		id, stem string
		status   int
		code     string
	}{
		{"lib/peg", "hook", http.StatusConflict, "already_exists"},
		{"lib/peg", "a b", http.StatusBadRequest, "invalid_name"},
		{"lib/none", "x", http.StatusNotFound, "Unknown model"},
	} {
		rec := serve(srv, http.MethodPost, modelPath(tc.id, "/rename"), renameModelRequest{FileStem: &tc.stem})
		if rec.Code != tc.status || !strings.Contains(rec.Body.String(), tc.code) {
			t.Errorf("rename %s to %q = %d %s, want %d %s", tc.id, tc.stem, rec.Code, rec.Body, tc.status, tc.code)
		}
	}
}
