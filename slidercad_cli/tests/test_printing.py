"""Walls too thin to print, faces that hang without support, and bridges too long, judged on small shapes."""

from __future__ import annotations

import json
import math
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, geometry, overhangs, printing, surface, walls
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker import cad_warmup

from .test_cli import _write_model

pytestmark = pytest.mark.cad

# How near a size found on the mesh is to the exact one, in mm: it is no closer to a curved face than this.
_NEAR = 0.025


@pytest.fixture(autouse=True)
def _cad() -> None:
    cad_warmup.wait()


def _judged(shape: Any) -> list[tuple[str, float | None, tuple[float, ...]]]:
    """What is found on a shape standing on the bed, as (code, size, bounds), each rounded to 0.001."""
    verdict = printing.judge(geometry.describe(shape, "Part"), [shape], printable=True)
    assert verdict.not_judged == ""
    return [
        (
            f.code,
            None if f.size is None else round(f.size, 3),
            tuple(round(v, 3) + 0.0 for v in (*f.bounds.low, *f.bounds.high)),
        )
        for f in verdict.findings
    ]


def _upright(*size: float) -> Any:
    """A box of `size` on the bed, centred on the Z axis."""
    from build123d import Align, Box

    return Box(*size, align=(Align.CENTER, Align.CENTER, Align.MIN))


def _leaning(degrees: float) -> Any:
    """A slab 10 wide and 20 high that leans out over the bed at `degrees` from upright."""
    from build123d import Plane, Polygon, extrude

    out = 20 * math.tan(math.radians(degrees))
    return extrude(Plane.XZ * Polygon((0, 0), (10, 0), (10 + out, 20), (out, 20), align=None), 5, both=True)


def _portal(gap: float, deep: float = 10) -> Any:
    """Two legs 5 wide with a roof 5 thick over a `gap` between them, 15 high."""
    return _upright(gap + 10, deep, 20) - _upright(gap, deep, 15)


def _block_with_hole(diameter: float, *, upright: bool = False) -> Any:
    from build123d import Cylinder, Pos, Rot

    hole = Cylinder(diameter / 2, 80) if upright else Pos(0, 0, 20) * Rot(90, 0, 0) * Cylinder(diameter / 2, 80)
    return _upright(60, 60, 40) - hole


# --- Thin walls ---


@pytest.mark.parametrize(("thickness", "found"), [(0.85, True), (0.9, False), (0.95, False)])
def test_a_wall_is_thin_only_under_the_limit(thickness: float, found: bool) -> None:
    expected = [("thin-wall", thickness, (-10.0, -thickness / 2, 0.0, 10.0, thickness / 2, 10.0))]
    assert _judged(_upright(20, thickness, 10)) == (expected if found else [])


@pytest.mark.parametrize(("thickness", "found"), [(0.85, True), (0.95, False)])
def test_a_curved_wall_is_measured_across(thickness: float, found: bool) -> None:
    from build123d import Align, Cylinder

    up = (Align.CENTER, Align.CENTER, Align.MIN)
    tube = Cylinder(10, 10, align=up) - Cylinder(10 - thickness, 10, align=up)
    walls_found = _judged(tube)
    assert len(walls_found) == found
    for code, size, bounds in walls_found:
        assert (code, bounds) == ("thin-wall", pytest.approx((-10, -10, 0, 10, 10, 10), abs=_NEAR))
        assert size == pytest.approx(thickness, abs=_NEAR)


def test_wedges_chamfers_and_countersinks_are_not_thin_walls() -> None:
    from build123d import Axis, CounterSinkHole, Polygon, Pos, chamfer, extrude

    wedge = extrude(Polygon((0, 0), (20, 0), (20, 5.4), align=None), 10)  # 15° at its sharp edge
    chamfered = chamfer(_upright(20, 20, 10).edges().filter_by(Axis.Z), 3)
    countersunk = _upright(20, 20, 2) - Pos(0, 0, 2) * CounterSinkHole(2, 4, 2)
    for shape in (wedge, chamfered, countersunk):
        assert _judged(shape) == []


