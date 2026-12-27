"""Export layouts on the command line: `--layout`, `--part`, `--separate`, and how `check` goes over them."""

from __future__ import annotations

import json
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, current, geometry
from slidercad_cli import preview as cli_preview
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker import cad_warmup, export, tessellate
from slidercad_worker.state import WorkerState

from .test_cli import _write_model
from .test_sliders import _SHAPE

# Assembled, the lug hangs 5 mm below the bed. One layout is for the bed, the other keeps its own place.
_CLAMP = (
    _SHAPE
    + """
from slidercad import export_layout

@dataclass
class ClampParams:
    width: float = param(10.0, min=10.0, max=20.0)
    kerf: float = param(0.0, min=0.0, max=1.0)
    lift: float = param(0.0, min=0.0, max=3.0)
    split: int = param(1, min=1, max=2)
    side: float = param(0.0, min=0.0, max=9.0)

def create(p: ClampParams):
    return {"Jaw": Shape(p.width), "Lug": Shape(3.0, low=-5.0)}

def reference(p: ClampParams):
    return Shape(1.0)

@export_layout("3D print")
def print_flat(parts, p):
    \"\"\"On its strongest side.\"\"\"
    if p.lift > 2.5:
        raise ValueError(f"cannot lift {p.lift}")
    return {"Jaw": Shape(p.width + p.kerf + p.split, low=p.lift, solids=p.split), "Lug": Shape(3.0, low=p.lift)}

@export_layout("Mill, side 2", arrange=False)
def mill_back(parts, p):
    if p.side > 8:
        int("side")
    return Shape(p.width, low=-7.0 - p.side)
"""
)
_WIDE = {"base": {"label": "Standard"}, "presets": {"wide": {"label": "Wide", "params": {"width": 15.0}}}}
_NO_LAYOUTS = _CLAMP.partition("@export_layout")[0]
NOTE = "note: exporting layout 'print_flat' (3D print); use --layout assembled for Assembled\n"


@pytest.fixture
def lib(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None) -> Path:
    """A library in SliderCAD that holds `lib/clamp`, whose shapes are not real and so are not arranged."""
    monkeypatch.setattr("slidercad.layouts.arrange_items", lambda result, _: result)
    root = tmp_path / "lib"
    _write_model(root, "clamp", _CLAMP, _WIDE)
    config = tmp_path / "config.json"
    config.write_text(json.dumps({"libraries": [{"id": "lib", "path": str(root)}]}), encoding="utf-8")
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(config))
    return root


@pytest.fixture
def open_clamp(open_in_app: Callable[..., None]) -> Callable[..., None]:
    def report(**state: Any) -> None:
        values = {"width": 10.0, "kerf": 0.0, "lift": 0.0, "split": 1, "side": 0.0}
        open_in_app(**{"model": "lib/clamp", "preset": "base", "params": values, **state})

    return report


@pytest.fixture
def written(monkeypatch: pytest.MonkeyPatch) -> dict[str, list[float]]:
    """How low each part in each exported file is, by the file's name."""
    files: dict[str, list[float]] = {}

    def write(result: Any, fmt: str, path: Path, **_: Any) -> None:
        path.touch()
        files[path.name] = [shape.min.Z for _, shape, *_ in tessellate.collect_named_parts(result, "model")]

    monkeypatch.setattr(export, "export_shape_to_file", write)
    return files


# --- What is on screen ---


def test_the_open_model_has_a_layout(open_clamp: Callable[..., None]) -> None:
    open_clamp()
    assert current.read().layout == ""
    open_clamp(layout="mill_back")
    assert current.read().layout == "mill_back"
    assert current.OpenModel("lib/clamp", "base", {}, {}, None).layout == ""


def test_a_failed_layout_is_an_error_on_screen(tmp_path: Path) -> None:
    traceback = "Traceback (most recent call last):\nValueError: no such side\n"
    error = {"stage": "layout", "message": "no such side", "traceback": traceback}
    assert current.error_lines(error, tmp_path) == [
        "Error on screen: The part built, but its export layout did not. (ValueError: no such side)"
    ]


# --- show ---


