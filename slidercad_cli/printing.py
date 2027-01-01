"""Places on a part that will not print well: walls that are too thin, and faces that hang with nothing under them.

`walls` and `overhangs` find them on a fine mesh of each part as it stands on the bed. What is in doubt counts as
fine: a warning about what prints well costs more trust than a missed one.
"""

from __future__ import annotations

import dataclasses
import math
from collections.abc import Iterable
from dataclasses import dataclass
from operator import attrgetter
from typing import Any

from . import overhangs, surface, walls
from .geometry import Bounds, Geometry, range_text

THIN_WALL, OVERHANG, LONG_BRIDGE = "thin-wall", "overhang", "long-bridge"


@dataclass(frozen=True)
class Limits:
    """What prints, for a 0.4 mm nozzle. The skill's `references/printing.md` gives authors the same numbers."""

    min_wall: float = 0.9  # mm, two lines side by side
    max_overhang: float = 45.0  # degrees from upright
    max_bridge: float = 10.0  # mm


LIMITS = Limits()


@dataclass(frozen=True)
class Finding:
    """One place on a part that will not print well."""

    code: str
    part: str
    # In mm: how thick a wall is, how far an overhang is from what holds it, or how long a bridge is. None for an
    # overhang that nothing holds.
    size: float | None
    bounds: Bounds
    angle: float | None = None  # an overhang's, in degrees from upright

    @property
    def badness(self) -> float:
        """How bad it is beside others of its kind."""
        if self.size is None:
            return math.inf
        return -self.size if self.code == THIN_WALL else self.size

    def __str__(self) -> str:
        return f"{self._what()} at {range_text(self.bounds)}"

    def _what(self) -> str:
        if self.code == THIN_WALL:
            return f"wall {self.size:.2f} mm thick"
        if self.code == LONG_BRIDGE:
            return f"bridge {self.size:.1f} mm long"
        if self.size is None:
            return "overhang that starts in mid-air"
        return f"overhang reaching {self.size:.1f} mm, {self.angle:.0f}° from upright,"

    def to_json(self) -> dict[str, Any]:
        size = None if self.size is None else round(self.size, 3)
        angle = {} if self.angle is None else {"angle": round(self.angle, 1)}
        return {"code": self.code, "part": self.part, "size": size, **angle, "bounds": self.bounds.to_json()}


@dataclass(frozen=True)
class Verdict:
    """What was found of the parts on the bed, or why they were not judged."""

    findings: tuple[Finding, ...] = ()
    not_judged: str = ""
    walls_not_judged: tuple[str, ...] = ()  # the parts whose walls would take too long to measure

    def remarks(self) -> list[str]:
        """What there is to say besides the findings."""
        if self.not_judged:
            return [f"not judged for printing: {self.not_judged}"]
        said = []
        if not self.findings:
            said.append(f"no {'' if self.walls_not_judged else 'thin walls, '}overhangs or long bridges")
        if self.walls_not_judged:
            said.append(f"walls too detailed to judge: {', '.join(self.walls_not_judged)}")
        return said

    def to_json(self) -> dict[str, Any]:
        return {
            "judged": not self.not_judged,
            **({"reason": self.not_judged} if self.not_judged else {}),
            **({"walls_not_judged": list(self.walls_not_judged)} if self.walls_not_judged else {}),
            "limits": dataclasses.asdict(LIMITS),
            "findings": [finding.to_json() for finding in self.findings],
        }


def judge(built: Geometry, shapes: Iterable[Any], *, printable: bool) -> Verdict:
    """What will not print well of the parts that `built` describes, whose build123d shapes are `shapes`.

    `printable` is for what `belongs_on_bed`. Nothing else is judged, nor is a part that is not on the bed itself,
    as there is no telling which way up it prints. Never raises: a model is not at fault for what cannot be judged.
    """
    if not printable:
        return Verdict(
            not_judged="only a model laid out for the print bed is, not a component, a script or assembled parts"
        )
    if not built.is_on_bed:
        return Verdict(not_judged="it is not on the print bed")
    try:
        meshes = [surface.surface_of(shape) for shape in shapes]
        scene = surface.joined(meshes)
        findings, too_detailed = [], []
        for part, mesh in zip(built.parts, meshes, strict=True):
            if not part.bounds.is_on_bed:
                continue
            try:
                thin = walls.thin_walls(mesh, scene, LIMITS.min_wall)
            except walls.TooDetailed:
                thin = []
                too_detailed.append(part.name)
            hanging, bridges = overhangs.hanging(mesh, scene, LIMITS.max_overhang, LIMITS.max_bridge)
            for alike in (
                [Finding(THIN_WALL, part.name, wall.thickness, wall.bounds) for wall in thin],
                [Finding(OVERHANG, part.name, one.reach, one.bounds, one.angle) for one in hanging],
                [Finding(LONG_BRIDGE, part.name, bridge.span, bridge.bounds) for bridge in bridges],
            ):
                findings += sorted(alike, key=attrgetter("badness"), reverse=True)
        return Verdict(tuple(findings), walls_not_judged=tuple(too_detailed))
    except Exception as exc:
        return Verdict(not_judged=f"{type(exc).__name__}: {exc}")


# Why each is a problem. Its keys are the codes that are advice, and fail no check.
ADVICE = {
    THIN_WALL: f"a wall under {LIMITS.min_wall:g} mm prints badly",
    OVERHANG: f"past {LIMITS.max_overhang:g}° a face needs something under it",
    LONG_BRIDGE: f"a bridge past {LIMITS.max_bridge:g} mm sags",
}


def problems(verdict: Verdict) -> list[tuple[str, str]]:
    """What looks wrong, as (code, message): one for each kind and part, with the worst of them."""
    alike: dict[tuple[str, str], list[Finding]] = {}
    for finding in verdict.findings:
        alike.setdefault((finding.part, finding.code), []).append(finding)
    found = []
    for (part, code), group in alike.items():
        worst = max(group, key=attrgetter("badness"))  # not always the first, as two parts can share a name
        article = "an" if code == OVERHANG else "a"
        more = f", and {len(group) - 1} more" if len(group) > 1 else ""
        found.append((code, f"{part!r} has {article} {worst}{more}: {ADVICE[code]}"))
    return found
