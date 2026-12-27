"""Where the viewer shows the parts of a Compound that was moved as a whole. Needs no build123d."""

from __future__ import annotations

import copy
from dataclasses import dataclass
from types import SimpleNamespace
from typing import Any

import pytest
from slidercad.runner import _flatten_viewer_items, _shape_location


@dataclass(frozen=True)
class _Location:
    """Quarter turns about Z, then a move: enough for the order of two of them to matter."""

    x: int = 0
    y: int = 0
    turns: int = 0

    def __mul__(self, inner: _Location) -> _Location:
        x, y = inner.x, inner.y
        for _ in range(self.turns % 4):
            x, y = -y, x
        return _Location(self.x + x, self.y + y, (self.turns + inner.turns) % 4)


class _Shape:
    """A shape whose moved copy carries its label and colour, unless it `forgets` them."""

    def __init__(
        self,
        label: str = "",
        color: Any = None,
        children: tuple[Any, ...] = (),
        at: _Location | None = None,
        forgets: bool = False,
    ) -> None:
        self.label, self.color, self.children, self.forgets = label, color, children, forgets
        self.location = at or _Location()

    def moved(self, loc: _Location) -> _Shape:
        out = copy.copy(self)
        out.location = loc * self.location
        if self.forgets:
            out.label, out.color = "", None
        return out


MOVE = _Location(x=100)
TURN = _Location(turns=1)


def _places(*objs: Any) -> list[tuple[int, int, int]]:
    items, _, _ = _flatten_viewer_items(*objs)
    return [(item.location.x, item.location.y, item.location.turns) for item in items]


def _pair(at: _Location | None = None) -> _Shape:
    return _Shape(children=(_Shape("a"), _Shape("b", at=_Location(x=20))), at=at)


def test_the_parts_of_a_moved_compound_move_with_it() -> None:
    expected = [(100, 0, 0), (120, 0, 0)]

    for shown in (_pair(MOVE), [_pair(MOVE)], {"Assembly": _pair(MOVE)}, ({"Assembly": [_pair(MOVE)]},)):
        assert _places(shown) == expected
    assert _places(_pair(MOVE), _Shape("c")) == [*expected, (0, 0, 0)]
    assert _places(_pair()) == [(0, 0, 0), (20, 0, 0)]


@pytest.mark.parametrize(
    ("outer", "inner", "place"),
    [
        (TURN, _Location(x=10), (0, 10, 1)),
        (_Location(x=10), TURN, (10, 0, 1)),
        (None, _Location(x=10), (10, 0, 0)),
        (TURN, None, (0, 0, 1)),
    ],
)
def test_nested_moves_apply_from_the_outside_in(
    outer: _Location | None, inner: _Location | None, place: tuple[int, int, int]
) -> None:
    assert _places(_Shape(children=(_Shape(children=(_Shape("box"),), at=inner),), at=outer)) == [place]


@pytest.mark.parametrize("forgets", [False, True])
def test_moved_parts_keep_their_labels_and_colours(forgets: bool) -> None:
    children = (_Shape("own", "red", forgets=forgets), _Shape("inherits", forgets=forgets))
    compound = _Shape(children=children, color="blue", at=MOVE)

    items, names, colors = _flatten_viewer_items(compound)
    assert ([item.label for item in items], names, colors) == (["own", "inherits"], None, ["red", "blue"])
    assert items[0].color == "red"

    _, names, _ = _flatten_viewer_items({"Assembly": compound})
    assert names == ["Assembly", "Assembly"]


def test_the_models_own_shapes_are_left_as_they_were() -> None:
    box = _Shape("box", at=_Location(x=1))
    inner = _Shape(children=(box,), at=TURN)
    outer = _Shape(children=(inner,), at=MOVE)

    assert _places(outer) == _places(outer) == [(100, 1, 1)]
    assert (box.location, inner.location, outer.location) == (_Location(x=1), TURN, MOVE)
    assert (outer.children, inner.children) == ((inner,), (box,))
    # What has not moved is shown as it is, not copied.
    assert _flatten_viewer_items(box)[0] == [box]


def test_only_a_shape_that_has_moved_has_a_location() -> None:
    def located(*, identity: bool) -> SimpleNamespace:
        return SimpleNamespace(location=SimpleNamespace(wrapped=SimpleNamespace(IsIdentity=lambda: identity)))

    class _Unplaced:
        @property
        def location(self) -> None:
            raise ValueError("Can't find the location of an empty shape")

    moved = located(identity=False)
    assert _shape_location(moved) is moved.location
    for unmoved in (located(identity=True), object(), _Unplaced(), SimpleNamespace(is_empty=True, location=MOVE)):
        assert _shape_location(unmoved) is None
