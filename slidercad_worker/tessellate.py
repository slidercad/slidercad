"""Convert build123d results into the mesh payload three-cad-viewer renders."""

from __future__ import annotations

import array
import base64
import math
import re
import sys
from collections.abc import Callable, Sequence
from dataclasses import dataclass
from typing import Any

from slidercad._shapes import (
    CapturedShape,
    _apply_location,
    _compose_location,
    _shape_location,
    fields_as_dict,
    shape_label,
    unique_name,
    unwrap_builder,
)

from . import cad_warmup, memory
from .meshes import Bounds, Mass, Mesh, MeshCache

DEFAULT_REFERENCE_HEX = "#8c94a3"
DEFAULT_REFERENCE_ALPHA = 0.25


DEFAULT_COLORS = [
    "#55a0e3",
    "#e08b4f",
    "#5ec287",
    "#c972d4",
    "#e0c355",
    "#56c4d4",
    "#e06875",
    "#8e99e8",
]


def _finite_float(val: Any) -> float:
    f = float(val)
    return f if math.isfinite(f) else 0.0


def _color_to_hex(color: Any, fallback: str, fallback_alpha: float = 1.0) -> tuple[str, float]:
    """Convert build123d Color / RGBA tuple / hex string to (#rrggbb, alpha)."""
    if color is None:
        return fallback, fallback_alpha
    if isinstance(color, str):
        return color, 1.0
    vals: list[Any] | None = None
    if hasattr(color, "to_tuple") and callable(color.to_tuple):
        vals = list(color.to_tuple())
    elif isinstance(color, (list, tuple)):
        vals = list(color)
    else:
        try:
            vals = list(color)
        except TypeError:
            vals = None
    if (
        vals is not None
        and len(vals) >= 3
        and all(isinstance(c, (int, float)) and not isinstance(c, bool) for c in vals[:3])
    ):
        rgb = [float(c) for c in vals[:3]]
        scale = 255.0 if max(rgb) <= 1.0 else 1.0
        r, g, b = [max(0, min(255, round(c * scale))) for c in rgb]
        a = (
            float(vals[3])
            if len(vals) > 3 and isinstance(vals[3], (int, float)) and not isinstance(vals[3], bool)
            else 1.0
        )
        return f"#{r:02x}{g:02x}{b:02x}", a
    return fallback, fallback_alpha


def unwrap_shape(obj: Any) -> Any:
    """Unwrap CapturedShape / BuildPart / BuildSketch / BuildLine or Shape wrappers."""
    return unwrap_builder(obj.shape if isinstance(obj, CapturedShape) else obj)