def test_show_lists_the_layouts(lib: Path, capsys: pytest.CaptureFixture[str]) -> None:
    assert cli_main(["show", "lib/clamp", "--json"]) == 0
    assert json.loads(capsys.readouterr().out)["layouts"] == [
        {"key": "print_flat", "label": "3D print", "description": "On its strongest side.", "arrange": True},
        {"key": "mill_back", "label": "Mill, side 2", "description": "", "arrange": False},
    ]
    cli_main(["show", "lib/clamp"])
    listed = (
        "\nLayouts:\n  print_flat  3D print\n      On its strongest side.\n  mill_back  Mill, side 2  [not arranged]\n"
    )
    assert listed in capsys.readouterr().out

    _write_model(lib, "plain", _NO_LAYOUTS)
    cli_main(["show", "lib/plain"])
    assert "Layout" not in capsys.readouterr().out


@pytest.mark.parametrize(
    ("layout", "line"), [("mill_back", 'mill_back, "Mill, side 2"'), ("", "assembled"), ("gone", "gone")]
)
def test_show_current_says_which_layout_is_on_screen(
    lib: Path, open_clamp: Callable[..., None], capsys: pytest.CaptureFixture[str], layout: str, line: str
) -> None:
    open_clamp(layout=layout)
    assert cli_main(["show", "--current", "--json"]) == 0
    assert json.loads(capsys.readouterr().out)["current"]["layout"] == layout
    cli_main(["show", "--current"])
    assert f"\nLayout:         {line}\n" in capsys.readouterr().out


