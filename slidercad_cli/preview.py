"""`slidercad-cli preview`: render a 2x2 orthographic PNG contact sheet without a display server."""

from __future__ import annotations

import argparse
import dataclasses
import math
import struct
import sys
import tempfile
import zlib
from collections.abc import Sequence
from pathlib import Path
from typing import TYPE_CHECKING, Any

from slidercad_worker import cad_warmup
from slidercad_worker import errors as worker_errors
from slidercad_worker import export as worker_export

from . import presets, workspace

if TYPE_CHECKING:
    import numpy as np


def _require_numpy() -> Any:
    try:
        import numpy as np_mod
    except ModuleNotFoundError as exc:
        raise workspace.SetupError("numpy is required for slidercad-cli preview") from exc
    return np_mod


_BG_RGB = (244, 245, 247)
_DIVIDER_RGB = (205, 210, 218)
_EDGE_RGB = (35, 40, 48)
_REF_EDGE_RGB = (120, 126, 136)


@dataclasses.dataclass
class MeshPart:
    """Tessellated mesh and B-Rep edge polylines for one part."""

    vertices: np.ndarray  # (N, 3) float64
    triangles: np.ndarray  # (M, 3) int32
    edges: list[np.ndarray]  # each (K, 3) float64
    rgb: tuple[int, int, int]
    is_reference: bool = False
    alpha: float = 1.0  # honoured for reference parts; printable parts are always drawn solid


def _hex_to_rgb(hex_color: str) -> tuple[int, int, int]:
    cleaned = hex_color.strip().lstrip("#")
    if len(cleaned) == 6:
        try:
            return (int(cleaned[0:2], 16), int(cleaned[2:4], 16), int(cleaned[4:6], 16))
        except ValueError:
            pass
    return (85, 160, 227)


def _normalize(np: Any, vec: np.ndarray) -> np.ndarray:
    norm = float(np.linalg.norm(vec))
    return vec / norm if norm > 1e-12 else vec


def _view_bases(np: Any) -> list[tuple[str, np.ndarray, np.ndarray, np.ndarray]]:
    iso_fwd = _normalize(np, np.array([1.0, -1.0, 0.85], dtype=np.float64))
    iso_right = _normalize(np, np.cross(np.array([0.0, 0.0, 1.0], dtype=np.float64), iso_fwd))
    iso_up = _normalize(np, np.cross(iso_fwd, iso_right))
    return [
        ("iso", iso_right, iso_up, iso_fwd),
        (
            "front",
            np.array([1.0, 0.0, 0.0], dtype=np.float64),
            np.array([0.0, 0.0, 1.0], dtype=np.float64),
            np.array([0.0, -1.0, 0.0], dtype=np.float64),
        ),
        (
            "top",
            np.array([1.0, 0.0, 0.0], dtype=np.float64),
            np.array([0.0, 1.0, 0.0], dtype=np.float64),
            np.array([0.0, 0.0, 1.0], dtype=np.float64),
        ),
        (
            "right",
            np.array([0.0, 1.0, 0.0], dtype=np.float64),
            np.array([0.0, 0.0, 1.0], dtype=np.float64),
            np.array([1.0, 0.0, 0.0], dtype=np.float64),
        ),
    ]


def _light_dir(np: Any) -> np.ndarray:
    return _normalize(np, np.array([-0.35, 0.45, 0.82], dtype=np.float64))


def _png_chunk(tag: bytes, data: bytes) -> bytes:
    crc = zlib.crc32(tag + data) & 0xFFFFFFFF
    return struct.pack(">I", len(data)) + tag + data + struct.pack(">I", crc)


def encode_png(rgb: np.ndarray) -> bytes:
    """Encode an (H, W, 3) uint8 RGB array as a PNG byte string using stdlib zlib."""
    np = _require_numpy()
    arr = np.ascontiguousarray(rgb, dtype=np.uint8)
    if arr.ndim != 3 or arr.shape[2] != 3:
        raise ValueError(f"Expected (H, W, 3) RGB array, got {arr.shape}")
    height, width, _ = arr.shape
    raw_rows = np.empty((height, width * 3 + 1), dtype=np.uint8)
    raw_rows[:, 0] = 0
    raw_rows[:, 1:] = arr.reshape(height, width * 3)
    ihdr = struct.pack(">IIBBBBB", width, height, 8, 2, 0, 0, 0)
    idat = zlib.compress(raw_rows.tobytes(), level=6)
    return b"".join(
        [
            b"\x89PNG\r\n\x1a\n",
            _png_chunk(b"IHDR", ihdr),
            _png_chunk(b"IDAT", idat),
            _png_chunk(b"IEND", b""),
        ]
    )


