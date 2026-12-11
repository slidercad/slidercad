# slidercad

Zero-dependency Python helpers for writing parametric
[`build123d`](https://build123d.readthedocs.io/) models compatible with
[SliderCAD](https://github.com/slidercad/slidercad).

Models remain plain Python `@dataclass` files that run standalone with or
without the SliderCAD desktop app.

## Install

```bash
pip install slidercad
```

SliderCAD also bundles this package inside its worker and installs it
automatically into its managed Python environment.

## Usage

```python
from dataclasses import dataclass
from slidercad import base_preset, group, param, run_model


@dataclass
class CoreParams:
    width: float = param(40.0, desc="Overall width", unit="mm", min=5.0, max=300.0, step=1.0)
    depth: float = param(30.0, desc="Overall depth", unit="mm", min=5.0, max=300.0, step=1.0)
    height: float = param(10.0, desc="Overall height", unit="mm", min=1.0, max=200.0, step=0.5)


@base_preset("Standard Block", desc="Default starter dimensions")
@dataclass
class BlockParams:
    core: CoreParams = group(CoreParams)


def create_block(params: BlockParams):
    import build123d as b3d

    with b3d.BuildPart() as bp:
        b3d.Box(params.core.width, params.core.depth, params.core.height)
    return bp.part


if __name__ == "__main__":
    params = BlockParams()
    part = create_block(params)
    run_model(part, "block", stl=False, step=False)
```

### Public API

- **`param(default, *, label, desc, item_label, unit, min, max, step, when)`** —
  defines a typed dataclass field with standard `dataclasses.Field.metadata`.
  Leave out `default` for the fields of a spec (`__role__ = "spec"`), which has
  no defaults: its values live in complete presets.
- **`param_list(factory, *, ...)`** — defines a list-of-items dataclass field
  with structured metadata.
- **`group(factory, *, enabled=True, preset=None, params=None, label, desc, when, show=None, hide=None)`**
  — embeds a nested parameter group, reusable component, or spec (with optional
  preset, sparse default overrides, and `show`/`hide` field scoping). `preset`
  is required for a spec, which has no Base, and must name a preset in its
  `presets.json`.
- **`@base_preset(label, *, desc=None)`** — attaches a display label and
  description to a root `Params` dataclass. Not for a spec.
- **`register_libraries(caller_file=None, *, aliases=None)`** — adds the active
  library root to `sys.path` and binds cross-library namespaces declared in
  `library.json` for standalone CLI runs.
- **`run_model(part, stem, *, preview=None, stl=False, step=False, threemf=False, output_dir=None, show_part=True)`**
  — exports `part` in the requested formats to `<library_root>/exports/` and
  previews `part` (plus optional translucent `preview` context geometry) in
  `ocp_viewer` / `ocp_vscode` when installed.
- **`show_reference(*objs, names=None, colors=None, **kwargs)`** and
  **`DEFAULT_REFERENCE_COLOR`** — display visual-only reference geometry in
  translucent slate gray (captured separately from printable shapes inside
  SliderCAD for Tier 1 scripts).
- **`show_in_viewer(*args, **kwargs)`** and
  **`get_exports_dir(output_dir=None)`** — standalone viewer and export-path
  helpers.

## License

Apache License 2.0 — see
[LICENSE](https://github.com/slidercad/slidercad/blob/main/python/LICENSE).
