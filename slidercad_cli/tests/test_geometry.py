"""The facts `check` reports about what a model built, and what it warns about."""

from __future__ import annotations

from dataclasses import dataclass, field
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import pytest

from slidercad_cli import check, geometry

from .test_cli import _write_model


@dataclass
class _Box:
    """A box shape from `low` to `high`, made of `pieces` when it is more than one solid."""

    low: tuple[float, float, float] = (0, 0, 0)
    high: tuple[float, float, float] = (10, 10, 10)
    pieces: list[_Box] = field(default_factory=list)
    volume: float = 1000.0

    def bounding_box(self) -> SimpleNamespace:
        low, high = (SimpleNamespace(X=x, Y=y, Z=z) for x, y, z in (self.low, self.high))
        return SimpleNamespace(min=low, max=high)

    def solids(self) -> list[_Box]:
        return self.pieces or [self]


def test_each_part_is_measured_and_they_add_up() -> None:
    built = geometry.describe({"tray": _Box(), "lid": _Box((20, 0, 0), (40, 10, 5))}, "Box")

    assert geometry.summary(built) == "40.0 x 10.0 x 10.0 mm, 2.0 cm³, 2 parts"
    assert (
        geometry.part_lines(built)[1]
        == "lid: 20.0 x 10.0 x 5.0 mm at X 20.00 to 40.00, Y 0.00 to 10.00, Z 0.00 to 5.00"
    )
    assert [part["name"] for part in built.to_json()["parts"]] == ["tray", "lid"]
    assert geometry.problems(built, printable=True) == []


def test_a_part_in_pieces_is_warned_about_with_where_they_are() -> None:
    pieces = [_Box((0, 0, 0), (10, 10, 10)), _Box((10.5, 0, 0), (12, 10, 10))]
    built = geometry.describe(_Box((0, 0, 0), (12, 10, 10), pieces=pieces), "Box")

    [(code, message)] = geometry.problems(built, printable=False)
    assert code == "multiple-solids"
    assert "2 separate solids" in message and "X 10.50 to 12.00" in message
    assert len(built.to_json()["parts"][0]["pieces"]) == 2


@pytest.mark.parametrize(("low", "where"), [(2.0, "2.00 mm above"), (-0.5, "0.50 mm below"), (0.005, "")])
def test_only_what_is_printed_has_to_lie_on_the_bed(low: float, where: str) -> None:
    built = geometry.describe(_Box((0, 0, low), (10, 10, low + 10)), "Box")

    found = geometry.problems(built, printable=True)
    assert [code for code, _ in found] == (["off-the-bed"] if where else [])
    assert all(where in message for _, message in found)
    assert geometry.problems(built, printable=False) == []


@pytest.mark.cad
def test_check_does_not_ask_a_component_to_lie_on_the_bed(tmp_path: Path) -> None:
    source = "from build123d import Box, Pos\n\ndef create_{stem}():\n    return Pos(0, 0, 20) * Box(1, 1, 1)\n"
    _write_model(tmp_path, "floating", source.format(stem="floating"))
    _write_model(tmp_path, "insert", '__role__ = "component"\n' + source.format(stem="insert"))

    _, report = check.run_check([tmp_path])

    warned = {f["kind"]: [c["code"] for c in f["checks"] if c["severity"] == "warning"] for f in report["files"]}
    assert warned == {"model": ["off-the-bed"], "component": []}


@pytest.mark.cad
def test_what_is_outside_the_solids_is_counted(tmp_path: Path) -> None:
    from build123d import Box, Compound, Cylinder, Face, Pos, Shell, Wire

    box = (Pos(0, 0, 5) * Box(10, 10, 10)).solid()
    sheet, circle = Face.make_rect(3, 3), Wire.make_circle(9)
    # Two loose faces on their own, and one more in a shell, which counts as that shell only.
    loose = Compound([box, sheet, Pos(20, 0, 0) * sheet, Shell(Face.make_rect(5, 5).faces()), circle])

    [(code, message)] = geometry.problems(geometry.describe(loose, "Box"), printable=False)
    assert code == "loose-geometry"
    assert message == (
        "'Box' has 1 loose shell, 2 loose faces and 1 loose wire outside its solids, and only solids print"
    )
    for whole in (box, box - Cylinder(2, 30), Compound([box, Pos(10, 0, 0) * box])):
        assert not any(geometry.describe(whole, "Box").parts[0].loose)
    # Reference geometry is not printed, so it may be anything.
    assert not any(geometry.describe(loose, "Box", require_solids=False).parts[0].loose)

    source = (
        "from build123d import Box, Compound, Pos, Wire\n\n"
        "def create_part():\n    return Compound([(Pos(0, 0, 5) * Box(9, 9, 10)).solid(), Wire.make_circle(9)])\n"
    )
    _write_model(tmp_path, "part", '__role__ = "component"\n' + source)
    _, report = check.run_check([tmp_path])
    assert [c["code"] for c in report["files"][0]["checks"] if c["severity"] == "warning"] == ["loose-geometry"]


@pytest.mark.cad
def test_a_part_that_only_touches_the_bed_is_warned_about() -> None:
    from build123d import Box, Cylinder, Pos, Rot, Sphere

    def problems(result: Any, *, printable: bool = True) -> list[str]:
        return [code for code, _ in geometry.problems(geometry.describe(result, "Part"), printable=printable)]

    box, ball = Pos(0, 0, 5) * Box(10, 10, 10), Pos(30, 0, 5) * Sphere(5)
    assert geometry.describe(box, "Box").parts[0].bed_contact_area == pytest.approx(100)
    assert problems(box) == []
    assert problems(Pos(0, 0, 0.005) * box) == []
    assert problems(ball) == problems(Pos(0, 0, 5) * Rot(0, 90, 0) * Cylinder(5, 20)) == ["no-bed-contact"]
    assert problems(ball, printable=False) == []
    # Each part that reaches the bed counts, but not one that rests on another, nor when all of it is off the bed.
    [(_, message)] = geometry.problems(geometry.describe({"box": box, "ball": ball}, "Set"), printable=True)
    assert message.startswith("'ball' touches the bed")
    assert problems({"box": box, "ball": Pos(0, 0, 10) * ball}) == []
    assert problems(Pos(0, 0, 3) * ball) == ["off-the-bed"]


def test_a_shape_that_cannot_list_its_pieces_has_no_such_problems() -> None:
    class Faces(_Box):
        """Its faces are known, but not those of its solids."""

        def faces(self) -> list[object]:
            return [object()]

    [part] = geometry.describe(Faces(pieces=[_Box()]), "Box").parts
    assert (tuple(part.loose), part.bed_contact_area) == ((0, 0, 0), None)
    assert "loose" not in part.to_json()
