"""A Compound moved as a whole is drawn, measured and exported where it was moved to."""

from __future__ import annotations

from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest
from slidercad.runner import _flatten_viewer_items

from slidercad_cli import geometry
from slidercad_cli.measure import measure
from slidercad_worker import cad_warmup, export, tessellate

pytestmark = pytest.mark.cad

Corners = tuple[float, ...]


def _corners(shape: Any) -> Corners:
    bounds = geometry.shape_bounds(shape)
    assert bounds is not None
    return (*bounds.low, *bounds.high)


def _around(shapes: list[Any]) -> Corners:
    bounds = geometry.Bounds.around(b for b in map(geometry.shape_bounds, shapes) if b is not None)
    return (*bounds.low, *bounds.high)


def _collected(result: Any) -> list[Any]:
    return [shape for _, shape, *_ in tessellate.collect_named_parts(result, "Model")]


def _pair() -> Any:
    """Two boxes on the bed, of sizes that no quarter turn or swap leaves looking the same."""
    from build123d import Box, Color, Compound, Pos

    a, b = Pos(0, 0, 5) * Box(10, 20, 10), Pos(30, 0, 5) * Box(4, 6, 10)
    a.label, b.label = "a", "b"
    a.color = Color(1, 0, 0)
    return Compound(children=[a, b])


def _moved_whole() -> dict[str, Any]:
    from build123d import Axis, Compound, Pos, Rot

    located = _pair()
    located.locate(Pos(100, 0, 1))
    shifted = _pair()
    shifted.move(Pos(100, 0, 1))
    turn, shift = Rot(0, 0, 90), Pos(100, 0, 1)
    return {
        "Pos": shift * _pair(),
        "Rot": turn * _pair(),
        "translate": _pair().translate((100, 0, 1)),
        "rotate": _pair().rotate(Axis.Z, 90),
        "locate": located,
        "move": shifted,
        "moved": _pair().moved(shift),
        "Pos of Rot": shift * Compound(children=[turn * _pair()]),
        "Rot of Pos": turn * Compound(children=[shift * _pair()]),
        "moved inside unmoved": Compound(children=[shift * _pair()]),
        "unmoved inside moved": turn * Compound(children=[_pair()]),
        "three deep": shift * Compound(children=[turn * Compound(children=[shift * _pair()])]),
    }


def test_its_parts_are_where_the_whole_is() -> None:
    for how, moved in _moved_whole().items():
        whole = pytest.approx(_corners(moved), abs=1e-4)
        vertices = sorted((round(v.X, 4), round(v.Y, 4), round(v.Z, 4)) for v in moved.vertices())
        for parts in (_collected(moved), _collected({"Assembly": [moved]}), _flatten_viewer_items(moved)[0]):
            assert _around(parts) == whole, how
            found = sorted((round(v.X, 4), round(v.Y, 4), round(v.Z, 4)) for part in parts for v in part.vertices())
            assert found == [pytest.approx(vertex, abs=1e-3) for vertex in vertices], how


def test_a_move_inside_a_turn_is_turned() -> None:
    from build123d import Box, Compound, Pos, Rot

    box = Box(2, 2, 2)
    [part] = _collected(Rot(0, 0, 90) * Compound(children=[Pos(10, 0, 0) * Compound(children=[box])]))
    assert _corners(part) == pytest.approx((-1, 9, -1, 1, 11, 1), abs=1e-4)


def test_it_is_measured_where_it_is() -> None:
    from build123d import Pos

    moved = Pos(100, 0, 1) * _pair()
    expected = pytest.approx((95, -10, 1, 132, 10, 11), abs=1e-4)

    built = geometry.describe(moved, "Model")
    assert (*built.bounds.low, *built.bounds.high) == expected
    assert not built.is_on_bed
    assert [code for code, _ in geometry.problems(built, printable=True)] == ["off-the-bed"]
    assert not geometry.same_shape(geometry.fingerprint(moved, "Model"), geometry.fingerprint(_pair(), "Model"))

    measured = measure(moved, moved, {"name": "Model"})
    assert measured["totals"]["bounds"] == {"size": [37, 20, 10], "min": [95, -10, 1], "max": [132, 10, 11]}
    assert measured["totals"]["on_bed"] is False
    assert [part["center_of_mass"] for part in measured["parts"]] == [[100, 0, 6], [130, 0, 6]]
    # As its own reference geometry, each part is in the same place as itself.
    [same, *_] = [pair for pair in measured["pairs"] if pair["kind"] == "part-reference"]
    assert same["intersection_volume"] == pytest.approx(2000)


