# SliderCAD — Headless CLI

`slidercad_cli` runs SliderCAD's own discovery, schema, preset-resolution, and
build pipeline headlessly without launching the desktop app or a display server.

---

## Invocation

SliderCAD installs a `slidercad-cli` command, so no Python setup is needed:

```bash
slidercad-cli check <id or path>... [--json] [--preset KEY] [--with PATH=VALUE]... [--no-build] [--print] [--sliders [--only PATH]... [--timeout SECONDS]] [--preview [FILE.png]] [--strict] [--quiet] [--library DIR]...
slidercad-cli check --current [--json] [--with PATH=VALUE]... [--no-build] [--print] [--sliders [--only PATH]... [--timeout SECONDS]] [--preview [FILE.png]] [--strict] [--quiet] [--library DIR]...
slidercad-cli list [libraries|models|components|specs|helpers|scripts] [--in DIR] [--json | --markdown] [--library DIR]...
slidercad-cli show <id or file> [--preset KEY] [--with PATH=VALUE]... [--json] [--library DIR]...
slidercad-cli show --current [--with PATH=VALUE]... [--json] [--library DIR]...
slidercad-cli export <id or file> [--preset KEY | --all-presets] [--with PATH=VALUE]... [--format stl|step|3mf]... [--quality draft|standard|fine] [--out DIR] [--library DIR]...
slidercad-cli export --current [--with PATH=VALUE]... [--format stl|step|3mf]... [--quality draft|standard|fine] [--out DIR] [--library DIR]...
slidercad-cli preview <id or file> [--preset KEY] [--with PATH=VALUE]... [--section AXIS[=MM]]... [--views VIEWS] [--focus X,Y,Z --radius MM] [--out FILE.png] [--size PX] [--no-reference] [--json] [--library DIR]...
slidercad-cli preview --current [--with PATH=VALUE]... [--section AXIS[=MM]]... [--views VIEWS] [--focus X,Y,Z --radius MM] [--out FILE.png] [--size PX] [--no-reference] [--json] [--library DIR]...
slidercad-cli measure <id or file> [--preset KEY] [--with PATH=VALUE]... [--holes] [--json] [--library DIR]...
slidercad-cli measure --current [--with PATH=VALUE]... [--holes] [--json] [--library DIR]...
slidercad-cli benchmark <id or file> [--preset KEY] [--with PATH=VALUE]... [--vary PATH=VALUES]... [--no-reuse] [--json] [--library DIR]...
slidercad-cli preset save <id or file> <key> [--label TEXT] [--description TEXT] [--from PRESET] [--with PATH=VALUE]... [--scope library|user] [--json] [--library DIR]...
slidercad-cli preset save --current <key> [--label TEXT] [--description TEXT] [--with PATH=VALUE]... [--scope library|user] [--json] [--library DIR]...
slidercad-cli defaults update <id or file> [--from PRESET] [--with PATH=VALUE]... [--dry-run] [--json] [--library DIR]...
slidercad-cli defaults update --current [--with PATH=VALUE]... [--dry-run] [--json] [--library DIR]...
slidercad-cli doc <symbol> [--json]
slidercad-cli --version
```

| Platform | Where the command is                                                                                                                  |
| -------- | ------------------------------------------------------------------------------------------------------------------------------------- |
| Windows  | `slidercad-cli.exe` beside `slidercad.exe`; the installer adds that folder to your `PATH` (open a new terminal after installing).     |
| macOS    | `SliderCAD.app/Contents/MacOS/slidercad-cli`; **Settings → Python → Install `slidercad-cli` Command** links it into `/usr/local/bin`. |
| Linux    | `/usr/local/bin/slidercad-cli` from the `.deb` or `.rpm`; beside `slidercad` in the `.tar.gz`.                                        |

**Settings → Python** shows the full path, with a copy button, and whether a
terminal finds the command by name.

The command is a small launcher. It runs `python -m slidercad_cli` with the
interpreter SliderCAD uses (the configured `python_path`, else the managed
venv), importing the CLI, the worker, and the bundled `slidercad` package from a
`cli` folder beside the managed venv, which the app rewrites every time it
starts. Paths stay relative to the folder you run the command in. Until
SliderCAD has been opened once and set up, it exits `2` with _Open SliderCAD
once to finish setup._ Only `--version` works before that.

From a `slidercad` repository checkout (development, or CI with the checkout on
`PYTHONPATH`), run the same commands as `python -m slidercad_cli ...`.

Only the launcher can tell whether SliderCAD is running, so `--current` needs
it. It also writes the preset files for `preset save`, with the app's own code.
In a repository checkout, `python -m slidercad_cli preset save` uses Go for that
instead, and exits `2` without it.

Either way, the CLI sets `sys.dont_write_bytecode = True` and puts the bundled
`slidercad` package first on `sys.path` via
`slidercad_worker.bootstrap.ensure_bundled_sdk`, matching the app worker.

What a model's code prints goes to `stderr` in every command, so `stdout` holds
only the command's own output: `--json` stays valid JSON and `export` prints
only paths.

---

## Library Resolution & Presets Scope

- **Configured libraries**: by default, `slidercad_cli` reads SliderCAD's
  `config.json` (or `SLIDERCAD_CONFIG_PATH` / `SLIDERCAD_LIBRARIES_JSON` when
  set) so cross-library namespace imports (`library.json` `"id"`, `"source"`,
  `"requires"`) resolve just like in the app.
- **`--library DIR` (repeatable)**: registers extra library directories for CI
  environments or unconfigured checkouts.
- **Ad-hoc paths**: any target path outside every configured and `--library`
  root is treated as its own library, rooted at the nearest ancestor containing
  `library.json` (or the target folder / parent directory if none exists).
