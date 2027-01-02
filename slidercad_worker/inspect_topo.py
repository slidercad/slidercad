"""Exact B-Rep face and edge inspection for viewport selection.

Indices follow ``TopTools_IndexedMapOfShape`` + ``TopExp.MapShapes_s`` (0-based via
``FindKey(index + 1)``), matching ``ocp_tessellate``'s ``faces_{index}`` and
``edges_{index}`` numbering 1:1.

This module stays stdlib-safe at import time: all ``OCP`` imports live inside functions
so non-CAD tests can import it cleanly.
"""

from __future__ import annotations

import math
from typing import Any

from . import errors, tessellate


def _finite(val: float) -> float:
    f = float(val)
    return f if math.isfinite(f) else 0.0


def _round4(val: float) -> float:
    return round(_finite(val), 4) + 0.0


def _round6(val: float) -> float:
    return round(_finite(val), 6) + 0.0


def _vec4(x: float, y: float, z: float) -> list[float]:
    return [_round4(x), _round4(y), _round4(z)]


def _vec6(x: float, y: float, z: float) -> list[float]:
    return [_round6(x), _round6(y), _round6(z)]


def _unit(x: float, y: float, z: float) -> tuple[float, float, float] | None:
    fx, fy, fz = _finite(x), _finite(y), _finite(z)
    mag = math.hypot(fx, fy, fz)
    if mag <= 1e-12:
        return None
    return fx / mag, fy / mag, fz / mag


def _canonical_unit(x: float, y: float, z: float) -> list[float] | None:
    """Unit vector with its first non-zero component positive, matching ``slidercad_cli/measure.py``."""
    u = _unit(x, y, z)
    if u is None:
        return None
    rounded = _vec6(*u)
    if next((v for v in rounded if v), 1.0) < 0:
        return [round(-v, 6) + 0.0 for v in rounded]
    return rounded


def _dot(a: tuple[float, float, float], b: tuple[float, float, float]) -> float:
    return a[0] * b[0] + a[1] * b[1] + a[2] * b[2]


def _bounds_dict(topo_shape: Any) -> dict[str, list[float]]:
    x0, y0, z0, x1, y1, z1 = tessellate.compute_bbox_bounds(topo_shape, use_triangulation=False)
    return {
        "min": _vec4(x0, y0, z0),
        "max": _vec4(x1, y1, z1),
        "size": _vec4(x1 - x0, y1 - y0, z1 - z0),
    }


def _new_indexed_shape_map() -> Any:
    try:
        from OCP.TopTools import TopTools_IndexedMapOfShape

        return TopTools_IndexedMapOfShape()
    except ImportError:
        from OCP.collections import IndexedMap_TopoDS_Shape_TopTools_ShapeMapHasher

        return IndexedMap_TopoDS_Shape_TopTools_ShapeMapHasher()


def _map_extent(shape_map: Any) -> int:
    if hasattr(shape_map, "Extent"):
        return int(shape_map.Extent())
    return int(shape_map.Size())


def _downcast_face(shape: Any) -> Any:
    from OCP.TopoDS import TopoDS

    if hasattr(TopoDS, "Face_s"):
        return TopoDS.Face_s(shape)
    return TopoDS.Face(shape)


def _downcast_edge(shape: Any) -> Any:
    from OCP.TopoDS import TopoDS

    if hasattr(TopoDS, "Edge_s"):
        return TopoDS.Edge_s(shape)
    return TopoDS.Edge(shape)


def _surface_type_name(surf_type: Any) -> str:
    from OCP.GeomAbs import GeomAbs_SurfaceType

    names = {
        GeomAbs_SurfaceType.GeomAbs_Plane: "plane",
        GeomAbs_SurfaceType.GeomAbs_Cylinder: "cylinder",
        GeomAbs_SurfaceType.GeomAbs_Cone: "cone",
        GeomAbs_SurfaceType.GeomAbs_Sphere: "sphere",
        GeomAbs_SurfaceType.GeomAbs_Torus: "torus",
        GeomAbs_SurfaceType.GeomAbs_BezierSurface: "bezier",
        GeomAbs_SurfaceType.GeomAbs_BSplineSurface: "bspline",
        GeomAbs_SurfaceType.GeomAbs_SurfaceOfRevolution: "revolution",
        GeomAbs_SurfaceType.GeomAbs_SurfaceOfExtrusion: "extrusion",
        GeomAbs_SurfaceType.GeomAbs_OffsetSurface: "offset",
        GeomAbs_SurfaceType.GeomAbs_OtherSurface: "other",
    }
    return names.get(surf_type, "other")


