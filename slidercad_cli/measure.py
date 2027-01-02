"""`slidercad-cli measure`: exact sizes, clearances, overlaps, hole diameters and what prints badly."""

from __future__ import annotations

import argparse
import json
import math
import sys
from collections.abc import Iterable, Iterator, Mapping, Sequence
from dataclasses import dataclass, replace
from itertools import combinations, product
from pathlib import Path
from typing import Any

from slidercad.layouts import LayoutSpec

from slidercad_worker import cad_warmup, tessellate
from slidercad_worker.state import WorkerState

from . import current, evaluate, geometry, items, printing, variables, workspace

# Shapes this close count as touching, in mm. Built geometry is no more exact than this.
CONTACT_TOLERANCE = 1e-4

# A smaller shared volume than this is rounding, not an overlap, in mm³.
MIN_OVERLAP = 1e-6

# How nearly straight down a face on the bed must point, as the Z of its unit normal.
FACING_DOWN = -0.99

Vector = tuple[float, float, float]


@dataclass(frozen=True)
class Body:
    """A printable or reference part, with what telling it from its neighbours takes."""

    name: str
    shape: Any
    bounds: geometry.Bounds | None  # None when the shape gives none
    solids: tuple[Any, ...]


def measure(
    result: Any,
    reference: Any,
    meta: Mapping[str, Any],
    *,
    holes: bool = False,
    layouts: Sequence[LayoutSpec] = (),
    layout: LayoutSpec | None = None,
) -> dict[str, Any]:
    """Every measurement of what a model built, in mm, mm² and mm³, ready for JSON.

    `reference` is its reference geometry, or None. `layout` is which of the model's `layouts` the result is
    from, or None for the assembled parts. Raises GeometryError when the result is not valid, printable
    geometry.
    """
    root_name = str(meta["name"])
    built = geometry.describe(result, root_name)
    bodies = _bodies(tessellate.collect_named_parts(result, root_name))
    # Two parts can share a label, which would leave no telling which one a clearance is about.
    built = geometry.Geometry(
        tuple(replace(part, name=body.name) for part, body in zip(built.parts, bodies, strict=True))
    )
    parts = [_part(part, body.shape) for part, body in zip(built.parts, bodies, strict=True)]
    printable = geometry.belongs_on_bed(meta, layouts, layout)
    verdict = printing.judge(built, (body.shape for body in bodies), printable=printable)
    warnings = [*geometry.problems(built, printable=printable), *printing.problems(verdict)]

    references = _bodies(tessellate.collect_named_parts(reference, "Reference", is_reference=True))
    pairs = [_pair("part-part", a, b) for a, b in combinations(bodies, 2)]
    pairs += [_pair("part-reference", a, b) for a, b in product(bodies, references)]

    out: dict[str, Any] = {
        "totals": {
            "bounds": built.bounds.to_json(),
            "solids": built.solids,
            "volume": _rounded(built.volume or 0.0),
            "area": _rounded(sum(part["area"] for part in parts)),
            "bed_contact_area": _rounded(sum(part["bed_contact_area"] for part in parts)),
            "on_bed": built.is_on_bed,
        },
        "parts": parts,
        "pairs": pairs,
        "printing": verdict.to_json(),
    }
    if holes:
        out["holes"], unread = _cylinders(bodies)
        warnings += unread
    out["warnings"] = [{"code": code, "message": message} for code, message in warnings]
    return out


def _bodies(named_parts: Iterable[tuple[Any, ...]]) -> list[Body]:
    """The parts, each with a name of its own: a second `pin` is `pin_2`, as in the app."""
    bodies = []
    taken: set[str] = set()
    for label, shape, *_ in named_parts:
        name, count = label, 1
        while name in taken:
            count += 1
            name = f"{label}_{count}"
        taken.add(name)
        try:
            bounds, solids = geometry.shape_bounds(shape), tuple(shape.solids())
        except Exception:  # Degenerate reference geometry, whose pairs then say what is wrong with it.
            bounds, solids = None, ()
        bodies.append(Body(name, shape, bounds, solids))
    return bodies


