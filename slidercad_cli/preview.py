"""`slidercad-cli preview`: tessellate what a model builds and have `render` draw it, without a display server."""

from __future__ import annotations

import argparse
import math
import tempfile
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import TYPE_CHECKING, Any

from slidercad_worker import cad_warmup, tessellate
from slidercad_worker import export as worker_export

from . import current, evaluate, geometry, items, presets, render, workspace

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


def _mesh(shape: Any, tolerance: float) -> tuple[np.ndarray, np.ndarray, tuple[int, ...]]:
    """The vertices and triangles of a shape, solid by solid and then its loose faces, as `MeshPart` wants them."""
    np = render.require_numpy()
    find_solids = getattr(shape, "solids", None)
    solids = list(find_solids()) if callable(find_solids) else []
    find_faces = getattr(shape, "faces", None)
    if not solids and callable(find_faces) and not list(find_faces()):
        # Only lines, as a sketched path or an axis is: there is no surface to tessellate.
        return np.empty((0, 3), dtype=np.float64), np.empty((0, 3), dtype=np.int64), ()
    pieces = [shape]
    if solids:
        inside = {face for solid in solids for face in solid.faces()}
        pieces = [*solids, *(face for face in shape.faces() if face not in inside)]

    all_vertices, all_triangles, counts, offset = [], [], [], 0
    for index, piece in enumerate(pieces):
        raw_vertices, raw_triangles = piece.tessellate(tolerance)
        vertices = np.array([[v.X, v.Y, v.Z] for v in raw_vertices], dtype=np.float64).reshape(-1, 3)
        triangles = np.array(raw_triangles, dtype=np.int64).reshape(-1, 3)
        if index < len(solids):
            # A solid that is inside out has its triangles facing in, which a section would take for empty.
            if len(triangles):
                corners = vertices[triangles] - vertices.mean(axis=0)
                if np.einsum("ij,ij->", corners[:, 0], np.cross(corners[:, 1], corners[:, 2])) < 0:
                    triangles = triangles[:, ::-1]
            counts.append(len(triangles))
        all_vertices.append(vertices)
        all_triangles.append(triangles + offset)
        offset += len(vertices)
    return np.concatenate(all_vertices), np.concatenate(all_triangles), tuple(counts)


def tessellate_shapes(
    result: Any,
    root_name: str,
    *,
    preview_result: Any = None,
) -> tuple[list[render.MeshPart], list[geometry.Bounds]]:
    """Tessellate printable and optional reference geometry. Also returns the bounds of each printable part."""
    printable = tessellate.collect_named_parts(result, root_name)
    boxes = [box for _, shape, *_ in printable if (box := geometry.shape_bounds(shape)) is not None]
    if not boxes:
        raise ValueError("No printable geometry to preview.")
    reference = (
        tessellate.collect_named_parts(preview_result, "Reference", is_reference=True)
        if preview_result is not None
        else []
    )
    # Fine enough for the part, which the views are framed on.
    tolerance = max(math.hypot(*geometry.Bounds.around(boxes).size) * 0.002, 0.01)

    parts = []
    for _name, shape, hex_color, alpha, is_reference in [*printable, *reference]:
        vertices, triangles, solids = _mesh(shape, tolerance)
        parts.append(
            render.MeshPart(
                vertices=vertices,
                triangles=triangles,
                edges=_sample_shape_edges(shape),
                rgb=_hex_to_rgb(hex_color),
                is_reference=is_reference,
                alpha=alpha,
                solids=solids,
            )
        )
    return parts, boxes


def _section(value: str | None, boxes: Sequence[geometry.Bounds]) -> render.Section:
    """The plane `--section AXIS[=MM]` asks for; without it, or without MM, through the middle of the largest part."""
    axis, equals, text = (value or "y").partition("=")
    axis = axis.strip().lower()
    try:
        if axis not in render.SECTION_VIEWS:
            raise ValueError
        at = float(text) if equals else None
    except ValueError:
        raise workspace.SetupError(f"--section takes x, y or z, and may add =MM, got {value!r}") from None

    index = "xyz".index(axis)
    if at is None:
        # The middle of them all could be the gap between two parts.
        largest = max(boxes, key=lambda box: math.prod(box.size))
        return render.Section(axis, (largest.low[index] + largest.high[index]) / 2)
    bounds = geometry.Bounds.around(boxes)
    low, high = bounds.low[index], bounds.high[index]
    # The ends may be given as `check` prints them, rounded.
    if not low - 0.005 <= at <= high + 0.005:
        span = f"{round(low, 2) + 0.0:.2f} to {round(high, 2) + 0.0:.2f}"
        raise workspace.SetupError(f"--section {value}: the part runs from {span} along {axis.upper()}")
    return render.Section(axis, min(max(at, low), high))


