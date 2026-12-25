package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/worker"
)

func TestPresetsPinDeleteAndSurgicalUpdateDefaults(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "clip_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field
from typing import Optional

BASE_GAP = 1.0

def param(default, **kwargs):
    return field(default=default, metadata=kwargs)

@dataclass
class CoreParams:
    """Core dimensions — UTF-8 check (°)."""
    thickness: float = param(
        12.0,
        description="Thickness — keep this comment intact",
        unit="mm",
    )
    angle: float = 95.0  # Opening angle in °
    label_text: str = "spools"
    enabled: bool = True
    override: Optional[float] = None
    computed_gap: float = BASE_GAP * 2.0

@dataclass
class ClipDemoParams:
    core: CoreParams = field(default_factory=CoreParams)

def create_clip_demo(params: ClipDemoParams):
    return None
`
	modelFile := filepath.Join(modelDir, "clip_demo.py")
	writeTestFile(t, modelFile, modelSrc)

	dialogs := &stubDialogs{}
	srv := newTestServer(t, dialogs)
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// 1. Save a local preset, pin as preferred, promote to library, then delete
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets"), `{"label":"Thin Clip","description":"6mm","scope":"user","params":{"core":{"thickness":6.0,"angle":95.0}}}`)

	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets/preferred"), `{"key":"thin_clip"}`)

	// GET /api/models/test-lib%2Fclip_demo should return pinned preferred_key
	rec := serve(srv, http.MethodGet, modelPath("test-lib/models/clip_demo"), nil)
	var detailResp struct {
		OK           bool   `json:"ok"`
		PreferredKey string `json:"preferred_key"`
	}
	decode(t, rec, &detailResp)
	if !detailResp.OK || detailResp.PreferredKey != "thin_clip" {
		t.Fatalf("expected preferred_key='thin_clip', got %+v", detailResp)
	}

	// A new preset may not take a name in use: the user's preset is updated instead.
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets"), `{"label":"Thin Clip","scope":"library","params":{"core":{"thickness":6.0}}}`)
	if rec.Code != http.StatusConflict {
		t.Fatalf("POST preset with a taken name status = %d, want 409, body = %s", rec.Code, rec.Body.String())
	}

	// Save a library preset and pin it
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets"), `{"label":"Shared Clip","description":"6mm shared","scope":"library","params":{"core":{"thickness":6.0,"angle":95.0}}}`)
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/presets/preferred"), `{"key":"shared_clip"}`)

	// Rename pinned library preset and verify preferred pin follows the new key
	var renameResp struct {
		OK           bool   `json:"ok"`
		Key          string `json:"key"`
		PreferredKey string `json:"preferred_key"`
	}
	decode(t, mustServe(t, srv, http.MethodPatch, modelPath("test-lib/models/clip_demo", "/presets/shared_clip"), `{"scope":"library","label":"Slim Clip","description":"6mm renamed"}`), &renameResp)
	if !renameResp.OK || renameResp.Key != "slim_clip" || renameResp.PreferredKey != "slim_clip" {
		t.Fatalf("expected rename to migrate preferred pin to 'slim_clip', got %+v", renameResp)
	}

	// Delete library preset clears pinned preferred_key
	var delResp struct {
		OK           bool   `json:"ok"`
		PreferredKey string `json:"preferred_key"`
	}
	decode(t, mustServe(t, srv, http.MethodDelete, modelPath("test-lib/models/clip_demo", "/presets/slim_clip?scope=library"), nil), &delResp)
	if !delResp.OK || delResp.PreferredKey != "" {
		t.Fatalf("expected cleared preferred_key after delete, got %+v", delResp)
	}

	// 2. Fail-closed test: attempting to update only computed_gap (non-literal expression) must report unsupported and not write file
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":false,"params":{"core":{"computed_gap":5.0}}}`)
	var badResp worker.UpdateDefaultsResponse
	decode(t, rec, &badResp)
	if badResp.OK || len(badResp.Unsupported) != 1 || badResp.Unsupported[0].Path != "core.computed_gap" || badResp.Unsupported[0].ReasonCode != "non_literal_expression" || badResp.Unsupported[0].OwnerClass != "CoreParams" {
		t.Fatalf("expected fail-closed unsupported on core.computed_gap, got %+v", badResp)
	}
	afterBadBytes, _ := os.ReadFile(modelFile)
	if string(afterBadBytes) != modelSrc {
		t.Fatalf("file must remain untouched after failed update")
	}

	// 2b. Partial apply preview: mixed local literal + non-literal expression reports both
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":true,"params":{"core":{"thickness":8.0,"computed_gap":5.0}}}`)
	var mixedPreview worker.UpdateDefaultsResponse
	decode(t, rec, &mixedPreview)
	if !mixedPreview.OK || len(mixedPreview.Changes) != 1 || len(mixedPreview.Unsupported) != 1 {
		t.Fatalf("expected 1 local change + 1 unsupported in mixed preview, got %+v", mixedPreview)
	}

	// 3. Dry-run preview on safe literal changes
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":true,"params":{"core":{"thickness":10.5,"angle":110.0,"label_text":"prusa","enabled":false,"override":4.2}}}`)
	var previewResp worker.UpdateDefaultsResponse
	decode(t, rec, &previewResp)
	if !previewResp.OK || len(previewResp.Changes) != 5 || len(previewResp.Unsupported) != 0 || previewResp.SHA256 == "" {
		t.Fatalf("unexpected preview response: %+v", previewResp)
	}

	// 4. Missing expected_sha256 on non-dry-run must be rejected with 400
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":false,"params":{"core":{"thickness":10.5}}}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 when expected_sha256 is missing on dry_run=false, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 5. Stale SHA-256 must abort without modifying file
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), `{"dry_run":false,"expected_sha256":"deadbeef","params":{"core":{"thickness":10.5}}}`)
	var staleResp worker.UpdateDefaultsResponse
	decode(t, rec, &staleResp)
	if staleResp.OK {
		t.Fatalf("expected stale sha256 to fail, got %+v", staleResp)
	}

	// 6. Apply with matching SHA-256 and verify surgical edits + preserved comments + reloaded defaults
	applyPayload := map[string]any{
		"dry_run":           false,
		"expected_sha256":   previewResp.SHA256,
		"component_presets": map[string]string{"core": "base"},
		"params": map[string]any{
			"core": map[string]any{
				"thickness":  10.5,
				"angle":      110.0,
				"label_text": "prusa",
				"enabled":    false,
				"override":   4.2,
			},
		},
	}
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/clip_demo", "/update-defaults"), applyPayload)
	var applyResp worker.UpdateDefaultsResponse
	decode(t, rec, &applyResp)
	if !applyResp.OK || applyResp.Updated != 5 {
		t.Fatalf("expected 5 updated defaults, got %+v", applyResp)
	}

	updatedBytes, err := os.ReadFile(modelFile)
	if err != nil {
		t.Fatalf("read updated model: %v", err)
	}
	updatedStr := string(updatedBytes)
	for _, mustContain := range []string{
		`description="Thickness — keep this comment intact"`,
		`# Opening angle in °`,
		`10.5,`,
		`angle: float = 110.0  # Opening angle in °`,
		`label_text: str = "prusa"`,
		`enabled: bool = False`,
		`override: Optional[float] = 4.2`,
		`computed_gap: float = BASE_GAP * 2.0`,
	} {
		if !bytes.Contains(updatedBytes, []byte(mustContain)) {
			t.Fatalf("updated file missing expected snippet %q\n--- file ---\n%s", mustContain, updatedStr)
		}
	}

	// Subsequent GET /api/models/test-lib%2Fclip_demo must reflect new canonical defaults immediately
	rec = serve(srv, http.MethodGet, modelPath("test-lib/models/clip_demo"), nil)
	var refreshed struct {
		OK       bool           `json:"ok"`
		Defaults map[string]any `json:"defaults"`
	}
	decode(t, rec, &refreshed)
	if !refreshed.OK {
		t.Fatalf("failed to fetch refreshed schema: %s", rec.Body.String())
	}
	coreDefaults := refreshed.Defaults["core"].(map[string]any)
	if coreDefaults["thickness"] != 10.5 || coreDefaults["angle"] != 110.0 || coreDefaults["label_text"] != "prusa" || coreDefaults["enabled"] != false || coreDefaults["override"] != 4.2 {
		t.Fatalf("refreshed defaults did not match updated values: %#v", coreDefaults)
	}
}

