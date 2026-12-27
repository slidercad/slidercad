"""Meshes to pixels: the views `preview` draws, a small software rasterizer and a PNG writer.

numpy is the only thing it needs, and it is imported when first used.
"""

from __future__ import annotations

import dataclasses
import itertools
import struct
import zlib
from collections.abc import Sequence
from pathlib import Path
from typing import TYPE_CHECKING, Any, NamedTuple

from . import workspace

if TYPE_CHECKING:
    import numpy as np

    from .geometry import Bounds, Point


def require_numpy() -> Any:
    try:
        import numpy as np_mod
    except ModuleNotFoundError as exc:
        raise workspace.SetupError("numpy is required for slidercad-cli preview") from exc
    return np_mod


_BG_RGB = (244, 245, 247)
_DIVIDER_RGB = (205, 210, 218)
_LABEL_BG_RGB = (232, 234, 238)
_EDGE_RGB = (35, 40, 48)
_REF_EDGE_RGB = (120, 126, 136)
_BED_LINE_RGB = (172, 184, 198)
_SECTION_LINE_RGB = (206, 98, 82)
# The dashes of a section's line and the gaps between them, in pixels, before they grow with the text.
_DASH, _GAP = 6, 4
# How far a cut face of a part is from its colour towards white, which no shading reaches.
_CUT_TINT = 0.55
# About how many rows of pixels, or pixels, are worked on at once, which bounds the memory drawing takes.
_BATCH = 1 << 19
# How much of its space a view fills.
_FILL = 0.9
# Where the light comes from, as the camera sees it: above and to the left.
_LIGHT = (-0.35, 0.45, 0.82)
# The underside faces down the image, so the view from below is lit from there or its faces would be near black.
_LIGHT_FROM_BELOW = (-0.35, -0.45, 0.82)
# How much smaller reference geometry may make the part, so that it is not lost in its surroundings.
_REFERENCE_SHRINK = 1.6
# How far past the plane a section is cut, in mm, so that a face lying on the plane does not count either way.
_PAST_PLANE = 1e-4

# The sheet's width, in pixels.
DEFAULT_WIDTH = 1536
# The tiles of the whole sheet, row by row.
VIEWS = (("iso", "front", "right"), ("below", "top", "section"))
VIEW_NAMES = tuple(itertools.chain(*VIEWS))
# The view a section across each axis is seen as.
SECTION_VIEWS = {"x": "right", "y": "front", "z": "top"}
# The views from the side, which see the bed edge-on.
_SIDE_VIEWS = ("front", "right")
# The views a line shows each section's plane on.
_SECTION_LINE_VIEWS = {"x": ("top",), "y": ("top",), "z": _SIDE_VIEWS}

# 5x7 pixels for each character a label uses.
_FONT = {
    " ": "..... ..... ..... ..... ..... ..... .....",
    "-": "..... ..... ..... ##### ..... ..... .....",
    ".": "..... ..... ..... ..... ..... .##.. .##..",
    "=": "..... ..... ##### ..... ##### ..... .....",
    "0": ".###. #...# #..## #.#.# ##..# #...# .###.",
    "1": "..#.. .##.. ..#.. ..#.. ..#.. ..#.. .###.",
    "2": ".###. #...# ....# ...#. ..#.. .#... #####",
    "3": "##### ...#. ..#.. ...#. ....# #...# .###.",
    "4": "...#. ..##. .#.#. #..#. ##### ...#. ...#.",
    "5": "##### #.... ####. ....# ....# #...# .###.",
    "6": "..##. .#... #.... ####. #...# #...# .###.",
    "7": "##### ....# ...#. ..#.. .#... .#... .#...",
    "8": ".###. #...# #...# .###. #...# #...# .###.",
    "9": ".###. #...# #...# .#### ....# ...#. .##..",
    "B": "####. #...# #...# ####. #...# #...# ####.",
    "C": ".###. #...# #.... #.... #.... #...# .###.",
    "E": "##### #.... #.... ####. #.... #.... #####",
    "F": "##### #.... #.... ####. #.... #.... #....",
    "G": ".###. #...# #.... #.### #...# #...# .####",
    "H": "#...# #...# #...# ##### #...# #...# #...#",
    "I": ".###. ..#.. ..#.. ..#.. ..#.. ..#.. .###.",
    "L": "#.... #.... #.... #.... #.... #.... #####",
    "N": "#...# #...# ##..# #.#.# #..## #...# #...#",
    "O": ".###. #...# #...# #...# #...# #...# .###.",
    "P": "####. #...# #...# ####. #.... #.... #....",
    "R": "####. #...# #...# ####. #.#.. #..#. #...#",
    "S": ".#### #.... #.... .###. ....# ....# ####.",
    "T": "##### ..#.. ..#.. ..#.. ..#.. ..#.. ..#..",
    "W": "#...# #...# #...# #.#.# #.#.# #.#.# .#.#.",
    "X": "#...# #...# .#.#. ..#.. .#.#. #...# #...#",
    "Y": "#...# #...# .#.#. ..#.. ..#.. ..#.. ..#..",
    "Z": "##### ....# ...#. ..#.. .#... #.... #####",
    "m": "..... ..... ##.#. #.#.# #.#.# #.#.# #.#.#",
}


