"""Meshes to pixels: the views `preview` draws, a small software rasterizer and a PNG writer.

numpy is the only thing it needs, and it is imported when first used.
"""

from __future__ import annotations

import dataclasses
import math
import struct
import zlib
from collections.abc import Sequence
from pathlib import Path
from typing import TYPE_CHECKING, Any

from . import workspace

if TYPE_CHECKING:
    import numpy as np


def require_numpy() -> Any:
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
    np = require_numpy()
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
    np = require_numpy()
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