def _part(part: geometry.Part, shape: Any) -> dict[str, Any]:
    return {
        "name": part.name,
        "bounds": part.bounds.to_json(),
        "solids": part.solids,
        "volume": _rounded(part.volume or 0.0),
        "area": _rounded(shape.area),
        "center_of_mass": _center_of_mass(shape) if part.solids else None,
        "bed_contact_area": _rounded(sum(face.area for face in shape.faces() if _lies_on_bed(face))),
        "on_bed": part.bounds.is_on_bed,
    }


def _center_of_mass(shape: Any) -> list[float] | None:
    from OCP.BRepGProp import BRepGProp
    from OCP.GProp import GProp_GProps

    try:
        properties = GProp_GProps()
        BRepGProp.VolumeProperties_s(shape.wrapped, properties)
        return _point(_xyz(properties.CentreOfMass()))
    except Exception:
        return None


def _lies_on_bed(face: Any) -> bool:
    """Whether a face is flat on Z = 0 with the part above it."""
    bounds = geometry.shape_bounds(face)
    if bounds is None or max(abs(bounds.low[2]), abs(bounds.high[2])) > geometry.BED_TOLERANCE:
        return False
    try:
        _, normal = _middle_and_normal(face)
    except Exception:
        return False
    length = math.hypot(*normal)
    return length > 0.0 and normal[2] / length < FACING_DOWN


def _uv_bounds(face: Any) -> tuple[float, float, float, float]:
    from OCP.BRepTools import BRepTools

    return BRepTools.UVBounds_s(face.wrapped)


def _middle_and_normal(face: Any) -> tuple[Vector, Vector]:
    """The point in the middle of a face's surface, even if a hole is there, and the normal out of the part."""
    from OCP.BRepGProp import BRepGProp_Face
    from OCP.gp import gp_Pnt, gp_Vec

    u0, u1, v0, v1 = _uv_bounds(face)
    point, normal = gp_Pnt(), gp_Vec()
    BRepGProp_Face(face.wrapped).Normal(0.5 * (u0 + u1), 0.5 * (v0 + v1), point, normal)
    return _xyz(point), _xyz(normal)


def _pair(kind: str, a: Body, b: Body) -> dict[str, Any]:
    """How far apart two parts are, or how much they overlap. An `error` takes the place of what failed."""
    pair = {"kind": kind, "a": a.name, "b": b.name}
    try:
        return {**pair, **_clearance(a, b)}
    except Exception as exc:
        return {**pair, "status": "error", "error": f"{type(exc).__name__}: {exc}"}


def _clearance(a: Body, b: Body) -> dict[str, Any]:
    volume, bounds = _overlap(a, b)
    if bounds is not None:
        return {
            "status": "overlapping",
            "distance": 0.0,
            "intersection_volume": _rounded(volume),
            "overlap_bounds": bounds.to_json(),
        }
    distance = _distance(a, b)
    if distance <= CONTACT_TOLERANCE:
        return {"status": "touching", "distance": 0.0, "intersection_volume": 0.0}
    return {"status": "separated", "distance": _rounded(distance), "intersection_volume": 0.0}


def _overlap(a: Body, b: Body) -> tuple[float, geometry.Bounds | None]:
    """The volume two parts share and the box around it, or None for the box when they share none.

    Taken solid by solid: only solids can share a volume, and OCCT expects the pieces of one argument not to touch.
    """
    from OCP.BRepAlgoAPI import BRepAlgoAPI_Common
    from OCP.BRepGProp import BRepGProp
    from OCP.GProp import GProp_GProps

    if not _boxes_meet(a.bounds, b.bounds):
        return 0.0, None
    volume, boxes = 0.0, []
    others = [(solid, geometry.shape_bounds(solid)) for solid in b.solids]
    for solid in a.solids:
        box = geometry.shape_bounds(solid)
        for other, other_box in others:
            if not _boxes_meet(box, other_box):
                continue
            common = BRepAlgoAPI_Common(solid.wrapped, other.wrapped)
            common.Build()
            if not common.IsDone():
                raise RuntimeError("OCCT could not intersect the two parts")
            properties = GProp_GProps()
            BRepGProp.VolumeProperties_s(common.Shape(), properties)
            if properties.Mass() > MIN_OVERLAP:
                volume += properties.Mass()
                x0, y0, z0, x1, y1, z1 = tessellate.compute_bbox_bounds(common.Shape())
                boxes.append(geometry.Bounds((x0, y0, z0), (x1, y1, z1)))
    return volume, geometry.Bounds.around(boxes) if boxes else None