class Section(NamedTuple):
    """A plane to cut the section view through: across `axis` (x, y or z), `at` mm along it."""

    axis: str
    at: float


class Focus(NamedTuple):
    """What to frame in place of the whole part: `radius` mm around `point`."""

    point: Point
    radius: float


class Tile(NamedTuple):
    """One picture on the sheet."""

    name: str  # as `preview` prints it
    seen_as: str  # the view it is drawn from, which for a section is not its name
    section: Section | None = None


def lay_out(views: Sequence[str], sections: Sequence[Section]) -> list[list[Tile]]:
    """The sheet's tiles, row by row, with one for each section where `views` has `section`. The last row may be short."""
    tiles: list[Tile] = []
    for view in views:
        if view != "section":
            tiles.append(Tile(view, view))
            continue
        for section in sections:
            name = "section" if len(sections) == 1 else f"section({section.axis}={_position(section)})"
            tiles.append(Tile(name, SECTION_VIEWS[section.axis], section))
    columns = 2 if len(tiles) == 4 else min(3, len(tiles))
    return [tiles[first : first + columns] for first in range(0, len(tiles), columns)]


def _position(section: Section) -> str:
    return f"{round(section.at, 2) + 0.0:g}"


@dataclasses.dataclass
class MeshPart:
    """Tessellated mesh and B-Rep edge polylines for one part."""

    vertices: np.ndarray  # (N, 3) float64
    triangles: np.ndarray  # (M, 3) int32
    edges: list[np.ndarray]  # each (K, 3) float64
    rgb: tuple[int, int, int]
    is_reference: bool = False
    alpha: float = 1.0  # honoured for reference parts; printable parts are always drawn solid
    # How many of the triangles, from the first on, belong to each solid in turn, wound so that they face out.
    # Any that follow are loose faces, which enclose nothing and so are never cut through.
    solids: tuple[int, ...] = ()

    @property
    def points(self) -> list[np.ndarray]:
        """All that it is drawn from, as arrays of points."""
        return [points for points in (self.vertices, *self.edges) if len(points)]


class _Camera(NamedTuple):
    basis: np.ndarray  # rows: rightwards, upwards, and towards the viewer
    middle: np.ndarray  # where the image's centre is, rightwards and upwards, in mm
    scale: float  # pixels per mm
    light: tuple[float, float, float] = _LIGHT

    def project(self, points: np.ndarray, width: int, height: int) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
        """Each point's column, row and depth. A larger depth is nearer the viewer."""
        view = points @ self.basis.T
        return (
            width * 0.5 + (view[:, 0] - self.middle[0]) * self.scale,
            height * 0.5 - (view[:, 1] - self.middle[1]) * self.scale,
            view[:, 2],
        )


def _normalize(np: Any, vec: np.ndarray) -> np.ndarray:
    return vec / np.linalg.norm(vec)


