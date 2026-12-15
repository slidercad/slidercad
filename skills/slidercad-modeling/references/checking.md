# Checking a Model

Save this snippet outside the library (for example in a temp folder) and run it
with the interpreter SliderCAD uses (see `SKILL.md`, "Which Python to use"):

```bash
<python> check_model.py path/to/<name>/<name>.py
```

By default, presets run in parallel across up to 4 worker processes. While
iterating on a slow or multi-part model, narrow the run:

```bash
<python> check_model.py path/to/<name>/<name>.py --defaults-only
<python> check_model.py path/to/<name>/<name>.py --preset <key1> --preset <key2>
<python> check_model.py path/to/<name>/<name>.py --jobs 1
```

```python
import argparse, concurrent.futures, contextlib, dataclasses, enum, importlib.util, io, json, os, sys
from pathlib import Path

sys.dont_write_bytecode = True


def _setup_path(path: Path) -> Path:
    root = next(
        (p for p in path.parents if (p / "library.json").is_file() or (p / ".git").exists()),
        path.parent,
    )
    try:
        from slidercad import register_libraries

        register_libraries(path)
    except ImportError:
        sys.path.append(str(root))
    return root


def _load_module(path: Path):
    spec = importlib.util.spec_from_file_location(path.stem, path)
    module = sys.modules[path.stem] = importlib.util.module_from_spec(spec)
    output = io.StringIO()
    with contextlib.redirect_stdout(output):
        spec.loader.exec_module(module)
    own = {k: v for k, v in vars(module).items() if getattr(v, "__module__", "") == path.stem}
    return module, own, output.getvalue()


def _merge(obj, values):
    changes = {}
    for key, new in values.items():
        old = getattr(obj, key)
        if dataclasses.is_dataclass(old) and isinstance(new, dict):
            new = _merge(old, new)
        elif old is None and isinstance(new, dict):
            raise LookupError(key)
        elif isinstance(old, (enum.Enum, tuple)):
            new = type(old)(new)
        changes[key] = new
    return dataclasses.replace(obj, **changes)


def _get_defaults(own: dict, stem: str, create):
    if create is not None and getattr(create, "__annotations__", None):
        defaults_cls = next(iter(create.__annotations__.values()))
        return (own[defaults_cls] if isinstance(defaults_cls, str) else defaults_cls)()
    expected_cls = f"{stem.replace('_', '')}params"
    params_cls = next(v for k, v in own.items() if k.lower() == expected_cls and dataclasses.is_dataclass(v))
    return params_cls()


def _check_geom(obj, label=""):
    objs = list(obj.values()) if isinstance(obj, dict) else (list(obj) if isinstance(obj, (list, tuple)) else [obj])
    ok = bool(objs)
    lines = []
    for item in objs:
        part = getattr(item, "part", item)
        size = part.bounding_box().size
        tag = f" [{label}]" if label else ""
        lines.append(f"     {tag}size {size.X:.1f} x {size.Y:.1f} x {size.Z:.1f} mm, {len(part.solids())} solid(s)")
        ok = ok and part.is_valid and max(size.X, size.Y, size.Z) > 0
    return ok, lines


def _run_preset_worker(path_str: str, key: str, preset_params: dict):
    path = Path(path_str)
    _setup_path(path)
    _, own, _ = _load_module(path)
    create = own.get(f"create_{path.stem}")
    defaults = _get_defaults(own, path.stem, create)
    try:
        params = _merge(defaults, preset_params)
    except LookupError:
        return "SKIP", f"preset {key}: check in SliderCAD", []
    except Exception as e:
        return "FAIL", f"preset {key} ({type(e).__name__}: {e})", []
    try:
        ok, lines = _check_geom(create(params))
        return ("PASS" if ok else "FAIL"), f"preset {key}", lines
    except Exception as e:
        return "FAIL", f"preset {key} ({type(e).__name__}: {e})", []


def main():
    parser = argparse.ArgumentParser(description="Check a SliderCAD model file and its presets.")
    parser.add_argument("model_path", help="Path to <model>.py")
    parser.add_argument("--defaults-only", action="store_true", help="Only build defaults (skip presets)")
    parser.add_argument("--preset", action="append", default=[], help="Preset key to check (repeatable)")
    parser.add_argument(
        "-j",
        "--jobs",
        type=int,
        default=min(4, os.cpu_count() or 1),
        help="Parallel worker processes for preset checks (default: up to 4)",
    )
    args = parser.parse_args()

    path = Path(args.model_path).resolve()
    root = _setup_path(path)
    failed = False

    def check(name, test):
        nonlocal failed
        try:
            res = test()
            if isinstance(res, tuple):
                ok, lines = bool(res[0]), res[1]
            else:
                ok, lines = bool(res), []
            note = ""
        except Exception as e:
            ok, lines, note = False, [], f" ({type(e).__name__}: {e})"
        failed |= not ok
        for line in lines:
            print(line)
        print("PASS" if ok else "FAIL", name + note)

    files = lambda: {p for p in root.rglob("*") if p.is_file() and "__pycache__" not in p.parts}
    before = files()
    module, own, captured = _load_module(path)
    check("import has no output or new files", lambda: not captured and files() == before)
    role = getattr(module, "__role__", "model")
    create = own.get(f"create_{path.stem}")
    preview = own.get(f"preview_{path.stem}")
    presets_file = path.with_name("presets.json" if path.parent.name == path.stem else f"{path.stem}.presets.json")
    data = json.loads(presets_file.read_text(encoding="utf-8-sig")) if presets_file.exists() else {}

    if role == "spec":
        spec_cls = next(
            v
            for k, v in own.items()
            if k.lower() == path.stem.replace("_", "").lower() + "params" and dataclasses.is_dataclass(v)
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
            check(f"preset {key} is complete", lambda p=preset: bool(spec_cls(**p.get("params", {}))))
        sys.exit(1 if failed else 0)

    defaults = _get_defaults(own, path.stem, create)
    if create is not None:
        check("defaults build a valid, non-empty part", lambda: _check_geom(create(defaults)))
        if callable(preview):
            check(
                "preview builds valid, non-empty context geometry", lambda: _check_geom(preview(defaults), "preview ")
            )
    else:
        check("data-only spec defaults instantiate", lambda: dataclasses.is_dataclass(defaults))

    if presets_file.exists() and data.get("presets"):
        base = data.get("base") if isinstance(data.get("base"), dict) else {}
        base_label = base.get("label")
        if not isinstance(base_label, str) or not base_label.strip() or base_label.strip().lower() == "base":
            print("NOTE base preset has no descriptive label in presets.json (set 'base.label')")

    if hasattr(module, "export_filename"):
        stem = lambda: module.export_filename(defaults)
        check(
            "export_filename is a lowercase stem",
            lambda: (
                stem() == stem().lower()
                and " " not in stem()
                and not stem().endswith((".stl", ".step", ".stp", ".3mf"))
            ),
        )

    all_presets = data.get("presets", {})
    if args.defaults_only:
        selected_keys = []
    elif args.preset:
        selected_keys = []
        for key in args.preset:
            if key not in all_presets:
                failed = True
                print("FAIL", f"preset {key} (not found in presets.json)")
            elif key not in selected_keys:
                selected_keys.append(key)
    else:
        selected_keys = list(all_presets.keys())

    if create is None:
        for key in selected_keys:
            preset = all_presets[key]
            try:
                if preset.get("component_presets"):
                    raise LookupError("component_presets")
                params = _merge(defaults, preset.get("params", {}))
                check(f"preset {key} merges cleanly", lambda p=params: dataclasses.is_dataclass(p))
            except LookupError:
                print("SKIP", f"preset {key}: check in SliderCAD")
            except Exception as e:
                failed = True
                print("FAIL", f"preset {key} ({type(e).__name__}: {e})")
        sys.exit(1 if failed else 0)

    results = {}
    runnable = []
    for key in selected_keys:
        preset = all_presets[key]
        if preset.get("component_presets"):
            results[key] = ("SKIP", f"preset {key}: check in SliderCAD", [])
            continue
        try:
            _merge(defaults, preset.get("params", {}))
        except LookupError:
            results[key] = ("SKIP", f"preset {key}: check in SliderCAD", [])
            continue
        except Exception as e:
            results[key] = ("FAIL", f"preset {key} ({type(e).__name__}: {e})", [])
            continue
        runnable.append(key)

    if args.jobs > 1 and len(runnable) >= 2:
        workers = min(args.jobs, len(runnable))
        with concurrent.futures.ProcessPoolExecutor(max_workers=workers) as pool:
            futs = {
                pool.submit(_run_preset_worker, str(path), key, all_presets[key].get("params", {})): key
                for key in runnable
            }
            for fut in concurrent.futures.as_completed(futs):
                key = futs[fut]
                try:
                    results[key] = fut.result()
                except Exception as e:
                    results[key] = ("FAIL", f"preset {key} ({type(e).__name__}: {e})", [])
    else:
        for key in runnable:
            params = _merge(defaults, all_presets[key].get("params", {}))
            check(f"preset {key}", lambda p=params: _check_geom(create(p)))
            results[key] = None

    for key in selected_keys:
        res = results.get(key)
        if res is None:
            continue
        status, msg, lines = res
        for line in lines:
            print(line)
        print(status, msg)
        if status == "FAIL":
            failed = True

    sys.exit(1 if failed else 0)


if __name__ == "__main__":
    main()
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
- Use `--defaults-only` or `--preset <key>` while iterating, then run the full
  parallel check once before finishing. When checking clearances, test a 2-part
  fixture or 2–3 representative joints instead of running `distance_to` or
  boolean intersections across every pair of every full preset.
