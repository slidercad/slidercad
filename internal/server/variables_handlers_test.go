package server

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
)

func TestVariablesCRUDValidationAndUsageLifecycle(t *testing.T) {
	libDir := t.TempDir()
	modelDir := filepath.Join(libDir, "tray")
	mkdir(t, modelDir)

	modelSrc := `from __future__ import annotations
from dataclasses import dataclass
from slidercad import group, param

@dataclass
class LidParams:
    width: float = param(40.0, unit="mm")
    clearance: float = param(0.2, unit="mm")

@dataclass
class TrayParams:
    width: float = param(40.0, unit="mm")
    slots: int = param(2, min=1, max=10)
    lid: LidParams = group(LidParams, bind={"width": "width"})

def create(params: TrayParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "tray.py"), modelSrc)
	writeTestFile(t, filepath.Join(modelDir, "presets.json"), `{
  "base": {"label": "Standard Tray"},
  "presets": {
    "wide": {"label": "Wide Tray", "params": {"width": 80.0}}
  }
}`)

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv, config.Library{ID: "lib", Name: "Lib", Path: libDir})

	events, _ := readEvents(t, srv)
	waitConnected(t, events)

	// 1. Validation errors on create.
	rec := serve(srv, http.MethodPost, "/api/variables", `{"name":"bad-name","value":1.0}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_variable_name") {
		t.Fatalf("bad name status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = serve(srv, http.MethodPost, "/api/variables", `{"name":"gap"}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_variable_value") {
		t.Fatalf("missing value status=%d body=%s", rec.Code, rec.Body.String())
	}
	rec = serve(srv, http.MethodPost, "/api/variables", `{"name":"gap","value":null}`)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "invalid_variable_value") {
		t.Fatalf("null value status=%d body=%s", rec.Code, rec.Body.String())
	}

	// 2. Create two variables (float + integer).
	var varsResp variablesResponse
	decode(t, mustServe(t, srv, http.MethodPost, "/api/variables", `{"name":"magnet_clearance","value":0.1,"unit":"mm","description":"Magnet gap"}`), &varsResp)
	if !varsResp.OK || len(varsResp.Variables) != 1 || varsResp.Variables[0].Name != "magnet_clearance" || varsResp.Variables[0].Value != 0.1 {
		t.Fatalf("unexpected create response: %+v", varsResp)
	}
	waitForEvent(t, events, "variables-changed")

	// Duplicate rejected with 409.
	rec = serve(srv, http.MethodPost, "/api/variables", `{"name":"magnet_clearance","value":0.2}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate create status=%d, want 409: %s", rec.Code, rec.Body.String())
	}

	mustServe(t, srv, http.MethodPost, "/api/variables", `{"name":"slot_count","value":4}`)
	waitForEvent(t, events, "variables-changed")

	// 3. Save a user preset linking both fields (including float width bound to lid.width).
	mustServe(t, srv, http.MethodPost, "/api/variables", `{"name":"tray_width","value":64.0,"unit":"mm"}`)
	waitForEvent(t, events, "variables-changed")

	var saveResp struct {
		OK      bool             `json:"ok"`
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPost, modelPath("lib/tray", "/presets"), map[string]any{
		"label": "Custom Linked",
		"scope": "user",
		"params": map[string]any{
			"width": 64.0,
			"slots": 4,
			"lid":   map[string]any{"width": 64.0, "clearance": 0.1},
		},
		"links": map[string]string{
			"width":         "tray_width",
			"slots":         "slot_count",
			"lid.clearance": "magnet_clearance",
		},
	}), &saveResp)
	var custom *presets.Preset
	for i := range saveResp.Presets {
		if saveResp.Presets[i].Key == "custom_linked" {
			custom = &saveResp.Presets[i]
		}
	}
	if custom == nil {
		t.Fatalf("missing custom_linked preset: %+v", saveResp.Presets)
	}
	if custom.Error != "" {
		t.Fatalf("unexpected preset error: %q", custom.Error)
	}
	if len(custom.Params) != 0 {
		t.Fatalf("linked fields must not duplicate in params: %#v", custom.Params)
	}
	if custom.ResolvedParams["width"] != 64.0 || custom.ResolvedParams["slots"] != 4.0 {
		t.Fatalf("unexpected resolved params: %#v", custom.ResolvedParams)
	}
	lidMap := custom.ResolvedParams["lid"].(map[string]any)
	if lidMap["width"] != 64.0 || lidMap["clearance"] != 0.1 {
		t.Fatalf("expected bind= lid.width=64 and linked clearance=0.1, got %#v", lidMap)
	}

	// Reject saving a preset with a non-integer variable linked to an int field (422).
	rec = serve(srv, http.MethodPost, modelPath("lib/tray", "/presets"), map[string]any{
		"label":  "Bad Int Link",
		"scope":  "user",
		"params": map[string]any{"width": 40.0, "slots": 2, "lid": map[string]any{"width": 40.0, "clearance": 0.2}},
		"links":  map[string]string{"slots": "magnet_clearance"},
	})
	if rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("expected 422 for non-integer variable on int field, got %d: %s", rec.Code, rec.Body.String())
	}

	// 4. GET /api/variables reports used_by with resolved model name and preset label.
	decode(t, mustServe(t, srv, http.MethodGet, "/api/variables", nil), &varsResp)
	var slotEntry *VariableEntry
	for i := range varsResp.Variables {
		if varsResp.Variables[i].Name == "slot_count" {
			slotEntry = &varsResp.Variables[i]
		}
	}
	if slotEntry == nil || len(slotEntry.UsedBy) != 1 {
		t.Fatalf("expected 1 usage for slot_count, got %+v", slotEntry)
	}
	u := slotEntry.UsedBy[0]
	if u.ModelID != "lib/tray" || u.ModelName != "Tray" || u.PresetKey != "custom_linked" || u.PresetLabel != "Custom Linked" || u.FieldPath != "slots" || u.Scope != "user" {
		t.Fatalf("unexpected usage: %+v", u)
	}

	// 5. PUT /api/variables/{name} rejects non-integer value for variable linked to int field (422).
	rec = serve(srv, http.MethodPut, "/api/variables/slot_count", `{"value":3.5}`)
	if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), "variable_int_conflict") {
		t.Fatalf("expected 422 variable_int_conflict, got %d: %s", rec.Code, rec.Body.String())
	}
	// Whole number update succeeds and presets resolve to new value.
	mustServe(t, srv, http.MethodPut, "/api/variables/slot_count", `{"value":6,"description":"Six slots"}`)
	waitForEvent(t, events, "variables-changed")

	decode(t, mustServe(t, srv, http.MethodGet, modelPath("lib/tray", "/presets"), nil), &saveResp)
	for i := range saveResp.Presets {
		if saveResp.Presets[i].Key == "custom_linked" {
			if saveResp.Presets[i].ResolvedParams["slots"] != 6.0 {
				t.Fatalf("expected updated slot_count=6, got %#v", saveResp.Presets[i].ResolvedParams)
			}
		}
	}

	// 6. PATCH /api/variables/{name} renames variable and updates links across preset files.
	decode(t, mustServe(t, srv, http.MethodPatch, "/api/variables/magnet_clearance", `{"new_name":"mag_gap"}`), &varsResp)
	waitForEvent(t, events, "variables-changed")
	waitForEvent(t, events, "presets-changed")

	decode(t, mustServe(t, srv, http.MethodGet, modelPath("lib/tray", "/presets"), nil), &saveResp)
	for i := range saveResp.Presets {
		if saveResp.Presets[i].Key == "custom_linked" {
			if saveResp.Presets[i].Links["lid.clearance"] != "mag_gap" {
				t.Fatalf("expected renamed link mag_gap, got %#v", saveResp.Presets[i].Links)
			}
		}
	}

	// 7. MoveToLibrary bakes values into library preset and retains user links layer.
	var afterMove struct {
		OK      bool             `json:"ok"`
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPost, modelPath("lib/tray", "/presets/custom_linked/move-to-library"), nil), &afterMove)
	for i := range afterMove.Presets {
		if afterMove.Presets[i].Key == "custom_linked" {
			p := afterMove.Presets[i]
			if p.Source != "library" || len(p.Links) != 0 || p.UserLayer == nil || p.UserLayer.Links["lid.clearance"] != "mag_gap" {
				t.Fatalf("unexpected preset after MoveToLibrary: %+v", p)
			}
			if p.Params["width"] != 64.0 || p.Params["slots"] != 6.0 {
				t.Fatalf("expected baked params in library preset, got %#v", p.Params)
			}
		}
	}

	// 8. DELETE /api/variables/{name} bakes current value into preset params and removes link.
	mustServe(t, srv, http.MethodPut, "/api/variables/mag_gap", `{"value":0.25,"unit":"mm"}`)
	waitForEvent(t, events, "variables-changed")

	decode(t, mustServe(t, srv, http.MethodDelete, "/api/variables/mag_gap", nil), &varsResp)
	waitForEvent(t, events, "variables-changed")
	waitForEvent(t, events, "presets-changed")

	var afterDelete struct {
		OK      bool             `json:"ok"`
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodGet, modelPath("lib/tray", "/presets"), nil), &afterDelete)
	for i := range afterDelete.Presets {
		if afterDelete.Presets[i].Key == "custom_linked" {
			p := afterDelete.Presets[i]
			if p.Error != "" {
				t.Fatalf("preset should have no error after delete-bake: %q", p.Error)
			}
			if p.UserLayer == nil {
				t.Fatalf("expected user layer with baked clearance and remaining links")
			}
			if _, stillLinked := p.UserLayer.Links["lid.clearance"]; stillLinked {
				t.Fatalf("deleted variable link should have been removed: %#v", p.UserLayer.Links)
			}
			lidResolved := p.ResolvedParams["lid"].(map[string]any)
			if lidResolved["clearance"] != 0.25 {
				t.Fatalf("expected baked clearance 0.25 after delete, got %#v", lidResolved)
			}
		}
	}

	// 404 cases on missing variable.
	if rec := serve(srv, http.MethodPut, "/api/variables/nope", `{"value":1}`); rec.Code != http.StatusNotFound {
		t.Fatalf("PUT missing status=%d, want 404", rec.Code)
	}
	if rec := serve(srv, http.MethodPatch, "/api/variables/nope", `{"new_name":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("PATCH missing status=%d, want 404", rec.Code)
	}
	if rec := serve(srv, http.MethodDelete, "/api/variables/nope", nil); rec.Code != http.StatusNotFound {
		t.Fatalf("DELETE missing status=%d, want 404", rec.Code)
	}
}

