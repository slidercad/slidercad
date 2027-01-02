"""`slidercad-cli measure`: exact sizes, clearances, overlaps and cylindrical faces."""

from __future__ import annotations

import json
import math
import subprocess
import sys
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import measure
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker import cad_warmup

from .test_cli import REPO_ROOT, _write_model

_PLAIN_BOX = (
    "from dataclasses import dataclass\n\n"
    "@dataclass\n"
    "class BoxParams:\n"
    "    width: float = 10.0\n\n"
    "def create(p: BoxParams):\n"
    "    return p\n"
)
_PRESETS = {"base": {"label": "Small"}, "presets": {"wide": {"label": "Wide", "params": {"width": 40}}}}


@pytest.fixture
def library(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """A library that SliderCAD has, holding `lib/box`, which needs no CAD to read."""
    lib = tmp_path / "lib"
    _write_model(lib, "box", _PLAIN_BOX, _PRESETS)
    config = tmp_path / "config.json"
    config.write_text(json.dumps({"libraries": [{"id": "lib", "path": str(lib)}]}), encoding="utf-8")
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(config))
    return lib


def test_importing_it_needs_no_cad() -> None:
    code = (
        "import sys, slidercad_cli.measure\n"
        "print({'build123d', 'OCP', 'numpy'} & {name.partition('.')[0] for name in sys.modules})"
    )
    done = subprocess.run([sys.executable, "-c", code], cwd=REPO_ROOT, capture_output=True, text=True, check=False)
    assert (done.returncode, done.stdout) == (0, "set()\n"), done.stderr


@pytest.mark.parametrize(
    ("arguments", "message"),
    [
        ([], "--current"),
        (["lib/box", "--current"], "--current"),
        (["--current", "--preset", "wide"], "--with"),
        (["lib/nothing"], "slidercad-cli list"),
        (["lib/box", "--with", "depth=1"], "--with depth: no such parameter"),
    ],
)
def test_arguments_it_refuses(
    library: Path,
    cad_warmup_done: None,
    capsys: pytest.CaptureFixture[str],
    arguments: list[str],
    message: str,
) -> None:
    assert cli_main(["measure", *arguments]) == 2
    out, err = capsys.readouterr()
    assert out == "" and message in err