def _bases(np: Any) -> dict[str, np.ndarray]:
    """The camera basis of each view but `section`, which is seen as one of these."""

    def from_corner(towards_viewer: tuple[float, float, float]) -> np.ndarray:
        forward = _normalize(np, np.array(towards_viewer))
        right = _normalize(np, np.cross((0.0, 0.0, 1.0), forward))
        return np.stack((right, np.cross(forward, right), forward))

    return {
        "iso": from_corner((1.0, -1.0, 0.85)),
        "front": np.array([[1.0, 0.0, 0.0], [0.0, 0.0, 1.0], [0.0, -1.0, 0.0]]),
        "right": np.array([[0.0, 1.0, 0.0], [0.0, 0.0, 1.0], [1.0, 0.0, 0.0]]),
        # From underneath and behind, which shows the bottom, back and left faces.
        "below": from_corner((-1.0, 1.0, -0.85)),
        "top": np.array([[1.0, 0.0, 0.0], [0.0, 1.0, 0.0], [0.0, 0.0, 1.0]]),
    }


# The axes a label gives the part's size along, which are all three when the view is from a corner.
_LABEL_AXES = {"iso": "XYZ", "front": "XZ", "right": "YZ", "below": "XYZ", "top": "XY"}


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
    np: Any,
    sx: np.ndarray,
    sy: np.ndarray,
    depth: np.ndarray,
    triangles: np.ndarray,
    width: int,
    height: int,
    limit: float,
) -> tuple[np.ndarray, np.ndarray]:
    """The depth of the nearest surface at each pixel (-inf where there is none), and which triangle it is.

    `sx`, `sy` and `depth` are per vertex, and a larger depth is nearer the viewer; what is nearer than `limit`
    is left out. A Python loop over the triangles is far too slow, so all their rows of pixels are worked out
    together, and then all the pixels.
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

    # Kept to the image at both ends, since far off it a row's number may be too large for an integer.
    top = np.clip(np.ceil(ya - 0.500001), 0, height).astype(np.int64)
    bottom = np.clip(np.floor(yc - 0.499999), -1, height - 1).astype(np.int64)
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
            of_tri = drawn[tri[span]]
            closer = (at > near[pixel]) & (at <= limit)
            # Where several fall on one pixel any of them may be written, so go on with those nearer than it.
            # This is a few times faster than np.maximum.at.
            while closer.any():
                pixel, at, of_tri = pixel[closer], at[closer], of_tri[closer]
                near[pixel] = at
                won = at == near[pixel]
                owner[pixel[won]] = of_tri[won]
                closer = at > near[pixel]
    return near.reshape(height, width), owner.reshape(height, width)


def _layer(
    np: Any, parts: Sequence[MeshPart], camera: _Camera, backdrop: np.ndarray, limit: float
) -> tuple[np.ndarray, np.ndarray, np.ndarray]:
    """Draw `parts` alone, over `backdrop`: their colour, depth and opacity at each pixel.

    With a finite `limit` this is a section: what is nearer is removed, and where the plane runs through a
    solid, its cut face is drawn there.
    """
    height, width, _ = backdrop.shape
    color = backdrop.copy()
    depth = np.full((height, width), -np.inf)
    alpha = np.zeros((height, width))
    light = _normalize(np, np.array(camera.light))
    cuts = []
    for part in parts:
        if not len(part.triangles):
            continue  # only lines, which are drawn below
        sx, sy, at = camera.project(part.vertices, width, height)
        # Flat two-sided Lambert shading, from the normals as the camera sees them.
        corners = (part.vertices @ camera.basis.T)[part.triangles]
        normals = np.cross(corners[:, 1] - corners[:, 0], corners[:, 2] - corners[:, 0])
        length = np.linalg.norm(normals, axis=1)
        lit = np.abs(normals @ light) / np.where(length > 1e-12, length, np.inf)
        shades = np.clip(np.round(np.outer(0.32 + 0.68 * lit, part.rgb)), 0, 255).astype(np.uint8)
        # Only the nearest surface is drawn, but the app shows the front and back of what one sees through.
        opacity = 1.0 - (1.0 - part.alpha) ** 2 if part.is_reference else 1.0

        cut = np.zeros((height, width), dtype=bool)
        if np.isfinite(limit):
            # A section looks for the plane inside one solid at a time, so that others cannot hide it.
            ends = np.cumsum((0, *part.solids, len(part.triangles) - sum(part.solids))).tolist()
            bodies = [np.arange(first, end) for first, end in itertools.pairwise(ends)]
        else:
            # What faces away on a solid is never seen, and leaving it out halves the work.
            open_faces = np.arange(len(part.triangles)) >= sum(part.solids)
            bodies = [np.flatnonzero(open_faces | (normals[:, 2] > 0))]
        for index, body in enumerate(bodies):
            near, owner = _nearest(np, sx, sy, at, part.triangles[body], width, height, limit)
            hit = near > depth
            depth[hit] = near[hit]
            color[hit] = shades[body[owner[hit]]]
            alpha[hit] = opacity
            if np.isfinite(limit) and index < len(part.solids):
                # The nearest thing left of a solid faces away only when the plane is inside it.
                found = owner >= 0
                cut[found] |= normals[body[owner[found]], 2] < 0
        if cut.any():
            cuts.append((part, cut))

    z_eps = max(0.005 * max(width, height) / camera.scale, 0.02)
    for part in parts:
        edge_rgb = _REF_EDGE_RGB if part.is_reference else _EDGE_RGB
        _draw_edges(np, color, depth, part.edges, camera, limit, z_eps, edge_rgb)

    # Cut faces lie on the plane, in front of all that is left, and are outlined last so that none hides a line.
    for part, cut in cuts:
        see_through = part.is_reference and part.alpha < 1.0
        rgb = np.array(part.rgb, dtype=np.float64)
        color[cut] = np.round(rgb if see_through else rgb + (255 - rgb) * _CUT_TINT).astype(np.uint8)
        depth[cut] = limit
        alpha[cut] = max(part.alpha, 0.75) if see_through else 1.0
    for part, cut in cuts:
        # Around the outside, which leaves a thin wall its own colour.
        around = np.zeros_like(cut)
        around[1:] |= cut[:-1]
        around[:-1] |= cut[1:]
        around[:, 1:] |= cut[:, :-1]
        around[:, :-1] |= cut[:, 1:]
        around &= ~cut
        color[around] = _REF_EDGE_RGB if part.is_reference else _EDGE_RGB
        depth[around] = limit
        alpha[around] = 1.0
    return color, depth, alpha


def _inside(
    np: Any, x0: np.ndarray, y0: np.ndarray, x1: np.ndarray, y1: np.ndarray, width: int, height: int
) -> tuple[np.ndarray, np.ndarray]:
    """How far along each segment it enters and leaves the image, from 0 to 1. One that misses it leaves before it enters.

    This is Liang-Barsky clipping, to a pixel more than the image on each side.
    """
    enter, leave = np.zeros(len(x0)), np.ones(len(x0))
    for start, along, end in ((x0, x1 - x0, width), (y0, y1 - y0, height)):
        # Where it crosses the two sides. One that runs beside them never does, and is all in or all out.
        moving = np.where(along == 0, 1.0, along)
        low, high = (-1 - start) / moving, (end - start) / moving
        beside = along == 0
        within = (start >= -1) & (start <= end)
        enter = np.maximum(enter, np.where(beside, np.where(within, 0.0, np.inf), np.minimum(low, high)))
        leave = np.minimum(leave, np.where(beside, 1.0, np.maximum(low, high)))
    return enter, leave


def _draw_edges(
    np: Any,
    color: np.ndarray,
    depth: np.ndarray,
    edges: Sequence[np.ndarray],
    camera: _Camera,
    limit: float,
    z_eps: float,
    edge_rgb: tuple[int, int, int],
) -> None:
    polylines = [poly for poly in edges if len(poly) > 1]
    if not polylines:
        return
    height, width = depth.shape
    x0, y0, z0 = camera.project(np.concatenate([poly[:-1] for poly in polylines]), width, height)
    x1, y1, z1 = camera.project(np.concatenate([poly[1:] for poly in polylines]), width, height)
    # Only what is on the image, as zoomed in, a segment may run on for millions of pixels.
    enter, leave = _inside(np, x0, y0, x1, y1, width, height)
    shown = enter <= leave
    x0, y0, z0, x1, y1, z1 = x0[shown], y0[shown], z0[shown], x1[shown], y1[shown], z1[shown]
    enter, part = enter[shown], (leave - enter)[shown]
    # One point for each pixel of a segment's length, for all segments at once.
    steps = np.maximum(np.ceil(np.hypot(x1 - x0, y1 - y0) * part).astype(np.int64), 2)
    of, along = _expand(np, steps)
    t = enter[of] + part[of] * (along / (steps[of] - 1))
    px = np.rint(x0[of] + (x1 - x0)[of] * t).astype(np.int64)
    py = np.rint(y0[of] + (y1 - y0)[of] * t).astype(np.int64)
    pz = z0[of] + (z1 - z0)[of] * t
    keep = (px >= 0) & (px < width) & (py >= 0) & (py < height) & (pz <= limit + 10 * _PAST_PLANE)
    px, py, pz = px[keep], py[keep], pz[keep]
    visible = (pz + z_eps) >= depth[py, px]
    color[py[visible], px[visible]] = edge_rgb


def _draw_view(np: Any, parts: Sequence[MeshPart], camera: _Camera, backdrop: np.ndarray, limit: float) -> np.ndarray:
    # Lines alone have no surface to see through, and are drawn among the solid parts, which can hide them.
    see_through = [p for p in parts if p.is_reference and p.alpha < 1.0 and len(p.triangles)]
    solid = [p for p in parts if not (p.is_reference and p.alpha < 1.0 and len(p.triangles))]
    color, depth, _ = _layer(np, solid, camera, backdrop, limit)
    if see_through:
        ref_color, ref_depth, ref_alpha = _layer(np, see_through, camera, backdrop, limit)
        over = ref_depth > depth
        alpha = ref_alpha[over][:, None]
        blended = color[over] * (1.0 - alpha) + ref_color[over] * alpha
        color[over] = np.clip(np.round(blended), 0, 255).astype(np.uint8)
    return color


def _draw_text(np: Any, image: np.ndarray, text: str, x: int, y: int, zoom: int) -> None:
    for index, char in enumerate(text):
        dots = np.array([[dot == "#" for dot in row] for row in _FONT[char].split()])
        dots = dots.repeat(zoom, axis=0).repeat(zoom, axis=1)
        left = x + index * 6 * zoom
        image[y : y + 7 * zoom, left : left + 5 * zoom][dots] = _EDGE_RGB


def _line_across(np: Any, image: np.ndarray, camera: _Camera, axis: str, at: float) -> np.ndarray:
    """The pixels of `image` where a plane that the camera sees edge-on is, to draw on: none when it is out of view."""
    height, width, _ = image.shape
    index = "xyz".index(axis)
    x, y, _ = camera.project(np.eye(3)[[index]] * at, width, height)
    # Rounded as edges are, to line up with those that lie on the plane.
    if camera.basis[0][index]:
        column = int(np.rint(x[0]))
        return image[:, column] if 0 <= column < width else image[:0, 0]
    row = int(np.rint(y[0]))
    return image[row] if 0 <= row < height else image[:0, 0]


def _label(bounds: Bounds, tile: Tile) -> str:
    """A tile's name and the part's size as it shows it."""
    sizes = dict(zip("XYZ", bounds.size, strict=True))
    title = tile.name.upper()
    if tile.section:
        title = f"SECTION {tile.section.axis.upper()}={_position(tile.section)}"
    return title + "".join(f"  {axis} {sizes[axis]:.1f}" for axis in _LABEL_AXES[tile.seen_as]) + " mm"


def _points(np: Any, parts: Sequence[MeshPart]) -> np.ndarray:
    return np.concatenate([points for part in parts for points in part.points])


def _frame(
    np: Any, parts: Sequence[MeshPart], bases: Sequence[np.ndarray], width: int, height: int, focus: Focus | None
) -> list[_Camera]:
    """A camera for each basis, all at one scale, that shows the printable parts whole, or only `focus`.

    Reference geometry widens the frame only so far; what is left of it runs off the edge.
    """
    if focus:
        scale = min(width, height) * _FILL / 2 / focus.radius
        return [_Camera(basis, np.array(focus.point) @ basis[:2].T, scale) for basis in bases]
    part = _points(np, [p for p in parts if not p.is_reference])
    everything = _points(np, parts)
    room = np.array([width, height]) * _FILL

    def extents(points: np.ndarray) -> list[tuple[np.ndarray, np.ndarray]]:
        seen = [points @ basis[:2].T for basis in bases]
        return [(uv.min(axis=0), uv.max(axis=0)) for uv in seen]

    def fit(boxes: list[tuple[np.ndarray, np.ndarray]]) -> float:
        return min(float(np.min(room / np.maximum(high - low, 1e-6))) for low, high in boxes)

    part_boxes, all_boxes = extents(part), extents(everything)
    scale = max(fit(all_boxes), fit(part_boxes) / _REFERENCE_SHRINK)
    half = room / scale / 2
    return [
        # Centred on everything, but never so far that the part leaves the frame.
        _Camera(basis, np.clip((low + high) / 2, part_high - half, part_low + half), scale)
        for basis, (part_low, part_high), (low, high) in zip(bases, part_boxes, all_boxes, strict=True)
    ]


def _cut_limit(bounds: Bounds, section: Section, towards_viewer: float) -> float:
    """The depth past which a section removes what is nearer. `towards_viewer` is 1 or -1, along the section's axis."""
    axis = "xyz".index(section.axis)
    nearest_low = min(towards_viewer * bounds.low[axis], towards_viewer * bounds.high[axis])
    # Just past the plane, and at the far end of the part just before it, so that there is always a cut to see.
    return max(towards_viewer * section.at - _PAST_PLANE, nearest_low + _PAST_PLANE)


