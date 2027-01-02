package server

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
	"github.com/slidercad/slidercad/internal/presets"
	"github.com/slidercad/slidercad/internal/variables"
	"github.com/slidercad/slidercad/internal/worker"
	"github.com/slidercad/slidercad/internal/worker/workertest"
)

// The tray has a numeric literal and a linked component. The stub supplies
// inherited paths absent from the tray's files, and checks both IPC maps.
const variableWorker = `
from pathlib import Path
from urllib.parse import unquote
import hashlib

root = Path(os.environ["STUB_LIBRARY"])
other = Path(os.environ["STUB_OTHER"])
def model(name):
    lib, leaf = name.split("/")
    folder = (root if lib == "lib" else other) / leaf
    return dict(id=name, name=leaf.title(), dir=str(folder), path=str(folder / (leaf + ".py")))

def models():
    return [model("lib/" + f.stem) for f in sorted(root.glob("*/*.py"))] + [
        model("other/" + f.stem) for f in sorted(other.glob("*/*.py"))
    ]

class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized(): return
        if self.path == "/health": return self.send_json(dict(ok=True))
        if self.path == "/models": return self.send_json(dict(ok=True, models=models()))
        m = model(unquote(self.path.split("/")[2]))
        if m["name"] == "Broken": return self.send_json(dict(ok=False, error="bad schema"))
        if m["name"] == "Lid":
            return self.send_json(dict(ok=True, model=m,
                fields=[dict(name="clearance",path="clearance",type="float")],
                defaults=dict(clearance=0.2)))
        fields = [dict(name=k,path=k,type=t) for k,t in (("width","float"),("slots","int"),("height","float"))]
        if m["name"] == "Tray":
            fields.append(dict(name="lid", path="lid", type="group", component_id="other/lid",
                               children=[dict(name="clearance",path="lid.clearance",type="float")]))
        return self.send_json(dict(ok=True, model=m, fields=fields,
            defaults=dict(width=40, slots=2, height=5, lid=dict(clearance=0.2,width=40))))

    def do_POST(self):
        if not self.authorized(): return
        b = self.read_json()
        if self.path in ("/configure","/reload"): return self.send_json(dict(ok=True, models=models()))
        if self.path.endswith("/update-defaults"):
            if "lid" in b["params"]: assert b["params"]["lid"]["clearance"] == 4
            path = Path(model(unquote(self.path.split("/")[2]))["path"])
            old = path.read_text()
            sha = hashlib.sha256(path.read_bytes()).hexdigest()
            field = "clearance" if "clearance" in b["params"] else "width"
            new = str(b["params"][field])
            change = dict(path=field,line=1,old_literal=old,new_literal=new)
            result = dict(ok=True,file=str(path),sha256=sha,changes=[change] if new != old else [])
            if old=="computed": result.update(unsupported=[dict(path=field,reason="expression")])
            if not b["dry_run"]:
                if b["expected_sha256"]!=sha: return self.send_json(dict(result,ok=False,error="wrong hash"))
                path.write_text(new)
                if old=="fail": return self.send_json(dict(ok=False,error="failed second write"))
                result.update(updated=len(result["changes"]))
            return self.send_json(result)
        lib_id = b["library_id"]
        own, vals = b["library_variables"][lib_id], b["variables"][lib_id]
        component = b["components"].get("other/lid")
        if component: assert component["library_id"]=="other"
        if self.path=="/presets/prepare-save":
            assert b["scope"] in ("user","library") and "base_links" in b
            params, shared = b["params"], b["scope"]=="library"
            if "lid" in params: params["lid"].pop("width",None)
            links, user = {}, {}
            for path,name in (b.get("links") or {}).items():
                if path=="slots" and not float(vals[name]).is_integer():
                    return self.send_json(dict(ok=False,error="integer"),422)
                if name=="other/gap":
                    params["lid"]["clearance"]=b["library_variables"]["other"]["gap"]
                    continue
                if name not in vals: return self.send_json(dict(ok=False,error="missing"),422)
                if b["base_links"].get(path)!=name:
                    (user if shared and name not in own else links)[path]=name
                target,_,leaf = path.rpartition(".")
                (params[target] if target else params)[leaf] = own.get(name,vals[name]) if shared else vals[name]
            return self.send_json(dict(ok=True,params=params,baseline=b["defaults"],
                component_presets=b.get("component_presets") or {},links=links,
                user_links=user,keep=[p for p in b["base_links"] if p not in (b.get("links") or {})]))
        assert self.path=="/presets/resolve"
        params, links, overrides, components = {}, {}, {}, {}
        base = b["presets"][0].get("links",{})
        comp_by_key = {cp["key"]: cp for cp in (component["presets"] if component else [])}
        foreign = component and component["presets"][0].get("links",{}).get("clearance")
        if foreign: components={"other/lid":{"base":{"clearance":"other/gap"}}}
        for p in b["presets"]:
            k=p["key"]
            values={**b["defaults"],**p["params"]}
            live={path:n for path,n in base.items() if path not in p["params"]}
            if k=="embedded": live["lid.clearance"]="gap"
            live.update(p.get("links",{}))
            if foreign: live["lid.clearance"]="other/gap"
            picked_lid = (p.get("component_presets") or {}).get("lid")
            if picked_lid and picked_lid in comp_by_key:
                picked_link = (comp_by_key[picked_lid].get("links") or {}).get("clearance")
                if picked_link: live["lid.clearance"] = "other/" + picked_link
            changed={path:n for path,n in live.items() if (n=="other/gap" and b["variables"]["other"].get("gap")!=b["library_variables"]["other"].get("gap")) or (n in own and own[n]!=vals[n])}
            layer=p.get("user_layer",{})
            values.update(layer.get("params",{}))
            live.update(layer.get("links",{}))
            for path,n in live.items():
                target,_,leaf = path.rpartition(".")
                value=b["variables"]["other"]["gap"] if n=="other/gap" else vals[n]
                (values[target] if target else values)[leaf]=value
            if "lid" in values: values["lid"]["width"]=values["width"]
            params[k],links[k],overrides[k]=values,live,changed
        return self.send_json(dict(ok=True,presets=params,preset_links=links,
            variable_overrides=overrides,component_links=components,
            component_overrides=components if foreign and b["variables"]["other"]!=b["library_variables"]["other"] else {}))
`

