# SliderCAD Model Contract: Authoring Guide

How to write a model that SliderCAD opens with a full parameter form. The
complete specification is
[`MODEL_CONTRACT.md`](https://github.com/slidercad/slidercad/blob/main/docs/MODEL_CONTRACT.md).

## Layout

A library is any folder added to SliderCAD. **No directory name carries
meaning**: a model is found wherever it sits, and its role is declared in the
file itself. Follow the layout the library already uses.

- Models: `<model_name>/<model_name>.py` at the library root, with optional
  `presets.json` and `README.md`. A `models/` wrapper is supported but no longer
  the default, so match whatever the library already does.
- Reusable sub-components: `components/<component_name>/<component_name>.py`, or
  beside the models that embed them (`gridfinity/clip.py`). Either way they
  declare `__role__ = "component"`. See [`components.md`](components.md).
- Helpers: library-specific helpers can live anywhere (e.g. `helpers.py` or
  beside the models they serve). No folder name hides a file, so a helper that
  would otherwise look like a model declares `__role__ = "helper"` to stay out
  of the sidebar. That means a module-level `build123d` import or `show()` call.
  A helper can also define a reusable `@dataclass` with `param()` for shared
  inline controls (like fastener holes or alignment tabs) that models include
  via `group(...)`. A helper that imports `build123d` only inside its functions
  is never mistaken for a model and needs no declaration.
- Nest deeper only when several models share a vocabulary (`gridfinity/`). Any
  depth works.

If a file's name appears in an `import`, its folder is part of its name: moving
it means updating every importer, and every folder on that path must be a valid
Python identifier. A model nobody imports can be moved anywhere, whatever its
folders are called.

The library root is on `sys.path`, so sibling folders within the same library
import by their directory name (`from components.pull_tab import PullTabParams`,
`from gridfinity.clip import ClipParams`) with no `__init__.py` needed. The root
is appended, not prepended, so the standard library and installed packages
always win a name clash: do not give a root-level folder an `__init__.py` and a
name like `platform`, `socket`, or `slidercad`, because nothing could import it.

To import from **another** registered library, use its library namespace
(`from slidercad_models.components.pull_tab import ...`) rather than bare
`components.*`, and call `register_libraries(__file__)` from `slidercad` if the
file also runs standalone via `python model.py` (it also adds the active library
root to `sys.path` for intra-library `components.*` imports). An optional
`library.json` at the library root declares
`{"id": "...", "source": "...", "requires": [...]}` so imports remain
independent of folder names. A file's own plain imports keep resolving inside
its own library when another library imports it, so files written for one
library work unchanged when shared.

## Declaring role

An optional module-level string literal, read without executing the file. Omit
it for a regular model — no directory name changes a file's role.

```python
__role__ = "component"  # or "spec"; omit for "model", the default
```

- `__role__ = "component"` marks a printable part meant to be embedded in other
  models.
- `__role__ = "spec"` marks a catalog of values describing something real: a
  physical standard, a part you bought. It holds values and nothing else:
    - Its `*Params` `@dataclass` has **fields without defaults**
      (`param(unit="mm")`), and its `presets.json` holds every preset
      **complete**, setting every field, with `preferred` naming the one to open
      on. There is no Base preset.
    - It must not import `build123d` or define `create_<name>` or
      `preview_<name>`, and it never renders or exports. Computed values such as
      an `@property` are fine. Geometry the values describe goes in a component
      that takes the spec as a group.
    - A model links it with `group(SpecParams, preset="<key>")`. `preset=` is
      required: it names the spec preset the model was designed around. Its
      sliders are hidden by default so the parent shows a compact preset picker
      unless `show=` or `hide=` is passed.
    - Its preset keys are its public API: models name them, so do not rename or
      remove one casually.

    Whether something should be a spec at all is covered in
    [`components.md`](components.md#spec-helper-or-plain-parameters).

| Kind          | `__role__`               | Holds     | Fields and presets                                 | `create_<name>` / `build123d` |
| :------------ | :----------------------- | :-------- | :------------------------------------------------- | :---------------------------- |
| **Model**     | _(omitted)_ or `"model"` | Geometry  | Fields have defaults; Base plus presets            | Required                      |
| **Component** | `"component"`            | Geometry  | Fields have defaults; Base plus presets            | Required                      |
| **Spec**      | `"spec"`                 | Values    | Fields without defaults; complete presets, no Base | Neither                       |
| **Helper**    | `"helper"`               | Functions | Shared code; never discovered                      | Any                           |

- Both affect the sidebar's row icon, sort order (models → components → specs),
  and `is:component` / `is:spec` searches, not importability.

It does not change the model's ID, so adding or removing it is safe at any time.
Moving the file does change its ID.

## Tags

Models and presets can declare tags in `presets.json` for _Browse by: Tag_ and
`tag:<name>` searches (folder names never become tags):

- **Model tags**: optional top-level `"tags": ["gridfinity", "storage"]` array
  in `presets.json`, inherited by every preset of that model. Users can also add
  personal model tags in SliderCAD (stored in user-scope preset settings, even
  for read-only libraries).
- **Preset tags**: optional `"tags": ["..."]` array on a preset entry in
  `presets.json`. A preset's effective tags are its model's tags plus its own
  `tags`.
- **Normalization**: tags are deduplicated by slug (trimmed, lowercased,
  non-alphanumeric runs replaced with `-`), keeping the first-seen display
  label.

## Required shape

- Names are the contract and nothing is guessed. For `my_bracket.py` the
  entrypoint is exactly `create_my_bracket` and the parameters class is
  `MyBracketParams`, matched case-insensitively with underscores dropped, so
  `tslot_profile.py` may define `TSlotProfileParams` and `usbc_mount.py` may
  define `USBCMountParams`. A differently named function (`build`, `generate`,
  `create`, or another `create_*`) is not an entrypoint, and a differently named
  class is not the parameters class; the file shows as a plain script with a
  banner naming the rename that fixes it. Extra `create_*` helper functions are
  fine. A character a Python name cannot hold becomes an underscore
  (`cable-clip.py` takes `create_cable_clip`). Renaming a file in SliderCAD
  renames these for you.
- A `<Model>Params` `@dataclass` is the single source of truth for parameters.
- A syntax error never hides a model: SliderCAD keeps the row, shows the error,
  and restores the parameter form once the file parses again. Do not work around
  a broken file by renaming or moving it.
- No command-line argument parsing: no `argparse`, no `click`, no `sys.argv`.
  Parameters live solely in the `<Model>Params` dataclass.
- `create_<model>(params: <Model>Params) -> Part | Compound | Solid` returns
  geometry with no side effects.
- Importing the file does nothing else: no top-level geometry, file writes or
  viewer imports. Standalone code goes under `if __name__ == "__main__":`.
- Optional `export_filename(params) -> str` returns a lowercase `snake_case`
  name without extension.

## File skeleton

Import parameter and runner helpers directly from the zero-dependency
`slidercad` package (bundled in SliderCAD, installed automatically in its
managed Python environment, and available on PyPI via `pip install slidercad`).
If the model also imports local `components.*` or another library and should run
standalone with `python <model>/<model>.py`, call `register_libraries(__file__)`
before those imports.

```python
from __future__ import annotations

from dataclasses import dataclass

from build123d import *
from slidercad import param


@dataclass
class BlockParams:
    size: float = param(20.0, unit="mm", min=5.0, step=0.1)


def create_block(params: BlockParams) -> Part:
    with BuildPart() as block:
        Box(params.size, params.size, params.size)
    return block.part


def export_filename(params: BlockParams) -> str:
    return f"block_{params.size:g}mm"


if __name__ == "__main__":
    from slidercad import run_model

    params = BlockParams()
    run_model(create_block(params), export_filename(params))
```

To run a saved preset instead of the defaults, use
`params = load_preset(BlockParams, "<key>")` (import `load_preset` from
`slidercad`): it builds the values SliderCAD shows when you pick that preset.

`run_model`'s signature is
`run_model(part, stem, *, preview=None, stl=False, step=False, threemf=False, output_dir=None, show_part=True)`.
It exports requested formats to `<library_root>/exports/` (exporting `part`
only) and previews in `ocp_viewer` / `ocp_vscode` when installed. `stl`, `step`,
and `threemf` all default to `False`; pass `stl=True`, `step=True`, or
`threemf=True` when running a script directly to write export files.

## Parameters

Use the helpers from `slidercad`:

- `param(default, ...)` and `param_list(factory, ...)` accept `label`, `desc`,
  `unit`, `min`, `max`, `step`, `item_label` and `when`. Leave out `default`
  only in a spec; anywhere else a field without a default is an error.
- `group(SubParams, ...)` nests a parameter group, reusable component, or spec;
  `show=(...)` / `hide=(...)` scopes which child fields appear in the UI.
  `preset="<key>"` is required for a spec. `bind={"child_field": "path"}` keeps
  a child field equal to a value of the class declaring the group, and hides it.
- Optional `preview_<stem>(params)` (and `show_reference(...)` in plain scripts)
  returns translucent context geometry in the same coordinate frame; SliderCAD
  excludes it from exports and printable bounding boxes. Share placement math
  via a small `_layout(params)` helper.
- `@base_preset("<Label>", desc="...")` goes on the root `<Model>Params` class
  only and names defaults that match a real object. Not on a spec: it has no
  Base.

If you need zero third-party imports (not even `slidercad`), plain
`dataclasses.field(metadata=...)` works identically — the help text key there is
`description`, not `desc`. See
[Example without helpers](#example-without-helpers).

SliderCAD reads types and field metadata, never `#` comments.

- `Literal[...]` or an `Enum` becomes a dropdown.
- `Optional[T]` with a `None` default becomes an automatic value.
- A nested dataclass becomes a section. Give optional features an
  `enabled: bool` field, or declare the group nullable
  (`SubParams | None = group(SubParams, enabled=False)`).
- `when={"<field_or_path>": <value_or_list>}` shows a field conditionally. See
  [`when` paths](#when-paths).

## Parameter conventions

These apply to the `slidercad` helpers.

| Item        | Rule                                                                                 |
| :---------- | :----------------------------------------------------------------------------------- |
| `desc`      | Help text.                                                                           |
| `label`     | Overrides the automatic field label. Use it only when the automatic one reads badly. |
| `unit`      | Shown as a badge.                                                                    |
| `step`      | `0.1` for mm lengths.                                                                |
| Auto values | `Optional[float] = param(None, ...)`, computed in `create_<model>` when `None`.      |
| Lists       | `param_list(...)`.                                                                   |
| Long calls  | Put `param(...)` on multiple lines when it has more than about 3 keywords.           |

### `when` paths

- A bare key is relative to the current nested group.
- A dotted key starts at the root `<Model>Params`.

```python
from dataclasses import dataclass
from typing import Literal

from slidercad import base_preset, group, param


@dataclass
class CoreParams:
    shape: Literal["round", "square"] = param("round")


@dataclass
class HoleParams:
    enabled: bool = param(False)
    diameter: float = param(
        4.0,
        unit="mm",
        min=1.0,
        step=0.1,
        when={"enabled": True},  # bare: HoleParams.enabled
    )
    corner_inset: float = param(
        3.0,
        unit="mm",
        min=1.0,
        step=0.1,
        when={"core.shape": "square"},  # dotted: from the root
    )


@base_preset("Small Knob", desc="Matches a 6 mm shaft")
@dataclass
class KnobParams:
    core: CoreParams = group(CoreParams)
    hole: HoleParams = group(HoleParams)
```

## Defaults SliderCAD can save back

SliderCAD can write changed defaults into the model file. Keep field defaults as
plain literals: numbers, strings, booleans, `None`, and flat lists or tuples.

These cannot be updated from the app:

- Computed expressions such as `a + b`.
- `Enum` defaults. Prefer `Literal[...]`.
- `param_list` factories.

## Example without helpers

```python
from dataclasses import dataclass, field

from build123d import *


@dataclass
class SpacerParams:
    diameter: float = field(default=20.0, metadata={"unit": "mm", "min": 5.0, "step": 0.1})
    height: float = field(default=5.0, metadata={"unit": "mm", "min": 1.0, "step": 0.1})
    hole: float = field(default=4.2, metadata={"unit": "mm", "min": 0.0, "step": 0.1, "description": "0 for no hole"})


def create_spacer(params: SpacerParams) -> Part:
    with BuildPart() as spacer:
        Cylinder(radius=params.diameter / 2, height=params.height)
        if params.hole > 0:
            Cylinder(radius=params.hole / 2, height=params.height, mode=Mode.SUBTRACT)
    return spacer.part


def export_filename(params: SpacerParams) -> str:
    return f"spacer_{params.diameter:g}x{params.height:g}mm"


if __name__ == "__main__":
    params = SpacerParams()
    export_stl(create_spacer(params), f"{export_filename(params)}.stl")
```

## Presets

`presets.json` sits beside the model:

```json
{
	"presets": {
		"tall": {
			"label": "Tall",
			"description": "10 mm standoff",
			"params": { "height": 10.0 }
		}
	}
}
```

The **base** preset is the one made of the code's field values; it is always
present and keyed `base`, except on a spec, which has none. The **preferred**
preset is the one the model opens with (a spec's first preset when none is
named). A **default** is only a dataclass field's default value. The app lists
presets in the order `presets.json` gives them, so write them in the order a
user should meet them.

Optional keys:

| Key                 | Where                        | Value                                                                                                                                                                             |
| :------------------ | :--------------------------- | :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| `base.verification` | Top level, beside `presets`  | `{ "status": "...", "note": "..." }` for the base preset (the code's field values)                                                                                                |
| `verification`      | Inside a preset              | Same shape, for that preset                                                                                                                                                       |
| `tags`              | Top level or inside a preset | Optional list of tag strings (`["rc", "tlr"]`). Top-level tags apply to the model and all its presets; per-preset tags add to them.                                               |
| `component_presets` | Inside a preset              | Group path to component preset key. See [`components.md`](components.md).                                                                                                         |
| `preferred`         | Top level, beside `presets`  | Preset key to open the model with instead of the base preset. Omit it to use the base preset; `"base"` is not a valid value. A user's own pin overrides it. A spec should set it. |

`status` is `unverified`, `unusable`, `usable` or `verified`. It records a
real-world verification result (such as a test print or datasheet/caliper
check), so do not claim one the user has not reported.

Store only values that differ from the defaults, except in a spec, whose presets
are each complete. Do not put preset dictionaries in Python. Never commit
generated `.stl`, `.step`, `.stp` or `.3mf` files.

Keep the initial set small: 2–4 presets that demonstrate the model's core
capabilities, not a large speculative catalog. Ask the user before adding more.

For fit-critical parts (enclosures, caddies, caps, clips, brackets), include a
fast **test-fit** preset where feasible, such as a thin ring, collar or
cross-section slice that checks the fit against the real object before the full
part is printed.