def write_png(path: Path, rgb: np.ndarray) -> None:
    """Write an (H, W, 3) uint8 RGB array to `path`."""
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(encode_png(rgb))


def _rasterize_part(
    np: Any,
    color_buf: np.ndarray,
    z_buf: np.ndarray,
    part: MeshPart,
    center: np.ndarray,
    right: np.ndarray,
    up: np.ndarray,
    fwd: np.ndarray,
    scale: float,
    tile: int,
    light_dir: np.ndarray,
) -> None:
    if part.vertices.size == 0 or part.triangles.size == 0:
        return
    rel = part.vertices - center
    vx = rel @ right
    vy = rel @ up
    vz = rel @ fwd
    sx = tile * 0.5 + vx * scale
    sy = tile * 0.5 - vy * scale

    tris = part.triangles
    p0x, p1x, p2x = sx[tris[:, 0]], sx[tris[:, 1]], sx[tris[:, 2]]
    p0y, p1y, p2y = sy[tris[:, 0]], sy[tris[:, 1]], sy[tris[:, 2]]
    z0, z1, z2 = vz[tris[:, 0]], vz[tris[:, 1]], vz[tris[:, 2]]

    # View-space normals for flat two-sided Lambert shading.
    v0 = np.stack((vx[tris[:, 0]], vy[tris[:, 0]], vz[tris[:, 0]]), axis=1)
    v1 = np.stack((vx[tris[:, 1]], vy[tris[:, 1]], vz[tris[:, 1]]), axis=1)
    v2 = np.stack((vx[tris[:, 2]], vy[tris[:, 2]], vz[tris[:, 2]]), axis=1)
    normals = np.cross(v1 - v0, v2 - v0)
    n_len = np.linalg.norm(normals, axis=1)
    valid_n = n_len > 1e-12
    ndotl = np.zeros(len(tris), dtype=np.float64)
    ndotl[valid_n] = np.abs((normals[valid_n] / n_len[valid_n, None]) @ light_dir)
    intensities = 0.32 + 0.68 * ndotl

    base_rgb = np.array(part.rgb, dtype=np.float64)
    for idx in range(len(tris)):
        area = (p1x[idx] - p0x[idx]) * (p2y[idx] - p0y[idx]) - (p2x[idx] - p0x[idx]) * (p1y[idx] - p0y[idx])
        if abs(area) < 1e-9:
            continue
        min_x = max(0, math.floor(min(p0x[idx], p1x[idx], p2x[idx])))
        max_x = min(tile - 1, math.ceil(max(p0x[idx], p1x[idx], p2x[idx])))
        min_y = max(0, math.floor(min(p0y[idx], p1y[idx], p2y[idx])))
        max_y = min(tile - 1, math.ceil(max(p0y[idx], p1y[idx], p2y[idx])))
        if min_x > max_x or min_y > max_y:
            continue

        xs = np.arange(min_x, max_x + 1, dtype=np.float64) + 0.5
        ys = np.arange(min_y, max_y + 1, dtype=np.float64) + 0.5
        gx, gy = np.meshgrid(xs, ys)

        w0 = ((p1x[idx] - gx) * (p2y[idx] - gy) - (p2x[idx] - gx) * (p1y[idx] - gy)) / area
        w1 = ((p2x[idx] - gx) * (p0y[idx] - gy) - (p0x[idx] - gx) * (p2y[idx] - gy)) / area
        w2 = 1.0 - w0 - w1
        inside = (w0 >= -1e-6) & (w1 >= -1e-6) & (w2 >= -1e-6)
        if not np.any(inside):
            continue

        z_vals = w0 * z0[idx] + w1 * z1[idx] + w2 * z2[idx]
        sub_z = z_buf[min_y : max_y + 1, min_x : max_x + 1]
        hit = inside & (z_vals > sub_z)
        if not np.any(hit):
            continue

        sub_z[hit] = z_vals[hit]
        shaded = np.clip(np.round(base_rgb * intensities[idx]), 0, 255).astype(np.uint8)
        sub_c = color_buf[min_y : max_y + 1, min_x : max_x + 1]
        sub_c[hit] = shaded


