"""A part's surface as triangles, each with the way it faces, for judging how the part prints."""

from __future__ import annotations

from collections.abc import Iterable, Sequence
from dataclasses import dataclass
from typing import TYPE_CHECKING, Any

from . import geometry

if TYPE_CHECKING:
    import numpy as np

# How far the mesh may be from a curved surface, in mm, and how far it may turn from one triangle to the next, in
# radians. Far finer than any limit that is judged from it.
DEFLECTION = 0.02
TURN = 0.2

# Corners closer than this along each axis, in mm, are the same one.
_SAME = 1e-5
# A triangle with less area than this, in mm², faces no way that can be told.
_MIN_AREA = 1e-9


@dataclass(frozen=True)
class Surface:
    """The triangles of a part's solids."""

    corners: np.ndarray  # (N, 3, 3): three points each, in mm
    normals: np.ndarray  # (N, 3): unit vectors out of the part
    solids: np.ndarray  # (N,): which solid each belongs to
    # (N, 3): the Z of the unit vector out of the curved face at each corner, which the triangles only come near.
    tilts: np.ndarray


def surface_of(shape: Any) -> Surface:
    """Mesh the solids of a build123d shape, leaving the shape itself without the mesh."""
    import numpy as np
    from build123d import Compound
    from OCP.BRepBuilderAPI import BRepBuilderAPI_Copy
    from OCP.BRepMesh import BRepMesh_IncrementalMesh

    # OCCT keeps a mesh in the shape, and then measures its size from that.
    copy = Compound(BRepBuilderAPI_Copy(shape.wrapped, False, False).Shape())
    BRepMesh_IncrementalMesh(copy.wrapped, DEFLECTION, False, TURN, True)
    vertices, triangles, counts = geometry.mesh(copy, DEFLECTION)
    triangles = triangles[: sum(counts)]
    corners = vertices[triangles]
    across = np.cross(corners[:, 1] - corners[:, 0], corners[:, 2] - corners[:, 0])
    doubled = np.linalg.norm(across, axis=1)
    kept = doubled > 2 * _MIN_AREA
    triangles, corners, normals = triangles[kept], corners[kept], across[kept] / doubled[kept, None]
    solids = np.repeat(np.arange(len(counts)), counts)[kept]
    return Surface(corners, normals, solids, _tilts(len(vertices), triangles, corners, normals))


def _tilts(count: int, triangles: np.ndarray, corners: np.ndarray, normals: np.ndarray) -> np.ndarray:
    """The Z of the normal at each corner: the mean of its triangles', which are all of one face, by their angles."""
    import numpy as np

    smooth = np.zeros((count, 3))
    for corner in range(3):
        one, other = (corners[:, (corner + step) % 3] - corners[:, corner] for step in (1, 2))
        angles = np.arctan2(np.linalg.norm(np.cross(one, other), axis=1), np.einsum("ij,ij->i", one, other))
        np.add.at(smooth, triangles[:, corner], normals * angles[:, None])
    lengths = np.linalg.norm(smooth, axis=1)
    return (smooth[:, 2] / np.where(lengths > 0, lengths, 1))[triangles]


def joined(surfaces: Sequence[Surface]) -> Surface:
    """All of them as one, in which the solids of each are still told apart."""
    import numpy as np

    firsts = np.cumsum([0, *(int(surface.solids.max(initial=-1)) + 1 for surface in surfaces)])
    return Surface(
        np.concatenate([surface.corners for surface in surfaces]),
        np.concatenate([surface.normals for surface in surfaces]),
        np.concatenate([surface.solids + first for surface, first in zip(surfaces, firsts, strict=False)]),
        np.concatenate([surface.tilts for surface in surfaces]),
    )


def bounds_of(points: np.ndarray) -> geometry.Bounds:
    """The box around an array of points."""
    (x0, y0, z0), (x1, y1, z1) = points.min(axis=0).tolist(), points.max(axis=0).tolist()
    return geometry.Bounds((x0, y0, z0), (x1, y1, z1))


def corner_numbers(corners: np.ndarray) -> np.ndarray:
    """A number for each corner, the same for those in one place, so that triangles which meet can be told."""
    import numpy as np

    places = np.empty((corners.size // 3, 3), dtype=np.int64)
    for axis in range(3):
        values = corners[..., axis].ravel()
        order = np.argsort(values)
        # Counted up where the next value is further off. Rounding would part two that are on either side of a step.
        places[order, axis] = np.concatenate([[0], np.cumsum(np.diff(values[order]) > _SAME)])
    _, numbers = np.unique(places @ (1, 1 << 21, 1 << 42), return_inverse=True)
    return numbers.reshape(corners.shape[:-1])


def groups(count: int, links: Iterable[tuple[int, int]]) -> list[int]:
    """A number for each of `count` things, the same for those that `links` join, directly or through others."""
    parent = list(range(count))

    def first(index: int) -> int:
        while parent[index] != index:
            parent[index] = index = parent[parent[index]]
        return index

    for one, other in links:
        parent[first(one)] = first(other)
    return [first(index) for index in range(count)]
