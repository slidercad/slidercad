"""Faces that hang: too flat to print on the layer below them, and not held closely enough to be bridged.

A face that leans out further than the limit is fine where a straight line to what holds it on both sides is short
enough to bridge, or where what holds it is next to it. What holds a face is the part going on downwards from its
edge, the print bed, or something just below it. Where the part goes up from its edge, nothing does.
"""

from __future__ import annotations

import math
from collections import defaultdict
from collections.abc import Iterator, Sequence
from itertools import pairwise
from typing import TYPE_CHECKING, NamedTuple

from .geometry import BED_TOLERANCE, Bounds
from .surface import Surface, bounds_of, corner_numbers, groups

if TYPE_CHECKING:
    import numpy as np

# How far past the steepest angle a face may be, in degrees: a cone's triangles are a little flatter than the cone.
_ANGLE_TOLERANCE = 0.5
# How steeply the part has to go on down from an edge to hold it, as the sine of the angle. Where two curved faces
# meet, the mesh goes up and down a little.
_DOWNWARDS = 0.3
# How far past the longest bridge a line may be, in mm, as the one straight across falls between two directions.
_SPAN_TOLERANCE = 0.1
# How far a face may hang out from what holds it, in mm. So little droops, if at all, where nobody sees it.
_LEDGE = 2.0
# A hanging area smaller than this, in mm², is the edge of a detail.
_MIN_AREA = 4.0
# What is this close below a face, in mm, holds it up as it sags: a layer or two, or a print-in-place gap.
_RESTING = 0.5
# A face this close to flat, in degrees, is laid down as one layer, which can bridge. Steeper ones cannot.
_FLAT = 20.0
# The directions in which a bridge is looked for.
_DIRECTIONS = 18
# At most how many points of a face are looked at, and how much area each stands for at least, in mm².
_POINTS = 400
_POINT_AREA = 0.1


class Overhang(NamedTuple):
    """A face held at one side or not at all."""

    reach: float | None  # how far it is from what holds it, in mm, or None when nothing does
    angle: float  # from upright, in degrees, at its flattest
    bounds: Bounds


class Bridge(NamedTuple):
    """A flat face held on both sides."""

    span: float  # in mm
    bounds: Bounds


class _Piece(NamedTuple):
    """A triangle that hangs, or the part of one that does."""

    corners: np.ndarray  # (3, 3)
    triangle: int
    sides: tuple[int, ...]  # the side of the triangle that each side of the piece is on, or _CUT or _INSIDE
    beyond: np.ndarray | None = None  # a corner of the triangle that is on the other side of the cut


# A side of a piece where it was cut from the rest of the triangle, and one between two pieces that both hang.
_CUT, _INSIDE = -1, -2


class _Edge(NamedTuple):
    """Where a region ends."""

    piece: int
    start: np.ndarray
    end: np.ndarray
    is_held: bool  # whether the part goes on below it


class _Region(NamedTuple):
    """Hanging pieces that join, and the edges around them as seen from above."""

    corners: np.ndarray  # (N, 3, 3)
    normals: np.ndarray  # (N, 3)
    edges: np.ndarray  # (M, 2, 2)
    held: np.ndarray  # (M,): whether the part goes on below each edge
    holes: np.ndarray  # (M,): how wide the hole is that each edge is around, in mm, or infinite for any other edge


def hanging(surface: Surface, scene: Surface, max_angle: float, max_span: float) -> tuple[list[Overhang], list[Bridge]]:
    """What hangs further than prints on a part. `max_angle` is in degrees from upright.

    `scene` is every part that is printed along with it, itself included.
    """
    found = [_judge(region, scene, max_span) for region in _regions(surface, max_angle)]
    return [one for one in found if isinstance(one, Overhang)], [one for one in found if isinstance(one, Bridge)]


def _regions(surface: Surface, max_angle: float) -> Iterator[_Region]:
    """The regions of a part that lean out past `max_angle` and are not on the bed."""
    import numpy as np

    pieces = list(_pieces(surface, -math.sin(math.radians(max_angle + _ANGLE_TOLERANCE))))
    if not pieces:
        return
    links, outline = _joins(surface, pieces)
    label = groups(len(pieces), links)
    members, edges = defaultdict(list), defaultdict(list)
    for index, piece in enumerate(pieces):
        members[label[index]].append(piece)
    for edge in outline:
        edges[label[edge.piece]].append(edge)
    for group, joined in members.items():
        if edges[group]:
            around = np.array([(edge.start, edge.end) for edge in edges[group]])
            held = np.array([edge.is_held for edge in edges[group]])
            yield _Region(
                np.array([piece.corners for piece in joined]),
                surface.normals[[piece.triangle for piece in joined]],
                around[:, :, :2],
                held,
                _holes(around, held),
            )