def _distance(a: Body, b: Body) -> float:
    """The shortest distance between two parts, 0 for a line or face that is inside a solid."""
    pairs = [(a.shape, b.shape)]
    if _boxes_meet(a.bounds, b.bounds) and not (a.solids and b.solids):
        # OCCT measures from the outside of a solid, and only sees what is inside it when given the bare solid.
        pairs += [(solid, b.shape) for solid in a.solids] + [(a.shape, solid) for solid in b.solids]
    return min(_shape_distance(one.wrapped, other.wrapped) for one, other in pairs)


def _shape_distance(one: Any, other: Any) -> float:
    from OCP.BRepExtrema import BRepExtrema_DistShapeShape

    # Loaded separately, as the constructor that takes both shapes already does the slow measuring.
    extrema = BRepExtrema_DistShapeShape()
    extrema.LoadS1(one)
    extrema.LoadS2(other)
    extrema.Perform()
    if not extrema.IsDone():
        raise RuntimeError("OCCT could not measure the distance between the two parts")
    return float(extrema.Value())


def _boxes_meet(one: geometry.Bounds | None, other: geometry.Bounds | None) -> bool:
    """Whether two boxes touch or overlap. A box that is not known could be anywhere."""
    if one is None or other is None:
        return True
    return all(
        one.low[i] <= other.high[i] + CONTACT_TOLERANCE and other.low[i] <= one.high[i] + CONTACT_TOLERANCE
        for i in range(3)
    )


def _cylinders(bodies: Sequence[Body]) -> tuple[list[dict[str, Any]], list[tuple[str, str]]]:
    """Every cylindrical face, by part, holes first and then by size, and a warning for each part with unread ones."""
    from build123d import GeomType

    found, warnings = [], []
    for body in bodies:
        cylinders, unread = [], 0
        for face in body.shape.faces():
            try:
                if face.geom_type == GeomType.CYLINDER:
                    cylinders.append({"part": body.name, **_cylinder(face)})
            except Exception:
                unread += 1
        found += sorted(cylinders, key=lambda c: (c["kind"] != "concave", c["diameter"], c["center"], c["axis"]))
        if unread:
            warnings.append(("unread-faces", f"{unread} face(s) of {body.name!r} could not be read for --holes"))
    return found, warnings


def _cylinder(face: Any) -> dict[str, Any]:
    from OCP.BRepAdaptor import BRepAdaptor_Surface

    cylinder = BRepAdaptor_Surface(face.wrapped).Cylinder()
    origin, axis = _xyz(cylinder.Axis().Location()), _xyz(cylinder.Axis().Direction())
    u0, u1, v0, v1 = _uv_bounds(face)
    point, normal = _middle_and_normal(face)
    # The normal points out of the material: away from the axis on a pin, and towards it in a hole.
    from_origin = [p - o for p, o in zip(point, origin, strict=True)]
    along = _dot(from_origin, axis)
    radial = [f - along * d for f, d in zip(from_origin, axis, strict=True)]
    middle = 0.5 * (v0 + v1)
    return {
        "kind": "convex" if _dot(normal, radial) > 0 else "concave",
        "diameter": _rounded(2.0 * cylinder.Radius()),
        "depth": _rounded(v1 - v0),
        "arc_degrees": _rounded(math.degrees(u1 - u0)),
        "axis": _canonical_axis(axis),
        "center": _point(o + middle * d for o, d in zip(origin, axis, strict=True)),
    }


