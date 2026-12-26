"""Meshes to pixels: the views `preview` draws, a small software rasterizer and a PNG writer.

numpy is the only thing it needs, and it is imported when first used.
"""

from __future__ import annotations

import dataclasses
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
# About how many rows of pixels, or pixels, are worked on at once, which bounds the memory drawing takes.
_BATCH = 1 << 19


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


def _expand(np: Any, counts: np.ndarray) -> tuple[np.ndarray, np.ndarray]:
    """For `counts[i]` items of each `i`: every item's `i`, and its place among those of the same `i`."""
    of = np.repeat(np.arange(len(counts)), counts)
    return of, np.arange(len(of)) - np.repeat(np.cumsum(counts) - counts, counts)


def _batches(np: Any, counts: np.ndarray) -> list[np.ndarray]:
    """Split the indices of `counts` so that the counts of each batch add up to about `_BATCH` at most."""
    total = np.cumsum(counts)
    cuts = np.searchsorted(total, np.arange(_BATCH, total[-1] if len(total) else 0, _BATCH))
    return np.split(np.arange(len(counts)), cuts)


def _nearest(
    np: Any, sx: np.ndarray, sy: np.ndarray, depth: np.ndarray, triangles: np.ndarray, width: int, height: int
) -> tuple[np.ndarray, np.ndarray]:
    """The depth of the nearest surface at each pixel (-inf where there is none), and which triangle it is.

    `sx`, `sy` and `depth` are per vertex, and a larger depth is nearer the viewer. A Python loop over the
    triangles is far too slow, so all their rows of pixels are worked out together, and then all the pixels.
    """
    near = np.full(width * height, -np.inf)
    owner = np.full(width * height, -1, dtype=np.int64)
    x, y, z = sx[triangles], sy[triangles], depth[triangles]
    area = (x[:, 1] - x[:, 0]) * (y[:, 2] - y[:, 0]) - (x[:, 2] - x[:, 0]) * (y[:, 1] - y[:, 0])
    # Leave out those on edge, off the image, or slipping between two columns of pixel centres.
    left = np.maximum(np.ceil(x.min(axis=1) - 0.500001), 0)
    right = np.minimum(np.floor(x.max(axis=1) - 0.499999), width - 1)
    drawn = np.flatnonzero((np.abs(area) >= 1e-9) & (right >= left))
    x, y, z, area = x[drawn], y[drawn], z[drawn], area[drawn]

    # Depth is a plane over each triangle.
    dx1, dx2 = x[:, 1] - x[:, 0], x[:, 2] - x[:, 0]
    dy1, dy2 = y[:, 1] - y[:, 0], y[:, 2] - y[:, 0]
    dz1, dz2 = z[:, 1] - z[:, 0], z[:, 2] - z[:, 0]
    depth_by_x = (dz1 * dy2 - dz2 * dy1) / area
    depth_by_y = (dx1 * dz2 - dx2 * dz1) / area

    # A row of pixels runs from the edge between the top and bottom corners to one of the other two edges.
    order = np.argsort(y, axis=1)
    xa, xb, xc = np.take_along_axis(x, order, axis=1).T
    ya, yb, yc = np.take_along_axis(y, order, axis=1).T
    long_lean = (xc - xa) / (yc - ya)  # not flat, as the area is not 0
    upper_lean = (xb - xa) / np.where(yb > ya, yb - ya, np.inf)
    lower_lean = (xc - xb) / np.where(yc > yb, yc - yb, np.inf)

    top = np.maximum(np.ceil(ya - 0.500001), 0).astype(np.int64)
    bottom = np.minimum(np.floor(yc - 0.499999), height - 1).astype(np.int64)
    tall = np.maximum(bottom - top + 1, 0)
    for batch in _batches(np, tall):
        of, down = _expand(np, tall[batch])
        tri = batch[of]
        row = top[tri] + down
        py = np.clip(row + 0.5, ya[tri], yc[tri])
        long_x = xa[tri] + long_lean[tri] * (py - ya[tri])
        short_x = xb[tri] + np.where(py < yb[tri], upper_lean[tri], lower_lean[tri]) * (py - yb[tri])
        first = np.clip(np.ceil(np.minimum(long_x, short_x) - 0.500001), 0, width).astype(np.int64)
        last = np.clip(np.floor(np.maximum(long_x, short_x) - 0.499999), -1, width - 1).astype(np.int64)
        count = np.maximum(last - first + 1, 0)

        row_depth = z[tri, 0] + depth_by_y[tri] * (row + 0.5 - y[tri, 0]) - depth_by_x[tri] * x[tri, 0]
        for part in _batches(np, count):
            of, along = _expand(np, count[part])
            span = part[of]
            column = first[span] + along
            at = row_depth[span] + depth_by_x[tri[span]] * (column + 0.5)
            pixel = row[span] * width + column
            closer = at > near[pixel]
            pixel, at, span = pixel[closer], at[closer], span[closer]
            np.maximum.at(near, pixel, at)
            won = at == near[pixel]
            owner[pixel[won]] = drawn[tri[span[won]]]
    return near.reshape(height, width), owner.reshape(height, width)


