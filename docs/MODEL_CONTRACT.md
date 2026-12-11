# SliderCAD — Model & Library Contract

This document defines the open contract between `build123d` model repositories
and **SliderCAD**. Models may use plain Python `@dataclass` +
`dataclasses.field(metadata=...)` directly with zero imports, or use the
lightweight, zero-dependency, Apache-2.0 [`slidercad`](../python/) Python
package (bundled inside SliderCAD, auto-installed into SliderCAD's managed venv,
and available on PyPI via `pip install slidercad`).

---

## 1. Library Layout & Directory Discovery

A library is a directory registered in SliderCAD's `config.json`. During
discovery (`GET /models`):

**No directory name carries meaning.** A model's identity and role come from its
path and its own source, never from sitting in a folder called `models/` or
`components/`. Libraries are free to organise by domain (`gridfinity/bin.py`,
`gridfinity/clip.py`) or by type (`models/`, `components/`); both are fully
supported and neither is privileged.

- **The library root is added to `sys.path`**, so sibling packages are
  importable by their directory name:
  `from components.pull_tab import PullTabParams`,
  `from gridfinity.clip import ClipParams`. `components/` and domain folders
  need no `__init__.py` — they resolve as PEP 420 namespace packages. Module
  eviction and hot reload are scoped to the library root, so helpers and
  components at any depth reload on edit.
- **Roots are appended to `sys.path`, never prepended**, so the standard library
  and installed packages win any name collision. A root-level regular package
  (one with `__init__.py`) called `platform/` or `socket/` therefore cannot
  shadow the real module for the worker process; it is simply unreachable under
  that name, and discovery reports the clash. Folders without `__init__.py`
  cannot collide at all, since a namespace portion always loses to a real
  module. Only the active library's roots are on `sys.path` at any moment, so
  ordering between libraries never arises.
- **Always-skipped directories**: `.git/`, `.venv/`, `venv/`, `__pycache__/`,
  `node_modules/`, `.mypy_cache/`, `.pytest_cache/`, `.ruff_cache/`, `build/`,
  `dist/`, and any dot-prefixed directory. All of these are tool output or
  environments, never hand-authored models; **no directory name of the library's
  own carries meaning**, `utils/` included. A helper is excluded by declaring
  `__role__ = "helper"`, not by where it sits.
- **Tier 1 detection is module-level**: a script is only classified as a Tier 1
  script when importing it would run build123d — a module-level
  `build123d`/`ocp_vscode`/`ocp_viewer` import, or a module-level `show()` /
  `show_object()` call. Usage inside a function body does not count, because a
  Tier 1 script builds its geometry on import, which is how the worker executes
  one and captures its `show()` calls. A helper that imports build123d lazily
  inside its export functions is therefore never mistaken for a model.
- **Root-only skipped directories**: `exports/`, `tests/`, `test/`.
- **Skipped Python files**: files starting with `_`, named `setup.py`, or
  `test_*.py` files that look like Python unit test suites (importing
  `pytest`/`unittest` or defining `test_*`/`Test*`); maker models like
  `test_bracket.py` are still discovered.
- **Layout conventions** (conventions only, not requirements). The starter
  library's own shape is the recommended default:
    - `<model_name>/<model_name>.py` at the library root, with optional
      `presets.json` and `README.md` beside it. Models are what the library is
      for, so they sit where the user looks first; a wrapper such as `models/`
      is not wrong, but it adds a sidebar group that contains everything and
      distinguishes nothing.
    - `components/<component_name>/<component_name>.py`, or beside the models
      that embed them (`gridfinity/clip.py`). `components/` earns a root slot
      because its name appears in import statements, which makes it load-bearing
      in source rather than organisational. The starter library keeps specs in
      `specs/<spec_name>/<spec_name>.py` for the same reason. These are that
      library's choices: SliderCAD gives `components/`, `specs/` and every other
      folder name no meaning, and a library may group its files however suits
      it.
    - Nest further only when a group of models shares a vocabulary
      (`gridfinity/`), not to build a taxonomy up front. Any depth is supported.
    - A standalone script anywhere, with optional `<script_name>.presets.json`
      beside it.
    - When a file sits at `<name>/<name>.py`, the redundant `<name>` directory
      wrapper is collapsed from both the canonical ID and the sidebar tree.