def _canonical_axis(axis: Vector) -> list[float]:
    """The same line always reads the same way: its first component that is not zero is positive."""
    rounded = _point(axis)
    return _point(-v for v in rounded) if next((v for v in rounded if v), 1.0) < 0 else rounded


def _dot(one: Sequence[float], other: Sequence[float]) -> float:
    return sum(a * b for a, b in zip(one, other, strict=True))


def _xyz(value: Any) -> Vector:
    return value.X(), value.Y(), value.Z()


def _rounded(value: float) -> float:
    """Without the noise of floating point. Adding 0.0 turns -0.0 into 0.0."""
    return round(float(value), 6) + 0.0


def _point(values: Iterable[float]) -> list[float]:
    return [_rounded(value) for value in values]


def format_text(payload: Mapping[str, Any]) -> str:
    """What was measured, then the totals, each part, each pair, the cylindrical faces and the warnings."""
    preset = ", ".join(filter(None, [payload["preset"] + evaluate.with_note(payload["with"]), payload["origin"]]))
    lines = [f"{payload['name']} ({payload['id']})", f"preset: {preset}"]
    lines.extend(f"user variable: {text}" for text in variables.override_texts(payload["variable_overrides"]))
    if payload.get("layout"):
        lines.append(f"layout: {payload['layout']}")

    def section(title: str, body: list[str]) -> None:
        if body:
            lines.extend(["", title, *(f"  {line}" for line in body)])

    parts = payload["parts"]
    if len(parts) > 1:
        section("TOTAL", _size_lines(payload["totals"]))
    section("PARTS", [line for part in parts for line in _part_lines(part)])
    section("CLEARANCES", [_pair_line(pair) for pair in payload["pairs"]])
    if "holes" in payload:
        section("CYLINDRICAL FACES", [_cylinder_line(hole) for hole in payload["holes"]] or ["none"])
    section("PRINTING", _printing_lines(payload["printing"]))

    warnings = [warning["message"] for warning in payload["warnings"]]
    if error := payload.get("reference_error"):
        warnings.append(f"reference geometry was not measured: {error}")
    if warnings:
        lines.extend(["", *("warning: " + message.replace("\n", "\n  ") for message in warnings)])
    return "\n".join(lines)


def _size_lines(measured: Mapping[str, Any]) -> Iterator[str]:
    bounds = _bounds(measured["bounds"])
    solids = measured["solids"]
    contact = f"{measured['bed_contact_area']:.2f} mm² on the bed" if measured["on_bed"] else "not on the bed"
    yield f"{geometry.size_text(bounds)} at {geometry.range_text(bounds)}"
    yield (
        f"{solids} solid{'' if solids == 1 else 's'}, volume {measured['volume']:.2f} mm³, "
        f"area {measured['area']:.2f} mm², {contact}"
    )


def _part_lines(part: Mapping[str, Any]) -> Iterator[str]:
    size, facts = _size_lines(part)
    yield f"{part['name']}: {size}"
    yield f"    {facts}"
    if part["center_of_mass"] is not None:
        yield f"    center of mass {_point_text(part['center_of_mass'])}"


def _pair_line(pair: Mapping[str, Any]) -> str:
    names = f"{pair['a']} / {pair['b']}" + (" (reference)" if pair["kind"] == "part-reference" else "")
    if "error" in pair:
        return f"{names}: could not be measured: {pair['error']}"
    if pair["status"] == "separated":
        return f"{names}: {pair['distance']:.4f} mm apart"
    if pair["status"] == "touching":
        return f"{names}: touching"
    bounds = _bounds(pair["overlap_bounds"])
    where = f"{geometry.size_text(bounds)} at {geometry.range_text(bounds)}"
    return f"{names}: overlapping by {pair['intersection_volume']:.4f} mm³, {where}"


