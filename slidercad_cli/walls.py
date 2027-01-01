"""Walls too thin to print: material between two upright surfaces that face away from each other."""

from __future__ import annotations

import math
from collections import defaultdict
from collections.abc import Iterator, Sequence
from itertools import islice
from typing import TYPE_CHECKING, NamedTuple

from .geometry import Bounds
from .surface import DEFLECTION, Surface, bounds_of, groups

if TYPE_CHECKING:
    import numpy as np

# How far a wall's sides may lean from upright, in degrees. What leans more is a roof, or the side of a groove.
_LEAN = 15.0
# How far the two sides may be from parallel, in degrees. Those of a wedge or a chamfered edge are further.
_TAPER = 10.0
# Sides closer than this, in mm, are one surface that is there twice.
_NO_WALL = 1e-3
# Patches this close, in mm, are of the same wall.
_JOINED = 0.05
# A wall is at least this high and this long, in mm. What is smaller is a letter, a crush rib or the edge of a detail.
_MIN_HEIGHT = 2.0
_MIN_LENGTH = 1.2
# Another solid this close to a side, in mm, is printed onto it, and makes the wall thicker.
_AGAINST = 0.05
# How many pairs of triangles are looked at together, which bounds the memory it takes.
_BATCH = 1 << 20
# How many pairs are looked at in all, and how many of those are measured: a few seconds' worth. Only the mesh of a
# freeform surface, such as a wavy vase's, goes past either.
_MOST_PAIRS = 40_000_000
_MOST_MEASURED = 20_000


class TooDetailed(Exception):
    """Measuring the walls of a part would take too long."""


class ThinWall(NamedTuple):
    thickness: float  # at its thinnest, in mm
    bounds: Bounds


class _Patch(NamedTuple):
    """Where two triangles are on either side of thin material."""

    thickness: float
    area: float
    near: np.ndarray  # (N, 3): its corners on one side
    far: np.ndarray  # (N, 3): and on the other
    facing: np.ndarray  # the unit vector out of the near side


def thin_walls(surface: Surface, scene: Surface, limit: float) -> list[ThinWall]:
    """Every wall of a part that is thinner than `limit` mm, measured horizontally.

    `scene` is every part that is printed along with it, itself included. Raises TooDetailed.
    """
    import numpy as np

    limit -= DEFLECTION  # a wall of just the limit may come out this much thinner on the mesh
    pairs = list(islice(_opposite(surface, limit), _MOST_MEASURED + 1))
    if len(pairs) > _MOST_MEASURED:
        raise TooDetailed
    patches = [
        patch
        for one, other in pairs
        if (patch := _patch(surface.corners[one], surface.normals[one], surface.corners[other], limit))
    ]
    if not patches:
        return []
    points = [np.concatenate([patch.near, patch.far]) for patch in patches]
    boxes = np.array([[of_patch.min(axis=0), of_patch.max(axis=0)] for of_patch in points])
    walls: dict[int, list[int]] = defaultdict(list)
    for index, group in enumerate(groups(len(patches), _touching(boxes))):
        walls[group].append(index)
    is_alone = scene.solids.max() == 0
    found = []
    for members in walls.values():
        wall = [patches[index] for index in members]
        bounds = bounds_of(np.concatenate([points[index] for index in members]))
        height = bounds.size[2]
        if height < _MIN_HEIGHT or sum(patch.area for patch in wall) / height < _MIN_LENGTH:
            continue
        backed = 0.0 if is_alone else sum(patch.area for patch in wall if _is_backed(patch, scene))
        if backed < sum(patch.area for patch in wall) / 2:
            found.append(ThinWall(min(patch.thickness for patch in wall), bounds))
    return found


def _is_backed(patch: _Patch, scene: Surface) -> bool:
    """Whether another solid lies against either side of a patch."""
    import numpy as np

    for side, outward in ((patch.near, patch.facing), (patch.far, -patch.facing)):
        middle = side.mean(axis=0)
        facing = scene.normals @ outward <= -math.cos(math.radians(_TAPER))
        corners, normals = scene.corners[facing], scene.normals[facing]
        gaps = np.einsum("ij,ij->i", middle - corners[:, 0], normals)
        # Two curved meshes that touch overlap a little. Further in than half the wall is the wall's own other side.
        against = (gaps <= _AGAINST) & (gaps >= -min(_AGAINST, patch.thickness / 2))
        corners, normals = corners[against], normals[against]
        turns = np.cross(np.roll(corners, -1, axis=1) - corners, middle - corners)
        if np.any(np.all(np.einsum("ijk,ik->ij", turns, normals) >= 0, axis=1)):
            return True
    return False