func variableServer(t *testing.T) (*Server, string, string) {
	t.Helper()
	setIsolatedTestEnv(t)
	root, other := t.TempDir(), t.TempDir()
	t.Setenv("STUB_LIBRARY", root)
	t.Setenv("STUB_OTHER", other)
	cfg, err := config.NewStore()
	if err != nil {
		t.Fatal(err)
	}
	s := New(cfg, worker.NewManager(workertest.HandlerFS(variableWorker)), nil)
	t.Cleanup(s.Shutdown)
	writeTestFile(t, filepath.Join(root, "tray", "tray.py"), "40")
	serveLibraries(t, s, config.Library{ID: "lib", Name: "Library", Path: root}, config.Library{ID: "other", Name: "Other", ReadOnly: true, Path: other})
	return s, root, other
}

func previewVariable(t *testing.T, s *Server, method, path string, body map[string]any) VariableImpact {
	t.Helper()
	preview := maps.Clone(body)
	preview["dry_run"] = true
	var impact VariableImpact
	decode(t, mustServe(t, s, method, path, preview), &impact)
	if impact.Plan == "" || impact.Problems == nil || impact.Presets == nil || impact.SourceChanges == nil || impact.Unchecked == nil {
		t.Fatalf("invalid impact: %+v", impact)
	}
	return impact
}

func confirmVariable(t *testing.T, s *Server, method, path string, body map[string]any) {
	t.Helper()
	impact := previewVariable(t, s, method, path, body)
	if len(impact.Problems) != 0 {
		t.Fatal(impact.Problems)
	}
	apply := maps.Clone(body)
	apply["expected_plan"] = impact.Plan
	var result variablesResponse
	decode(t, mustServe(t, s, method, path, apply), &result)
	if !result.OK {
		t.Fatal(result)
	}
}

func readPresets(t *testing.T, path string) presets.PresetFile {
	t.Helper()
	var f presets.PresetFile
	if err := json.Unmarshal([]byte(readTestFile(t, path)), &f); err != nil {
		t.Fatal(err)
	}
	return f
}

const gapFile = `{"variables":{"gap":{"value":40,"unit":"mm"}}}`
const linkedPresets = `{
 "base":{"links":{"width":"gap"},"verification":{"status":"verified","note":"printed"}},
 "presets":{
 "embedded":{"verification":{"status":"usable","note":"PETG"}},
 "bare":{"params":{"width":12},"verification":{"status":"verified"}},
 "direct":{"params":{"width":15},"links":{"height":"gap"}}
 }}`

