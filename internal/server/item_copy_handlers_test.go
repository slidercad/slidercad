package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/worker"
)

func TestCopyModelAndHelper(t *testing.T) {
	srv, root, _ := folderServer(t)
	orig := filepath.Join(root, "models", "box")
	writeTestFile(t, filepath.Join(orig, "box.py"), "MODEL_NAME = \"Box\"\n"+testParametricModel)
	writeTestFile(t, filepath.Join(orig, "README.md"), "# Box\n")
	writeTestFile(t, filepath.Join(orig, "presets.json"), `{"presets":{"wide":{"label":"Wide","values":{"width":40}}}}`)
	writeTestFile(t, filepath.Join(orig, "__init__.py"), "from .box import create\n")
	writeTestFile(t, filepath.Join(root, "helpers", "maths.py"), "X = 1\n")

	displayName := "Box Copy"
	rec := mustServe(t, srv, http.MethodPost, "/api/libraries/lib/items/copy", copyItemRequest{
		Kind:    "model",
		Target:  "lib/models/box",
		NewName: "box_copy",
		Name:    &displayName,
	})
	var resp worker.CopyItemResponse
	decode(t, rec, &resp)
	if !resp.OK || resp.NewModelID != "lib/models/box_copy" || resp.NewPath != "models/box_copy/box_copy.py" {
		t.Fatalf("unexpected copy response: %+v", resp)
	}
	copiedPy, err := os.ReadFile(filepath.Join(root, "models", "box_copy", "box_copy.py"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(copiedPy), `MODEL_NAME = "Box Copy"`) {
		t.Errorf("copied MODEL_NAME not updated:\n%s", copiedPy)
	}
	copiedInit, err := os.ReadFile(filepath.Join(root, "models", "box_copy", "__init__.py"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(copiedInit), "from .box_copy import create") {
		t.Errorf("copied __init__.py not updated:\n%s", copiedInit)
	}
	wantExists(t, filepath.Join(root, "models", "box_copy", "README.md"))
	wantExists(t, filepath.Join(root, "models", "box_copy", "presets.json"))

	// Copying to an existing name returns 409 already_exists.
	dup := serve(srv, http.MethodPost, "/api/libraries/lib/items/copy", copyItemRequest{
		Kind:    "model",
		Target:  "lib/models/box",
		NewName: "box_copy",
	})
	if dup.Code != http.StatusConflict || !strings.Contains(dup.Body.String(), "already_exists") {
		t.Errorf("duplicate copy = %d %s", dup.Code, dup.Body.String())
	}

	// Copy a helper.
	rec = mustServe(t, srv, http.MethodPost, "/api/libraries/lib/items/copy", copyItemRequest{
		Kind:    "helper",
		Target:  "helpers/maths.py",
		NewName: "maths_v2",
	})
	var helperResp worker.CopyItemResponse
	decode(t, rec, &helperResp)
	if !helperResp.OK || helperResp.NewModelID != "" || helperResp.NewPath != "helpers/maths_v2.py" {
		t.Fatalf("unexpected helper copy response: %+v", helperResp)
	}
	wantExists(t, filepath.Join(root, "helpers", "maths_v2.py"))
}

func TestCopyRefusesReadOnlyLibrary(t *testing.T) {
	readOnly := filepath.Join(t.TempDir(), "ro")
	writeTestFile(t, filepath.Join(readOnly, "clip.py"), testModel)
	srv, _, _ := folderServer(t, config.Library{ID: "ro", Name: "RO", Path: readOnly, ReadOnly: true})
	rec := serve(srv, http.MethodPost, "/api/libraries/ro/items/copy", copyItemRequest{
		Kind:    "model",
		Target:  "ro/clip",
		NewName: "clip_copy",
	})
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "library_read_only") {
		t.Fatalf("read-only copy = %d %s", rec.Code, rec.Body.String())
	}
}