def collect_named_parts(
    result: Any,
    root_name: str,
    *,
    is_reference: bool = False,
) -> list[tuple[str, Any, str, float, bool]]:
    """Flatten Part / Compound / dict / NamedTuple / list into (name, shape, hex_color, alpha, is_reference).

    Each shape is where the model put it: one inside a moved Compound is a moved copy.
    """
    parts: list[tuple[str, Any, str, float, bool]] = []

    def add_item(name: str, item: Any, idx: int, parent_loc: Any = None) -> None:
        explicit_color = None
        if isinstance(item, CapturedShape):
            if item.label:
                name = item.label
            explicit_color = item.color
            item = item.shape
        item = fields_as_dict(item)
        if isinstance(item, dict):
            for sub_idx, (k, v) in enumerate(item.items()):
                sub_lbl = str(k)
                if explicit_color is not None and not isinstance(v, CapturedShape):
                    v = CapturedShape(v, label=sub_lbl, color=explicit_color)
                add_item(sub_lbl, v, idx + sub_idx, parent_loc)
            return
        if isinstance(item, (list, tuple)):
            for sub_idx, sub_item in enumerate(item):
                sub_lbl = shape_label(sub_item) or f"{name}_{sub_idx + 1}"
                if explicit_color is not None:
                    if not isinstance(sub_item, CapturedShape):
                        sub_item = CapturedShape(sub_item, label=sub_lbl, color=explicit_color)
                    elif sub_item.color is None:
                        sub_item = CapturedShape(sub_item.shape, label=sub_lbl, color=explicit_color)
                add_item(sub_lbl, sub_item, idx + sub_idx, parent_loc)
            return
        item = unwrap_shape(item)
        if item is None:
            return
        if isinstance(item, dict):
            for sub_idx, (k, v) in enumerate(item.items()):
                sub_lbl = str(k)
                if explicit_color is not None and not isinstance(v, CapturedShape):
                    v = CapturedShape(v, label=sub_lbl, color=explicit_color)
                add_item(sub_lbl, v, idx + sub_idx, parent_loc)
            return
        if isinstance(item, (list, tuple)):
            add_item(name, item, idx, parent_loc)
            return
        fallback_color = DEFAULT_COLORS[len(parts) % len(DEFAULT_COLORS)]
        # Compound with labeled children
        children = getattr(item, "children", None)
        if children and len(children) > 0:
            parent_color = explicit_color if explicit_color is not None else getattr(item, "color", None)
            # Children are placed relative to their Compound, which keeps its own move to itself.
            loc = _compose_location(parent_loc, _shape_location(item))
            for c_idx, child in enumerate(children):
                child_label = getattr(child, "label", "") or f"{name}_{c_idx + 1}"
                if (
                    parent_color is not None
                    and not isinstance(child, CapturedShape)
                    and getattr(child, "color", None) is None
                ):
                    child = CapturedShape(child, label=child_label, color=parent_color)
                add_item(child_label, child, idx + c_idx, loc)
            return
        color_attr = explicit_color if explicit_color is not None else getattr(item, "color", None)
        if is_reference:
            hex_col, alpha = _color_to_hex(color_attr, DEFAULT_REFERENCE_HEX, DEFAULT_REFERENCE_ALPHA)
        else:
            hex_col, alpha = _color_to_hex(color_attr, fallback_color)
        parts.append((name, _apply_location(item, parent_loc), hex_col, alpha, is_reference))

    result = fields_as_dict(result)
    if isinstance(result, dict):
        for i, (k, v) in enumerate(result.items()):
            add_item(str(k), v, i)
    elif isinstance(result, (list, tuple)):
        for i, v in enumerate(result):
            add_item(shape_label(v) or f"Part_{i + 1}", v, i)
    else:
        add_item(shape_label(result) or root_name, result, 0)

    return parts


def compute_bbox_bounds(wrapped: Any, *, use_triangulation: bool = True) -> Bounds:
    """Compute (xmin, ymin, zmin, xmax, ymax, zmax) compatible across OCCT 7.7-7.9+."""
    from OCP.Bnd import Bnd_Box
    from OCP.BRepBndLib import BRepBndLib

    bnd = Bnd_Box()
    BRepBndLib.AddOptimal_s(wrapped, bnd, use_triangulation, False)
    if bnd.IsVoid():
        return 0.0, 0.0, 0.0, 0.0, 0.0, 0.0
    pmin = bnd.CornerMin()
    pmax = bnd.CornerMax()
    return (
        _finite_float(pmin.X()),
        _finite_float(pmin.Y()),
        _finite_float(pmin.Z()),
        _finite_float(pmax.X()),
        _finite_float(pmax.Y()),
        _finite_float(pmax.Z()),
    )


def _encode_b64_array(values: Any, dtype: str) -> dict[str, str]:
    """Encode a numpy array or Python sequence as a three-cad-viewer inline b64 buffer."""
    if hasattr(values, "tobytes"):
        np_dtype = "<f4" if dtype == "float32" else "<u4"
        raw = values.astype(np_dtype, copy=False).tobytes()
    else:
        typecode = "f" if dtype == "float32" else "I"
        arr = array.array(typecode, values)
        if sys.byteorder != "little":
            arr.byteswap()
        raw = arr.tobytes()
    return {
        "dtype": dtype,
        "codec": "b64",
        "buffer": base64.b64encode(raw).decode("ascii"),
    }


def _encode_shape_buffers(raw_shape: dict[str, Any]) -> dict[str, Any]:
    """Convert raw numeric arrays in a three-cad-viewer shape payload to compact b64 buffers."""
    float_keys = ("vertices", "normals", "edges", "obj_vertices")
    uint_keys = ("triangles", "triangles_per_face", "segments_per_edge", "face_types", "edge_types")
    encoded: dict[str, Any] = {}
    for k in float_keys:
        encoded[k] = _encode_b64_array(raw_shape.get(k, ()), "float32")
    for k in uint_keys:
        encoded[k] = _encode_b64_array(raw_shape.get(k, ()), "uint32")
    return encoded


