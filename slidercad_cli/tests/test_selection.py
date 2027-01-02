"""`show --current` reporting of selected viewport faces and edges."""

from __future__ import annotations

import json
from collections.abc import Callable
from typing import Any

import pytest

from slidercad_cli.__main__ import main as cli_main

from .conftest import Library, on_screen

PICKS = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}


def _show_current(
    open_in_app: Callable[..., None],
    capsys: pytest.CaptureFixture[str],
    selection: list[dict[str, Any]] | None = None,
) -> tuple[str, dict[str, Any]]:
    state: dict[str, Any] = {"model": "lib/box", "preset": "big", "params": on_screen(), "component_presets": PICKS}
    if selection is not None:
        state["selection"] = selection
    open_in_app(**state)

    capsys.readouterr()
    assert cli_main(["show", "--current"]) == 0
    text = capsys.readouterr().out

    assert cli_main(["show", "--current", "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    return text, payload


def test_show_current_omits_selection_when_empty(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    text, payload = _show_current(open_in_app, capsys)
    assert "Selected in viewport:" not in text
    assert "selection" not in payload["current"]

    text_empty, payload_empty = _show_current(open_in_app, capsys, selection=[])
    assert "Selected in viewport:" not in text_empty
    assert "selection" not in payload_empty["current"]


def test_show_current_planar_face(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    face = {
        "part": "Bracket",
        "part_id": "/Bracket/Bracket",
        "kind": "face",
        "index": 4,
        "geometry": "plane",
        "area": 480.0,
        "center": [0.0, 12.0, 20.0],
        "normal": [0.0, 0.0, 1.0],
        "bounds": {"min": [-12.0, 0.0, 20.0], "max": [12.0, 24.0, 20.0], "size": [24.0, 24.0, 0.0]},
    }
    text, payload = _show_current(open_in_app, capsys, selection=[face])
    assert payload["current"]["selection"] == [face]
    assert 'Selected in viewport:\n  face #4 on "Bracket" — planar face, area 480 mm²' in text
    assert "    center (0, 12, 20) mm, normal (0, 0, 1)" in text
    assert "    bounds X -12 to 12 (24 mm), Y 0 to 24 (24 mm), Z 20 to 20 (0 mm)" in text


def test_show_current_cylindrical_concave_hole(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    hole = {
        "part": "Bracket",
        "part_id": "/Bracket/Bracket",
        "kind": "face",
        "index": 7,
        "geometry": "cylinder",
        "curvature": "concave",
        "radius": 2.1,
        "diameter": 4.2,
        "arc_degrees": 360.0,
        "area": 131.9469,
        "center": [10.0, 0.0, 5.0],
        "axis": [0.0, 0.0, 1.0],
        "bounds": {"min": [7.9, -2.1, 0.0], "max": [12.1, 2.1, 10.0], "size": [4.2, 4.2, 10.0]},
    }
    text, payload = _show_current(open_in_app, capsys, selection=[hole])
    assert payload["current"]["selection"] == [hole]
    assert (
        'face #7 on "Bracket" — concave cylindrical face, diameter 4.2 mm (radius 2.1 mm), arc 360°, area 131.95 mm²'
        in text
    )
    assert "    center (10, 0, 5) mm, axis (0, 0, 1)" in text


def test_show_current_cone_has_the_diameter_of_both_ends(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    cone = {"part": "Bracket", "part_id": "/Bracket/Bracket", "kind": "face", "index": 8, "geometry": "cone"}
    sizes = {"min_diameter": 4.0, "max_diameter": 8.0, "area": 84.3}
    text, _ = _show_current(open_in_app, capsys, selection=[cone | sizes])
    assert 'face #8 on "Bracket" — conical face, diameter 4 to 8 mm, area 84.3 mm²' in text


def test_show_current_circular_and_line_edges(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    circle_edge = {
        "part": "Bracket",
        "part_id": "/Bracket/Bracket",
        "kind": "edge",
        "index": 12,
        "geometry": "circle",
        "radius": 2.1,
        "diameter": 4.2,
        "arc_degrees": 360.0,
        "length": 13.1947,
        "center": [10.0, 0.0, 10.0],
        "axis": [0.0, 0.0, 1.0],
    }
    line_edge = {
        "part": "Bracket",
        "part_id": "/Bracket/Bracket",
        "kind": "edge",
        "index": 3,
        "geometry": "line",
        "length": 40.0,
        "center": [0.0, 12.0, 20.0],
        "direction": [1.0, 0.0, 0.0],
        "start": [-20.0, 12.0, 20.0],
        "end": [20.0, 12.0, 20.0],
    }
    text, payload = _show_current(open_in_app, capsys, selection=[circle_edge, line_edge])
    assert payload["current"]["selection"] == [circle_edge, line_edge]
    assert 'edge #12 on "Bracket" — circular edge, diameter 4.2 mm (radius 2.1 mm), arc 360°, length 13.19 mm' in text
    assert 'edge #3 on "Bracket" — line edge, length 40 mm' in text
    assert "    center (0, 12, 20) mm, direction (1, 0, 0)" in text
    assert "    start (-20, 12, 20) to end (20, 12, 20) mm" in text


def test_show_current_reference_part_face(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    ref_face = {
        "part": "Extrusion",
        "part_id": "/Bracket/Extrusion",
        "reference": True,
        "kind": "face",
        "index": 1,
        "geometry": "plane",
        "area": 800.0,
        "center": [0.0, 0.0, -10.0],
        "normal": [0.0, 0.0, 1.0],
    }
    text, payload = _show_current(open_in_app, capsys, selection=[ref_face])
    assert payload["current"]["selection"] == [ref_face]
    assert 'face #1 on "Extrusion" (reference) — planar face, area 800 mm²' in text
