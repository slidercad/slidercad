# SliderCAD — Headless CLI

`slidercad_cli` runs SliderCAD's own discovery, schema, preset-resolution, and
build pipeline headlessly without launching the desktop app or a display server.

---

## Invocation

SliderCAD installs a `slidercad-cli` command, so no Python setup is needed:

```bash
slidercad-cli check <id or path>... [--json] [--preset KEY] [--with PATH=VALUE]... [--no-build] [--sliders] [--strict] [--library DIR]...
slidercad-cli list [libraries|models|components|specs|helpers|scripts] [--in DIR] [--json | --markdown] [--library DIR]...
slidercad-cli show <id or file> [--preset KEY] [--with PATH=VALUE]... [--json] [--library DIR]...
slidercad-cli show --current [--with PATH=VALUE]... [--json] [--library DIR]...
slidercad-cli export <id or file> [--preset KEY | --all-presets] [--with PATH=VALUE]... [--format stl|step|3mf]... [--quality draft|standard|fine] [--out DIR] [--library DIR]...
slidercad-cli preview <id or file> [--preset KEY] [--with PATH=VALUE]... [--section AXIS[=MM]] [--out FILE.png] [--size PX] [--no-reference] [--library DIR]...
slidercad-cli measure <id or file> [--preset KEY] [--with PATH=VALUE]... [--holes] [--json] [--library DIR]...
slidercad-cli measure --current [--with PATH=VALUE]... [--holes] [--json] [--library DIR]...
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

Only the launcher can tell whether SliderCAD is running, so `show --current` and
`measure --current` need it.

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

### `check <id or path>...`

Validates each model, component, spec, and helper named, or under a folder
named. A file stops at its first failing step, except that every preset is
built, so one that fails does not hide the next:

1. **Classification**: parses AST via discovery (`parse_error`, near-miss
   diagnostics such as `entrypoint-misnamed`, `entrypoint-missing`, and
   `params-misnamed` fail). `__role__ = "helper"` modules are reported as
   skipped.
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
   time, followed by where each part is when there are several. Two things are
   warnings (failing only with `--strict`): a part made of several solids that
   do not join (`multiple-solids`), and a model, not a component, whose lowest
   point is not on the print bed at Z = 0 (`off-the-bed`).
5. **Preview** (skipped with `--no-build`): when `preview_<stem>` is defined,
   checks that Base preview geometry builds cleanly and has a non-zero bounding
   box.
6. **Dynamic limits**: when a model gives `min`, `max`, `when`, `compatible` or
   an Auto spec's `preset` a function, runs each one on the values of Base and
   every preset (also with `--no-build`). A function that raises, or a
   `min`/`max` that returns something other than a number, is a warning naming
   the preset, field and keyword.
7. **`export_filename`**: when defined, verifies that `export_filename(params)`
   returns a lowercase `snake_case` stem without whitespace, path separators, or
   `.stl`/`.step`/`.stp`/`.3mf` extensions for every checked preset.
8. **Specs**: checks that `--preset base` is rejected, every preset coerces into
   `<Stem>Params`, and no geometry is built.
9. **Plain scripts**: executes captured `show()` / `show_reference()` or
   top-level geometry and checks validity, bounding box, and solids
   (`script (no sliders)`).
10. **User presets**: checks the user's own presets, and their changes to the
    library's, in the same way. Their lines start with `user presets:`. The
    steps above check the library as it ships, without anything of the user's.

Problems in user presets are only warnings, and `--strict` does not count them,
so what a user has saved never fails a library's check. With `--preset KEY`,
that preset is what is being checked, and its problems count like any other.

#### Trying values

**`--with PATH=VALUE`** (repeatable) checks one set of values that no preset
holds: `--preset KEY`, or Base without it, with each value changed as
[`show --with`](#show-id-or-file) takes it. It runs the steps that
`--preset KEY` runs, on those values only, and nothing is saved. A value past
the parameter's `min` or `max` is built, with a warning (`past-limit`).

```text
  FAIL  [base with width=5, radius=8] A fillet or chamfer failed, ...
          at rangefail/rangefail.py:15 in create_rangefail: fillet(p.edges().filter_by(Axis.Z), params.radius)
