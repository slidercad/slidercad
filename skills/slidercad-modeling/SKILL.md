---
name: slidercad-modeling
description: "Write, edit, or fix build123d Python CAD code: SliderCAD parametric models, reusable components, presets.json, and standalone build123d scripts. Use whenever a task involves build123d, SliderCAD, @dataclass model parameters, or parametric 3D-printable parts. Covers the SliderCAD model contract, modeling idioms, self-checks, and a build123d API reference."
---

# SliderCAD Modeling

For a model, component, or spec that SliderCAD should open, read
[`references/model_contract.md`](references/model_contract.md) first. For
components, specs, shared patterns, and context previews, read
[`references/components.md`](references/components.md). If the folder you are
working in has its own `AGENTS.md`, its rules take priority.

## Before you write a model

1. **Decide what should be adjustable.** If the request does not say which
   values the user will want to change later, propose a short parameter list
   before modelling: a name, default, unit and sensible range for each, and call
   out anything that has to fit something else (a screw, a shelf, a phone, a
   printer's tolerance). Ask the user to confirm or adjust it. Many users do not
   know to ask for parameters, so this is the most useful question you can ask.
   Skip it when the request already lists them or the user tells you to go
   ahead.
2. **Put new files in the user's own library.** SliderCAD's `config.json`
   (locations in the table below) lists the libraries. One with
   `"read_only": true`, such as the official SliderCAD Models library that
   SliderCAD downloads, is for reading only: never create or edit files in it,
   even if it is the folder you were opened in, unless the user asks you to
   change that library itself. Otherwise use the library the user names, or
   their own library (setup names it "My Models"). If there is none, ask where
   the model should go.
3. **Start with a small preset set.** Only write 2–4 named presets initially
   (covering the model's core variations) and ask before adding more. Every
   preset multiplies validation time, especially on multi-part or lofted models.

## Which Python to use

Run model checks and library inspection with the interpreter SliderCAD uses.
Take the first that applies:

1. `python_path` in SliderCAD's `config.json`, if it is not empty.
2. SliderCAD's managed environment, if it exists.
3. A `.venv` or `venv` in a library folder (the libraries are listed in
   `config.json`).
4. `python3`, or `python` on Windows.

| System  | `config.json`                                         | Managed Python                                               |
| :------ | :---------------------------------------------------- | :----------------------------------------------------------- |
| Windows | `%APPDATA%\slidercad\config.json`                     | `%LOCALAPPDATA%\slidercad\venv\Scripts\python.exe`           |
| macOS   | `~/Library/Application Support/slidercad/config.json` | `~/Library/Caches/slidercad/venv/bin/python`                 |
| Linux   | `${XDG_CONFIG_HOME:-~/.config}/slidercad/config.json` | `${XDG_DATA_HOME:-~/.local/share}/slidercad/venv/bin/python` |

If SliderCAD is not installed, use the project's own Python. Do not install
packages into the managed environment unless the user asks.

## Idioms

- Prefer the Builder API (`BuildPart`, `BuildSketch`, `BuildLine`) unless
  algebra syntax is asked for or the surrounding file already uses it.
- Select topology with `sort_by`, `filter_by` and `group_by`. Never use
  hardcoded face or edge indices.
- Put geometry into a builder with `insert(...)`, not `add(...)`: they are the
  same function, and `add` is a deprecated alias from `build123d` 0.13 that
  warns. `insert` has existed since 0.12.
- Apply fillets and chamfers last.
- Default to `0.2` mm clearance between mating FDM parts.
- Leave single-part models uncolored so SliderCAD applies its default palette.
  When coloring multi-part assemblies to distinguish parts, stick to readable
  mid-tones and avoid dark or near-black colors that hide edges and detail
  across themes.

## Reference examples

Before writing anything beyond a trivial part, look for the reference library.
Its `library.json` has `"id": "slidercad_models"`. Take the first that applies:

1. A library listed in SliderCAD's `config.json` whose folder holds that
   `library.json`.
2. A sibling of the library you are working in that holds it.

If you find it, read the "Model Catalog" table in its `README.md`, open the one
or two closest models, and follow their structure, parameter style and
components. Import its components only through the library namespace (e.g.
`from slidercad_models.components.pull_tab import ...`). Never import bare
`components/` across libraries, and never modify it unless asked.

If you do not find it and can read web pages, browse the same library at
https://github.com/slidercad/models. Either way, tell the user once that it
exists and would help match conventions, and that they can add it in SliderCAD
under Settings → Run Setup Wizard… ("Download SliderCAD starter models"). Do not
download it or edit `config.json` yourself. If they decline, or are offline,
carry on without it and do not ask again.

## Check your work

Confirm all of these before handing back a model:

1. Importing the file has no side effects: no output, files or viewer.
2. The defaults build (a spec has none: its `*Params` dataclass has fields
   without defaults and no `build123d` import).
3. Every preset in `presets.json` builds (for a spec, each preset is complete:
   `*Params(**preset["params"])` constructs, and `preferred` names a preset).
4. `part.is_valid` (a property) is true, and `preview_<stem>(params)`, if
   defined, also builds valid, non-empty context geometry.
5. `part.bounding_box().size` is non-zero.
6. `export_filename(params)`, if defined, returns a lowercase `snake_case` stem.
7. When writing a `presets.json` for a non-spec model or component (especially
   with multiple presets), give `"base"` a clear, descriptive `label` and
   `description` rather than leaving it as bare `"Base"` (single-preset scratch
   models may omit it).

[`references/checking.md`](references/checking.md) has a script that runs these
on a model file.

- **Iterate fast on slow or multi-part models:** pass `--defaults-only` or
  `--preset <key>` while tuning geometry (or test a minimal segment count /
  single-joint fixture), then run the full parallel check once before handing
  back.
- **Keep clearance checks targeted:** when verifying print-in-place gaps, check
  a minimal 2-part fixture or 2–3 representative joints (widest, narrowest,
  tightest curve) instead of running OCCT `distance_to` or boolean intersections
  across every pair of every full preset.

## API

Read [`references/api.md`](references/api.md) for signatures and common traps.
It was checked against build123d `0.13.0`.

For more detail, search these converted build123d docs for the name you need
instead of reading them whole. Their code indentation was lost, and the
installed library wins if they disagree.

| File in `references/`                                                   | Covers                                    |
| :---------------------------------------------------------------------- | :---------------------------------------- |
| [`api_builders_and_common.md`](references/api_builders_and_common.md)   | Builders, selectors, enums, locations     |
| [`api_objects_1d_2d_3d.md`](references/api_objects_1d_2d_3d.md)         | 1D, 2D and 3D objects                     |
| [`api_topological_objects.md`](references/api_topological_objects.md)   | Shape classes, geometry types, operations |
| [`api_import_export_joints.md`](references/api_import_export_joints.md) | Import, export, joints                    |
| [`cheatsheet_and_faq.md`](references/cheatsheet_and_faq.md)             | Best practices, design tips, FAQ          |

For anything still unclear, inspect the installed library rather than guessing.
Replace `<python>` with the interpreter chosen above:

```bash
<python> -c "import inspect, build123d as b; print(inspect.signature(b.Box.__init__)); print(b.Box.__doc__)"
```

Primitives are classes, so inspect `__init__`. Operations such as `extrude` are
functions, so inspect them directly.