def _cylinder_line(cylinder: Mapping[str, Any]) -> str:
    return (
        f"{cylinder['part']}: {cylinder['kind']}, diameter {cylinder['diameter']:.3f} mm, "
        f"depth {cylinder['depth']:.3f} mm, {cylinder['arc_degrees']:.1f}°, "
        f"axis {_point_text(cylinder['axis'])}, center {_point_text(cylinder['center'])}"
    )


def _printing_lines(measured: Mapping[str, Any]) -> list[str]:
    findings = tuple(
        printing.Finding(f["code"], f["part"], f["size"], _bounds(f["bounds"]), f.get("angle"))
        for f in measured["findings"]
    )
    verdict = printing.Verdict(findings, measured.get("reason", ""), tuple(measured.get("walls_not_judged", ())))
    return [*(f"{finding.part}: {finding}" for finding in findings), *verdict.remarks()]


def _point_text(point: Sequence[float]) -> str:
    return "(" + ", ".join(f"{round(v, 3) + 0.0:.3f}" for v in point) + ")"


def _bounds(box: Mapping[str, Sequence[float]]) -> geometry.Bounds:
    (x0, y0, z0), (x1, y1, z1) = box["min"], box["max"]
    return geometry.Bounds((x0, y0, z0), (x1, y1, z1))


def _reference(state: WorkerState, model_id: str, params: dict[str, Any], lib_root: Path) -> tuple[Any, dict[str, str]]:
    """The reference geometry, or None and a `reference_error`: the part can be measured without it."""
    try:
        return state.build_preview(model_id, params, params_obj=state.last_build.get("params_obj")), {}
    except Exception as exc:
        found = workspace.failure(state, exc, lib_root)
        return None, {"reference_error": "\n".join([found.message, *found.lines])}


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli measure` and return an exit code."""
    open_model = current.resolve_flag(args, args.target, "an ID, or a model's file or folder")
    if open_model is not None:
        state, meta, lib_root = current.find_model(open_model, args.library)
    else:
        state, [target] = items.open_targets([args.target], args.library)
        meta, lib_root = workspace.resolve_single_model(state, target)
    model_id = str(meta["id"])

    with workspace.model_output_to_stderr():
        try:
            if open_model is not None:
                case, settings = current.resolve_case(state, meta, open_model, args.settings)
            else:
                case, settings = evaluate.case_with(state, meta, args.preset, args.settings), args.settings
        except workspace.SetupError:  # a --with the model does not take
            raise
        except Exception as exc:
            if isinstance(exc, ModuleNotFoundError) and exc.name == "build123d":  # the model imports it first thing
                raise workspace.SetupError(f"build123d is not available in {sys.executable}: {exc}") from exc
            workspace.print_failure(workspace.resolve_failure(state, exc, lib_root))
            return 1

        layout = current.resolve_layout(state, meta, open_model, args.layout)
        try:
            _, result, _, _ = state.build_shape(model_id, case.params)
            reference, reference_error = None, {}
            if layout:
                result = state.apply_layout(model_id, layout.key, result, state.last_build.get("params_obj"))
            else:
                reference, reference_error = _reference(state, model_id, case.params, lib_root)
            layouts = state.get_layouts(model_id)
            measured = measure(result, reference, meta, holes=args.holes, layouts=layouts, layout=layout)
        except Exception as exc:
            if isinstance(exc, RuntimeError) and not cad_warmup.HAS_BUILD123D:
                raise workspace.SetupError(str(exc)) from exc
            found = workspace.failure(state, exc, lib_root, str(exc) if isinstance(exc, geometry.GeometryError) else "")
            workspace.print_failure(found, workspace.case_label(case.key, evaluate.with_note(settings), layout))
            return 1

    payload = {
        "version": 1,
        "id": model_id,
        "name": str(meta["name"]),
        "path": str(meta["path"]),
        "preset": case.key,
        "origin": case.origin,
        "variable_overrides": case.variable_overrides(),
        "with": settings,
        **({"layout": layout.key} if layout else {}),
        **measured,
        **reference_error,
    }
    print(json.dumps(payload, indent=2, ensure_ascii=False) if args.json else format_text(payload))
    return 0
