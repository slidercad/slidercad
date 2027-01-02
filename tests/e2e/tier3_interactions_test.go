//go:build e2e

package e2e_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// T3-01: Concurrent Preset Mutations + SSE (F9 + F10 + F14)
func TestT3_01_ConcurrentPresetMutationsAndSSE(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"box/box.py": boxModel})
	srv := startMockServer(t, libDir)
	sse := srv.connectSSE(t)

	route := srv.modelPath("mylib/box", "/presets")
	var wg sync.WaitGroup
	for i := range 10 {
		wg.Go(func() {
			resp, raw, err := srv.do(request{method: http.MethodPost, path: route, json: map[string]any{
				"label":  fmt.Sprintf("p%d", i),
				"scope":  "library",
				"params": map[string]any{"width": float64(20 + i)},
			}})
			if err != nil {
				t.Errorf("save p%d: %v", i, err)
			} else if resp.StatusCode != http.StatusOK {
				t.Errorf("save p%d = %d: %s", i, resp.StatusCode, raw)
			}
		})
	}
	wg.Wait()
	saved := jsonMap(t, readJSONFile(t, filepath.Join(libDir, "box", "presets.json"))["presets"], "disk.presets")
	for i := range 10 {
		if _, ok := saved[fmt.Sprintf("p%d", i)]; !ok {
			t.Fatalf("lost preset update for p%d in %v", i, saved)
		}
	}

	// Verify SSE receives presets-changed with strictly increasing integer IDs
	first := sse.waitFor(t, 5*time.Second, "presets-changed")
	firstID, err := strconv.Atoi(first.ID)
	if err != nil {
		t.Fatalf("presets-changed SSE missing integer id: %+v", first)
	}
	srv.mustPost(t, route, map[string]any{
		"label":  "p_seq_check",
		"scope":  "library",
		"params": map[string]any{"width": 99.0},
	})
	next := sse.waitFor(t, 5*time.Second, "presets-changed")
	if nextID, err := strconv.Atoi(next.ID); err != nil || nextID <= firstID {
		t.Fatalf("expected strictly increasing SSE id > %d, got %q", firstID, next.ID)
	}
}

// T3-02: Config Reload + Worker Reconfigure + Auth (F1 + F8 + F12 + F14)
func TestT3_02_ConfigReloadWorkerReconfigureAndRecovery(t *testing.T) {
	t.Parallel()
	libA := setupTempModelLib(t, map[string]string{"box.py": boxModel})
	libB := setupTempModelLib(t, map[string]string{"box.py": boxModel})
	srv := startServer(t, serverOpts{useMockCAD: true})
	sse := srv.connectSSE(t)

	srv.configure(t, oneLibrary("lib-a", libA), "")
	if models := srv.modelsByID(t); models["lib-a/box"] == nil {
		t.Fatalf("expected lib-a/box, got %v", models)
	}

	// Switch libraries to lib-b
	srv.configure(t, oneLibrary("lib-b", libB), "")
	if models := srv.modelsByID(t); models["lib-b/box"] == nil || len(models) != 1 {
		t.Fatalf("expected only lib-b/box after library switch, got %v", models)
	}

	// Switch python_path to invalid -> worker-error SSE emitted, with a message to show
	srv.configure(t, oneLibrary("lib-b", libB), "/nonexistent/bad-python")
	failed := sse.waitFor(t, 5*time.Second, "worker-error")
	var payload map[string]any
	if err := json.Unmarshal([]byte(failed.Data), &payload); err != nil || strings.TrimSpace(jsonStr(payload, "error")) == "" {
		t.Fatalf("worker-error SSE has no readable error (%v): %s", err, failed.Data)
	}

	// Restore valid python_path -> auto-recovers and renders lib-b/box
	srv.configure(t, oneLibrary("lib-b", libB), "")
	srv.mustRender(t, "lib-b/box", nil)
}