func TestVariablesReportsCorruptFileLoadError(t *testing.T) {
	setIsolatedTestEnv(t)
	varsPath, err := config.VariablesFilePath()
	if err != nil {
		t.Fatal(err)
	}
	mkdir(t, filepath.Dir(varsPath))
	if err := os.WriteFile(varsPath, []byte(`{"global": {"bad": {"value": "oops"}}}`), 0o644); err != nil {
		t.Fatal(err)
	}

	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	mgr := worker.NewManager(os.DirFS(filepath.Join("..", "..")))
	srv := New(cfgStore, mgr, nil)
	t.Cleanup(srv.Shutdown)

	var resp variablesResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/variables", nil), &resp)
	if !resp.OK || len(resp.Variables) != 0 {
		t.Fatalf("expected empty variables list on corrupt file, got %+v", resp)
	}
	if resp.LoadError == "" || resp.CorruptBackupPath == "" {
		t.Fatalf("expected load_error and corrupt_backup_path, got %+v", resp)
	}
	if _, err := os.Stat(resp.CorruptBackupPath); err != nil {
		t.Fatalf("expected corrupt backup file to exist: %v", err)
	}
}

func TestVariablesRenameRollbackAndDeleteFailClosedOnCorruptPreset(t *testing.T) {
	libDir := t.TempDir()
	goodDir := filepath.Join(libDir, "box")
	badDir := filepath.Join(libDir, "broken")
	mkdir(t, goodDir)
	mkdir(t, badDir)

	writeTestFile(t, filepath.Join(goodDir, "box.py"), `from dataclasses import dataclass
from slidercad import param

@dataclass
class BoxParams:
    width: float = param(40.0, unit="mm")

def create(params: BoxParams):
    return None
`)
	writeTestFile(t, filepath.Join(goodDir, "presets.json"), `{"base": {"label": "Standard"}}`)

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv, config.Library{ID: "lib", Name: "Lib", Path: libDir})

	mustServe(t, srv, http.MethodPost, "/api/variables", `{"name":"box_w","value":55.0,"unit":"mm"}`)
	mustServe(t, srv, http.MethodPost, modelPath("lib/box", "/presets"), map[string]any{
		"label":  "Linked",
		"scope":  "user",
		"params": map[string]any{"width": 55.0},
		"links":  map[string]string{"width": "box_w"},
	})

	// Drop a corrupt preset file into the writable library.
	writeTestFile(t, filepath.Join(badDir, "presets.json"), "{corrupt")

	// Rename fails with 500 AND rolls back variables.json to keep `box_w`.
	rec := serve(srv, http.MethodPatch, "/api/variables/box_w", `{"new_name":"renamed_w"}`)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "variables_rename_links_error") {
		t.Fatalf("expected 500 variables_rename_links_error, got %d: %s", rec.Code, rec.Body.String())
	}
	var varsResp variablesResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/variables", nil), &varsResp)
	if len(varsResp.Variables) != 1 || varsResp.Variables[0].Name != "box_w" {
		t.Fatalf("expected box_w rolled back after failed rename, got %+v", varsResp.Variables)
	}

	// Delete fails with 500 AND keeps `box_w` intact in variables.json.
	rec = serve(srv, http.MethodDelete, "/api/variables/box_w", nil)
	if rec.Code != http.StatusInternalServerError || !strings.Contains(rec.Body.String(), "variables_bake_error") {
		t.Fatalf("expected 500 variables_bake_error, got %d: %s", rec.Code, rec.Body.String())
	}
	decode(t, mustServe(t, srv, http.MethodGet, "/api/variables", nil), &varsResp)
	if len(varsResp.Variables) != 1 || varsResp.Variables[0].Name != "box_w" {
		t.Fatalf("expected box_w preserved after failed delete, got %+v", varsResp.Variables)
	}
}