def test_raised_letters_are_not_thin_walls() -> None:
    from build123d import Pos, Text, extrude

    assert _judged(_upright(40, 20, 5) + Pos(0, 0, 5) * extrude(Text("Hi", 8), 0.6)) == []


# --- Overhangs ---


@pytest.mark.parametrize("degrees", [44, 45])
def test_a_face_up_to_45_degrees_from_upright_needs_nothing_under_it(degrees: float) -> None:
    assert _judged(_leaning(degrees)) == []


def test_a_face_past_45_degrees_reaches_out_from_the_bed() -> None:
    shape = _leaning(46)
    verdict = printing.judge(geometry.describe(shape, "Part"), [shape], printable=True)
    [overhang] = verdict.findings
    out = 20 * math.tan(math.radians(46))
    assert (overhang.code, overhang.angle) == ("overhang", pytest.approx(46, abs=0.1))
    assert overhang.size == pytest.approx(out, abs=_NEAR)
    assert overhang.bounds == geometry.Bounds((10, -5, 0), (pytest.approx(10 + out), 5, 20))


def test_a_shelf_held_on_one_side_is_an_overhang_as_far_as_it_reaches() -> None:
    from build123d import Align, Box, Pos

    side = (Align.MIN, Align.CENTER, Align.MIN)
    shelf = Box(10, 20, 30, align=side) + Pos(0, 0, 25) * Box(22, 20, 5, align=side)
    assert _judged(shelf) == [("overhang", 12.0, (10.0, -10.0, 25.0, 22.0, 10.0, 25.0))]
    # A narrow ledge droops too little to matter.
    assert _judged(Box(10, 20, 30, align=side) + Pos(0, 0, 25) * Box(11.5, 20, 5, align=side)) == []


@pytest.mark.parametrize(("length", "depth"), [(10, 10), (20, 20), (100, 20)])
def test_a_shelf_in_a_corner_is_an_overhang(length: float, depth: float) -> None:
    from build123d import Align, Box, Pos

    low = (Align.MIN, Align.MIN, Align.MIN)
    walls_around = Box(length + 5, 5, 30, align=low) + Box(5, depth + 5, 30, align=low)
    shelf = walls_around + Pos(0, 0, 25) * Box(length + 5, depth + 5, 5, align=low)
    [(code, size, bounds)] = _judged(shelf)
    assert (code, bounds) == ("overhang", (5.0, 5.0, 25.0, length + 5.0, depth + 5.0, 25.0))
    assert size == pytest.approx(depth, abs=_NEAR)


def test_what_starts_in_mid_air_has_no_reach() -> None:
    from build123d import Pos

    arm = _upright(10, 10, 20) + Pos(15, 0, 15) * _upright(30, 10, 5)
    island = arm + Pos(25, 0, 10) * _upright(5, 5, 5)
    assert ("overhang", None, (22.5, -2.5, 10.0, 27.5, 2.5, 10.0)) in _judged(island)


def test_a_fillet_on_the_bed_is_an_overhang_and_a_chamfer_is_not() -> None:
    from build123d import Axis, chamfer, fillet

    bottom = _upright(60, 60, 40).edges().group_by(Axis.Z)[0]
    assert _judged(chamfer(bottom, 8)) == []
    [(code, size, bounds)] = _judged(fillet(bottom, 8))
    assert (code, bounds[2], bounds[5]) == ("overhang", 0.0, pytest.approx(2.2, abs=0.1))
    assert size > 2


# --- Bridges ---


@pytest.mark.parametrize(("gap", "found"), [(8, False), (10, False), (10.5, True), (25, True)])
def test_a_flat_roof_held_on_both_sides_is_a_bridge_up_to_10_mm(gap: float, found: bool) -> None:
    expected = [("long-bridge", gap, (-gap / 2, -5.0, 15.0, gap / 2, 5.0, 15.0))]
    assert _judged(_portal(gap)) == (expected if found else [])