_AT_ORIGIN: tuple[list[float], list[float]] = ([0.0, 0.0, 0.0], [0.0, 0.0, 0.0, 1.0])

# A row of a rotation is taken as an axis when it is this close to one.
_AXIS_TOLERANCE = 1e-12


@dataclass(frozen=True)
class _Placement:
    """Where a part is: its shape as it was made, and how that is turned and moved."""

    shape: Any
    # The rotation, row by row, and the move after it.
    turn: tuple[float, ...] = (1.0, 0.0, 0.0, 0.0, 1.0, 0.0, 0.0, 0.0, 1.0)
    move: tuple[float, float, float] = (0.0, 0.0, 0.0)
    quaternion: tuple[float, float, float, float] = (0.0, 0.0, 0.0, 1.0)

    @property
    def viewer_loc(self) -> list[list[float]]:
        return [list(self.move), list(self.quaternion)]

    def bounds(self, mesh: Mesh) -> Bounds:
        """The bounds of the part where it is."""
        rows = [self.turn[start : start + 3] for start in (0, 3, 6)]
        if all(sum(abs(abs(n) - 1.0) < _AXIS_TOLERANCE for n in row) == 1 for row in rows):
            # Turned by right angles, or not at all: the box turns with it.
            sides = [[(n * mesh.bounds[axis], n * mesh.bounds[axis + 3]) for axis, n in enumerate(row)] for row in rows]
            # Each side by itself, as an angle may be off by so little that the row still counts as an axis.
            x0, y0, z0 = (sum(map(min, side)) for side in sides)
            x1, y1, z1 = (sum(map(max, side)) for side in sides)
            turned: Bounds = (x0, y0, z0, x1, y1, z1)
        elif (known := mesh.turned_bounds.get(self.turn)) is not None:
            turned = known
        else:
            turned = _exact_bounds(_turned(self.shape, self.quaternion))
            mesh.keep_turned_bounds(self.turn, turned)
        x, y, z = self.move
        return (turned[0] + x, turned[1] + y, turned[2] + z, turned[3] + x, turned[4] + y, turned[5] + z)

    def measure(self, mesh: Mesh) -> list[float]:
        """Numbers that tell the part from nearly any other, and from itself in another place."""
        *spread, x, y, z = mesh.mass
        rows = [self.turn[start : start + 3] for start in (0, 3, 6)]
        centre = [row[0] * x + row[1] * y + row[2] * z + by for row, by in zip(rows, self.move, strict=True)]
        return [*spread, *centre, *self.bounds(mesh)]


def _turned(shape: Any, quaternion: tuple[float, float, float, float]) -> Any:
    from OCP.gp import gp_Quaternion, gp_Trsf
    from OCP.TopLoc import TopLoc_Location

    turn = gp_Trsf()
    turn.SetRotation(gp_Quaternion(*quaternion))
    return shape.Located(TopLoc_Location(turn))


def _placement(wrapped: Any) -> _Placement:
    """Take a kernel shape apart into the shape as made and its place."""
    from OCP.TopLoc import TopLoc_Location

    location = wrapped.Location()
    if location.IsIdentity():
        return _Placement(wrapped)
    matrix = location.Transformation()
    if matrix.IsNegative() or abs(matrix.ScaleFactor() - 1.0) > _AXIS_TOLERANCE:
        return _Placement(wrapped)  # a mirrored or scaled part is meshed where it is
    move, turn = matrix.TranslationPart(), matrix.GetRotation()
    return _Placement(
        shape=wrapped.Located(TopLoc_Location()),
        turn=tuple(matrix.Value(row, column) for row in range(1, 4) for column in range(1, 4)),
        move=(move.X(), move.Y(), move.Z()),
        quaternion=(turn.X(), turn.Y(), turn.Z(), turn.W()),
    )


def _exact_bounds(shape: Any) -> Bounds:
    """The bounds of a kernel shape's surfaces. Drops any mesh it has, which OCCT would measure instead.

    That mesh may also be a finer one of an export, which tessellating would use again.
    """
    from OCP.BRepTools import BRepTools

    BRepTools.Clean_s(shape)
    return compute_bbox_bounds(shape)


