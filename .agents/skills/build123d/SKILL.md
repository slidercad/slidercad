---
name: build123d
description: Write or edit build123d Python CAD scripts and SliderCAD parametric models in any folder. Covers the SliderCAD model contract, modeling idioms and a checked build123d API reference.
---

# build123d Modeling

For a model or component that SliderCAD should open, read [`references/model_contract.md`](references/model_contract.md) first. If the folder you are working in has its own `AGENTS.md`, its rules take priority.

## Idioms

- Prefer the Builder API (`BuildPart`, `BuildSketch`, `BuildLine`) unless algebra syntax is asked for or the surrounding file already uses it.
- Select topology with `sort_by`, `filter_by` and `group_by`. Never use hardcoded face or edge indices.
- Apply fillets and chamfers last.
- Default to `0.2` mm clearance between mating FDM parts.
- Confirm the result is valid (`part.is_valid`, a property) and has a non-zero `part.bounding_box().size`.

## API

Read [`references/api.md`](references/api.md) for signatures and common traps. It was checked against build123d `0.13.0`.

For more detail, search these converted build123d docs for the name you need instead of reading them whole. Their code indentation was lost, and the installed library wins if they disagree.

| File in `references/` | Covers |
| :--- | :--- |
| [`api_builders_and_common.md`](references/api_builders_and_common.md) | Builders, selectors, enums, locations |
| [`api_objects_1d_2d_3d.md`](references/api_objects_1d_2d_3d.md) | 1D, 2D and 3D objects |
| [`api_topological_objects.md`](references/api_topological_objects.md) | Shape classes, geometry types, operations |
| [`api_import_export_joints.md`](references/api_import_export_joints.md) | Import, export, joints |
| [`cheatsheet_and_faq.md`](references/cheatsheet_and_faq.md) | Best practices, design tips, FAQ |

For anything still unclear, inspect the installed library rather than guessing:

```bash
python -c "import inspect, build123d as b; print(inspect.signature(b.Box.__init__)); print(b.Box.__doc__)"
```

Primitives are classes, so inspect `__init__`. Operations such as `extrude` are functions, so inspect them directly.
