"""Convert build123d results into the mesh payload three-cad-viewer renders."""

from __future__ import annotations

import array
import base64
import dataclasses
import math
import re
import sys
from typing import Any

from slidercad.runner import _apply_location, _compose_location, _shape_location

from . import cad_warmup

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


@dataclasses.dataclass
class CapturedShape:
    shape: Any
    label: str = ""
    color: Any = None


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
    if isinstance(obj, CapturedShape):
        obj = obj.shape
    if hasattr(obj, "part") and obj.part is not None:
        return obj.part
    if hasattr(obj, "sketch") and obj.sketch is not None:
        return obj.sketch
    if hasattr(obj, "line") and obj.line is not None:
        return obj.line
    return obj


def collect_named_parts(
    result: Any,
    root_name: str,
    *,
    is_reference: bool = False,
) -> list[tuple[str, Any, str, float, bool]]:
    """Flatten Part / Compound / dict / list into (name, shape, hex_color, alpha, is_reference).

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
        if isinstance(item, dict):
            for sub_idx, (k, v) in enumerate(item.items()):
                sub_lbl = str(k)
                if explicit_color is not None and not isinstance(v, CapturedShape):
                    v = CapturedShape(v, label=sub_lbl, color=explicit_color)
                add_item(sub_lbl, v, idx + sub_idx, parent_loc)
            return
        if isinstance(item, (list, tuple)):
            for sub_idx, sub_item in enumerate(item):
                if isinstance(sub_item, CapturedShape):
                    sub_lbl = sub_item.label or getattr(sub_item.shape, "label", "") or f"{name}_{sub_idx + 1}"
                    if explicit_color is not None and sub_item.color is None:
                        sub_item = CapturedShape(sub_item.shape, label=sub_lbl, color=explicit_color)
                else:
                    sub_lbl = getattr(sub_item, "label", "") or f"{name}_{sub_idx + 1}"
                    if explicit_color is not None:
                        sub_item = CapturedShape(sub_item, label=sub_lbl, color=explicit_color)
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

    if isinstance(result, dict):
        for i, (k, v) in enumerate(result.items()):
            add_item(str(k), v, i)
    elif isinstance(result, (list, tuple)):
        for i, v in enumerate(result):
            if isinstance(v, CapturedShape):
                lbl = v.label or getattr(v.shape, "label", "") or f"Part_{i + 1}"
            else:
                lbl = getattr(v, "label", "") or f"Part_{i + 1}"
            add_item(lbl, v, i)
    else:
        if isinstance(result, CapturedShape):
            lbl = result.label or getattr(result.shape, "label", "") or root_name
        else:
            lbl = getattr(result, "label", "") or root_name
        add_item(lbl, result, 0)

    return parts


def compute_bbox_bounds(wrapped: Any) -> tuple[float, float, float, float, float, float]:
    """Compute (xmin, ymin, zmin, xmax, ymax, zmax) compatible across OCCT 7.7-7.9+."""
    from OCP.Bnd import Bnd_Box
    from OCP.BRepBndLib import BRepBndLib

    bnd = Bnd_Box()
    BRepBndLib.AddOptimal_s(wrapped, bnd, True, False)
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


def _tessellate_shape(
    shape: Any,
    cache_tag: str,
    linear_deflection: float = 0.1,
    angular_deflection: float = 0.2,
) -> tuple[dict[str, Any], dict[str, float]]:
    """Tessellate a shape with ocp_tessellate, which SliderCAD requires to render."""
    if not cad_warmup.HAS_OCP_TESSELLATE:
        raise RuntimeError(
            "ocp_tessellate is not installed in this Python environment, so SliderCAD "
            "cannot tessellate geometry. Install it with: "
            "pip install 'ocp_tessellate>=3.0,<4.0'"
        )

    from ocp_tessellate.tessellator import tessellate as ocp_tess

    wrapped = getattr(shape, "wrapped", shape)
    xmin, ymin, zmin, xmax, ymax, zmax = compute_bbox_bounds(wrapped)
    diag = math.sqrt((xmax - xmin) ** 2 + (ymax - ymin) ** 2 + (zmax - zmin) ** 2)
    defl = max(0.02, min(linear_deflection, diag * 0.002 if diag > 0 else 0.1))

    mesh = ocp_tess(
        [wrapped],
        cache_tag,
        quality=defl,
        deviation=defl,
        angular_tolerance=angular_deflection,
        compute_edges=True,
        compute_faces=True,
    )
    bbox = {
        "xmin": xmin,
        "xmax": xmax,
        "ymin": ymin,
        "ymax": ymax,
        "zmin": zmin,
        "zmax": zmax,
    }
    return _encode_shape_buffers(mesh), bbox


def _sanitize_viewer_node_name(raw: str, fallback: str = "Model") -> str:
    """Return a node label safe for three-cad-viewer's '/' paths and [data-path="..."] selectors."""
    cleaned = str(raw or "").replace('"', "\u2033")
    cleaned = re.sub(r"[\x00-\x1f\x7f\\/]+", "_", cleaned)
    cleaned = re.sub(r"\s+", " ", cleaned).strip()
    return cleaned or fallback