func TestVariablesUnreadableFileReturnsErrorWithoutPanic(t *testing.T) {
	setIsolatedTestEnv(t)
	varsPath, err := config.VariablesFilePath()
	if err != nil {
		t.Fatal(err)
	}
	// Make variables.json a directory so os.ReadFile fails during server.New.
	mkdir(t, varsPath)

	cfgStore, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	mgr := worker.NewManager(os.DirFS(filepath.Join("..", "..")))
	srv := New(cfgStore, mgr, nil)
	t.Cleanup(srv.Shutdown)

	var resp variablesResponse
	decode(t, mustServe(t, srv, http.MethodGet, "/api/variables", nil), &resp)
	if !resp.OK || len(resp.Variables) != 0 || resp.LoadError == "" {
		t.Fatalf("expected 200 with load_error and empty variables, got %+v", resp)
	}

	for _, tc := range []struct {
		method string
		path   string
		body   any
	}{
		{http.MethodPost, "/api/variables", `{"name":"gap","value":0.2}`},
		{http.MethodPut, "/api/variables/gap", `{"value":0.3}`},
		{http.MethodPatch, "/api/variables/gap", `{"new_name":"gap2"}`},
		{http.MethodDelete, "/api/variables/gap", nil},
	} {
		rec := serve(srv, tc.method, tc.path, tc.body)
		if rec.Code != http.StatusInternalServerError {
			t.Fatalf("%s %s: status=%d, want 500; body=%s", tc.method, tc.path, rec.Code, rec.Body.String())
		}
	}
}
