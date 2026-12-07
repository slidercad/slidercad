---
name: slidercad-modeling
description: "Write, edit, or fix build123d Python CAD code: SliderCAD parametric models, reusable components, presets.json, and standalone build123d scripts. Use whenever a task involves build123d, SliderCAD, @dataclass model parameters, or parametric 3D-printable parts. Covers the SliderCAD model contract, modeling idioms, self-checks, and a build123d API reference."
---

# SliderCAD Modeling

For a model, component, or spec that SliderCAD should open, read [`references/model_contract.md`](references/model_contract.md) first. For components, specs, shared patterns, and context previews, read [`references/components.md`](references/components.md). If the folder you are working in has its own `AGENTS.md`, its rules take priority.

## Which Python to use

Run model checks and library inspection with the interpreter SliderCAD uses. Take the first that applies:

1. `python_path` in SliderCAD's `config.json`, if it is not empty.
2. SliderCAD's managed environment, if it exists.
3. A `.venv` or `venv` in a library folder (the libraries are listed in `config.json`).
4. `python3`, or `python` on Windows.

| System | `config.json` | Managed Python |
| :--- | :--- | :--- |
| Windows | `%APPDATA%\slidercad\config.json` | `%LOCALAPPDATA%\slidercad\venv\Scripts\python.exe` |
| macOS | `~/Library/Application Support/slidercad/config.json` | `~/Library/Caches/slidercad/venv/bin/python` |
| Linux | `${XDG_CONFIG_HOME:-~/.config}/slidercad/config.json` | `${XDG_DATA_HOME:-~/.local/share}/slidercad/venv/bin/python` |

If SliderCAD is not installed, use the project's own Python. Do not install packages into the managed environment unless the user asks.

## Idioms

- Prefer the Builder API (`BuildPart`, `BuildSketch`, `BuildLine`) unless algebra syntax is asked for or the surrounding file already uses it.
- Select topology with `sort_by`, `filter_by` and `group_by`. Never use hardcoded face or edge indices.
- Put geometry into a builder with `insert(...)`, not `add(...)`: they are the same function, and `add` is a deprecated alias from `build123d` 0.13 that warns. `insert` has existed since 0.12.
- Apply fillets and chamfers last.
- Default to `0.2` mm clearance between mating FDM parts.

## Reference examples

Before writing anything beyond a trivial part, look for the reference library. Its `library.json` has `"id": "slidercad_models"`. Take the first that applies:

1. A library listed in SliderCAD's `config.json` whose folder holds that `library.json`.
2. A sibling of the library you are working in that holds it.

If you find it, read the "Model Catalog" table in its `README.md`, open the one or two closest models, and follow their structure, parameter style and components. Import its components only through the library namespace (e.g. `from slidercad_models.components.pull_tab import ...`). Never import bare `components/` across libraries, and never modify it unless asked.

If you do not find it, tell the user once that a larger sample library exists and would help match conventions, and that they can add it in SliderCAD under Settings → Run Setup Wizard… ("Download SliderCAD starter models"). Do not download it or edit `config.json` yourself. If they decline, or are offline, carry on without it and do not ask again.

## Check your work

Confirm all of these before handing back a model:

1. Importing the file has no side effects: no output, files or viewer.
2. `EXPORT_STL` and `EXPORT_STEP` are `False` (when defined; data-only specs omit them).
3. The defaults build (for data-only specs, the `*Params` dataclass instantiates cleanly).
4. Every preset in `presets.json` builds (or merges cleanly for data-only specs).
5. `part.is_valid` (a property) is true, and `preview_<stem>(params)`, if defined, also builds valid, non-empty context geometry.
6. `part.bounding_box().size` is non-zero.
7. `export_filename(params)`, if defined, returns a lowercase `snake_case` stem.

[`references/checking.md`](references/checking.md) has a script that runs these on a model file.

## API

Read [`references/api.md`](references/api.md) for signatures and common traps. It was checked against build123d `0.13.0`.

For more detail, search these converted build123d docs for the name you need instead of reading them whole. Their code indentation was lost, and the installed library wins if they disagree.

| File in `references/` | Covers |
| :--- | :--- |
| [`api_builders_and_common.md`](references/api_builders_and_common.md) | Builders, selectors, enums, locations |
| [`api_objects_1d_2d_3d.md`](references/api_objects_1d_2d_3d.md) | 1D, 2D and 3D objects |
| [`api_topological_objects.md`](references/api_topological_objects.md) | Shape classes, geometry types, operations |
| [`api_import_export_joints.md`](references/api_import_export_joints.md) | Import, export, joints |
| [`cheatsheet_and_faq.md`](references/cheatsheet_and_faq.md) | Best practices, design tips, FAQ |

For anything still unclear, inspect the installed library rather than guessing. Replace `<python>` with the interpreter chosen above:

```bash
<python> -c "import inspect, build123d as b; print(inspect.signature(b.Box.__init__)); print(b.Box.__doc__)"
```

Primitives are classes, so inspect `__init__`. Operations such as `extrude` are functions, so inspect them directly.