func TestPresetVerificationHandlers(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "ver_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field

@dataclass
class CoreParams:
    width: float = 40.0

@dataclass
class VerDemoParams:
    core: CoreParams = field(default_factory=CoreParams)

def create_ver_demo(params: VerDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "ver_demo.py"), modelSrc)
	writeTestFile(t, filepath.Join(modelDir, "presets.json"), `{"base":{"label":"Standard Block","description":"40mm block"}}`)

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	type presetWire struct {
		Key          string `json:"key"`
		Label        string `json:"label"`
		Description  string `json:"description"`
		Source       string `json:"source"`
		Verification *struct {
			Status string `json:"status"`
			Note   string `json:"note"`
		} `json:"verification"`
	}

	// 1. Mark canonical base preset verified via PUT .../presets/base/verification
	var verResp struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/base/verification"), `{"scope":"base","status":"verified","note":"Printed in PETG, exact fit"}`), &verResp)
	if !verResp.OK || len(verResp.Presets) != 1 {
		t.Fatalf("unexpected base verification response: %+v", verResp)
	}
	if verResp.Presets[0].Verification == nil || verResp.Presets[0].Verification.Status != "verified" || verResp.Presets[0].Verification.Note != "Printed in PETG, exact fit" {
		t.Fatalf("expected verified base preset, got %+v", verResp.Presets[0])
	}

	// 2. Reject invalid verification status with 400
	rec := serve(srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/base/verification"), `{"scope":"base","status":"bogus","note":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for invalid status, got %d (%s)", rec.Code, rec.Body.String())
	}

	// 3. Save a library preset, then verify it
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/ver_demo", "/presets"), `{"label":"Wide Block","description":"60mm","scope":"library","params":{"core":{"width":60.0}}}`)
	var saveResp struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/wide_block/verification"), `{"scope":"library","status":"usable","note":"Slightly tight on first layer"}`), &saveResp)
	if !saveResp.OK || len(saveResp.Presets) != 2 {
		t.Fatalf("unexpected save preset response: %+v", saveResp)
	}
	if saveResp.Presets[1].Verification == nil || saveResp.Presets[1].Verification.Status != "usable" {
		t.Fatalf("expected usable status on saved library preset, got %+v", saveResp.Presets[1])
	}

	// 4. Update saved library preset verification to unusable
	mustServe(t, srv, http.MethodPut, modelPath("test-lib/models/ver_demo", "/presets/wide_block/verification"), `{"scope":"library","status":"unusable","note":"Interferes with bracket"}`)

	// 5. Updating Base metadata via PATCH .../presets/base must preserve canonical "base" verification
	mustServe(t, srv, http.MethodPatch, modelPath("test-lib/models/ver_demo", "/presets/base"), `{"scope":"base","label":"Refined Block","description":"40mm updated note","tags":["Block"]}`)

	rec = serve(srv, http.MethodGet, modelPath("test-lib/models/ver_demo", "/presets"), nil)
	var afterMeta struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, rec, &afterMeta)
	if !afterMeta.OK {
		t.Fatalf("GET presets after metadata update failed: %s", rec.Body.String())
	}
	if afterMeta.Presets[0].Label != "Refined Block" || afterMeta.Presets[0].Description != "40mm updated note" {
		t.Fatalf("expected updated Base label/description, got %+v", afterMeta.Presets[0])
	}
	if afterMeta.Presets[0].Verification == nil || afterMeta.Presets[0].Verification.Status != "verified" || afterMeta.Presets[0].Verification.Note != "Printed in PETG, exact fit" {
		t.Fatalf("expected metadata-only update to preserve verified status, got %+v", afterMeta.Presets[0].Verification)
	}

	// 6. Applying parameter update-defaults must downgrade canonical "base" status to unverified while preserving note
	rec = serve(srv, http.MethodPost, modelPath("test-lib/models/ver_demo", "/update-defaults"), `{"dry_run":true,"params":{"core":{"width":45.0}}}`)
	var previewResp worker.UpdateDefaultsResponse
	decode(t, rec, &previewResp)
	if !previewResp.OK {
		t.Fatalf("preview update-defaults failed: %s", rec.Body.String())
	}

	applyBody := map[string]any{
		"dry_run":         false,
		"expected_sha256": previewResp.SHA256,
		"params":          map[string]any{"core": map[string]any{"width": 45.0}},
	}
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/ver_demo", "/update-defaults"), applyBody)

	rec = serve(srv, http.MethodGet, modelPath("test-lib/models/ver_demo", "/presets"), nil)
	var afterUpdate struct {
		OK      bool         `json:"ok"`
		Presets []presetWire `json:"presets"`
	}
	decode(t, rec, &afterUpdate)
	if !afterUpdate.OK {
		t.Fatalf("GET presets failed: %s", rec.Body.String())
	}
	if afterUpdate.Presets[0].Verification == nil || afterUpdate.Presets[0].Verification.Status != "unverified" || afterUpdate.Presets[0].Verification.Note != "Printed in PETG, exact fit" {
		t.Fatalf("expected base verification downgraded to unverified with preserved note, got %+v", afterUpdate.Presets[0].Verification)
	}
	if afterUpdate.Presets[1].Verification == nil || afterUpdate.Presets[1].Verification.Status != "unusable" {
		t.Fatalf("expected library preset verification intact, got %+v", afterUpdate.Presets[1].Verification)
	}
}