def _section_suffix(section: render.Section) -> str:
    """What to add to a file name for a section that was asked for, as `_sec_y_-5`."""
    at = round(section.at, 6) + 0.0  # never -0
    # Sanitized as a whole, since a leading minus sign would be stripped from the number alone.
    return "_" + worker_export.sanitize_filename_stem(f"sec_{section.axis}_{at:.15g}", "sec")


def _facts(result: Any, meta: Mapping[str, Any], bounds: geometry.Bounds) -> list[str]:
    """What `check` says of this geometry: its size and parts, then a warning for each thing that looks wrong."""
    try:
        built = geometry.describe(result, str(meta["name"]))
    except geometry.GeometryError as exc:
        # It is drawn all the same, as the picture helps to find what is wrong with it.
        return [geometry.size_text(bounds), f"warning: {exc}"]
    return [
        geometry.summary(built),
        *geometry.part_lines(built),
        *(f"warning: {message}" for _, message in geometry.problems(built, printable=geometry.belongs_on_bed(meta))),
    ]


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli preview` and return an exit code."""
    if args.size < 192 or args.size > 4096:
        raise workspace.SetupError("--size must be between 192 and 4096 pixels")
    open_model = current.resolve_flag(args, args.target, "an ID, or a model's file or folder")
    render.require_numpy()

    if open_model is not None:
        state, meta, lib_root = current.find_model(open_model, args.library)
    else:
        state, resolved_targets = items.open_targets([args.target], args.library)
        meta, lib_root = workspace.resolve_single_model(state, resolved_targets[0])
    model_id = str(meta["id"])
    fallback_stem = Path(str(meta["path"])).stem

    try:
        with workspace.model_output_to_stderr():
            if open_model is not None:
                case, settings = current.resolve_case(state, meta, open_model, args.settings)
            else:
                case, settings = evaluate.case_with(state, meta, args.preset, args.settings).case, args.settings
    except workspace.SetupError:  # a --with the model does not take
        raise
    except Exception as exc:
        workspace.print_failure(workspace.resolve_failure(state, exc, lib_root))
        return 1
    case_key, params_dict, preset = case

    try:
        with workspace.model_output_to_stderr():
            _, result, _, raw_stem = state.build_shape(model_id, params_dict)
            preview_result = None
            if not args.no_reference:
                preview_result = state.build_preview(
                    model_id,
                    params_dict,
                    params_obj=state.last_build.get("params_obj"),
                )
            mesh_parts, boxes = tessellate_shapes(result, str(meta["name"]), preview_result=preview_result)
    except Exception as exc:
        if isinstance(exc, RuntimeError) and not cad_warmup.HAS_BUILD123D:
            raise workspace.SetupError(str(exc)) from exc
        workspace.print_failure(workspace.failure(state, exc, lib_root), f"[{case_key}{evaluate.with_note(settings)}] ")
        return 1

    bounds = geometry.Bounds.around(boxes)
    section = _section(args.section, boxes)
    sheet, scale = render.render_contact_sheet(mesh_parts, bounds, section, args.size)

    if args.out:
        out_path = Path(args.out).expanduser().resolve()
    else:
        stem = worker_export.sanitize_filename_stem(raw_stem, fallback_stem)
        if case_key != presets.BASE:
            preset_slug = worker_export.sanitize_filename_stem(case_key, "preset")
            if preset_slug not in stem:
                stem = f"{stem}_{preset_slug}"
        # A file of its own, so that it can be compared with the one without these settings or options.
        stem += evaluate.file_name_suffix(settings)
        if args.section is not None:
            stem += _section_suffix(section)
        if args.no_reference:
            stem += "_noref"
        out_path = (Path(tempfile.gettempdir()) / "slidercad-preview" / f"{stem}.png").resolve()

    render.write_png(out_path, sheet)
    print(str(out_path))
    print(f"views: {'; '.join(', '.join(row) for row in render.VIEWS)} (top row; bottom row)")
    print(f"scale: {scale:.2f} px/mm")
    seen_from = {"front": "the front", "right": "the right", "top": "above"}[render.SECTION_VIEWS[section.axis]]
    print(f"section: across {section.axis.upper()} at {round(section.at, 2) + 0.0:g} mm, seen from {seen_from}")
    print("\n".join(_facts(result, meta, bounds)))
    if origin := presets.origin(preset):
        print(f"preset: {case_key}, {origin}")
    elif open_model is not None:
        print(f"preset: {case_key}")
    return 0