func TestVariablePlanEffectiveLinksStalenessAndApply(t *testing.T) {
	s, root, _ := variableServer(t)
	path := filepath.Join(root, "tray", "presets.json")
	src := filepath.Join(root, "tray", "tray.py")
	writeTestFile(t, path, linkedPresets)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"gap","value":90}`)
	const url = "/api/variables/gap"
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 55}
	impact := previewVariable(t, s, "PUT", url, body)
	if len(impact.Problems) != 0 || len(impact.Presets) != 3 || !impact.Presets[0].ResetsVerification || !impact.Presets[1].ResetsVerification || impact.Presets[2].ResetsVerification || !slices.Equal(impact.Presets[1].FieldPaths, []string{"lid.clearance", "width"}) || len(impact.SourceChanges) != 1 || impact.SourceChanges[0].After != "55" {
		t.Fatalf("preview: %+v", impact)
	}
	wantFileContent(t, src, "40")
	wantFileContent(t, path, linkedPresets)
	serveJSON(t, s, "PUT", url, body, 409)
	writeTestFile(t, src, "34")
	body["expected_plan"] = impact.Plan
	fresh := serveJSON(t, s, "PUT", url, body, 409)
	if fresh["plan"] == impact.Plan {
		t.Fatal("stale plan accepted")
	}
	wantFileContent(t, src, "34")
	body["expected_plan"] = fresh["plan"]
	mustServe(t, s, "PUT", url, body)
	wantFileContent(t, src, "55")
	file := readPresets(t, path)
	embedded, _ := file.Presets.Get("embedded")
	bare, _ := file.Presets.Get("bare")
	if file.Base.Verification.Status != "unverified" || file.Base.Verification.Note != "printed" || embedded.Verification.Status != "unverified" || embedded.Verification.Note != "PETG" || bare.Verification.Status != "verified" {
		t.Fatal(file)
	}
	body["description"] = "new label"
	metadata := previewVariable(t, s, "PUT", url, body)
	if len(metadata.Presets)+len(metadata.SourceChanges) != 0 {
		t.Fatal(metadata)
	}
}

func TestVariablePlanBlocksFailuresAndRestoresSources(t *testing.T) {
	s, root, _ := variableServer(t)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	src := filepath.Join(root, "tray", "tray.py")
	path := filepath.Join(root, "tray", "presets.json")
	writeTestFile(t, path, `{"base":{"links":{"width":"gap","slots":"gap"}}}`)
	writeTestFile(t, src, "computed")
	writeTestFile(t, filepath.Join(root, "broken", "broken.py"), "bad")
	const url = "/api/variables/gap"
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 2.5}
	impact := previewVariable(t, s, "PUT", url, body)
	if len(impact.Unchecked) != 1 || impact.Unchecked[0].ModelID != "lib/broken" {
		t.Fatal(impact)
	}
	for _, problem := range []string{"integer", "expression"} {
		if !strings.Contains(strings.Join(impact.Problems, " "), problem) {
			t.Fatal(impact)
		}
	}
	body["expected_plan"] = impact.Plan
	serveJSON(t, s, "PUT", url, body, 422)
	wantFileContent(t, src, "computed")
	if err := os.Remove(filepath.Join(root, "broken", "broken.py")); err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, src, "40")
	writeTestFile(t, path, linkedPresets)
	second := filepath.Join(root, "z", "z.py")
	writeTestFile(t, second, "fail")
	writeTestFile(t, filepath.Join(root, "z", "presets.json"), linkedPresets)
	body["value"] = 55
	impact = previewVariable(t, s, "PUT", url, body)
	if len(impact.Problems) > 0 || len(impact.SourceChanges) != 2 {
		t.Fatal(impact)
	}
	body["expected_plan"] = impact.Plan
	serveJSON(t, s, "PUT", url, body, 500)
	wantFileContent(t, src, "40")
	wantFileContent(t, second, "fail")
	wantFileContent(t, path, linkedPresets)
	wantFileContent(t, variables.LibraryPath(root), gapFile)
}

func TestVariableScopeOwnershipAndPromotion(t *testing.T) {
	s, root, other := variableServer(t)
	file := filepath.Join(root, "tray", "presets.json")
	const linked = `{"base":{"links":{"width":"gap"}},"presets":{"wide":{"links":{"width":"gap"}}}}`
	writeTestFile(t, file, linked)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, variables.LibraryPath(other), gapFile)
	const url = "/api/variables/gap"
	serveJSON(t, s, "POST", "/api/variables", map[string]any{"scope": "library", "library_id": "other", "name": "blocked", "value": 1}, 403)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"user_library","library_id":"other","name":"gap","value":99}`)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"gap","value":70}`)
	mustServe(t, s, "POST", modelPath("lib/tray", "/presets"), `{"scope":"user","label":"Mine","params":{"height":70},"links":{"height":"gap"}}`)
	var got variablesResponse
	decode(t, mustServe(t, s, "GET", "/api/variables", nil), &got)
	if len(got.Libraries) != 2 || !got.Libraries[1].ReadOnly || len(got.Variables) != 4 || len(got.Variables[0].UsedBy) != 3 || len(got.Variables[2].UsedBy) != 2 {
		t.Fatal(got)
	}
	mustServe(t, s, "POST", "/api/variables", `{"scope":"user_library","library_id":"lib","name":"gap","value":60}`)
	mustServe(t, s, "PATCH", url, `{"scope":"global","new_name":"everywhere"}`)
	wantFileContent(t, file, linked)
	user := func() presets.Preset {
		var answer presetsResponse
		decode(t, mustServe(t, s, "GET", modelPath("lib/tray", "/presets"), nil), &answer)
		return answer.Presets[len(answer.Presets)-1]
	}
	if user().Links["height"] != "gap" {
		t.Fatal("renamed a shadowed link")
	}
	mustServe(t, s, "POST", "/api/variables", `{"scope":"user_library","library_id":"lib","name":"clash","value":7}`)
	serveJSON(t, s, "PATCH", url, map[string]any{"scope": "library", "library_id": "lib", "new_name": "clash", "dry_run": true}, 409)
	confirmVariable(t, s, "PATCH", url, map[string]any{"scope": "library", "library_id": "lib", "new_name": "space"})
	if user().Links["height"] != "space" || user().ResolvedParams["height"] != 60.0 || readPresets(t, file).Base.Links["width"] != "space" {
		t.Fatal("rename did not carry all links and the override")
	}
	confirmVariable(t, s, "POST", "/api/variables/space/promote", map[string]any{"scope": "user_library", "library_id": "lib"})
	c := s.variableCatalog()
	if _, ok := c.User.Libraries["lib"]["space"]; ok || c.Libraries["lib"]["space"].Value != 60 {
		t.Fatal(c)
	}
	wantFileContent(t, filepath.Join(root, "tray", "tray.py"), "60")
	confirmVariable(t, s, "POST", "/api/variables/everywhere/promote", map[string]any{"scope": "global", "library_id": "lib"})
	c = s.variableCatalog()
	if c.User.Global["everywhere"].Value != 70 || c.Libraries["lib"]["everywhere"].Value != 70 {
		t.Fatal(c)
	}
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"space","value":91}`)
	writeTestFile(t, filepath.Join(root, "tray", "tray.py"), "2")
	const remove = "/api/variables/space?scope=library&library_id=lib"
	// A body cannot switch the target of the delete or override the query's preview.
	var impact VariableImpact
	decode(t, mustServe(t, s, "DELETE", remove+"&dry_run=true", `{"scope":"global","library_id":"","dry_run":false}`), &impact)
	if len(impact.Problems) != 0 || len(impact.SourceChanges) != 1 || impact.Plan == "" {
		t.Fatal(impact)
	}
	mustServe(t, s, "DELETE", remove+"&expected_plan="+impact.Plan, nil)
	saved := readPresets(t, file)
	wide, _ := saved.Presets.Get("wide")
	if saved.Base != nil || len(wide.Links) != 0 || wide.Params["width"] != 60.0 || user().Links["height"] != "space" {
		t.Fatal(saved, user())
	}
	wantFileContent(t, filepath.Join(root, "tray", "tray.py"), "60")
	wantFileContent(t, variables.LibraryPath(other), gapFile)
}