func TestUpdatePresetKeepsItsKeyAndLayersTheUsersChanges(t *testing.T) {
	projectDir := t.TempDir()
	modelDir := filepath.Join(projectDir, "models", "lid_demo")
	mkdir(t, modelDir)

	modelSrc := `from dataclasses import dataclass, field

@dataclass
class CoreParams:
    diameter: float = 150.0

@dataclass
class LidDemoParams:
    core: CoreParams = field(default_factory=CoreParams)

def create_lid_demo(params: LidDemoParams):
    return None
`
	writeTestFile(t, filepath.Join(modelDir, "lid_demo.py"), modelSrc)

	seedPresets := `{
  "presets": {
    "anchor_round_6_cup": {
      "label": "Anchor Hocking Round 6-Cup (1.5 qt)",
      "description": "Initial bowl",
      "params": {
        "core": {
          "diameter": 187.3
        }
      }
    }
  }
}
`
	writeTestFile(t, filepath.Join(modelDir, "presets.json"), seedPresets)

	srv := newTestServer(t, &stubDialogs{})
	serveLibraries(t, srv, config.Library{ID: "test-lib", Name: "Test Lib", Path: projectDir})

	// Pin the hand-keyed preset as preferred
	mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/lid_demo", "/presets/preferred"), `{"key":"anchor_round_6_cup"}`)

	type presetResp struct {
		OK          bool   `json:"ok"`
		SelectedKey string `json:"selected_key"`
		Presets     []struct {
			Key            string         `json:"key"`
			Description    string         `json:"description"`
			Source         string         `json:"source"`
			Params         map[string]any `json:"params"`
			UserLayer      map[string]any `json:"user_layer"`
			ResolvedParams map[string]any `json:"resolved_params"`
		} `json:"presets"`
	}
	send := func(method, path, body string, want int) presetResp {
		t.Helper()
		rec := serve(srv, method, modelPath("test-lib/models/lid_demo", path), body)
		if rec.Code != want {
			t.Fatalf("%s %s status = %d, want %d, body = %s", method, path, rec.Code, want, rec.Body.String())
		}
		var resp presetResp
		_ = json.Unmarshal(rec.Body.Bytes(), &resp)
		return resp
	}
	diameter := func(values map[string]any) any {
		core, _ := values["core"].(map[string]any)
		return core["diameter"]
	}

	// Updating the library preset keeps its key and description.
	resp := send(http.MethodPut, "/presets/anchor_round_6_cup", `{"scope":"library","params":{"core":{"diameter":186.2}}}`, http.StatusOK)
	if resp.SelectedKey != "anchor_round_6_cup" || len(resp.Presets) != 2 || resp.Presets[1].Description != "Initial bowl" ||
		diameter(resp.Presets[1].Params) != 186.2 {
		t.Fatalf("unexpected library update response: %+v", resp)
	}

	// The user's update is a layer on it, which the preset engine lays over the library's values.
	resp = send(http.MethodPut, "/presets/anchor_round_6_cup", `{"scope":"user","params":{"core":{"diameter":185.0}}}`, http.StatusOK)
	layered := resp.Presets[1]
	if layered.Source != "library" || diameter(layered.Params) != 186.2 || layered.UserLayer == nil ||
		diameter(layered.ResolvedParams) != 185.0 {
		t.Fatalf("expected the library preset with the user's layer, got %+v", layered)
	}

	// Reverting gives the library's values back; a second revert has nothing to drop.
	resp = send(http.MethodDelete, "/presets/anchor_round_6_cup/user-layer", "", http.StatusOK)
	if resp.Presets[1].UserLayer != nil || diameter(resp.Presets[1].ResolvedParams) != 186.2 {
		t.Fatalf("expected the library preset without a layer, got %+v", resp.Presets[1])
	}
	send(http.MethodDelete, "/presets/anchor_round_6_cup/user-layer", "", http.StatusNotFound)
	send(http.MethodPut, "/presets/missing", `{"scope":"user","params":{}}`, http.StatusNotFound)

	// Creating with the library preset's name is refused.
	send(http.MethodPost, "/presets", `{"label":"Anchor Hocking Round 6-Cup (1.5 qt)","scope":"user","params":{}}`, http.StatusConflict)

	// Saving with a distinct name creates a new preset
	var saveResp presetResp
	decode(t, mustServe(t, srv, http.MethodPost, modelPath("test-lib/models/lid_demo", "/presets"), `{"label":"Anchor Hocking Round 6-Cup (Loose)","description":"Loose variant","scope":"library","params":{"core":{"diameter":188.0}}}`), &saveResp)
	if !saveResp.OK || saveResp.SelectedKey != "anchor_hocking_round_6_cup_loose" || len(saveResp.Presets) != 3 {
		t.Fatalf("expected 3 presets with new key, got %+v", saveResp)
	}

	// A preset of the user's own moves into the library under its key; the move happens once.
	send(http.MethodPost, "/presets", `{"label":"Wide Bowl","scope":"user","params":{"core":{"diameter":200.0}}}`, http.StatusOK)
	resp = send(http.MethodPost, "/presets/wide_bowl/move-to-library", "", http.StatusOK)
	moved := resp.Presets[len(resp.Presets)-1]
	if resp.SelectedKey != "wide_bowl" || moved.Key != "wide_bowl" || moved.Source != "library" || diameter(moved.ResolvedParams) != 200.0 {
		t.Fatalf("expected wide_bowl as a library preset, got %+v", resp)
	}
	send(http.MethodPost, "/presets/wide_bowl/move-to-library", "", http.StatusNotFound)
}