// T3-03: Scaffold -> Discover -> Render -> Export -> Preset Verify (F5 + F6 + F7 + F9 + F14)
func TestT3_03_ScaffoldDiscoverRenderExportPresetVerify(t *testing.T) {
	t.Parallel()
	srv := startServer(t, serverOpts{useMockCAD: true})
	libDir := mkdir(t, "fresh_lib")
	srv.configure(t, oneLibrary("fresh", libDir), "")

	code, resp := srv.postJSON(t, "/api/models/scaffold", map[string]any{
		"mode":       "new",
		"library_id": "fresh",
		"name":       "my_part",
	})
	if code != http.StatusOK {
		t.Fatalf("scaffold new model failed (%d): %v", code, resp)
	}
	// The new model uses the slidercad package, not a copy of its helpers in the library.
	if source := string(readFile(t, filepath.Join(libDir, "my_part", "my_part.py"))); !strings.Contains(source, "from slidercad import") {
		t.Fatalf("scaffolded model should import from slidercad:\n%s", source)
	}
	if _, err := os.Stat(filepath.Join(libDir, "utils", "params.py")); !os.IsNotExist(err) {
		t.Fatalf("scaffolded library should not vendor utils/params.py (err=%v)", err)
	}

	if models := srv.modelsByID(t); len(models) != 1 || models["fresh/my_part"]["parametric"] != true {
		t.Fatalf("expected only fresh/my_part, parametric, got %v", models)
	}
	detail := srv.mustGet(t, srv.modelPath("fresh/my_part", ""))
	renderParts(t, srv.mustRender(t, "fresh/my_part", nil))

	_, exported := srv.mustExport(t, "fresh/my_part", map[string]any{"format": "stl", "quality": "fine"})
	requireValidExport(t, "stl", exported)

	srv.mustPost(t, srv.modelPath("fresh/my_part", "/presets"), map[string]any{
		"label":        "Verified Fine",
		"scope":        "library",
		"params":       jsonMap(t, detail["defaults"], "defaults"),
		"verification": map[string]any{"status": "verified", "note": "E2E verified"},
	})
}

// T3-04: update-defaults -> Watcher -> Cache Invalidation -> Render (F2 + F4 + F5 + F10)
func TestT3_04_UpdateDefaultsWatcherCacheInvalidationRender(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"stdlib_dataclass.py": fixture})
	srv := startMockServer(t, libDir)
	sse := srv.connectSSE(t)

	if first := srv.mustRender(t, "mylib/stdlib_dataclass", nil); first["cached"] == true {
		t.Fatalf("first render expected cached=false")
	}
	if second := srv.mustRender(t, "mylib/stdlib_dataclass", nil); second["cached"] != true {
		t.Fatalf("second render expected cached=true")
	}

	srv.mustPost(t, srv.modelPath("mylib/stdlib_dataclass", "/update-defaults"), map[string]any{
		"params":          map[string]any{"width": 25.0},
		"dry_run":         false,
		"expected_sha256": sha256HexFile(t, filepath.Join(libDir, "stdlib_dataclass.py")),
	})
	sse.waitFor(t, 5*time.Second, "file-changed")

	detail := srv.mustGet(t, srv.modelPath("mylib/stdlib_dataclass", ""))
	if got := jsonMap(t, detail["defaults"], "defaults")["width"]; got != 25.0 {
		t.Fatalf("detail defaults.width = %v, want 25.0", got)
	}
	updated := srv.mustRender(t, "mylib/stdlib_dataclass", nil)
	if updated["cached"] == true {
		t.Fatalf("render after update-defaults should invalidate cache (cached=false), got true")
	}
	if box := jsonMap(t, updated["bbox"], "bbox"); box["dx"] != 25.0 {
		t.Fatalf("expected updated bbox dx=25.0 after update-defaults, got %v", box)
	}
}

// T3-05: Infinite-Loop Build Cancel -> Respawn -> Subsequent Render & SSE Health
func TestT3_05_InfiniteLoopCancelRespawnAndSSEHealth(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"infinite_loop.py":    fixture,
		"stdlib_dataclass.py": fixture,
	})
	srv := startMockServer(t, libDir)
	sse := srv.connectSSE(t)

	requireReturned := srv.startEndlessRender(t)
	const printed = "about to loop\n"
	outputPath := "/api/render/" + endlessBuildID + "/output"
	for deadline := time.Now().Add(20 * time.Second); srv.mustGet(t, outputPath)["output"] != printed; {
		if time.Now().After(deadline) {
			t.Fatalf("no output of a build that hangs: %v", srv.mustGet(t, outputPath))
		}
		time.Sleep(50 * time.Millisecond)
	}
	code, resp := srv.postJSON(t, "/api/render/cancel", map[string]any{"build_id": endlessBuildID})
	if code != http.StatusOK || resp["output"] != printed {
		t.Fatalf("POST /api/render/cancel = %d: %v", code, resp)
	}
	requireReturned()
	srv.mustRender(t, "mylib/stdlib_dataclass", nil)

	// SSE stayed connected, and the next edit reloads the worker as usual
	appendToFile(t, filepath.Join(libDir, "stdlib_dataclass.py"), "\n# after-cancel\n")
	sse.waitFor(t, 5*time.Second, "file-changed")
	srv.mustRender(t, "mylib/stdlib_dataclass", nil)
}