func TestVariableOverrideVerificationAndSummaries(t *testing.T) {
	s, root, other := variableServer(t)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, variables.LibraryPath(other), gapFile)
	writeTestFile(t, filepath.Join(other, "lid", "presets.json"), `{"base":{"links":{"clearance":"gap"}}}`)
	path := filepath.Join(root, "tray", "presets.json")
	writeTestFile(t, path, linkedPresets)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"gap","value":50}`)
	route := modelPath("lib/tray", "/presets")
	var answer presetsResponse
	decode(t, mustServe(t, s, "GET", route, nil), &answer)
	base := answer.Presets[0]
	bundle := answer.Components["other/lid"]
	if base.Verification != nil || base.VariableOverrides["width"] != "gap" || base.ResolvedLinks["lid.clearance"] != "other/gap" || bundle.LibraryID != "other" || bundle.Presets[0].VariableOverrides["clearance"] != "other/gap" {
		t.Fatal(base, bundle)
	}
	var models modelsResponse
	decode(t, mustServe(t, s, "GET", "/api/models", nil), &models)
	summaries := models.Models[0].Presets
	if summaries[0].UserLayer || summaries[1].UserLayer || summaries[3].UserLayer ||
		summaries[0].VariableOverrides["width"] != "gap" || summaries[1].VariableOverrides["width"] != "gap" ||
		len(summaries[2].VariableOverrides) != 0 || summaries[3].VariableOverrides["height"] != "gap" {
		t.Fatal(summaries)
	}
	for _, key := range []string{"base", "direct"} {
		var verified presetsResponse
		decode(t, mustServe(t, s, "PUT", route+"/"+key+"/verification", `{"scope":"library","status":"verified","note":"my part"}`), &verified)
		for _, p := range verified.Presets {
			if p.Key == key && (p.Verification == nil || p.Verification.Status != "verified" || p.Verification.Note != "my part") {
				t.Fatal(p)
			}
		}
	}
	wantFileContent(t, path, linkedPresets)
	mustServe(t, s, "PUT", "/api/variables/gap", `{"scope":"global","value":51}`)
	var changed presetsResponse
	decode(t, mustServe(t, s, "GET", route, nil), &changed)
	for _, i := range []int{0, 3} {
		if v := changed.Presets[i].Verification; v == nil || v.Status != "unverified" || v.Note != "my part" {
			t.Fatal(changed.Presets[i])
		}
	}
	mustServe(t, s, "DELETE", "/api/variables/gap?scope=global", nil)
	wantFileContent(t, path, linkedPresets)
	var restored presetsResponse
	decode(t, mustServe(t, s, "GET", route, nil), &restored)
	if v := restored.Presets[0].Verification; v == nil || v.Note != "printed" || v.Status != "verified" {
		t.Fatal(restored)
	}
}

func TestLibraryPresetAndDefaultSaveLinks(t *testing.T) {
	s, root, _ := variableServer(t)
	path := filepath.Join(root, "tray", "presets.json")
	src := filepath.Join(root, "tray", "tray.py")
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, path, `{"base":{"links":{"width":"gap"}}}`)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"gap","value":92}`)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"mine","value":5}`)
	route := modelPath("lib/tray", "/presets")
	payload := map[string]any{"scope": "library", "label": "New", "links": map[string]string{"height": "mine", "slots": "gap"}, "params": map[string]any{"height": 5, "slots": 92, "width": 40}}
	var result savePresetResponse
	decode(t, mustServe(t, s, "POST", route, payload), &result)
	saved := result.Presets[1]
	if saved.UserLayer == nil || saved.UserLayer.Links["height"] != "mine" || saved.Links["slots"] != "gap" || saved.Params["width"] != 40.0 || saved.Params["height"] != 5.0 {
		t.Fatal(saved)
	}
	payload["add_variables"] = []string{"mine"}
	serveJSON(t, s, "POST", route, payload, 409)
	wantFileContent(t, variables.LibraryPath(root), gapFile)
	mustServe(t, s, "PUT", route+"/new", payload)
	stored, _ := readPresets(t, path).Presets.Get("new")
	if stored.Links["height"] != "mine" || stored.Params["height"] != nil || s.variableCatalog().Libraries["lib"]["mine"].Value != 5 {
		t.Fatal(stored)
	}
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"another","value":7}`)
	mustServe(t, s, "POST", route, `{"scope":"user","label":"Move","params":{"width":7},"links":{"width":"another"}}`)
	mustServe(t, s, "POST", route+"/move/move-to-library", `{"add_variables":["another"]}`)
	moved, _ := readPresets(t, path).Presets.Get("move")
	if moved.Links["width"] != "another" {
		t.Fatal(moved)
	}
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"local","value":3}`)
	defaults := modelPath("lib/tray", "/update-defaults")
	change := map[string]any{"dry_run": true, "params": map[string]any{"width": 92, "height": 3}, "links": map[string]string{"width": "gap", "height": "local"}}
	var preview worker.UpdateDefaultsResponse
	decode(t, mustServe(t, s, "POST", defaults, change), &preview)
	if len(preview.Changes) != 0 || preview.SHA256 == "" {
		t.Fatal(preview)
	}
	change["dry_run"] = false
	change["expected_sha256"] = preview.SHA256
	mustServe(t, s, "POST", defaults, change)
	wantFileContent(t, src, "40")
	var answer presetsResponse
	decode(t, mustServe(t, s, "GET", route, nil), &answer)
	base := answer.Presets[0]
	if base.Links["width"] != "gap" || base.UserLayer == nil || base.UserLayer.Links["height"] != "local" {
		t.Fatal(base)
	}
	change["links"] = map[string]string{"width": "local"}
	change["add_variables"] = []string{"local"}
	change["expected_sha256"] = "stale"
	var stale worker.UpdateDefaultsResponse
	decode(t, mustServe(t, s, "POST", defaults, change), &stale)
	if stale.OK || s.variableCatalog().Libraries["lib"]["local"].Value != 0 {
		t.Fatal(stale)
	}
	change["expected_sha256"] = preview.SHA256
	mustServe(t, s, "POST", defaults, change)
	b := readPresets(t, path).Base
	if b.Links["width"] != "local" || len(b.Params) > 0 {
		t.Fatal(b)
	}
	wantFileContent(t, src, "3")
}

func TestVariableCorruptLibraryAndWatch(t *testing.T) {
	s, root, _ := variableServer(t)
	events, _ := readEvents(t, s)
	waitConnected(t, events)
	path := variables.LibraryPath(root)
	writeTestFile(t, path, "{")
	waitForEvent(t, events, "variables-changed")
	var got variablesResponse
	decode(t, mustServe(t, s, "GET", "/api/variables", nil), &got)
	if got.Libraries[0].LoadError == "" || got.Libraries[1].LoadError != "" {
		t.Fatal(got)
	}
	req := map[string]any{"name": "x", "scope": "library", "library_id": "lib", "value": 1}
	serveJSON(t, s, "POST", "/api/variables", req, 409)
	backups, _ := filepath.Glob(path + ".corrupt.*")
	if len(backups) != 1 {
		t.Fatal(backups)
	}
	wantFileContent(t, backups[0], "{")
	wantFileContent(t, path, "{")
	writeTestFile(t, path, "{}")
	confirmVariable(t, s, "POST", "/api/variables", req)
	if s.variableCatalog().Libraries["lib"]["x"].Value != 1 {
		t.Fatal("missing variable")
	}
}

func TestInheritedDefaultUsesComponentLibraryValue(t *testing.T) {
	s, root, other := variableServer(t)
	writeTestFile(t, variables.LibraryPath(other), `{"variables":{"gap":{"value":4}}}`)
	writeTestFile(t, filepath.Join(other, "lid", "presets.json"), `{"base":{"links":{"clearance":"gap"}}}`)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"gap","value":99}`)
	path := modelPath("lib/tray", "/update-defaults")
	body := map[string]any{"dry_run": true, "links": map[string]string{"lid.clearance": "other/gap"}, "params": map[string]any{"width": 40, "lid": map[string]any{"clearance": 99}}}
	var preview worker.UpdateDefaultsResponse
	decode(t, mustServe(t, s, "POST", path, body), &preview)
	if !preview.OK || len(preview.Changes) != 0 {
		t.Fatal(preview)
	}
	body["dry_run"] = false
	body["expected_sha256"] = preview.SHA256
	mustServe(t, s, "POST", path, body)
	wantNotExist(t, filepath.Join(root, "tray", "presets.json"))
}

