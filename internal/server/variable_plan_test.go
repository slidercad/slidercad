package server

import (
	"path/filepath"
	"testing"

	"github.com/slidercad/slidercad/internal/config"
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
    return [model("lib/" + f.stem) for f in sorted(root.glob("*/*.py"))]

class Handler(StubHandler):
    def do_GET(self):
        if not self.authorized(): return
        if self.path == "/health": return self.send_json(dict(ok=True))
        if self.path == "/models": return self.send_json(dict(ok=True, models=models()))
        m = model(unquote(self.path.split("/")[2]))
        if m["name"] == "Broken": return self.send_json(dict(ok=False, error="bad schema"))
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
            new = str(b["params"]["width"])
            change = dict(path="width",line=1,old_literal=old,new_literal=new)
            result = dict(ok=True,file=str(path),sha256=sha,changes=[change] if new != old else [])
            if old=="computed": result.update(unsupported=[dict(path="width",reason="expression")])
            if not b["dry_run"]:
                if b["expected_sha256"]!=sha: return self.send_json(dict(result,ok=False,error="wrong hash"))
                path.write_text(new)
                if old=="fail": return self.send_json(dict(ok=False,error="failed second write"))
                result.update(updated=len(result["changes"]))
            return self.send_json(result)
        assert b["library_id"]=="lib"
        own, vals = b["library_variables"]["lib"], b["variables"]["lib"]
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
            return self.send_json(dict(ok=True,params=params,baseline=b["defaults"],links=links,
                user_links=user,keep=[p for p in b["base_links"] if p not in (b.get("links") or {})]))
        assert self.path=="/presets/resolve"
        params, links, overrides, components = {}, {}, {}, {}
        base = b["presets"][0].get("links",{})
        foreign = component and component["presets"][0].get("links",{}).get("clearance")
        if foreign: components={"other/lid":{"base":{"clearance":"other/gap"}}}
        for p in b["presets"]:
            k=p["key"]
            values={**b["defaults"],**p["params"]}
            live={path:n for path,n in base.items() if path not in p["params"]}
            if k=="embedded": live["lid.clearance"]="gap"
            live.update(p.get("links",{}))
            if foreign: live["lid.clearance"]="other/gap"
            changed={path:n for path,n in live.items() if n in own and own[n]!=vals[n]}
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
            variable_overrides=overrides,component_links=components))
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
