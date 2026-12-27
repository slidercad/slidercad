"""Facts about what a model built: its size, where it sits, and the parts and solids it is made of."""

from __future__ import annotations

import math
from collections.abc import Iterable, Mapping
from dataclasses import dataclass
from typing import Any

from slidercad_worker import tessellate

Point = tuple[float, float, float]

# How far a part may be from Z = 0 and still count as on the print bed, in mm.
BED_TOLERANCE = 0.01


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
    parts = tuple(_part(name, shape) for name, shape, *_ in tessellate.collect_named_parts(result, root_name))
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


def _part(name: str, shape: Any) -> Part:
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
    )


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


def belongs_on_bed(meta: Mapping[str, Any]) -> bool:
    """Whether what it builds should lie on the print bed. A component may be drawn where a model needs it."""
    return meta.get("parametric") is not False and (meta.get("role") or "model") == "model"


def problems(geometry: Geometry, *, printable: bool) -> list[tuple[str, str]]:
    """What looks wrong, as (code, message). `printable` is for what `belongs_on_bed`."""
    found = []
    for part in geometry.split_parts:
        pieces = "; ".join(f"{size_text(piece)} at {range_text(piece)}" for piece in part.pieces[:4])
        more = f"; and {part.solids - 4} more" if part.solids > 4 else ""
        about = f": {pieces}{more}" if pieces else ""
        found.append(("multiple-solids", f"{part.name!r} is {part.solids} separate solids that do not join{about}"))
    if printable and not geometry.is_on_bed:
        low = geometry.bounds.low[2]
        where = f"{low:.2f} mm above" if low > 0 else f"{-low:.2f} mm below"
        found.append(("off-the-bed", f"the lowest point is {where} the bed (Z = 0)"))
    return found


def _rounded(volume: float | None) -> float | None:
    return None if volume is None else round(volume, 3)