def _draw_edges(
    np: Any,
    color_buf: np.ndarray,
    z_buf: np.ndarray,
    part: MeshPart,
    center: np.ndarray,
    right: np.ndarray,
    up: np.ndarray,
    fwd: np.ndarray,
    scale: float,
    tile: int,
    z_eps: float,
    edge_rgb: tuple[int, int, int],
) -> None:
    if not part.edges:
        return
    rgb_arr = np.array(edge_rgb, dtype=np.uint8)
    for poly in part.edges:
        if len(poly) < 2:
            continue
        rel = poly - center
        sx = tile * 0.5 + (rel @ right) * scale
        sy = tile * 0.5 - (rel @ up) * scale
        vz = rel @ fwd
        for i in range(len(poly) - 1):
            x0, y0, z0 = float(sx[i]), float(sy[i]), float(vz[i])
            x1, y1, z1 = float(sx[i + 1]), float(sy[i + 1]), float(vz[i + 1])
            steps = max(2, math.ceil(math.hypot(x1 - x0, y1 - y0)))
            t = np.linspace(0.0, 1.0, steps)
            px = np.rint(x0 + (x1 - x0) * t).astype(np.int32)
            py = np.rint(y0 + (y1 - y0) * t).astype(np.int32)
            pz = z0 + (z1 - z0) * t
            in_bounds = (px >= 0) & (px < tile) & (py >= 0) & (py < tile)
            if not np.any(in_bounds):
                continue
            px = px[in_bounds]
            py = py[in_bounds]
            pz = pz[in_bounds]
            visible = (pz + z_eps) >= z_buf[py, px]
            if np.any(visible):
                color_buf[py[visible], px[visible]] = rgb_arr


def _render_tile(
    np: Any,
    parts: Sequence[MeshPart],
    center: np.ndarray,
    right: np.ndarray,
    up: np.ndarray,
    fwd: np.ndarray,
    scale: float,
    tile: int,
    diag: float,
    light_dir: np.ndarray,
) -> np.ndarray:
    color_buf = np.full((tile, tile, 3), _BG_RGB, dtype=np.uint8)
    z_buf = np.full((tile, tile), -np.inf, dtype=np.float64)
    z_eps = max(diag * 0.004, 0.05)

    see_through = [p for p in parts if p.is_reference and p.alpha < 1.0]
    solid = [p for p in parts if not (p.is_reference and p.alpha < 1.0)]

    for part in solid:
        _rasterize_part(np, color_buf, z_buf, part, center, right, up, fwd, scale, tile, light_dir)
    for part in solid:
        edge_rgb = _REF_EDGE_RGB if part.is_reference else _EDGE_RGB
        _draw_edges(np, color_buf, z_buf, part, center, right, up, fwd, scale, tile, z_eps, edge_rgb)

    if see_through:
        ref_color = np.full((tile, tile, 3), _BG_RGB, dtype=np.uint8)
        ref_z = np.full((tile, tile), -np.inf, dtype=np.float64)
        ref_alpha = np.zeros((tile, tile), dtype=np.float64)
        for part in see_through:
            z_before = ref_z.copy()
            _rasterize_part(np, ref_color, ref_z, part, center, right, up, fwd, scale, tile, light_dir)
            # Only the nearest surface is drawn, but the app shows a part's front and back faces.
            ref_alpha[ref_z > z_before] = 1.0 - (1.0 - part.alpha) ** 2
        for part in see_through:
            _draw_edges(np, ref_color, ref_z, part, center, right, up, fwd, scale, tile, z_eps, _REF_EDGE_RGB)
        ref_mask = np.isfinite(ref_z) & (ref_z > z_buf)
        if np.any(ref_mask):
            alpha = ref_alpha[ref_mask][:, None]
            blended = color_buf[ref_mask].astype(np.float64) * (1.0 - alpha) + ref_color[ref_mask] * alpha
            color_buf[ref_mask] = np.clip(np.round(blended), 0, 255).astype(np.uint8)

    return color_buf