def _mass(shape: Any) -> Mass:
    """The mass of a kernel shape: of its solids or, without any, its faces. All zero when it has none."""
    try:
        from OCP.BRepGProp import BRepGProp
        from OCP.GProp import GProp_GProps
        from OCP.TopAbs import TopAbs_ShapeEnum
        from OCP.TopExp import TopExp_Explorer

        weigh = (
            BRepGProp.VolumeProperties_s
            if TopExp_Explorer(shape, TopAbs_ShapeEnum.TopAbs_SOLID).More()
            else BRepGProp.SurfaceProperties_s
        )
        found = GProp_GProps()
        weigh(shape, found)
        centre, spread = found.CentreOfMass(), sorted(found.PrincipalProperties().Moments())
        return (found.Mass(), spread[0], spread[1], spread[2], centre.X(), centre.Y(), centre.Z())
    except Exception:  # no reason to draw nothing: its bounds still tell it from others
        return (0.0,) * 7


def same_measures(one: Any, other: Any) -> bool:
    """Whether two lists of parts, each a name and a measure, are of the same geometry, rounding aside."""
    return len(one) == len(other) and all(
        name == other_name
        and len(numbers) == len(other_numbers)
        and all(math.isclose(a, b, rel_tol=1e-7, abs_tol=1e-4) for a, b in zip(numbers, other_numbers, strict=True))
        for (name, numbers), (other_name, other_numbers) in zip(one, other, strict=True)
    )


def _tessellate_shape(
    shape: Any,
    linear_deflection: float = 0.1,
    angular_deflection: float = 0.2,
) -> tuple[dict[str, Any], Bounds]:
    """Tessellate a kernel shape with ocp_tessellate, which SliderCAD requires to render."""
    if not cad_warmup.HAS_OCP_TESSELLATE:
        raise RuntimeError(
            "ocp_tessellate is not installed in this Python environment, so SliderCAD "
            "cannot tessellate geometry. Install it with: "
            "pip install 'ocp_tessellate>=3.0,<4.0'"
        )

    from ocp_tessellate.tessellator import tessellate as ocp_tess

    bounds = _exact_bounds(shape)
    diag = math.dist(bounds[:3], bounds[3:])
    defl = max(0.02, min(linear_deflection, diag * 0.002 if diag > 0 else 0.1))

    mesh = ocp_tess(
        [shape],
        None,
        quality=defl,
        deviation=defl,
        angular_tolerance=angular_deflection,
        compute_edges=True,
        compute_faces=True,
    )
    return _encode_shape_buffers(mesh), bounds


class Cancelled(Exception):
    """Tessellation stopped because a newer request superseded this render."""


def _part_key(
    shape: Any,
    meshes: MeshCache,
    *,
    remember: bool,
    seen: dict[int, tuple[Any, str]],
) -> str:
    if remember:
        return meshes.key_of(shape)
    known = meshes.known_key(shape)
    if known is not None:
        return known
    shape_hash = hash(shape)
    ephemeral = seen.get(shape_hash)
    if ephemeral is not None and ephemeral[0].IsEqual(shape):
        return ephemeral[1]
    key = meshes.key_of(shape, remember=False)
    seen[shape_hash] = (shape, key)
    return key


def _mesh_part(
    shape: Any,
    meshes: MeshCache,
    *,
    remember: bool = True,
    seen: dict[int, tuple[Any, str]] | None = None,
) -> tuple[Mesh, _Placement]:
    """A part's mesh, from `meshes` when it is there, with where the part goes."""
    placement = _placement(getattr(shape, "wrapped", shape))
    key = _part_key(placement.shape, meshes, remember=remember, seen={} if seen is None else seen)
    mesh = meshes.get(key)
    if mesh is None:
        try:
            buffers, bounds = _tessellate_shape(placement.shape)
        finally:
            memory.clear_ocp_tessellate_cache()
        mesh = Mesh(key, buffers, bounds, _mass(placement.shape))
        meshes.put(mesh)
    return mesh, placement


def _around(boxes: Sequence[Bounds]) -> dict[str, float]:
    """The box around all of `boxes`, as the viewer has it."""
    low = [min(box[axis] for box in boxes) for axis in range(3)]
    high = [max(box[axis + 3] for box in boxes) for axis in range(3)]
    return {
        f"{axis}{end}": _finite_float(corner[index])
        for index, axis in enumerate("xyz")
        for end, corner in (("min", low), ("max", high))
    }


