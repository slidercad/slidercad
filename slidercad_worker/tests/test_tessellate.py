"""Where collect_named_parts puts the parts of a Compound that was moved as a whole. Needs no build123d."""

from __future__ import annotations

import copy
from dataclasses import dataclass
from typing import Any

import pytest

from slidercad_worker.tessellate import CapturedShape, collect_named_parts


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
            del out.label, out.color
        return out


class _Empty(_Shape):
    @property
    def location(self) -> _Location:
        raise ValueError("An empty Compound has no location")

    @location.setter
    def location(self, value: _Location) -> None:
        pass

    def moved(self, loc: _Location) -> _Shape:
        return self


MOVE = _Location(x=100)
TURN = _Location(turns=1)


def _places(result: Any, **options: Any) -> dict[str, tuple[int, int, int]]:
    parts = collect_named_parts(result, "Model", **options)
    return {name: (s.location.x, s.location.y, s.location.turns) for name, s, *_ in parts}


def _pair(at: _Location | None = None) -> _Shape:
    return _Shape(children=(_Shape("a"), _Shape("b", at=_Location(x=20))), at=at)


def test_the_parts_of_a_moved_compound_move_with_it() -> None:
    expected = {"a": (100, 0, 0), "b": (120, 0, 0)}

    assert _places(_pair(MOVE)) == expected
    assert _places(_pair(MOVE), is_reference=True) == expected
    assert _places(CapturedShape(_pair(MOVE), label="Shown")) == expected
    for nested in ({"Assembly": _pair(MOVE)}, [_pair(MOVE)], ([{"Assembly": _pair(MOVE)}],)):
        assert _places(nested) == expected
    assert _places(_pair()) == {"a": (0, 0, 0), "b": (20, 0, 0)}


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
    compound = _Shape(children=(_Shape("inner", children=(_Shape("box"),), at=inner),), at=outer)

    assert _places(compound) == {"box": place}


def test_one_compounds_move_does_not_reach_its_neighbours() -> None:
    assert _places([_pair(MOVE), _Shape("c", at=_Location(y=5))]) == {
        "a": (100, 0, 0),
        "b": (120, 0, 0),
        "c": (0, 5, 0),
    }


@pytest.mark.parametrize("forgets", [False, True])
def test_moved_parts_keep_their_labels_and_colours(forgets: bool) -> None:
    red, blue, green = "#ff0000", "#0000ff", "#00ff00"
    children = (_Shape("own", red, forgets=forgets), _Shape("inherits", forgets=forgets))
    compound = _Shape(children=children, color=blue, at=MOVE)

    parts = collect_named_parts(compound, "Model")
    assert [(name, colour) for name, _, colour, *_ in parts] == [("own", red), ("inherits", blue)]
    assert [shape.label for _, shape, *_ in parts] == ["own", "inherits"]
    assert parts[0][1].color == red

    shown = collect_named_parts(CapturedShape(compound, color=green), "Model")
    assert [colour for _, _, colour, *_ in shown] == [red, green]


def test_the_models_own_shapes_are_left_as_they_were() -> None:
    box = _Shape("box", at=_Location(x=1))
    inner = _Shape("inner", children=(box,), at=TURN)
    outer = _Shape("outer", children=(inner,), at=MOVE)

    assert _places(outer) == _places(outer) == {"box": (100, 1, 1)}
    assert (box.location, inner.location, outer.location) == (_Location(x=1), TURN, MOVE)
    assert (outer.children, inner.children) == ((inner,), (box,))


def test_an_empty_compound_has_no_location_to_pass_on() -> None:
    names = [name for name, *_ in collect_named_parts(_Shape(children=(_Empty("none"), _Shape("a")), at=MOVE), "M")]
    assert names == ["none", "a"]
    assert _places(_Empty(children=(_Shape("a"),))) == {"a": (0, 0, 0)}