def render_contact_sheet(parts: Sequence[MeshPart], size: int = 1024) -> tuple[np.ndarray, dict[str, Any]]:
    """Render a 2x2 orthographic contact sheet (iso, front, top, right) as an `(H, W, 3)` uint8 array."""
    np = _require_numpy()
    view_bases = _view_bases(np)
    light_dir = _light_dir(np)
    tile = max(32, int(size) // 2)
    out_size = tile * 2
    sheet = np.full((out_size, out_size, 3), _BG_RGB, dtype=np.uint8)

    non_empty = [p.vertices for p in parts if p.vertices.size > 0]
    if not non_empty:
        sheet[tile, :, :] = _DIVIDER_RGB
        sheet[:, tile, :] = _DIVIDER_RGB
        return sheet, {"scale_px_per_mm": 0.0, "views": ("iso", "front", "top", "right")}

    all_verts = np.vstack(non_empty)
    vmin = all_verts.min(axis=0)
    vmax = all_verts.max(axis=0)
    center = (vmin + vmax) * 0.5
    diag = float(np.linalg.norm(vmax - vmin))

    rel_all = all_verts - center
    max_span = 1e-6
    for _, right, up, _ in view_bases:
        px = rel_all @ right
        py = rel_all @ up
        max_span = max(max_span, float(px.max() - px.min()), float(py.max() - py.min()))

    scale = (tile * 0.88) / max_span
    positions = [(0, 0), (0, tile), (tile, 0), (tile, tile)]
    for (row, col), (_, right, up, fwd) in zip(positions, view_bases, strict=True):
        tile_img = _render_tile(np, parts, center, right, up, fwd, scale, tile, diag, light_dir)
        sheet[row : row + tile, col : col + tile] = tile_img

    sheet[tile, :, :] = _DIVIDER_RGB
    sheet[:, tile, :] = _DIVIDER_RGB
    return sheet, {"scale_px_per_mm": scale, "views": ("iso", "front", "top", "right")}


def _sample_shape_edges(shp: Any) -> list[np.ndarray]:
    np = _require_numpy()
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
) -> list[MeshPart]:
    np = _require_numpy()
    mesh_parts: list[MeshPart] = []
    for _name, shp, hex_color, alpha, is_reference in named_parts:
        rgb = _hex_to_rgb(hex_color)
        verts_raw, tris_raw = shp.tessellate(tolerance)
        verts = np.array([[float(v.X), float(v.Y), float(v.Z)] for v in verts_raw], dtype=np.float64)
        tris = np.array([[int(t[0]), int(t[1]), int(t[2])] for t in tris_raw], dtype=np.int32)
        edges = _sample_shape_edges(shp)
        mesh_parts.append(
            MeshPart(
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
) -> tuple[list[MeshPart], tuple[float, float, float]]:
    """Tessellate printable and optional reference geometry into MeshPart items and `(dx, dy, dz)` bbox."""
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
    _require_numpy()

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

    sheet, info = render_contact_sheet(mesh_parts, size=args.size)

    if args.out:
        out_path = Path(args.out).expanduser().resolve()
    else:
        stem = worker_export.sanitize_filename_stem(raw_stem, fallback_stem)
        if args.preset and args.preset != "base":
            preset_slug = worker_export.sanitize_filename_stem(args.preset, "preset")
            if preset_slug not in stem:
                stem = f"{stem}_{preset_slug}"
        out_path = (Path(tempfile.gettempdir()) / "slidercad-preview" / f"{stem}.png").resolve()

    write_png(out_path, sheet)
    print(str(out_path))
    print("views: top-left=iso, top-right=front, bottom-left=top, bottom-right=right")
    print(f"scale: {info['scale_px_per_mm']:.2f} px/mm")
    print(f"bbox: {dx:.1f} x {dy:.1f} x {dz:.1f} mm")
    if origin := presets.origin(preset):
        print(f"preset: {case_key}, {origin}")
    return 0
