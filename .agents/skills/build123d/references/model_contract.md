# SliderCAD Model Contract: Authoring Guide

How to write a model that SliderCAD opens with a full parameter form. The complete specification is [`MODEL_CONTRACT.md`](https://github.com/slidercad/slidercad/blob/main/docs/MODEL_CONTRACT.md).

## Layout

A library is any folder added to SliderCAD.

- Models: `models/<model_name>/<model_name>.py`, with optional `presets.json` and `README.md`.
- Reusable sub-components: `components/<component_name>/<component_name>.py`.
- Helpers: `utils/`.

## Required shape

- A `<Model>Params` `@dataclass` is the single source of truth for parameters.
- `create_<model>(params: <Model>Params) -> Part | Compound | Solid` returns geometry with no side effects.
- Importing the file does nothing else: no top-level geometry, file writes or viewer imports. Standalone code goes under `if __name__ == "__main__":`.
- Optional `export_filename(params) -> str` returns a lowercase `snake_case` name without extension.
- Define top-level `EXPORT_STL: bool = False` and `EXPORT_STEP: bool = False`, always `False` by default.

## Parameters

Check whether the library has `utils/params.py`.

**If it does,** use its helpers:

- `param(default, ...)` and `param_list(factory, ...)` accept `label`, `desc`, `unit`, `min`, `max`, `step`, `item_label` and `when`.
- `group(SubParams, ...)` nests a parameter group.
- `@default_preset("<Label>", desc="...")` names defaults that match a real object.

**If it does not,** use plain `dataclasses.field(metadata=...)`. The help text key is `description`, not `desc`. Do not import `utils.params`.

SliderCAD reads types and field metadata, never `#` comments.

- `Literal[...]` or an `Enum` becomes a dropdown.
- `Optional[T]` with a `None` default becomes an automatic value.
- A nested dataclass becomes a section. Give optional features an `enabled: bool` field.
- `when={"<field_or_path>": <value_or_list>}` shows a field conditionally.

## Example without helpers

```python
from dataclasses import dataclass, field

from build123d import *

EXPORT_STL: bool = False
EXPORT_STEP: bool = False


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
  "schema_version": 1,
  "presets": {
    "tall": { "label": "Tall", "description": "10 mm standoff", "params": { "height": 10.0 } }
  }
}
```

Store only values that differ from the defaults. Do not put preset dictionaries in Python. Never commit generated `.stl`, `.step`, `.stp` or `.3mf` files.
