# SliderCAD Components

A component is a reusable parametric part that models compose. Read
[`model_contract.md`](model_contract.md) first; its rules also apply to
components.

## What a component is

- A module-level `__role__ = "component"` declaration. This is what makes it a
  component — the folder it lives in does not.
- Its own `<Name>Params` and `create(params)`, exactly as a model has.
- Optional `presets.json` beside it.

Place it wherever the library's layout suggests: `components/<name>/<name>.py`
(with an optional `__init__.py` re-exporting the public names), the flat
`components/<name>.py` (presets file `<name>.presets.json`), or beside the
models that embed it, such as `gridfinity/clip.py`. Co-locating keeps a domain's
parts together in the sidebar; a shared `components/` folder suits parts used
across domains.

To promote a component to a standalone model, delete its `__role__` line. Do not
move the file: that would change its ID and break models that import it.

## Using a component in a model

The `group` helper comes from `slidercad`.

| Need                                             | Declaration                                                                                    |
| :----------------------------------------------- | :--------------------------------------------------------------------------------------------- |
| Include it                                       | `tab: TabParams = group(TabParams)`                                                            |
| Start from a component preset or override values | `tab: TabParams = group(TabParams, preset="<key>", params={...})`                              |
| Link a spec (`preset=` is required)              | `magnet: MagnetDiscParams = group(MagnetDiscParams, preset="disc_6x2")`                        |
| Scope visible fields                             | `comp: CompParams = group(CompParams, show=("width",))` or `hide=("unused",)` (not for a spec) |
| Optional, off by default                         | `tab: TabParams \| None = group(TabParams, enabled=False)`                                     |
| Share a value the parent already has             | `lug: LugParams = group(LugParams, bind={"profile": "profile"})`                               |

- `params=` takes a dict (a nested group takes its own dict). It cannot choose
  the preset of a spec inside the group or set its values:
  `params={"screw": "no8"}` and `params={"screw": {"diameter": 4.2}}` are
  errors, as is an unknown field name. `None` switches an optional group or spec
  off. To start a model on another preset, declare the spec on the model and
  bind the group's field to it (`bind={"screw": "screw"}`), or give the
  component a preset whose `component_presets` picks it and name that with
  `preset=`.
- An optional group that is off by default (`enabled=False`) starts from its
  `preset=` and `params=` when the user or a preset switches it on.
- Import the component's params class, and its `create` under a name of its own:
  `from components.pull_tab import PullTabParams, create as create_pull_tab`.
  `slidercad-cli show <component>` prints the line that works for it. Without an
  `__init__.py` that re-exports the names, the path repeats the component's name
  (`components.pull_tab.pull_tab`).
    - Never write a bare `import create`: it and the model's own `create`
      replace each other, and the model builds the wrong part or calls itself
      forever.
    - Do not import the module instead (`from components import pull_tab`): a
      variable called `pull_tab` would hide it.
- When the params class is defined in a discovered component of the same library
  or another registered library (imported via its library namespace, e.g.
  `from slidercad_models.components.pull_tab import PullTabParams`), SliderCAD
  links the group and shows a component preset picker.
- Never edit a shared component file to suit one model. Override through
  `group(..., params={...})` or the model's presets.

## Keeping edits fast

After an edit, SliderCAD uses the geometry of an imported component
(`__role__ = "component"`) again when its `create` receives the same values as
before. Models need no extra code for this, but how they are divided matters:

- Put an expensive reusable piece (threads, a T-slot profile, a locking lug) in
  a component (`__role__ = "component"`) with a `create(...)` function, and pass
  it only the values it uses. Passing the model's whole params runs it again on
  every edit.
- Keep `create` free of `print`, files, local imports, decorators/partials and
  changing globals, and call it outside `with BuildPart()` and `Locations`.
  Otherwise it runs every time. Models that reference `Select` also run without
  component reuse so operation history stays intact.
- Place and label the result afterwards, in the model's `create`: a part that
  only moves is not built or meshed again.

`slidercad-cli benchmark <ID> --vary reach=30,35,40` shows what each edit takes
and what it reused.

## Model presets that use component presets

A model preset can name a component preset:
`"component_presets": {"<group_path>": "<preset_key>"}`.