def _opposite(surface: Surface, limit: float) -> Iterator[tuple[int, int]]:
    """Pairs of upright triangles of one solid that face away from each other and may be within `limit`."""
    import numpy as np

    upright = np.flatnonzero(np.abs(surface.normals[:, 2]) <= math.sin(math.radians(_LEAN)))
    heading = np.arctan2(surface.normals[upright, 1], surface.normals[upright, 0])
    # Sorted by heading, those that face the other way from each are next to one another.
    order = np.argsort(heading)
    upright, heading = upright[order], heading[order]
    around = np.concatenate([heading, heading + 2 * math.pi])
    # Leaning sides have headings further apart than the sides themselves are.
    slack = math.radians(_TAPER) / math.cos(math.radians(_LEAN))
    opposite = heading + math.pi
    first = np.searchsorted(around, opposite - slack)
    counts = np.searchsorted(around, opposite + slack) - first
    if counts.sum() > _MOST_PAIRS:
        raise TooDetailed

    corners = surface.corners[upright]
    low, high = corners.min(axis=1) - (limit, limit, 0), corners.max(axis=1)
    normals, solids = surface.normals[upright], surface.solids[upright]
    cuts = np.searchsorted(np.cumsum(counts), np.arange(_BATCH, counts.sum(), _BATCH))
    for rows in np.split(np.arange(len(upright)), cuts):
        one = np.repeat(rows, counts[rows])
        place = np.arange(len(one)) - np.repeat(np.cumsum(counts[rows]) - counts[rows], counts[rows])
        other = (np.repeat(first[rows], counts[rows]) + place) % len(upright)
        near = (one < other) & (solids[one] == solids[other])
        one, other = one[near], other[near]
        near = np.all((low[one] <= high[other]) & (low[other] <= high[one]), axis=1)
        one, other = one[near], other[near]
        facing = np.einsum("ij,ij->i", normals[one], normals[other]) <= -math.cos(math.radians(_TAPER))
        yield from zip(upright[one[facing]].tolist(), upright[other[facing]].tolist(), strict=True)


def _touching(boxes: np.ndarray) -> Iterator[tuple[int, int]]:
    """Pairs of boxes that touch."""
    import numpy as np

    order = np.argsort(boxes[:, 0, 0])
    low, high = boxes[order, 0] - _JOINED, boxes[order, 1]
    # In order of where they start along X, only those up to the first that starts past a box's end can touch it.
    ends = np.searchsorted(low[:, 0], high[:, 0], side="right")
    for index, end in enumerate(ends.tolist()):
        after = slice(index + 1, end)
        near = np.all((low[after, 1:] <= high[index, 1:]) & (high[after, 1:] >= low[index, 1:]), axis=1)
        for other in np.flatnonzero(near).tolist():
            yield int(order[index]), int(order[index + 1 + other])


def _patch(one: np.ndarray, normal: np.ndarray, other: np.ndarray, limit: float) -> _Patch | None:
    """Where the triangle `other` is straight across from `one`, through less than `limit` of material."""
    import numpy as np

    inward = np.array([-normal[0], -normal[1], 0.0]) / math.hypot(normal[0], normal[1])
    # Each row of `sides` is 0 on a side of the prism that `one` sweeps inwards, and positive inside it.
    sides = np.cross(np.roll(one, -1, axis=0) - one, inward)
    sides *= np.sign(np.einsum("ij,ij->i", sides, np.roll(one, 1, axis=0) - one))[:, None]
    inside = np.einsum("kj,ikj->ik", sides, other[:, None] - one[None])
    depth = (other - one[0]) @ normal / (normal @ inward)
    # A corner is its place, its depth, and how far it is inside of each limit.
    ends = np.column_stack([depth - _NO_WALL, limit - depth])
    table = np.column_stack([other, depth, inside, ends])
    if np.any(np.all(table[:, 4:] <= 0, axis=0)):
        return None
    polygon: Sequence[list[float]] = table.tolist()
    for column in range(4, table.shape[1]):
        polygon = _cut(polygon, column)
        if len(polygon) < 3:
            return None
    kept = np.array(polygon)
    fan = np.cross(kept[1:-1, :3] - kept[0, :3], kept[2:, :3] - kept[0, :3])
    far = kept[:, :3]
    near = far - kept[:, 3:4] * inward
    return _Patch(float(kept[:, 3].min()), float(np.linalg.norm(fan, axis=1).sum()) / 2, near, far, normal)


def _cut(polygon: Sequence[list[float]], column: int) -> list[list[float]]:
    """The part of a convex polygon where the number in `column`, which changes evenly along it, is above 0."""
    kept = []
    for start, end in zip(polygon, [*polygon[1:], *polygon[:1]], strict=True):
        a, b = start[column], end[column]
        if a > 0:
            kept.append(start)
        if (a > 0) != (b > 0):
            share = a / (a - b)
            kept.append([s + (e - s) * share for s, e in zip(start, end, strict=True)])
    return kept
