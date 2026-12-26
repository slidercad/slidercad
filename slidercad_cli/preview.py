"""`slidercad-cli preview`: tessellate what a model builds and have `render` draw it, without a display server."""

from __future__ import annotations

import argparse
import math
import sys
import tempfile
from collections.abc import Sequence
from pathlib import Path
from typing import TYPE_CHECKING, Any

from slidercad_worker import cad_warmup
from slidercad_worker import errors as worker_errors
from slidercad_worker import export as worker_export

from . import presets, render, workspace

if TYPE_CHECKING:
    import numpy as np


def _hex_to_rgb(hex_color: str) -> tuple[int, int, int]:
    cleaned = hex_color.strip().lstrip("#")
    if len(cleaned) == 6:
        try:
            return (int(cleaned[0:2], 16), int(cleaned[2:4], 16), int(cleaned[4:6], 16))
        except ValueError:
            pass
    return (85, 160, 227)


def _sample_shape_edges(shp: Any) -> list[np.ndarray]:
    np = render.require_numpy()
    edges_fn = getattr(shp, "edges", None)
    if not callable(edges_fn):
        return []
    polylines: list[np.ndarray] = []
    try:
        edges = list(edges_fn())
    except Exception:
        return []

    for edge in edges:
        try:
            geom_type = str(getattr(edge, "geom_type", "") or "").upper()
            if "LINE" in geom_type:
                p0 = edge.position_at(0.0)
                p1 = edge.position_at(1.0)
                polylines.append(
                    np.array(
                        [[float(p0.X), float(p0.Y), float(p0.Z)], [float(p1.X), float(p1.Y), float(p1.Z)]],
                        dtype=np.float64,
                    )
                )
                continue
            length = float(getattr(edge, "length", 0.0) or 0.0)
            count = max(8, min(24, math.ceil(length / 2.0) + 4))
            ts = [i / (count - 1) for i in range(count)]
            positions_fn = getattr(edge, "positions", None)
            if callable(positions_fn):
                pts = positions_fn(ts)
            else:
                pts = [edge.position_at(t) for t in ts]
            arr = np.array([[float(p.X), float(p.Y), float(p.Z)] for p in pts], dtype=np.float64)
            if len(arr) >= 2:
                polylines.append(arr)
        except Exception:
            continue
    return polylines


def _tessellate_part_list(
    named_parts: list[tuple[str, Any, str, float, bool]],
    tolerance: float,
) -> list[render.MeshPart]:
    np = render.require_numpy()
    mesh_parts: list[render.MeshPart] = []
    for _name, shp, hex_color, alpha, is_reference in named_parts:
        rgb = _hex_to_rgb(hex_color)
        verts_raw, tris_raw = shp.tessellate(tolerance)
        verts = np.array([[float(v.X), float(v.Y), float(v.Z)] for v in verts_raw], dtype=np.float64)
        tris = np.array([[int(t[0]), int(t[1]), int(t[2])] for t in tris_raw], dtype=np.int32)
        edges = _sample_shape_edges(shp)
        mesh_parts.append(
            render.MeshPart(
                vertices=verts,
                triangles=tris,
                edges=edges,
                rgb=rgb,
                is_reference=is_reference,
                alpha=alpha,
            )
        )
    return mesh_parts


def _parts_bbox(
    parts: Sequence[tuple[str, Any, str, float, bool]],
) -> tuple[float, float, float, float, float, float] | None:
    bounds: list[float] | None = None
    for _, shp, _, _, _ in parts:
        bb_fn = getattr(shp, "bounding_box", None)
        if not callable(bb_fn):
            continue
        bb = bb_fn()
        if not (hasattr(bb, "min") and hasattr(bb, "max")):
            continue
        vals = (
            float(bb.min.X),
            float(bb.min.Y),
            float(bb.min.Z),
            float(bb.max.X),
            float(bb.max.Y),
            float(bb.max.Z),
        )
        if bounds is None:
            bounds = list(vals)
        else:
            bounds[0] = min(bounds[0], vals[0])
            bounds[1] = min(bounds[1], vals[1])
            bounds[2] = min(bounds[2], vals[2])
            bounds[3] = max(bounds[3], vals[3])
            bounds[4] = max(bounds[4], vals[4])
            bounds[5] = max(bounds[5], vals[5])
    return tuple(bounds) if bounds is not None else None  # type: ignore[return-value]