def _rasterize_part(
    np: Any,
    color_buf: np.ndarray,
    z_buf: np.ndarray,
    part: MeshPart,
    center: np.ndarray,
    basis: np.ndarray,
    scale: float,
    light_dir: np.ndarray,
) -> None:
    """Draw a part's surfaces where they are nearer than what `z_buf` holds. `basis` is right, up, forward."""
    if part.vertices.size == 0 or part.triangles.size == 0:
        return
    height, width = z_buf.shape
    view = (part.vertices - center) @ basis.T
    near, owner = _nearest(
        np,
        width * 0.5 + view[:, 0] * scale,
        height * 0.5 - view[:, 1] * scale,
        view[:, 2],
        part.triangles,
        width,
        height,
    )

    # View-space normals for flat two-sided Lambert shading.
    corners = view[part.triangles]
    normals = np.cross(corners[:, 1] - corners[:, 0], corners[:, 2] - corners[:, 0])
    length = np.linalg.norm(normals, axis=1)
    lit = np.abs(normals @ light_dir) / np.where(length > 1e-12, length, np.inf)
    shades = np.clip(np.round(np.outer(0.32 + 0.68 * lit, part.rgb)), 0, 255).astype(np.uint8)

    hit = near > z_buf
    z_buf[hit] = near[hit]
    color_buf[hit] = shades[owner[hit]]


def _draw_edges(
    np: Any,
    color_buf: np.ndarray,
    z_buf: np.ndarray,
    part: MeshPart,
    center: np.ndarray,
    basis: np.ndarray,
    scale: float,
    z_eps: float,
    edge_rgb: tuple[int, int, int],
) -> None:
    polylines = [poly for poly in part.edges if len(poly) > 1]
    if not polylines:
        return
    height, width = z_buf.shape
    start = (np.concatenate([poly[:-1] for poly in polylines]) - center) @ basis.T
    end = (np.concatenate([poly[1:] for poly in polylines]) - center) @ basis.T
    x0, x1 = width * 0.5 + start[:, 0] * scale, width * 0.5 + end[:, 0] * scale
    y0, y1 = height * 0.5 - start[:, 1] * scale, height * 0.5 - end[:, 1] * scale
    # One point for each pixel of a segment's length, for all segments at once.
    steps = np.maximum(np.ceil(np.hypot(x1 - x0, y1 - y0)).astype(np.int64), 2)
    of, along = _expand(np, steps)
    t = along / (steps[of] - 1)
    px = np.rint(x0[of] + (x1 - x0)[of] * t).astype(np.int64)
    py = np.rint(y0[of] + (y1 - y0)[of] * t).astype(np.int64)
    pz = start[of, 2] + (end - start)[of, 2] * t
    in_bounds = (px >= 0) & (px < width) & (py >= 0) & (py < height)
    px, py, pz = px[in_bounds], py[in_bounds], pz[in_bounds]
    visible = (pz + z_eps) >= z_buf[py, px]
    color_buf[py[visible], px[visible]] = edge_rgb


def _render_tile(
    np: Any,
    parts: Sequence[MeshPart],
    center: np.ndarray,
    basis: np.ndarray,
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
        _rasterize_part(np, color_buf, z_buf, part, center, basis, scale, light_dir)
    for part in solid:
        edge_rgb = _REF_EDGE_RGB if part.is_reference else _EDGE_RGB
        _draw_edges(np, color_buf, z_buf, part, center, basis, scale, z_eps, edge_rgb)

    if see_through:
        ref_color = np.full((tile, tile, 3), _BG_RGB, dtype=np.uint8)
        ref_z = np.full((tile, tile), -np.inf, dtype=np.float64)
        ref_alpha = np.zeros((tile, tile), dtype=np.float64)
        for part in see_through:
            z_before = ref_z.copy()
            _rasterize_part(np, ref_color, ref_z, part, center, basis, scale, light_dir)
            # Only the nearest surface is drawn, but the app shows a part's front and back faces.
            ref_alpha[ref_z > z_before] = 1.0 - (1.0 - part.alpha) ** 2
        for part in see_through:
            _draw_edges(np, ref_color, ref_z, part, center, basis, scale, z_eps, _REF_EDGE_RGB)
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
        tile_img = _render_tile(np, parts, center, np.stack((right, up, fwd)), scale, tile, diag, light_dir)
        sheet[row : row + tile, col : col + tile] = tile_img

    sheet[tile, :, :] = _DIVIDER_RGB
    sheet[:, tile, :] = _DIVIDER_RGB
    return sheet, {"scale_px_per_mm": scale, "views": ("iso", "front", "top", "right")}