def test_a_roof_across_at_an_angle_is_measured_straight_across() -> None:
    from build123d import Rot

    [(code, size, _)] = _judged(Rot(0, 0, 7) * _portal(25))
    assert (code, size) == ("long-bridge", pytest.approx(25, abs=0.3))


@pytest.mark.parametrize(("gap", "hole", "found"), [(10, 3, []), (9.5, 5, []), (12, 3, [("long-bridge", 12.0)])])
def test_a_screw_hole_through_a_bridge_changes_nothing(gap: float, hole: float, found: list[Any]) -> None:
    from build123d import Cylinder, Rot

    shape = _portal(gap) - Cylinder(hole / 2, 80)
    assert [(code, size) for code, size, _ in _judged(shape)] == found
    assert [code for code, *_ in _judged(Rot(0, 0, 7) * shape)] == [code for code, _ in found]


def test_a_long_opening_leaves_arms_that_nothing_holds_at_their_ends() -> None:
    from build123d import Box

    roof = _portal(10, 40)
    # Right through the roof, as a slot from one side of it, and as a slot with the roof going on past both its ends.
    for opening, arms in ((Box(1, 40, 80), 2), (Box(1, 70, 80).translate((0, -20, 0)), 1), (Box(1, 30, 80), 1)):
        assert [(code, size) for code, size, _ in _judged(roof - opening)] == [("overhang", 4.5)] * arms


@pytest.mark.parametrize(("bore", "through", "found"), [(10, 5.5, []), (15, 9, ["long-bridge"])])
def test_a_counterbore_facing_the_bed_is_bridged_around_its_hole(bore: float, through: float, found: list[str]) -> None:
    from build123d import Align, Cylinder

    up = (Align.CENTER, Align.CENTER, Align.MIN)
    shape = _upright(30, 30, 20) - Cylinder(bore / 2, 5.4, align=up) - Cylinder(through / 2, 80)
    assert [code for code, *_ in _judged(shape)] == found


def test_a_sliver_with_no_area_from_above_does_not_hang() -> None:
    import numpy as np

    upright = surface.Surface(
        np.array([[[0.0, 0, 5], [10, 0, 5], [10, 0, 9]]]),
        np.array([[0.0, -1, 0]]),
        np.array([0]),
        np.full((1, 3), -1.0),
    )
    assert overhangs.hanging(upright, upright, 45, 10) == ([], [])


@pytest.mark.parametrize("diameter", [4, 8, 14])
def test_a_small_horizontal_hole_prints_as_it_is(diameter: float) -> None:
    assert _judged(_block_with_hole(diameter)) == []


def test_the_roof_of_a_large_horizontal_hole_is_a_bridge() -> None:
    [(code, span, bounds)] = _judged(_block_with_hole(20))
    # Across where the circle is flatter than 45°, near its top.
    assert (code, span) == ("long-bridge", pytest.approx(20 * math.sin(math.radians(45)), abs=0.15))
    assert bounds == pytest.approx((-7.07, -30, 20 + 10 * math.cos(math.radians(45)), 7.07, 30, 30), abs=0.1)


def test_upright_holes_chamfered_or_not_need_nothing_under_them() -> None:
    from build123d import GeomType, chamfer

    plain = _block_with_hole(10, upright=True)
    assert _judged(plain) == []
    assert _judged(chamfer(plain.edges().filter_by(GeomType.CIRCLE), 2)) == []


