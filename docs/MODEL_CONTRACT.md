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
    - **READMEs shown in the app**: a `README.md` in a model's own folder (the
      `<name>/<name>.py` layout) appears in a **README** tab beside the model's
      parameters, and one at the library root opens from the library's
      right-click menu. GitHub-flavoured Markdown is rendered without raw HTML;
      a relative link opens the file it points to, or a model's README beside
      the model already open, images load from inside the library, `https` links
      open in the browser, and inline TeX (`$45^\circ$`) is shown as written, so
      plain text (`45°`) reads better.
    - **Linking a parameter to the README**: under a `## Parameters` heading, a
      `###` heading that names a parameter or group puts a book icon beside that
      field, which opens the README there. Use the label the app shows or the
      field's name; when several fields share it, use the path (`cutout.width`).
      `slidercad-cli check` warns about a heading that names no field, or more
      than one. A component or spec with a README of its own is linked the same
      way wherever a model uses it, unless the model's README explains that
      field.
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
  freely, and a model another model imports does not. Renaming or moving through
  SliderCAD updates the importers in every editable library it has registered,
  and in no others (see [1.1](#11-cross-library-namespaced-imports--libraryjson)
  for what that means for a published library). Every folder on an import path
  must also be a valid Python identifier, while a model's own folders may be
  named anything, because models are loaded by path rather than imported.
- Non-CAD helper modules (no `create` entrypoint and no
  `build123d`/`ocp_vscode`/`show` usage) are ignored during discovery wherever
  they live.

### 1.1 Cross-Library Namespaced Imports & `library.json`

Within a library, files import each other by plain top-level name
(`from components.pull_tab import ...`, or whatever the library's own folders
are called). A model may import components, specs or helpers from **another**
registered library using that library's namespace:

```python
from slidercad_models.components.pull_tab import PullTabParams, create as create_pull_tab
```

Every component's function is called `create`, so import it under a name of its
own: a bare `import create` would replace, or be replaced by, the model's own.
`slidercad-cli show <component>` prints the line to use. Prefer it to importing
the module (`from components import pull_tab`), whose name is easily hidden by a
variable. When a component has no `__init__.py` that re-exports its names, the
module path repeats the name: `components.pull_tab.pull_tab`.

- **A published library's import paths are part of its public API.** Renaming or
  moving an exported component, spec or helper breaks every downstream library
  that imports it across the library boundary. SliderCAD's import rewriting only
  updates files in the editable libraries registered in that copy of the app: it
  lists the importers it finds in read-only libraries without changing them, and
  cannot know about libraries on other people's computers. Settle these paths
  before publishing, and treat a later change to one as a breaking change.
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
- **Optional `variables.json` at the library root** names numbers that the
  library's presets link fields to (§6.1). Another library that imports this
  one's components gets the numbers through their links, and cannot link to
  these variables itself.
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
  own-imports rule as the app. Because `register_libraries(__file__)` resolves
  cross-library namespaces at runtime only, static type checkers and IDEs (such
  as Pyright/Pylance) may need sibling library roots configured in their extra
  paths for static import resolution.

---

## 2. Progressive Model Discovery

Every eligible `.py` file is inspected statically via Python's `ast` module
(UTF-8 / UTF-8 BOM via `utf-8-sig`). Nothing is executed during discovery. Each
discovered file is described by four independent fields:

| Field         | Answers                                       | Values                               | Source                                                                                             |
| ------------- | --------------------------------------------- | ------------------------------------ | -------------------------------------------------------------------------------------------------- |
| `parametric`  | Does it expose a parameter schema?            | `true`, `false`, or absent           | Derived from the AST                                                                               |
| `role`        | Is it standalone, embedded, or a shared spec? | `"model"` / `"component"` / `"spec"` | Declared via `__role__`; defaults to `"model"`. `"helper"` opts the file out of discovery entirely |
| `parse_error` | Is the file currently valid?                  | `""` or a diagnostic message         | Re-derived every discovery pass                                                                    |
| `diagnostics` | Does something in it need a fix to be used?   | A list of naming hints (see 2.1.1)   | Derived from the AST                                                                               |

### 2.1 Parameter interface (`parametric`)

Two function names are the contract, the same in every file, whatever the file
is called:

- **`create`** builds the part. It is what makes a file parametric.
- **`reference`** optionally returns context geometry (see
  [§4.1](#41-slidercad-package-helpers)). It takes what `create` takes.

SliderCAD must be able to call `create` from its signature alone:

- **With a Params class (Tier 3)**: its first positional parameter is annotated
  with a `@dataclass` defined in the same file, by name or as a string. The
  class can have any name; `<Name>Params` is the convention. SliderCAD passes
  only that object, so every other parameter needs a default. A component can
  use those for what a host passes it, such as a placement.
- **With plain arguments (Tier 2)**: every parameter has a default and none is
  positional-only. `def create():` is fine too.

`*args` and `**kwargs` are allowed in both and left out of the form. Any other
`create` is not an entrypoint, and a hint gives the signature to write (see
2.1.1).

| Tier                             | `parametric` | Criteria                                                                                                                                           | Schema & Preview Behavior                                                                                                                                                                                                                                           |
| -------------------------------- | ------------ | -------------------------------------------------------------------------------------------------------------------------------------------------- | ------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| **Tier 3 (Full Parametric)**     | `true`       | `create(params: <Name>Params)`, with that `@dataclass` in the same file                                                                            | Full structured UI form, presets, and safe source `update-defaults`.                                                                                                                                                                                                |
| **Tier 2 (Function Parametric)** | `true`       | `create(width: float = 10.0, ...)`, every argument with a default                                                                                  | Auto-generated UI controls from function signature; presets work; `update-defaults` reports unsupported.                                                                                                                                                            |
| **Tier 1 (Arbitrary Script)**    | `false`      | No `create` that SliderCAD can call, but AST imports `build123d` / `ocp_vscode` / `ocp_viewer` or calls `show()` / `show_object()` at module level | `GET /models/<id>/schema` returns empty `fields: []` without executing the script. `POST /models/<id>/render` executes the script in a `show()`/`show_object()` capture context, falling back to top-level `Part`/`Compound`/`BuildPart`/`Solid`/`Sketch` bindings. |

Files that contain neither `create` nor `build123d`/`ocp_vscode`/`show` AST
usage are ignored, unless a hint below shows that they were meant as a model. A
role of `"spec"` needs exactly one `@dataclass` whose name ends in `Params` and
must not define geometry (it is a `parse_error` otherwise; see the spec role
below).

#### 2.1.1 Naming hints (`diagnostics`)

When a `model` or `component` file nearly follows the contract, discovery
attaches structured hints, which the UI shows as a banner above the parameters
and `slidercad-cli check` reports as errors. Each hint is
`{code, message, symbol, suggested}`: a stable `code`, a sentence naming the
fix, the name found in the file (for `create-shadowed`, the module imported),
and what to write instead. A `spec` or a `helper` never has any.

| `code`                  | Raised when                                                                                                                                                                                                 | Example `suggested`                                         |
| ----------------------- | ----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | ----------------------------------------------------------- |
| `entrypoint-uncallable` | `create` exists, but SliderCAD cannot call it: `params` has no annotation, its class is not a `@dataclass` or not defined in this file, an argument has no default, or a Tier 2 argument is positional-only | `def create(params: HookParams):`                           |
| `entrypoint-misnamed`   | There is no `create`, but a `create_<file name>` (its name up to 0.15), `build`, `generate`, or a name one typo away                                                                                        | `create`                                                    |
| `entrypoint-missing`    | There is a `*Params` `@dataclass`, but no `create` nor any of those names                                                                                                                                   | `def create(params: HookParams):`                           |
| `create-shadowed`       | The file defines `create` and also has `from ... import create` without `as`, so that one replaces the other                                                                                                | `from components.pull_tab import create as create_pull_tab` |
| `reference-misnamed`    | There is no `reference`, but a `preview_<file name>` (its name up to 0.15), `preview`, or a name one typo away                                                                                              | `reference`                                                 |

A file without a usable `create` is listed as a Tier 1 script. The last two
hints also appear on a model that otherwise works.

Extra `create_*` functions (for example `create_fastener_cutout`) are ordinary
helpers and are never reported.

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
- **Spec (`"spec"`)**: a catalog of values describing something real: an
  extrusion profile, a rack standard, the size of a magnet. It holds values and
  nothing else. A spec suits values that end users need to add to or correct for
  the parts they own; a fixed table users only choose from stays a lookup in a
  helper (see `docs/KEY_CONCEPTS.md`, _Spec, Helper, or Plain Parameters?_). The
  geometry the values describe lives in a component that takes the spec as a
  group (see [Spec and component pair](#24-spec-and-component-pair)).
    - A spec shares definitions, not selections. Each linking `group(...)` picks
      its own preset, and a parent preset stores that choice as a key in
      `component_presets`, so editing a spec preset's values reaches every
      parent preset that names it, while choosing a different spec preset in one
      model changes only that model. A spec's preset keys are therefore its
      public API: renaming or removing one breaks the models that name it.
    - A spec file must define **exactly one** `@dataclass` whose name ends in
      `Params`. That class is the spec, so plain helper dataclasses for nested
      groups may live beside it under names without the suffix (`ScrewHead`).
      **Required fields have no default** (`param(unit="mm")`, no first
      argument), so Python rejects an incomplete preset and `MagnetDiscParams()`
      cannot build a meaningless magnet. Optional plain fields
      (`T | None = param(None)`) and optional nested groups
      (`group(Sub, enabled=False)`) default to `None`; required groups
      (`group(Sub)`) have no default. Non-`None` defaults and nested
      component/spec links are errors. Only a spec (and the plain groups inside
      it) may leave a field without a default; a model or component, or a group
      dataclass inside one, with such a field is an error naming the field.
    - **Its whole catalog lives in `presets.json`, and every preset is
      complete**: it sets every required field (including inside any nested
      group that is present; omitted or `null` optional fields/groups mean
      `None`). A spec has no Base preset, so no picker, spec view or
      `component_presets` entry shows or accepts one. The spec's own view opens
      on its `preferred` preset, else the first in `presets.json`, and shows
      `Not set` (never `Auto`) for optional unset fields. A new preset in the
      app starts as a copy of the one on screen.
    - **A spec never defines geometry.** It must not import `build123d` or
      define `create` or `reference`; computed values such as an `@property`
      stay allowed. A spec never renders or exports, and `update-defaults` does
      not apply to it.
    - **Catalog entries with variants** (such as a screw thread size with
      optional socket, pan and flat heads) keep the variant as an optional group
      on the spec
      (`socket: ScrewHead | None = group(ScrewHead, enabled=False)`). Models
      read variants with plain attribute access (`s.socket` or
      `getattr(s, p.head)`) and grey out entries that lack a needed variant with
      `compatible=`; a method on the spec class is also fine when multiple
      models want typed lookup.
    - **A model names the spec preset it was designed around.**
      `group(SpecParams, preset="<key>")` requires `preset=` for a spec, and the
      key must exist in the spec's `presets.json`. A key a parent preset's
      `component_presets` names that the spec lacks is an error too. Precedence,
      weakest first: the group's `preset=`, then the model preset's
      `component_presets`, then the user's pick in that model.
    - **A spec's values are edited only in the spec.** A model that links one
      with `group(SpecParams, preset=...)` shows a single field, a preset picker
      among the parameters beside it; `show=`, `hide=`, `params=` and `bind=`
      are errors. For a size the spec lacks, add a preset to the spec; for an
      adjustment such as a clearance, give the model a parameter of its own.
- **Helper (`"helper"`)**: not a kind of model; declares that a file is support
  code and is never discovered, whatever folder it sits in. It is the only way
  to exclude a file, since no directory name does. A helper needs it only when
  it would otherwise look like a model — a module-level `build123d` import or
  `show()` call, a function named `create`, or a lazy `build123d` import beside
  one named `build` or `generate` (which draws a naming hint).

The four kinds differ in what they hold:

| Kind          | `__role__`               | Holds     | Fields and presets                                                              | `create` / `build123d` | In the Explorer                                    |
| :------------ | :----------------------- | :-------- | :------------------------------------------------------------------------------ | :--------------------- | :------------------------------------------------- |
| **Model**     | _(omitted)_ or `"model"` | Geometry  | Fields have defaults; Base plus presets                                         | Required               | Opens, renders and exports                         |
| **Component** | `"component"`            | Geometry  | Fields have defaults; Base plus presets                                         | Required               | Opens, renders and exports; embedded by models     |
| **Spec**      | `"spec"`                 | Values    | One `*Params` class with fields **without defaults**; complete presets, no Base | Neither                | Catalog view of its presets; never renders/exports |
| **Helper**    | `"helper"`               | Functions | Shared code, optionally with inline `@dataclass` parameter groups               | Any                    | Never discovered                                   |

Role is a presentation and composition hint. It affects the Explorer's row icon
and sort order (models → components → specs within each folder), and the
`is:component` / `is:spec` search tokens; it does not affect importability, and
changing `__role__` reclassifies a file on the next discovery pass **without
changing its canonical ID**. Any value but `"model"`, `"component"`, `"spec"`
and `"helper"` is a `parse_error` on the file.

When `__role__` is omitted, a file defaults to `"model"` regardless of which
folder it sits in.

### 2.3.1 Tags (`presets.json`)

```json
{
	"tags": ["gridfinity", "storage"],
	"presets": {
		"tall": {
			"label": "Tall",
			"tags": ["desk"]
		}
	}
}
```

Tags classify what a model **is** and what its presets are **for**, replacing
directory-based taxonomy (no tag is ever derived from a folder name):

- **Model tags (`tags` at top level of `presets.json`)**: optional array of tag
  strings inherited by every preset of that model (for example
  `"tags": ["gridfinity", "storage"]`). Users can also add personal model tags
  in their user-scope preset file (effective model tags = library tags ∪ user
  tags).
- **Preset tags (`tags` on a preset entry)**: optional array of tag strings on a
  preset entry (for example `"tags": ["rc", "tlr"]`). A preset's **effective
  tags** are the union of its model's effective tags and its own `tags`.
- **Slug normalization**: each tag string is trimmed and turned into a slug by
  lowercasing and replacing runs of non-alphanumeric characters with `-`
  (stripping leading/trailing `-`). Tags that normalize to the same slug
  collapse to one tag, preserving the first-seen trimmed display label. Empty
  slugs are dropped, and normalized tag lists are sorted alphabetically
  (case-insensitively).
- **Explorer & search**: the Explorer tag filter bar lets users combine one or
  more tags (`AND` filtering with faceted counts, plus an **Untagged** filter)
  to filter the Explorer tree in place, expanding matching presets under their
  parent model without duplicating models. The `tag:<name>` and `is:preset`
  search tokens also filter by tags and presets.

### 2.4 Spec and component pair

The value/function/geometry split: a spec holds values, a helper holds
functions, and a component or model holds geometry. When geometry is needed to
show or print the thing a spec describes, it moves into a component. The spec
keeps the standard's name and the component is named for the object, so their
Params classes never collide (`EquipmentRackParams` and `RackRailsParams`).

```python
# specs/equipment_rack/equipment_rack.py: values only (shortened)
from __future__ import annotations

__role__ = "spec"

from dataclasses import dataclass

from slidercad import param


@dataclass
class EquipmentRackParams:
    panel_width: float = param(unit="mm", min=150.0)  # no default
    rail_opening: float = param(unit="mm", min=100.0)
    unit_height: float = param(unit="mm", min=40.0)
```

```json
{
	"preferred": "rack_19in_m6",
	"presets": {
		"rack_19in_m6": {
			"label": "19-inch EIA-310 - M6 Cage Nuts",
			"params": {
				"panel_width": 482.6,
				"rail_opening": 450,
				"unit_height": 44.45
			}
		},
		"ten_inch_m6_cage_nuts": {
			"label": "10-inch Rack - M6 Cage Nuts",
			"params": {
				"panel_width": 254,
				"rail_opening": 222.3,
				"unit_height": 44.45
			}
		}
	}
}
```

```python
# components/rack_rails/rack_rails.py: the geometry the spec's values describe (shortened)
from __future__ import annotations

__role__ = "component"

from dataclasses import dataclass

from build123d import Align, Box, Part, Pos
from slidercad import group, param
from specs.equipment_rack import EquipmentRackParams


@dataclass
class RackRailsParams:
    rack: EquipmentRackParams = group(EquipmentRackParams, preset="rack_19in_m6")
    units: int = param(2, unit="U", min=1, max=12)


def create(params: RackRailsParams) -> Part:
    rack = params.rack
    width = (rack.panel_width - rack.rail_opening) / 2
    rail = Box(width, 2.0, params.units * rack.unit_height, align=Align.MIN)
    return Pos(-rack.panel_width / 2, 0, 0) * rail + Pos(rack.rail_opening / 2, 0, 0) * rail
```

A model that bolts to the rack links the spec the same way, and a model that
draws the rails passes the group on:
`create_rack_rails(RackRailsParams(rack=params.rack, units=params.units))`. An
object that is one `build123d` call, such as a disc magnet, needs no component:
draw it in the model that shows it.

### 2.5 Spec errors

| When                                                       | Message                                                                                                                                                                            |
| :--------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| A spec has no `*Params` `@dataclass`                       | `__role__ = "spec" requires a @dataclass whose name ends in Params`                                                                                                                |
| A spec has several                                         | `A spec has exactly one @dataclass whose name ends in Params, and this one has A, B: drop Params from the names of its groups, or move each spec to its own file`                  |
| A spec imports `build123d` or defines `create`/`reference` | `A spec holds values and never defines geometry, so it must not import build123d or define create or reference: move the geometry into a component that takes the spec as a group` |
| `group(Spec)` without `preset=`                            | `group(Spec) needs preset=<key>: a spec has no Base, so a model must name the preset it was designed around (presets: ...)`                                                        |
| `group(Spec, preset="base")`                               | `specs have no Base`                                                                                                                                                               |
| `group(Spec)` with `show=`, `hide=`, `params=` or `bind=`  | `group(Spec) cannot use show=, hide=, params= or bind=: a spec's values are edited in the spec. Add a preset to it, or give the model a parameter of its own`                      |
| A preset key the spec lacks                                | `Spec is a spec with no preset 'key' (its presets: ...)`                                                                                                                           |
| A preset leaves a required field out (or null)             | `Preset 'key' of spec Spec is missing field(s): name` (or `group.field`)                                                                                                           |
| A spec field has a non-`None` default                      | `Class.field: a spec has no Base defaults, so fields may only omit a default or default to None`                                                                                   |
| A spec field defaults to `None` without `T \| None`        | `Class.field: default None requires an optional type (e.g. T \| None)`                                                                                                             |
| A spec has no presets                                      | `Spec Spec has no presets: add a presets.json with at least one complete preset`                                                                                                   |
| A non-spec field without a default                         | `Class has no default for field 'name': only a spec's fields may omit one`                                                                                                         |
| `params=` gives a spec inside the group a preset key       | `group(Factory, params=...) cannot choose the preset of spec 'name' (Spec): declare a Spec field ...`                                                                              |
| `params=` gives a spec inside the group its values         | `group(Factory, params=...) cannot set the values of spec 'name' (Spec), which are edited only in the spec. ...`                                                                   |
| `params=` names a field the class lacks                    | `Unknown field(s) in group(Factory, params=...): name (valid fields: ...)`                                                                                                         |
| `params=` gives a group anything but a dict or `None`      | `group(Factory, params=...): 'name' is a group, so it takes a dict of its fields, not str`                                                                                         |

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

- **`param(default=<none>, *, label=None, description=None, item_label=None, unit=None, min=None, max=None, step=None, when=None, callout=None)`**:
  Leave out `default` for a spec's fields. Attaches standard
  `dataclasses.Field.metadata` keys:
    - `label` (`str`): Override auto-humanized field label.
    - `description` (`str`): Tooltip/help text.
    - `unit` (`str`): Unit badge (`"mm"`, `"in"`, `"°"`, `"U"`, etc.).
    - `min`, `max` (`int | float`, or a function of the params, see **Dynamic
      values** below) and `step` (`int | float`): The range of the slider and
      stepper, and their increment. `min` and `max` are soft: a typed value may
      go past them and is never clamped. The slider widens to fit it, with a
      warning that the set limits are exceeded, and `slidercad-cli check` warns
      about it too (`past-limit`). Number fields also take arithmetic
      (`42 * 3 - 0.5`), and those with `unit="mm"` take inches and fractions
      (`3/4 in`, `1.5"`), converted to `mm`.
    - `item_label` (`str`): Label for items inside a list field.
    - `when` (`dict[str, Any]`, or a function of the params): Conditional
      visibility rules (`{"mode": "beaded"}`,
      `{"core.shape": ["round", "oval"]}`). Bare keys resolve relative to the
      current nested dataclass group then fall back to root `<Model>Params`;
      dotted keys resolve from root `<Model>Params`. Shape and key syntax are
      checked when the field is declared, and target paths, `Literal`/`Enum`
      choices, nullability, and scalar types are validated when the model loads.
      A function is used instead when a dict cannot say it.
    - `callout` (`str`, `(severity, text)`, or a function of the params): A
      short note always shown under the control, for a fact the user must see
      without hovering, such as the hardware it needs, a fragile size or a print
      warning. The severity is `"info"` (what a plain string means), `"warning"`
      or `"critical"`:

        ```python
        wall: float = param(1.2, unit="mm", callout=("warning", "Print in PETG: PLA cracks here"))
        lip: float = param(2.0, unit="mm", callout=lambda p: ("critical", "Too thin to print") if p.lip < 0.8 else None)
        ```

        - A fixed callout is checked when the field is declared: an unknown
          severity, a tuple in the wrong order or another type raises
          `ValueError` or `TypeError`. Empty text means no callout.
        - A function returns a string or a tuple, or `None` or empty text to
          show nothing. See **Dynamic values** below.
        - Keep it rare. When a short fact is enough, put it in the option's or
          preset's name first (`"M3 (heat-set insert)"`). What changing the
          value does belongs in `description`.
- **`param_list(factory, ...)`**: Declares `default_factory` list fields with
  the same UI metadata, including `callout`, which is shown under the whole
  list. `when` and `callout` may be functions. `min` and `max` bound each item,
  so they must be numbers.
- **`group(factory, *, enabled=True, preset=None, params=None, label=None, description=None, when=None, show=None, hide=None, bind=None, compatible=None, callout=None)`**:
  Declares nested `@dataclass` parameter groups. Pass `enabled=False` on a
  nullable group (`SubParams | None`) to make the section optional and disabled
  (`None`) by default. Optionally pass `preset="<key>"` (a component/spec preset
  key from its `presets.json`; **required for a spec**, which has no Base; or a
  function of the params, see **Auto** below) and/or `params={...}` (sparse
  per-model overrides) to customize a shared component's defaults. A `preset=`
  key that the component's `presets.json` lacks fails at import, naming the
  presets it has.
    - A section that is off by default starts from its `preset=` and `params=`
      when it is switched on, in the app or by a preset, just as one that is on
      by default does.
    - `params=` is a dict of the factory's fields, and a group inside takes a
      dict of its own (`params={"tip": {"length": 3.0}}`), or `None` when it is
      optional. An unknown field name, or any other value for a group, fails at
      import.
    - `params=` cannot choose the preset of a spec inside the group, unlike
      `component_presets` in `presets.json`, or set its values, which are edited
      only in the spec: a key such as `params={"screw": "no8"}` and a dict such
      as `params={"screw": {"diameter": 4.2}}` both fail at import. `None` is
      allowed, and switches an optional spec off. For another preset, declare
      the spec on your class and bind the group's field to it
      (`screw: MachineScrewParams = group(MachineScrewParams, preset="no8")`,
      then `group(FastenerParams, bind={"screw": "screw"})`), or name with
      `preset=` a component preset whose `component_presets` picks it. `bind=`
      reaches only the group's own fields; a spec further down takes the
      component preset.
    - Pass `show=("field_a", ...)` (allow-list, or `show=()` for a
      preset-picker-only card) or `hide=("field_b", ...)` (deny-list, or
      `hide=()` to force all fields visible) to scope which fields of the nested
      dataclass appear in the UI. Both are validated eagerly against `factory`'s
      fields at import time and are mutually exclusive (must be a tuple/list of
      field names, not a bare string). Authors may combine `params={...}` with
      hidden fields to pin constant values while keeping their sliders hidden.
      Neither applies to a spec, whose fields are always hidden. Hidden fields
      remain in `defaults` and preset resolution; to share a value the parent
      already has, bind it rather than hiding the child's copy and passing the
      value in code.
    - `preset` is a key (`str`) or a function. A function is allowed only on an
      optional spec (`Spec | None`, `enabled=False`) and means **Auto**. A
      static key on an optional spec keeps its meaning: the group is an ON/OFF
      feature that starts from that preset.
    - `when` is a dict or a function, as for `param`.
    - `callout` takes what it does for `param`. It is shown at the top of the
      group's section, so it folds away with the section, which closes when the
      group is switched off. A spec's is shown under its preset picker, or under
      its name while the spec is off. A callout on a group's own `enabled` field
      is not shown, as that field is the section's switch: put it on the group.
    - Pass `compatible=lambda s, p: ...` on a **spec** group to grey out the
      presets that do not fit the model's current values. It runs once per
      preset, with `s` the spec built from that preset and `p` the params. It
      returns `False` or a string when the preset does not fit (the string is
      the reason shown; an empty one gives none), and anything else, such as
      `True` or `None`, when it fits. So a helper that returns a problem or
      `None` can be passed as it is. Only a spec takes it. See **Dynamic
      values** below.
    - Pass `bind={"child_field": "source.path"}` to keep a child field equal to
      a value of the class that declares the group, so a shared spec is chosen
      once: `group(QuarterTurnLugParams, bind={"profile": "profile"})`. A source
      path is read from the declaring class (bare names are its fields;
      `"mount.style"` reaches into a sibling group). Bound fields are hidden and
      cannot also be pinned with `params=` or listed in `show=`.
    - A binding is part of the class, not of SliderCAD: every time the class is
      built (`TSlotHookParams()`, `TSlotHookParams(profile=forty)`,
      `dataclasses.replace(params, profile=forty)`, or by the app) the bound
      field takes its source's value, outer groups first, so a child's own
      bindings read what its parent bound into it. A disabled (`None`) group is
      skipped, and a value passed for a bound field is replaced. A group can
      bind to a sibling that is itself bound, whichever is declared first.
      `group()` rejects unknown child fields, malformed paths and the conflicts
      above at import; a source that does not exist, has another type than its
      target, or can be `None` when the target cannot fails the model when it
      loads, and a script the first time it builds the class, naming the
      binding.
    - Assigning a source (`params.profile = forty`) or a bound group
      (`params.lug = QuarterTurnLugParams()`, or switching an optional one on)
      binds again, unless the class is `frozen=True`, which allows no
      assignment. When a value has to change, the bound group is replaced by an
      updated copy, so read `params.lug` again rather than keeping a reference
      to the old one.
    - **Changing a field inside a source group does not bind.** With
      `bind={"style": "mount.style"}`, `params.mount.style = "proud"` assigns to
      `params.mount`, and `params` cannot see it, so the bound field keeps its
      old value. Assign the whole group instead:
      `params.mount = replace(params.mount, style="proud")`. Likewise, a value
      set directly on a bound field (`params.lug.profile = forty`) stays only
      until `params` binds again.

        For example, a hook that embeds a quarter-turn lug. Both need the T-slot
        profile, and the lug declares its own so it can be printed on its own:

        ```python
        # quarter_turn_lug.py (a component)
        @dataclass
        class QuarterTurnLugParams:
            profile: TSlotProfileParams = group(TSlotProfileParams, preset="15_series")
            clearance: float = param(0.2, unit="mm")


        # tslot_hook.py (a model)
        from components.quarter_turn_lug import QuarterTurnLugParams, create as create_quarter_turn_lug


        @dataclass
        class TSlotHookParams:
            profile: TSlotProfileParams = group(TSlotProfileParams, preset="15_series")
            lug: QuarterTurnLugParams = group(QuarterTurnLugParams, bind={"profile": "profile"})


        def create(params: TSlotHookParams) -> Part:
            lug = create_quarter_turn_lug(params.lug)  # params.lug.profile == params.profile
            ...
        ```

        The hook shows one profile picker. Pick 40 series and the lug gets 40
        series too, without the hook's code passing it along. The lug's other
        fields, such as `clearance`, still appear in the hook as usual. A script
        behaves the same: `TSlotHookParams(profile=forty).lug.profile` is
        `forty`.

- **Dynamic values**: `min`, `max`, `when` and `callout` can be functions, a
  spec group can filter its presets with `compatible`, and an optional spec can
  choose its own with `preset`. Use a limit or condition only when a control
  would otherwise silently do nothing, such as a cutout that cannot be wider
  than the layout leaves room for, and a `callout` function only for a note that
  applies to some values and not others:

    ```python
    @dataclass
    class CutoutParams:
        width: float = param(16.0, unit="mm", min=3.0, max=lambda p: min(28.0, max_cutout_width(p)))
        count: int = param(16, min=1, max=24, when=lambda p: p.cutouts.shape != "honeycomb")


    @dataclass
    class LatchParams:
        screw: MachineScrewParams = group(
            MachineScrewParams,
            preset="no4",
            compatible=lambda s, p: s.head_diameter <= p.ear_width or "Head too wide for the hinge ear",
        )
    ```

    - **What `p` is**: the params of the model or component that declares the
      field, as built from the values on screen. In a model's own groups and in
      helper groups, `p` is the model's root params, so `p.layout.sets` works.
      Inside a linked component or model, `p` is that component's params, so its
      functions see the same object on its own or embedded. A group's own
      `when`, `compatible`, `preset` or `callout` is declared in the parent, so
      it gets the parent's `p`.
    - **Raw values**: `p` holds the values as typed, never another field's
      limited value, so the order of fields does not matter.
    - **When it runs**: in the worker, on every value change, separately from
      builds. Keep it cheap and pure: arithmetic on parameters, no geometry, no
      files. It never runs in a plain script: building the dataclass in Python
      does not call it.
    - **Values are never rewritten**, whether a limit is a number or a function.
      A limit sets the range of the slider and shows a warning when the value is
      past it. A preset that stops fitting stays selected, with the reason
      shown. So `create` must still clamp or reject values it cannot build.
    - **Auto** (`preset=<function>` on an optional spec): the spec is one
      dropdown with no toggle. Its first entry is `Auto (<preset>)`, the preset
      the function picks right now. Choosing a preset overrides Auto, and
      choosing Auto sets the value back to `None`. SliderCAD never fills in
      `None` for the model: your code resolves it, with the same function the
      app uses. The function returns a preset key of the spec. A key the spec
      lacks is an error.

        ```python
        def auto_screw(p: GussetParams) -> str:
            return p.core.profile.default_bolt  # a preset key of MachineScrewParams


        @dataclass
        class GussetParams:
            core: GussetCoreParams = group(GussetCoreParams)
            screw: MachineScrewParams | None = group(MachineScrewParams, preset=auto_screw, enabled=False)


        def create(params: GussetParams) -> Part:
            screw = params.screw or load_preset(MachineScrewParams, auto_screw(params))
            ...
        ```

    - **Errors**: a function that raises, a `min`/`max` that is not a finite
      number, one that crosses the field's other limit (a `max` below its `min`;
      when both are functions, `max` is blamed), or a `callout` that is not a
      string, a valid `(severity, text)` tuple or `None` is reported on the
      field, and that one function is ignored: no limit, the field shown, every
      preset selectable, no callout. When nothing fits, hide the field with
      `when=` instead.
    - **List items**: not supported yet. `param_list(min=fn)` or `max=fn` raises
      `TypeError`, and a function inside a list item's dataclass fails the model
      when it loads. `param_list(when=fn)` and `param_list(callout=fn)` work, as
      they are about the whole list, and so does a fixed `callout` on a field of
      the item's dataclass.
    - **Guidance**: prefer static values. Add a function where a control would
      otherwise do nothing, and keep it to one call into a helper the geometry
      also uses (`max_cutout_width(p)` above). If a model needs many, simplify
      its parameters instead.

- **`load_preset(cls, key, /, **overrides)`**: The params a preset gives: what
  SliderCAD shows when you pick preset `key` in the app, built in a script.
  `key` names a preset in the `presets.json` beside `cls`'s module (its
  `component_presets` are layered as in §6), or `"base"` for the class defaults,
  which a spec does not have. A field linked to a variable takes its value from
  the `variables.json` of the library that holds the class (§6.1), for `"base"`
  too; a link that cannot be used is a `ValueError` naming the preset, the field
  and the variable. Presets and variables saved in the app's user scope are not
  visible to it. `group(Component, ...)` with `preset=` or `params=` takes its
  values the same way. `group(Component)` without either does not read
  `presets.json`, so in plain Python it keeps the numbers in the component's
  code, even where SliderCAD shows those of variables.

    Keyword arguments change fields on top of the preset:

    ```python
    forty = load_preset(TSlotProfileParams, "40_series")
    params = load_preset(TSlotHookParams, "large", profile=forty, lug={"clearance": 0.3})
    ```

    - A nested group or spec takes an instance, a dict of only the fields to
      change (the rest keep the preset's values), or `None` to switch an
      optional one off. A dict for an optional group that is off switches it on,
      starting from the `preset=` and `params=` its `group()` names, or else
      from its class defaults.
    - An int for a float, a list for a tuple and an Enum's value are converted.
    - Bindings run last, so an override of a source reaches its bound fields,
      and an override of a bound field has no effect.
    - An unknown field name at any level is a `ValueError`. Any other value for
      a group, such as a preset key, is a `TypeError`: pass
      `load_preset(TSlotProfileParams, "40_series")` rather than `"40_series"`.

    ```python
    if __name__ == "__main__":
        from slidercad import main

        main()
    ```

    Run a preset or export directly from the command line without editing the
    file:

    ```bash
    python tslot_hook.py --preset 40_series_8mm_j_hook --export 3mf --no-show
    ```

- **`reference(params)` (optional hook)** and
  **`show_reference(*objs, names=None, colors=None)`**: Provide visual-only
  context geometry in the same coordinate frame as `create(params)` (or in a
  Tier 1 script via `show_reference(...)`). Context shapes are excluded from the
  printable bounding box and never included in STL/STEP/3MF exports. A shape
  with no colour is drawn slate gray (`Color(0.55, 0.58, 0.64)`) at 25% opacity,
  which suits one that surrounds the part. A shape with a `build123d` `Color` is
  drawn in it, with its alpha as the opacity; a colour without an alpha is
  solid, which suits one that sits in a pocket. The viewport's **Reference**
  menu can override the opacity for the open model until the app closes. A
  `reference` that a model only imports belongs to the component it came from
  and is not shown. When `create` and `reference` share placement coordinates,
  extract a small `_layout(params)` helper.
- **`register_libraries(caller_file=None, *, aliases=None)`**: Appends the
  active library root to `sys.path` and binds cross-library namespaces declared
  in `library.json` for standalone CLI runs.
- **`main(argv=None)`**: Standard one-line `if __name__ == "__main__":` CLI
  runner for parametric models. Runs `create` from the calling module, with the
  Params class it is annotated with, and `export_filename` and `reference` when
  defined. Supports `--preset <key>` (`"base"` or a key from `presets.json`),
  `--list-presets`, `--export stl|step|3mf` (repeatable or comma-separated),
  `--out <dir>`, `--no-show`, and `--no-preview`. For
  [export layouts](#51-export-layouts-export_layout) it has `--layout <key>` and
  `--list-layouts`.
- **`export_layout(label, *, arrange=True)`** (optional): marks a function that
  prepares the parts for a machine. See
  [§5.1](#51-export-layouts-export_layout).
- **`run_model(part, stem, *, preview=None, export=None, output_dir=None, show=True)`**,
  **`show_in_viewer(*args, **kwargs)`**, and
  **`get_exports_dir(output_dir=None)`**: Low-level standalone export and viewer
  helpers that default to `<library_root>/exports/` (exporting `part` only while
  showing `preview` in the viewer when provided). `export` accepts a format
  string (`"stl"`, `"step"`, `"3mf"`) or an iterable of them.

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
  `def create(params: <Model>Params) -> Part | Compound | Solid` (returning
  geometry without writing files, printing to stdout, or launching viewers).
- **Side-effect-free imports**: Never import `ocp_viewer` / `ocp_vscode`, call
  `set_defaults()`, or construct geometry at module top-level in parametric
  models. Keep standalone execution and exports (`slidercad.main()` or
  `slidercad.run_model(..., export="stl")`) inside `if __name__ == "__main__":`.
- **`export_filename(params)` hook (optional)**: Returns a lowercase
  `snake_case` stem (without extension) reused by standalone runs and SliderCAD
  exports (sanitized via `export.sanitize_filename_stem` in the worker).

### 5.1 Export Layouts (`@export_layout`)

Most models need none of this: `create` returns the part as it prints, and that
is what is exported. An export layout is for a model whose finished object is
not what goes on the machine, such as an assembly whose parts print side by
side, or a part that is milled from both sides.

`create` then returns the parts assembled, and each function marked
`@export_layout` returns them as one machine wants them:

```python
from slidercad import export_layout


def create(params: ClampParams) -> dict[str, Part]:
    return {"Jaw": _jaw(params), "Screw": _screw(params)}


@export_layout("3D print")
def print_flat(parts: dict[str, Part]) -> dict[str, Part]:
    """Both parts on their flat sides."""
    return {**parts, "Screw": Rot(X=90) * parts["Screw"]}


@export_layout("CNC, back side", arrange=False)
def mill_back(parts: dict[str, Part], params: ClampParams) -> Part:
    """The jaw turned over, with its corner at the machine's zero."""
    return Pos(0, params.depth, params.thickness) * Rot(X=180) * parts["Jaw"]
```

**Parameter or layout?** If it changes the finished object, it is a parameter;
if it only prepares that object for a machine, it is an export layout.

- **Signature**: `(parts)` or `(parts, params)`. `parts` is a copy of what
  `create` returned, in the same shape, so a layout can move and relabel it
  freely. `params` is the object `create` was given. A model without a Params
  class (Tier 2) has none, so its layouts take `(parts)` or give `params` a
  default; one that requires it is an error on the schema (HTTP `422`). A
  function that cannot be called this way, an empty label, and the name
  `assembled` all fail at import.
- **Key, label and description**: the key is the function's name, which files
  and `--layout` use. The label is what the user reads, and the description is
  the first line of the docstring.
- **Which ones a model has**: those its own file defines, in that order. One
  imported from a component stays the component's. Plain scripts and specs have
  none.
- **It stays an ordinary function**: the decorator returns it unwrapped, so a
  model's layout can call a component's, as in
  `{"Lug": lug_print_flat(parts["Lug"], params.lug)}`. Called like that, it only
  runs its own code: parts are arranged once, for the model's own layout.

**Pieces.** What the parts are held in decides what is separate, in what
`create` returns as in what a layout returns:

- A `dict`, `list`, `tuple` or `NamedTuple` holds **separate pieces**. Each is
  arranged on its own, can be exported on its own, and gets its own file when
  there is one file per part. A piece is named by its key or field, or in a list
  by its `label`, else `Part_1`, `Part_2` (`Clip_1`, `Clip_2` in a list under
  the key `Clip`). A second piece called `Clip` is `Clip_2`.
- A `Part` or a `Compound` is **one rigid unit**, however many children it has.
  It stays together when arranged, while its coloured children are still drawn
  and written to 3MF as they are. Use one for parts that print joined or in
  place.

**Arranging.**

- `arrange=True` (default) puts the pieces the layout returns in a row along X,
  8 mm apart, each with its lowest point at `Z = 0`, and the row centred on
  `(0, 0)`. It never turns a piece, so the layout does that. There is no need to
  position them.
- `arrange=False` leaves every position as the layout returns it, for a machine
  whose zero matters. Nothing then checks that the pieces touch the bed.

**Assembled.** What `create` returns is always available too, under the key
`assembled`. `reference` geometry is shown only there, since that is where the
parts are in place. A model that has layouts does not have to return parts that
lie on the bed: only its arranged layouts are checked for that (see
[`check`](CLI.md#check-id-or-path)).

**File names.** On top of the stem from `export_filename`:

| Export                                | Name                                                     |
| ------------------------------------- | -------------------------------------------------------- |
| A model without layouts               | `clamp.stl`                                              |
| The first layout, as the usual export | `clamp.stl`                                              |
| Any other layout                      | `clamp_mill_back.stl` (`_<layout_key>`)                  |
| Assembled, in a model with layouts    | `clamp_assembled.stl`                                    |
| One file per part                     | `clamp_jaw.stl`, then `clamp_clip_2.stl` for a same name |

`slidercad-cli export` and `main()` export the first layout unless told
otherwise, and say so. So does the app's Export dialog when the parts on screen
are assembled; on a layout, it starts on that one. The worker has no such
default (see [§8](#8-export-formats--quality-presets)).

### 5.2 What is reused between edits

`create` and `reference` run in full on every edit, but SliderCAD may answer a
call that they make to an imported component's `create` with a copy of what it
returned before. A model needs nothing extra for this: it is ordinary Python,
and the component's `create` can be imported under any alias, through a package
`__init__.py`, or called via a helper in the component's own file.

- **What qualifies**: the `create` function of an imported module that declares
  `__role__ = "component"`, takes 15 ms or more, and returns a solid, a
  compound, or a tuple, list, dict or `NamedTuple` of them.
- **When it is reused**: when its arguments and every global, default, closure
  and class attribute its code reaches hold the same values as before, and
  SliderCAD recognises everything the code calls as deterministic. Values are
  compared by what they hold, so a new params object with the same fields is the
  same.
- **When it runs**: every time SliderCAD is not sure. That is so when the
  component, or code it calls, reads a file (a font given by `font_path` is
  one), the clock, a random number or an unrecognised object, imports inside a
  function, uses a decorator, partial or bound method, reads the `metadata` of a
  field, mutates what it was given or reads, prints, or takes geometry as an
  argument, and when it is called inside a builder (`with BuildPart()`) or
  `Locations`.
- **Operation history**: a copy lacks build123d's record of how the original was
  made, which `Select.LAST` and `Select.NEW` use. On a cache miss, the original
  shape is returned untouched (only a copy is stored in the cache). Whenever a
  model or any library module it imports names `Select`, `ShapeHistory` or
  `_history`, component reuse is disabled for that model. SliderCAD never runs a
  model twice on error.
- **Changed files**: everything builds again after a model, component, helper or
  preset file is saved, and after any other file in a library changes that a
  model may read, such as a STEP file, a font or a table. Notes (`.md`) and the
  export folder do not count. SliderCAD cannot watch a file outside your
  libraries: after changing one, use **Rebuild** (`Ctrl+R` / `⌘R`).
- **Exports never rely on it**: the app builds an export from scratch, with the
  code read again. If that gives other geometry than the 3D view had for the
  same values, SliderCAD says so, draws the model again, and no longer reuses
  its components until some of its code is edited. **Rebuild** uses nothing that
  was kept either.
- **Every reused result is a copy.** Moving, labelling or cutting what a
  component returned never changes what the next edit gets.
- **To gain the most**, put expensive reusable pieces in a
  `__role__ = "component"` module and pass its `create` only the values it uses.

This is only for the app's 3D view. `slidercad-cli` builds from scratch, except
for `slidercad-cli benchmark`, which
[shows what was reused](CLI.md#benchmark-id-or-file).

Reference geometry that takes longer than a quarter of a second is shown after
the parts. Until then, that of the values before stays on screen.

### 5.3 What a model prints

What a model prints or logs while it is imported and built is in the build
details: click the build time in the status bar, or **Building…** while the
build goes on, which also shows how far one that hangs got. It stays there after
a build fails or is cancelled.

- **Only code that runs prints.** A component that SliderCAD
  [reuses](#52-what-is-reused-between-edits) does not run. One that prints is
  never reused, so its output is there on every edit, but it also takes its full
  time on every edit: take the `print` out once you are done with it.
- **Printed on import**: a file is imported once, and what it printed then is
  repeated with each build until it is imported again.
- **Without a new build**: going back to values that SliderCAD still has the
  result of shows what was printed when it was built.
- **At most 16,000 characters** of each call (the import, `create`, `reference`
  and a layout) are kept, from its start.

---

## 6. `presets.json` & Per-Model Scoping

Three terms keep the preset vocabulary unambiguous:

- **Base** is the preset made of the code's field values. It is always present
  on a model or component, keyed `"base"`, and its `label`, `description`,
  `tags`, and `verification` live in `presets.json`'s `"base"` block (falling
  back to `"Base"` when omitted so bare or single-preset models still load).
  Because Base is treated like any other preset in the UI, models and components
  with presets should give `"base"` a clear `label` and `description` in
  `presets.json` in the same style as their other presets. A spec has no field
  values in code, so it has no Base.
- **Preferred** is the preset a model opens with: the library's `preferred`
  recommendation, overridden by the user's pin. Without either, a model opens on
  base, and a spec, which has none, on the first in its `presets.json`.
- **Default** keeps only its Python meaning: a dataclass field's default value.
  That is why `update-defaults` writes field defaults into source.

Library presets are plain JSON with no version envelope. Readers take the keys
they know and ignore the rest, so adding a field is always safe; during the
`0.y.z` alpha an incompatible change is allowed to break rather than being
negotiated through a version number. A known key has to hold the type shown
below, or `null` for a value that is not set: SliderCAD does not read a file in
which one holds anything else, such as a word where `tags` takes a list.

```json
{
	"tags": ["spool", "workshop"],
	"preferred": "prusa_spool_holder",
	"base": {
		"label": "Standard Spool Holder",
		"description": "44 mm spool hub retaining clip",
		"tags": ["standard"],
		"verification": {
			"status": "verified",
			"note": "Printed in PETG, clean fit"
		}
	},
	"presets": {
		"prusa_spool_holder": {
			"label": "Prusa Spool Holder (12.7mm)",
			"description": "Press-fit cap for 1/2-inch rod",
			"tags": ["spool", "prusa"],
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

- **Order**: presets are listed in the order `presets.json` gives them, after
  Base, so put them in the order a user should meet them (smallest size first,
  say). A user's own presets follow the library's. Saving a preset adds it at
  the end and keeps the rest in place; renaming one keeps its place.
- **Preferred preset (`preferred`)**: Optional preset key used as the model's
  starting preset instead of the base preset. A library may ship one in its
  `presets.json` as a recommendation; a user pin, stored in the user-scope file,
  takes precedence over it. `"base"` is not a valid value in a library's file —
  the base preset is the implicit state, written by omitting the key. A pin may
  name a preset defined in the opposite scope. Renaming a preset moves pins that
  name it, and a pin that no longer names an existing preset is cleared on the
  next rename or delete, with one limit: the library's own pin is only moved or
  cleared by changes to the library's presets, never by changes to the user's,
  so working with user-scope presets never writes into the library.
- **Component preset references (`component_presets`)**: Optional map from
  nested group path (e.g. `"pull_tab"`) to component preset key (e.g.
  `"heavy_duty"`). When resolving a preset, SliderCAD layers
  `model defaults → referenced component preset → sparse params overrides`.
  Saving a parent preset stores only the component preset key plus any per-field
  overrides beyond that component preset (omitting unchanged component fields).
  A path may reach into another component (`"latch.screw"`). That pick goes on
  top of the outer component's preset, and without one the group is on whatever
  the outer preset uses. An outer pick in the user's changes replaces the
  library preset's picks inside that group. A pick for an optional group that is
  off, or for a group inside one, turns that group on.
- **User presets and user changes**: the user-scope file has the same shape. A
  key there that the library does not define is a user preset of its own. A key
  the library also defines is the user's changes to that library preset: its
  `params` and `component_presets` are applied over the library preset, as a
  sparse diff against it, so a later fix to the library preset still reaches the
  user except in the fields the user changed. Its `label`, `description`, and
  `tags` come from the library preset unless the user's entry sets them; its
  `verification` is the user's own. The user-scope `"base"` block may likewise
  carry `params` and `component_presets`, the user's changes to the code's
  values; a library's `"base"` block never does, because Base's values live in
  the code (`update-defaults` changes them). It may have `links` (see below).
  Removing the user's entry reverts to the library preset (Revert to Library
  Preset), and deleting or renaming the library preset deletes or moves the
  user's changes with it. Creating a preset never takes a name or key that
  either scope already uses. A user preset of the user's own can move into the
  library's file under the same key (Move to Library Preset), keeping its
  metadata, values, and any pin naming it.
- **Spec presets**: a spec's catalog lives entirely in its presets, and every
  standalone preset (library or user-only) is complete: it sets every field,
  because there is no Base to fill in the rest (stored in full, never as a
  sparse diff). A user's changes layered over a library spec preset store only
  the fields that differ from it, like any other user layer. A preset that
  leaves a field out is reported by preset key and field name when the spec is
  opened, and the `base` block and `"base"` as a `component_presets` value are
  not available.
- **File scoping**:
    - Canonical model directory (`parent.name == file.stem`):
      `<dir>/presets.json`.
    - Shared-directory standalone script (`parent.name != file.stem`):
      `<dir>/<stem>.presets.json`.
    - User scope: `<config>/presets/<library_slug>/<model_slug>--<hash8>.json`,
      where the name is derived from the canonical model ID. These files
      additionally carry `"model": "<library_id>/<rel_local_id>"`, recording the
      model they belong to; library-scope files sit beside their model and so
      never carry it. SliderCAD watches these files, so one edited outside it,
      by an AI agent say, shows at once, and `slidercad-cli` reads them.
- **Moving a model**: library presets travel with the file. A user-scope file is
  keyed by a path, so when discovery no longer reports the ID it records, it is
  adopted by a discovered model in the same library with the same file stem and
  no user presets of its own. Only an unambiguous match is adopted, and an
  unmatched file stays on disk until its model reappears.
- **Deleting a model**: when a model is deleted through SliderCAD, its
  user-scope file is kept and marked with `"deleted_at"` (RFC 3339, UTC). No
  other model adopts a marked file. If a model with the same ID reappears,
  restored from the Trash for example, the mark is cleared and its presets, tags
  and pins are back. Otherwise the file is removed 90 days after the delete.
- **Read-only libraries**: a library with `"read_only": true` in SliderCAD's
  `config.json` takes user-scope presets only, including the user's changes to
  its presets. SliderCAD refuses to write its library preset files (including
  the base preset's verification) or its source. SliderCAD does watch a
  read-only library: a file that appears or changes there (an AI assistant
  writing directly to disk) is reported once, and the app offers to move new
  models into the first writable library. A move copies the model and its
  library presets file to the same relative path, rewrites the model's plain
  imports of the read-only library's own modules to that library's namespace
  (`from components.x import y` becomes
  `from <namespace>.components.x import y`; relative imports, imports of
  anything the library does not provide, and files moving with it stay as
  written), then removes the originals.
- **Variable links (`links`)**: Optional map from dotted field path (e.g.
  `"magnets.clearance"`) to variable name (e.g. `"magnet_clearance"`), in a
  preset entry or the `"base"` block. What the name stands for is in §6.1.
    - Only a visible number field (`int` or `float`) can have a link, not one
      that is hidden, driven by `bind=`, in a list or in a spec. An `int` field
      needs a whole number, and a fraction is never rounded.
    - Each layer's `links` apply after its `component_presets` and `params`, and
      `bind=` runs last, so bound fields follow a linked source. A layer never
      has both a link and a number in `params` for one field.
    - Whatever replaces a value replaces its link: a number in a layer above, a
      component preset picked for the group around it, or the group being
      switched off.
    - A link that cannot be used leaves the value below it in place and is
      reported.
- **Base links**: the `links` of a library's `"base"` block are part of the
  model's defaults, under Base and under every preset of the model. They apply
  to the class that the module's `create` takes, and the user's own `"base"`
  entry still changes only Base.

    ```json
    {
    	"base": {
    		"label": "Standard",
    		"links": { "magnets.clearance": "magnet_clearance" }
    	}
    }
    ```

    - **The numbers stay in the code**, so the model still runs as plain Python.
      When SliderCAD links Base to a variable or changes the variable, it writes
      the new number in the code too. `slidercad-cli check` warns when the two
      differ.
    - **Optional groups**: a Base link never switches a group on. In one that is
      off, it waits until the group is switched on. A link in a named preset
      does switch its group on, as a number in `params` would.

- **Links inside components**: a model that embeds a component also has the
  links of the component preset its `group()` is on, and of the component's
  Base, at any depth. They keep meaning the variables of the component's
  library. A field that the model sets itself is not linked: one named in
  `group(params=...)`, whatever its value, or one whose default is neither the
  number in the component's code nor that of its library's variable.
- **Verification statuses**: `"unverified"`, `"unusable"`, `"usable"`,
  `"verified"`.
- **Fail-closed parsing**: Malformed preset files raise an explicit error and
  are never silently overwritten.

### 6.1 Variables (`variables.json`)

A variable is a number with a name, which presets link fields to
([`links`](#6-presetsjson--per-model-scoping)). A library can have its own,
which everyone who has the library gets, and users can have theirs. They are
optional: a model needs none, and its code never mentions them.

- **Library variables (`<library_root>/variables.json`)**:
    ```json
    {
    	"variables": {
    		"magnet_clearance": {
    			"value": 0.1,
    			"unit": "mm",
    			"description": "Extra gap around magnet pockets"
    		}
    	}
    }
    ```
- **User variables (`<config>/variables.json`, beside `config.json`)**: those
  under `"global"` are for all libraries, and those under `"libraries"` for the
  one with that ID in SliderCAD.
    ```json
    {
    	"global": {
    		"magnet_clearance": { "value": 0.15, "unit": "mm" }
    	},
    	"libraries": {
    		"my-models": {
    			"magnet_clearance": { "value": 0.2, "unit": "mm" }
    		}
    	}
    }
    ```
- **Names and values**: a name is an ASCII identifier of up to 64 characters
  (`^[A-Za-z_][A-Za-z0-9_]*$`). `value` is a finite number, and `unit` and
  `description` are optional text.
- **Files**: no file means no variables. Unknown keys are ignored, and a mistake
  in a known one is an error. Writes are atomic (`tmp` + `rename`). SliderCAD
  does not write a file it cannot read: it copies it to
  `variables.json.corrupt.<timestamp>` and leaves it to be fixed.
- **Which value a link gets**: the first of
    1. the user's variable for the library that the preset belongs to,
    2. the user's global variable,
    3. the library's own variable.

    A link only ever means a variable of its own library, never one of a library
    it requires. To share a number across libraries, link it in a component and
    embed that. Where such a link shows in a model of another library, its name
    has the component's library in front (`slidercad-models/magnet_clearance`);
    files only hold plain names.

- **Scripts** use the library's own variables and nothing of the user's:
  [`load_preset`](#41-slidercad-package-helpers), and `group()` with `preset=`
  or `params=`. `slidercad-cli check` does the same.
- **Saving to the library**: a link to a variable that only the user has is
  saved there as a number, and stays a link in the user's own file. Where the
  library has the variable, its own number counts, never the user's.
- **Verification**: a `verified` preset was tested with the library's numbers.
  Where a user variable gives another one, the preset counts as changed by the
  user, and shows the user's own verification or none. Changing a library
  variable removes the status of each of the library's presets that it reaches,
  through Base and components too, and keeps the `note`. Changing a user
  variable does the same to the user's own verifications.
- **Renaming** a variable updates the links to it. Renaming a library's takes
  the user's variable for that library along.
- **Deleting** a library's variable puts its number in place of the links in the
  library's presets, and in the code for those of Base. A link in the user's
  presets stays when another variable of that name still gives it a value, and
  otherwise becomes the last number.
- **Read-only libraries**: their variables cannot be changed, but a user
  variable of the same name still counts over them.

---

## 7. Safe Source Default Updates (`update-defaults`)

SliderCAD can write modified parameter defaults back into `<model>.py` via
`POST /models/<id>/update-defaults`. A spec has no defaults in code to write, so
the request is refused for one
(`A spec has no defaults in its code to update: its values live in its presets.`):

- **UTF-8 & BOM safe**: Preserves UTF-8 BOM (`\xef\xbb\xbf`) if present and
  computes AST byte spans accurately.
- **Literal-only local edits with partial apply**: Only simple literal
  expressions (constants, signed ints/floats, flat literal lists/tuples) defined
  inside the model's own `.py` file are eligible, plus `group(...)` calls on the
  model's `@dataclass`:
    - Nullable local groups using `group(...)` can toggle `enabled=True` ↔
      `enabled=False` alongside local subfield default updates in the same pass.
    - External shared component and spec groups using `group(...)` can update
      `enabled=True`/`False`, `preset="<key>"`, and sparse `params={...}`
      overrides directly in the model's `.py` file without mutating the shared
      component file. Switching a group on or off changes only `enabled=`, so
      its `preset=` and `params=` stay for the next time it is on.
    - A spec inside a component that is on another preset than the component
      gives it is reported under `unsupported` (`nested_spec_preset`), because
      `params=` cannot hold a spec's preset or values (§4.1). Switching an
      optional one off is written as `params={"screw": None}`.
    - A field that `bind=` sets is never written: it follows its source. A field
      of a local group that the group's own `params=` sets is reported under
      `unsupported` (`set_by_group_params`), because the class's default would
      have no effect.
    - Non-`group(...)` external shared component dataclasses, computed
      expressions (`a + b`), `Enum` defaults, and `param_list` factories are
      reported under `unsupported` with structured metadata (`reason_code`,
      `owner_class`, `in_library`, and optional `source_rel_path` /
      `source_file` for in-library components). When both local and unsupported
      fields are changed, applying updates writes only the local literals and
      leaves external/unsupported fields untouched; when zero local fields can
      be updated, apply fails closed without touching disk.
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
- **`layout`**: the key of an [export layout](#51-export-layouts-export_layout).
  Left out, `""` and `"assembled"` all mean the assembled parts; an unknown key
  returns HTTP `400`. `render` and `export-name` take it too, and a model's
  layouts are in `layouts` in its schema.
- **`parts`**: a list of the pieces to export, by the names that `render` gives
  in its own `parts`. An empty list or an unknown name returns HTTP `400`.
- **`separate_files`**: `true` for one file per piece. They are written to
  `output_dir`, or returned as a zip without one. `output_path`, which names a
  single file, returns HTTP `400` with it. `stem_override` replaces the stem in
  their names, in lowercase as the model's own is. When some of the files are
  already in `output_dir`, nothing is written and HTTP `409` names them in
  `existing`, unless `replace_existing` is `true`. The app asks before it sends
  that.

A layout that fails returns HTTP `500` with `"stage": "layout"`. The assembled
parts can still be rendered and exported.

---

## 9. Checking a Model

`slidercad-cli check <id or path>` runs this contract's checks without the app:
the role and naming rules (§2), side-effect-free imports (§5), the schema (§4),
and `presets.json` (§6), and the README's parameter headings (§1), then builds
the defaults, every preset, their export layouts and `reference`, and runs every
dynamic-value function on each preset. With `--sliders` it also moves each
control to its ends and builds, so a value that breaks the part is found before
a user reaches it. What the user has saved for the model is checked too, as
warnings that never fail the library. `slidercad-cli preview <id or file>`
renders a model to a PNG. Commands, options, exit codes and the `--json` shape
are in [`CLI.md`](CLI.md).