def _sanitize_viewer_node_name(raw: str, fallback: str = "Model") -> str:
    """Return a node label safe for three-cad-viewer's '/' paths and [data-path="..."] selectors."""
    cleaned = str(raw or "").replace('"', "\u2033")
    cleaned = re.sub(r"[\x00-\x1f\x7f\\/]+", "_", cleaned)
    cleaned = re.sub(r"\s+", " ", cleaned).strip()
    return cleaned or fallback


def named_viewer_parts(
    result: Any,
    model_name: str,
    *,
    preview_result: Any = None,
) -> tuple[str, list[tuple[str, str, Any, str, float, bool]]]:
    """Flatten printable and optional reference results into stable viewer part IDs and shapes.

    Returns ``(root_id, [(part_id, clean_name, shape, hex_color, alpha, is_ref), ...])``.
    Both tessellation and B-Rep selection inspection use this so part IDs and clean names
    always match identically.
    """
    root_name = _sanitize_viewer_node_name(model_name, "Model")
    printable_parts = collect_named_parts(result, root_name, is_reference=False)
    if not printable_parts:
        raise ValueError("Model returned no geometry.")
    preview_parts = (
        collect_named_parts(preview_result, "Reference", is_reference=True) if preview_result is not None else []
    )

    root_id = f"/{root_name}"
    named: list[tuple[str, str, Any, str, float, bool]] = []
    taken: set[str] = set()
    for name, shp, hex_color, alpha, is_ref in printable_parts + preview_parts:
        clean_name = unique_name(_sanitize_viewer_node_name(name, "Part"), taken)
        part_id = f"{root_id}/{clean_name}"
        named.append((part_id, clean_name, shp, hex_color, alpha, is_ref))
    return root_id, named


def tessellate_result(
    result: Any,
    model_name: str,
    *,
    preview_result: Any = None,
    meshes: MeshCache | None = None,
    remember_shapes: bool = True,
    cancelled: Callable[[], bool] | None = None,
) -> tuple[dict[str, Any], dict[str, float], list[str]]:
    """Tessellate a model's printable shape(s) and optional context preview into three-cad-viewer v5 JSON.

    Parts whose geometry is in `meshes` are not tessellated again. Each part says which mesh it has, by its
    key, where that goes, and its `measure`, which stays in the worker. Only assembled printable shapes are remembered in `meshes` across calls when
    `remember_shapes` is True; reference and layout shapes are forgotten as soon as tessellation returns.
    """
    meshes = MeshCache() if meshes is None else meshes
    root_id, named_parts = named_viewer_parts(result, model_name, preview_result=preview_result)
    root_name = root_id.lstrip("/")

    viewer_parts: list[dict[str, Any]] = []
    reference_part_ids: list[str] = []
    printable_boxes: list[Bounds] = []
    reference_boxes: list[Bounds] = []
    seen_ephemeral: dict[int, tuple[Any, str]] = {}

    for part_id, clean_name, shp, hex_color, alpha, is_ref in named_parts:
        if cancelled is not None and cancelled():
            raise Cancelled()
        mesh, place = _mesh_part(shp, meshes, remember=remember_shapes and not is_ref, seen=seen_ephemeral)
        (reference_boxes if is_ref else printable_boxes).append(place.bounds(mesh))
        if is_ref:
            reference_part_ids.append(part_id)
        viewer_parts.append(
            {
                "version": 3,
                "id": part_id,
                "name": clean_name,
                "type": "shapes",
                "subtype": "solid",
                "state": [1, 1],
                "color": hex_color,
                "alpha": alpha,
                "loc": place.viewer_loc,
                "measure": place.measure(mesh),
                "mesh": mesh.key,
                "shape": mesh.buffers,
            }
        )

    shapes_root = {
        "version": 3,
        "name": root_name,
        "id": root_id,
        "loc": [list(part) for part in _AT_ORIGIN],
        "bb": _around(printable_boxes + reference_boxes),
        "parts": viewer_parts,
    }
    summary_bb = _around(printable_boxes)
    bbox_summary = {
        **summary_bb,
        "dx": round(summary_bb["xmax"] - summary_bb["xmin"], 3),
        "dy": round(summary_bb["ymax"] - summary_bb["ymin"], 3),
        "dz": round(summary_bb["zmax"] - summary_bb["zmin"], 3),
    }
    return shapes_root, bbox_summary, reference_part_ids