def _holes(edges: np.ndarray, held: np.ndarray) -> np.ndarray:
    """How wide the hole is that each of a region's edges is around: infinite outside it, and where any is held."""
    import numpy as np

    at: dict[int, list[int]] = defaultdict(list)
    for index, ends in enumerate(corner_numbers(edges).tolist()):
        for corner in ends:
            at[corner].append(index)
    loops = np.array(groups(len(edges), (pair for meeting in at.values() for pair in pairwise(meeting))))
    holes = np.full(len(edges), np.inf)
    outside = loops[edges[:, :, 0].min(axis=1).argmin()]  # the loop that reaches furthest to one side
    for loop in set(loops.tolist()) - {outside}:
        around = loops == loop
        if not held[around].any():
            holes[around] = np.ptp(edges[around][:, :, :2] @ _directions().T, axis=(0, 1)).max()
    return holes


def _joins(surface: Surface, pieces: Sequence[_Piece]) -> tuple[list[tuple[int, int]], list[_Edge]]:
    """Which pieces are next to each other, by index, and the edges where no other piece is."""
    import numpy as np

    numbers = corner_numbers(surface.corners)
    hanging = np.unique([piece.triangle for piece in pieces])
    beside = np.isin(numbers, numbers[hanging]).sum(axis=1) >= 2
    triangles: dict[frozenset[int], list[int]] = defaultdict(list)  # at each side, by the corners at its ends
    for triangle in np.flatnonzero(beside).tolist():
        for side in _sides(numbers[triangle].tolist()):
            triangles[side].append(triangle)

    links, outline = [], []
    sharing: dict[frozenset[int], list[tuple[int, np.ndarray, np.ndarray]]] = defaultdict(list)
    for index, piece in enumerate(pieces):
        sides = _sides(numbers[piece.triangle].tolist())
        for place, side in enumerate(piece.sides):
            start, end = piece.corners[[place, (place + 1) % 3]]
            if side >= 0:
                sharing[sides[side]].append((index, start, end))
            elif side == _CUT:
                outline.append(_Edge(index, start, end, _goes_down(piece.beyond, start, end)))
            elif piece.beyond is not None:  # the second of two, which come one after the other
                links.append((index - 1, index))
    for side, edges in sharing.items():
        links += [(edges[0][0], index) for index, *_ in edges[1:]]
        inside = {pieces[index].triangle for index, *_ in edges}
        if len(inside) == 1:
            others = [surface.corners[triangle] for triangle in triangles[side] if triangle not in inside]
            outline += [_Edge(index, start, end, _is_held(others, start, end)) for index, start, end in edges]
    return links, outline


def _is_held(others: Sequence[np.ndarray], start: np.ndarray, end: np.ndarray) -> bool:
    """Whether any of the triangles on the other side of an edge goes on down from it, or is on the bed."""
    # An edge with nothing on its other side is a flaw in the mesh, and no reason to warn.
    return not others or any(
        corners[:, 2].max() <= BED_TOLERANCE or _goes_down(corners.mean(axis=0), start, end) for corners in others
    )


def _pieces(surface: Surface, steepest: float) -> Iterator[_Piece]:
    """What of each triangle hangs: where the Z of the normal is below `steepest`, and not on the bed."""
    import numpy as np

    hangs = surface.tilts < steepest
    above = surface.corners[:, :, 2].max(axis=1) > BED_TOLERANCE
    for triangle in np.flatnonzero(hangs.any(axis=1) & above).tolist():
        corners, inside = surface.corners[triangle], hangs[triangle]
        if inside.all():
            yield _Piece(corners, triangle, (0, 1, 2))
            continue
        # One corner is on the other side of the line from the two after it, b and c.
        lone = int(np.flatnonzero(inside == (inside.sum() == 1))[0])
        a, b, c = np.roll(corners, -lone, axis=0)
        here, *there = np.roll(surface.tilts[triangle], -lone)
        to_b, to_c = ((here - steepest) / (here - tilt) for tilt in there)
        on_b, on_c = a + to_b * (b - a), a + to_c * (c - a)
        first, second, third = lone, (lone + 1) % 3, (lone + 2) % 3
        if inside[lone]:
            yield _Piece(np.array([a, on_b, on_c]), triangle, (first, _CUT, third), beyond=b)
        else:
            yield _Piece(np.array([on_b, b, c]), triangle, (first, second, _INSIDE))
            yield _Piece(np.array([on_b, c, on_c]), triangle, (_INSIDE, third, _CUT), beyond=a)


