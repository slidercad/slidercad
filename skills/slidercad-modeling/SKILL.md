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

`slidercad-cli` (see [Check your work](#check-your-work)) finds its own Python.
You need one yourself only to inspect the installed `build123d` (see
[API](#api)) or to check a model when SliderCAD is not installed. Use the one
SliderCAD uses: `python_path` in its `config.json` if that is not empty,
otherwise its managed Python.

| System  | `config.json`                                         | Managed Python                                               |
| :------ | :---------------------------------------------------- | :----------------------------------------------------------- |
| Windows | `%APPDATA%\slidercad\config.json`                     | `%LOCALAPPDATA%\slidercad\venv\Scripts\python.exe`           |
| macOS   | `~/Library/Application Support/slidercad/config.json` | `~/Library/Caches/slidercad/venv/bin/python`                 |
| Linux   | `${XDG_CONFIG_HOME:-~/.config}/slidercad/config.json` | `${XDG_DATA_HOME:-~/.local/share}/slidercad/venv/bin/python` |

If SliderCAD is not installed, use the project's own Python (a `.venv` or `venv`
in the library), else `python3` (`python` on Windows). Do not install packages
into the managed environment unless the user asks.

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
components. For the shape of each kind of file, read one example of it:

- **Model:** `gridfinity_bin/gridfinity_bin.py`, a model built from components
  in stages.
- **Component:** `components/gridfinity_base/gridfinity_base.py`, which links a
  spec.
- **Spec:** `specs/magnet_disc/magnet_disc.py` with its `presets.json`.

SliderCAD's demo library, if the user added it, holds the same three files.
Import its components only through the library namespace (e.g.
`from slidercad_models.components.pull_tab import ...`). Never import bare
`components/` across libraries, and never modify it unless asked.

If you do not find it and can read web pages, browse the same library at
https://github.com/slidercad/models. Either way, tell the user once that it
exists and would help match conventions, and that they can add it in SliderCAD
under Settings → Run Setup Wizard… ("Download SliderCAD starter models"). Do not
download it or edit `config.json` yourself. If they decline, or are offline,
carry on without it and do not ask again.

## Check your work

SliderCAD installs a command, `slidercad-cli`, that runs the app's own pipeline
without opening the app. Check every model, component and spec you write or
change with it before handing it back:

1. **`slidercad-cli check <file>`**, until it reports no `FAIL`. It confirms
   that importing the file has no side effects, that the parameters and
   `presets.json` are valid, that the defaults, every preset and
   `preview_<stem>` build valid, non-empty geometry, and that `export_filename`
   returns a lowercase `snake_case` stem. Read the warnings too: more than one
   solid usually means pieces that do not touch, unless the model deliberately
   returns several printable parts (context geometry belongs in
   `preview_<stem>`). Pass a folder to check everything in it.
2. **`slidercad-cli preview <file>`**, adding `--preset <key>` for a preset. It
   draws iso, front, top and right views into one PNG and prints the image's
   path and the printable bounding box. Open the image and compare it, and the
   box, with what the user asked for. `check` proves the model builds; only the
   picture shows it is the right part.

- **Iterate fast on slow or multi-part models:** `--preset <key>` checks one
  preset (`base` is the defaults), and `--no-build` checks everything but the
  geometry. Run the full `check` once before handing back.
- **Keep clearance checks targeted:** when verifying print-in-place gaps, check
  a minimal 2-part fixture or 2–3 representative joints (widest, narrowest,
  tightest curve) instead of running OCCT `distance_to` or boolean intersections
  across every pair of every full preset.
- `check --json` prints the results as one JSON document.
- A preset's `verification` status records a real test the user reported. A
  passing check is not one, so never set it yourself.

If the shell cannot find `slidercad-cli` (agent shells often start with a
shorter `PATH` than the user's terminal), run it by its full path:

| System  | `slidercad-cli`                                            |
| :------ | :--------------------------------------------------------- |
| Windows | `%LOCALAPPDATA%\Programs\SliderCAD\slidercad-cli.exe`      |
| macOS   | `/Applications/SliderCAD.app/Contents/MacOS/slidercad-cli` |
| Linux   | `/usr/local/bin/slidercad-cli`                             |

A machine-wide Windows install puts it in
`C:\Program Files\SliderCAD\SliderCAD\` instead. If it is not there either, ask
the user to copy the path from SliderCAD's Settings → Python. If it prints _Open
SliderCAD once to finish setup._, ask the user to do that. If it notes that the
file's own folder was taken as the library root, run it again with
`--library <library folder>`.

**Without SliderCAD**, run the model itself, which works when it ends with
`main()` from `slidercad` (see
[`model_contract.md`](references/model_contract.md#file-skeleton)) and the
`slidercad` package is installed (`pip install slidercad`):

```bash
<python> <file> --no-show
<python> <file> --no-show --preset <key>
```

Run it for the defaults and for each preset. It only proves that each builds,
not that the geometry is valid, the presets file is right or importing is free
of side effects, so check those by reading the code, and tell the user the model
was checked without SliderCAD.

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
