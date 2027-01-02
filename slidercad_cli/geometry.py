"""Facts about what a model built: its size, where it sits, and the parts and solids it is made of."""

from __future__ import annotations

import math
from collections.abc import Iterable, Mapping, Sequence
from dataclasses import dataclass, field
from typing import TYPE_CHECKING, Any, NamedTuple

from slidercad.layouts import LayoutSpec

from slidercad_worker import tessellate

if TYPE_CHECKING:
    import numpy as np

Point = tuple[float, float, float]

# How far a part may be from Z = 0 and still count as on the print bed, in mm.
BED_TOLERANCE = 0.01


class Loose(NamedTuple):
    """How much of a part belongs to none of its solids."""

    shells: int = 0
    faces: int = 0  # in none of the loose shells either
    wires: int = 0  # around no face

    def __str__(self) -> str:
        counts = [f"{n} loose {kind if n > 1 else kind[:-1]}" for kind, n in self._asdict().items() if n]
        return " and ".join([", ".join(counts[:-1]), counts[-1]] if len(counts) > 1 else counts)


class GeometryError(ValueError):
    """What was built cannot be used. The message says why."""


@dataclass(frozen=True)
class Bounds:
    """A bounding box, in mm."""

    low: Point
    high: Point

    @property
    def size(self) -> Point:
        x, y, z = (max(0.0, high - low) for low, high in zip(self.low, self.high, strict=True))
        return x, y, z

    @property
    def is_on_bed(self) -> bool:
        return abs(self.low[2]) <= BED_TOLERANCE

    @classmethod
    def around(cls, boxes: Iterable[Bounds]) -> Bounds:
        boxes = list(boxes)
        lows, highs = zip(*(box.low for box in boxes), strict=True), zip(*(box.high for box in boxes), strict=True)
        (x0, y0, z0), (x1, y1, z1) = map(min, lows), map(max, highs)
        return cls((x0, y0, z0), (x1, y1, z1))

    def to_json(self) -> dict[str, Any]:
        return {
            name: [round(v, 3) for v in point]
            for name, point in (("size", self.size), ("min", self.low), ("max", self.high))
        }


@dataclass(frozen=True)
class Part:
    """One part as the app lists it: a shape the model returned, or a child of the compound it returned."""

    name: str
    bounds: Bounds
    volume: float | None  # mm³, None when the shape does not say
    solids: int
    pieces: tuple[Bounds, ...] = ()  # each solid's, largest first, when there is more than one
    loose: Loose = field(default_factory=Loose)
    bed_contact_area: float | None = None  # mm² lying flat on Z = 0, None when the shape does not say

    def to_json(self) -> dict[str, Any]:
        out = {"name": self.name, **self.bounds.to_json(), "volume": _rounded(self.volume), "solids": self.solids}
        return {**out, "pieces": [piece.to_json() for piece in self.pieces]} if self.pieces else out


@dataclass(frozen=True)
class Geometry:
    parts: tuple[Part, ...]

    @property
    def bounds(self) -> Bounds:
        return Bounds.around(part.bounds for part in self.parts)

    @property
    def volume(self) -> float | None:
        volumes = [part.volume for part in self.parts if part.volume is not None]
        return sum(volumes) if volumes else None

    @property
    def solids(self) -> int:
        return sum(part.solids for part in self.parts)

    @property
    def is_on_bed(self) -> bool:
        return self.bounds.is_on_bed

    @property
    def split_parts(self) -> list[Part]:
        """The parts that are more than one solid, which usually means pieces that do not touch."""
        return [part for part in self.parts if part.solids > 1]

    def to_json(self) -> dict[str, Any]:
        """In mm and mm³."""
        return {
            **self.bounds.to_json(),
            "volume": _rounded(self.volume),
            "solids": self.solids,
            "on_bed": self.is_on_bed,
            "parts": [part.to_json() for part in self.parts],
        }


def describe(result: Any, root_name: str, *, require_solids: bool = True) -> Geometry:
    """The facts about what a model returned. Raises GeometryError when it is not valid, printable geometry.

    Reference geometry may be only faces or lines, so it is read without `require_solids`.
    """
    if result is None:
        raise GeometryError("entrypoint returned None")
    named = tessellate.collect_named_parts(result, root_name)
    parts = tuple(_part(name, shape, is_printed=require_solids) for name, shape, *_ in named)
    if not parts:
        raise GeometryError("entrypoint produced no geometry")
    geometry = Geometry(parts)
    if max(geometry.bounds.size) <= 0.0:
        raise GeometryError("geometry has a zero bounding box")
    if require_solids:
        if geometry.solids < 1:
            raise GeometryError("geometry contains 0 solids")
        if geometry.volume is not None and geometry.volume <= 0.0:
            raise GeometryError(f"geometry has non-positive volume ({geometry.volume})")
    return geometry