def test_show_current_leaves_layouts_out_for_a_model_without(
    lib: Path, open_clamp: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    _write_model(lib, "clamp", _NO_LAYOUTS)
    open_clamp()
    cli_main(["show", "--current", "--json"])
    assert "layout" not in json.loads(capsys.readouterr().out)["current"]


# --- preview and measure ---

DRAWING = ("preview", "measure")


@pytest.fixture
def made(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> list[tuple[float, bool]]:
    """How low the first part drawn or measured is, and whether it came with reference geometry."""
    from slidercad_cli import measure, render

    calls: list[tuple[float, bool]] = []

    def record(result: Any, reference: Any) -> None:
        [(_, shape, *_), *_] = tessellate.collect_named_parts(result, "model")
        calls.append((shape.min.Z, reference is not None))

    def tessellate_shapes(result: Any, _: str, *, preview_result: Any = None) -> Any:
        record(result, preview_result)
        return [], [geometry.Bounds((0.0, 0.0, 0.0), (1.0, 1.0, 1.0))]

    def measured(result: Any, reference: Any, meta: Any, *, layouts: Any, layout: Any, **_: Any) -> dict[str, Any]:
        record(result, reference)
        printable = geometry.belongs_on_bed(meta, layouts, layout)
        found = geometry.problems(geometry.describe(result, "model"), printable=printable)
        warnings = [{"code": code, "message": message} for code, message in found]
        return {"parts": [], "pairs": [], "warnings": warnings}

    monkeypatch.setattr(cli_preview, "tessellate_shapes", tessellate_shapes)
    monkeypatch.setattr(measure, "measure", measured)
    monkeypatch.setattr(render, "require_numpy", lambda: None)
    monkeypatch.setattr(render, "render_contact_sheet", lambda *_, **__: (None, 1.0))
    monkeypatch.setattr(render, "write_png", lambda *_: None)
    return calls


@pytest.mark.parametrize("command", DRAWING)
@pytest.mark.parametrize(
    ("arguments", "layout", "low", "warns"),
    [
        ([], None, 0.0, False),
        (["--layout", "assembled"], None, 0.0, False),
        (["--layout", "print_flat"], "print_flat", 0.0, False),
        (["--layout", "print_flat", "--with", "lift=2"], "print_flat", 2.0, True),
        (["--layout", "mill_back"], "mill_back", -7.0, False),
    ],
)
def test_drawing_and_measuring_a_layout(
    lib: Path,
    made: list[tuple[float, bool]],
    capsys: pytest.CaptureFixture[str],
    command: str,
    arguments: list[str],
    layout: str | None,
    low: float,
    warns: bool,
) -> None:
    assert cli_main([command, "lib/clamp", *arguments, "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    assert made == [(low, layout is None)]
    assert payload.get("layout") == layout
    # Only what is arranged for the bed has to be on it: the lug is below it when assembled.
    assert [w["code"] for w in payload["warnings"]] == (["off-the-bed"] if warns else [])


@pytest.mark.parametrize("command", DRAWING)
def test_current_draws_the_layout_on_screen(
    lib: Path,
    open_clamp: Callable[..., None],
    made: list[tuple[float, bool]],
    capsys: pytest.CaptureFixture[str],
    command: str,
) -> None:
    layouts = []
    for on_screen, asked in [("mill_back", []), ("", []), ("gone", []), ("mill_back", ["--layout", "assembled"])]:
        open_clamp(layout=on_screen)
        assert cli_main([command, "--current", "--json", *asked]) == 0
        layouts.append(json.loads(capsys.readouterr().out).get("layout"))
    assert layouts == ["mill_back", None, None, None]


def test_text_output_names_the_layout(
    lib: Path, made: list[tuple[float, bool]], capsys: pytest.CaptureFixture[str]
) -> None:
    cli_main(["preview", "lib/clamp", "--layout", "print_flat"])
    out = capsys.readouterr().out
    assert Path(out.splitlines()[0]).name == "clamp_print_flat.png"
    assert "\nlayout: print_flat (3D print)\n" in out


@pytest.mark.parametrize("command", [*DRAWING, "export"])
def test_an_unknown_or_failing_layout(
    lib: Path,
    made: list[tuple[float, bool]],
    written: dict[str, Any],
    capsys: pytest.CaptureFixture[str],
    command: str,
) -> None:
    assert cli_main([command, "lib/clamp", "--layout", "nope"]) == 2
    assert "--layout: Unknown export layout 'nope' (available: assembled, print_flat, mill_back)" in (
        capsys.readouterr().err
    )
    assert cli_main([command, "lib/clamp", "--layout", "mill_back", "--with", "side=9"]) == 1
    message, where, *_ = capsys.readouterr().err.splitlines()
    assert message.startswith("error: [base with side=9 / mill_back] ValueError: invalid literal")
    assert "in mill_back: " in where
    assert not made and not written


# --- export ---


@pytest.mark.parametrize(
    ("arguments", "files", "err"),
    [
        ([], {"clamp.stl": [0.0, 0.0]}, NOTE),
        (["--layout", "print_flat"], {"clamp.stl": [0.0, 0.0]}, ""),
        (["--layout", "mill_back"], {"clamp_mill_back.stl": [-7.0]}, ""),
        (["--layout", "assembled"], {"clamp_assembled.stl": [0.0, -5.0]}, ""),
        (["--layout", "assembled", "--part", "Lug"], {"clamp_assembled.stl": [-5.0]}, ""),
        (
            ["--layout", "assembled", "--separate"],
            {"clamp_assembled_jaw.stl": [0.0], "clamp_assembled_lug.stl": [-5.0]},
            "",
        ),
        (["--separate", "--part", "Lug", "--part", "Lug"], {"clamp_lug.stl": [0.0]}, NOTE),
        (["--layout", "mill_back", "--with", "side=1"], {"clamp_side_1_mill_back.stl": [-8.0]}, ""),
        (["--with", "side=1", "--separate", "--part", "Jaw"], {"clamp_side_1_jaw.stl": [0.0]}, NOTE),
        (
            ["--layout", "mill_back", "--all-presets"],
            {"clamp_mill_back.stl": [-7.0], "clamp_wide_mill_back.stl": [-7.0]},
            "",
        ),
    ],
)
def test_exporting_layouts_and_parts(
    lib: Path,
    written: dict[str, list[float]],
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
    arguments: list[str],
    files: dict[str, list[float]],
    err: str,
) -> None:
    out = tmp_path / "out"
    assert cli_main(["export", "lib/clamp", "--out", str(out), *arguments]) == 0
    printed = capsys.readouterr()
    assert (written, printed.err) == (files, err)
    assert printed.out.splitlines() == [str(out / name) for name in files]


def test_exporting_what_is_on_screen(
    lib: Path,
    open_clamp: Callable[..., None],
    written: dict[str, list[float]],
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
) -> None:
    found = []
    for on_screen in ("mill_back", "print_flat", "", "gone"):
        written.clear()
        open_clamp(layout=on_screen)
        assert cli_main(["export", "--current", "--out", str(tmp_path / "out")]) == 0
        found.append((list(written), capsys.readouterr().err))
    first = ["clamp.stl"]
    assert found == [(["clamp_mill_back.stl"], ""), (first, ""), (first, NOTE), (first, NOTE)]


def test_a_part_that_is_not_there(
    lib: Path, written: dict[str, list[float]], tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    for more in ([], ["--separate"]):
        assert cli_main(["export", "lib/clamp", "--part", "Nut", "--out", str(tmp_path / "out"), *more]) == 1
        assert "[base / print_flat] No part named 'Nut' (available: Jaw, Lug)" in capsys.readouterr().err
    assert not written


def test_a_model_without_layouts_is_exported_as_ever(
    lib: Path, written: dict[str, list[float]], tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    _write_model(lib, "plain", _NO_LAYOUTS)
    for more in ([], ["--separate"], ["--layout", "assembled"]):
        assert cli_main(["export", "lib/plain", "--out", str(tmp_path / "out"), *more]) == 0
    assert (list(written), capsys.readouterr().err) == (["plain.stl", "plain_jaw.stl", "plain_lug.stl"], "")
    assert cli_main(["export", "lib/plain", "--layout", "print_flat"]) == 2


# --- check ---


def _check(lib: Path, **options: Any) -> tuple[int, list[dict[str, Any]]]:
    code, report = check.run_check([lib / "clamp"], **options)
    return code, [c for f in report["files"] for c in f["checks"]]


def _found(checks: list[dict[str, Any]], *codes: str) -> list[tuple[str, str, str | None]]:
    return [(c["code"], c["key"], c.get("layout")) for c in checks if c["code"] in codes]


def test_check_runs_every_layout_of_every_preset(lib: Path) -> None:
    code, checks = _check(lib, strict=True)
    # The lug is below the bed when assembled, and all of it is when milled, neither of which is for printing.
    assert code == 0 and all(c["severity"] == "ok" for c in checks)
    assert _found(checks, "build", "layout") == [
        (code, key, layout)
        for key in ("base", "wide")
        for code, layout in [("build", None), ("layout", "print_flat"), ("layout", "mill_back")]
    ]
    [flat, *_] = [c for c in checks if c["code"] == "layout"]
    assert flat["message"].startswith("[base / print_flat] ") and flat["geometry"]["on_bed"]


def test_check_wants_only_what_is_for_the_bed_on_it(lib: Path) -> None:
    _, checks = _check(lib, settings=["lift=2"])
    assert _found(checks, "off-the-bed", "no-bed-contact") == [("off-the-bed", "base", "print_flat")]
    [warning] = [c for c in checks if c["severity"] == "warning"]
    assert warning["message"].startswith("[base with lift=2 / print_flat] the lowest point is 2.00 mm above")

    _write_model(lib, "clamp", _NO_LAYOUTS)
    _, checks = _check(lib)
    assert _found(checks, "off-the-bed", "layout") == [("off-the-bed", "base", None), ("off-the-bed", "wide", None)]

    _write_model(lib, "clamp", '__role__ = "component"\n' + _CLAMP)
    _, checks = _check(lib, settings=["lift=2"])
    assert _found(checks, "off-the-bed") == []


def test_check_reports_a_layout_that_fails(lib: Path, capsys: pytest.CaptureFixture[str]) -> None:
    source = _CLAMP.replace(
        '    return {"Jaw": Shape(p.width + p.kerf', '    return None\n    return {"Jaw": Shape(p.width'
    )
    source = source.replace("p.side > 8", "True")
    _write_model(lib, "clamp", source)
    code, checks = _check(lib)
    assert code == 1
    failed = [c for c in checks if c["severity"] == "error"]
    assert _found(failed, "layout-error") == [
        ("layout-error", key, layout) for key in ("base", "wide") for layout in ("print_flat", "mill_back")
    ]
    assert "'print_flat' returned no geometry" in failed[0]["message"]
    assert failed[1]["message"].startswith("[base / mill_back] ValueError: invalid literal")
    assert "in mill_back: " in failed[1]["details"][0]
    # The parts themselves are as good as before.
    assert len(_found(checks, "build")) == 2

    assert cli_main(["check", str(lib / "clamp")]) == 1
    assert "FAIL  [base, wide / mill_back] ValueError" in capsys.readouterr().out


def test_check_says_a_layout_has_no_valid_geometry(lib: Path) -> None:
    broken = "    built = Shape(p.width)\n    built.is_valid = False\n    return built\n"
    _write_model(lib, "clamp", _CLAMP.replace("    return Shape(p.width, low=-7.0 - p.side)\n", broken))
    code, checks = _check(lib, settings=["side=1"])
    assert (code, _found(checks, "layout-error")) == (1, [("layout-error", "base", "mill_back")])


# --- check --sliders ---


def _tried(lib: Path, **options: Any) -> dict[str, str]:
    _, checks = _check(lib, with_sliders=True, preset="base", **options)
    return {" ".join(c["with"]): c["code"] for c in checks if "with" in c}


def test_moving_a_slider_runs_the_layouts_too(lib: Path) -> None:
    # `kerf` changes only a layout, which is not nothing. Assembled and milled, it is off the bed all along.
    assert _tried(lib) == {
        "lift=3.0": "slider-refused",
        "split=2": "slider-splits-part",
        "side=9.0": "slider-build-error",
    }


def test_only_an_arranged_layout_can_be_lifted_off_the_bed(lib: Path) -> None:
    source = _CLAMP.replace("p.lift > 2.5", "False").replace("p.side > 8", "False")
    # Now the parts are all on the bed to start with, and `side` takes them off it, except when printed.
    source = source.replace('"Lug": Shape(3.0, low=-5.0)', '"Lug": Shape(3.0, low=-p.side)').replace("-7.0 - p", "-p")
    _write_model(lib, "clamp", source)
    _, checks = _check(lib, with_sliders=True, preset="base")
    [lifted] = [c for c in checks if c["code"] == "slider-off-the-bed"]
    assert lifted["message"].startswith("[lift=3.0] export layout 'print_flat': the lowest point is 3.00 mm above")


def test_a_layout_that_ignores_a_control_leaves_it_without_effect(lib: Path) -> None:
    _write_model(lib, "clamp", _CLAMP.replace("p.width + p.kerf + p.split", "p.width"))
    assert _tried(lib, only_paths=["kerf"]) == {"kerf=1.0": "slider-no-effect"}


def test_what_preset_checks_laid_out_is_not_built_again(lib: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    runs: list[str] = []
    apply_layout = WorkerState.apply_layout

    def counted(self: WorkerState, model_id: str, key: str, *args: Any) -> Any:
        runs.append(key)
        return apply_layout(self, model_id, key, *args)

    monkeypatch.setattr(WorkerState, "apply_layout", counted)
    _tried(lib, only_paths=["kerf"])
    assert runs == ["print_flat", "mill_back"] * 2  # Base, and kerf at its other end


def test_controls_are_not_tried_where_a_layout_already_fails(lib: Path) -> None:
    _write_model(lib, "clamp", _CLAMP.replace("p.side > 8", "True"))
    _, checks = _check(lib, with_sliders=True)
    assert not [c for c in checks if c["code"].startswith("slider")]
    assert len(_found(checks, "layout-error")) == 2


# --- With real shapes ---


@pytest.mark.cad
def test_real_layouts_end_to_end(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    cad_warmup.wait()
    source = """
from dataclasses import dataclass
from build123d import Box, Pos, Rot, Sphere
from slidercad import export_layout, param

@dataclass
class HookParams:
    length: float = param(20.0, min=10.0, max=30.0)
    kerf: float = param(0.1, min=0.0, max=0.5)

def create(p: HookParams):
    return {"Hook": Pos(0, 0, 40) * Box(4, 6, p.length), "Lug": Pos(0, 0, 60) * Box(8, 8, 4)}

@export_layout("3D print")
def print_flat(parts, p):
    return {"Hook": Rot(90, 0, 0) * parts["Hook"], "Lug": parts["Lug"]}

@export_layout("Laser", arrange=False)
def laser(parts, p):
    return Pos(0, 0, 5) * Box(p.length + p.kerf, 4, 1)

@export_layout("On a ball")
def ball(parts):
    return Sphere(3)
"""
    _write_model(tmp_path, "hook", source)
    code, report = check.run_check([tmp_path], with_sliders=True)
    checks = [c for f in report["files"] for c in f["checks"]]
    assert code == 0
    assert [(c["code"], c.get("layout")) for c in checks if c["severity"] != "ok"] == [("no-bed-contact", "ball")]

    path = str(tmp_path / "hook" / "hook.py")
    assert cli_main(["measure", path, "--layout", "print_flat", "--json"]) == 0
    measured = json.loads(capsys.readouterr().out)
    assert (measured["layout"], measured["warnings"], measured["totals"]["on_bed"]) == ("print_flat", [], True)
    # 4 and 8 mm of parts with 8 between them.
    assert measured["totals"]["bounds"]["size"] == [20.0, 20.0, 6.0]
    assert [pair["distance"] for pair in measured["pairs"]] == [8.0]
    cli_main(["measure", path, "--json"])
    assembled = json.loads(capsys.readouterr().out)
    assert "layout" not in assembled and assembled["warnings"] == []

    out = tmp_path / "out"
    assert cli_main(["export", path, "--separate", "--format", "3mf", "--out", str(out)]) == 0
    assert sorted(file.name for file in out.iterdir()) == ["hook_hook.3mf", "hook_lug.3mf"]
