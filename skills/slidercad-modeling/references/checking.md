# Checking a Model

Save this snippet outside the library (for example in a temp folder) and run it
with the interpreter SliderCAD uses (see `SKILL.md`, "Which Python to use"):

```bash
<python> check_model.py path/to/<name>/<name>.py
```

```python
import contextlib, dataclasses, enum, importlib.util, io, json, sys
from pathlib import Path

path = Path(sys.argv[1]).resolve()
root = next(
    (p for p in path.parents if (p / "library.json").is_file() or (p / ".git").exists()),
    path.parent,
)
try:
    from slidercad import register_libraries

    register_libraries(path)
except ImportError:
    sys.path.append(str(root))
sys.dont_write_bytecode, failed = True, False


def check(name, test):
    global failed
    try:
        ok, note = bool(test()), ""
    except Exception as e:
        ok, note = False, f" ({type(e).__name__}: {e})"
    failed |= not ok
    print("PASS" if ok else "FAIL", name + note)


def merge(obj, values):
    changes = {}
    for key, new in values.items():
        old = getattr(obj, key)
        if dataclasses.is_dataclass(old) and isinstance(new, dict):
            new = merge(old, new)
        elif old is None and isinstance(new, dict):
            raise LookupError(key)
        elif isinstance(old, (enum.Enum, tuple)):
            new = type(old)(new)
        changes[key] = new
    return dataclasses.replace(obj, **changes)


def check_geom(obj, label=""):
    objs = list(obj.values()) if isinstance(obj, dict) else (list(obj) if isinstance(obj, (list, tuple)) else [obj])
    ok = bool(objs)
    for item in objs:
        part = getattr(item, "part", item)
        size = part.bounding_box().size
        tag = f" [{label}]" if label else ""
        print(f"     {tag}size {size.X:.1f} x {size.Y:.1f} x {size.Z:.1f} mm, {len(part.solids())} solid(s)")
        ok = ok and part.is_valid and max(size.X, size.Y, size.Z) > 0
    return ok


def build(params):
    return check_geom(create(params))


files = lambda: {p for p in root.rglob("*") if p.is_file() and "__pycache__" not in p.parts}
before, output = files(), io.StringIO()
spec = importlib.util.spec_from_file_location(path.stem, path)
module = sys.modules[path.stem] = importlib.util.module_from_spec(spec)
with contextlib.redirect_stdout(output):
    spec.loader.exec_module(module)
check("import has no output or new files", lambda: not output.getvalue() and files() == before)
role = getattr(module, "__role__", "model")
own = {k: v for k, v in vars(module).items() if getattr(v, "__module__", "") == path.stem}
create = own.get(f"create_{path.stem}") or next((v for k, v in own.items() if k.startswith("create_")), None)
preview = own.get(f"preview_{path.stem}")
presets = path.with_name("presets.json" if path.parent.name == path.stem else f"{path.stem}.presets.json")
data = json.loads(presets.read_text(encoding="utf-8-sig")) if presets.exists() else {}
if role == "spec":
    # A spec holds values only: no geometry, no defaults, and every preset complete.
    spec_cls = own.get("".join(p.capitalize() for p in path.stem.split("_")) + "Params") or next(
        v for k, v in own.items() if k.endswith("Params") and dataclasses.is_dataclass(v)
    )
    check(
        "spec defines no geometry",
        lambda: (
            not [k for k in vars(module) if k.startswith(("create_", "preview_"))]
            and not any(getattr(v, "__module__", "").startswith("build123d") for v in vars(module).values())
        ),
    )
    check("preferred names a preset", lambda: data.get("preferred") in data.get("presets", {}))
    for key, preset in data.get("presets", {}).items():
        check(f"preset {key} is complete", lambda: bool(spec_cls(**preset.get("params", {}))))
    sys.exit(1 if failed else 0)
if create is not None or hasattr(module, "EXPORT_STL") or hasattr(module, "EXPORT_STEP"):
    check(
        "EXPORT_STL and EXPORT_STEP are False",
        lambda: getattr(module, "EXPORT_STL", False) is False and getattr(module, "EXPORT_STEP", False) is False,
    )
if create is not None and getattr(create, "__annotations__", None):
    defaults_cls = next(iter(create.__annotations__.values()))
    defaults = (own[defaults_cls] if isinstance(defaults_cls, str) else defaults_cls)()
else:
    expected_cls = "".join(p.capitalize() for p in path.stem.split("_")) + "Params"
    params_cls = own.get(expected_cls) or next(
        v for k, v in own.items() if k.endswith("Params") and dataclasses.is_dataclass(v)
    )
    defaults = params_cls()
if create is not None:
    check("defaults build a valid, non-empty part", lambda: build(defaults))
    if callable(preview):
        check("preview builds valid, non-empty context geometry", lambda: check_geom(preview(defaults), "preview "))
else:
    check("data-only spec defaults instantiate", lambda: dataclasses.is_dataclass(defaults))
if hasattr(module, "export_filename"):
    stem = lambda: module.export_filename(defaults)
    check(
        "export_filename is a lowercase stem",
        lambda: (
            stem() == stem().lower() and " " not in stem() and not stem().endswith((".stl", ".step", ".stp", ".3mf"))
        ),
    )
for key, preset in data.get("presets", {}).items():
    try:
        if preset.get("component_presets"):
            raise LookupError("component_presets")
        params = merge(defaults, preset.get("params", {}))
    except LookupError:
        print("SKIP", f"preset {key}: check in SliderCAD")
        continue
    except Exception as e:
        failed = True
        print("FAIL", f"preset {key} ({type(e).__name__}: {e})")
        continue
    if create is not None:
        check(f"preset {key}", lambda: build(params))
    else:
        check(f"preset {key} merges cleanly", lambda: dataclasses.is_dataclass(params))
sys.exit(1 if failed else 0)
```

Notes:

- `SKIP` lines are not passes. Open those presets in SliderCAD and confirm they
  build.
- The filename check covers lowercase, spaces and extensions. Confirm yourself
  that the stem reads as `snake_case`.
- It only sees output written through Python and new files inside the library.
  Confirm that importing opens no viewer.
- The `size` line is not a pass or fail. Compare it with the dimensions the user
  asked for. More than one solid in `create_<stem>` usually means pieces that do
  not touch, unless the model deliberately returns several printable parts
  (context/reference geometry belongs in `preview_<stem>`, not `create_<stem>`).