func TestSpecRejectsBaseUpdateAndRevert(t *testing.T) {
	pyExe := findTestPython(t)
	libDir := filepath.Join(t.TempDir(), "lib")
	specDir := filepath.Join(libDir, "magnet")
	mkdir(t, specDir)
	specSrc := `from __future__ import annotations
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class MagnetParams:
    diameter: float = param(unit="mm")
`
	writeTestFile(t, filepath.Join(specDir, "magnet.py"), specSrc)
	writeTestFile(t, filepath.Join(specDir, "presets.json"), `{"preferred":"d6","presets":{"d6":{"label":"6mm","params":{"diameter":6.0}}}}`)

	srv := newTestServer(t, &stubDialogs{})
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
		c.OnboardingCompleted = true
	})

	recPut := serve(srv, http.MethodPut, modelPath("lib/magnet", "/presets/base"), `{"scope":"user","params":{"diameter":8.0}}`)
	if recPut.Code != http.StatusBadRequest || !strings.Contains(recPut.Body.String(), "invalid_preset_key") || !strings.Contains(recPut.Body.String(), "Specs have no base preset") {
		t.Fatalf("PUT spec base status=%d body=%s", recPut.Code, recPut.Body.String())
	}

	recRev := serve(srv, http.MethodDelete, modelPath("lib/magnet", "/presets/base/user-layer"), nil)
	if recRev.Code != http.StatusBadRequest || !strings.Contains(recRev.Body.String(), "invalid_preset_key") || !strings.Contains(recRev.Body.String(), "Specs have no base preset") {
		t.Fatalf("DELETE spec base user-layer status=%d body=%s", recRev.Code, recRev.Body.String())
	}
}