```

It needs exactly one model or component. Like the rest of `check`, it uses the
library's presets as they ship, without the user's changes, unless `KEY` is a
preset only the user has. A setting the model does not take exits `2`. `key` in
`--json` stays the preset's.

#### Where an error happened

When a model's code raises, on import, in a build, in `preview_<stem>` or in
`export_filename`, the lines of your libraries that it came through follow the
message, innermost first. SliderCAD's, `build123d`'s and Python's own frames are
left out.

```text
  FAIL  [base] TypeError: Cylinder.__init__() got an unexpected keyword argument 'heigth'. Did you mean 'height'?
          at nameerr/nameerr.py:5 in _boss: return part + Cylinder(r, heigth=5)
          from nameerr/nameerr.py:9 in create_nameerr: return _boss(b, 2)
```

Presets that fail with the same message at the same place share one line,
`[base, wide, tall] ...`.

#### `--sliders`

The steps above build only presets, so a slider that breaks the part at one end
passes them. `--sliders` also moves each control of every model and component,
one at a time, from a preset that built, and builds the result. It takes from a
few seconds to a few minutes for each model, building up to four at a time when
that is quicker, so run it once a model is ready. It cannot go with
`--no-build`.

```bash
slidercad-cli check my-lib/hook --sliders
```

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
| `slider-build-error` | error    | It fails to build or gives invalid geometry                                                                          |
| `slider-refused`     | warning  | The model's own code raises `ValueError` for the value                                                               |
| `slider-splits-part` | warning  | A part of a model becomes several solids that do not join                                                            |
| `slider-off-the-bed` | warning  | A model that was on the print bed no longer is                                                                       |
| `slider-no-effect`   | warning  | A control of a model changes nothing that is built, in any preset that shows it or with the controls beside it moved |

A refusal tells the user what is wrong, which is better than a broken part, but
a control that only offers values the model takes is better still: give `min` or
`max` a function of the other values, hide the field with `when`, or filter a
spec's presets with `compatible`. A control that changes nothing usually needs
`when`, or `bind=` or `hidden` when a parent model sets the value. Changing only
the export file name, reference geometry or a part's name or colour counts as a
change.

The components a model builds in have their own controls tried as part of the
model. On its own, a component may come in pieces that the model joins, or have
a value that only the model reads, so it gets only the first two codes.

Text output gives one line to tries that went wrong the same way, such as
`[sizing.a=0.0, sizing.a=50.0]`, and the last line says how much was tried and
which controls no preset shows. `--json` keeps an item for each try.

#### Exit Codes

- `0`: all checks passed (`errors == 0`; warnings allowed unless `--strict`).
- `1`: one or more check errors (or, with `--strict`, warnings that are not
  about user presets).
- `2`: invalid arguments, a target that is neither a path nor an ID, a missing
  `--library` folder, no models found, or missing `build123d` when building.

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
			"entrypoint": "create_gridfinity_bin",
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
otherwise. Each preset keeps its own item.

- `geometry`, on a `build` or `script` item, is in mm and mm³: the `size`, `min`
  and `max` corners of the whole result, its `volume`, how many `solids` it has,
  whether it is `on_bed`, its `build_seconds`, and `parts`, each with its
  `name`, box, `volume` and `solids`. A part of several solids also has
  `pieces`, the box of each.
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
  verification status, whose they are, the user's changes to them, and for a
  spec their values; and the components and specs it uses. The parameters of
  those are left to their own `show`.
- **Helpers**: the functions and classes they define, with their signatures.
- **`--json`**: the item as in `list`, with `readme`, `presets_file` (empty when
  there is none), `user_presets_file` and `new_presets_file` (paths that may not
  exist yet), `entrypoint`, `params_class`, `has_preview`, `tags`, `parameters`,
  `presets` and `links`, or for a helper `definitions`. A preset's `source` is
  `base`, `library` or `user`, and `user_layer` holds the user's changes to it.
  A parameter or link whose `min`, `max`, `when`, `compatible` or `preset` is a
  function lists those keywords in `dynamic` and omits the fixed keys.

**`--preset KEY`** and **`--with PATH=VALUE`** (repeatable) also show what a
model or component answers for one set of values, without building it or
changing any file: every value with its limits, what is not shown, the preset
each Auto stands for, and the spec presets that do not fit, with their reasons.

```bash
slidercad-cli show my-lib/latch --preset wide --with ear.width=6 --with screw=m5
```

- Values start from the preset, or Base without `--preset`. Each `--with` is
  then applied in order, as an edit in the app would be. Setting a value inside
  an optional group that is off turns the group on.
- `VALUE` is a number, text, `true` or `false`, or a JSON list. A component or
  spec group takes a preset key, any other group takes `{}` to turn it on, and
  anything optional takes `null` (for an Auto spec, back to Auto).
- With `--json` the answers are in `evaluated`: `preset`, `with` and `fields`,
  an entry for each field and group with its `path`, `type` and `shown`. A
  parameter adds `value`, `min`, `max` and, when it is outside them, `past`
  (`min` or `max`). A group adds `on`. A spec adds `preset`, `auto` and
  `incompatible` (reasons by preset key). A function that failed is in `errors`
  by keyword.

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
- When the app shows a failure, it follows, with the lines of your libraries
  that raised it:

    ```text
    Error on screen: A fillet or chamfer failed, often because its radius is too large for the edge. (ValueError: Failed creating a fillet with radius of 6, ...)
                     at tslot_hook/tslot_hook.py:374 in create_tslot_hook: fillet(v_tip, radius=r_tip)
    ```

    A model that cannot be read or imported shows its error the same way.
    Reference geometry that fails beside a part that built is a
    `Warning on screen`. There is none of either while the app is still
    building, or once the values have changed and are not yet built.

- Every value on screen comes next, before the parameters and their defaults.
- With `--json` they are in `current`: `preset`, `changed` and, after a failure,
  `error`. That has `stage` (`load`, `build` or `reference`) and `message`, with
  `summary` and `traceback` when the app has them, and `trace`, as
  `check --json` has it, when the traceback names a place in one of your
  libraries.
- When several SliderCAD windows are open, it is the one whose model or values
  changed last.
- It prints _SliderCAD is not running._ or _No model is open in SliderCAD._ and
  exits `2` when there is nothing to show.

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
- **`--all-presets`**: export Base and every other preset, the library's and the
  user's (colliding stems are disambiguated with `_<preset_key>`).
- **`--with PATH=VALUE`** (repeatable): export with a value changed, on top of
  `--preset` or Base, as [`show --with`](#show-id-or-file) takes it. Not with
  `--all-presets`. When `export_filename(params)` gives the name these values
  would have had anyway, or the model has none, the changed values are added to
  it (`tray_width_40.stl`), so the usual export is not replaced.
- **`--format stl|step|3mf`** (repeatable, default `stl`): formats to write; the
  model is built once per preset and reused across formats.
- **`--quality draft|standard|fine`** (default `standard`): tessellation quality
  for STL and 3MF exports.
- **`--out DIR`**: destination directory. Without it, files go to the export
  folder set in SliderCAD (`export_dir` in its `config.json`), or to
  `<library_root>/exports/` when there is none, as in CI.

Prints each written file path to `stdout`, and a note to `stderr` for each
preset exported with the user's changes to it. Exit codes: `0` on success, `1`
on preset/build/export error (specs and unknown presets fail), `2` on invalid
arguments or missing `build123d`. An error raised by the model's code is
followed on `stderr` by where it was raised, as in `check`.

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

- **`--preset KEY`**: preview the named preset instead of Base.
- **`--with PATH=VALUE`** (repeatable): change a value on top of `--preset` or
  Base, as [`show`](#show-id-or-file) does. Nothing is saved. A parameter or
  value the model does not take exits `2`.
- **`--section AXIS[=MM]`** (default: `y`, through the middle of the largest
  part): cut across `x`, `y` or `z`, at a position in mm, such as
  `--section z=2`. Across X is seen from the right, Y from the front and Z from
  above. A position outside the part is an error that says the part's range.
- **`--out FILE.png`**: destination PNG path (default:
  `<temp>/slidercad-preview/<stem>.png`, outside every library). The name also
  holds the preset's key and what `--with`, `--section` and `--no-reference` ask
  for, so that each picture can be compared with the plain one.
- **`--size PX`** (default `1536`, range `192`–`4096`): image width in pixels.
  The height is two thirds of it.
- **`--no-reference`**: omit `preview_<stem>` / `show_reference()` context
  geometry, which is otherwise drawn in the colour and opacity the app uses.
  Reference geometry that is only lines is drawn as grey lines.

Prints to `stdout` the PNG path, view layout, scale (`px/mm`) and section plane,
then what `check` says of the geometry: its size, volume and parts, and a
`warning:` line for each thing that looks wrong, such as solids that do not
join. Geometry that is not valid is drawn too, with that as a warning. Last
comes whether the preset is the user's or has their changes.

```text
/tmp/slidercad-preview/tslot_hook.png
views: iso, front, right; below, top, section (top row; bottom row)
scale: 5.67 px/mm
section: across Y at 14.24 mm, seen from the front
40.0 x 62.5 x 14.0 mm, 9.4 cm³, 2 parts
Utility Hook: 40.0 x 34.0 x 14.0 mm at X 0.00 to 40.00, Y -17.00 to 17.00, Z 0.00 to 14.00
Quarter-Turn Lug Insert: 16.1 x 20.5 x 7.6 mm at X 0.00 to 16.06, Y 25.00 to 45.47, Z 0.00 to 7.63
```

Exit codes: `0` on success, warnings included, `1` on preset/build error, `2` on
invalid arguments or missing `build123d`. An error raised by the model's code is
followed on `stderr` by where it was raised, as in `check`.

---

### `measure <id or file>`

Measures what a model builds from its exact geometry, not from a mesh or a
picture: how far apart its parts are, where they overlap, how much of them lies
on the print bed, and how wide its holes are.

- **`--preset KEY`**: measure the named preset instead of Base.
- **`--with PATH=VALUE`** (repeatable): change a value on top of `--preset`,
  `--current` or Base, as [`show --with`](#show-id-or-file) takes it. Nothing is
  saved.
- **`--current`**, in place of an ID or file: measure the model that is open in
  the SliderCAD desktop app, with its preset and the values on screen. Not with
  `--preset`.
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
```