// T3-06: UTF-8 BOM + PEP 604 + Optional[bool] "" + Presets Round-Trip
func TestT3_06_UTF8BOMTypingEmptyBoolAndPresetsRoundTrip(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{"typing_bom.py": fixture})
	srv := startMockServer(t, libDir)

	route := srv.modelPath("mylib/typing_bom", "/presets")
	srv.mustPost(t, route, map[string]any{
		"label":  "BOM Combo",
		"scope":  "library",
		"params": map[string]any{"opt_float": 12.5, "opt_bool": nil, "tags": []string{"m3"}},
	})
	srv.mustGet(t, route)
	readJSONFile(t, filepath.Join(libDir, "typing_bom.presets.json"))

	// Render with opt_bool="" and opt_float=12.5 -> verify opt_bool coerced to None (not False!)
	render := srv.mustRender(t, "mylib/typing_bom", map[string]any{"opt_float": 12.5, "opt_bool": "", "tags": []string{"m3"}})
	name := jsonStr(jsonMap(t, renderParts(t, render)[0], "part"), "name")
	if !strings.Contains(name, "flag_none") || !strings.Contains(name, "tags_1") {
		t.Fatalf("expected part label reflecting opt_bool=None and 1 tag, got %q", name)
	}
}

// T3-07: A user's update to a library preset is a layer on it: a later fix to the library's
// preset still reaches the values the user did not change, and Revert gives the library's back.
func TestT3_07_UserLayerFollowsLibraryPresetFixes(t *testing.T) {
	t.Parallel()
	libDir := setupTempModelLib(t, map[string]string{
		"box/box.py": `from dataclasses import dataclass

@dataclass
class BoxParams:
    width: float = 10.0
    height: float = 5.0

def create(params: BoxParams):
    return None
`,
		"box/presets.json": `{"presets":{"tall":{"label":"Tall","params":{"width":12.0,"height":20.0}}}}`,
	})
	srv := startMockServer(t, libDir)
	// requireTall sends a request that answers with the presets, and checks what "tall" now builds.
	requireTall := func(when string, r request, width, height float64) {
		t.Helper()
		code, resp := srv.callJSON(t, r)
		if code != http.StatusOK {
			t.Fatalf("%s: %s %s = %d: %v", when, r.method, r.path, code, resp)
		}
		for _, item := range jsonSlice(t, resp["presets"], "presets") {
			preset := jsonMap(t, item, "preset")
			if jsonStr(preset, "key") != "tall" {
				continue
			}
			got := jsonMap(t, preset["resolved_params"], "resolved_params")
			if got["width"] != width || got["height"] != height {
				t.Fatalf("%s: tall resolves to %v, want width %v and height %v", when, got, width, height)
			}
			return
		}
		t.Fatalf("%s: no tall preset in %v", when, resp)
	}

	requireTall("after the user's update", request{
		method: http.MethodPut,
		path:   srv.modelPath("mylib/box", "/presets/tall"),
		json:   map[string]any{"scope": "user", "params": map[string]any{"width": 12.0, "height": 25.0}},
	}, 12, 25)

	// The library fixes the preset's width; the user only changed its height.
	writeFile(t, filepath.Join(libDir, "box", "presets.json"),
		`{"presets":{"tall":{"label":"Tall","params":{"width":14.0,"height":20.0}}}}`)
	requireTall("after the library's fix", request{
		method: http.MethodGet,
		path:   srv.modelPath("mylib/box", "/presets"),
	}, 14, 25)

	requireTall("after Revert", request{
		method: http.MethodDelete,
		path:   srv.modelPath("mylib/box", "/presets/tall/user-layer"),
	}, 14, 20)
}
