# SliderCAD — Key Concepts

SliderCAD is a viewer and parameter workbench for
[`build123d`](https://github.com/gumyr/build123d) Python models. You author
geometry in your editor or AI coding agent, and SliderCAD watches the files,
turns your parameters into sliders and dropdowns, tracks preset verification
notes, and exports `.stl`, `.step`, and `.3mf` files for your slicer.

---

## 1. Libraries & Discovery

A **library** is any folder you register in SliderCAD. You can keep everything
in one library or register several (for example, your own designs alongside a
shared reference library).

- **Your library and downloaded ones:** first-time setup creates **My Models**
  (`my-models/`) for your own designs and anything your AI assistant writes, and
  can download the official **SliderCAD Models** library (`slidercad-models/`)
  to use and learn from.
- **Read-only libraries:** SliderCAD does not change files in a read-only
  library: no new models or folders, renames, deleted folders, saving defaults
  to source, or library presets. Presets you save to your own settings still
  work, so you can keep your own sizes for any model. Setup marks the libraries
  it downloads read-only, because an update would replace your changes. A folder
  you add yourself starts read-only when its `library.json` declares a
  `"source"`, the address it is published at, since it was most likely
  downloaded too. Click the padlock in Manage Libraries to change either, for
  example if you maintain that library yourself. Read-only stops SliderCAD, not
  your AI assistant, so when a file appears or changes in a read-only library
  SliderCAD says so, once per library each session, and offers to move new
  models to your own library (**Move**), to leave them (**Leave it**), or to
  unlock the library.

- **No magic folder names:** A file's role never depends on what folder it sits
  in — organize by project, domain (`gridfinity/`), or type (`models/`,
  `components/`), whichever fits your repo.
- **Zero-config discovery:** SliderCAD inspects `.py` files statically and
  supports three tiers automatically:
    1. **Parametric (`<Model>Params` `@dataclass`):** Full structured UI form,
       presets, conditional fields, and saving defaults back to source.
    2. **Function Parametric:** Sliders generated from typed `create` arguments.
    3. **Plain Script:** Any script importing `build123d` or calling `show()` —
       useful for quick experiments.
- **Cross-library imports:** Libraries can declare an optional `library.json`
  (`"id"`, `"source"`, `"requires"`) so a model can import components or specs
  from another registered library by namespace (e.g.
  `from slidercad_models.components.pull_tab import ...`). The imported files
  keep finding their own library's files, so a shared component that uses its
  library's specs works the same in yours. Folder names are up to each library:
  SliderCAD attaches no meaning to `components/`, `specs/` or any other.

---

## 2. Models, Components, Specs, and Helpers

Every `.py` file in a library belongs to one of four roles, declared at the top
of the file with `__role__ = "..."` (omitting `__role__` defaults to `"model"`):

| Role          | `__role__`               | Holds     | Purpose                                                         | `create` | Linked in a parent by default   |
| ------------- | ------------------------ | --------- | --------------------------------------------------------------- | -------- | ------------------------------- |
| **Model**     | _(omitted)_ or `"model"` | Geometry  | Printable part you export and slice                             | Required | Top-level                       |
| **Component** | `"component"`            | Geometry  | Reusable sub-part fused into models (`insert(...)`)             | Required | Preset picker + sliders visible |
| **Spec**      | `"spec"`                 | Values    | Shared real-world standard, mating hardware, or machine profile | Never    | Preset picker only              |
| **Helper**    | `"helper"`               | Functions | Internal Python utilities                                       | None     | Hidden unless you show helpers  |

### Component vs. Spec — The Decision Rule

Ask one question: **does the parent model consume geometry or numbers?**

- **Use a Component** when the parent embeds its **solid geometry** into the
  printable part (for example, a Gridfinity base, a snap latch, a heat-set boss,
  or a quarter-turn T-slot lug). Components have their own sliders so you can
  tune clearances or dimensions per model.
- **Use a Spec** when the parent reads its **dimensions or settings** to adapt
  to something external (for example, a T-slot extrusion profile, a rack
  standard, a magnet size, or a PCB mounting footprint).
    - A spec is a **catalog of values**: one `@dataclass` named `<Name>Params`
      whose fields have no default, plus a `presets.json` where every preset
      sets every field. It has no Base preset, never imports `build123d`, never
      defines `create`, and never renders or exports. Its own view opens on its
      preferred preset.
    - When a model links a spec with `group(SpecParams, preset="<key>")`,
      SliderCAD renders it as a single **preset picker** — you pick _which_
      standard you are targeting (e.g. `40 Series — 10mm Slot`) without
      accidentally dragging individual profile dimensions out of spec. The
      `preset=` names the one the model was designed around and is required. To
      add or edit a spec's presets, click the spec in the Explorer sidebar; a
      new preset starts as a copy of the one on screen.
    - **When the standard needs geometry**, rack rails or an extrusion to clamp
      onto, the geometry goes in a component named for the object that takes the
      spec as a group: `equipment_rack` (spec) and `rack_rails` (component).
- **Use a Helper** (`__role__ = "helper"`) for support modules, shared math,
  fixed internal lookup tables (where a model exposes a constrained
  `Literal[...]` dropdown and looks up dimensions in Python), or reusable inline
  parameter sections (a small `@dataclass` using `param()` paired with a shared
  feature builder like fastener cutouts or alignment tabs) — especially if the
  file imports `build123d` at module level or defines a `create` function that
  shouldn't appear in the sidebar.

### Spec, Helper, or Plain Parameters?

How simple a part is does not decide whether it becomes a spec. A disc magnet
has two dimensions and makes a good spec, while bolt clearances are rightly a
lookup table in a helper. Ask two questions:

1. **Is the value in the code or in the data?** Cutout builders, layout math and
   `"auto"` size resolution are code, and belong in a helper even when a lookup
   table comes with them. A fastener helper is a helper because of the holes it
   cuts, not because of its size table.
2. **Will users need to add or correct entries for the parts they own?** Magnets
   that measure 5.9 mm instead of 6, a rack that is not quite standard, an
   extrusion from a vendor nobody listed. If so, and more than one model reads
   the values, make it a spec: users add a preset in the app without editing
   code, models pick it by name, and correcting it later updates every model
   preset that names it.

Otherwise, use the simplest thing that holds the value:

| The value is...                                                                   | Put it in                                                |
| --------------------------------------------------------------------------------- | -------------------------------------------------------- |
| Used by one model only                                                            | Plain parameters on that model                           |
| Fixed by a published standard nobody should change (Gridfinity's 42 mm pitch)     | A module constant                                        |
| Chosen from a fixed table users never edit (ISO bolt clearances)                  | A `Literal[...]` dropdown and a lookup table in a helper |
| Something real that users will measure, add to or correct, read by several models | A spec                                                   |

The number of fields does not decide it either; it decides how much a spec
saves. A picker that sets five dimensions that must agree with each other, such
as a rack's width, hole spacing and rail opening, saves more than one that sets
two. But two numbers users keep re-entering in every model still earn a spec.

A spec shares **definitions, not selections**. Each model that links a spec
picks its own preset, so a user with a 10-inch rack picks it once in each rack
model. Editing the 10-inch preset itself, on the other hand, reaches every model
preset that names it.

### Practical Composition Patterns

- **Sharing one spec between a model and a child component:** Suppose a mount
  and the drop-in lug component it embeds both need the same T-slot profile
  spec. Keep `profile` on the lug so it still works when opened on its own, then
  declare `profile` once on the parent model and bind the lug's copy with
  `group(LugParams, bind={"profile": "profile"})`. SliderCAD hides the lug's
  duplicate picker and keeps `params.lug.profile` synced to `params.profile`
  whenever the dataclass is built or `params.profile` is assigned, so users only
  pick the profile in one place and the mount's `create` can pass `params.lug`
  straight to `create_lug(...)`, imported with
  `from components.lug import LugParams, create as create_lug`.
- **Drawing what a spec describes:** Put only the real-world mating dimensions
  in `<Spec>Params`. A component such as `tslot_extrusion` takes the spec as a
  group and adds the drawing's own parameters (`length`, `centered`), so the
  spec's presets stay focused on the standard. A parent that needs a bar of a
  computed length passes its own spec group on:
  `create_tslot_extrusion(TslotExtrusionParams(profile=params.profile, length=60.0))`.
- **Reusable inline controls in a helper:** When several models need the same
  inline sliders for a feature (such as bolt holes or alignment tabs) that isn't
  a standalone part or a preset catalog, put a small `@dataclass` with `param()`
  next to its builder function in a `__role__ = "helper"` file and drop it into
  models with `group(...)`.

---

## 3. Parameters, Groups, and Field Scoping

Parametric models define a `<Model>Params` `@dataclass` using lightweight
helpers from the `slidercad` package (or plain
`dataclasses.field(metadata=...)`):

- **`param(...)` / `param_list(...)`:** Attach labels, units (`mm`, `°`, `deg`),
  bounds (`min`, `max`, `step`), help text (`description`), and conditional
  visibility (`when={"shape": ["L", "T"]}`). `callout=` adds a short note that
  is always shown under the control, for what must be seen without hovering;
  groups take it too. `min`, `max`, `when` and `callout` can also be functions
  of the params, for what a fixed value cannot express.
- **`Literal[...]` / `Enum`:** Renders as a dropdown.
- **`Optional[T]` (`T | None`):** Renders an **Auto** toggle so `create` can
  compute a default when left `None`.
- **`group(SubParams, ...)`:** Nests a parameter section, linked component, or
  linked spec:
    - **Nullable groups** (`SubParams | None = group(SubParams, enabled=False)`)
      or groups with an `enabled: bool` field get a toggle switch in their
      section header.
    - **`preset=` / `params=`:** Pre-select a component/spec preset or pin
      per-model defaults
      (`group(FastenerParams, params={"head_style": "through"})`). A spec has no
      Base, so `preset=` is required for it and must name one of its presets,
      and it takes no `params=` or `bind=`. On an optional spec, `preset=` can
      be a function of the params: the picker then has an **Auto** entry, and
      your code resolves `None` with the same function.
    - **`compatible=`:** On a spec group, a function that greys out the presets
      that do not fit the model's current values, with the reason.
    - **`show=(...)` / `hide=(...)`:** Scope which fields of a nested group
      appear in the parent's UI. A spec takes neither: its values are edited
      only in the spec. Hidden fields still keep their values and participate in
      presets.
    - **`bind={...}`:** Bind a nested field to a parent or sibling field path
      (for example, `bind={"profile": "profile"}`), hiding the bound child field
      so a shared spec or value is picked once. Bindings run when the dataclass
      is built and when a source or the bound group is assigned
      (`params.profile = other`), but not when a field inside a source group is
      changed in place (`params.mount.style = "proud"`).

---

## 4. Presets & Verification

SliderCAD keeps code clean by storing variations outside Python in JSON:

- **Base preset (`"base"`):** The baseline parameters defined in
  `<Model>Params`, treated like any other preset in the UI. Models and
  components with presets should give it a clear `label` and `description` (plus
  optional `tags` and `verification`) in `presets.json`'s `"base"` block (bare
  or single-preset models may omit it and fall back to `"Base"`). A spec has
  none: all its values are in its presets.
- **Library presets (`presets.json`):** Part of the library, beside the model
  (or `<stem>.presets.json` in a shared folder). Stores only **sparse diffs**
  from the defaults, plus an optional `"preferred"` key for the recommended
  starting preset.
- **User presets:** Your personal presets, and your customizations to a
  library's presets, kept in SliderCAD's config folder rather than the library,
  so they survive library updates. You can also pin your own `"preferred"`
  preset there.
- **Compare:** **Compare with preset…** in the preset menu (`…`) lists which
  values differ from the selected preset, or from Base, with the old and the new
  value of each.
- **Component & spec preset layering:** When a parent preset sets
  `"component_presets": {"profile": "40_series_10mm"}`, values resolve in order:
    1. Model defaults (including `group(..., preset=..., params=...)`)
    2. Referenced component/spec preset
    3. Parent preset's sparse `params` overrides
    4. Your own customizations to that preset, if you have any
- **Verification badges:** Every preset (and the code defaults) can record a
  verification status — `unverified`, `unusable`, `usable`, or `verified` —
  along with a short note (material, nozzle, fit feedback, or datasheet/caliper
  reference).
- **Update source file:** Writes edited literal defaults back into `<model>.py`
  safely without touching surrounding code or comments.
- **Loading presets in scripts:** Call `load_preset(ModelParams, "<key>")` from
  `slidercad` in standalone scripts to construct the exact same layered preset
  values (including `component_presets` and `bind=`) that SliderCAD shows. Add
  keyword arguments to change fields on top of the preset:
  `load_preset(ModelParams, "<key>", width=50, lug={"clearance": 0.3})`.

---

## 5. Context Previews

Many parts mate with external hardware (an extrusion bar, a PCB, a wall, or a
panel). Defining an optional `reference(params)` function alongside
`create(params)` — or calling `show_reference(...)` in a plain script — lets you
see that mating hardware in the 3D viewport:

- Rendered in **translucent slate gray** by default, or with the colour and
  opacity the model gives it. The **Reference** menu at the bottom right of the
  3D view shows, hides and fades it.
- **Excluded from the printable bounding box** readout.
- **Never included in exports** (`.stl`, `.step`, `.3mf`), because `create`
  returns only the printable solid.

---

## 6. Export Layouts

A first model does not need these: `create` returns the part the way it prints,
and that is what you export. They help once the finished object and what goes on
the machine differ, such as a clamp whose parts print side by side.

`create` then returns the parts assembled, and a function marked
`@export_layout` prepares them for one machine:

```python
@export_layout("3D print")
def print_flat(parts):
    return {**parts, "Screw": Rot(X=90) * parts["Screw"]}
```

- **Parameter or layout?** If it changes the finished object, it is a parameter;
  if it only prepares that object for a machine, it is an export layout.
- **Separate or together?** A `dict`, `list`, `tuple` or `NamedTuple` holds
  separate pieces, which are laid out, picked and saved to files one by one. A
  `Part` or `Compound` is one rigid unit that stays together.
- **Placed for you:** the pieces are set on the bed in a row, 8 mm apart. With
  `arrange=False` they stay exactly where the function puts them, as a CNC setup
  needs.
- **Assembled** is always there as well, and is the only one that shows
  reference geometry.

In the app, the **Export Layout** switcher in the 3D view shows each of them,
and the Export dialog asks which one to export.

The first layout is the usual export, so it has the plain file name. The details
are in the [contract](MODEL_CONTRACT.md#51-export-layouts-export_layout).

---

## Where to Go Next

- [**Model & Library Contract**](MODEL_CONTRACT.md) — Exact specification for
  discovery, schemas, `presets.json`, AST `update-defaults`, and exports.
- [**AI Agent Skill**](../skills/slidercad-modeling/) — Authoring rules and
  `build123d` reference shipped for coding agents.
- [**Demo Library**](../examples/demo_library/) — Worked parametric examples you
  can open directly in SliderCAD.
