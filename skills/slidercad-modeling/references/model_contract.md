# SliderCAD Model Contract: Authoring Guide

How to write a model that SliderCAD opens with a full parameter form. The
complete specification is
[`MODEL_CONTRACT.md`](https://github.com/slidercad/slidercad/blob/main/docs/MODEL_CONTRACT.md).

## Layout

A library is any folder added to SliderCAD. **No directory name carries
meaning**: a model is found wherever it sits, and its role is declared in the
file itself. Follow the layout the library already uses.

- Models: `<model_name>/<model_name>.py` at the library root, with optional
  `presets.json` and `README.md`. SliderCAD shows that README beside the model's
  parameters: write it in plain Markdown with relative links and images, and
  units as text (`45°`, `0.8 mm`) rather than TeX, which the app shows as
  written. A `models/` wrapper is supported but no longer the default, so match
  whatever the library already does.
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

Any value but `"model"`, `"component"`, `"spec"` and `"helper"` is an error.

- `__role__ = "component"` marks a printable part meant to be embedded in other
  models.
- `__role__ = "spec"` marks a catalog of values describing something real: a
  physical standard, a part you bought. It holds values and nothing else:
    - It defines exactly one `@dataclass` whose name ends in `Params`. Plain
      helper dataclasses for nested groups may live beside it, named without
      that suffix (`ScrewHead`). **Required fields have no default**
      (`param(unit="mm")`). Optional plain fields (`T | None = param(None)`) and
      optional variant groups (`group(Sub, enabled=False)`) default to `None`;
      required groups (`group(Sub)`) have no default. Non-`None` defaults are
      errors. Its `presets.json` holds every preset **complete**, setting every
      required field (including inside any present group), with `preferred`
      naming the one to open on. There is no Base preset; unset optional fields
      show `Not set` in the spec view.
    - It must not import `build123d` or define `create` or `reference`, and it
      never renders or exports. Computed values such as an `@property` are fine.
      Geometry the values describe goes in a component that takes the spec as a
      group.
    - A model links it with `group(SpecParams, preset="<key>")`. `preset=` is
      required: it names the spec preset the model was designed around. The
      parent shows one field, a preset picker; `show=`, `hide=`, `params=` and
      `bind=` are errors. A size the spec lacks is a new preset in the spec, and
      an adjustment such as a clearance is a parameter of the model's own.
    - Its preset keys are its public API: models name them, so do not rename or
      remove one casually.

    Whether something should be a spec at all is covered in
    [`components.md`](components.md#spec-helper-or-plain-parameters).

| Kind          | `__role__`               | Holds     | Fields and presets                                                           | `create` / `build123d` |
| :------------ | :----------------------- | :-------- | :--------------------------------------------------------------------------- | :--------------------- |
| **Model**     | _(omitted)_ or `"model"` | Geometry  | Fields have defaults; Base plus presets                                      | Required               |
| **Component** | `"component"`            | Geometry  | Fields have defaults; Base plus presets                                      | Required               |
| **Spec**      | `"spec"`                 | Values    | Required fields without defaults, optional `None`; complete presets, no Base | Neither                |
| **Helper**    | `"helper"`               | Functions | Shared code; never discovered                                                | Any                    |

`__role__` sets the sidebar's row icon, sort order (models → components → specs)
and `is:component` / `is:spec` searches. It does not change whether the file can
be imported or its ID, so adding or removing it is safe at any time. Moving the
file does change its ID.

## Tags

Models and presets can declare tags in `presets.json` for _Browse by: Tag_ and
`tag:<name>` searches (folder names never become tags):

- **Model tags**: optional top-level `"tags": ["gridfinity", "storage"]` array
  in `presets.json`, inherited by every preset of that model. Users can also add
  personal model tags in SliderCAD (stored in user-scope preset settings, even
  for read-only libraries).
- **Preset tags**: optional `"tags": ["..."]` array on a preset entry (or on
  `"base"`) in `presets.json`. A preset's effective tags are its model's tags
  plus its own `tags`.
- **Normalization**: tags are deduplicated by slug (trimmed, lowercased,
  non-alphanumeric runs replaced with `-`), keeping the first-seen display
  label.

## Required shape

- The function that builds the part is called `create` in every file, whatever
  the file is called, and its `params` is annotated with a `@dataclass` defined
  in the same file: `def create(params: MyBracketParams) -> Part:`. The
  annotation is how SliderCAD finds the class, so never leave it out. Any other
  argument needs a default.
- Any other name (`build`, `create_my_bracket`) is not the model. The file then
  shows as a plain script, with a banner saying what to write instead. Extra
  `create_*` helper functions are fine.
- A `<Model>Params` `@dataclass` is the single source of truth for parameters.
- A syntax error never hides a model: SliderCAD keeps the row, shows the error,
  and restores the parameter form once the file parses again. Do not work around
  a broken file by renaming or moving it.
- No command-line argument parsing: no `argparse`, no `click`, no `sys.argv`.
  Parameters live solely in the `<Model>Params` dataclass.
- `create(params: <Model>Params) -> Part | Compound | Solid` returns geometry
  with no side effects.
- Importing the file does nothing else: no top-level geometry, file writes or
  viewer imports. Standalone code goes under `if __name__ == "__main__":`.
- Optional `export_filename(params) -> str` returns a lowercase `snake_case`
  name without extension.
- Optional functions marked `@export_layout` prepare the parts for a machine.
  See [Export layouts](#export-layouts-export_layout).

## File skeleton

Import parameter and runner helpers directly from the zero-dependency
`slidercad` package (bundled in SliderCAD, installed automatically in its
managed Python environment, and available on PyPI via `pip install slidercad`).
If the model also imports local `components.*` or another library and should run
standalone with `python <model>/<model>.py`, call `register_libraries(__file__)`
before those imports.

```python
"""Plain cube for testing a printer's dimensions."""

from __future__ import annotations

from dataclasses import dataclass

from build123d import *
from slidercad import param


@dataclass
class BlockParams:
    size: float = param(20.0, unit="mm", min=5.0, step=0.1)


def create(params: BlockParams) -> Part:
    with BuildPart() as block:
        Box(params.size, params.size, params.size)
    return block.part


def export_filename(params: BlockParams) -> str:
    return f"block_{params.size:g}mm"


if __name__ == "__main__":
    from slidercad import main

    main()
```

`main()` runs the model as a script: `python block.py` builds the defaults and
shows them in `ocp_viewer` / `ocp_vscode` when installed, `--preset <key>`
builds a preset, `--export stl,3mf` writes files, `--no-show` skips the viewer
and `--list-presets` lists the presets. `--layout <key>` and `--list-layouts` do
the same for export layouts. From another script,
`load_preset(BlockParams, "<key>")` returns the parameters of a preset, layered
exactly as SliderCAD layers them. Keyword arguments change fields on top of it:
`load_preset(BlockParams, "<key>", width=50, lug={"clearance": 0.3})`. A nested
group takes an instance (for a spec, `load_preset(SpecParams, "<key>")`), a dict
of only the fields to change, or `None` to switch an optional one off.

For plain scripts or custom `__main__` blocks, `run_model`'s signature is
`run_model(part, stem, *, preview=None, export=None, output_dir=None, show=True)`.
It exports requested formats (`"stl"`, `"step"`, `"3mf"`, or an iterable of
them, default `None`) to `<library_root>/exports/` (exporting `part` only) and
previews in `ocp_viewer` / `ocp_vscode` when installed.

## Parameters

Use the helpers from `slidercad`:

- `param(default, ...)` and `param_list(factory, ...)` accept `label`,
  `description`, `unit`, `min`, `max`, `step`, `item_label`, `when` and
  `callout`. `min` and `max` are soft bounds that set the slider and stepper
  range (typed values may go past them with a warning), and `min`, `max`, `when`
  and `callout` can be functions (see
  [Dynamic limits](#dynamic-limits-and-compatible-presets)). Leave out `default`
  only in a spec; anywhere else a field without a default is an error.
- `group(SubParams, ...)` nests a parameter group, reusable component, or spec;
  `show=(...)` / `hide=(...)` scopes which child fields appear in the UI, except
  for a spec. `preset="<key>"` is required for a spec.
  `bind={"child_field": "path"}` keeps a child field equal to a value of the
  class declaring the group, and hides it. It binds when the class is built and
  when the source or the group is assigned. `compatible=lambda s, p: ...` on a
  spec group greys out presets that do not fit. On an optional spec
  (`Spec | None`, `enabled=False`), `preset=<function of the params>` means Auto
  (see below). A group takes `callout` too.
- `callout=` is a short note always shown under a parameter, list or spec
  picker, or at the top of a group's section (it folds away with the section).
  Pass a string, which is an `"info"` note, or a `(severity, text)` tuple with
  `"info"`, `"warning"` or `"critical"`:

    ```python
    wall: float = param(1.2, unit="mm", callout=("warning", "Print in PETG: PLA cracks here"))
    insert: InsertParams = group(InsertParams, preset="m3", callout="Press in with a soldering iron")
    ```

    A wrong severity, order or type is an error when the file is imported, and
    empty text shows nothing. When a short fact is enough, put it in the option
    or preset name first (`"M3 (heat-set insert)"`), and explain what changing
    the value does in `description`. Keep `callout` for critical maker facts
    (hardware, fragility, print warnings) that must be seen without hovering. On
    a group with an `enabled` field, put it on the group: that field's own is
    not shown.

If you need zero third-party imports (not even `slidercad`), plain
`dataclasses.field(metadata=...)` works identically. See
[Example without helpers](#example-without-helpers).

SliderCAD reads types and field metadata, never `#` comments.

- `Literal[...]` or an `Enum` becomes a dropdown.
- `Optional[T]` with a `None` default becomes an automatic value.
- A nested dataclass becomes a section. Give optional features an
  `enabled: bool` field, or declare the group nullable
  (`SubParams | None = group(SubParams, enabled=False)`).
- `when={"<field_or_path>": <value_or_list>}` shows a field conditionally. See
  [`when` paths](#when-paths).

## Reference geometry (`reference`)

To show what the part fits against (an extrusion, a wall, a magnet in its
pocket, the object it holds), define an optional `reference(params)` beside
`create`. A plain script passes the same shapes to `show_reference(...)`.

- **Never return it from `create`**, not even in a component opened on its own.
  Whatever `create` returns is exported, counted in the part's size, and picked
  up by any model that inserts it; a see-through colour does not change that.
  SliderCAD leaves `reference` out of all three.
- It returns only the reference shapes, in the same coordinate frame. Share
  placement math through a small `_layout(params)` helper.
- Give each shape a `label` starting with `Reference`, such as
  `"Reference Extrusion"`. It names the shape in the viewport's tree.
- **Choose its opacity by where it sits:**

| The reference...                                                   | Colour                                             | Drawn as              |
| :----------------------------------------------------------------- | :------------------------------------------------- | :-------------------- |
| Surrounds or covers the part: an extrusion, a wall, a panel, a bin | Set none                                           | Standard gray, at 25% |
| Sits inside the part: a magnet, nut, bearing or insert in a pocket | `shape.color = Color(0.55, 0.58, 0.64)` (no alpha) | Standard gray, solid  |

A solid shape around the part would hide it, and a see-through one in a pocket
all but disappears. Keep to the standard gray, so reference geometry looks the
same in every model, unless two references need telling apart. A colour's alpha
is its opacity, and a colour without one is solid, so a coloured reference that
covers the part needs an alpha: `Color(0.35, 0.62, 0.85, 0.25)`.

```python
def reference(params: LabelParams) -> Compound:
    """Show the magnets in their pockets."""
    magnet = Solid.make_cylinder(params.magnet.diameter / 2, params.magnet.thickness)
    magnet.label = "Reference Magnet"
    magnet.color = Color(0.55, 0.58, 0.64)  # solid, because it sits in a pocket
    return Compound(children=[Pos(x, y) * magnet for x, y in _layout(params).magnets])
```

## Export layouts (`export_layout`)

Leave this out unless the finished object is not how its parts go on the
machine: an assembly whose parts print side by side, or a part milled from both
sides. A part that prints the way `create` returns it needs no layout.

**If it changes the finished object, it is a parameter; if it only prepares that
object for a machine, it is an export layout.** Width, hole size and the
clearance between parts are parameters. Turning a part onto its flat side,
printing four clips at once, and leaving out the parts that are bought are
layouts.

`create` returns the parts assembled, where they go. Each layout takes them and
returns them as one machine wants them:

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

- The function takes `(parts)`, or `(parts, params)` when it needs a value.
  `parts` is a copy of what `create` returned, so it can be changed freely. A
  model without a Params class has no `params` to give: use `(parts)`.
- Its name is the key used in file names and by `--layout`, so give it a plain
  one such as `print_flat`, never `assembled`. The label and the first line of
  the docstring are what the user reads.
- Put the layout used most first: it is what `slidercad-cli export` writes,
  under the plain name (`clamp.stl`). Others add their key
  (`clamp_mill_back.stl`), and the assembled parts add `_assembled`.
- **What holds the parts decides what is separate**, in `create` and in a
  layout:
    - A `dict`, `list`, `tuple` or `NamedTuple` holds separate pieces. Each is
      placed on its own and can be exported on its own, in a file named after it
      (`clamp_jaw.stl`; a second `Clip` is `clamp_clip_2.stl`). Prefer a `dict`
      or `NamedTuple`, which names them.
    - A `Part` or `Compound` is one rigid unit. It stays together, and its
      coloured children keep their colours in the app and in 3MF. Use a
      `Compound` for parts that print in place or joined.
- `arrange=True`, the default, sets the pieces on the bed at `Z = 0` in a row
  along X, 8 mm apart and centred on the origin. Only turn the pieces; do not
  position them. For four of a clip, return `{"Clip": [parts["Clip"]] * 4}`,
  whose pieces are `Clip_1` to `Clip_4`.
- `arrange=False` leaves every piece where the function puts it, for a CNC zero
  or a nest of your own. `check` then does not look at whether it touches the
  bed.
- Reference geometry belongs to the assembled parts and is not shown in a
  layout.
- `@export_layout` returns the function as it was, so a model can use a
  component's layout in its own:
  `{"Lug": lug_print_flat(parts["Lug"], params.lug)}`. A component's layouts are
  not listed in a model that imports them.

## Parameter conventions

These apply to the `slidercad` helpers.

| Item          | Rule                                                                                  |
| :------------ | :------------------------------------------------------------------------------------ |
| `description` | Help text: what changing the value does, or how to measure it, in one short sentence. |
| `label`       | Overrides the automatic field label. Use it only when the automatic one reads badly.  |
| `unit`        | Shown as a badge.                                                                     |
| `step`        | `0.1` for mm lengths.                                                                 |
| Auto values   | `Optional[float] = param(None, ...)`, computed in `create` when `None`.               |
| Lists         | `param_list(...)`.                                                                    |
| Long calls    | Put `param(...)` on multiple lines when it has more than about 3 keywords.            |

### `when` paths

- A bare key is relative to the current nested group, falling back to the root
  `<Model>Params` if not found on the group.
- A dotted key starts at the root `<Model>Params`.
- Invalid paths, unknown `Literal`/`Enum` choices, or incompatible value types
  fail when the model loads instead of hiding the field silently.

```python
from dataclasses import dataclass
from typing import Literal

from slidercad import group, param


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


@dataclass
class KnobParams:
    core: CoreParams = group(CoreParams)
    hole: HoleParams = group(HoleParams)
```

## Dynamic limits and compatible presets

`min`, `max`, `when` and `callout` accept a function of the params, and a spec
group accepts `compatible`. Prefer static values. Add a limit or condition only
where a control would otherwise silently do nothing, such as a cutout wider than
the layout leaves room for, and a `callout` function only for a note that
applies to some values and not others.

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

- `min` and `max` return a finite number. `when` returns true or false.
  `compatible(s, p)` runs once per preset, with `s` the spec built from that
  preset. It returns `False` or a string (the reason shown) when the preset does
  not fit, and anything else (`True`, `None`) when it fits, so a helper that
  returns a problem or `None` works as it is. Only a spec group takes
  `compatible`.
- `callout` returns a string or a `(severity, text)` tuple, or `None` or empty
  text to show nothing:
  `callout=lambda p: ("critical", "Too thin to print") if p.lip < 0.8 else None`.
- **`p` is the params of the model or component that declares the field.** In a
  model's own groups and helper groups it is the model's root params
  (`p.layout.sets`). Inside a linked component it is that component's params. A
  group's own `when`, `compatible`, `preset` or `callout` is declared in the
  parent and gets the parent's `p`.
- `p` holds the raw values on screen, never another field's limited value.
- They run only in SliderCAD, in the worker, on every value change, apart from
  builds. Keep them **cheap and pure**: arithmetic on parameters, no geometry,
  no files. Make one call into a helper the geometry also uses, so the limit and
  the geometry cannot disagree. The helper may come later in the file. If it
  must try other values (the widest setting that still changes the part), have
  the layout code take them as arguments rather than read them from `p`. A plain
  script never calls them.
- **Values are never rewritten**, whether a limit is fixed or a function.
  SliderCAD widens the slider and shows a warning if a value is past it; a
  preset that stops fitting stays selected with its reason. **Clamp or reject in
  the geometry** too.
- **Auto**: `preset=lambda p: ...` (or a named function) on an optional spec
  shows one dropdown with no toggle. The first entry is `Auto (<preset>)`, the
  preset the function picks now; choosing a preset overrides it and choosing
  Auto sets the value back to `None`. A static `preset="m5"` on an optional spec
  still means an ON/OFF feature. **SliderCAD never fills in `None`:** your code
  resolves it, with the same function the app uses.

    ```python
    def auto_screw(p: GussetParams) -> str:
        return p.core.profile.default_bolt  # a preset key of MachineScrewParams


    @dataclass
    class GussetParams:
        core: GussetCoreParams = group(GussetCoreParams)
        screw: MachineScrewParams | None = group(
            MachineScrewParams,
            preset=auto_screw,
            enabled=False,
            compatible=lambda s, p: (
                s.major_diameter <= p.core.profile.slot_opening
                or f"Exceeds {p.core.profile.slot_opening:g} mm slot opening"
            ),
        )


    def create(params: GussetParams) -> Part:
        # SliderCAD never fills in None: the model resolves Auto itself,
        # with the same function the app shows.
        screw = params.screw or load_preset(MachineScrewParams, auto_screw(params))
    ```

    The function must return a preset key of the spec; a key it lacks is an
    error.

- A function that raises, a `min`/`max` that is not a finite number, a `max`
  below the field's `min` (a `min` above its `max`), or a `callout` of another
  type or severity shows an error on the field and is ignored: no limit, field
  shown, all presets usable, no callout. When nothing fits, hide the field with
  `when=` instead.
- List items do not support them yet: `param_list(min=fn)` or `max=fn` raises
  `TypeError`, and a function inside a list item's dataclass fails the model
  when it loads. `param_list(when=fn)` and `param_list(callout=fn)` work, and so
  does a fixed `callout` on a field of the item's dataclass.
- If a model needs many of them, simplify its parameters instead.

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


def create(params: SpacerParams) -> Part:
    with BuildPart() as spacer:
        Cylinder(radius=params.diameter / 2, height=params.height)
        if params.hole > 0:
            Cylinder(radius=params.hole / 2, height=params.height, mode=Mode.SUBTRACT)
    return spacer.part


def export_filename(params: SpacerParams) -> str:
    return f"spacer_{params.diameter:g}x{params.height:g}mm"


if __name__ == "__main__":
    params = SpacerParams()
    export_stl(create(params), f"{export_filename(params)}.stl")
```

## Presets

`presets.json` sits beside the model:

```json
{
	"base": {
		"label": "Standard (5 mm)",
		"description": "20 mm diameter, 5 mm tall spacer with 4.2 mm hole"
	},
	"presets": {
		"solid_foot": {
			"label": "Solid Foot",
			"description": "20 mm diameter, 5 mm tall disc with no hole, for levelling",
			"params": { "hole": 0.0 }
		}
	}
}
```

The **base** preset is the one made of the code's field values; it is always
present and keyed `base`, except on a spec, which has none. The base preset and
named presets are presented and used the same way in SliderCAD, so giving
`"base"` a clear, descriptive `label` and `description` in `presets.json`
(describing what the code's defaults produce, in the same style as the other
presets) is the standard convention for models and components — especially
whenever other presets are defined. Single-preset scratch models may omit it and
fall back to `"Base"`, and specs omit `"base"` since they have none. The
**preferred** preset is the one the model opens with (a spec's first preset when
none is named). A **default** is only a dataclass field's default value. The app
lists presets in the order `presets.json` gives them, so write them in the order
a user should meet them.

What the user saves in SliderCAD usually goes in a file of their own instead,
outside the library. See [The user's presets](../SKILL.md#the-users-presets).

Optional keys:

| Key                 | Where                        | Value                                                                                                                                                                                                                                             |
| :------------------ | :--------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------ |
| `base`              | Top level, beside `presets`  | `{ "label": "...", "description": "...", "tags": [...], "verification": { ... } }` for the base preset (the code's field values). Always set `label` and `description` on non-spec models and components; `tags` and `verification` are optional. |
| `verification`      | Inside a preset              | `{ "status": "...", "note": "..." }` for that preset                                                                                                                                                                                              |
| `tags`              | Top level or inside a preset | Optional list of tag strings (`["rc", "tlr"]`). Top-level tags apply to the model and all its presets; per-preset tags add to them.                                                                                                               |
| `component_presets` | Inside a preset              | Group path to component preset key. See [`components.md`](components.md).                                                                                                                                                                         |
| `links`             | Inside a preset or `base`    | Field path to the name of a [library variable](components.md#library-variables), in place of a number. Only for values that several models share.                                                                                                 |
| `preferred`         | Top level, beside `presets`  | Preset key to open the model with instead of the base preset. Omit it to use the base preset; `"base"` is not a valid value. A user's own pin overrides it. A spec should set it.                                                                 |

`status` is `unverified`, `unusable`, `usable` or `verified`. It records a
real-world verification result (such as a test print or datasheet/caliper
check), so do not claim one the user has not reported.

Store only values that differ from the defaults, except in a spec, whose presets
are each complete. Do not put preset dictionaries in Python. Never commit
generated `.stl`, `.step`, `.stp` or `.3mf` files.

Write few presets, each one a user would pick by name. Besides the base, that is
two to four that show what the model can do, plus any that fit it to a
particular product. Write more only when the user asks.

| Worth a preset                                       | Leave to the sliders and pickers                 |
| :--------------------------------------------------- | :----------------------------------------------- |
| A different use: a wall hook and a desk clamp        | The same part longer, thicker or with more holes |
| A different shape or feature: a vented or solid lid  | The same part on another profile, bolt or magnet |
| A product it fits: a Prusa or Bambu Lab spool holder | Round sizes that match nothing in particular     |

**Product presets** save the user from measuring, so they are worth having even
when they differ by a millimetre, and they do not count toward the two to four.

- Cover the products the user names or owns. Suggest others in your reply.
- Take dimensions from the user's measurements or a published source, and say
  which in the description. If you have neither, ask; a guessed fit wastes a
  print.
- Name the product in the label ("Bambu Lab X1C"), not its size.
- When several models fit the same products, put the dimensions in a spec
  instead, and let each model's picker offer them.

For fit-critical parts (enclosures, caddies, caps, clips, brackets), add a fast
**test-fit** preset where feasible, such as a thin ring, collar or cross-section
slice that checks the fit against the real object before the full part is
printed. It does not count toward the two to four either.

A spec is different: its presets are its catalog, and sizes are the point. Add
the entries the user needs now, from a measurement or a published standard, not
every size that exists.

## README template

A component's README says what it adds to a model and when to use it. A spec
needs one only when users have to measure something or choose between similar
entries; otherwise its docstring and field descriptions are enough. Aim for
about 200 words for a simple part, and far fewer for most components and specs.
A large generator with several uses can take more. Keep the title, opening and
Features, and drop every other section that has nothing to add:

```markdown
# Model Name

What it is and what it is for, in one or two sentences.

## Uses

- **Use**: which setting or group gets you there. Only for distinct uses.

## Features

- Three to six things it can do, not a list of parameters.

## Measuring and Fit

What to measure, where it goes, and what to test print first.

## Assembly

1. How the pieces go together or mount.

## Parameters

### Parameter or Group Label

Only what a tooltip cannot explain, such as settings that affect each other.

## Printing

Only what is not obvious: material, supports, parts that can fuse.

## Notes

Untested dimensions and known limits.
```

Leave out presets, defaults, sizes, parameter tables and export commands: the
app and `presets.json` already have them, and copies go stale. Name parameters
by the label the app shows: under `## Parameters`, a `###` heading with that
label links the parameter to its section, so keep other headings out of there.
When several parameters share a label, use the path (`### cutout.width`). Call a
size or fit tested only where a preset's `verification` says so.
