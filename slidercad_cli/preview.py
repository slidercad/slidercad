"""`slidercad-cli preview`: tessellate what a model builds and have `render` draw it, without a display server."""

from __future__ import annotations

import argparse
import json
import math
import tempfile
from collections.abc import Iterator, Mapping, Sequence
from dataclasses import dataclass
from pathlib import Path
from typing import TYPE_CHECKING, Any, NamedTuple

from slidercad.layouts import LayoutSpec

from slidercad_worker import cad_warmup, tessellate
from slidercad_worker import export as worker_export

from . import current, evaluate, geometry, items, presets, render, workspace

if TYPE_CHECKING:
    import numpy as np


class Picture(NamedTuple):
    """A picture that was written, and what it shows."""

    path: Path
    scale: float  # px/mm
    bounds: geometry.Bounds
    sections: list[render.Section]
    mesh_parts: list[render.MeshPart]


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
            geom_type = str(getattr(edge, "geom_type", "") or "").strip().upper()
            # Not any name that holds LINE, as BSPLINE does.
            if geom_type == "LINE" or geom_type.endswith(".LINE"):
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


def _views(value: str | None) -> tuple[str, ...]:
    """The views `--views` names, in its order, or all of them without it."""
    if value is None:
        return render.VIEW_NAMES
    known = ", ".join(render.VIEW_NAMES)
    views = tuple(name.strip().lower() for name in value.split(","))
    for index, name in enumerate(views):
        if not name:
            raise workspace.SetupError(f"--views takes names separated by commas, from {known}, got {value!r}")
        if name not in render.VIEW_NAMES:
            raise workspace.SetupError(f"--views: there is no view {name!r}, only {known}")
        if name in views[:index]:
            hint = "; for more sections, repeat --section" if name == "section" else ""
            raise workspace.SetupError(f"--views names {name!r} more than once{hint}")
    return views


def _focus(point: str | None, radius: str | None) -> render.Focus | None:
    """What `--focus X,Y,Z` and `--radius MM` ask to frame, or None without them."""
    if point is None and radius is None:
        return None
    if point is None or radius is None:
        raise workspace.SetupError("--focus X,Y,Z and --radius MM go together: where to look, and how far around it")
    try:
        x, y, z = map(_finite, point.split(","))
    except ValueError:
        raise workspace.SetupError(f"--focus takes three numbers in mm, as X,Y,Z, got {point!r}") from None
    try:
        reach = _finite(radius)
        if reach <= 0:
            raise ValueError
    except ValueError:
        raise workspace.SetupError(f"--radius takes a number of mm above 0, got {radius!r}") from None
    return render.Focus((x, y, z), reach)


def _finite(text: str) -> float:
    number = float(text)
    if not math.isfinite(number):
        raise ValueError
    return number


def _options_suffix(
    asked_sections: Sequence[render.Section], views: Sequence[str], focus: render.Focus | None, *, no_reference: bool
) -> str:
    """What to add to a file name for the options that change the picture, as `_sec_y_-5_noref`."""
    named = [f"sec_{section.axis}_{_file_number(section.at)}" for section in asked_sections]
    if tuple(views) != render.VIEW_NAMES:
        named.append("_".join(("views", *views)))
    if focus:
        named.append("_".join(("focus", *map(_file_number, focus.point), f"r{_file_number(focus.radius)}")))
    if no_reference:
        named.append("noref")
    if not named:
        return ""
    # Sanitized as a whole, since a leading minus sign would be stripped from a number alone.
    joined = "_".join(named)
    return "_" + evaluate.shortened(worker_export.sanitize_filename_stem(joined, "options"), joined, 120)


def _file_number(value: float) -> str:
    return f"{round(value, 6) + 0.0:.15g}"  # never -0


def _check(
    result: Any, meta: Mapping[str, Any], *, printable: bool
) -> tuple[geometry.Geometry | None, list[tuple[str, str]]]:
    """What `check` finds of this geometry: the facts, and what looks wrong with it as (code, message)."""
    try:
        built = geometry.describe(result, str(meta["name"]))
    except geometry.GeometryError as exc:
        # It is drawn all the same, as the picture helps to find what is wrong with it.
        return None, [("geometry-error", str(exc))]
    return built, geometry.problems(built, printable=printable)


