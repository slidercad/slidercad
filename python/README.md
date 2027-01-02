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

from build123d import Box, BuildPart, Part
from slidercad import param


@dataclass
class BlockParams:
    width: float = param(40.0, description="Overall width", unit="mm", min=5.0, max=300.0, step=1.0)
    depth: float = param(30.0, description="Overall depth", unit="mm", min=5.0, max=300.0, step=1.0)
    height: float = param(10.0, description="Overall height", unit="mm", min=1.0, max=200.0, step=0.5)


def create(params: BlockParams) -> Part:
    with BuildPart() as bp:
        Box(params.width, params.depth, params.height)
    return bp.part


if __name__ == "__main__":
    from slidercad import main

    main()  # run with --export stl / --export stl,3mf / --preset <key>
```

### Public API

- **`param(default, *, label, description, item_label, unit, min, max, step, when, callout)`**
  — defines a typed dataclass field with standard `dataclasses.Field.metadata`.
  `min`, `max`, `when` and `callout` may be functions of the params
  (`max=lambda p: p.width / 2`); SliderCAD calls them, plain Python never does.
  `callout` is a short note always shown under the control: a string, or a
  `(severity, text)` tuple with `"info"`, `"warning"` or `"critical"`. Leave out
  `default` for the fields of a spec (`__role__ = "spec"`), which has no
  defaults: its values live in complete presets.
- **`param_list(factory, *, ...)`** — defines a list-of-items dataclass field
  with structured metadata.
- **`group(factory, *, enabled=True, preset=None, params=None, label, description, when, show=None, hide=None, bind=None, compatible=None, callout=None)`**
  — embeds a nested parameter group, reusable component, or spec (with optional
  preset, sparse default overrides, `show`/`hide` field scoping, and `bind` to
  sync a nested field to a parent or sibling path when the class is built and
  when the source or the group is assigned). `preset` is required for a spec,
  which has no Base, and must name a preset in its `presets.json`. On an
  optional spec (`enabled=False`), `preset` may be a function of the params,
  which means Auto. `compatible=lambda s, p: ...` (spec groups only) greys out
  presets that do not fit, returning `False` or a reason string for those, and
  `True` or `None` for the rest.
- **`load_preset(cls, key, /, **overrides)`** — resolves a library preset from
  `presets.json` (with its `component_presets`, links to the library's
  `variables.json` and bindings applied) into a `cls` instance for standalone
  scripts. Keyword arguments change fields on top of the preset; a nested group
  takes an instance, a dict of only the fields to change, or `None`.
- **`register_libraries(caller_file=None, *, aliases=None)`** — adds the active
  library root to `sys.path` and binds cross-library namespaces declared in
  `library.json` for standalone CLI runs.
- **`main(argv=None)`** — standard `if __name__ == "__main__":` CLI runner for
  parametric models. Runs the calling module's `create`, with the `@dataclass`
  its first argument is annotated with, plus `export_filename` and `reference`
  when it defines them. Supports `--preset <key>`, `--list-presets`,
  `--export stl|step|3mf` (repeatable or comma-separated), `--out <dir>`,
  `--no-show`, and `--no-preview`, plus `--layout <key>` and `--list-layouts`
  for export layouts.
- **`export_layout(label, *, arrange=True)`** — decorator for an optional
  function that takes the parts `create` returned, and the params if it has a
  second argument, and returns them as one machine wants them. With `arrange`,
  they are then set on the bed in a row, 8 mm apart. It returns the function
  unwrapped.
- **`run_model(part, stem, *, preview=None, export=None, output_dir=None, show=True)`**
  — low-level runner used by `main()` and plain scripts. Exports `part` in the
  requested formats (`"stl"`, `"step"`, `"3mf"`, or an iterable of them) to
  `<library_root>/exports/` and previews `part` (plus optional translucent
  `preview` context geometry) in `ocp_viewer` / `ocp_vscode` when installed.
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