func TestUserVariableFallsBackAndCannotChangeSharedFiles(t *testing.T) {
	s, root, _ := variableServer(t)
	path := filepath.Join(root, "tray", "presets.json")
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	const saved = `{"presets":{"count":{"links":{"slots":"gap"}}}}`
	writeTestFile(t, path, saved)
	serveJSON(t, s, "POST", "/api/variables", map[string]any{"scope": "global", "name": "gap", "value": 3.5}, 422)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"gap","value":70}`)
	route := modelPath("lib/tray", "/presets")
	mustServe(t, s, "POST", route, `{"scope":"user","label":"Mine","params":{"height":70},"links":{"height":"gap"}}`)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"user_library","library_id":"lib","name":"gap","value":71}`)
	for _, tc := range []struct {
		query string
		want  float64
	}{{"user_library&library_id=lib", 70}, {"global", 40}} {
		mustServe(t, s, "DELETE", "/api/variables/gap?scope="+tc.query, nil)
		var got presetsResponse
		decode(t, mustServe(t, s, "GET", route, nil), &got)
		mine := got.Presets[2]
		if mine.Links["height"] != "gap" || mine.ResolvedParams["height"] != tc.want {
			t.Fatal(mine)
		}
		wantFileContent(t, path, saved)
	}
}

func TestVariablePlanWithoutLibraryLinksDoesNotStartWorker(t *testing.T) {
	s := newTestServer(t, nil)
	root := t.TempDir()
	addTestLibraries(t, s, map[string]string{"lib": root})
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, filepath.Join(root, "broken.presets.json"), `{"base":{"links":{"width":"other"}}}`)
	// A verified user entry must not force a schema load either.
	if _, err := presets.Create("lib/broken", root, presets.CreateOptions{
		Scope: "user", Label: "Mine", Values: presets.Values{CurrentParams: map[string]any{"width": 10}, Baseline: map[string]any{"width": 20}},
	}); err != nil {
		t.Fatal(err)
	}
	if err := presets.SetVerification("lib/broken", root, "mine", "user", &presets.Verification{Status: "verified"}); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 50}
	impact := previewVariable(t, s, "PUT", "/api/variables/gap", body)
	if len(impact.Problems)+len(impact.Unchecked)+len(impact.Presets)+len(impact.SourceChanges) != 0 {
		t.Fatal(impact)
	}
	body["expected_plan"] = impact.Plan
	mustServe(t, s, "PUT", "/api/variables/gap", body)
	if running, _ := s.worker.Status(); running {
		t.Fatal("started Python for an unreferenced variable")
	}
}

