package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/testutil"
)

// askStore sends request to the preset store of a SliderCAD that was never set up.
func askStore(t *testing.T, request any) (int, presetStoreResponse) {
	t.Helper()
	text, isText := request.(string)
	if !isText {
		data, err := json.Marshal(request)
		if err != nil {
			t.Fatal(err)
		}
		text = string(data)
	}
	f := newFixture(t, "", false)
	f.l.stdin = strings.NewReader(text)
	code := f.l.run([]string{presetStoreFlag})
	var resp presetStoreResponse
	if err := json.Unmarshal(f.stdout.Bytes(), &resp); err != nil {
		t.Fatalf("stdout %q: %v", f.stdout, err)
	}
	if resp.OK != (code == 0) || (resp.Error == "") != resp.OK {
		t.Fatalf("exit code %d with %+v", code, resp)
	}
	return code, resp
}

func TestPresetStoreSaves(t *testing.T) {
	home := testutil.IsolateHome(t)
	dir, root := filepath.Join(t.TempDir(), "box"), filepath.Join(t.TempDir(), "presets")
	request := map[string]any{
		"op": "save", "model_id": "lib/box", "model_dir": dir, "user_root": root,
		"key": "desk", "scope": "user", "label": "Desk", "description": nil,
		"values": map[string]any{
			"params": map[string]any{"width": 55, "height": 10}, "baseline": map[string]any{"width": 40, "height": 10},
			"component_presets": map[string]any{"tab": "wide"},
		},
	}
	_, resp := askStore(t, request)
	if !resp.OK || resp.Result.Action != "created" || filepath.Dir(filepath.Dir(resp.Result.Path)) != root ||
		len(resp.Result.Params) != 1 || resp.Result.ComponentPresets["tab"] != "wide" {
		t.Fatalf("response = %+v, result = %+v", resp, resp.Result)
	}
	if data, err := os.ReadFile(resp.Result.Path); err != nil || !strings.Contains(string(data), `"width": 55`) {
		t.Fatalf("user presets = %s (%v)", data, err)
	}
	if found, _ := os.ReadDir(home); len(found) != 0 {
		t.Errorf("the store wrote in the home folder: %v", found)
	}

	request["key"], request["scope"] = "desk2", "library"
	if code, resp := askStore(t, request); code != 1 || !strings.Contains(resp.Error, "already exists") {
		t.Errorf("a name in use: %d, %+v", code, resp)
	}
}

func TestPresetStoreDowngradesBaseVerification(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "box")
	path := filepath.Join(dir, "presets.json")
	request := map[string]any{"op": "downgrade_base_verification", "py_path": filepath.Join(dir, "box.py")}

	writeFile(t, path, `{"base": {"verification": {"status": "verified", "note": "PLA"}}}`)
	for _, want := range []bool{true, false} {
		if _, resp := askStore(t, request); !resp.OK || resp.VerificationReset != want {
			t.Errorf("response = %+v, want a reset: %v", resp, want)
		}
	}

	const corrupt = `{"base": `
	writeFile(t, path, corrupt)
	if code, resp := askStore(t, request); code != 1 || !strings.Contains(resp.Error, "invalid presets JSON") {
		t.Errorf("a corrupt file: %d, %+v", code, resp)
	}
	if data, _ := os.ReadFile(path); string(data) != corrupt {
		t.Errorf("the corrupt file became %q", data)
	}
}

func TestPresetStoreRefusesWhatIsNoRequest(t *testing.T) {
	for request, want := range map[string]string{
		"":                 "cannot read the request",
		`{"op": 1}`:        "cannot read the request",
		`{"op": "delete"}`: `unknown operation "delete"`,
	} {
		if code, resp := askStore(t, request); code != 1 || !strings.Contains(resp.Error, want) {
			t.Errorf("%q: %d, %+v", request, code, resp)
		}
	}
}