def tessellate_shapes(
    result: Any,
    root_name: str,
    *,
    preview_result: Any = None,
) -> tuple[list[render.MeshPart], tuple[float, float, float]]:
    """Tessellate printable and optional reference geometry into render.MeshPart items and `(dx, dy, dz)` bbox."""
    from slidercad_worker import tessellate

    printable_raw = tessellate.collect_named_parts(result, root_name)
    if not printable_raw:
        raise ValueError("No printable geometry to preview.")
    ref_raw = (
        tessellate.collect_named_parts(preview_result, "Reference", is_reference=True)
        if preview_result is not None
        else []
    )

    printable_bb = _parts_bbox(printable_raw)
    if printable_bb is None:
        raise ValueError("Geometry exposes no bounding box.")
    dx = max(0.0, printable_bb[3] - printable_bb[0])
    dy = max(0.0, printable_bb[4] - printable_bb[1])
    dz = max(0.0, printable_bb[5] - printable_bb[2])

    combined_bb = _parts_bbox([*printable_raw, *ref_raw]) or printable_bb
    diag = math.sqrt(
        (combined_bb[3] - combined_bb[0]) ** 2
        + (combined_bb[4] - combined_bb[1]) ** 2
        + (combined_bb[5] - combined_bb[2]) ** 2
    )
    tolerance = max(diag * 0.002, 0.05)

    parts = _tessellate_part_list([*printable_raw, *ref_raw], tolerance)
    return parts, (dx, dy, dz)


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli preview` and return an exit code."""
    if args.size < 64 or args.size > 4096:
        raise workspace.SetupError("--size must be between 64 and 4096 pixels")
    render.require_numpy()

    state, resolved_targets = workspace.build_workspace([args.file], args.library)
    meta, lib_root = workspace.resolve_single_model(state, resolved_targets[0])
    model_id = str(meta["id"])
    fallback_stem = Path(str(meta["path"])).stem

    try:
        cases = workspace.resolve_model_cases(state, meta, preset_key=args.preset, all_presets=False)
    except (ValueError, TypeError, worker_errors.HttpError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1
    except Exception as exc:  # the model failed to import (a missing module, an error at top level)
        print(f"error: {workspace.import_error_message(exc, lib_root)}", file=sys.stderr)
        return 1

    case_key, params_dict, preset = cases[0]
    try:
        _, result, _, raw_stem = state.build_shape(model_id, params_dict)
        preview_result = None
        if not args.no_reference:
            preview_result = state.build_preview(
                model_id,
                params_dict,
                params_obj=state.last_build.get("params_obj"),
            )
        mesh_parts, (dx, dy, dz) = tessellate_shapes(result, str(meta["name"]), preview_result=preview_result)
    except RuntimeError as exc:
        if not cad_warmup.HAS_BUILD123D:
            raise workspace.SetupError(str(exc)) from exc
        print(f"error: [{case_key}] {workspace.format_build_error(exc)}", file=sys.stderr)
        return 1
    except Exception as exc:
        print(f"error: [{case_key}] {workspace.format_build_error(exc)}", file=sys.stderr)
        return 1

    sheet, info = render.render_contact_sheet(mesh_parts, size=args.size)

    if args.out:
        out_path = Path(args.out).expanduser().resolve()
    else:
        stem = worker_export.sanitize_filename_stem(raw_stem, fallback_stem)
        if args.preset and args.preset != "base":
            preset_slug = worker_export.sanitize_filename_stem(args.preset, "preset")
            if preset_slug not in stem:
                stem = f"{stem}_{preset_slug}"
        out_path = (Path(tempfile.gettempdir()) / "slidercad-preview" / f"{stem}.png").resolve()

    render.write_png(out_path, sheet)
    print(str(out_path))
    print("views: top-left=iso, top-right=front, bottom-left=top, bottom-right=right")
    print(f"scale: {info['scale_px_per_mm']:.2f} px/mm")
    print(f"bbox: {dx:.1f} x {dy:.1f} x {dz:.1f} mm")
    if origin := presets.origin(preset):
        print(f"preset: {case_key}, {origin}")
    return 0