func TestVariablePlanUncheckedModelsAndConfirmation(t *testing.T) {
	s, root, _ := variableServer(t)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, filepath.Join(root, "tray", "presets.json"), linkedPresets)
	writeTestFile(t, filepath.Join(root, "missing", "presets.json"), `{"presets":{"wide":{"links":{"width":"gap"}}}}`)
	const url = "/api/variables/gap"
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 62}
	seen := previewVariable(t, s, "PUT", url, body)
	if len(seen.Problems) > 0 || len(seen.Unchecked) != 1 || seen.Unchecked[0].ModelID != "lib/missing" {
		t.Fatal(seen)
	}
	writeTestFile(t, filepath.Join(root, "broken", "broken.py"), "bad")
	body["expected_plan"] = seen.Plan
	var fresh VariableImpact
	rec := serve(s, "PUT", url, body)
	if rec.Code != 409 {
		t.Fatalf("confirmation with the old list of unchecked models returned %d", rec.Code)
	}
	decode(t, rec, &fresh)
	if len(fresh.Problems) > 0 || fresh.Plan == seen.Plan || len(fresh.Unchecked) != 2 ||
		fresh.Unchecked[0] != (UncheckedModel{ModelID: "lib/broken", ModelName: "Broken", Reason: "bad schema"}) {
		t.Fatalf("stale preview: %+v", fresh)
	}
	body["expected_plan"] = fresh.Plan
	mustServe(t, s, "PUT", url, body)
	wantFileContent(t, filepath.Join(root, "tray", "tray.py"), "62")

	// A broken model's direct Base link needs a safe source edit. A rename
	// only changes the link in the readable presets file.
	path := filepath.Join(root, "broken", "presets.json")
	writeTestFile(t, path, `{"base":{"links":{"width":"gap"}}}`)
	body["value"] = 65
	blocked := previewVariable(t, s, "PUT", url, body)
	if len(blocked.Problems) != 1 || !strings.Contains(blocked.Problems[0], "lib/broken") {
		t.Fatal(blocked)
	}
	body["expected_plan"] = blocked.Plan
	serveJSON(t, s, "PUT", url, body, 422)
	confirmVariable(t, s, "PATCH", url, map[string]any{"scope": "library", "library_id": "lib", "new_name": "fit"})
	if readPresets(t, path).Base.Links["width"] != "fit" {
		t.Fatal("rename skipped readable links")
	}
}

func TestVariablePlanSkipsUnrelatedUnreadableModel(t *testing.T) {
	s, root, _ := variableServer(t)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, filepath.Join(root, "tray", "presets.json"), linkedPresets)
	writeTestFile(t, filepath.Join(root, "old", "old.py"), "40")
	path := filepath.Join(root, "old", "presets.json")
	writeTestFile(t, path, "{")
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 44}
	const url = "/api/variables/gap"
	impact := previewVariable(t, s, "PUT", url, body)
	if len(impact.Problems) != 0 || len(impact.Unchecked) != 1 || impact.Unchecked[0].ModelID != "lib/old" ||
		!strings.Contains(impact.Unchecked[0].Reason, "invalid presets") {
		t.Fatalf("preview: %+v", impact)
	}
	body["expected_plan"] = impact.Plan
	mustServe(t, s, "PUT", url, body)
	wantFileContent(t, path, "{")
	wantFileContent(t, filepath.Join(root, "tray", "tray.py"), "44")
}

func TestVariablePlanSkipsUnreadableUserPresets(t *testing.T) {
	s, root, _ := variableServer(t)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, filepath.Join(root, "tray", "presets.json"), linkedPresets)
	dir, err := presets.UserRoot()
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "lib", "old--12345678.json")
	writeTestFile(t, path, "{")
	confirmVariable(t, s, "PUT", "/api/variables/gap", map[string]any{"scope": "library", "library_id": "lib", "value": 44})
	impact := previewVariable(t, s, "DELETE", "/api/variables/gap?scope=library&library_id=lib&dry_run=true", map[string]any{})
	if len(impact.Problems) != 0 || len(impact.Unchecked) != 1 || impact.Unchecked[0].ModelName != "old" || impact.Unchecked[0].ModelID != "" {
		t.Fatalf("preview: %+v", impact)
	}
	wantFileContent(t, path, "{")
	wantFileContent(t, filepath.Join(root, "tray", "tray.py"), "44")
}

func TestCrossLibraryVariableChangeResetsConsumerUserVerification(t *testing.T) {
	s, root, other := variableServer(t)
	writeTestFile(t, filepath.Join(other, "lid", "lid.py"), "40")
	writeTestFile(t, variables.LibraryPath(other), gapFile)
	writeTestFile(t, filepath.Join(other, "lid", "presets.json"), `{"base":{"links":{"clearance":"gap"}}}`)
	serveLibraries(t, s,
		config.Library{ID: "lib", Name: "Library", Path: root},
		config.Library{ID: "other", Name: "Other", ReadOnly: false, Path: other},
	)

	route := modelPath("lib/tray", "/presets")
	mustServe(t, s, "POST", "/api/variables", `{"scope":"user_library","library_id":"other","name":"gap","value":50}`)
	mustServe(t, s, "PUT", route+"/base/verification", `{"scope":"library","status":"verified","note":"override fit"}`)

	// Updating the provider library's user_library variable resets the consumer's user verification.
	mustServe(t, s, "PUT", "/api/variables/gap", `{"scope":"user_library","library_id":"other","value":51}`)
	var afterUser presetsResponse
	decode(t, mustServe(t, s, "GET", route, nil), &afterUser)
	if v := afterUser.Presets[0].Verification; v == nil || v.Status != presets.StatusUnverified || v.Note != "override fit" {
		t.Fatalf("expected user_library edit in provider to reset consumer verification, got %+v", afterUser.Presets[0])
	}

	// Remove the override and verify a user preset on lib/tray against other's library variable.
	mustServe(t, s, "DELETE", "/api/variables/gap?scope=user_library&library_id=other", nil)
	mustServe(t, s, "POST", route, `{"scope":"user","label":"Mine","params":{"height":9}}`)
	mustServe(t, s, "PUT", route+"/mine/verification", `{"scope":"user","status":"verified","note":"lib fit"}`)

	// Updating the provider library's shared variable resets the consumer's user preset verification.
	confirmVariable(t, s, "PUT", "/api/variables/gap", map[string]any{"scope": "library", "library_id": "other", "value": 45})
	var afterLib presetsResponse
	decode(t, mustServe(t, s, "GET", route, nil), &afterLib)
	var mine *presets.Preset
	for i := range afterLib.Presets {
		if afterLib.Presets[i].Key == "mine" {
			mine = &afterLib.Presets[i]
		}
	}
	if mine == nil || mine.Verification == nil || mine.Verification.Status != presets.StatusUnverified || mine.Verification.Note != "lib fit" {
		t.Fatalf("expected library edit in provider to reset consumer user preset verification, got %+v", mine)
	}
}

