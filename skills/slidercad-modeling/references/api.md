# build123d Quick Reference

Checked against build123d `0.13.0` (<https://github.com/gumyr/build123d>, Apache
2.0). Common arguments only.

## Traps

| Wrong                                                 | Right                                                                   |
| :---------------------------------------------------- | :---------------------------------------------------------------------- |
| `thick_solid(...)`                                    | `offset(amount=-wall, openings=face)`                                   |
| `export_3mf(...)`                                     | `m = Mesher(); m.add_shape(part); m.write(path)`                        |
| `export_svg(...)`, `export_dxf(...)`                  | `ExportSVG` / `ExportDXF` objects: `add_shape(...)`, then `write(path)` |
| `SlotCenterToCorner`                                  | `SlotCenterPoint(center, point, height)`                                |
| `BuildPart(workplanes=...)`, `BuildSketch(plane=...)` | Pass planes or faces positionally: `BuildSketch(Plane.XZ)`              |
| `revolve(revolution_angle=...)`                       | `revolve(revolution_arc=...)`                                           |
| `split(...)` keeps both halves                        | The default is `keep=Keep.TOP`                                          |
| `part.is_valid()`                                     | `part.is_valid`                                                         |

`offset`, `scale` and `split` default to `mode=Mode.REPLACE`. Most other objects
and operations default to `Mode.ADD`.

## Builders

| Builder                                        | Result    |
| :--------------------------------------------- | :-------- |
| `BuildPart(*planes_or_faces, mode=Mode.ADD)`   | `.part`   |
| `BuildSketch(*planes_or_faces, mode=Mode.ADD)` | `.sketch` |
| `BuildLine(plane, mode=Mode.ADD)`              | `.line`   |

Modes: `ADD`, `SUBTRACT`, `INTERSECT`, `REPLACE`, `PRIVATE`. Inside a sketch,
`make_face()` turns lines into a face.

```python
from build123d import *

with BuildPart() as block:
    Box(40, 30, 10)
    with BuildSketch(block.faces().sort_by(Axis.Z)[-1]):
        Circle(radius=4)
    extrude(amount=-10, mode=Mode.SUBTRACT)
    fillet(block.edges().filter_by(Axis.Z), radius=3)

part = block.part
```

Algebra mode uses `+`, `-` and `&`:
`Box(30, 30, 10) - Cylinder(radius=5, height=10)`.

## Objects

3D (also take `rotation`, `align`, `mode`):

- `Box(length, width, height)`
- `Cylinder(radius, height, arc_size=360)`
- `Sphere(radius)`
- `Cone(bottom_radius, top_radius, height)`
- `Torus(major_radius, minor_radius)`
- `Wedge(xsize, ysize, zsize, xmin, zmin, xmax, zmax)`

2D:

- `Rectangle(width, height)`, `RectangleRounded(width, height, radius)`
- `Circle(radius)`, `Ellipse(x_radius, y_radius)`
- `Polygon(*pts)` (default `align` is `Align.NONE`, so points are used as given)
- `RegularPolygon(radius, side_count, major_radius=True)`
- `SlotCenterToCenter(center_separation, height)`, `SlotOverall(width, height)`,
  `SlotArc(arc, height)`
- `Text(txt, font_size, font="Arial")`

1D:

- `Line(*pts)`, `Polyline(*pts, close=False)`,
  `Spline(*pts, tangents=None, periodic=False)`
- `CenterArc(center, radius, start_angle, arc_size)`
- `RadiusArc(start_point, end_point, radius)`, `ThreePointArc(*pts)`
- `Bezier(*cntl_pnts, weights=None)`

## Operations

- `extrude(to_extrude=None, amount=None, dir=None, until=None, both=False, taper=0.0)`
- `revolve(profiles=None, axis=Axis.Z, revolution_arc=360)`
- `sweep(sections=None, path=None, multisection=False, is_frenet=False)`
- `loft(sections=None, ruled=False)`
- `fillet(objects, radius)`, `chamfer(objects, length, length2=None)`: `objects`
  is required
- `offset(objects=None, amount=0, openings=None, kind=Kind.ARC)`
- `thicken(to_thicken=None, amount=None, both=False)`
- `mirror(objects=None, about=Plane.XZ)`, `scale(objects=None, by=1)`
- `split(objects=None, bisect_by=Plane.XZ, keep=Keep.TOP)`
- `project(objects=None, workplane=None, target=None)`

## Locations and selectors

- `Locations(*points)`
- `GridLocations(x_spacing, y_spacing, x_count, y_count)`
- `PolarLocations(radius, count, start_angle=0, angular_range=360)`
- `Plane.XY`, `Plane.XZ`, `Plane.YZ`, `Plane(origin=..., z_dir=...)`
- `Axis.X`, `Axis.Y`, `Axis.Z`, `Axis(origin=..., direction=...)`

```python
faces = part.faces()
top = faces.sort_by(Axis.Z)[-1]
flat = faces.filter_by(GeomType.PLANE)
levels = part.edges().group_by(Axis.Z)
```

## Assemblies

- `Compound(children=[a, b], label="Assembly")`
- `RigidJoint(label, to_part, joint_location)`
- `RevoluteJoint(label, to_part, axis)`, `LinearJoint(label, to_part, axis)`
- Connect with `a.joints["x"].connect_to(b.joints["y"])`

## Import and export

- `export_step(shape, path)`
- `export_stl(shape, path, tolerance=0.001, angular_tolerance=0.1)`
- `import_step(path)`, `import_stl(path)`

If the library provides `utils/runner.py`, models export through
`run_model(...)`. Otherwise, use `export_stl`, `export_step` or `Mesher` only
inside an `if __name__ == "__main__":` block.