def tessellate_result(
    result: Any,
    model_name: str,
    cache_prefix: str = "",
    *,
    preview_result: Any = None,
) -> tuple[dict[str, Any], dict[str, float], list[str]]:
    """Tessellate a model's printable shape(s) and optional context preview into three-cad-viewer v5 JSON."""
    root_name = _sanitize_viewer_node_name(model_name, "Model")
    printable_parts = collect_named_parts(result, root_name, is_reference=False)
    if not printable_parts:
        raise ValueError("Model returned no geometry.")
    preview_parts = (
        collect_named_parts(preview_result, "Reference", is_reference=True) if preview_result is not None else []
    )
    named_parts = printable_parts + preview_parts

    root_id = f"/{root_name}"
    viewer_parts: list[dict[str, Any]] = []
    reference_part_ids: list[str] = []
    g_xmin = g_ymin = g_zmin = float("inf")
    g_xmax = g_ymax = g_zmax = float("-inf")
    p_xmin = p_ymin = p_zmin = float("inf")
    p_xmax = p_ymax = p_zmax = float("-inf")

    seen_names: dict[str, int] = {}
    for name, shp, hex_color, alpha, is_ref in named_parts:
        clean_name = _sanitize_viewer_node_name(name, "Part")
        count = seen_names.get(clean_name, 0)
        seen_names[clean_name] = count + 1
        if count > 0:
            clean_name = f"{clean_name}_{count + 1}"

        part_id = f"{root_id}/{clean_name}"
        if is_ref:
            reference_part_ids.append(part_id)

        tag_name = f"ref:{clean_name}" if is_ref else clean_name
        cache_tag = f"{cache_prefix}:{tag_name}" if cache_prefix else tag_name
        shape_data, bb = _tessellate_shape(shp, cache_tag)
        g_xmin = min(g_xmin, bb["xmin"])
        g_xmax = max(g_xmax, bb["xmax"])
        g_ymin = min(g_ymin, bb["ymin"])
        g_ymax = max(g_ymax, bb["ymax"])
        g_zmin = min(g_zmin, bb["zmin"])
        g_zmax = max(g_zmax, bb["zmax"])

        if not is_ref:
            p_xmin = min(p_xmin, bb["xmin"])
            p_xmax = max(p_xmax, bb["xmax"])
            p_ymin = min(p_ymin, bb["ymin"])
            p_ymax = max(p_ymax, bb["ymax"])
            p_zmin = min(p_zmin, bb["zmin"])
            p_zmax = max(p_zmax, bb["zmax"])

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
                "loc": [[0.0, 0.0, 0.0], [0.0, 0.0, 0.0, 1.0]],
                "shape": shape_data,
            }
        )

    overall_bb = {
        "xmin": _finite_float(g_xmin),
        "xmax": _finite_float(g_xmax),
        "ymin": _finite_float(g_ymin),
        "ymax": _finite_float(g_ymax),
        "zmin": _finite_float(g_zmin),
        "zmax": _finite_float(g_zmax),
    }
    shapes_root = {
        "version": 3,
        "name": root_name,
        "id": root_id,
        "loc": [[0.0, 0.0, 0.0], [0.0, 0.0, 0.0, 1.0]],
        "bb": overall_bb,
        "parts": viewer_parts,
    }
    summary_bb = {
        "xmin": _finite_float(p_xmin),
        "xmax": _finite_float(p_xmax),
        "ymin": _finite_float(p_ymin),
        "ymax": _finite_float(p_ymax),
        "zmin": _finite_float(p_zmin),
        "zmax": _finite_float(p_zmax),
    }
    bbox_summary = {
        **summary_bb,
        "dx": round(summary_bb["xmax"] - summary_bb["xmin"], 3),
        "dy": round(summary_bb["ymax"] - summary_bb["ymin"], 3),
        "dz": round(summary_bb["zmax"] - summary_bb["zmin"], 3),
    }
    return shapes_root, bbox_summary, reference_part_ids