Values are layered, later wins:

1. Model defaults.
2. The component preset.
3. The model preset's own sparse `params`.

Store only values that differ.

## Reference geometry

A component opened on its own often needs something to show it against, such as
the wall it attaches to. Build that in `reference`, as
[`model_contract.md`](model_contract.md#reference-geometry-reference) describes.
`create` returns only the printable part, whether or not a host passed it
placement arguments.

## Spec, helper, or plain parameters?

A part's simplicity does not decide it: a two-field magnet size makes a good
spec, and a bolt clearance table is rightly a helper. Decide with two questions:

1. **Code or data?** Geometry builders, layout math and `"auto"` resolution are
   code and belong in a helper, even when a lookup table rides along with them.
2. **Will users add or correct entries for the parts they own** (magnets that
   measure under nominal, a non-standard rack, an unlisted extrusion vendor)? If
   so, and more than one model reads the values, make it a spec. Users add
   presets in the app without editing code, and a parent preset that names a
   spec preset follows later corrections to it.

Otherwise:

- Used by one model only: plain parameters on that model.
- A published standard nobody should change (Gridfinity's 42 mm pitch): a module
  constant.
- A fixed table users only pick from (ISO bolt clearances): a `Literal[...]`
  field and a lookup table in a helper.

Keep the spec to facts about the real thing (a magnet's diameter and thickness).
How a model uses it (fit clearance, recess, polarity) stays on the model,
because the same magnet press-fits into one part and is glued into another.

A spec holds **values**, a helper holds **functions**, and a component or model
holds **geometry**; the rules for each are in
[`model_contract.md`](model_contract.md#declaring-role). Beyond those:

- The preset a model names in `group(SpecParams, preset="<key>")` is where it
  starts. A model preset's `component_presets` overrides it, and the user's pick
  overrides both.
- Geometry for the object goes in a component named for the object
  (`rack_rails`, not `equipment_rack`), so their Params classes never collide.
- A spec shares definitions, not selections: each model that links it picks its
  own preset.

### Is it worth sharing?

| Share it as a | When                                                                           | Example                                  |
| :------------ | :----------------------------------------------------------------------------- | :--------------------------------------- |
| Component     | It is a part with its own settings that more than one model embeds             | A pull tab, a Gridfinity base            |
| Spec          | More than one model fits the same real object, and users may measure their own | Magnet sizes, T-slot profiles            |
| Helper        | The code is hard to get right, or must behave the same everywhere              | Printed threads, fastener holes          |
| Nothing       | It is a few lines around one build123d call, or only makes sense in its model  | A rounded rectangle that allows radius 0 |

- **A second user is the usual reason to share.** For a helper, one is enough
  when the code is general and hard to get right, such as a thread cutter: put
  it where the next model will find it.
- **Matching lines are not a reason on their own.** Check that each caller needs
  everything the shared version does. A small duplicate costs less than a
  dependency, above all one between libraries.
- **Give a helper one clear job.** Name the file for its subject (`fasteners`),
  not `utils`, and pass it plain values or its own small params class, never a
  model's whole params.
- **Keep existing models as they are.** After moving code out of a model,
  confirm that its presets still build the same size and shape.

### Give every value one home

Each value lives in exactly one place, and everything else reads it from there:

- A real object's dimensions live in a spec's presets, not copied into the
  models that fit it.
- A value both a model and its component need is declared once, on the model,
  and passed down with `bind=` (see below), not repeated as two sliders the user
  must keep equal.
- A published constant (Gridfinity's 42 mm pitch) is a module constant in the
  component that draws it, imported by whatever else needs it.
- A number that several models share but that someone may want to change for all
  of them at once, such as a printer clearance, can be a
  [library variable](#library-variables).

A component or spec may import other files from its own library by plain name,
whatever the library calls its folders. Those imports keep resolving inside that
library when another library imports the file through its namespace, so a
component can link its library's specs directly.

### Library variables

Most libraries need none. Add one when the same adjustable number is in several
models or components and should change in all of them together. Ask the user
before you add the first. A value of one model is a parameter, and one that
nobody should change is a constant.

Variables are in `variables.json` at the root of the library:

```json
{
	"variables": {
		"magnet_clearance": {
			"value": 0.1,
			"unit": "mm",
			"description": "Extra gap around magnets"
		}
	}
}
```

`links` in a `presets.json` of the same library puts one in place of a field's
number, by the field's path. In `base` it counts for the model's defaults and so
under every preset, in a named preset for that one:

```json
{
	"base": {
		"label": "Standard",
		"links": { "magnets.clearance": "magnet_clearance" }
	}
}
```

- **Nothing changes in the code.** The field keeps its plain number, equal to
  the variable, so that the model still runs as plain Python.
  `slidercad-cli check` warns where the two differ.
- **When you change a variable by hand**, write the new number in the code of
  each field that `base` links to it, and remove the verification `status` (keep
  the `note`) of each preset whose size changes with it, in models that embed
  the component too. Changed in SliderCAD, all of this is done for the user.
- **Link only a visible number field** of a model or component, not one of a
  spec or one set by `bind=`. A whole-number field needs a whole number. Do not
  give a field both a link and a number in the same preset.
- **Link in the component** that has the field, not again in each model. A model
  that embeds it takes the link along, unless it sets the field itself, in
  `group(params=...)` or with another default.
- **Only the library's own variables** can be linked, never those of a library
  it requires. Users can give a variable another value for themselves, so do not
  count on its number in the geometry.

## Common composition patterns

### Sharing one spec between a model and a child component

If both a parent model and an embedded component need the same spec (for
example, both a mount and its drop-in lug depend on `TSlotProfileParams`), keep
`profile: TSlotProfileParams = group(TSlotProfileParams, preset="...")` on the
component so it still works standalone. On the parent model, declare `profile`
once and bind the child's copy to it:

```python
@dataclass
class MountParams:
    profile: TSlotProfileParams = group(TSlotProfileParams, preset="15_series")
    lug: QuarterTurnLugParams = group(QuarterTurnLugParams, bind={"profile": "profile"})


# Inside create(params): params.lug.profile is params.profile.
insert(create_quarter_turn_lug(params.lug))
```

The user picks the profile once at the top of the model. SliderCAD hides the
child's own profile picker. Whenever `MountParams` is built, in the app or in a
script (`MountParams(profile=forty)`, `replace(params, profile=forty)`),
`params.lug.profile` takes the value of `params.profile`, so the component reads
its own field and never needs the value passed in. A source path is read from
the class that declares the group (`"mount.style"` reaches into a sibling
group); its type must match the target's, and a source that can be `None` needs
a target that can be too. Assigning `params.profile = forty` or a new
`params.lug` binds again. Changing a field inside a source group in place
(`params.mount.style = "proud"`) does not: assign the whole group instead
(`params.mount = replace(params.mount, style="proud")`).

### Catalog specs with optional variants

When a spec represents entries that may have different variants (such as a screw
thread size and its socket, pan, or flat heads), put the variant dataclass in
the same spec file and declare each variant as an optional group:

```python
__role__ = "spec"

from dataclasses import dataclass

from slidercad import group, param


@dataclass
class ScrewHead:
    diameter: float = param(unit="mm")
    height: float = param(unit="mm")


@dataclass
class MachineScrewParams:
    major_diameter: float = param(unit="mm")
    pitch: float | None = param(None, unit="mm")
    socket: ScrewHead | None = group(ScrewHead, enabled=False)
    flat: ScrewHead | None = group(ScrewHead, enabled=False)
```

A spec has one class whose name ends in `Params`, so `ScrewHead` can stay in the
same file but could not be called `ScrewHeadParams`. Presets omit variants they
do not have (or set them to `null`), and fill in all required fields of any
variant they include. In a model, read variants with plain attribute access
(`s.socket` or `getattr(s, p.head)`) and grey out presets that lack the selected
variant with `compatible=`:

```python
from typing import Literal

head: Literal["socket", "flat"] = param("flat")
screw: MachineScrewParams = group(
    MachineScrewParams,
    preset="m4",
    compatible=lambda s, p: getattr(s, p.head) is not None or f"No {p.head} head listed",
)
```

If several models query the same variants and want typed lookup, a small method
on the spec class itself is ordinary Python and works too.

### A spec and the component that draws it

Keep only the real-world standard in the spec, and put the drawing's own
arguments (`length`, `centered`, how many units to show) on the component, so
they never clutter the spec's presets:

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

A parent that needs the object at a size it computes builds the component's
parameters itself:
`create_tslot_extrusion(TslotExtrusionParams(profile=params.profile, length=60.0, centered=True))`.

### Reusable inline controls in a helper (`__role__ = "helper"`)

When several models need the same group of inline sliders for an internal
feature (such as fastener cutouts or alignment tabs) that is neither a
standalone printable part nor a preset catalog, define a `@dataclass` using
`param()` beside its geometry helper function in a `__role__ = "helper"` module
and include it via `group(...)` (optionally pinning per-model defaults with
`params={...}`). The file stays hidden from the Explorer while avoiding
copy-pasted parameter definitions across models.

## Example

`components/finger_tab/finger_tab.py`:

```python
from __future__ import annotations

__role__ = "component"

from dataclasses import dataclass

from build123d import *
from slidercad import param


@dataclass
class FingerTabParams:
    length: float = param(8.0, unit="mm", min=3.0, max=25.0, step=0.1)
    width: float = param(16.0, unit="mm", min=8.0, max=40.0, step=0.1)


def create(
    params: FingerTabParams,
    *,
    x_attach: float = 0.0,
    thickness: float = 2.0,
) -> Part:
    """Tab along +X. Pass x_attach (the host wall face) to embed it."""
    overlap = 1.0  # reaches into the host so the union is one solid

    with BuildPart() as tab:
        with Locations((x_attach - overlap, 0, 0)):
            Box(
                params.length + overlap,
                params.width,
                thickness,
                align=(Align.MIN, Align.CENTER, Align.MIN),
            )
    return tab.part


def reference(params: FingerTabParams) -> Part:
    """Show the wall the tab attaches to."""
    wall = Pos(-2.0, 0, 0) * Box(
        4.0,
        params.width + 10.0,
        6.0,
        align=(Align.CENTER, Align.CENTER, Align.MIN),
    )
    wall.label = "Reference Wall"
    return wall


def export_filename(params: FingerTabParams) -> str:
    return f"finger_tab_{params.length:g}x{params.width:g}mm"
```

`components/finger_tab/__init__.py`:

```python
from .finger_tab import FingerTabParams, create

__all__ = ["FingerTabParams", "create"]
```

`components/finger_tab/presets.json`:

```json
{
	"base": {
		"label": "Standard (16 mm)",
		"description": "8 x 16 mm finger pull tab"
	},
	"presets": {
		"wide": {
			"label": "Wide",
			"description": "8 x 24 mm finger pull tab",
			"params": { "width": 24.0 }
		}
	}
}
```

`tray_lid/tray_lid.py`:

```python
from __future__ import annotations

from dataclasses import dataclass

from build123d import *
from slidercad import group, param, register_libraries

register_libraries(__file__)
from components.finger_tab import FingerTabParams, create as create_finger_tab


@dataclass
class TrayLidParams:
    length: float = param(60.0, unit="mm", min=30.0, step=0.1)
    width: float = param(45.0, unit="mm", min=30.0, step=0.1)
    thickness: float = param(2.4, unit="mm", min=1.2, step=0.1)
    tab: FingerTabParams | None = group(FingerTabParams, params={"length": 10.0})


def create(params: TrayLidParams) -> Part:
    with BuildPart() as lid:
        Box(
            params.length,
            params.width,
            params.thickness,
            align=(Align.CENTER, Align.CENTER, Align.MIN),
        )
        if params.tab is not None:
            insert(create_finger_tab(params.tab, x_attach=params.length / 2, thickness=params.thickness))
    return lid.part


def export_filename(params: TrayLidParams) -> str:
    return f"tray_lid_{params.length:g}x{params.width:g}mm"
```

`tray_lid/presets.json`:

```json
{
	"base": {
		"label": "Standard (60 x 45 mm)",
		"description": "60 x 45 mm tray lid with 10 mm pull tab"
	},
	"presets": {
		"large": {
			"label": "Large",
			"description": "90 x 70 mm tray lid with wide pull tab",
			"component_presets": { "tab": "wide" },
			"params": { "length": 90.0, "width": 70.0 }
		}
	}
}
```