def test_current_needs_an_open_model(
    open_in_app: Callable[..., None], monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    monkeypatch.setenv("SLIDERCAD_OPEN_MODEL_FILE", "")
    assert cli_main(["measure", "--current"]) == 2
    assert capsys.readouterr().err == "SliderCAD is not running.\n"
    open_in_app(model="")
    assert cli_main(["measure", "--current"]) == 2
    assert capsys.readouterr().err == "No model is open in SliderCAD.\n"


def test_current_needs_values_and_a_preset_that_is_there(
    library: Path, cad_warmup_done: None, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    open_in_app(model="lib/box")
    assert cli_main(["measure", "--current"]) == 1
    assert "has not loaded this model's values" in capsys.readouterr().err
    open_in_app(model="lib/box", preset="gone", params={"width": 10.0})
    assert cli_main(["measure", "--current"]) == 1
    assert "no longer there: gone" in capsys.readouterr().err


def test_a_spec_and_an_unknown_preset_cannot_be_measured(
    library: Path, cad_warmup_done: None, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    source = _PLAIN_BOX.partition("def ")[0].replace("Box", "Size")
    _write_model(library, "size", f'__role__ = "spec"\n{source}', {"presets": {"s": {"params": {"width": 1}}}})
    assert cli_main(["measure", "lib/size"]) == 1
    assert "no 3D geometry" in capsys.readouterr().err
    open_in_app(model="lib/size")
    assert cli_main(["measure", "--current"]) == 1
    assert "no 3D geometry" in capsys.readouterr().err
    assert cli_main(["measure", "lib/box", "--preset", "nope"]) == 1
    assert "Unknown preset 'nope'" in capsys.readouterr().err


def test_bed_contact_skips_faces_whose_normal_cannot_be_read(monkeypatch: pytest.MonkeyPatch) -> None:
    from types import SimpleNamespace

    fake_face = SimpleNamespace(
        bounding_box=lambda: SimpleNamespace(min=SimpleNamespace(X=0, Y=0, Z=0), max=SimpleNamespace(X=5, Y=5, Z=0))
    )
    monkeypatch.setattr(measure, "_middle_and_normal", lambda _: (_ for _ in ()).throw(RuntimeError("degenerate")))
    assert measure._lies_on_bed(fake_face) is False


@pytest.mark.parametrize("imports_it", [False, True])
def test_without_build123d_it_is_a_setup_error(
    library: Path,
    cad_warmup_done: None,
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
    imports_it: bool,
) -> None:
    monkeypatch.setattr(cad_warmup, "HAS_BUILD123D", False)
    monkeypatch.setitem(sys.modules, "build123d", None)
    if imports_it:
        _write_model(library, "box", f"import build123d\n{_PLAIN_BOX}")
    assert cli_main(["measure", "lib/box"]) == 2
    assert "build123d is not available" in capsys.readouterr().err


def _box(low: tuple[float, float, float], high: tuple[float, float, float]) -> dict[str, list[float]]:
    size = [b - a for a, b in zip(low, high, strict=True)]
    return {"size": size, "min": list(low), "max": list(high)}


def _payload(**changes: Any) -> dict[str, Any]:
    size = {"bounds": _box((0, 0, 0), (10, 10, 5)), "solids": 1, "volume": 500.0, "area": 400.0}
    on_bed = {**size, "bed_contact_area": 100.0, "on_bed": True}
    tray = {"name": "tray", **on_bed, "center_of_mass": [5.0, 5.0, 2.5]}
    lid = {**tray, "name": "lid", "bed_contact_area": 0.0, "on_bed": False}
    return {
        "version": 1,
        "id": "lib/box",
        "name": "Box",
        "path": "/lib/box/box.py",
        "preset": "wide",
        "origin": "user preset",
        "variable_overrides": [],
        "with": ["width=5"],
        "totals": {**on_bed, "solids": 2},
        "parts": [tray, lid],
        "pairs": [],
        "printing": {"judged": True, "limits": {}, "findings": []},
        "warnings": [],
        **changes,
    }


def test_text_gives_the_totals_and_each_part() -> None:
    assert measure.format_text(_payload()) == (
        "Box (lib/box)\n"
        "preset: wide with width=5, user preset\n"
        "\n"
        "TOTAL\n"
        "  10.0 x 10.0 x 5.0 mm at X 0.00 to 10.00, Y 0.00 to 10.00, Z 0.00 to 5.00\n"
        "  2 solids, volume 500.00 mm³, area 400.00 mm², 100.00 mm² on the bed\n"
        "\n"
        "PARTS\n"
        "  tray: 10.0 x 10.0 x 5.0 mm at X 0.00 to 10.00, Y 0.00 to 10.00, Z 0.00 to 5.00\n"
        "      1 solid, volume 500.00 mm³, area 400.00 mm², 100.00 mm² on the bed\n"
        "      center of mass (5.000, 5.000, 2.500)\n"
        "  lid: 10.0 x 10.0 x 5.0 mm at X 0.00 to 10.00, Y 0.00 to 10.00, Z 0.00 to 5.00\n"
        "      1 solid, volume 500.00 mm³, area 400.00 mm², not on the bed\n"
        "      center of mass (5.000, 5.000, 2.500)\n"
        "\n"
        "PRINTING\n"
        "  no thin walls, overhangs or long bridges"
    )


def test_text_gives_each_pair_and_what_went_wrong() -> None:
    names = {"kind": "part-part", "a": "tray", "b": "lid"}
    reference = {"kind": "part-reference", "a": "tray", "b": "Rail"}
    overlap = {"intersection_volume": 2.0, "overlap_bounds": _box((0, 0, 0), (1, 1, 2))}
    text = measure.format_text(
        _payload(
            pairs=[
                {**names, "status": "separated", "distance": 0.2, "intersection_volume": 0.0},
                {**names, "status": "touching", "distance": 0.0, "intersection_volume": 0.0},
                {**reference, "status": "overlapping", "distance": 0.0, **overlap},
                {**reference, "status": "error", "error": "RuntimeError: no"},
            ],
            printing={"judged": False, "reason": "it is not on the print bed", "limits": {}, "findings": []},
            warnings=[{"code": "off-the-bed", "message": "too high"}],
            reference_error="ValueError: bad\nat box.py:3",
        )
    )
    assert text.partition("CLEARANCES\n")[2] == (
        "  tray / lid: 0.2000 mm apart\n"
        "  tray / lid: touching\n"
        "  tray / Rail (reference): overlapping by 2.0000 mm³, 1.0 x 1.0 x 2.0 mm"
        " at X 0.00 to 1.00, Y 0.00 to 1.00, Z 0.00 to 2.00\n"
        "  tray / Rail (reference): could not be measured: RuntimeError: no\n"
        "\n"
        "PRINTING\n"
        "  not judged for printing: it is not on the print bed\n"
        "\n"
        "warning: too high\n"
        "warning: reference geometry was not measured: ValueError: bad\n"
        "  at box.py:3"
    )


def test_text_lists_cylindrical_faces_only_when_asked() -> None:
    hole = {"part": "tray", "diameter": 3.2, "depth": 5.0, "axis": [0.0, 0.0, 1.0], "center": [1.0, 2.0, 2.5]}
    holes = [{**hole, "kind": "concave", "arc_degrees": 360.0}, {**hole, "kind": "convex", "arc_degrees": 90.0}]
    where = "axis (0.000, 0.000, 1.000), center (1.000, 2.000, 2.500)"
    assert (
        "\nCYLINDRICAL FACES\n"
        f"  tray: concave, diameter 3.200 mm, depth 5.000 mm, 360.0°, {where}\n"
        f"  tray: convex, diameter 3.200 mm, depth 5.000 mm, 90.0°, {where}\n\n"
    ) in measure.format_text(_payload(holes=holes))
    assert "\nCYLINDRICAL FACES\n  none\n\n" in measure.format_text(_payload(holes=[]))
    assert "CYLINDRICAL" not in measure.format_text(_payload())


@pytest.mark.parametrize("as_json", [False, True])
def test_run_prints_only_what_was_measured_to_stdout(
    library: Path,
    cad_available: None,
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
    as_json: bool,
) -> None:
    _write_model(library, "box", _PLAIN_BOX.replace("    return p", "    print('from the model')\n    return p"))
    payload = _payload()
    measured = {key: payload[key] for key in ("totals", "parts", "pairs", "printing", "warnings")}
    monkeypatch.setattr(measure, "measure", lambda *_, **__: measured)

    assert cli_main(["measure", "lib/box", "--with", "width=5", *(["--json"] if as_json else [])]) == 0

    out, err = capsys.readouterr()
    assert "from the model" in err and "from the model" not in out
    if as_json:
        printed = json.loads(out)
        assert (printed["id"], printed["preset"], printed["with"]) == ("lib/box", "base", ["width=5"])
        assert printed["parts"] == payload["parts"]
    else:
        assert out.startswith("Box (lib/box)\npreset: base with width=5\n")


# --- With real geometry ---


def _measure(result: Any, reference: Any = None, **options: Any) -> dict[str, Any]:
    return measure.measure(result, reference, {"name": "Thing", "role": "model"}, **options)


def _only_pair(result: Any, reference: Any = None) -> dict[str, Any]:
    [pair] = _measure(result, reference)["pairs"]
    return pair


@pytest.mark.cad
def test_volume_area_and_center_of_mass_are_exact() -> None:
    from build123d import Box, Pos

    # An L whose centre of mass is not the middle of its box.
    ell = Pos(15, 5, 5) * Box(30, 10, 10) + Pos(5, 15, 5) * Box(10, 10, 10)
    measured = _measure(ell)

    [part] = measured["parts"]
    assert part["name"] == "Thing"
    assert part["bounds"] == {"size": [30, 20, 10], "min": [0, 0, 0], "max": [30, 20, 10]}
    assert (part["solids"], part["on_bed"]) == (1, True)
    assert part["volume"] == pytest.approx(4000)
    assert part["area"] == pytest.approx(2 * 400 + 100 * 10)
    assert part["center_of_mass"] == pytest.approx([12.5, 7.5, 5])
    assert part["bed_contact_area"] == pytest.approx(400)
    assert measured["totals"] == {k: v for k, v in part.items() if k not in ("name", "center_of_mass")}
    assert measured["pairs"] == measured["warnings"] == [] and "holes" not in measured


@pytest.mark.cad
def test_bed_contact_is_only_what_faces_down_on_the_bed() -> None:
    from build123d import Box, Cylinder, Pos, Sphere

    def contact(shape: Any) -> tuple[float, bool]:
        [part] = _measure(shape)["parts"]
        return part["bed_contact_area"], part["on_bed"]

    # The middle of this bottom face is a hole.
    assert contact(Pos(0, 0, 5) * (Box(20, 20, 10) - Cylinder(3, 10))) == (pytest.approx(400 - 9 * math.pi), True)
    assert contact(Pos(0, 0, -5) * Box(20, 20, 10)) == (0, False)
    assert contact(Pos(0, 0, 7) * Box(20, 20, 10)) == (0, False)
    assert contact(Pos(0, 0, 5) * Sphere(5)) == (0, True)


@pytest.mark.cad
def test_what_is_wrong_with_the_geometry_is_a_warning() -> None:
    from build123d import Box, Compound, Pos

    pieces = Compound([Box(1, 1, 1).solid(), (Pos(5, 0, 0) * Box(1, 1, 1)).solid()])
    warnings = _measure(Pos(0, 0, 9) * pieces)["warnings"]
    assert [warning["code"] for warning in warnings] == ["multiple-solids", "off-the-bed"]


@pytest.mark.cad
def test_clearance_of_parts_that_are_apart_or_touch() -> None:
    from build123d import Box, Pos

    apart = _only_pair({"a": Box(10, 10, 10), "b": Pos(10.2, 0, 0) * Box(10, 10, 10)})
    assert apart.pop("distance") == pytest.approx(0.2)
    names = {"kind": "part-part", "a": "a", "b": "b"}
    assert apart == {**names, "status": "separated", "intersection_volume": 0}

    flush = _only_pair({"a": Box(10, 10, 10), "b": Pos(10, 0, 0) * Box(10, 10, 10)})
    assert flush == {**names, "status": "touching", "distance": 0, "intersection_volume": 0}


@pytest.mark.cad
def test_overlap_of_parts_that_cross_or_are_nested() -> None:
    from build123d import Box, Pos

    crossing = _only_pair({"a": Box(10, 10, 10), "b": Pos(9, 0, 0) * Box(10, 10, 10)})
    assert (crossing["status"], crossing["distance"]) == ("overlapping", 0)
    assert crossing["intersection_volume"] == pytest.approx(100)
    assert crossing["overlap_bounds"] == {"size": [1, 10, 10], "min": [4, -5, -5], "max": [5, 5, 5]}

    # Their surfaces are 4 mm apart.
    nested = _only_pair({"a": Box(10, 10, 10), "b": Box(2, 2, 2)})
    assert (nested["status"], nested["distance"]) == ("overlapping", 0)
    assert nested["intersection_volume"] == pytest.approx(8)
    assert nested["overlap_bounds"] == {"size": [2, 2, 2], "min": [-1, -1, -1], "max": [1, 1, 1]}


@pytest.mark.cad
def test_overlap_adds_up_over_the_solids_of_a_part() -> None:
    from build123d import Box, Compound, Pos

    # Two solids that touch, which OCCT cannot intersect reliably as one shape.
    halves = Compound([Box(10, 10, 10).solid(), (Pos(10, 0, 0) * Box(10, 10, 10)).solid()])
    pair = _only_pair({"halves": halves, "bar": Pos(5, 0, 0) * Box(30, 2, 2)})
    assert pair["intersection_volume"] == pytest.approx(80)
    assert pair["overlap_bounds"]["size"] == [20, 2, 2]


@pytest.mark.cad
def test_every_pair_is_measured_and_names_are_told_apart() -> None:
    from build123d import Box, Compound, Pos

    pins = [Pos(20 * i, 0, 0) * Box(1, 1, 1) for i in range(3)]
    for pin in pins:
        pin.label = "pin"
    measured = _measure(Compound(children=pins), [Pos(0, 50, 0) * Box(1, 1, 1)])

    names = ["pin", "pin_2", "pin_3"]
    assert [part["name"] for part in measured["parts"]] == names
    expected = [("part-part", "pin", "pin_2"), ("part-part", "pin", "pin_3"), ("part-part", "pin_2", "pin_3")]
    expected += [("part-reference", name, "Part_1") for name in names]
    assert [(pair["kind"], pair["a"], pair["b"]) for pair in measured["pairs"]] == expected


@pytest.mark.cad
def test_reference_lines_and_faces_are_measured_too() -> None:
    from build123d import Box, Edge, Face, Pos

    def to(reference: Any) -> tuple[str, float]:
        pair = _only_pair(Box(10, 10, 10), reference)
        assert pair["kind"] == "part-reference" and pair["intersection_volume"] == 0
        return pair["status"], pair["distance"]

    assert to(Edge.make_line((8, 0, 0), (9, 0, 0))) == ("separated", pytest.approx(3))
    assert to(Edge.make_line((0, 0, -20), (0, 0, 20))) == ("touching", 0)
    # Wholly inside, where the distance to the part's surface is not 0.
    assert to(Edge.make_line((0, 0, -1), (0, 0, 1))) == ("touching", 0)
    assert to(Pos(0, 0, 3) * Face.make_rect(20, 20)) == ("touching", 0)


@pytest.mark.cad
def test_a_pair_that_cannot_be_measured_says_so() -> None:
    from build123d import Box

    measured = _measure(Box(10, 10, 10), {"broken": object(), "fine": Box(1, 1, 1)})
    broken, fine = measured["pairs"]
    assert broken["status"] == "error" and broken["error"] and "distance" not in broken
    assert fine["status"] == "overlapping"


def _rounds(shape: Any) -> list[dict[str, Any]]:
    return _measure(shape, holes=True)["holes"]


@pytest.mark.cad
def test_holes_give_the_diameter_depth_axis_and_center() -> None:
    from build123d import Box, Cylinder, Pos, Rot

    upright = Pos(3, 2, 0) * Cylinder(2, 20)
    across = Rot(0, 90, 0) * Cylinder(1.5, 60)
    block = Box(40, 20, 10)

    [hole] = _rounds(block - upright)
    assert (hole["part"], hole["kind"], hole["axis"]) == ("Thing", "concave", [0, 0, 1])
    assert (hole["diameter"], hole["depth"], hole["arc_degrees"]) == pytest.approx((4, 10, 360))
    assert hole["center"] == pytest.approx([3, 2, 0])

    [hole] = _rounds(block - across)
    assert (hole["kind"], hole["axis"]) == ("concave", [1, 0, 0])
    assert (hole["diameter"], hole["depth"], hole["arc_degrees"]) == pytest.approx((3, 40, 360))
    assert hole["center"] == pytest.approx([0, 0, 0])


@pytest.mark.cad
def test_a_mirrored_hole_is_still_a_hole() -> None:
    from build123d import Box, Cylinder, Plane, Pos, mirror

    part = Box(40, 20, 10) - Pos(12, 2, 0) * Cylinder(2, 10)
    for plane, center in ((Plane.YZ, [-12, 2, 0]), (Plane.XZ, [12, -2, 0]), (Plane.XY, [12, 2, 0])):
        [hole] = _rounds(mirror(part, about=plane))
        assert (hole["kind"], hole["axis"]) == ("concave", [0, 0, 1])
        assert hole["center"] == pytest.approx(center)


@pytest.mark.cad
def test_pins_and_rounded_edges_are_convex_and_come_after_holes() -> None:
    from build123d import Axis, Box, Cylinder, Pos, fillet

    plate = Box(40, 20, 10)
    plate = fillet(plate.edges().filter_by(Axis.Z).sort_by(Axis.X)[0], 3)
    part = plate + Pos(0, 0, 9) * Cylinder(2, 8) - Pos(12, 0, 0) * Cylinder(4, 10)

    hole, pin, corner = _rounds(part)
    assert [face["kind"] for face in (hole, pin, corner)] == ["concave", "convex", "convex"]
    assert [face["diameter"] for face in (hole, pin, corner)] == pytest.approx([8, 4, 6])
    assert [face["arc_degrees"] for face in (hole, pin, corner)] == pytest.approx([360, 360, 90])
    assert pin["depth"] == pytest.approx(8) and pin["center"] == pytest.approx([0, 0, 9])


_CAD_BOX = (
    "from dataclasses import dataclass\n"
    "from build123d import Align, Box, Pos\n\n"
    "BOTTOM = (Align.MIN, Align.MIN, Align.MIN)\n\n"
    "@dataclass\n"
    "class BoxParams:\n"
    "    width: float = 10.0\n"
    "    height: float = 5.0\n\n"
    "def create(p: BoxParams):\n"
    "    return Box(p.width, 10, p.height, align=BOTTOM)\n\n"
    "def reference(p: BoxParams):\n"
    "    return Pos(p.width + 0.5, 0, 0) * Box(1, 1, 1, align=BOTTOM)\n"
)


def _run_json(capsys: pytest.CaptureFixture[str], *arguments: str) -> dict[str, Any]:
    capsys.readouterr()
    assert cli_main(["measure", *arguments, "--json"]) == 0
    return json.loads(capsys.readouterr().out)


@pytest.mark.cad
def test_measure_builds_the_preset_and_values_asked_for(library: Path, capsys: pytest.CaptureFixture[str]) -> None:
    _write_model(library, "box", _CAD_BOX, _PRESETS)

    payload = _run_json(capsys, "lib/box")
    assert (payload["version"], payload["id"], payload["preset"], payload["with"]) == (1, "lib/box", "base", [])
    assert payload["totals"]["volume"] == pytest.approx(500)
    [pair] = payload["pairs"]
    assert (pair["kind"], pair["b"]) == ("part-reference", "Reference")
    assert (pair["status"], pair["distance"]) == ("separated", pytest.approx(0.5))

    payload = _run_json(capsys, str(library / "box"), "--preset", "wide", "--with", "height=2", "--holes")
    assert (payload["preset"], payload["with"], payload["holes"]) == ("wide", ["height=2"], [])
    assert payload["totals"]["bounds"]["size"] == [40, 10, 2]

    assert cli_main(["measure", "lib/box", "--preset", "wide", "--with", "height=2"]) == 0
    text = capsys.readouterr().out
    assert text.startswith("Box (lib/box)\npreset: wide with height=2\n\nPARTS\n  Box: 40.0 x 10.0 x 2.0 mm at ")
    assert "400.00 mm² on the bed" in text and "Box / Reference (reference): 0.5000 mm apart" in text


@pytest.mark.cad
def test_measure_current_is_what_is_on_screen(
    library: Path,
    open_in_app: Callable[..., None],
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
) -> None:
    _write_model(library, "box", _CAD_BOX, _PRESETS)
    # A folder here that reads the same as the ID is not the model on screen.
    _write_model(library.parent / "elsewhere" / "lib", "box", "from build123d import Box\n\nbox = Box(1, 1, 1)\n")
    monkeypatch.chdir(library.parent / "elsewhere")
    open_in_app(model="lib/box", preset="wide", params={"width": 30.0, "height": 5.0})

    payload = _run_json(capsys, "--current")
    assert (payload["preset"], payload["with"]) == ("wide", ["width=30.0"])
    assert payload["totals"]["bounds"]["size"] == [30, 10, 5]

    assert cli_main(["measure", "--current", "--with", "height=3"]) == 0
    text = capsys.readouterr().out
    assert "preset: wide with width=30.0, height=3\n" in text and "30.0 x 10.0 x 3.0 mm" in text

    assert cli_main(["measure", "--current", "--with", "depth=3"]) == 2


@pytest.mark.cad
def test_measure_a_plain_script(
    library: Path, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    _write_model(library, "cube", "from build123d import Box\n\ncube = Box(2, 2, 2)\n")
    open_in_app(model="lib/cube")
    for target in ("--current", "lib/cube"):
        assert _run_json(capsys, target)["totals"]["volume"] == pytest.approx(8)
    assert cli_main(["measure", "--current", "--with", "width=1"]) == 2
    assert "plain script" in capsys.readouterr().err


@pytest.mark.cad
def test_reference_geometry_that_fails_does_not_stop_the_rest(
    library: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    broken = _CAD_BOX.partition("    return Pos(")[0] + "    raise ValueError('no such rail')\n"
    _write_model(library, "box", broken)

    payload = _run_json(capsys, "lib/box")
    assert payload["totals"]["volume"] == pytest.approx(500) and payload["pairs"] == []
    message, place = payload["reference_error"].splitlines()
    assert "no such rail" in message and place.startswith("at ") and "reference" in place

    assert cli_main(["measure", "lib/box"]) == 0
    assert "warning: reference geometry was not measured: " in capsys.readouterr().out


@pytest.mark.cad
@pytest.mark.parametrize(
    ("returned", "message"),
    [
        ("Box(p.width, 10, -1 / 0)", "ZeroDivisionError"),
        ("None", "entrypoint returned None"),
        ("Box(1, 1, 1).faces()[0]", "geometry contains 0 solids"),
    ],
)
def test_a_model_without_printable_geometry_fails(
    library: Path, capsys: pytest.CaptureFixture[str], returned: str, message: str
) -> None:
    _write_model(library, "box", _CAD_BOX.replace("Box(p.width, 10, p.height, align=BOTTOM)", returned))
    assert cli_main(["measure", "lib/box", "--with", "width=5"]) == 1
    out, err = capsys.readouterr()
    assert out == "" and err.startswith("error: [base with width=5] ") and message in err