def _curve_type_name(curve_type: Any) -> str:
    from OCP.GeomAbs import GeomAbs_CurveType

    names = {
        GeomAbs_CurveType.GeomAbs_Line: "line",
        GeomAbs_CurveType.GeomAbs_Circle: "circle",
        GeomAbs_CurveType.GeomAbs_Ellipse: "ellipse",
        GeomAbs_CurveType.GeomAbs_Hyperbola: "hyperbola",
        GeomAbs_CurveType.GeomAbs_Parabola: "parabola",
        GeomAbs_CurveType.GeomAbs_BezierCurve: "bezier",
        GeomAbs_CurveType.GeomAbs_BSplineCurve: "bspline",
        GeomAbs_CurveType.GeomAbs_OffsetCurve: "offset",
        GeomAbs_CurveType.GeomAbs_OtherCurve: "other",
    }
    return names.get(curve_type, "other")


def _inspect_face(face: Any) -> dict[str, Any]:
    from OCP.BRepAdaptor import BRepAdaptor_Surface
    from OCP.BRepGProp import BRepGProp, BRepGProp_Face
    from OCP.BRepTools import BRepTools
    from OCP.gp import gp_Pnt, gp_Vec
    from OCP.GProp import GProp_GProps

    adaptor = BRepAdaptor_Surface(face)
    geometry = _surface_type_name(adaptor.GetType())

    u0, u1, v0, v1 = BRepTools.UVBounds_s(face)
    u_mid = 0.5 * (u0 + u1)
    v_mid = 0.5 * (v0 + v1)

    mid_pnt = gp_Pnt()
    normal_vec = gp_Vec()
    BRepGProp_Face(face).Normal(u_mid, v_mid, mid_pnt, normal_vec)
    unit_normal = _unit(normal_vec.X(), normal_vec.Y(), normal_vec.Z())

    props = GProp_GProps()
    BRepGProp.SurfaceProperties_s(face, props)
    area = _finite(props.Mass())
    if area > 1e-12:
        com = props.CentreOfMass()
        center = _vec4(com.X(), com.Y(), com.Z())
    else:
        center = _vec4(mid_pnt.X(), mid_pnt.Y(), mid_pnt.Z())

    info: dict[str, Any] = {
        "geometry": geometry,
        "bounds": _bounds_dict(face),
        "center": center,
        "area": _round4(area),
    }

    if geometry == "cylinder":
        cyl = adaptor.Cylinder()
        radius = _finite(cyl.Radius())
        origin = cyl.Axis().Location()
        axis_dir = cyl.Axis().Direction()
        axis_raw = (axis_dir.X(), axis_dir.Y(), axis_dir.Z())
        info["radius"] = _round4(radius)
        info["diameter"] = _round4(2.0 * radius)
        if axis := _canonical_unit(*axis_raw):
            info["axis"] = axis
        info["arc_degrees"] = _round4(math.degrees(abs(u1 - u0)))
        if unit_normal is not None:
            from_origin = (mid_pnt.X() - origin.X(), mid_pnt.Y() - origin.Y(), mid_pnt.Z() - origin.Z())
            along = _dot(from_origin, axis_raw)
            radial = (
                from_origin[0] - along * axis_raw[0],
                from_origin[1] - along * axis_raw[1],
                from_origin[2] - along * axis_raw[2],
            )
            info["curvature"] = "convex" if _dot(unit_normal, radial) > 0 else "concave"
    elif geometry == "cone":
        cone = adaptor.Cone()
        origin = cone.Axis().Location()
        axis_dir = cone.Axis().Direction()
        axis_raw = (axis_dir.X(), axis_dir.Y(), axis_dir.Z())
        if axis := _canonical_unit(*axis_raw):
            info["axis"] = axis
        from_origin = (mid_pnt.X() - origin.X(), mid_pnt.Y() - origin.Y(), mid_pnt.Z() - origin.Z())
        along = _dot(from_origin, axis_raw)
        radial = (
            from_origin[0] - along * axis_raw[0],
            from_origin[1] - along * axis_raw[1],
            from_origin[2] - along * axis_raw[2],
        )
        # Its size differs along the axis, so it has one diameter at either end.
        ends = sorted(2.0 * abs(cone.RefRadius() + v * math.sin(cone.SemiAngle())) for v in (v0, v1))
        info["min_diameter"], info["max_diameter"] = _round4(ends[0]), _round4(ends[1])
        if unit_normal is not None and math.hypot(*radial) > 1e-12:
            info["curvature"] = "convex" if _dot(unit_normal, radial) > 0 else "concave"
    elif geometry == "sphere":
        sphere = adaptor.Sphere()
        radius = _finite(sphere.Radius())
        loc = sphere.Location()
        info["radius"] = _round4(radius)
        info["diameter"] = _round4(2.0 * radius)
        if unit_normal is not None:
            radial = (mid_pnt.X() - loc.X(), mid_pnt.Y() - loc.Y(), mid_pnt.Z() - loc.Z())
            info["curvature"] = "convex" if _dot(unit_normal, radial) > 0 else "concave"
    elif geometry == "torus":
        torus = adaptor.Torus()
        axis_dir = torus.Axis().Direction()
        info["radius"] = _round4(torus.MinorRadius())
        info["major_radius"] = _round4(torus.MajorRadius())
        if axis := _canonical_unit(axis_dir.X(), axis_dir.Y(), axis_dir.Z()):
            info["axis"] = axis
    else:
        if unit_normal is not None:
            info["normal"] = _vec6(*unit_normal)

    return info


