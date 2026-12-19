# SliderCAD — Headless CLI

`slidercad_cli` runs SliderCAD's own discovery, schema, preset-resolution, and
build pipeline headlessly without launching the desktop app or a display server.

---

## Invocation

SliderCAD installs a `slidercad-cli` command, so no Python setup is needed:

```bash
slidercad-cli check <path>... [--json] [--preset KEY] [--no-build] [--strict] [--library DIR]...
slidercad-cli info [<path>] [--json | --markdown] [--library DIR]...
slidercad-cli export <file> [--preset KEY | --all-presets] [--format stl|step|3mf]... [--quality draft|standard|fine] [--out DIR] [--library DIR]...
slidercad-cli preview <file> [--preset KEY] [--out FILE.png] [--size PX] [--no-reference] [--library DIR]...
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
- **Library presets only**: only `presets.json` (and `<stem>.presets.json` for
  standalone scripts) beside each model are validated or listed. Personal
  user-scope presets stored in SliderCAD's config directory are ignored.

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
   `slidercad.presets.validate_presets` (stale `params` keys, dangling
   `component_presets`, `"base"` on a spec, missing labels, invalid `preferred`,
   and warnings for `bind=`-overwritten fields or missing/generic `base.label`
   when a non-spec model defines presets). Also warns (`readme-heading`) about a
   `###` heading under `## Parameters` in the model's README that names no
   parameter, or several.
4. **Build** (skipped with `--no-build` and for specs): builds `Base` and every
   preset (or `--preset KEY`) through `resolve_preset`, requiring `is_valid`, at
   least one solid, positive volume (when exposed), and a non-zero bounding box.
   Multiple solids emit a warning (failing only with `--strict`).
5. **Preview** (skipped with `--no-build`): when `preview_<stem>` is defined,
   checks that Base preview geometry builds cleanly and has a non-zero bounding
   box.
6. **`export_filename`**: when defined, verifies that `export_filename(params)`
   returns a lowercase `snake_case` stem without whitespace, path separators, or
   `.stl`/`.step`/`.stp`/`.3mf` extensions for every checked preset.
7. **Specs**: checks that `--preset base` is rejected, every preset coerces into
   `<Stem>Params`, and no geometry is built.
8. **Plain scripts**: executes captured `show()` / `show_reference()` or
   top-level geometry and checks validity, bounding box, and solids
   (`script (no sliders)`).

#### Exit Codes

- `0`: all checks passed (`errors == 0`; warnings allowed unless `--strict`).
- `1`: one or more check errors (or warnings with `--strict`).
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
`path` (dotted parameter/group path) are included when applicable.

---

### `info [<path>]`

Inspects a file, a library folder, or (when `<path>` is omitted) all configured
libraries:

- **Default**: human-readable summary of libraries (`id`, `manifest_id`,
  `requires`, errors) and discovered models (`id`, `kind`, `tier`, `tags`,
  `presets`, `links`).
- **`--markdown`**: prints a `## Model Catalog` Markdown table plus
  `### Shared Components` and `### Shared Specs` sections.
- **`--json`**:

```json
{
	"version": 1,
	"libraries": [
		{
			"id": "demo",
			"name": "demo",
			"path": "/path/to/demo",
			"manifest_id": "",
			"source": "",
			"requires": [],
			"missing_requires": [],
			"manifest_error": "",
			"library_error": ""
		}
	],
	"models": [
		{
			"id": "demo/gridfinity_bin",
			"local_id": "gridfinity_bin",
			"name": "Gridfinity Bin",
			"file": "gridfinity_bin/gridfinity_bin.py",
			"path": "/path/to/demo/gridfinity_bin/gridfinity_bin.py",
			"library_id": "demo",
			"kind": "model",
			"tier": "tier3",
			"entrypoint": "create_gridfinity_bin",
			"params_class": "GridfinityBinParams",
			"has_preview": false,
			"description": "...",
			"parse_error": "",
			"tags": ["Bin", "Gridfinity", "Storage"],
			"preferred": "",
			"presets": [
				{
					"key": "base",
					"label": "...",
					"description": "...",
					"tags": [],
					"preferred": true
				}
			],
			"links": [
				{
					"group": "base",
					"component_id": "demo/components/gridfinity_base",
					"component_name": "Gridfinity Base",
					"role": "component",
					"local_id": "components/gridfinity_base",
					"rel_path": "components/gridfinity_base/gridfinity_base.py",
					"preset": ""
				}
			]
		}
	]
}
```

---

### `export <file>`

Exports a parametric model, component, or plain script to STL, STEP, or 3MF
using the worker's export pipeline and `export_filename(params)` naming when
defined:

- **`--preset KEY`**: export the named library preset instead of Base.
- **`--all-presets`**: export Base and every library preset in `presets.json`
  (colliding stems are disambiguated with `_<preset_key>`).
- **`--format stl|step|3mf`** (repeatable, default `stl`): formats to write; the
  model is built once per preset and reused across formats.
- **`--quality draft|standard|fine`** (default `standard`): tessellation quality
  for STL and 3MF exports.
- **`--out DIR`** (default `<library_root>/exports/`): destination directory.

Prints each written file path to `stdout`. Exit codes: `0` on success, `1` on
preset/build/export error (specs and unknown presets fail), `2` on invalid
arguments or missing `build123d`.

---

### `preview <file>`

Renders a 2×2 orthographic PNG contact sheet (`iso`, `front`, `top`, `right`) at
one shared scale with flat Lambert shading and B-Rep edges:

- **`--preset KEY`**: preview the named library preset instead of Base.
- **`--out FILE.png`**: destination PNG path (default:
  `<temp>/slidercad-preview/<stem>.png`, outside every library).
- **`--size PX`** (default `1024`, range `64`–`4096`): output square image size
  in pixels.
- **`--no-reference`**: omit `preview_<stem>` / `show_reference()` context
  geometry, which is otherwise drawn in the colour and opacity the app uses.

Prints the PNG path, view layout, scale (`px/mm`), and printable bounding box
(`dx x dy x dz mm`) to `stdout`. Exit codes: `0` on success, `1` on preset/build
error, `2` on invalid arguments or missing `build123d`.
