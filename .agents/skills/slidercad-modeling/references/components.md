# SliderCAD Components

A component is a reusable parametric part that models compose. Read [`model_contract.md`](model_contract.md) first; its rules also apply to components.

## What a component is

- A module-level `__role__ = "component"` declaration. This is what makes it a component — the folder it lives in does not.
- Its own `<Name>Params` and `create_<name>(...)`, exactly as a model has.
- Optional `presets.json` beside it.

Place it wherever the library's layout suggests: `components/<name>/<name>.py` (with an optional `__init__.py` re-exporting the public names), the flat `components/<name>.py` (presets file `<name>.presets.json`), or beside the models that embed it, such as `gridfinity/clip.py`. Co-locating keeps a domain's parts together in the sidebar; a shared `components/` folder suits parts used across domains.

To promote a component to a standalone model, delete its `__role__` line. Do not move the file: that would change its ID and break models that import it.

## Using a component in a model

The `group` helper comes from `utils/params.py`.

| Need | Declaration |
| :--- | :--- |
| Include it | `tab: TabParams = group(TabParams)` |
| Start from a component preset or override values | `tab: TabParams = group(TabParams, preset="<key>", params={...})` |
| Optional, off by default | `tab: TabParams \| None = group(TabParams, enabled=False)` |

- Import the component's params class and `create_` function.
- When the params class is defined in a discovered component of the same library or another registered library (imported via its library namespace, e.g. `from slidercad_models.components.pull_tab import PullTabParams`), SliderCAD links the group and shows a component preset picker.
- Never edit a shared component file to suit one model. Override through `group(..., params={...})` or the model's presets.

## Model presets that use component presets

A model preset can name a component preset: `"component_presets": {"<group_path>": "<preset_key>"}`.

Values are layered, later wins:

1. Model defaults.
2. The component preset.
3. The model preset's own sparse `params`.

Store only values that differ.

## Standalone and embedded modes

A component that attaches to a host has two modes, chosen by whether host-attachment arguments are passed.

**Standalone** (none passed; this is the SliderCAD preview):

- Return a `Compound` of two separately labelled children: the component and the reference geometry. Never fuse them.
- Color the reference translucent slate gray: `Color(0.55, 0.58, 0.64, 0.30)`.
- Size the reference to exercise every placement parameter.
- Trim the component's overlap so it does not show through the reference.

**Embedded** (host arguments passed): return only the component `Part` or `Solid`.

## Example

`components/finger_tab/finger_tab.py`:

```python
from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path

from build123d import *

try:
    from utils.params import param
except ImportError:
    import sys

    for _p in Path(__file__).resolve().parents:
        if (_p / "utils").is_dir():
            sys.path.insert(0, str(_p))
            break
    from utils.params import param

EXPORT_STL: bool = False
EXPORT_STEP: bool = False


@dataclass
class FingerTabParams:
    length: float = param(8.0, unit="mm", min=3.0, max=25.0, step=0.1)
    width: float = param(16.0, unit="mm", min=8.0, max=40.0, step=0.1)


def create_finger_tab(
    params: FingerTabParams,
    *,
    x_attach: float | None = None,
    thickness: float = 2.0,
) -> Part | Compound:
    """Tab along +X. Pass x_attach (the host wall face) to embed it."""
    standalone = x_attach is None
    x_wall = 0.0 if standalone else x_attach
    overlap = 1.0  # reaches into the host so the union is one solid

    with BuildPart() as tab:
        with Locations((x_wall - overlap, 0, 0)):
            Box(
                params.length + overlap,
                params.width,
                thickness,
                align=(Align.MIN, Align.CENTER, Align.MIN),
            )
    if not standalone:
        return tab.part

    reference = Pos(x_wall - 2.0, 0, 0) * Box(
        4.0,
        params.width + 10.0,
        thickness + 4.0,
        align=(Align.CENTER, Align.CENTER, Align.MIN),
    )
    body = tab.part - reference
    body.label = "Finger Tab"
    reference.label = "Reference Wall"
    reference.color = Color(0.55, 0.58, 0.64, 0.30)
    return Compound(children=[body, reference])


def export_filename(params: FingerTabParams) -> str:
    return f"finger_tab_{params.length:g}x{params.width:g}mm"
```

`components/finger_tab/__init__.py`:

```python
from .finger_tab import FingerTabParams, create_finger_tab

__all__ = ["FingerTabParams", "create_finger_tab"]
```

`components/finger_tab/presets.json`:

```json
{
  "presets": {
    "wide": { "label": "Wide", "params": { "width": 24.0 } }
  }
}
```

`models/tray_lid/tray_lid.py`:

```python
from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path

from build123d import *

try:
    from components.finger_tab import FingerTabParams, create_finger_tab
    from utils.params import group, param
except ImportError:
    import sys

    for _p in Path(__file__).resolve().parents:
        if (_p / "utils").is_dir():
            sys.path.insert(0, str(_p))
            break
    from components.finger_tab import FingerTabParams, create_finger_tab
    from utils.params import group, param

EXPORT_STL: bool = False
EXPORT_STEP: bool = False


@dataclass
class TrayLidParams:
    length: float = param(60.0, unit="mm", min=30.0, step=0.1)
    width: float = param(45.0, unit="mm", min=30.0, step=0.1)
    thickness: float = param(2.4, unit="mm", min=1.2, step=0.1)
    tab: FingerTabParams | None = group(FingerTabParams, params={"length": 10.0})


def create_tray_lid(params: TrayLidParams) -> Part:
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

`models/tray_lid/presets.json`:

```json
{
  "presets": {
    "large": {
      "label": "Large",
      "component_presets": { "tab": "wide" },
      "params": { "length": 90.0, "width": 70.0 }
    }
  }
}
```