def _reference(preview_result: Any, mesh_parts: Sequence[render.MeshPart]) -> tuple[geometry.Bounds, int] | None:
    """Where the reference geometry in the picture is, and how many parts it has. None when there is none."""
    drawn = [part for part in mesh_parts if part.is_reference and part.points]
    if not drawn:
        return None
    try:
        return geometry.describe(preview_result, "Reference", require_solids=False).bounds, len(drawn)
    except Exception:
        # Whatever the kernel cannot measure was drawn all the same, so go by that.
        np = render.require_numpy()
        points = np.concatenate([points for part in drawn for points in part.points])
        (x0, y0, z0), (x1, y1, z1) = points.min(axis=0).tolist(), points.max(axis=0).tolist()
        return geometry.Bounds((x0, y0, z0), (x1, y1, z1)), len(drawn)


@dataclass(frozen=True)
class _Report:
    """What `preview` prints about a picture."""

    path: Path
    views: list[list[str]]  # the names of the tiles, row by row
    scale: float
    focus: render.Focus | None
    sections: list[render.Section]
    bounds: geometry.Bounds
    built: geometry.Geometry | None
    problems: list[tuple[str, str]]
    reference: tuple[geometry.Bounds, int] | None
    seconds: float
    preset_key: str
    preset_origin: str
    is_current: bool = False
    layout: LayoutSpec | None = None  # None for the assembled parts

    def to_json(self) -> dict[str, Any]:
        focus = None
        if self.focus:
            focus = {"point": [round(v, 3) + 0.0 for v in self.focus.point], "radius": round(self.focus.radius, 3)}
        return {
            "path": str(self.path),
            "views": self.views,
            "scale": round(self.scale, 4),
            "focus": focus,
            "sections": [
                {"axis": s.axis, "at": round(s.at, 3) + 0.0, "seen_from": render.SECTION_VIEWS[s.axis]}
                for s in self.sections
            ],
            "bounds": self.bounds.to_json(),
            "geometry": self.built.to_json() if self.built else None,
            "warnings": [{"code": code, "message": message} for code, message in self.problems],
            "reference": {**self.reference[0].to_json(), "parts": self.reference[1]} if self.reference else None,
            "built_seconds": round(self.seconds, 3),
            "preset": {"key": self.preset_key, "origin": self.preset_origin or None},
            **({"layout": self.layout.key} if self.layout else {}),
        }

    def lines(self) -> Iterator[str]:
        yield str(self.path)
        order = {1: "", 2: " (top row; bottom row)"}.get(len(self.views), " (top to bottom)")
        yield f"views: {'; '.join(', '.join(row) for row in self.views)}{order}"
        yield f"scale: {self.scale:.2f} px/mm"
        if self.focus:
            point = ", ".join(f"{round(v, 2) + 0.0:.2f}" for v in self.focus.point)
            yield f"focus: ({point}), radius {self.focus.radius:.2f} mm"
        for section in self.sections:
            seen_from = {"front": "the front", "right": "the right", "top": "above"}[render.SECTION_VIEWS[section.axis]]
            yield f"section: across {section.axis.upper()} at {round(section.at, 2) + 0.0:g} mm, seen from {seen_from}"
        size = geometry.summary(self.built) if self.built else geometry.size_text(self.bounds)
        yield f"{size}, built in {self.seconds:.1f} s"
        yield f"bounds: {geometry.range_text(self.bounds)}"
        if self.built:
            yield from geometry.part_lines(self.built)
        for _, message in self.problems:
            yield f"warning: {message}"
        if self.reference:
            bounds, count = self.reference
            parts = f", {count} parts" if count > 1 else ""
            yield f"reference: {geometry.size_text(bounds)} at {geometry.range_text(bounds)}{parts}"
        if self.preset_origin:
            yield f"preset: {self.preset_key}, {self.preset_origin}"
        elif self.is_current:
            yield f"preset: {self.preset_key}"
        if self.layout:
            yield f"layout: {self.layout.key} ({self.layout.label})"


def _default_path(
    raw_stem: str, meta: Mapping[str, Any], preset: str | None, settings: Sequence[str], suffix: str
) -> Path:
    """A file of its own for each preset, setting and option, so that one can be compared with another."""
    stem = worker_export.sanitize_filename_stem(raw_stem, Path(str(meta["path"])).stem)
    if preset and preset != presets.BASE:
        preset_slug = worker_export.sanitize_filename_stem(preset, "preset")
        if preset_slug not in stem:
            stem = f"{stem}_{preset_slug}"
    stem += evaluate.file_name_suffix(settings) + suffix
    return (Path(tempfile.gettempdir()) / "slidercad-preview" / f"{stem}.png").resolve()