- **Moved-import diagnosis**: when loading a model fails with
  `ModuleNotFoundError`, SliderCAD searches the library's import roots for a
  module whose final segment matches and appends where it now lives:
  `No module named 'components'. 'components.clip' is now at 'gridfinity.clip'; update the import.`
  Python reports only the deepest package it could find, so the file's own
  module-level import statements are read to recover the full path. Several
  matches are listed rather than guessed between, folder names that are not
  valid Python identifiers are never suggested, and an import that resolves
  outside the library (an installed package) produces no hint. The original
  error is preserved as the cause, so the traceback still points at the import
  line.
- **The one rule that follows a file**: if a file's name appears in an `import`
  statement, its folder is part of its name, so moving it means updating its
  importers. Role has nothing to do with it — a component nobody imports moves
  freely, and a model another model imports does not. Every folder on an import
  path must also be a valid Python identifier, while a model's own folders may
  be named anything, because models are loaded by path rather than imported.
- Non-CAD helper modules (no exact `create_<stem>` entrypoint and no
  `build123d`/`ocp_vscode`/`show` usage) are ignored during discovery wherever
  they live.

### 1.1 Cross-Library Namespaced Imports & `library.json`

Within a library, files import each other by plain top-level name
(`from components.pull_tab import ...`, or whatever the library's own folders
are called). A model may import components, specs or helpers from **another**
registered library using that library's namespace:

```python
from slidercad_models.components.pull_tab import PullTabParams, create_pull_tab
```

- **Default namespace**: Each registered library is exposed under its
  `library.json` `"id"` if present, or its sanitized registered library slug
  (`-` → `_`) otherwise.
- **Optional `library.json` at the library root**:
    ```json
    {
    	"id": "slidercad_models",
    	"source": "github.com/slidercad/models",
    	"requires": [
    		{
    			"id": "slidercad_models",
    			"source": "github.com/slidercad/models"
    		}
    	]
    }
    ```
    - `"id"` / `"source"` identify the provider library regardless of what its
      folder is named on disk. A folder whose `library.json` declares a
      `"source"` starts read-only when a user adds it to SliderCAD, since it was
      most likely downloaded.
    - `"requires"` is optional on consumer libraries; it supports
      consumer-scoped `"as"` aliases and surfaces an actionable error naming the
      missing dependency when an imported library is not registered in
      SliderCAD.
- **A library's own imports stay inside it.** Code loaded through a namespace
  resolves its plain imports in its own library first: a provider component that
  does `from specs.magnet_disc import ...` gets the provider's
  `specs.magnet_disc` (loaded as `slidercad_models.specs.magnet_disc`) when a
  consumer imports the component, at any depth and including imports made inside
  functions. A same-named folder in the importing library is never picked up
  instead. No top-level name is special; the rule applies to every folder and
  module a library has, however it is organised. The standard library and
  installed packages still win a name clash, as they do for the active library.
  `importlib.import_module()` calls are not redirected; use an `import`
  statement.
- **Standalone CLI execution (`python model.py`)**: Call
  `register_libraries(__file__)` from `slidercad` before local or cross-library
  imports (or set `SLIDERCAD_LIB_<ALIAS>=/path/to/lib`); it appends the active
  library root to `sys.path`, resolves `library.json` dependencies via env vars,
  SliderCAD's `config.json`, or sibling folders, and applies the same
  own-imports rule as the app.

---

## 2. Progressive Model Discovery

Every eligible `.py` file is inspected statically via Python's `ast` module
(UTF-8 / UTF-8 BOM via `utf-8-sig`). Nothing is executed during discovery. Each
discovered file is described by three independent fields:

| Field         | Answers                                       | Values                               | Source                                                                                             |
| ------------- | --------------------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------------------- |
| `parametric`  | Does it expose a parameter schema?            | `true`, `false`, or absent           | Derived from the AST                                                                               |
| `role`        | Is it standalone, embedded, or a shared spec? | `"model"` / `"component"` / `"spec"` | Declared via `__role__`; defaults to `"model"`. `"helper"` opts the file out of discovery entirely |
| `parse_error` | Is the file currently valid?                  | `""` or a diagnostic message         | Re-derived every discovery pass                                                                    |
| `diagnostics` | Is a name one step from being recognised?     | A list of naming hints (see 2.1.1)   | Derived from the AST                                                                               |