func TestGlobalDeleteNotBlockedByUnrelatedCorruptLibraryVariables(t *testing.T) {
	s, _, other := variableServer(t)
	writeTestFile(t, variables.LibraryPath(other), "{corrupt")
	writeTestFile(t, filepath.Join(other, "lid", "lid.py"), "1")
	mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"unused_global","value":12}`)
	// Save a user preset in the corrupt library that does not link to unused_global.
	mustServe(t, s, "POST", modelPath("other/lid", "/presets"), `{"scope":"user","label":"Tight","params":{"clearance":0.1}}`)

	mustServe(t, s, "DELETE", "/api/variables/unused_global?scope=global", nil)
	if _, ok := s.variableCatalog().User.Global["unused_global"]; ok {
		t.Fatal("expected unused_global to be deleted")
	}
}

func TestPromoteUserLibraryBlockedByFractionalGlobalOnIntegerField(t *testing.T) {
	for _, tc := range []struct {
		name  string
		setup func(t *testing.T, s *Server, root string)
	}{
		{
			name: "library preset link",
			setup: func(t *testing.T, _ *Server, root string) {
				writeTestFile(t, filepath.Join(root, "tray", "presets.json"), `{"presets":{"count":{"links":{"slots":"n"}}}}`)
			},
		},
		{
			name: "user preset link",
			setup: func(t *testing.T, s *Server, _ string) {
				mustServe(t, s, "POST", modelPath("lib/tray", "/presets"), `{"scope":"user","label":"Count","params":{"slots":4},"links":{"slots":"n"}}`)
			},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, root, _ := variableServer(t)
			mustServe(t, s, "POST", "/api/variables", `{"scope":"global","name":"n","value":2.5}`)
			mustServe(t, s, "POST", "/api/variables", `{"scope":"user_library","library_id":"lib","name":"n","value":4}`)
			tc.setup(t, s, root)

			body := map[string]any{"scope": "user_library", "library_id": "lib"}
			impact := previewVariable(t, s, "POST", "/api/variables/n/promote", body)
			if len(impact.Problems) == 0 || !strings.Contains(strings.Join(impact.Problems, " "), "integer") {
				t.Fatalf("expected integer conflict problem on promote preview, got %+v", impact)
			}
			body["expected_plan"] = impact.Plan
			serveJSON(t, s, "POST", "/api/variables/n/promote", body, 422)

			c := s.variableCatalog()
			if c.User.Libraries["lib"]["n"].Value != 4 {
				t.Fatalf("expected user_library variable preserved after blocked promote, got %+v", c.User.Libraries)
			}
			if _, ok := c.Libraries["lib"]["n"]; ok {
				t.Fatalf("expected library variable not written after blocked promote, got %+v", c.Libraries)
			}
		})
	}
}

func TestMoveToLibraryWithOverriddenVariablePreservesUserVerification(t *testing.T) {
	s, root, _ := variableServer(t)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	mustServe(t, s, "POST", "/api/variables", `{"scope":"user_library","library_id":"lib","name":"gap","value":60}`)

	route := modelPath("lib/tray", "/presets")
	mustServe(t, s, "POST", route, `{"scope":"user","label":"Mine","params":{"height":60},"links":{"height":"gap"}}`)
	mustServe(t, s, "PUT", route+"/mine/verification", `{"scope":"user","status":"verified","note":"PETG at 60"}`)

	var moved presetsResponse
	decode(t, mustServe(t, s, "POST", route+"/mine/move-to-library", nil), &moved)

	// Library file must downgrade verification to unverified while keeping the note.
	libFile := readPresets(t, filepath.Join(root, "tray", "presets.json"))
	libEntry, ok := libFile.Presets.Get("mine")
	if !ok || libEntry.Links["height"] != "gap" {
		t.Fatalf("expected mine in library presets linked to gap, got %+v", libEntry)
	}
	if libEntry.Verification == nil || libEntry.Verification.Status != presets.StatusUnverified || libEntry.Verification.Note != "PETG at 60" {
		t.Fatalf("expected library preset verification downgraded to unverified with note, got %+v", libEntry.Verification)
	}

	// Reloading presets while the user override is active shows the user's own verification.
	findMine := func() presets.Preset {
		t.Helper()
		var got presetsResponse
		decode(t, mustServe(t, s, "GET", route, nil), &got)
		for _, p := range got.Presets {
			if p.Key == "mine" {
				return p
			}
		}
		t.Fatalf("mine preset missing: %+v", got.Presets)
		return presets.Preset{}
	}
	withOverride := findMine()
	if withOverride.Source != "library" || withOverride.VariableOverrides["height"] != "gap" {
		t.Fatalf("expected library preset with overridden gap, got %+v", withOverride)
	}
	if withOverride.Verification == nil || withOverride.Verification.Status != presets.StatusVerified || withOverride.Verification.Note != "PETG at 60" {
		t.Fatalf("expected user verification preserved on reload, got %+v", withOverride.Verification)
	}

	// Removing the user override reveals the library's unverified status for the untested 40 value.
	mustServe(t, s, "DELETE", "/api/variables/gap?scope=user_library&library_id=lib", nil)
	withoutOverride := findMine()
	if len(withoutOverride.VariableOverrides) != 0 {
		t.Fatalf("expected no variable overrides after delete, got %+v", withoutOverride)
	}
	if withoutOverride.Verification == nil || withoutOverride.Verification.Status != presets.StatusUnverified || withoutOverride.Verification.Note != "PETG at 60" {
		t.Fatalf("expected library unverified status after removing override, got %+v", withoutOverride.Verification)
	}
}

func TestVariablePlanCorruptUserPresetOnLinkedModel(t *testing.T) {
	s, root, other := variableServer(t)
	writeTestFile(t, variables.LibraryPath(root), gapFile)
	writeTestFile(t, filepath.Join(other, "lid", "lid.py"), "40")
	trayPresetsPath := filepath.Join(root, "tray", "presets.json")
	writeTestFile(t, trayPresetsPath, `{
		"base":{"links":{"width":"gap"},"verification":{"status":"verified","note":"base-note"}},
		"presets":{
			"embedded":{"verification":{"status":"usable","note":"emb-note"}},
			"count":{"links":{"slots":"gap"}}
		}
	}`)

	// Create user preset files for both the linked model and its component, then corrupt them.
	mustServe(t, s, "POST", modelPath("lib/tray", "/presets"), `{"scope":"user","label":"Personal","params":{"height":9}}`)
	mustServe(t, s, "POST", modelPath("other/lid", "/presets"), `{"scope":"user","label":"Snug","params":{"clearance":0.1}}`)
	userRoot, err := presets.UserRoot()
	if err != nil {
		t.Fatal(err)
	}
	corruptFiles := func(glob string) string {
		t.Helper()
		matches, err := filepath.Glob(filepath.Join(userRoot, glob))
		if err != nil || len(matches) != 1 {
			t.Fatalf("expected one user preset file for %s, got %v (%v)", glob, matches, err)
		}
		writeTestFile(t, matches[0], "{")
		return matches[0]
	}
	corruptTray := corruptFiles(filepath.Join("lib", "tray--*.json"))
	corruptLid := corruptFiles(filepath.Join("other", "lid--*.json"))

	// Integer check on lib/tray's library preset still blocks a fractional value.
	const url = "/api/variables/gap"
	frac := previewVariable(t, s, "PUT", url, map[string]any{"scope": "library", "library_id": "lib", "value": 2.5})
	if len(frac.Problems) == 0 || !strings.Contains(strings.Join(frac.Problems, " "), "integer") {
		t.Fatalf("expected integer field problem despite corrupt user presets, got %+v", frac)
	}

	// Valid integer edit plans cleanly, resets library preset verification, and records only corrupt user files in unchecked.
	body := map[string]any{"scope": "library", "library_id": "lib", "value": 55}
	impact := previewVariable(t, s, "PUT", url, body)
	if len(impact.Problems) != 0 || len(impact.SourceChanges) != 1 || impact.SourceChanges[0].After != "55" {
		t.Fatalf("expected clean plan with source change, got %+v", impact)
	}
	if len(impact.Presets) != 3 || !impact.Presets[0].ResetsVerification || !impact.Presets[1].ResetsVerification {
		t.Fatalf("expected all 3 library presets with verification resets, got %+v", impact.Presets)
	}
	if len(impact.Unchecked) != 2 {
		t.Fatalf("expected only the two corrupt user preset files in unchecked, got %+v", impact.Unchecked)
	}
	for _, u := range impact.Unchecked {
		if u.ModelID != "" {
			t.Fatalf("expected only user preset files (empty ModelID) in unchecked, got %+v", impact.Unchecked)
		}
	}

	body["expected_plan"] = impact.Plan
	mustServe(t, s, "PUT", url, body)
	wantFileContent(t, filepath.Join(root, "tray", "tray.py"), "55")
	saved := readPresets(t, trayPresetsPath)
	embedded, _ := saved.Presets.Get("embedded")
	if saved.Base.Verification.Status != presets.StatusUnverified || saved.Base.Verification.Note != "base-note" ||
		embedded.Verification.Status != presets.StatusUnverified || embedded.Verification.Note != "emb-note" {
		t.Fatalf("expected library verifications reset with notes preserved, got %+v", saved)
	}
	wantFileContent(t, corruptTray, "{")
	wantFileContent(t, corruptLid, "{")
}

func TestVariablePlanResetsUserVerificationViaUserComponentPreset(t *testing.T) {
	s, root, other := variableServer(t)
	writeTestFile(t, filepath.Join(other, "lid", "lid.py"), "40")
	writeTestFile(t, variables.LibraryPath(other), gapFile)
	serveLibraries(t, s,
		config.Library{ID: "lib", Name: "Library", Path: root},
		config.Library{ID: "other", Name: "Other", ReadOnly: false, Path: other},
	)

	// No library presets.json references gap anywhere; only other/lid's user preset links to it.
	mustServe(t, s, "POST", modelPath("other/lid", "/presets"), `{"scope":"user","label":"Tight","params":{"clearance":40},"links":{"clearance":"gap"}}`)

	// A verified user model preset on lib/tray selects other/lid's user preset via component_presets.
	trayRoute := modelPath("lib/tray", "/presets")
	mustServe(t, s, "POST", trayRoute, `{"scope":"user","label":"Mine","params":{"height":9},"component_presets":{"lid":"tight"}}`)
	mustServe(t, s, "PUT", trayRoute+"/mine/verification", `{"scope":"user","status":"verified","note":"fitted"}`)

	// Changing other's library variable gap resets lib/tray's user preset verification.
	confirmVariable(t, s, "PUT", "/api/variables/gap", map[string]any{"scope": "library", "library_id": "other", "value": 45})

	var after presetsResponse
	decode(t, mustServe(t, s, "GET", trayRoute, nil), &after)
	var mine *presets.Preset
	for i := range after.Presets {
		if after.Presets[i].Key == "mine" {
			mine = &after.Presets[i]
		}
	}
	if mine == nil || mine.Verification == nil || mine.Verification.Status != presets.StatusUnverified || mine.Verification.Note != "fitted" {
		t.Fatalf("expected user preset verification reset via user component preset, got %+v", mine)
	}
}