def _inspect_edge(edge: Any) -> dict[str, Any]:
    from OCP.BRepAdaptor import BRepAdaptor_Curve
    from OCP.BRepGProp import BRepGProp
    from OCP.GProp import GProp_GProps

    adaptor = BRepAdaptor_Curve(edge)
    geometry = _curve_type_name(adaptor.GetType())
    u0 = adaptor.FirstParameter()
    u1 = adaptor.LastParameter()

    props = GProp_GProps()
    BRepGProp.LinearProperties_s(edge, props)
    length = _finite(props.Mass())

    p_start = adaptor.Value(u0)
    p_end = adaptor.Value(u1)

    if geometry == "circle":
        circ_loc = adaptor.Circle().Location()
        center = _vec4(circ_loc.X(), circ_loc.Y(), circ_loc.Z())
    elif geometry == "ellipse":
        ell_loc = adaptor.Ellipse().Location()
        center = _vec4(ell_loc.X(), ell_loc.Y(), ell_loc.Z())
    else:
        p_mid = adaptor.Value(0.5 * (u0 + u1))
        center = _vec4(p_mid.X(), p_mid.Y(), p_mid.Z())

    info: dict[str, Any] = {
        "geometry": geometry,
        "bounds": _bounds_dict(edge),
        "center": center,
        "length": _round4(length),
    }

    if p_start.Distance(p_end) > 1e-4:
        info["start"] = _vec4(p_start.X(), p_start.Y(), p_start.Z())
        info["end"] = _vec4(p_end.X(), p_end.Y(), p_end.Z())

    if geometry == "line":
        d = adaptor.Line().Direction()
        if direction := _canonical_unit(d.X(), d.Y(), d.Z()):
            info["direction"] = direction
    elif geometry == "circle":
        circ = adaptor.Circle()
        radius = _finite(circ.Radius())
        axis_dir = circ.Axis().Direction()
        info["radius"] = _round4(radius)
        info["diameter"] = _round4(2.0 * radius)
        if axis := _canonical_unit(axis_dir.X(), axis_dir.Y(), axis_dir.Z()):
            info["axis"] = axis
        info["arc_degrees"] = _round4(math.degrees(abs(u1 - u0)))
    elif geometry == "ellipse":
        ell = adaptor.Ellipse()
        axis_dir = ell.Axis().Direction()
        info["major_radius"] = _round4(ell.MajorRadius())
        info["minor_radius"] = _round4(ell.MinorRadius())
        if axis := _canonical_unit(axis_dir.X(), axis_dir.Y(), axis_dir.Z()):
            info["axis"] = axis

    return info


def inspect_element(
    shape: Any,
    *,
    part: str,
    part_id: str,
    kind: str,
    index: int,
    reference: bool = False,
) -> dict[str, Any]:
    """Return exact B-Rep geometry details for the 0-based face or edge ``index`` of ``shape``."""
    if kind not in ("face", "edge"):
        raise errors.HttpError(400, f"Invalid selection kind: {kind!r} (expected 'face' or 'edge')")
    if isinstance(index, bool) or not isinstance(index, int) or index < 0:
        raise errors.HttpError(400, "index must be a non-negative integer")

    from OCP.TopAbs import TopAbs_ShapeEnum
    from OCP.TopExp import TopExp

    topo_shape = getattr(shape, "wrapped", shape)
    shape_map = _new_indexed_shape_map()
    shape_type = TopAbs_ShapeEnum.TopAbs_FACE if kind == "face" else TopAbs_ShapeEnum.TopAbs_EDGE
    TopExp.MapShapes_s(topo_shape, shape_type, shape_map)

    count = _map_extent(shape_map)
    if index >= count:
        raise errors.HttpError(
            404, f"{kind.capitalize()} index {index} out of range for part {part!r} ({count} {kind}s)"
        )

    key_shape = shape_map.FindKey(index + 1)
    details = _inspect_face(_downcast_face(key_shape)) if kind == "face" else _inspect_edge(_downcast_edge(key_shape))

    element: dict[str, Any] = {
        "part": part,
        "part_id": part_id,
    }
    if reference:
        element["reference"] = True
    element["kind"] = kind
    element["index"] = index
    element.update(details)
    return element