### 2.1 Parameter interface (`parametric`)

Naming is the contract: discovery never guesses. For a file whose stem is
`<stem>` (the file name without `.py`):

- the entrypoint is the function named exactly `create_<stem>`;
- the Params class is the class named `<Stem>Params`, compared
  **case-insensitively** after dropping underscores from the stem, so
  `tslot_profile.py` accepts `TslotProfileParams` and `TSlotProfileParams`, and
  `usbc_mount.py` accepts `USBCMountParams`, with no special case.
- A character a Python name cannot hold becomes an underscore, so
  `cable-clip.py` takes `create_cable_clip` and `CableClipParams`, and a stem
  that starts with a digit takes a `Model` prefix on the class (`1U Shelf.py`
  takes `create_1U_Shelf` and `Model1UShelfParams`).

Nothing else is an entrypoint or a Params class: not the last `create_*`
function, not `build`, `generate` or `create`, not the last or only `*Params`
class in the file, and not an annotation on the entrypoint's first argument.

| Tier                             | `parametric` | Criteria                                                                                                                          | Schema & Preview Behavior                                                                                                                                                                                                                                           |
| -------------------------------- | ------------ | --------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Tier 3 (Full Parametric)**     | `true`       | Defines `<Stem>Params` `@dataclass` + `create_<stem>(params)`                                                                     | Full structured UI form, `@default_preset`, presets, and safe source `update-defaults`.                                                                                                                                                                             |
| **Tier 2 (Function Parametric)** | `true`       | Defines `create_<stem>` with typed function parameters and no `<Stem>Params` class                                                | Auto-generated UI controls from function signature; presets work; `update-defaults` reports unsupported.                                                                                                                                                            |
| **Tier 1 (Arbitrary Script)**    | `false`      | No `create_<stem>`, but AST imports `build123d` / `ocp_vscode` / `ocp_viewer` or calls `show()` / `show_object()` at module level | `GET /models/<id>/schema` returns empty `fields: []` without executing the script. `POST /models/<id>/render` executes the script in a `show()`/`show_object()` capture context, falling back to top-level `Part`/`Compound`/`BuildPart`/`Solid`/`Sketch` bindings. |

Files that contain neither `create_<stem>` nor `build123d`/`ocp_vscode`/`show`
AST usage are ignored, unless they trip a naming hint below. A role of `"spec"`
needs a `@dataclass` named `<Stem>Params` (it is a `parse_error` otherwise) and
keeps the optional exact `create_<stem>`.

#### 2.1.1 Naming hints (`diagnostics`)

When a `model` or `component` file nearly follows the contract, discovery lists
it as a Tier 1 script and attaches structured hints, which the UI shows as a
banner above the parameters. Each hint is `{code, message, symbol, suggested}`:
a stable `code`, a sentence naming the fix, the name found in the file, and the
name it should have. Hints are produced only when the file imports `build123d`
(or uses it at module level), and never for a `spec` or a `helper`.

| `code`                | Raised when                                                                                                                       | Example message                                                                                                       |
| --------------------- | --------------------------------------------------------------------------------------------------------------------------------- | --------------------------------------------------------------------------------------------------------------------- |
| `entrypoint-misnamed` | A top-level `build`, `generate` or `create` exists and `create_<stem>` does not                                                   | Rename `build` to `create_my_bracket` to enable sliders.                                                              |
| `entrypoint-missing`  | `<Stem>Params` exists, `create_<stem>` does not, and none of those generic names exists                                           | Add `create_my_bracket(params)` to enable sliders: the file defines `MyBracketParams` but no function with that name. |
| `params-misnamed`     | No `<Stem>Params` exists, but a `*Param`/`*Params`/`*Parameters` class differs from it only by underscores, a plural, or one typo | Rename `MyBraketParams` to `MyBracketParams` so its fields become sliders.                                            |

Extra `create_*` functions (for example `create_fastener_cutout`) are ordinary
helpers and are never reported. The hints are plain data so a command-line check
can reuse them later.

### 2.2 Broken files keep their identity