def _part(name: str, shape: Any, *, is_printed: bool) -> Part:
    valid = getattr(shape, "is_valid", True)
    if not (valid() if callable(valid) else valid):
        raise GeometryError(f"geometry for {name!r} is not valid")
    bounds = shape_bounds(shape)
    if bounds is None:
        raise GeometryError(f"geometry for {name!r} has no bounding box")
    find_solids = getattr(shape, "solids", None)
    solids = list(find_solids()) if callable(find_solids) else []
    pieces = [piece for piece in map(shape_bounds, solids) if piece is not None] if len(solids) > 1 else []
    volume = getattr(shape, "volume", None)
    return Part(
        name=name,
        bounds=bounds,
        volume=float(volume) if isinstance(volume, (int, float)) else None,
        solids=len(solids),
        pieces=tuple(sorted(pieces, key=lambda piece: sum(piece.size), reverse=True)),
        loose=_loose(shape, solids) if is_printed else Loose(),
        bed_contact_area=_bed_contact_area(solids) if is_printed else None,
    )


def _pieces_of(shapes: Iterable[Any], kind: str) -> set[Any] | None:
    """Every one of `kind` ("faces", say) in `shapes`, or None when one of them cannot list its own."""
    found: set[Any] = set()
    for shape in shapes:
        find = getattr(shape, kind, None)
        if not callable(find):
            return None
        found.update(find())
    return found


def _loose(shape: Any, solids: Sequence[Any]) -> Loose:
    """What is in `shape` besides its solids, as when a sketch is returned along with the part made from it."""

    def outside(kind: str, *owners: Iterable[Any] | None) -> set[Any]:
        """Those of `kind` that none of `owners` has: nothing when a shape cannot say."""
        everything = _pieces_of([shape], kind)
        owned = [None if each is None else _pieces_of(each, kind) for each in owners]
        if everything is None or any(each is None for each in owned):
            return set()
        return everything.difference(*(each for each in owned if each is not None))

    shells = outside("shells", solids)
    faces = outside("faces", solids, shells)
    wires = outside("wires", _pieces_of([shape], "faces"))
    return Loose(len(shells), len(faces), len(wires))


def _bed_contact_area(solids: Sequence[Any]) -> float | None:
    """The area of the faces that lie flat on the print bed, or None when the solids cannot list their faces."""
    faces = _pieces_of(solids, "faces") if solids else None
    if faces is None:
        return None
    return sum((float(face.area) for face in faces if _lies_on_bed(face)), 0.0)


def _lies_on_bed(face: Any) -> bool:
    # A face's corners are quick to read, and rule out nearly all of them before the slow bounding box.
    find_vertices = getattr(face, "vertices", None)
    if callable(find_vertices) and any(abs(vertex.Z) > BED_TOLERANCE for vertex in find_vertices()):
        return False
    bounds = shape_bounds(face)
    return bounds is not None and bounds.low[2] >= -BED_TOLERANCE and bounds.high[2] <= BED_TOLERANCE


@dataclass(frozen=True)
class Fingerprint:
    """What tells one part from another that only looks like it: name, colour and what is measured of it."""

    name: str
    colour: tuple[str, float]
    faces: int
    measures: tuple[float, ...]  # volume, area, centre of mass and every corner


# How much a measure may differ between two builds of the same shape, relative to its size.
_SAME = 1e-6


def fingerprint(result: Any, root_name: str) -> tuple[Fingerprint, ...]:
    """Each part of what a model returned, to tell whether two builds gave the same thing."""
    parts = []
    for name, shape, colour, alpha, _ in tessellate.collect_named_parts(result, root_name):
        bounds = shape_bounds(shape)
        box = (*bounds.low, *bounds.high) if bounds else ()
        sizes = tuple(float(v) for v in (getattr(shape, "volume", None), getattr(shape, "area", None)) if v is not None)
        find_faces = getattr(shape, "faces", None)
        faces = len(find_faces()) if callable(find_faces) else 0
        measures = (*box, *sizes, *_centre(shape), *_corners(shape))
        parts.append(Fingerprint(name, (colour, alpha), faces, measures))
    return tuple(parts)


def same_shape(one: tuple[Fingerprint, ...], other: tuple[Fingerprint, ...]) -> bool:
    return len(one) == len(other) and all(
        (a.name, a.colour, a.faces, len(a.measures)) == (b.name, b.colour, b.faces, len(b.measures))
        and all(math.isclose(x, y, rel_tol=_SAME, abs_tol=_SAME) for x, y in zip(a.measures, b.measures, strict=True))
        for a, b in zip(one, other, strict=True)
    )


def _centre(shape: Any) -> tuple[float, ...]:
    """The centre of mass, or nothing for a shape that cannot give one, such as a bare line."""
    find_centre = getattr(shape, "center", None)
    if not callable(find_centre):
        return ()
    try:
        centre = find_centre()
        return (centre.X, centre.Y, centre.Z)
    except Exception:
        return ()