def test_what_rests_on_another_solid_does_not_hang() -> None:
    from build123d import Compound, Pos

    plate, post, lid = _upright(30, 30, 5), _upright(5, 30, 4), _upright(30, 30, 5)
    for gap in (0, 0.4):  # as printed in place, it sags onto what is below
        stacked = Compound([plate.solid(), (Pos(0, 0, 5 + gap) * lid).solid()])
        assert _judged(stacked) == []
    hanging = Compound([plate.solid(), (Pos(0, 0, 9) * lid + Pos(0, 0, 5) * post).solid()])
    assert [code for code, *_ in _judged(hanging)] == ["overhang", "overhang"]  # one on each side of the post


def test_a_thin_wall_that_another_solid_lies_against_is_not_thin() -> None:
    from build123d import Compound, Pos

    skin, core = _upright(0.5, 20, 10).solid(), _upright(10, 20, 10)
    assert _judged(Compound([skin, (Pos(5.25, 0, 0) * core).solid()])) == []
    apart = _judged(Compound([skin, (Pos(7.25, 0, 0) * core).solid()]))
    assert apart == [("thin-wall", 0.5, (-0.25, -10.0, 0.0, 0.25, 10.0, 10.0))]


def test_a_wall_s_own_other_side_does_not_make_it_thicker() -> None:
    from build123d import Compound, Pos

    film, other = _upright(0.03, 20, 10).solid(), (Pos(20, 0, 0) * _upright(5, 5, 10)).solid()
    assert _judged(Compound([film, other])) == [("thin-wall", 0.03, (-0.015, -10.0, 0.0, 0.015, 10.0, 10.0))]


def test_a_solid_lies_against_a_wall_whose_sides_are_not_parallel() -> None:
    from build123d import Compound, Polygon, extrude

    skin = extrude(Polygon((0, 0), (20, 0), (20, 0.8), (0, 0.3), align=None), 10).solid()
    core = extrude(Polygon((0, 0.3), (20, 0.8), (20, 10), (0, 10), align=None), 10).solid()
    assert [code for code, *_ in _judged(skin)] == ["thin-wall"]
    assert _judged(Compound([skin, core])) == []


# --- Which parts are judged ---


def test_only_parts_on_the_bed_are_judged() -> None:
    from build123d import Pos

    parts = {"Low": _upright(20, 0.5, 10), "High": Pos(30, 0, 20) * _upright(20, 0.5, 10)}
    verdict = printing.judge(geometry.describe(parts, "Part"), parts.values(), printable=True)
    assert [(f.code, f.part) for f in verdict.findings] == [("thin-wall", "Low")]


@pytest.mark.parametrize(
    ("lift", "printable", "reason"),
    [
        (5.0, True, "it is not on the print bed"),
        (0.0, False, "only a model laid out for the print bed is, not a component, a script or assembled parts"),
    ],
)
def test_what_is_not_on_the_bed_is_not_judged(lift: float, printable: bool, reason: str) -> None:
    from build123d import Pos

    shape = Pos(0, 0, lift) * _upright(20, 0.5, 10)
    verdict = printing.judge(geometry.describe(shape, "Part"), [shape], printable=printable)
    assert verdict == printing.Verdict(not_judged=reason)
    assert verdict.to_json() == {"judged": False, "reason": reason, "limits": _LIMITS, "findings": []}


def test_a_failure_to_judge_is_not_the_model_s_fault() -> None:
    shape = _upright(20, 0.5, 10)
    verdict = printing.judge(geometry.describe(shape, "Part"), [object()], printable=True)
    assert verdict.not_judged.startswith("AttributeError: ")
    assert verdict.findings == ()