def _sides(ends: list[int]) -> list[frozenset[int]]:
    """A triangle's sides in order, each as the two corners it is between."""
    return [frozenset((ends[side], ends[(side + 1) % 3])) for side in range(3)]


def _goes_down(point: np.ndarray, start: np.ndarray, end: np.ndarray) -> bool:
    """Whether the way to `point` is down from the line through `start` and `end`, by the shortest way."""
    along = end - start
    away = point - start
    away = away - (away @ along) / max(along @ along, 1e-18) * along
    return bool(away[2] < -_DOWNWARDS * math.hypot(*away))


def _judge(region: _Region, scene: Surface, max_span: float) -> Overhang | Bridge | None:
    """What is wrong with a region, or None when it prints. `scene` is all that is printed with it."""
    import numpy as np

    a, b, c = np.moveaxis(region.corners, 1, 0)
    areas = np.abs(_cross(b - a, c - a)) / 2  # from above, where a sliver of a mesh can have none
    if areas.sum() < _MIN_AREA:
        return None
    points, of, area = _points(region, areas)
    enough = _MIN_AREA / area  # points for the smallest area that counts
    reach = _reach(region, points)
    span = np.zeros(len(points))
    loose = reach > _LEDGE
    if loose.sum() < enough:
        return None
    # A bridge goes on beside a screw hole, and the line around the hole bridges from one side of it to the other. That
    # line is as long as the hole is wide, so past the longest bridge the edges of the hole hang.
    span[loose] = _spans(region, points[loose], ~region.held & (region.holes > max_span))
    far = loose & (span > max_span + _SPAN_TOLERANCE)
    if far.sum() < enough:
        return None
    # Last, as it looks at the whole scene and few regions come this far. Those beside an edge that holds the region
    # add nothing to it.
    spacing = math.sqrt(area)
    resting = points[_rests(points, scene) & (reach > spacing)]
    reach = _reach_or_rest(region, points, resting, spacing)
    far &= reach > _LEDGE
    if far.sum() < enough:
        return None
    bounds = bounds_of(region.corners.reshape(-1, 3))
    angles = np.degrees(np.arcsin(np.minimum(-region.normals[of, 2], 1)))
    bridged = far & np.isfinite(span) & (angles >= 90 - _FLAT)
    # Past a gap the line is at an angle, and longer than what holds the bridge is apart.
    apart = _spans(region, points[bridged], np.zeros_like(region.held))
    # A shelf in a corner has lines from wall to wall near the corner, but most of it hangs. The ends of a bridge that is
    # at an angle to every direction have none, but most of it does.
    hangs = (far & ~np.isfinite(span)).sum()
    if (apart > max_span + _SPAN_TOLERANCE).sum() >= max(enough, hangs):
        return Bridge(float(apart.max()), bounds)
    angle = float(angles[far].max())
    if not np.isfinite(reach[far]).all():
        return Overhang(None, angle, bounds)
    # The points are inside the region, which ends a little further out.
    ends = region.edges.reshape(-1, 2)
    beside = np.linalg.norm(ends[:, None] - points[far][None, :, :2], axis=2).min(axis=1) <= 2 * spacing
    furthest = _reach_or_rest(region, ends[beside], resting, spacing).max(initial=reach[far].max())
    return Overhang(float(furthest), angle, bounds)


def _reach_or_rest(region: _Region, points: np.ndarray, resting: np.ndarray, spacing: float) -> np.ndarray:
    """How far each point is from what holds it: an edge, or one of the points in `resting`, `spacing` apart."""
    import numpy as np

    reach = _reach(region, points)
    if len(resting):
        # Where the resting ends is not known closer than the points are apart. Counted nearer, so as not to warn.
        gaps = np.linalg.norm(points[:, None, :2] - resting[None, :, :2], axis=2).min(axis=1) - spacing
        reach = np.minimum(reach, np.maximum(gaps, 0))
    return reach