def test_it_is_drawn_where_it_is() -> None:
    pytest.importorskip("ocp_tessellate")
    cad_warmup.wait()

    for how, moved in _moved_whole().items():
        shapes, bbox, _ = tessellate.tessellate_result(moved, "Model", cache_prefix=f"moved:{how}")
        drawn = tuple(bbox[key] for key in ("xmin", "ymin", "zmin", "xmax", "ymax", "zmax"))
        assert drawn == pytest.approx(_corners(moved), abs=1e-3), how
        assert [part["name"] for part in shapes["parts"]] == ["a", "b"]


def _read_step(path: Path) -> list[Any]:
    from build123d import import_step

    return [import_step(str(path))]


def _read_stl(path: Path) -> list[Any]:
    from build123d import Mesher

    return Mesher().read(str(path))


@pytest.mark.parametrize(("fmt", "read"), [("step", _read_step), ("stl", _read_stl), ("3mf", _read_stl)])
def test_it_is_exported_where_it_is(fmt: str, read: Callable[[Path], list[Any]], tmp_path: Path) -> None:
    moves = _moved_whole()
    for how in ("Pos", "Rot", "Rot of Pos"):
        moved = moves[how]
        whole = pytest.approx(_corners(moved), abs=1e-3)
        for kind, result in {"direct": moved, "dict": {"Assembly": moved}, "list": [moved]}.items():
            path = tmp_path / f"{how.replace(' ', '_')}_{kind}.{fmt}"
            export.export_shape_to_file(result, fmt, path)
            assert _around(read(path)) == whole, (how, kind)


def test_parts_keep_their_labels_and_colours() -> None:
    from build123d import Color, Pos

    moved = Pos(100, 0, 1) * _pair()
    moved.color = Color(0, 0, 1)

    parts = tessellate.collect_named_parts(moved, "Model")
    assert [(name, shape.label, colour) for name, shape, colour, *_ in parts] == [
        ("a", "a", "#ff0000"),
        ("b", "b", "#0000ff"),
    ]
    items, names, colors = _flatten_viewer_items({"Assembly": moved})
    assert ([item.label for item in items], names) == (["a", "b"], ["Assembly", "Assembly"])
    assert [tuple(color)[:3] for color in colors] == [(1, 0, 0), (0, 0, 1)]


@pytest.mark.parametrize("is_moved", [True, False])
def test_the_models_own_shapes_are_left_as_they_were(is_moved: bool, tmp_path: Path) -> None:
    from build123d import Compound, Pos

    inner = Pos(0, 5, 0) * _pair() if is_moved else _pair()
    outer = Compound(children=[inner])
    if is_moved:
        outer.locate(Pos(100, 0, 1))
    shapes = [outer, inner, *inner.children]
    inner.children[1].label = ""

    def state() -> list[Any]:
        return [(s.label, s.parent, tuple(s.children), _corners(s), tuple(s.location.position)) for s in shapes]

    before = state()
    _collected(outer)
    _flatten_viewer_items(outer)
    # Exporting puts the parts in a Compound of its own. A second export must still find them in the model's.
    for name in ("first", "second"):
        export.export_shape_to_file({"Assembly": outer}, "step", tmp_path / f"{name}.step")
        assert _around(_read_step(tmp_path / f"{name}.step")) == pytest.approx(_corners(outer), abs=1e-3)
    assert state() == before


def test_an_empty_compound_among_the_parts_does_no_harm() -> None:
    from build123d import Box, Compound, Pos

    assert len(_collected([Compound(), Pos(100, 0, 0) * _pair()])) == 3
    assert len(_flatten_viewer_items(Compound(), Pos(100, 0, 0) * _pair())[0]) == 3

    try:
        moved = Pos(100, 0, 0) * Compound(children=[Box(2, 2, 2), Compound()])
    except AssertionError:  # build123d 0.12 cannot put an empty Compound in another.
        return
    box, _ = _collected(moved)
    assert _corners(box) == pytest.approx((99, -1, -1, 101, 1, 1), abs=1e-4)
    assert len(_flatten_viewer_items(moved)[0]) == 2