def render_contact_sheet(
    parts: Sequence[MeshPart],
    bounds: Bounds,
    sections: Section | Sequence[Section],
    width: int = DEFAULT_WIDTH,
    *,
    views: Sequence[str] = VIEW_NAMES,
    focus: Focus | None = None,
) -> tuple[np.ndarray, float]:
    """Draw `views` as `lay_out` places them, in one `(H, W, 3)` uint8 image. Returns it and its scale in px/mm.

    The image is `width` pixels wide. `bounds` are the printable part's, which the labels and the sections' planes
    go by.
    """
    np = require_numpy()
    rows = lay_out(views, [sections] if isinstance(sections, Section) else sections)
    tiles = [tile for row in rows for tile in row]
    cuts = [tile.section for tile in tiles if tile.section]
    columns = len(rows[0])
    size = width // columns
    sheet = np.full((len(rows) * size, width, 3), _BG_RGB, dtype=np.uint8)

    labels = [_label(bounds, tile) for tile in tiles]
    # Text grows with the image, as far as the longest label fits. None does on very small tiles.
    zoom = min(max(1, round(size / 256)), size // (6 * max(map(len, labels)) + 6))
    strip = 11 * zoom

    bases = _bases(np)
    cameras = _frame(np, parts, [bases[tile.seen_as] for tile in tiles], size, size - strip, focus)
    dash, gap = _DASH * max(1, zoom), _GAP * max(1, zoom)

    for index, (tile, label, camera) in enumerate(zip(tiles, labels, cameras, strict=True)):
        row, column = divmod(index, columns)
        image = sheet[row * size : (row + 1) * size, column * size : (column + 1) * size]
        view = image[strip:]
        if tile.seen_as == "below":
            camera = camera._replace(light=_LIGHT_FROM_BELOW)
        limit = np.inf
        if tile.section:
            limit = _cut_limit(bounds, tile.section, camera.basis[2]["xyz".index(tile.section.axis)])
        if tile.seen_as in _SIDE_VIEWS:
            _line_across(np, view, camera, "z", 0.0)[:] = _BED_LINE_RGB  # behind the parts, as they are drawn over it
        view[:] = _draw_view(np, parts, camera, view, limit)
        for cut in cuts:
            if tile.name in _SECTION_LINE_VIEWS[cut.axis]:
                line = _line_across(np, view, camera, cut.axis, cut.at)
                line[np.arange(len(line)) % (dash + gap) < dash] = _SECTION_LINE_RGB
        if zoom:
            image[:strip] = _LABEL_BG_RGB
            _draw_text(np, image, label, 3 * zoom, 2 * zoom, zoom)

    for row in range(1, len(rows)):
        sheet[row * size, :] = _DIVIDER_RGB
    for column in range(1, columns):
        sheet[:, column * size] = _DIVIDER_RGB
    return sheet, cameras[0].scale