- **Parts**: the size and place, number of solids, volume, surface area and
  center of mass of each, and the area of its flat faces that lie on the bed,
  within 0.01 mm of Z = 0 and facing down. A part that only touches the bed
  along a line or at a point, as a ball does, is on the bed with an area of 0.
  `TOTAL` adds up several parts. A second part named `pin` is `pin_2`.
- **Clearances**: the shortest distance between every two printable parts, and
  between each of them and each piece of reference geometry (`preview_<stem>` or
  `show_reference()`). Parts within 0.0001 mm are _touching_. Parts that share a
  volume are _overlapping_, also when one is wholly inside the other, with that
  volume and the box around it. A line or face of reference geometry has no
  volume to share, so inside a part it is _touching_.
- **Cylindrical faces**: _concave_ is a hole or an inner fillet, and _convex_ a
  pin or a rounded edge. The degrees tell them apart: a full hole is 360°, and a
  rounded square corner 90°. A hole that other geometry cuts through can be
  several faces. The depth is along the axis, and the center is halfway.
- A `warning:` line follows for each thing that `check` would warn about in the
  geometry, and when the reference geometry fails to build. The parts are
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
	"warnings": []
}
```

- `with` holds the values changed from the preset: with `--current`, those on
  screen that are not saved, then those of `--with`. `origin` is `user preset`,
  `with user changes`, or empty for the library's own.
- `center_of_mass` is `null` for a part without solids.
- A pair's `status` is `separated`, `touching`, `overlapping` or `error`. With
  `error`, the reason is in `error` and there are no measurements.
  `overlap_bounds` is there only for `overlapping`.
- `holes` is there only with `--holes`. An `axis` is a unit vector whose first
  component that is not zero is positive.
- `warnings` are each a `code` and a `message`. `reference_error` is there only
  when the reference geometry failed to build, and says why and where.

Exit codes: `0` on success, warnings, overlaps and failed reference geometry
included; `1` when the preset, the build or its geometry fails (also for a spec,
or with `--current` while the app has no values for the model); `2` on invalid
arguments, `--current` with nothing open, or missing `build123d`. An error
raised by the model's code is followed on `stderr` by where it was raised, as in
`check`.