A file under a watched library is syntactically broken for most of the time
someone is typing in it. A parse failure therefore sets `parse_error` and
**nothing else**: the file keeps the `parametric`, `role`, name and description
it had when it last parsed, and its row stays exactly where it was in the
library tree. Schema, render and export return HTTP `422` with the diagnostic
message rather than silently hiding the file.

`parametric` is **absent** only for a file that has never parsed successfully —
nothing has been observed about it, so no interface is claimed. Clients must
test `parametric === false` for "plain script", never `!parametric`.

### 2.3 Role (`__role__`)

```python
__role__ = "component"  # or "spec"; omit for "model", the default
```

- **Component (`"component"`)**: a reusable printable part intended to be
  embedded in other models via `group(...)` rather than built on its own.
- **Spec (`"spec"`)**: a shared parameter specification or physical standard
  (e.g. an extrusion profile, a rack standard, the size of a magnet). **Parents
  consume a spec's values (and may use its geometry only as a visual reference);
  parents embed a component's geometry into the printable solid.** A spec suits
  values that end users need to add to or correct for the parts they own; a
  fixed table users only choose from stays a lookup in a helper (see
  `docs/KEY_CONCEPTS.md`, _Spec, Helper, or Plain Parameters?_).
    - A spec shares definitions, not selections. Each linking `group(...)` picks
      its own preset, and a parent preset stores that choice as a key in
      `component_presets`, so editing a spec preset's values reaches every
      parent preset that names it, while choosing a different spec preset in one
      model changes only that model.
    - A spec file must define a `@dataclass`-decorated `<Stem>Params` class.
    - A spec may be **data-only** (no `create_<stem>` entrypoint — SliderCAD
      still provides full schema, presets, and linked `group(...)` preset
      pickers, while `/render` and `/export` are skipped) **or renderable**
      (defines an exact `create_<stem>(params)` entrypoint, e.g. to
      preview/print a calibration profile). Only an exact `create_<stem>` match
      counts as an entrypoint for `"spec"`.
    - When linked in a parent via `group(SpecParams)` without `show=` or
      `hide=`, a spec's child fields default to hidden so the parent renders a
      compact preset picker (open the spec directly to edit fields/presets, or
      pass `show=(...)` / `hide=()` on the parent's `group(...)` to expose
      sliders).
- **Helper (`"helper"`)**: not a kind of model; declares that a file is support
  code and is never discovered, whatever folder it sits in. It is the only way
  to exclude a file, since no directory name does. A helper needs it only when
  it would otherwise look like a model — a module-level `build123d` import or
  `show()` call, or a lazy `build123d` import beside a function named `build`,
  `generate` or `create` (which draws a naming hint).

Role is a presentation and composition hint. It affects the Explorer's row icon
and sort order (models → components → specs within each folder), and the
`is:component` / `is:spec` search tokens; it does not affect importability, and
changing `__role__` reclassifies a file on the next discovery pass **without
changing its canonical ID**. An unrecognised value is treated as `"model"` and
logged as a warning rather than failing discovery.

When `__role__` is omitted, a file defaults to `"model"` regardless of which
folder it sits in.

---

## 3. Canonical `modelID`

Every discovered model receives a collision-free, filesystem-safe canonical
identifier:

```text
<library_id>/<rel_local_id>
```

`rel_local_id` is **the file's path below the library root with `.py` removed**,
forward-slashed, with a `<name>/<name>.py` directory wrapper collapsed. That is
the whole rule: no directory name is stripped, prepended or otherwise special,
which is why an ID depends only on where the file is and never on what the file
declares.

Examples:

- `slidercad-models/can_lid` (from `can_lid/can_lid.py`)
- `slidercad-models/components/pull_tab` (from
  `components/pull_tab/pull_tab.py`)
- `demo/gridfinity_bin` (from `gridfinity_bin/gridfinity_bin.py`, the built-in
  demo library)
- `my-lib/models/brackets/wall_mount` (from `models/brackets/wall_mount.py`)
- `my-lib/gridfinity/clip` (from `gridfinity/clip.py`, a component co-located
  with the models that embed it)

Validation rules:

- `library_id` must be a non-empty slug (`[A-Za-z0-9._-]+`, never `.` or `..`).
- `rel_local_id` uses forward slashes `/` with no extension, no empty segments
  (`//`), no leading/trailing `/`, no `.` or `..`, no `:`, no `\`, and no
  control characters.
- In HTTP URLs (`/api/models/{id}/...` and `/models/{id}/...`), `{id}` is
  URL-encoded (`encodeURIComponent(id)` -> `slidercad-models%2Fcan_lid`) and
  decoded via `unquote` before validation.

Moving a file renames it. Editing `__role__` does not. Optionally, a module may
declare `MODEL_NAME = "Display Name"` at module scope to override the title
shown in the Explorer without changing its canonical ID.

---

## 4. Parametric `@dataclass` Schema Contract

SliderCAD introspects `<Model>Params` strictly from **runtime Python types** and
`dataclasses.Field.metadata` (never scraping `#` comments):

### 4.1 `slidercad` Package Helpers

SliderCAD bundles the Apache-2.0, zero-dependency `slidercad` Python package
(`python/slidercad/`, also published on PyPI as `pip install slidercad`) and
automatically installs it into its managed Python environment:

- **`@default_preset(label, *, desc=None)`**: Class decorator on the root
  `<Model>Params` dataclass setting
  `__default_preset__ = {"label": ..., "description": ...}` so the canonical
  code defaults display a meaningful label instead of `"Default"`.
- **`param(default, *, label=None, desc=None, item_label=None, unit=None, min=None, max=None, step=None, when=None)`**:
  Attaches standard `dataclasses.Field.metadata` keys:
    - `label` (`str`): Override auto-humanized field label.
    - `description` (`str`): Tooltip/help text (mapped from `desc`).
    - `unit` (`str`): Unit badge (`"mm"`, `"in"`, `"°"`, `"U"`, etc.).
    - `min`, `max`, `step` (`int | float`): Numeric bounds and step increment.
    - `item_label` (`str`): Label for items inside a list field.
    - `when` (`dict[str, Any]`): Conditional visibility rules
      (`{"mode": "beaded"}`, `{"core.shape": ["round", "oval"]}`). Bare keys
      resolve relative to the current nested dataclass group; dotted keys
      resolve from root `<Model>Params`.
- **`param_list(factory, ...)`**: Declares `default_factory` list fields with
  the same UI metadata.
- **`group(factory, *, enabled=True, preset=None, params=None, label=None, desc=None, when=None, show=None, hide=None)`**:
  Declares nested `@dataclass` parameter groups. Pass `enabled=False` on a
  nullable group (`SubParams | None`) to make the section optional and disabled
  (`None`) by default. Optionally pass `preset="<key>"` (a component/spec preset
  key from its `presets.json`) and/or `params={...}` (sparse per-model
  overrides) to customize a shared component's defaults.
    - Pass `show=("field_a", ...)` (allow-list, or `show=()` for a
      preset-picker-only card) or `hide=("field_b", ...)` (deny-list, or
      `hide=()` to force all fields visible) to scope which fields of the nested
      dataclass appear in the UI. Both are validated eagerly against `factory`'s
      fields at import time and are mutually exclusive (must be a tuple/list of
      field names, not a bare string). Authors may combine `params={...}` with
      hidden fields to pin constant values while keeping their sliders hidden.
      Linked `"spec"` groups default to all fields hidden unless `show=` or
      `hide=` is specified. Hidden fields remain in `defaults` and preset
      resolution; **only hide a nested group when the parent's `create_*`
      supplies its value explicitly** (e.g.
      `create_quarter_turn_lug(params.lug, profile=params.profile)`).
- **`preview_<stem>(params)` (optional hook)** and
  **`show_reference(*objs, names=None, colors=None)`**: Provide visual-only
  context geometry in the same coordinate frame as `create_<stem>(params)` (or
  in a Tier 1 script via `show_reference(...)`). Context shapes are rendered
  translucent slate-gray by default in the viewport with a toolbar visibility
  toggle, excluded from the printable bounding box, and never included in
  STL/STEP/3MF exports. When `create_<stem>` and `preview_<stem>` share
  placement coordinates, extract a small `_layout(params)` helper.
- **`register_libraries(caller_file=None, *, aliases=None)`**: Appends the
  active library root to `sys.path` and binds cross-library namespaces declared
  in `library.json` for standalone CLI runs.