def _corners(shape: Any) -> Iterable[float]:
    """Every vertex, in order of place. Mirroring a part, or moving two legs apart, can leave all else as it was."""
    find_vertices = getattr(shape, "vertices", None)
    points = [(v.X, v.Y, v.Z) for v in find_vertices()] if callable(find_vertices) else []
    for point in sorted(points, key=lambda p: tuple(round(v, 4) for v in p)):
        yield from point


def shape_bounds(shape: Any) -> Bounds | None:
    """The bounding box of a build123d shape, or of a bare OCP one that it wraps."""
    find_box = getattr(shape, "bounding_box", None)
    if callable(find_box):
        box = find_box()
        return Bounds((box.min.X, box.min.Y, box.min.Z), (box.max.X, box.max.Y, box.max.Z))
    wrapped = getattr(shape, "wrapped", None)
    if wrapped is None:
        return None
    try:
        x0, y0, z0, x1, y1, z1 = tessellate.compute_bbox_bounds(wrapped)
    except Exception:
        return None
    return Bounds((x0, y0, z0), (x1, y1, z1))


def mesh(shape: Any, tolerance: float) -> tuple[np.ndarray, np.ndarray, tuple[int, ...]]:
    """The vertices and triangles of a shape, solid by solid and then its loose faces, as `MeshPart` wants them."""
    import numpy as np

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


def size_text(bounds: Bounds) -> str:
    return " x ".join(f"{length:.1f}" for length in bounds.size) + " mm"


def range_text(bounds: Bounds) -> str:
    """Where it is along each axis, as `X 0.00 to 40.00, Y ...`."""
    spans = zip("XYZ", bounds.low, bounds.high, strict=True)
    # Adding 0.0 turns -0.0 into 0.0.
    return ", ".join(f"{axis} {round(low, 2) + 0.0:.2f} to {round(high, 2) + 0.0:.2f}" for axis, low, high in spans)


def summary(geometry: Geometry) -> str:
    """One line: `40.0 x 62.5 x 14.0 mm, 15.2 cm³, 2 parts`."""
    facts = [size_text(geometry.bounds)]
    if geometry.volume is not None:
        facts.append(f"{geometry.volume / 1000:.1f} cm³")
    count, noun = (len(geometry.parts), "part") if len(geometry.parts) > 1 else (geometry.solids, "solid")
    facts.append(f"{count} {noun}{'' if count == 1 else 's'}")
    return ", ".join(facts)


def part_lines(geometry: Geometry) -> list[str]:
    """Each part's size and place, when there are several."""
    if len(geometry.parts) < 2:
        return []
    return [f"{part.name}: {size_text(part.bounds)} at {range_text(part.bounds)}" for part in geometry.parts]


def belongs_on_bed(
    meta: Mapping[str, Any], layouts: Sequence[LayoutSpec] = (), layout: LayoutSpec | None = None
) -> bool:
    """Whether what it builds, as `layout` has it or assembled for None, should lie on the print bed.

    A component may be drawn where a model needs it. A model with `layouts` shows its parts where they go when
    assembled, and only a layout that is arranged is known to be for the bed.
    """
    if meta.get("parametric") is False or (meta.get("role") or "model") != "model":
        return False
    return layout.arrange if layout else not layouts


def problems(geometry: Geometry, *, printable: bool) -> list[tuple[str, str]]:
    """What looks wrong, as (code, message). `printable` is for what `belongs_on_bed`."""
    found = []
    for part in geometry.split_parts:
        pieces = "; ".join(f"{size_text(piece)} at {range_text(piece)}" for piece in part.pieces[:4])
        more = f"; and {part.solids - 4} more" if part.solids > 4 else ""
        about = f": {pieces}{more}" if pieces else ""
        found.append(("multiple-solids", f"{part.name!r} is {part.solids} separate solids that do not join{about}"))
    for part in geometry.parts:
        if any(part.loose):
            found.append(
                ("loose-geometry", f"{part.name!r} has {part.loose} outside its solids, and only solids print")
            )
    if printable and not geometry.is_on_bed:
        low = geometry.bounds.low[2]
        where = f"{low:.2f} mm above" if low > 0 else f"{-low:.2f} mm below"
        found.append(("off-the-bed", f"the lowest point is {where} the bed (Z = 0)"))
    elif printable:
        for part in geometry.parts:
            is_flat = part.bed_contact_area is None or part.bed_contact_area > 0.0
            if abs(part.bounds.low[2]) <= BED_TOLERANCE and not is_flat:
                message = f"{part.name!r} touches the bed (Z = 0) with no flat area, only at a point or along an edge"
                found.append(("no-bed-contact", message))
    return found


def _rounded(volume: float | None) -> float | None:
    return None if volume is None else round(volume, 3)
