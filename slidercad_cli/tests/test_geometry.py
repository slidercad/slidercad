"""The facts `check` reports about what a model built, and what it warns about."""

from __future__ import annotations

from dataclasses import dataclass, field
from pathlib import Path
from types import SimpleNamespace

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