- **`run_model(part, stem, *, preview=None, stl=False, step=False, threemf=False, output_dir=None, show_part=True)`**,
  **`show_in_viewer(*args, **kwargs)`**, and
  **`get_exports_dir(output_dir=None)`**: Standalone `__main__` export and
  viewer helpers that default to `<library_root>/exports/` (exporting `part`
  only while showing `preview` in the viewer when provided).

### 4.2 Supported Runtime Types

- Primitives: `bool`, `int`, `float`, `str`
- Constrained choices (dropdowns): `typing.Literal[...]` and `enum.Enum`
  subclasses
- Nullable / auto-computed parameters: `Optional[T]` or PEP 604 `T | None`
  (empty string `""` for numeric/boolean/list fields coerces to `None` when
  nullable, else falls back to the field default)
- Collections: `list[T]`, `list[SubDataclass]`, bare `list`, and `tuple` /
  `tuple[T, ...]`
- Nested groups: `@dataclass` fields (nested class docstrings provide section
  descriptions; nullable groups `SubParams | None` or groups with an
  `enabled: bool` field render a toggle switch in the collapsible section
  header). When a nested group's `@dataclass` is defined in another discovered
  parametric component or model in any configured library, SliderCAD
  automatically links it (`component_id`, `component_name`, `group_defaults`)
  and renders an inline component preset picker.

---

## 5. Generator Function, Exports & Side-Effect-Free Imports

- **Generator signature**:
  `def create_<model>(params: <Model>Params) -> Part | Compound | Solid`
  (returning geometry without writing files, printing to stdout, or launching
  viewers).
- **Side-effect-free imports**: Never import `ocp_viewer` / `ocp_vscode`, call
  `set_defaults()`, or construct geometry at module top-level in parametric
  models. Keep standalone execution inside `if __name__ == "__main__":`.
- **Standalone export flags**: Top-level `EXPORT_STL: bool = False` and
  `EXPORT_STEP: bool = False` must default to `False`.
- **`export_filename(params)` hook (optional)**: Returns a lowercase
  `snake_case` stem (without extension) reused by standalone runs and SliderCAD
  exports (sanitized via `export.sanitize_filename_stem` in the worker).

---

## 6. `presets.json` & Per-Model Scoping

Project-level presets are plain JSON with no version envelope. Readers take the
keys they know and ignore the rest, so adding a field is always safe; during the
`0.y.z` alpha an incompatible change is allowed to break rather than being
negotiated through a version number.

```json
{
	"preferred": "prusa_spool_holder",
	"default": {
		"verification": {
			"status": "verified",
			"note": "Printed in PETG, clean fit"
		}
	},
	"presets": {
		"prusa_spool_holder": {
			"label": "Prusa Spool Holder (12.7mm)",
			"description": "Press-fit cap for 1/2-inch rod",
			"verification": {
				"status": "usable",
				"note": "Slightly tight on painted rods"
			},
			"component_presets": {
				"pull_tab": "heavy_duty"
			},
			"params": {
				"core": {
					"shaft_diameter": 12.7
				}
			}
		}
	}
}
```

- **Pinned default (`preferred`)**: Optional preset key used as the model's
  starting preset instead of the canonical code defaults. A library may ship one
  in its `presets.json` as a recommendation; a user pin, stored in the
  user-scope file, takes precedence over it. `"default"` is not a valid value —
  the canonical defaults are the implicit state, written by omitting the key. A
  pin may name a preset defined in the opposite scope. Renaming a preset moves
  pins that name it, and a pin that no longer names an existing preset is
  cleared on the next rename or delete, with one limit: the library's own pin is
  only moved or cleared by changes to the library's presets, never by changes to
  the user's, so working with user-scope presets never writes into the library.
- **Component preset references (`component_presets`)**: Optional map from
  nested group path (e.g. `"pull_tab"`) to component preset key (e.g.
  `"heavy_duty"`). When resolving a preset, SliderCAD layers
  `model defaults → referenced component preset → sparse params overrides`.
  Saving a parent preset stores only the component preset key plus any per-field
  overrides beyond that component preset (omitting unchanged component fields).