def write_picture(
    result: Any,
    meta: Mapping[str, Any],
    raw_stem: str,
    *,
    reference: Any = None,
    preset: str | None = None,
    settings: Sequence[str] = (),
    out: str | None = None,
    size: int = render.DEFAULT_WIDTH,
    sections: Sequence[str] | None = None,
    views: Sequence[str] = render.VIEW_NAMES,
    focus: render.Focus | None = None,
    no_reference: bool = False,
) -> Picture:
    """Draw what a model built, with its `reference` geometry, into the PNG `out`.

    Without `out`, it goes to a temporary file named after the export file name `raw_stem`, the preset, the
    settings, and the options that change the picture.
    """
    mesh_parts, boxes = tessellate_shapes(result, str(meta["name"]), preview_result=reference)
    bounds = geometry.Bounds.around(boxes)
    asked_sections = [_section(value, boxes) for value in sections or ()]
    planes = asked_sections or ([_section(None, boxes)] if "section" in views else [])
    sheet, scale = render.render_contact_sheet(mesh_parts, bounds, planes, size, views=views, focus=focus)
    if out:
        path = Path(out).expanduser().resolve()
    else:
        suffix = _options_suffix(asked_sections, views, focus, no_reference=no_reference)
        path = _default_path(raw_stem, meta, preset, settings, suffix)
    render.write_png(path, sheet)
    return Picture(path, scale, bounds, planes, mesh_parts)


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli preview` and return an exit code."""
    if args.size < 192 or args.size > 4096:
        raise workspace.SetupError("--size must be between 192 and 4096 pixels")
    views = _views(args.views)
    if args.sections and "section" not in views:
        raise workspace.SetupError("--section needs the section view: add section to --views, or leave --views out")
    focus = _focus(args.focus, args.radius)
    open_model = current.resolve_flag(args, args.target, "an ID, or a model's file or folder")
    render.require_numpy()

    if open_model is not None:
        state, meta, lib_root = current.find_model(open_model, args.library)
    else:
        state, resolved_targets = items.open_targets([args.target], args.library)
        meta, lib_root = workspace.resolve_single_model(state, resolved_targets[0])
    model_id = str(meta["id"])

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
    layout = current.resolve_layout(state, meta, open_model, args.layout)

    try:
        with workspace.model_output_to_stderr():
            _, result, build_ms, raw_stem = state.build_shape(model_id, params_dict)
            preview_result = None
            if layout:
                result = state.apply_layout(model_id, layout.key, result, state.last_build.get("params_obj"))
                raw_stem = f"{raw_stem}_{layout.key}"
            elif not args.no_reference:
                preview_result = state.build_preview(
                    model_id,
                    params_dict,
                    params_obj=state.last_build.get("params_obj"),
                )
            picture = write_picture(
                result,
                meta,
                raw_stem,
                reference=preview_result,
                preset=case_key,
                settings=settings,
                out=args.out,
                size=args.size,
                sections=args.sections,
                views=views,
                focus=focus,
                no_reference=args.no_reference,
            )
    except workspace.SetupError:  # a --section outside the part
        raise
    except Exception as exc:
        if isinstance(exc, RuntimeError) and not cad_warmup.HAS_BUILD123D:
            raise workspace.SetupError(str(exc)) from exc
        label = workspace.case_label(case_key, evaluate.with_note(settings), layout)
        workspace.print_failure(workspace.failure(state, exc, lib_root), label)
        return 1

    printable = geometry.belongs_on_bed(meta, state.get_layouts(model_id), layout)
    built, problems = _check(result, meta, printable=printable)
    report = _Report(
        path=picture.path,
        views=[[tile.name for tile in row] for row in render.lay_out(views, picture.sections)],
        scale=picture.scale,
        focus=focus,
        sections=picture.sections,
        bounds=picture.bounds,
        built=built,
        problems=problems,
        reference=_reference(preview_result, picture.mesh_parts),
        seconds=build_ms / 1000.0,
        preset_key=case_key,
        preset_origin=presets.origin(preset),
        is_current=open_model is not None,
        layout=layout,
    )
    if args.json:
        print(json.dumps(report.to_json(), indent=2, ensure_ascii=False))
    else:
        print("\n".join(report.lines()))
    return 0