def test_walls_too_detailed_to_measure_are_left_out_and_said_so(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(walls, "_MOST_MEASURED", 1)
    shape = _portal(25) - _upright(40, 9, 15)  # leaves walls 0.5 thick
    verdict = printing.judge(geometry.describe(shape, "Part"), [shape], printable=True)
    assert verdict.walls_not_judged == ("Part",) and verdict.to_json()["walls_not_judged"] == ["Part"]
    assert "walls too detailed to judge: Part" in verdict.remarks()


def test_a_shape_is_left_without_the_mesh_it_was_judged_from() -> None:
    from OCP.BRepTools import BRepTools

    shape = _block_with_hole(8)
    assert _judged(shape) == []
    assert not BRepTools.Triangulation_s(shape.wrapped, 1.0)


# --- What is said ---

_LIMITS = {"min_wall": 0.9, "max_overhang": 45.0, "max_bridge": 10.0}


def test_each_kind_is_said_once_for_each_part_with_the_worst_first() -> None:
    from build123d import Pos

    thin, thicker, end = _upright(20, 0.6, 10), Pos(0, 10, 0) * _upright(20, 0.8, 10), _upright(2, 20, 10)
    shape = thin + thicker + Pos(11, 5, 0) * end
    verdict = printing.judge(geometry.describe(shape, "Part"), [shape], printable=True)
    assert printing.problems(verdict) == [
        (
            "thin-wall",
            (
                "'Part' has a wall 0.60 mm thick at X -10.00 to 10.00, Y -0.30 to 0.30, Z 0.00 to 10.00, and 1 more: "
                "a wall under 0.9 mm prints badly"
            ),
        )
    ]
    assert verdict.to_json()["findings"][1] == {
        "code": "thin-wall",
        "part": "Part",
        "size": 0.8,
        "bounds": geometry.Bounds((-10, 9.6, 0), (10, 10.4, 10)).to_json(),
    }


def test_the_worst_is_said_of_parts_that_share_a_name() -> None:
    from build123d import Compound, Pos

    thicker, thin = _upright(20, 0.8, 10), Pos(0, 20, 0) * _upright(20, 0.5, 10)
    thicker.label = thin.label = "fin"
    built = geometry.describe(Compound(children=[thicker, thin]), "Part")
    [(_, message)] = printing.problems(printing.judge(built, [thicker, thin], printable=True))
    assert message.startswith("'fin' has a wall 0.50 mm thick at X -10.00 to 10.00, Y 19.75 to 20.25")
    assert ", and 1 more: " in message


# --- In check and measure ---

_HOOK = """
from dataclasses import dataclass
from build123d import Align, Box, Pos, Rot
from slidercad import export_layout, param

UP = (Align.CENTER, Align.CENTER, Align.MIN)

@dataclass
class HookParams:
    arm: float = param(12.0, min=1.0, max=30.0)

def create(p: HookParams):
    # Upright as it hangs, an arm reaching out at the top, and a fin too thin to print.
    post = Box(10, 20, 30, align=UP) + Pos(5 + p.arm / 2, 0, 25) * Box(p.arm, 20, 5, align=UP)
    return {"Hook": Pos(0, 0, 50) * post, "Fin": Pos(0, 40, 50) * Box(20, 0.6, 10, align=UP)}

@export_layout("3D print")
def print_as_hung(parts, p):
    return {name: Pos(0, 0, -50) * part for name, part in parts.items()}
"""

_COMPONENT = """
__role__ = "component"
from dataclasses import dataclass
from build123d import Align, Box

@dataclass
class FinParams:
    thickness: float = 0.6

def create(p: FinParams):
    return Box(20, p.thickness, 10, align=(Align.CENTER, Align.CENTER, Align.MIN))
"""


def _presets(key: str, arm: float) -> dict[str, Any]:
    return {"base": {"label": "Standard"}, "presets": {key: {"label": key.title(), "params": {"arm": arm}}}}


def _print_checks(report: dict[str, Any]) -> list[tuple[str, str, str | None]]:
    codes = {*printing.ADVICE, "print"}
    return [
        (c["code"], c["severity"], c.get("layout")) for f in report["files"] for c in f["checks"] if c["code"] in codes
    ]


def test_check_judges_each_layout_for_the_bed_and_never_fails_for_it(tmp_path: Path) -> None:
    _write_model(tmp_path, "hook", _HOOK, _presets("short", 1.0))
    _write_model(tmp_path, "fin", _COMPONENT)
    hook, fin = tmp_path / "hook" / "hook.py", tmp_path / "fin" / "fin.py"

    code, report = check.run_check([hook, fin], print_checks=True, strict=True)
    assert code == 0
    # The assembled view is not judged, nor is a component.
    assert _print_checks(report) == [
        ("overhang", "warning", "print_as_hung"),
        ("thin-wall", "warning", "print_as_hung"),
        ("thin-wall", "warning", "print_as_hung"),
    ]
    messages = [c["message"] for f in report["files"] for c in f["checks"] if c["code"] in printing.ADVICE]
    assert messages[0] == (
        "[base / print_as_hung] 'Hook' has an overhang reaching 12.0 mm, 90° from upright, "
        "at X -15.00 to -3.00, Y -10.00 to 10.00, Z 25.00 to 25.00: past 45° a face needs something under it"
    )
    # Without asking, nothing is judged.
    assert _print_checks(check.run_check([hook, fin])[1]) == []


def test_check_merges_what_is_the_same_in_several_presets(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    standing = _HOOK.partition("@export_layout")[0].replace(", 50)", ", 0)")
    path = str(_write_model(tmp_path, "hook", standing, _presets("long", 20.0)))
    assert cli_main(["check", path, "--print"]) == 0
    out = capsys.readouterr().out
    assert out.count("'Fin' has a wall 0.60 mm thick") == 1
    assert "[base, long] 'Fin' has a wall 0.60 mm thick" in out


def test_check_says_when_it_judged_and_found_nothing(tmp_path: Path) -> None:
    block = "from build123d import Box, Pos\n\ndef create():\n    return Pos(0, 0, 5) * Box(10, 10, 10)\n"
    _, report = check.run_check([_write_model(tmp_path, "block", block)], print_checks=True)
    assert _print_checks(report) == [("print", "ok", None)]


def test_the_values_sliders_try_are_not_judged(tmp_path: Path) -> None:
    standing = _HOOK.partition("@export_layout")[0].replace(", 50)", ", 0)").replace("0.6", "2")
    path = _write_model(tmp_path, "hook", standing, _presets("short", 1.0))
    _, report = check.run_check([path], preset="short", with_sliders=True, print_checks=True)
    assert _print_checks(report) == [("print", "ok", None)]


def test_print_checks_need_a_build(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    _write_model(tmp_path, "fin", _COMPONENT)
    assert cli_main(["check", str(tmp_path / "fin" / "fin.py"), "--print", "--no-build"]) == 2
    assert "--print" in capsys.readouterr().err


def test_measure_says_where_and_how_bad(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    hook = str(_write_model(tmp_path, "hook", _HOOK))
    assert cli_main(["measure", hook, "--json"]) == 0
    assembled = json.loads(capsys.readouterr().out)["printing"]
    assert assembled == {
        "judged": False,
        "reason": "only a model laid out for the print bed is, not a component, a script or assembled parts",
        "limits": _LIMITS,
        "findings": [],
    }

    assert cli_main(["measure", hook, "--layout", "print_as_hung", "--json"]) == 0
    measured = json.loads(capsys.readouterr().out)
    laid_out = measured["printing"]
    assert (laid_out["judged"], laid_out["limits"]) == (True, _LIMITS)
    assert [(f["code"], f["part"], f["size"], f.get("angle")) for f in laid_out["findings"]] == [
        ("overhang", "Hook", 12.0, 90.0),
        ("thin-wall", "Fin", 0.6, None),
    ]
    assert [w["code"] for w in measured["warnings"]] == ["overhang", "thin-wall"]

    assert cli_main(["measure", hook, "--layout", "print_as_hung"]) == 0
    text = capsys.readouterr().out
    assert (
        "PRINTING\n"
        "  Hook: overhang reaching 12.0 mm, 90° from upright, at X -15.00 to -3.00, Y -10.00 to 10.00, Z 25.00 to 25.00\n"
    ) in text