- **File scoping**:
    - Canonical model directory (`parent.name == file.stem`):
      `<dir>/presets.json`.
    - Shared-directory standalone script (`parent.name != file.stem`):
      `<dir>/<stem>.presets.json`.
    - User scope: `<config>/presets/<library_slug>/<model_slug>--<hash8>.json`,
      where the name is derived from the canonical model ID. These files
      additionally carry `"model": "<library_id>/<rel_local_id>"`, recording the
      model they belong to; project-scope files sit beside their model and so
      never carry it.
- **Moving a model**: project-scope presets travel with the file. A user-scope
  file is keyed by a path, so when discovery no longer reports the ID it
  records, it is adopted by a discovered model in the same library with the same
  file stem and no user presets of its own. Only an unambiguous match is
  adopted, and a file holding presets is never deleted — an unmatched file stays
  on disk until its model reappears.
- **Read-only libraries**: a library with `"read_only": true` in SliderCAD's
  `config.json` takes user-scope presets only. SliderCAD refuses to write its
  project-scope preset files (including the base preset's verification) or its
  source.
- **Verification statuses**: `"unverified"`, `"unusable"`, `"usable"`,
  `"verified"`.
- **Fail-closed parsing**: Malformed preset files raise an explicit error and
  are never silently overwritten.

---

## 7. Safe Source Default Updates (`update-defaults`)

SliderCAD can write modified parameter defaults and Base preset metadata
(`@default_preset`) back into `<model>.py` via
`POST /models/<id>/update-defaults`:

- **UTF-8 & BOM safe**: Preserves UTF-8 BOM (`\xef\xbb\xbf`) if present and
  computes AST byte spans accurately.
- **Literal-only local edits with partial apply**: Only simple literal
  expressions (constants, signed ints/floats, flat literal lists/tuples) defined
  inside the model's own `.py` file are eligible, plus `group(...)` calls on the
  model's `@dataclass`:
    - Nullable local groups using `group(...)` can toggle `enabled=True` ↔
      `enabled=False` alongside local subfield default updates in the same pass.
    - External shared component groups using `group(...)` can update
      `enabled=True`/`False`, `preset="<key>"`, and sparse `params={...}`
      overrides directly in the model's `.py` file without mutating the shared
      component file.
    - Non-`group(...)` external shared component dataclasses, computed
      expressions (`a + b`), `Enum` defaults, and `param_list` factories are
      reported under `unsupported` with structured metadata (`reason_code`,
      `owner_class`, `in_library`, and optional `source_rel_path` /
      `source_file` for in-library components). When both local and unsupported
      fields are changed, applying updates writes only the local literals and
      leaves external/unsupported fields untouched; when zero local fields (and
      no `@default_preset` change) can be updated, apply fails closed without
      touching disk.
- **Optional `@default_preset` metadata**: Passing
  `default_preset: { "label": "...", "description": "..." }` safely adds,
  updates, or removes `@default_preset(...)` on the root `<Model>Params`
  dataclass (inserting `default_preset` into `slidercad` imports — or adding
  `from slidercad import default_preset` — when needed). Metadata-only updates
  (`updated == 0`) preserve Base's verification status.
- **Optimistic locking**: Non-dry-run applies (`dry_run: false`) require a
  non-empty `expected_sha256` matching the current file SHA-256 on disk;
  otherwise HTTP `400` or stale-file conflict is returned.
- **In-memory syntax verification & atomic replace**: Re-parses the patched
  Python source in memory before writing via temporary file + `os.replace`
  retry.

---

## 8. Export Formats & Quality Presets

`POST /models/<id>/export` accepts:

- **Formats**: `"stl"`, `"step"`, `"stp"`, `"3mf"` (anything else returns HTTP
  `400`).
- **Quality presets** (applied to `export_stl` and `Mesher.add_shape`):
    - `"draft"`: `linear_deflection = 0.02`, `angular_deflection = 0.3`
    - `"standard"` (default): `linear_deflection = 0.001`,
      `angular_deflection = 0.1`
    - `"fine"`: `linear_deflection = 0.0005`, `angular_deflection = 0.05`
    - `"custom"`: explicit `linear_deflection` (`1e-5 <= x <= 10.0`) and
      `angular_deflection` (`1e-3 <= x <= 3.15`).