func TestSpecPresetGroupsSaveAndCompleteness(t *testing.T) {
	pyExe := findTestPython(t)
	libDir := filepath.Join(t.TempDir(), "lib")
	specDir := filepath.Join(libDir, "screw")
	mkdir(t, specDir)
	specSrc := `from __future__ import annotations
__role__ = "spec"
from dataclasses import dataclass
from slidercad import group, param

@dataclass
class ScrewHead:
    diameter: float = param(unit="mm")
    height: float = param(unit="mm")

@dataclass
class ScrewParams:
    major_diameter: float = param(unit="mm")
    pitch: float | None = param(None, unit="mm")
    socket: ScrewHead | None = group(ScrewHead, enabled=False)
    flat: ScrewHead | None = group(ScrewHead, enabled=False)
`
	writeTestFile(t, filepath.Join(specDir, "screw.py"), specSrc)
	writeTestFile(t, filepath.Join(specDir, "presets.json"), `{"preferred":"m3","presets":{"m3":{"label":"M3","params":{"major_diameter":3.0,"socket":{"diameter":5.5,"height":3.0}}}}}`)

	srv := newTestServer(t, &stubDialogs{})
	changeConfig(t, srv, func(c *config.Config) {
		c.Libraries = []config.Library{{ID: "lib", Name: "Lib", Path: libDir}}
		c.PythonPath = pyExe
		c.OnboardingCompleted = true
	})

	// Creating with an incomplete variant group fails with 422 and names the missing field.
	badCreate := `{"label":"M4","scope":"library","params":{"major_diameter":4.0,"flat":{"diameter":8.4}}}`
	recBad := serve(srv, http.MethodPost, modelPath("lib/screw", "/presets"), badCreate)
	if recBad.Code != http.StatusUnprocessableEntity || !strings.Contains(recBad.Body.String(), "Flat · Height") {
		t.Fatalf("POST incomplete spec preset status=%d body=%s", recBad.Code, recBad.Body.String())
	}

	// Creating with optional fields/groups omitted succeeds (not treated as missing required fields).
	omittedCreate := `{"label":"M4","scope":"library","params":{"major_diameter":4.0,"socket":{"diameter":7.0,"height":4.0}}}`
	mustServe(t, srv, http.MethodPost, modelPath("lib/screw", "/presets"), omittedCreate)

	// Updating with an incomplete variant group fails with 422.
	badUpdate := `{"scope":"library","params":{"major_diameter":4.0,"flat":{"diameter":8.4}}}`
	recBadUp := serve(srv, http.MethodPut, modelPath("lib/screw", "/presets/m4"), badUpdate)
	if recBadUp.Code != http.StatusUnprocessableEntity || !strings.Contains(recBadUp.Body.String(), "Flat · Height") {
		t.Fatalf("PUT incomplete spec preset status=%d body=%s", recBadUp.Code, recBadUp.Body.String())
	}

	// Updating with complete variant group succeeds and persists cleanly.
	goodUpdate := `{"scope":"library","params":{"major_diameter":4.0,"pitch":0.7,"socket":{"diameter":7.0,"height":4.0},"flat":{"diameter":8.4,"height":2.7}}}`
	var updated struct {
		Presets []presets.Preset `json:"presets"`
	}
	decode(t, mustServe(t, srv, http.MethodPut, modelPath("lib/screw", "/presets/m4"), goodUpdate), &updated)
	var m4 *presets.Preset
	for i := range updated.Presets {
		if updated.Presets[i].Key == "m4" {
			m4 = &updated.Presets[i]
		}
	}
	if m4 == nil || m4.ResolvedParams["pitch"] != 0.7 {
		t.Fatalf("expected updated m4 pitch=0.7, got %+v", m4)
	}
	flat, ok := m4.ResolvedParams["flat"].(map[string]any)
	if !ok || flat["diameter"] != 8.4 || flat["height"] != 2.7 {
		t.Fatalf("expected updated m4 flat={8.4, 2.7}, got %#v", m4.ResolvedParams["flat"])
	}
}