- **Presets**: a model has the presets SliderCAD shows for it: the library's, in
  `presets.json` (`<stem>.presets.json` for standalone scripts) beside the
  model, and the user's own presets and changes to the library's, which
  SliderCAD keeps in its config directory
  ([`MODEL_CONTRACT.md`](MODEL_CONTRACT.md#6-presetsjson--per-model-scoping)).
  Commands apply the user's changes and say so. Only a library that is in
  SliderCAD has user presets, so there are none in CI or for ad-hoc paths.

---

## Commands

Wherever a command takes an item, it takes the ID that `list` prints
(`my-library/can_lid`) or a path to the file. A path that exists wins over an ID
that reads the same. `export`, `preview` and `measure` also take a model's own
folder for the model.

#### The open model: `--current`

`show`, `check`, `export`, `preview`, `measure`, `preset save` and
`defaults update` take `--current` in place of an item, for the model that is
open in the SliderCAD desktop app. They use what is on screen: the open preset,
with the user's own presets and changes, and the values changed but not saved.
Any `--with` goes on top. It cannot go with `--preset`, `--from` or
`--all-presets`.

- When several SliderCAD windows are open, it is the one whose model or values
  changed last.
- It prints _SliderCAD is not running._ or _No model is open in SliderCAD._ to
  `stderr` and exits `2` when there is nothing open.
- Every command but `show` exits `1` when what is on screen cannot be used: the
  app has not loaded the model's values yet, the open preset is gone, or the
  model no longer takes one of the values.

### `check <id or path>...`

Validates each model, component, spec, and helper named, or under a folder
named. A file stops at its first failing step, except that every preset is
built, so one that fails does not hide the next:

1. **Classification**: parses AST via discovery (`parse_error` and the
   [naming hints](MODEL_CONTRACT.md#211-naming-hints-diagnostics)
   `entrypoint-uncallable`, `entrypoint-misnamed`, `entrypoint-missing`,
   `create-shadowed` and `reference-misnamed` fail). `__role__ = "helper"`
   modules are reported as skipped.
2. **Import side effects**: imports the model once and fails if importing
   creates new files in the library or (for parametric models/components/specs)
   writes to `stdout`. Import errors include `import_diagnostics` hints.
3. **Schema & presets**: runs `WorkerState.get_schema` (`check_spec_presets`,
   `validate_bindings`, `validate_when`) and
   `slidercad.presets.validate_presets` (stale `params` keys, choices a
   parameter no longer has, dangling `component_presets`, `"base"` on a spec,
   missing labels, invalid `preferred`, values of the wrong type
   (`invalid-type`), and warnings for `bind=`-overwritten fields or
   missing/generic `base.label` when a non-spec model defines presets). Also
   warns (`readme-heading`) about a `###` heading under `## Parameters` in the
   model's README that names no parameter, or several.
4. **Build** (skipped with `--no-build` and for specs): builds `Base` and every
   preset (or `--preset KEY`) through `resolve_preset`, requiring `is_valid`, at
   least one solid, positive volume (when exposed), and a non-zero bounding box.
   Each built line gives the size, volume, number of solids or parts, and build
   time, followed by where each part is when there are several. Every
   [export layout](MODEL_CONTRACT.md#51-export-layouts-export_layout) of the
   model is then run on what was built and checked the same way, on a line such
   as `[wide / print_flat]`. One that raises or gives invalid geometry is an
   error (`layout-error`). These are warnings, which fail only with `--strict`:
    - `multiple-solids`: a part made of several solids that do not join.
    - `loose-geometry`: shells, faces or wires that belong to none of a part's
      solids, such as a sketch returned along with the part made from it.
    - `off-the-bed`: a model, not a component, whose lowest point is not on the
      print bed at Z = 0. In a model with export layouts, this and the next are
      about its arranged layouts only, never the assembled parts or a layout
      with `arrange=False`.
    - `no-bed-contact`: a part of a model that touches the bed with no flat
      area, only at a point or along an edge, as a ball does.

    [`--print`](#--print) adds warnings about thin walls and overhangs.

5. **Preview** (skipped with `--no-build`): when `reference` is defined, checks
   for every preset that built that its reference geometry builds cleanly and
   has a non-zero bounding box.
6. **Dynamic limits**: when a model gives `min`, `max`, `when`, `compatible`,
   `callout` or an Auto spec's `preset` a function, runs each one on the values
   of Base and every preset (also with `--no-build`). A function that raises, a
   `min`/`max` that returns something other than a number, or a `callout` that
   returns something other than a string, a `(severity, text)` tuple or `None`,
   is a warning naming the preset, field and keyword (`dynamic-error`).
7. **Limits**: warns about values of Base and every preset that do not fit what
   the model set (also with `--no-build`, and for a preset that fails to build).
   Fields that do not show do not count.
    - `past-limit`: a value below its `min` or above its `max`, whether fixed or
      worked out by the model. The value is kept and built as it is; the warning
      says that the set limits are exceeded and the model may not work as
      expected.
    - `inverted-limits`: a `min` above its `max`, so that no value fits.
    - `incompatible-spec-preset`: a spec on a preset that its `compatible=`
      rules out, with the reason it gives.
8. **`export_filename`**: when defined, verifies that `export_filename(params)`
   returns a lowercase `snake_case` stem without whitespace, path separators, or
   `.stl`/`.step`/`.stp`/`.3mf` extensions for every checked preset.
9. **Specs**: checks that `--preset base` is rejected, every preset coerces into
   its Params class, and no geometry is built.
10. **Plain scripts**: executes captured `show()` / `show_reference()` or
    top-level geometry and checks validity, bounding box, and solids
    (`script (no sliders)`).
11. **User presets**: checks the user's own presets, and their changes to the
    library's, in the same way. Their lines start with `user presets:`. The
    steps above check the library as it ships, without anything of the user's.

Problems in user presets are only warnings, and `--strict` does not count them,
so what a user has saved never fails a library's check. With `--preset KEY`,
that preset is what is being checked, and its problems count like any other.

A mistake in `presets.json` stops the check before anything is built. With
`--preset` or `--with`, only one that keeps the requested preset from being read
does: a mistake in another preset, or in `preferred`, is still reported and
still fails the check, but the requested one is built too.

`--quiet` (`-q`) leaves out what is fine, for a run over a whole library: it
shows only files with warnings or errors, only those lines, and the summary. It
does not change `--json`.

#### Trying values

**`--with PATH=VALUE`** (repeatable) checks one set of values that no preset
holds: `--preset KEY`, or Base without it, with each value changed as
[`show --with`](#show-id-or-file) takes it. It runs the steps that
`--preset KEY` runs, on those values only, and nothing is saved. A value below
the parameter's `min` or above its `max` is built as given, with a warning
(`past-limit`) that the set limits are exceeded and the model may not work as
expected, even when the parameter does not show.

```text
  FAIL  [base with width=5, radius=8] A fillet or chamfer failed, ...
          at rangefail/rangefail.py:15 in create: fillet(p.edges().filter_by(Axis.Z), params.radius)
```

It needs exactly one model or component. Like the rest of `check`, it uses the
library's presets as they ship, without the user's changes, unless `KEY` is a
preset only the user has. A setting the model does not take exits `2`. `key` in
`--json` stays the preset's.

#### The values on screen

**`check --current`** checks [the open model](#the-open-model---current) with
the preset and values on screen, and any `--with`, instead of every preset. The
import, the schema and the library's `presets.json` are checked as always. The
user's presets count here, and their problems are errors and warnings like any
other. For a spec, it checks the values of the open preset. `--sliders` starts
from the values on screen. When they cannot be used, the error is
`current-error`.

#### Checking and drawing at once

**`--preview [FILE.png]`** also draws what was built, as
[`preview`](#preview-id-or-file) does, without starting up or building again:

```bash
slidercad-cli check my-lib/hook --preset wide --preview
```

```text
  ok    [wide] preview image: /tmp/slidercad-preview/hook_wide.png (8.31 px/mm)
```

The reference geometry is drawn too. Without `FILE.png`, the picture goes where
`preview` would put it. It needs one model, component or script, and one set of
values: when the library gives the model presets besides Base, add
`--preset KEY`, `--with` or `--current`. Anything else exits `2`, as do
`--no-build`, a file that does not end in `.png` and a missing `numpy`. Nothing
is drawn when the build fails. `--quiet` hides the line above, so name the file
or use `--json` with it.

#### Where an error happened

When a model's code raises, on import, in a build, in `reference` or in
`export_filename`, the lines of your libraries that it came through follow the
message, innermost first. SliderCAD's, `build123d`'s and Python's own frames are
left out.

```text
  FAIL  [base] TypeError: Cylinder.__init__() got an unexpected keyword argument 'heigth'. Did you mean 'height'?
          at nameerr/nameerr.py:5 in _boss: return part + Cylinder(r, heigth=5)
          from nameerr/nameerr.py:9 in create: return _boss(b, 2)
```

Presets that fail with the same message at the same place share one line,
`[base, wide, tall] ...`.

#### `--print`

Also looks for what will not print well in everything that step 4 builds. These
are warnings, and never fail a check, not even with `--strict`, as a thin fin or
a steep slope may well be meant:

| Code          | What was found                                                                        | What to do                                                                                |
| :------------ | :------------------------------------------------------------------------------------ | :---------------------------------------------------------------------------------------- |
| `thin-wall`   | An upright wall less than 0.9 mm thick                                                | Make it thicker                                                                           |
| `overhang`    | A face more than 45° from upright, or flat, held at one side or not held at all       | Put a 45° chamfer or a gusset under it, turn the part, or print it with supports          |
| `long-bridge` | A flat face, or the roof of a sideways hole, held on both sides more than 10 mm apart | Bring what holds it closer, give a hole a teardrop shape, or print the part with supports |

```text
  warn  [base / print_flat] 'Hook' has an overhang reaching 12.0 mm, 90° from upright, at X -15.00 to -3.00, Y -10.00 to 10.00, Z 25.00 to 25.00, and 1 more: past 45° a face needs something under it
```

There is one line for each kind in a part, with the worst and how many more
there are; [`measure`](#measure-id-or-file) lists them all. An `ok` line
(`print`) says when nothing of the kind was found. Not judged are:

- A component, a plain script, and the assembled parts of a model with export
  layouts, as only what is laid out for the print bed shows which way up it
  prints. They get no line.
- A part that is not on the bed.
- Walls of a part with too much fine detail, such as a wavy vase, as they would
  take too long. An `ok` line names the part.
- The values that `--sliders` tries.

What is in doubt is left out, so no warning does not prove that a part prints:
small ledges, engraved or raised text, sharp edges, and walls that are thin only
at one spot, as between two round holes, are not reported. Floors and roofs are
not walls. `--print` cannot go with `--no-build` (exit `2`).

#### `--sliders`

The steps above build only presets, so a slider that breaks the part at one end
passes them. `--sliders` also moves each control of every model and component,
one at a time, from a preset that built, and builds the result. It takes from a
few seconds to a few minutes for each model, building up to four at a time when
that is quicker, so run it once a model is ready. It cannot go with
`--no-build`.

```bash
slidercad-cli check my-lib/hook --sliders
slidercad-cli check my-lib/hook --sliders --only hook.reach --only lip
```

- **`--only PATH`** (repeatable) tries only that parameter, or everything in
  that group, such as after changing what it does. A path that the model does
  not have exits `2`. Of several models, only those that have one of the paths
  are swept.
- **`--timeout SECONDS`** (default 30) is how long each build may take. One that
  takes longer is stopped and reported (`slider-timeout`), and the others go on.
  Give a model whose presets take nearly that long more time. The presets
  themselves have no time limit.

While it runs, a line on `stderr` says how far it is, such as
`sliders: Hook: 12/40 builds (31s)`: every 3 seconds on a terminal, and every 15
elsewhere.

| Control                     | What is tried                                                                    |
| --------------------------- | -------------------------------------------------------------------------------- |
| Number                      | The lowest and highest value it offers, the model's own `min` and `max` included |
| Switch (`bool`)             | The other state                                                                  |
| Choice                      | Every other choice                                                               |
| Optional or `enabled` group | Switched on if it is off, and off if it is on                                    |
| Component or spec picker    | Every other preset that fits, or a spread of 8 when there are more               |

Text, lists, hidden fields, what `bind=` sets and what a spec holds are not
tried. Each control is tried once, from Base, or else from the first preset that
shows it. What is in a section that no preset switches on is tried with the
section switched on. With `--preset KEY`, everything starts from that preset,
which may be one of the user's, and with `--with`, from the values it gives.

Each try is named by its settings, such as `[hook.reach=12.0]`, or
`[wide: hook.reach=12.0]` from the preset `wide`. The other commands take the
same, so `preview my-lib/hook --preset wide --with hook.reach=12.0` draws it.

| Code                 | Severity | Meaning                                                                                                              |
| -------------------- | -------- | -------------------------------------------------------------------------------------------------------------------- |
| `slider-build-error` | error    | It fails to build or gives invalid geometry, or one of its export layouts does                                       |
| `slider-timeout`     | error    | It takes longer than `--timeout` to build                                                                            |
| `slider-refused`     | warning  | The model's own code raises `ValueError` for the value                                                               |
| `slider-splits-part` | warning  | A part of a model becomes several solids that do not join                                                            |
| `slider-off-the-bed` | warning  | A model that was on the print bed no longer is                                                                       |
| `slider-no-effect`   | warning  | A control of a model changes nothing that is built, in any preset that shows it or with the controls beside it moved |

A refusal tells the user what is wrong, which is better than a broken part, but
a control that only offers values the model takes is better still: give `min` or
`max` a function of the other values, hide the field with `when`, or filter a
spec's presets with `compatible`. A control that changes nothing usually needs
`when`, or `bind=` or `hidden` when a parent model sets the value. Changing only
an export layout, the export file name, reference geometry or a part's name or
colour counts as a change.

Every export layout is run for each try. In a model that has them,
`slider-off-the-bed` is about its arranged layouts only. A preset with a layout
that already fails is not a starting point.

The components a model builds in have their own controls tried as part of the
model. On its own, a component may come in pieces that the model joins, or have
a value that only the model reads, so it gets only the first three codes.

Text output gives one line to tries that went wrong the same way, such as
`[sizing.a=0.0, sizing.a=50.0]`, and the last line says how much was tried and
which controls no preset shows. `--json` keeps an item for each try.

#### Exit Codes

- `0`: all checks passed (`errors == 0`; warnings allowed unless `--strict`).
- `1`: one or more check errors (or, with `--strict`, warnings that are neither
  about user presets nor from `--print`).
- `2`: invalid arguments, a target that is neither a path nor an ID, a missing
  `--library` folder, no models found, missing `build123d` when building, or
  missing `numpy` with `--preview`.

#### `check --json` Schema

```json
{
	"version": 1,
	"ok": true,
	"strict": false,
	"files": [
		{
			"file": "gridfinity_bin/gridfinity_bin.py",
			"id": "demo/gridfinity_bin",
			"kind": "model",
			"tier": "tier3",
			"entrypoint": "create",
			"has_preview": false,
			"ok": true,
			"checks": [
				{
					"code": "build",
					"severity": "ok",
					"message": "[base] 83.5 x 83.5 x 47.4 mm, 62.1 cm³, 1 solid, built in 0.9 s",
					"file": "gridfinity_bin/gridfinity_bin.py",
					"key": "base",
					"geometry": {
						"size": [83.5, 83.5, 47.4],
						"min": [-41.75, -41.75, 0.0],
						"max": [41.75, 41.75, 47.4],
						"volume": 62100.0,
						"solids": 1,
						"on_bed": true,
						"parts": [
							{
								"name": "Gridfinity Bin",
								"size": [83.5, 83.5, 47.4],
								"min": [-41.75, -41.75, 0.0],
								"max": [41.75, 41.75, 47.4],
								"volume": 62100.0,
								"solids": 1
							}
						],
						"build_seconds": 0.912
					}
				}
			]
		}
	],
	"summary": {
		"files": 6,
		"passed": 6,
		"failed": 0,
		"warnings": 0,
		"errors": 0
	}
}
```

Check `severity` is `"ok"`, `"warning"`, or `"error"`. `key` (preset key) and
`path` (dotted parameter/group path) are included when applicable. `with`, on a
`--sliders` item, is the list of `PATH=VALUE` settings tried on top of the
preset `key`. `scope` is `"user"` on a check of the user's presets, and left out
otherwise. `layout` is the key of the export layout that an item is about, whose
`code` is `layout` when it is fine. Each preset keeps its own item.

- `geometry`, on a `build`, `layout` or `script` item, is in mm and mm³: the
  `size`, `min` and `max` corners of the whole result, its `volume`, how many
  `solids` it has, whether it is `on_bed`, its `build_seconds`, and `parts`,
  each with its `name`, box, `volume` and `solids`. A part of several solids
  also has `pieces`, the box of each.
- `preview`, on a file that `--preview` drew, is the `path` of the PNG and its
  `scale` in px/mm. The `preview-image` item says the same in words, or why it
  could not be drawn.
- `details` are the further lines that text output shows under the message.
- `trace`, on an error raised by a model's code, is where: a list of `file`
  (absolute), `line`, `function` and `code`, innermost first.

---

### `list [WHAT]`

Lists what is in every configured library, grouped by library and then by what
kind of file each thing is:

| Kind           | What it is                                                       |
| -------------- | ---------------------------------------------------------------- |
| **Models**     | Standalone 3D models                                             |
| **Components** | 3D parts for models to build in                                  |
| **Specs**      | Lists of shared values                                           |
| **Helpers**    | Python code for other files to use, with or without a `__role__` |
| **Scripts**    | `build123d` code without parameters                              |

```text
My Library (my-library)
  /path/to/my_library

  MODELS: standalone 3D models
    my-library/can_lid              Snap-on lid for drink and food cans.

  HELPERS: Python code for other files to use
    my-library/helpers/fasteners    Bolt sizes, and cutters for fastener holes.
```

- **`WHAT`**: `models`, `components`, `specs`, `helpers` or `scripts` for only
  that kind, or `libraries` for only the libraries.
- **`--in DIR`**: only what is in this folder, which need not be in a configured
  library.
- **`--markdown`**: a `## Model Catalog` table for a library's README, with what
  each model uses, then lists of the shared components, specs and helpers.
- **`--json`**: `libraries` (`id`, `name`, `path`, `read_only`, `manifest_id`,
  `source`, `requires`, `missing_requires`, `manifest_error`, `library_error`)
  and `items`:

```json
{
	"id": "demo/components/gridfinity_base",
	"kind": "component",
	"name": "Gridfinity Base",
	"description": "...",
	"file": "components/gridfinity_base/gridfinity_base.py",
	"path": "/path/to/demo/components/gridfinity_base/gridfinity_base.py",
	"library_id": "demo",
	"error": ""
}
```

Nothing is imported except under `--markdown`, which imports models to read
their component and spec links. A file that cannot be read is listed with its
error. Exits `0`, or `2` on invalid arguments.

---

### `show <id or file>`

Shows one item in full, by the ID that `list` gives it or by its file:

- **Models, components and specs**: the file and README; the library's presets
  file and the user's, whether or not there is one yet, and which of them
  SliderCAD would save a new preset to; every parameter with its default, range,
  choices and condition (a limit or condition the model works out from other
  parameters is noted as set by the model, and a spec group whose presets the
  model filters, or whose preset is Auto, is marked so); the presets, with any
  verification status, whose they are, the user's changes to them, and their
  values: all of them for a spec, and otherwise one line of what the preset
  changes, cut short with `+N more` when it is long; the export layouts, each
  with its key, label and description, and `[not arranged]` for one with
  `arrange=False`; and the components and specs it uses.
- **Helpers**: the functions and classes they define, with their signatures.
- **`Import`**, for a component or spec: the line that brings it into another
  file of its library, such as
  `from components.lug import LugParams, create as create_lug`. From another
  library, put that library's namespace in front of the path.
- **`USES`**: for each component or spec, the group it is in, its preset, and
  whether the group is optional, off by default or only there under a condition.
  Below that are the fields it takes from the model (`bind`), the values the
  model pins, and the presets there are to pick from, the first 8 of them. Its
  parameters are left to its own `show`.
- **`USED BY`**, for a component, spec or helper: the ID of every model,
  component, spec, script and helper that imports it, in any library. It is read
  from their source without running them, so it does not see `importlib` calls.
- **`--json`**: the item as in `list`, with `readme`, `presets_file` (empty when
  there is none), `user_presets_file` and `new_presets_file` (paths that may not
  exist yet), `entrypoint`, `params_class`, `has_preview`, `tags`, `parameters`,
  `presets`, `layouts` (each with `key`, `label`, `description` and `arrange`)
  and `links`, or for a helper `definitions`. A preset's `source` is `base`,
  `library` or `user`, and `user_layer` holds the user's changes to it. A
  parameter or link whose `min`, `max`, `when`, `compatible`, `preset` or
  `callout` is a function lists those keywords in `dynamic` and omits the fixed
  keys. A fixed `callout` is an object with `severity` (`info`, `warning` or
  `critical`) and `text`.
    - A link has `group`, `id`, `kind`, `file`, `preset`, `bound_to`, `dynamic`
      and `presets` (every preset key, without `base`). `preset` is the preset
      it is on by default (which an outer component's preset or `bind=` can
      decide; empty for Base and for Auto), and `bound_to` names the group its
      values come from when bound (empty otherwise). Where they apply it also
      has `nullable` (`true`), `enabled` (`false` when it is off by default),
      `when`, `callout`, `bind` (the model's field by the component's) and
      `pinned_params`. `--preset`, `--with` and `--current` do not change
      `USES`: their presets are among the values.
    - A component or spec has `import`, the statement that brings its Params
      class and its `create` into another file of the library, unless a folder
      on its path is not a valid Python name.
    - A component, spec or helper has `used_by`, a sorted list of IDs that is
      empty when nothing imports it. Models and scripts do not have it.

```text
USES
  profile: spec my-lib/specs/profile, preset 40_series
  lug: component my-lib/components/lug
  lug.profile: spec my-lib/specs/profile, preset 40_series (bound to profile)
```

**`--preset KEY`** and **`--with PATH=VALUE`** (repeatable) also show what a
model or component answers for one set of values, without building it or
changing any file: every value with its limits, what is not shown, the preset
each Auto stands for, the callouts that apply, and the spec presets that do not
fit, with their reasons.

```bash
slidercad-cli show my-lib/latch --preset wide --with ear.width=6 --with screw=m5
```

- Values start from the preset, or Base without `--preset`. Each `--with` is
  then applied in order, as an edit in the app would be. Setting a value inside
  an optional group that is off turns the group on.
- `VALUE` is a number, text, `true` or `false`, or a JSON list. A component or
  spec group takes a preset key, any other group takes `{}` to turn it on, and
  anything optional takes `null` (for an Auto spec, back to Auto). A component
  that this turns on also has the model's `group(params=...)` when `KEY` is the
  preset it starts from, as when it is switched on in the app.
- With `--json` the answers are in `evaluated`: `preset`, `with` and `fields`,
  an entry for each field and group with its `path`, `type` and `shown`. A
  parameter adds `value`, `min`, `max` and, when it is outside them, `past`
  (`min` or `max`). A group adds `on`. A spec adds `preset`, `auto` and
  `incompatible` (reasons by preset key). Any of them adds `callout` when it has
  one for these values, whether fixed or worked out by the model. A function
  that failed is in `errors` by keyword.

**`--current`**, in place of an ID or file, shows the model that is open in the
SliderCAD desktop app, with its preset and the values on screen applied as
above. It starts with what is open:

```text
Current model in SliderCAD: Cable Tray
File:           /path/to/my_library/cable_tray/cable_tray.py
Preset:         wide, "Wide", with user changes
Changed values: height=30, tab=heavy
```

- `Changed values` are those the user has changed from the preset and not saved,
  each in the form `--with` takes. Any `--with` goes on top of them. Text that
  is empty or holds a space, comma or double quote is shown as a JSON string,
  such as `label="hello, world"`. `--json` never adds these quotes.
- For a model with export layouts, a `Layout` line names the one on screen, or
  `assembled`.
- When the app shows a failure, it follows, with the lines of your libraries
  that raised it:

    ```text
    Error on screen: A fillet or chamfer failed, often because its radius is too large for the edge. (ValueError: Failed creating a fillet with radius of 6, ...)
                     at tslot_hook/tslot_hook.py:374 in create: fillet(v_tip, radius=r_tip)
    ```

    A model that cannot be read or imported shows its error the same way.
    Reference geometry that fails beside a part that built is a
    `Warning on screen`; an export layout that fails is an error. There is none
    of either while the app is still building, or once the values have changed
    and are not yet built.

- When a face or edge is selected in the 3D viewport, a `Selected in viewport:`
  section follows with its part (and `(reference)` for reference geometry),
  topology kind and index, surface or curve type, exact dimensions (area/length,
  diameter/radius, curvature, arc angle), center, orientation (normal, axis, or
  direction), endpoints for open edges, and bounding box:

    ```text
    Selected in viewport:
      face #4 on "Bracket" — planar face, area 480 mm²
        center (0, 12, 20) mm, normal (0, 0, 1)
        bounds X -12 to 12 (24 mm), Y 0 to 24 (24 mm), Z 20 to 20 (0 mm)
    ```

    Omitted when nothing is selected; cleared when the model rebuilds, switches
    layouts, or changes.

- Every value on screen comes next, before the parameters and their defaults.
- With `--json` they are in `current`: `preset`, `changed`, `layout` for a model
  with export layouts (empty for the assembled parts), `selection` (a list of
  selected faces or edges, which holds at most one for now and is left out when
  nothing is selected), and, after a failure, `error`. That has `stage` (`load`,
  `build`, `layout` or `reference`) and `message`, with `summary` and
  `traceback` when the app has them, and `trace`, as `check --json` has it, when
  the traceback names a place in one of your libraries.

Exits `0`, `1` when the item could not be read in full or its values not
evaluated (its `Error` line says why; an error on screen alone is not one), or
`2` when there is no such item, preset or parameter, or the parameter does not
take that value.

---

### `export <id or file>`

Exports a parametric model, component, or plain script to STL, STEP, or 3MF
using the worker's export pipeline and `export_filename(params)` naming when
defined:

- **`--preset KEY`**: export the named preset instead of Base.
- **`--current`**: export [the open model](#the-open-model---current), with the
  preset and values on screen. Values not saved count as changed ones do under
  `--with`, for the file's name too.
- **`--all-presets`**: export Base and every other preset, the library's and the
  user's (colliding stems are disambiguated with `_<preset_key>`).
- **`--with PATH=VALUE`** (repeatable): export with a value changed, on top of
  `--preset`, `--current` or Base, as [`show --with`](#show-id-or-file) takes
  it. Not with `--all-presets`. When `export_filename(params)` gives the name
  these values would have had anyway, or the model has none, the changed values
  are added to it (`tray_width_40.stl`), so the usual export is not replaced.
- **`--layout KEY`**: the
  [export layout](MODEL_CONTRACT.md#51-export-layouts-export_layout) to export,
  or `assembled` for the parts as `create` returns them. Without it, a model
  that has layouts is exported in the one on screen with `--current`, and else
  in its first one, which a note on `stderr` names. The first layout has the
  plain file name, any other adds its key (`clamp_mill_back.stl`), and the
  assembled parts of such a model add `_assembled`.
- **`--part NAME`** (repeatable): export only the parts with these names, which
  `check` and `measure` list. A name the layout does not have exits `1` and
  prints those it has. A `Compound` is one part here, with its children in it.
- **`--separate`**: write one file for each part, named after the export and the
  part (`clamp_jaw.stl`). Parts whose names give the same file name are numbered
  (`clamp_clip.stl`, `clamp_clip_2.stl`). Like any other export, they replace
  files of the same name.
- **`--format stl|step|3mf`** (repeatable, default `stl`): formats to write; the
  model is built once per preset and reused across formats.
- **`--quality draft|standard|fine`** (default `standard`): tessellation quality
  for STL and 3MF exports.
- **`--out DIR`**: destination directory. Without it, files go to the export
  folder set in SliderCAD (`export_dir` in its `config.json`), or to
  `<library_root>/exports/` when there is none, as in CI.

```bash
slidercad-cli export my-lib/clamp --layout print_flat --part Jaw --separate --format 3mf
```

Prints each written file path to `stdout`, and a note to `stderr` for each
preset exported with the user's changes to it. Exit codes: `0` on success, `1`
on preset/build/layout/export error (specs and unknown presets fail), `2` on
invalid arguments, an unknown layout or missing `build123d`. An error raised by
the model's code is followed on `stderr` by where it was raised, as in `check`.

---

### `preview <id or file>`

Draws a model as a PNG of six views, to see whether it is the right part. They
are orthographic, at one shared scale:

| Top row    | `iso`: from the front right, above      | `front`: across X and Z | `right`: across Y and Z   |
| ---------- | --------------------------------------- | ----------------------- | ------------------------- |
| Bottom row | `below`: from the back left, underneath | `top`: across X and Y   | `section`: cut through it |

Each view is labelled with its name and the part's size along its axes, unless
the image is too small for text. The views are framed on the printable part:
reference geometry around it makes it at most 1.6 times smaller, and the rest
runs off the edge.

In the section, everything on the viewer's side of a plane is removed. Where the
plane runs through a solid, the face it cuts is filled flat in a light tint of
the part's colour and outlined, so walls and floors show their thickness. Any
other surface there is something seen beyond the plane.

Two kinds of line help to place the part:

- **The print bed**: a thin grey line at `Z = 0`, behind the part, in `front`,
  `right` and sections across X and Y.
- **Where each section cuts**: a dashed red line, in `top` for a cut across X or
  Y, and in `front` and `right` for one across Z.

- **`--preset KEY`**: preview the named preset instead of Base.
- **`--current`**: draw [the open model](#the-open-model---current), with the
  preset and values on screen. The last line names the preset.
- **`--with PATH=VALUE`** (repeatable): change a value on top of `--preset`,
  `--current` or Base, as [`show`](#show-id-or-file) does. Nothing is saved. A
  parameter or value the model does not take exits `2`.
- **`--layout KEY`**: draw this
  [export layout](MODEL_CONTRACT.md#51-export-layouts-export_layout), without
  the reference geometry, or `assembled`. Without it, that is the one on screen
  with `--current`, and else the assembled parts. An unknown one exits `2`.
- **`--section AXIS[=MM]`** (default: `y`, through the middle of the largest
  part): cut across `x`, `y` or `z`, at a position in mm, such as
  `--section z=2`. Across X is seen from the right, Y from the front and Z from
  above. A position outside the part is an error that says the part's range.
  Repeat it for a view of each cut; the model is built only once.
- **`--views VIEWS`** (default: all six): draw only these, in this order, from
  `iso,front,right,below,top,section`, separated by commas. Fewer views are
  larger: one fills the image, two or three share a row, and four make two rows
  of two. More are in rows of three. `--section` needs `section` among them.
- **`--focus X,Y,Z`** with **`--radius MM`**: zoom in, with that point in the
  middle of every view and at least the radius around it in sight. The labels
  still give the size of the whole part. Where X is negative, write it with an
  equals sign, as `--focus=-10,0,5`. `--section` cuts where it says, so give it
  a position near the point.
- **`--out FILE.png`**: destination PNG path (default:
  `<temp>/slidercad-preview/<stem>.png`, outside every library). The name also
  holds the preset's key and what unsaved values on screen, `--with`,
  `--layout`, `--section`, `--views`, `--focus` and `--no-reference` ask for, so
  that each picture can be compared with the plain one.
- **`--size PX`** (default `1536`, range `192`–`4096`): image width in pixels.
  The height follows from the number of views, and is two thirds of it for all
  six.
- **`--no-reference`**: omit `reference` / `show_reference()` context geometry,
  which is otherwise drawn in the colour and opacity the app uses. Reference
  geometry that is only lines is drawn as grey lines.
- **`--json`**: print one JSON object in place of the text.

Prints to `stdout` the PNG path, view layout, scale (`px/mm`), what `--focus`
frames and each section plane, then what `check`, without `--print`, says of the
geometry: its size, volume, parts, build time and bounds, and a `warning:` line
for each thing that looks wrong, such as solids that do not join. Geometry that
is not valid is drawn too, with that as a warning. Last come the size and place
of the reference geometry, if any is drawn, whether the preset is the user's or
has their changes, and the export layout, if one is drawn.

```text
/tmp/slidercad-preview/tslot_hook.png
views: iso, front, right; below, top, section (top row; bottom row)
scale: 5.67 px/mm
section: across Y at 14.24 mm, seen from the front
40.0 x 62.5 x 14.0 mm, 9.4 cm³, 2 parts, built in 0.6 s
bounds: X 0.00 to 40.00, Y -17.00 to 45.47, Z 0.00 to 14.00
Utility Hook: 40.0 x 34.0 x 14.0 mm at X 0.00 to 40.00, Y -17.00 to 17.00, Z 0.00 to 14.00
Quarter-Turn Lug Insert: 16.1 x 20.5 x 7.6 mm at X 0.00 to 16.06, Y 25.00 to 45.47, Z 0.00 to 7.63
```

With `--section x=0 --section z=2.5 --json`, for a 20 mm cube with reference
geometry (lists shortened):

```json
{
	"path": "/tmp/slidercad-preview/box_sec_x_0_sec_z_2.5.png",
	"views": [
		["iso", "front", "right"],
		["below", "top", "section(x=0)"],
		["section(z=2.5)"]
	],
	"scale": 13.0154,
	"focus": null,
	"sections": [
		{ "axis": "x", "at": 0.0, "seen_from": "right" },
		{ "axis": "z", "at": 2.5, "seen_from": "top" }
	],
	"bounds": {
		"size": [20.0, 20.0, 20.0],
		"min": [-10.0, -10.0, 0.0],
		"max": [10.0, 10.0, 20.0]
	},
	"geometry": {
		"size": [20.0, 20.0, 20.0],
		"min": [-10.0, -10.0, 0.0],
		"max": [10.0, 10.0, 20.0],
		"volume": 8000.0,
		"solids": 1,
		"on_bed": true,
		"parts": []
	},
	"warnings": [],
	"reference": {
		"size": [10.0, 10.0, 10.0],
		"min": [-5.0, -30.0, 0.0],
		"max": [5.0, -20.0, 10.0],
		"parts": 1
	},
	"built_seconds": 0.012,
	"preset": { "key": "base", "origin": null }
}
```

- `views`: the image's tiles, row by row. A single section is `section`.
- `scale`: pixels per mm, the same in every view.
- `focus`: `{"point": [x, y, z], "radius": mm}`, or `null` without `--focus`.
- `sections`: the planes drawn, in order; empty when `--views` leaves `section`
  out.
- `geometry`: as in `check --json`, in mm and mm³, or `null` when the geometry
  is not valid. `bounds` is there either way.
- `warnings`: `{"code", "message"}` for each, with `check`'s codes, such as
  `multiple-solids` and `off-the-bed`, or `geometry-error`.
- `reference`: `null` when no reference geometry is drawn.
- `preset.origin`: `user preset`, `with user changes` or `null`.
- `layout`: the key of the export layout drawn. It is left out for the assembled
  parts.

Exit codes: `0` on success, warnings included, `1` on preset/build error, `2` on
invalid arguments or missing `build123d`. An error raised by the model's code is
followed on `stderr` by where it was raised, as in `check`.

---

### `measure <id or file>`

Measures what a model builds from its exact geometry, not from a mesh or a
picture: how far apart its parts are, where they overlap, how much of them lies
on the print bed, and how wide its holes are. It also lists what will not print
well, which is found on a fine mesh and is within about 0.02 mm.

- **`--preset KEY`**: measure the named preset instead of Base.
- **`--with PATH=VALUE`** (repeatable): change a value on top of `--preset`,
  `--current` or Base, as [`show --with`](#show-id-or-file) takes it. Nothing is
  saved.
- **`--current`**, in place of an ID or file: measure the model that is open in
  the SliderCAD desktop app, with its preset and the values on screen. Not with
  `--preset`.
- **`--layout KEY`**: measure this
  [export layout](MODEL_CONTRACT.md#51-export-layouts-export_layout), as it is
  arranged and without the reference geometry, or `assembled`. Without it, that
  is the one on screen with `--current`, and else the assembled parts, which is
  where to look for clearances. An unknown one exits `2`.
- **`--holes`**: also list every cylindrical face.

```text
Phone Stand (my-library/phone_stand)
preset: wide with gap=0.3

TOTAL
  60.3 x 20.0 x 10.0 mm at X 0.00 to 60.30, Y 0.00 to 20.00, Z 0.00 to 10.00
  2 solids, volume 11874.34 mm³, area 4500.53 mm², 1187.43 mm² on the bed

PARTS
  Base: 40.0 x 20.0 x 10.0 mm at X 0.00 to 40.00, Y 0.00 to 20.00, Z 0.00 to 10.00
      1 solid, volume 7874.34 mm³, area 2900.53 mm², 787.43 mm² on the bed
      center of mass (20.160, 10.000, 5.000)
  ...

CLEARANCES
  Base / Arm: 0.3000 mm apart
  Base / Phone (reference): touching
  Arm / Phone (reference): overlapping by 12.0000 mm³, 2.0 x 2.0 x 3.0 mm at X 41.00 to 43.00, Y 4.00 to 6.00, Z 7.00 to 10.00

CYLINDRICAL FACES
  Base: concave, diameter 4.000 mm, depth 10.000 mm, 360.0°, axis (0.000, 0.000, 1.000), center (10.000, 10.000, 5.000)

PRINTING
  Arm: wall 0.60 mm thick at X 44.00 to 44.60, Y 0.00 to 20.00, Z 2.00 to 10.00

warning: 'Arm' has a wall 0.60 mm thick at X 44.00 to 44.60, Y 0.00 to 20.00, Z 2.00 to 10.00: a wall under 0.9 mm prints badly
```

- **Parts**: the size and place, number of solids, volume, surface area and
  center of mass of each, and the area of its flat faces that lie on the bed,
  within 0.01 mm of Z = 0 and facing down. A part that only touches the bed
  along a line or at a point, as a ball does, is on the bed with an area of 0.
  `TOTAL` adds up several parts. A second part named `pin` is `pin_2`.
- **Clearances**: the shortest distance between every two printable parts, and
  between each of them and each piece of reference geometry (`reference` or
  `show_reference()`). Parts within 0.0001 mm are _touching_. Parts that share a
  volume are _overlapping_, also when one is wholly inside the other, with that
  volume and the box around it. A line or face of reference geometry has no
  volume to share, so inside a part it is _touching_.
- **Cylindrical faces**: _concave_ is a hole or an inner fillet, and _convex_ a
  pin or a rounded edge. The degrees tell them apart: a full hole is 360°, and a
  rounded square corner 90°. A hole that other geometry cuts through can be
  several faces. The depth is along the axis, and the center is halfway.
- **Printing**: every thin wall, overhang and long bridge, with its size and
  place, as [`check --print`](#--print) finds them, or why the model was not
  judged. To judge a model with export layouts, name an arranged one with
  `--layout`.
- A `warning:` line follows for each thing that `check --print` would warn about
  in the geometry, and when the reference geometry fails to build. The parts are
  measured all the same.

#### `measure --json` Schema

In mm, mm² and mm³:

```json
{
	"version": 1,
	"id": "my-library/phone_stand",
	"name": "Phone Stand",
	"path": "/path/to/my_library/phone_stand/phone_stand.py",
	"preset": "wide",
	"origin": "",
	"with": ["gap=0.3"],
	"totals": {
		"bounds": {
			"size": [60.3, 20.0, 10.0],
			"min": [0.0, 0.0, 0.0],
			"max": [60.3, 20.0, 10.0]
		},
		"solids": 2,
		"volume": 11874.336294,
		"area": 4500.530965,
		"bed_contact_area": 1187.433629,
		"on_bed": true
	},
	"parts": [
		{
			"name": "Base",
			"bounds": {
				"size": [40.0, 20.0, 10.0],
				"min": [0.0, 0.0, 0.0],
				"max": [40.0, 20.0, 10.0]
			},
			"solids": 1,
			"volume": 7874.336294,
			"area": 2900.530965,
			"center_of_mass": [20.159585, 10.0, 5.0],
			"bed_contact_area": 787.433629,
			"on_bed": true
		}
	],
	"pairs": [
		{
			"kind": "part-part",
			"a": "Base",
			"b": "Arm",
			"status": "separated",
			"distance": 0.3,
			"intersection_volume": 0.0
		},
		{
			"kind": "part-reference",
			"a": "Arm",
			"b": "Phone",
			"status": "overlapping",
			"distance": 0.0,
			"intersection_volume": 12.0,
			"overlap_bounds": {
				"size": [2.0, 2.0, 3.0],
				"min": [41.0, 4.0, 7.0],
				"max": [43.0, 6.0, 10.0]
			}
		}
	],
	"holes": [
		{
			"part": "Base",
			"kind": "concave",
			"diameter": 4.0,
			"depth": 10.0,
			"arc_degrees": 360.0,
			"axis": [0.0, 0.0, 1.0],
			"center": [10.0, 10.0, 5.0]
		}
	],
	"printing": {
		"judged": true,
		"limits": { "min_wall": 0.9, "max_overhang": 45.0, "max_bridge": 10.0 },
		"findings": [
			{
				"code": "thin-wall",
				"part": "Arm",
				"size": 0.6,
				"bounds": {
					"size": [0.6, 20.0, 8.0],
					"min": [44.0, 0.0, 2.0],
					"max": [44.6, 20.0, 10.0]
				}
			}
		]
	},
	"warnings": [
		{
			"code": "thin-wall",
			"message": "'Arm' has a wall 0.60 mm thick at X 44.00 to 44.60, Y 0.00 to 20.00, Z 2.00 to 10.00: a wall under 0.9 mm prints badly"
		}
	]
}
```

- `with` holds the values changed from the preset: with `--current`, those on
  screen that are not saved, then those of `--with`. `origin` is `user preset`,
  `with user changes`, or empty for the library's own.
- `layout` is the key of the export layout measured, and left out for the
  assembled parts.
- `center_of_mass` is `null` for a part without solids.
- A pair's `status` is `separated`, `touching`, `overlapping` or `error`. With
  `error`, the reason is in `error` and there are no measurements.
  `overlap_bounds` is there only for `overlapping`.
- `holes` is there only with `--holes`. An `axis` is a unit vector whose first
  component that is not zero is positive.
- `printing.judged` is `true` with no `findings` when nothing was found, and
  `false` when the model was not judged, with why in `reason`. Parts whose walls
  alone were not judged are named in `walls_not_judged`, which is otherwise left
  out. `limits` are in mm, and `max_overhang` in degrees from upright.
- A finding's `code` is `thin-wall`, `overhang` or `long-bridge`. Its `size` is
  the thickness of the wall, how far the overhang reaches from what holds it
  (`null` when nothing does), or the length of the bridge. An `overhang` also
  has an `angle`, in degrees from upright: 90 is flat.
- `warnings` are each a `code` and a `message`. `reference_error` is there only
  when the reference geometry failed to build, and says why and where.

Exit codes: `0` on success, warnings, overlaps and failed reference geometry
included; `1` when the preset, the build or its geometry fails (also for a spec,
or with `--current` while the app has no values for the model); `2` on invalid
arguments, `--current` with nothing open, or missing `build123d`. An error
raised by the model's code is followed on `stderr` by where it was raised, as in
`check`.

---

### `benchmark <id or file>`

Times what SliderCAD does when a model opens and when its values change, with
the app's own worker code and nothing written to disk. Use it to see which part
of a model makes it slow, and what the app can
[use again after an edit](MODEL_CONTRACT.md#52-what-is-reused-between-edits).

- **`--preset KEY`** and **`--with PATH=VALUE`** (repeatable): the values to
  open the model with, as `measure` takes them.
- **`--vary PATH=VALUES`** (repeatable): then build once for each of `VALUES`,
  all in one session. `6,7,8` is a list, and `36:60:0.5` every 0.5 from 36 to 60
  (at most 1000 values). Other values stay as the model opened. Without it, only
  opening the model is timed. A long range shows whether memory levels off.
- **`--no-reuse`**: clear all caches before each edit so every build, including
  repeated values, builds and meshes everything from scratch.

```text
Hook (my-library/hook)

times in ms      parts shown     total     parts  reference   meshing  components  meshes  sent KB MB used
open                    1639      2974      1394       1178       309         0/2     0/3      517     425
reach=36                 375       400       242         19       126         2/2     2/3      187     422
reach=40                 418       418       252         19       141         2/2     2/3      186     423

2 edits: median 409 ms, 90% within 418 ms, slowest 418 ms; parts shown after 396 ms (median)
memory: 423 MB halfway, 423 MB at the end
```

- **Parts shown** is when the printable parts are ready. Reference geometry that
  is slow to build comes after them, and **total** has it too.
- **Parts**, **reference** and **meshing** are what the total is made up of.
- **Components** and **meshes** are how many were used again, out of how many
  there were. A component is the `create` function of an imported
  `__role__ = "component"` module that takes at least 15 ms.
- **Sent** is the size of the answer to the app, which leaves out the meshes the
  app already has.
- **MB used** is the memory of the whole process, where the system tells it
  (only on Linux). Python, `build123d` and OpenCascade alone take most of it.
- An edit that was built before in the session is marked `cached`, and is left
  out of the summary. A build whose `create` or `reference` fails is reported as
  failed, left out of the summary, and exits with code `1`.

It cannot time what happens in the app's window: sending the answer there,
reading it, and drawing the 3D view. For those, click the build time in the
app's status bar.

`--json` prints an object with `version`, `id`, `name`, `preset`, `with`,
`reuse`, the `builds` in order, and their `summary` (`null` without edits). A
build has the numbers above as `edit`, `parts_shown_ms`, `total_ms`, `parts_ms`,
`reference_ms`, `mesh_ms`, `components_reused`, `components_built`,
`meshes_reused`, `meshes_built`, `sent_bytes`, `cached` and `memory_mb` (`null`
where it is not known), and `cache_mb`, how much is kept to be used again as the
worker counts it against its limits. A build that failed has only its `edit` and
`error`.

Exit codes: `0` on success; `1` when the preset or one of the builds fails; `2`
on invalid arguments or missing `build123d`.

---

### `preset save <id or file> <key>`

Saves values as the preset `<key>` of a model, component or spec: a new one, or
one that is there. It writes the file as the app does, so SliderCAD shows the
preset at once.

```bash
slidercad-cli preset save my-lib/box desk --with width=55 --with tab=heavy
slidercad-cli preset save my-lib/box desk --with height=35
slidercad-cli preset save my-lib/box desk --label "My Desk"
slidercad-cli preset save --current desk
```

- **The values** start from `--from PRESET`, or with `--current` from what is on
  screen. Otherwise they start from the preset itself when it is there, so a
  save changes only what `--with` names, and from the model's defaults when it
  is new. `--from base` sets a preset back to Base.
- **`--with PATH=VALUE`** (repeatable) changes one of them, as
  [`show --with`](#show-id-or-file) takes it. `PATH=KEY` picks the preset of a
  component or spec group.
- **`--label TEXT`** and **`--description TEXT`** are kept when left out. The
  label of a new preset is made from its key: `my_desk` is _My Desk_.
- **`--scope library|user`** saves in the library's presets file, or with the
  user's own presets. By default a preset stays with the user's when they have
  it or changes to it, and any other goes where SliderCAD puts new ones (the
  `New presets:` of `show`): that is the user's for a read-only library, and the
  library's for a `--library` folder, which has no user presets.

In the user's presets, a key that the library has holds the user's changes to
that library preset, and `base` their changes to the model's defaults. Changes
that no longer change anything are dropped. Saving a library preset with
`--scope library` takes in the user's changes to it. To change the defaults
themselves, use [`defaults update`](#defaults-update-id-or-file).

Only values that differ are stored, except in a spec, whose own presets have to
set every required field. When the values change, the preset's verification goes
back to `unverified` and keeps its note. Keys that SliderCAD does not know are
left in the file.

```text
Created preset desk, "Desk", of my-lib/box
  File:        /home/me/.config/slidercad/presets/my-lib/box--1f0c2a3b.json (your own presets)
  Values:      tab = heavy, width = 55
```

#### What is not saved

`preset save` and `defaults update` write nothing at all when:

- A parameter the app shows, or one that `--with` names, is past its limits, or
  its `min` is above its `max`. Limits that the model works out count too.
- A spec group is on a preset that the model's `compatible=` rules out.
- The model's own code refuses the values, or a function for a limit,
  `compatible=` or `preset=` fails.
- The file is not in one of the user's libraries: those in SliderCAD, and
  `--library` folders. A link to a file elsewhere does not count.
- The library is read-only, unless the preset goes with the user's own.
- It is a helper, a plain script or a file with a syntax error.
- The presets file cannot be read. It is left as it is.
- For a new preset, another one has its key or label.

#### `preset save --json`

```json
{
	"version": 1,
	"ok": true,
	"id": "my-lib/box",
	"action": "created",
	"key": "desk",
	"scope": "user",
	"path": "/home/me/.config/slidercad/presets/my-lib/box--1f0c2a3b.json",
	"label": "Desk",
	"description": "",
	"component_presets": { "tab": "heavy" },
	"params": { "width": 55 },
	"verification_reset": false
}
```

`action` is `created`, `updated`, `cleared` (the user's changes were dropped) or
`unchanged`. `component_presets` and `params` are what is stored. A refusal that
exits `1` has `"ok": false` and an `error`. For values that do not suit the
model it also has `violations`, each with a `path`, a `code` (`past-limit`,
`inverted-limits`, `incompatible-spec-preset` or `dynamic-error`) and a
`message`, and the `value` and its `min` or `max` where there are any. An error
in the model's code has a `trace`, as in `check --json`.

Exit codes: `0` on success, also when nothing had to change; `1` when the save
is refused; `2` on invalid arguments, an item, preset or `--with` that does not
exist, a file outside the user's libraries, `--current` with nothing open, or
when there is nothing to write presets with.

---

### `defaults update <id or file>`

Makes values the defaults of a model or component, by editing its Params class
as **Update Defaults** does in the app
([`MODEL_CONTRACT.md`](MODEL_CONTRACT.md#7-safe-source-default-updates-update-defaults)).

```bash
slidercad-cli defaults update my-lib/box --with width=55 --dry-run
slidercad-cli defaults update my-lib/box --from desk
```

- **The values** are the model's defaults with those of `--from PRESET` and each
  `--with PATH=VALUE` on top, or with `--current` those on screen. One of the
  three is needed.
- **`--dry-run`** shows what would change, and writes nothing.

```text
Updated the defaults of my-lib/box in /home/me/my-lib/box/box.py
  width: 40.0 -> 55.0
```

Values that cannot be edited safely, such as a default that is an expression,
are listed with the reason, and the rest are written. When none can be, it exits
`1`. Values are [checked](#what-is-not-saved) as for `preset save`. A spec has
no defaults, and a read-only library is never written to. Base's verification
goes back to `unverified` and keeps its note. If its presets file cannot be
changed, the defaults stay updated, with a warning on `stderr`.

`--json` has `version`, `ok`, `id`, `file` (in its library), `path`, `dry_run`,
`updated` (how many values were written), the `sha256` of the file,
`verification_reset`, and two lists: `changes`, each with `path`, `line`,
`old_value`, `new_value`, `old_literal` and `new_literal`, and `unsupported`,
each with `path`, `reason` and `reason_code`. Refusals are as for `preset save`,
and have these too once the file was looked at.

Exit codes: `0` on success, with `--dry-run` and when nothing had to change; `1`
when the update is refused; `2` on invalid arguments, as for `preset save`, or
without any new values.

---

### `doc <symbol>`

Shows what the installed `build123d` or `slidercad` says about one of its public
names: its signature, docstring and version, from the Python that SliderCAD
uses. It needs no library, and only reads: nothing it finds is called.

```bash
slidercad-cli doc Box
slidercad-cli doc Part.split
slidercad-cli doc slidercad.param --json
```

- **A plain name** is looked up in what `slidercad` exports, then in
  `build123d`. Dots reach into a class or module: `Vector.add`, `Mode.ADD`,
  `Plane.XY`.
- **`slidercad.` or `build123d.` in front** looks only in that package, and also
  reaches its modules, such as `build123d.topology`. The package's name alone
  lists what it exports.
- Names that start with `_`, and modules from outside the two packages (such as
  `build123d.sys`), are not found. A misspelt name gets the closest ones as
  suggestions.

```text
build123d.Vector.add (build123d 0.14.0)
method in build123d.geometry

add(self, vec: VectorLike) -> Vector

Mathematical addition function
```

The signature of a class is that of its `__init__`, without `self`. Overloads
follow it when there are any, which is where the arguments of `Location`,
`Plane` and `Vector` are. A default that has no form in code is shown as `...`.
Classes and modules end with their public members, the first 40 in text output,
and enums with all of theirs.

`--json` has:

| Key               | What it is                                                                 |
| ----------------- | -------------------------------------------------------------------------- |
| `version`         | `1`                                                                        |
| `symbol`          | The full name, such as `build123d.Part.split`                              |
| `package`         | `build123d` or `slidercad`                                                 |
| `package_version` | The installed version                                                      |
| `kind`            | `class`, `enum`, `function`, `method`, `property`, `module` or `value`     |
| `signature`       | Such as `(length: float, width: float, ...)`, or `null` when there is none |
| `docstring`       | Empty when there is none                                                   |
| `module`          | The module that defines it                                                 |
| `overloads`       | The signature of each overload. Left out when there are none               |
| `members`         | Every public member of a class, enum or module. Left out for anything else |
| `value`           | A constant, type alias or enum member as code. Left out for anything else  |

Exit codes: `0` on success, `2` when the name is not valid or not found, or when
it needs `build123d` and that is not installed.
