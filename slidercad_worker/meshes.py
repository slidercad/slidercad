"""Meshes kept by the geometry they were made from, so that a part which did not change is not meshed again.

The key is a hash of the shape itself, without where it was moved to. It is therefore the same however the
shape came about: reused, built again to the same result, or moved. The page keeps the meshes on screen
under the same keys, which saves sending them again too.
"""

from __future__ import annotations

import hashlib
import io
from collections import OrderedDict
from dataclasses import dataclass, field
from typing import Any

MAX_MESH_ENTRIES = 512
MAX_MESH_BYTES = 64 * 1024 * 1024

# xmin, ymin, zmin, xmax, ymax, zmax
Bounds = tuple[float, float, float, float, float, float]

# The volume, the three principal moments of inertia, which are the same however the shape is turned, and the centre.
Mass = tuple[float, float, float, float, float, float, float]

# How many turned positions a mesh keeps the bounds of.
_MAX_TURNS = 16


@dataclass
class Mesh:
    """A part's mesh as the viewer takes it, in the part's own coordinates."""

    key: str
    buffers: dict[str, Any]
    bounds: Bounds
    # How much the shape is, how that is spread out, and its centre: see tessellate.
    mass: Mass
    # The bounds of the shape after being turned, by the rotation.
    turned_bounds: dict[tuple[float, ...], Bounds] = field(default_factory=dict)

    @property
    def size(self) -> int:
        return buffers_size(self.buffers)

    def keep_turned_bounds(self, turn: tuple[float, ...], bounds: Bounds) -> None:
        if len(self.turned_bounds) >= _MAX_TURNS:
            self.turned_bounds.clear()
        self.turned_bounds[turn] = bounds


def buffers_size(buffers: Any) -> int:
    """Roughly how many bytes a mesh's encoded buffers take."""
    if not isinstance(buffers, dict):
        return 0
    encoded = (buffer.get("buffer") for buffer in buffers.values() if isinstance(buffer, dict))
    return sum(len(text) for text in encoded if isinstance(text, str))


class MeshCache:
    """Recent meshes by key, least recently used out first, within a number of bytes."""

    def __init__(self) -> None:
        self.bytes = 0
        # Since the last reset_counts(): parts whose mesh was here, and parts that were meshed.
        self.reused = 0
        self.built = 0
        self._entries: OrderedDict[str, tuple[int, Mesh]] = OrderedDict()
        # Maps the hash of an original shape returned on a component cache miss to the hash of
        # its deep copy stored in ComponentCache, so the copy hits the same mesh without retaining
        # any shape reference.
        self._aliases: OrderedDict[str, str] = OrderedDict()
        # The keys of shapes seen in this build. Meshing a shape changes how it is written out, so its key
        # has to be worked out before, and found again when the same shape is drawn a second time.
        self._shape_keys: dict[int, tuple[Any, str]] = {}

    def __len__(self) -> int:
        return len(self._entries)

    def reset_counts(self) -> None:
        self.reused = self.built = 0

    def forget_shapes(self) -> None:
        """Let go of the shapes of a build that has been replaced."""
        self._shape_keys.clear()

    def known_key(self, shape: Any) -> str | None:
        """The key of `shape` if this build already worked it out, else None."""
        known = self._shape_keys.get(hash(shape))
        if known is not None and known[0].IsEqual(shape):
            return known[1]
        return None

    def alias_key(self, original_key: str, copy_key: str) -> None:
        """Record that `original_key` is the pre-copy serialization of the exact geometry `copy_key`."""
        if original_key == copy_key:
            return
        self._aliases[original_key] = copy_key
        self._aliases.move_to_end(original_key)
        while len(self._aliases) > MAX_MESH_ENTRIES:
            self._aliases.popitem(last=False)

    def key_of(self, shape: Any, *, remember: bool = True) -> str:
        """The key of a kernel shape that is where it was made."""
        known = self.known_key(shape)
        if known is not None:
            return known
        raw_key = shape_key(shape)
        key = self._aliases.get(raw_key, raw_key)
        if remember:
            self._shape_keys[hash(shape)] = (shape, key)
        return key

    def get(self, key: str) -> Mesh | None:
        entry = self._entries.get(key)
        if entry is None:
            self.built += 1
            return None
        self._entries.move_to_end(key)
        self.reused += 1
        return entry[1]

    def put(self, mesh: Mesh) -> None:
        size = mesh.size
        if size > MAX_MESH_BYTES:
            return
        if mesh.key in self._entries:
            self.bytes -= self._entries.pop(mesh.key)[0]
        self._entries[mesh.key] = (size, mesh)
        self.bytes += size
        while len(self._entries) > MAX_MESH_ENTRIES or self.bytes > MAX_MESH_BYTES:
            _, (evicted, _) = self._entries.popitem(last=False)
            self.bytes -= evicted

    def clear(self) -> None:
        self._entries.clear()
        self._aliases.clear()
        self._shape_keys.clear()
        self.bytes = 0


def shape_key(shape: Any) -> str:
    """Content hash of a kernel shape's binary BRep without triangulation."""
    return hashlib.sha256(written_out(shape)).hexdigest()[:32]


def unplaced(wrapped: Any) -> Any:
    """A rigid-placed kernel shape stripped of its top-level Location, matching tessellate._placement."""
    from OCP.TopLoc import TopLoc_Location

    location = wrapped.Location()
    if location.IsIdentity():
        return wrapped
    matrix = location.Transformation()
    if matrix.IsNegative() or abs(matrix.ScaleFactor() - 1.0) > 1e-12:
        return wrapped
    return wrapped.Located(TopLoc_Location())


def written_out(shape: Any) -> bytes:
    """A kernel shape in OCCT's own binary format, without any mesh it has."""
    from OCP.BinTools import BinTools, BinTools_FormatVersion

    stream = io.BytesIO()
    BinTools.Write_s(shape, stream, False, False, BinTools_FormatVersion.BinTools_FormatVersion_CURRENT)
    return stream.getvalue()
