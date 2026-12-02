# SliderCAD Model Library

This folder is a [SliderCAD](https://github.com/slidercad/slidercad) model library of parametric `build123d` models.

## Layout

Folder names are a convention here, not a contract -- SliderCAD finds a model wherever it sits.

- `models/<model_name>/<model_name>.py`: models, with optional `presets.json` and `README.md`.
- `components/`: reusable parts that models import.
- `utils/params.py`: parameter helpers.

## Rules

- Declare parameters with the helpers in `utils/params.py`. Do not change that file.
- A reusable part must declare `__role__ = "component"` at module level. Keep it in `components/` to match this library's layout.
- Never commit or keep generated `.stl`, `.step` or `.3mf` files in this tree.

## Authoring guidance

Use the `slidercad-modeling` skill if it is installed. Otherwise, before writing code, read `SKILL.md` and `references/model_contract.md` at <https://github.com/slidercad/slidercad/tree/main/.agents/skills/slidercad-modeling>.