def _points(region: _Region, areas: np.ndarray) -> tuple[np.ndarray, np.ndarray, float]:
    """Points spread evenly over a region, the triangle each is in, and how much area each stands for.

    `areas` are those of the region's triangles, from above.
    """
    import numpy as np

    a, b, c = np.moveaxis(region.corners, 1, 0)
    total = np.cumsum(areas)
    count = min(_POINTS, math.ceil(total[-1] / _POINT_AREA))
    steps = np.arange(count) + 0.5
    of = np.searchsorted(total, steps / count * total[-1])
    # Multiples of these two numbers, without their whole part, fill a square evenly. Folded, they fill a triangle.
    u, v = (steps * 0.7548776662) % 1, (steps * 0.5698402910) % 1
    u, v = np.where(u + v > 1, (1 - u, 1 - v), (u, v))
    return a[of] + u[:, None] * (b - a)[of] + v[:, None] * (c - a)[of], of, float(total[-1]) / count


def _rests(points: np.ndarray, scene: Surface) -> np.ndarray:
    """Whether the bed, or a face of anything in `scene` that looks up, is just below each point."""
    import numpy as np

    low, high = points.min(axis=0) - (0, 0, _RESTING), points.max(axis=0)
    near = scene.normals[:, 2] > 0.1
    near &= np.all((scene.corners.min(axis=1) <= high) & (scene.corners.max(axis=1) >= low), axis=1)
    a, b, c = np.moveaxis(scene.corners[near], 1, 0)
    normals = scene.normals[near]
    rests = points[:, 2] <= _RESTING
    for index, point in enumerate(points):
        above = np.all([_cross(end - start, point - start) >= 0 for start, end in ((a, b), (b, c), (c, a))], axis=0)
        gaps = np.einsum("ij,ij->i", point - a[above], normals[above]) / normals[above, 2]
        rests[index] |= bool(np.any((gaps >= -BED_TOLERANCE) & (gaps <= _RESTING)))
    return rests


def _reach(region: _Region, points: np.ndarray) -> np.ndarray:
    """How far each point is from an edge that holds the region, seen from above. Infinite when none does."""
    import numpy as np

    reach = np.full(len(points), np.inf)
    for start, end in region.edges[region.held]:
        along = end - start
        share = np.clip((points[:, :2] - start) @ along / max(along @ along, 1e-12), 0, 1)
        reach = np.minimum(reach, np.linalg.norm(points[:, :2] - start - share[:, None] * along, axis=1))
    return reach


def _directions() -> np.ndarray:
    """Unit vectors (N, 2) that are spread evenly over half a turn."""
    import numpy as np

    angles = np.arange(_DIRECTIONS) * math.pi / _DIRECTIONS
    return np.column_stack([np.cos(angles), np.sin(angles)])


def _spans(region: _Region, points: np.ndarray, stops: np.ndarray) -> np.ndarray:
    """The shortest straight line through each point that is held at both its ends. Infinite when there is none.

    `stops` is whether a line that comes to each edge ends there, held or not. It goes on past any other to the first
    that holds it.
    """
    import numpy as np

    shortest = np.full(len(points), np.inf)
    for along in _directions():
        across = np.array([-along[1], along[0]])
        # How far each end of each edge is to the side of each point, and where the edge crosses the point's line.
        start, end = ((region.edges[:, end] @ across)[None] - (points[:, :2] @ across)[:, None] for end in (0, 1))
        crosses = (np.minimum(start, end) <= 0) & (np.maximum(start, end) >= 0) & (start != end)
        share = np.divide(start, start - end, out=np.zeros_like(start), where=crosses)
        ends = region.edges @ along
        at = ends[:, 0] + share * (ends[:, 1] - ends[:, 0]) - (points[:, :2] @ along)[:, None]
        length = np.zeros(len(points))
        for distance in (at, -at):
            ahead = crosses & (distance >= 0)
            held = np.where(ahead & region.held, distance, np.inf).min(axis=1)
            free = np.where(ahead & stops, distance, np.inf).min(axis=1)
            length += np.where(held <= free, held, np.inf)
        shortest = np.minimum(shortest, length)
    return shortest


def _cross(one: np.ndarray, other: np.ndarray) -> np.ndarray:
    """The Z of the cross product, which is twice the area between two directions seen from above."""
    return one[..., 0] * other[..., 1] - one[..., 1] * other[..., 0]
