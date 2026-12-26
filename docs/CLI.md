# SliderCAD — Headless CLI

`slidercad_cli` runs SliderCAD's own discovery, schema, preset-resolution, and
build pipeline headlessly without launching the desktop app or a display server.

---

## Invocation

SliderCAD installs a `slidercad-cli` command, so no Python setup is needed:

```bash
slidercad-cli check <path>... [--json] [--preset KEY] [--no-build] [--strict] [--library DIR]...
slidercad-cli list [libraries|models|components|specs|helpers|scripts] [--in DIR] [--json | --markdown] [--library DIR]...
slidercad-cli show <id or file> [--preset KEY] [--with PATH=VALUE]... [--json] [--library DIR]...
slidercad-cli show --current [--with PATH=VALUE]... [--json] [--library DIR]...
slidercad-cli export <file> [--preset KEY | --all-presets] [--format stl|step|3mf]... [--quality draft|standard|fine] [--out DIR] [--library DIR]...
slidercad-cli preview <file> [--preset KEY] [--with PATH=VALUE]... [--section AXIS[=MM]] [--out FILE.png] [--size PX] [--no-reference] [--library DIR]...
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

Only the launcher can tell whether SliderCAD is running, so `show --current`
needs it.

Either way, the CLI sets `sys.dont_write_bytecode = True` and puts the bundled
`slidercad` package first on `sys.path` via
`slidercad_worker.bootstrap.ensure_bundled_sdk`, matching the app worker.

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

### `check <path>...`

Validates each model, component, spec, and helper under the given path(s). Each
file stops at its first error check:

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
   Multiple solids emit a warning (failing only with `--strict`).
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

#### Exit Codes

- `0`: all checks passed (`errors == 0`; warnings allowed unless `--strict`).
- `1`: one or more check errors (or, with `--strict`, warnings that are not
  about user presets).
- `2`: invalid arguments, missing path/`--library`, no models found, or missing
  `build123d` when building.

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
					"message": "[base] 84.0 x 84.0 x 46.8 mm, 1 solid(s)",
					"file": "gridfinity_bin/gridfinity_bin.py",
					"key": "base"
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
`path` (dotted parameter/group path) are included when applicable. `scope` is
`"user"` on a check of the user's presets, and left out otherwise.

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
  each in the form `--with` takes. Any `--with` goes on top of them.
- Every value on screen comes next, before the parameters and their defaults.
- With `--json` they are in `current`: `preset` and `changed`.
- When several SliderCAD windows are open, it is the one whose model or values
  changed last.
- It prints _SliderCAD is not running._ or _No model is open in SliderCAD._ and
  exits `2` when there is nothing to show.

Exits `0`, `1` when the item could not be read in full or its values not
evaluated (its `Error` line says why), or `2` when there is no such item, preset
or parameter, or the parameter does not take that value.

---

### `export <file>`

Exports a parametric model, component, or plain script to STL, STEP, or 3MF
using the worker's export pipeline and `export_filename(params)` naming when
defined:

- **`--preset KEY`**: export the named preset instead of Base.
- **`--all-presets`**: export Base and every other preset, the library's and the
  user's (colliding stems are disambiguated with `_<preset_key>`).
- **`--format stl|step|3mf`** (repeatable, default `stl`): formats to write; the
  model is built once per preset and reused across formats.
- **`--quality draft|standard|fine`** (default `standard`): tessellation quality
  for STL and 3MF exports.
- **`--out DIR`** (default `<library_root>/exports/`): destination directory.

Prints each written file path to `stdout`, and a note to `stderr` for each
preset exported with the user's changes to it. Exit codes: `0` on success, `1`
on preset/build/export error (specs and unknown presets fail), `2` on invalid
arguments or missing `build123d`.

---

### `preview <file>`

Draws a model as a PNG of six views, to see whether it is the right part. They
are orthographic, at one shared scale:

| Top row    | `iso`: from the front right, above      | `front`: across X and Z | `right`: across Y and Z    |
| ---------- | --------------------------------------- | ----------------------- | -------------------------- |
| Bottom row | `below`: from the back left, underneath | `top`: across X and Y   | `section`: cut through it  |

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
  Base, as [`show`](#show-id-or-file) does. Nothing is saved. A parameter or value
  the model does not take exits `2`.
- **`--section AXIS[=MM]`** (default: `y`, through the middle of the part): cut
  across `x`, `y` or `z`, at a position in mm, such as `--section z=2`. Across X
  is seen from the right, Y from the front and Z from above. A position outside
  the part is an error that says the part's range.
- **`--out FILE.png`**: destination PNG path (default:
  `<temp>/slidercad-preview/<stem>.png`, outside every library). The name also
  holds the preset's key and, with `--with`, a short code for those settings, so
  that both can be compared with the plain one.
- **`--size PX`** (default `1536`, range `192`–`4096`): image width in pixels.
  The height is two thirds of it.
- **`--no-reference`**: omit `preview_<stem>` / `show_reference()` context
  geometry, which is otherwise drawn in the colour and opacity the app uses.

Prints to `stdout` the PNG path, view layout, scale (`px/mm`) and section plane,
then what `check` says of the geometry: its size, volume and parts, and a
`warning:` line for each thing that looks wrong, such as solids that do not join.
Geometry that is not valid is drawn too, with that as a warning. Last comes
whether the preset is the user's or has their changes.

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
invalid arguments or missing `build123d`.
