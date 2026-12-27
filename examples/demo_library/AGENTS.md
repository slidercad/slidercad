# SliderCAD Demo Library

This folder is a [SliderCAD](https://github.com/slidercad/slidercad) model
library of parametric `build123d` models. It ships inside SliderCAD so there is
something to open with no network.

The bin, its components and the magnet spec are the same files the reference
library [`slidercad-models`](https://github.com/slidercad/models) ships, not
simplified copies, so what you learn here still applies once you add that
library.

## Layout

No folder name carries meaning — SliderCAD finds a model wherever it sits, and a
model's ID comes from its path. These are conventions, not rules:

- `<model_name>/<model_name>.py` at the root, with optional `presets.json` and
  `README.md` beside it. Models are what a library is for, so they sit where you
  look first.
- `components/<component_name>/<component_name>.py`: reusable parts that models
  import, with an `__init__.py` re-exporting the public names, `create` among
  them.
- `specs/<spec_name>/<spec_name>.py`: specs, the measured size of something a
  model has to fit (such as a magnet), which models link and never print.

`components/` and `specs/` earn a root slot because their names appear in
`import` statements. That is also the one rule that constrains where a file may
move: **if a file's name appears in an import, its folder is part of its name**,
so moving it means updating whatever imports it. Models are loaded by path and
move freely.

## Before changing a model

- If the user does not say which model they mean, run
  `slidercad-cli show --current`: it prints the one open in SliderCAD, with the
  preset and values on screen.
- If a parameter already does what the user asks for, name it and ask before
  changing defaults or code. "Update this preset" changes the preset, never the
  code.

## Rules

- The function that builds a model or component is called `create` in every
  file, and its first argument is annotated with the file's `@dataclass`:
  `def create(params: PullTabParams)`. An optional `reference(params)` returns
  what the part fits against, which is shown and never exported.
- Import a component's `create` under a name of its own, never bare:
  `from components.pull_tab import PullTabParams, create as create_pull_tab`.
- Declare parameters with helpers from the `slidercad` Python package (`param`,
  `param_list`, `group`, `load_preset`, `main`, `register_libraries`,
  `run_model`) — bundled in SliderCAD and available on PyPI
  (`pip install slidercad`).
- Import components from another library via its namespace (e.g.
  `from slidercad_models.components.pull_tab import ...`), never bare
  `components/` across libraries.
- A reusable part declares `__role__ = "component"` at module level. The folder
  it sits in does not make it one.
- A spec declares `__role__ = "spec"`. It holds values only: one `*Params`
  `@dataclass` with fields without defaults, complete presets, no `build123d`,
  no `create` and no `reference`. Models link it with
  `group(Spec, preset="<key>")` and keep their own fit clearances.
- A support module that would otherwise look like a model declares
  `__role__ = "helper"`.
- Every non-spec model or component should give its `"base"` preset a clear
  `label` and `description` in `presets.json` (the same as any other preset)
  rather than leaving it as bare `"Base"`.
- Put geometry into a builder with `insert(...)`. `add(...)` is the same
  function under a name `build123d` deprecated in 0.13.
- Never commit or keep generated `.stl`, `.step` or `.3mf` files in this tree.

## Authoring guidance

Use the `slidercad-modeling` skill if it is installed. Otherwise, before writing
code, read `SKILL.md` and `references/model_contract.md` at
<https://github.com/slidercad/slidercad/tree/main/skills/slidercad-modeling>. If
you are running in the ChatGPT app's Chat or Work mode, which do not load local
skills, tell the user once that its Codex view does and that SliderCAD can
install the skill there.
