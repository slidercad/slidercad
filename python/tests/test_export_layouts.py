# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""@export_layout, and what is done with the parts that a layout is given and returns."""

from __future__ import annotations

import copy
import importlib.util
import subprocess
import sys
import types
from collections.abc import Callable
from pathlib import Path
from typing import Any, NamedTuple

import pytest
from slidercad import export_layout, main
from slidercad._shapes import CapturedShape, _bake_compound_locations
from slidercad.layouts import (
    LayoutSpec,
    arrange_items,
    collect_items,
    copy_parts,
    discover_layouts,
    find_layout,
    is_namedtuple,
    layout_filename_stem,
    run_layout,
)
from slidercad.runner import _flatten_viewer_items


class _Shape:
    def __init__(self, label: str = "", color: Any = None, children: tuple[Any, ...] = ()) -> None:
        self.label, self.color, self.children = label, color, children


class _Clamp(NamedTuple):
    jaw: Any
    screw: Any


_Load = Callable[..., types.ModuleType]


@pytest.fixture
def load(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> _Load:
    """Import a file with this source, as SliderCAD and Python do a model."""

    def load(source: str, name: str = "peg") -> types.ModuleType:
        path = tmp_path / f"{name}.py"
        path.write_text(source, encoding="utf-8")
        spec = importlib.util.spec_from_file_location(name, path)
        assert spec is not None and spec.loader is not None
        module = importlib.util.module_from_spec(spec)
        monkeypatch.setitem(sys.modules, name, module)
        # Not from bytecode, which a second source of the same length and time would share.
        monkeypatch.setattr(sys, "dont_write_bytecode", True)
        spec.loader.exec_module(module)
        return module

    return load


def _spec(function: Callable[..., Any]) -> LayoutSpec:
    [spec] = discover_layouts({"__name__": function.__module__, "it": function}, has_params=True)
    return spec


# --- The decorator ---


def test_it_records_the_layout_and_returns_the_function_itself() -> None:
    def print_flat(parts, params):
        """Both on their strongest side.

        Without supports.
        """
        return [parts, params]

    marked = export_layout("  3D print ")(print_flat)
    assert marked is print_flat
    assert marked("parts", "params") == ["parts", "params"]
    spec = _spec(marked)
    assert (spec.key, spec.label, spec.description) == ("print_flat", "3D print", "Both on their strongest side.")
    assert (spec.arrange, spec.takes_params, spec.requires_params) == (True, True, True)

    @export_layout("Mill", arrange=False)
    def mill(parts): ...

    assert (_spec(mill).arrange, _spec(mill).description) == (False, "")


@pytest.mark.parametrize(
    ("label", "options", "error"),
    [
        ("", {}, ValueError),
        (" \t", {}, ValueError),
        (None, {}, TypeError),
        (lambda parts: parts, {}, TypeError),  # @export_layout without a label
        ("Print", {"arrange": 1}, TypeError),
        ("Print", {"arrange": None}, TypeError),
    ],
)
def test_a_label_or_arrange_that_makes_no_sense_is_refused(label: Any, options: dict[str, Any], error: type) -> None:
    with pytest.raises(error):
        export_layout(label, **options)


def test_the_name_of_the_assembled_parts_is_taken() -> None:
    def assembled(parts): ...

    with pytest.raises(ValueError, match="assembled"):
        export_layout("Mine")(assembled)
    with pytest.raises(TypeError, match="goes on a function"):
        export_layout("Mine")(3)  # type: ignore[type-var]


@pytest.mark.parametrize(
    ("signature", "takes", "requires"),
    [
        ("parts", False, False),
        ("parts, /", False, False),
        ("parts, params", True, True),
        ("parts, params=None", True, False),
        ("parts, params, turn=90", True, True),
        ("parts, *, turn=90", False, False),
        ("parts, **options", False, False),
        ("parts, *rest", True, False),
        ("*args", True, False),
    ],
)
def test_signatures_that_can_be_called(load: _Load, signature: str, takes: bool, requires: bool) -> None:
    spec = _spec(export_layout("Flat")(load(f"def flat({signature}): ...").flat))
    assert (spec.takes_params, spec.requires_params) == (takes, requires)


@pytest.mark.parametrize("signature", ["", "*, parts", "**options", "parts, params, turn", "parts, *, turn"])
def test_signatures_that_cannot_be_called(load: _Load, signature: str) -> None:
    flat = load(f"def flat({signature}): ...").flat
    with pytest.raises(ValueError, match=r"'flat'.*def flat\(parts\)"):
        export_layout("Flat")(flat)


def test_type_hints_for_type_checkers_only_do_no_harm(load: _Load) -> None:
    source = (
        "from typing import TYPE_CHECKING\n"
        "from slidercad import export_layout\n"
        "if TYPE_CHECKING:\n    from build123d import Part\n"
        "@export_layout('Flat')\n"
        "def flat(parts: {0}, params: {0} = None) -> {0}: ...\n"
    )
    assert _spec(load(source.format("'Part'")).flat).takes_params
    if sys.version_info >= (3, 14):  # older versions evaluate annotations at definition
        assert _spec(load(source.format("Part")).flat).takes_params


def test_importing_the_package_needs_only_the_standard_library() -> None:
    code = (
        "import sys\nfrom slidercad import export_layout\n"
        "print({'build123d', 'OCP', 'numpy'} & {name.partition('.')[0] for name in sys.modules})"
    )
    package = Path(__file__).resolve().parents[1]
    done = subprocess.run([sys.executable, "-c", code], cwd=package, capture_output=True, text=True, check=False)
    assert (done.returncode, done.stdout) == (0, "set()\n"), done.stderr


# --- Finding a model's layouts ---


_IMPORT = "from slidercad import export_layout\n"


def test_a_model_has_the_layouts_it_defines_in_order(load: _Load) -> None:
    load(_IMPORT + "@export_layout('Theirs')\ndef theirs(parts): ...\n", "component")
    model = load(
        _IMPORT + "import functools\n"
        "from component import theirs\n"
        "@export_layout('B')\ndef second(parts): ...\n"
        "@export_layout('A')\ndef first(parts): ...\n"
        "alias = second\n"
        "@functools.lru_cache\n@export_layout('C')\ndef third(parts): return 'cached'\n"
        "class Odd:\n"
        "    def __getattr__(self, name): return 1\n"
        "    def __call__(self): ...\n"
        "odd = Odd()\n"
    )
    layouts = discover_layouts(vars(model), has_params=False)
    assert [layout.key for layout in layouts] == ["second", "first", "third"]
    # A decorator on top of @export_layout runs too.
    assert layouts[2].function is model.third


def test_layouts_that_cannot_be_told_apart_or_called_are_refused(load: _Load) -> None:
    twice = load(
        _IMPORT + "def make(label):\n    @export_layout(label)\n    def flat(parts): ...\n    return flat\n"
        "one, other = make('One'), make('Other')\n"
    )
    with pytest.raises(ValueError, match="Two export layouts are called 'flat'"):
        discover_layouts(vars(twice), has_params=True)
    needs = vars(load(_IMPORT + "@export_layout('Flat')\ndef flat(parts, params): ...\n"))
    assert discover_layouts(needs, has_params=True)
    with pytest.raises(ValueError, match="no params class"):
        discover_layouts(needs, has_params=False)


def test_finding_and_naming_a_layout(load: _Load) -> None:
    source = "@export_layout('A')\ndef flat(parts): ...\n@export_layout('B')\ndef mill(parts): ...\n"
    layouts = discover_layouts(vars(load(_IMPORT + source)), has_params=False)
    flat, mill = layouts
    assert find_layout(layouts, "") is find_layout(layouts, "assembled") is find_layout([], "") is None
    assert find_layout(layouts, "mill") is mill
    with pytest.raises(ValueError, match="'nope'.*assembled, flat, mill"):
        find_layout(layouts, "nope")
    stems = [layout_filename_stem("box", layouts, layout) for layout in (flat, mill, None)]
    assert stems == ["box", "box_mill", "box_assembled"]
    assert layout_filename_stem("box", [], None) == "box"


# --- Copying and naming parts ---


def test_copied_parts_leave_the_originals_alone() -> None:
    a, b = _Shape("a"), _Shape("b")
    parts = {"one": a, "more": [b, (a, None)], "clamp": _Clamp(a, b)}
    copied = copy_parts(parts)

    assert isinstance(copied["more"][1], tuple) and copied["more"][1][1] is None
    assert type(copied["clamp"]) is _Clamp
    assert copied["one"] is not a and copied["clamp"].jaw is not copied["one"]
    copied["one"].label = "changed"
    copied["more"].append(3)
    del copied["clamp"]
    assert (a.label, len(parts["more"]), list(parts)) == ("a", 2, ["one", "more", "clamp"])


def test_copying_never_copies_the_geometry() -> None:
    class Shape:
        def __copy__(self) -> str:
            return "copied"

        def __deepcopy__(self, memo: Any) -> None:
            raise AssertionError("deepcopy is slow")

    assert copy_parts([Shape(), {"a": Shape()}]) == ["copied", {"a": "copied"}]
    assert copy_parts(None) is None


def test_what_is_a_namedtuple() -> None:
    assert is_namedtuple(_Clamp(1, 2))
    assert not any(map(is_namedtuple, [(1, 2), [1], {"_fields": ()}, _Shape()]))


def test_containers_hold_separate_items_and_shapes_are_whole() -> None:
    a, b, whole = _Shape("a"), _Shape(), _Shape("Chain", children=(_Shape("x"), _Shape("y")))
    assert collect_items({"A": a, 2: b, "none": None}) == [("A", a), ("2", b)]
    assert collect_items([a, b, whole]) == [("a", a), ("Part_2", b), ("Chain", whole)]
    assert collect_items((b, [b, a])) == [("Part_1", b), ("Part_2_1", b), ("a", a)]
    assert collect_items(_Clamp(a, whole)) == [("jaw", a), ("screw", whole)]
    assert collect_items({"side": [b, b], "clamp": _Clamp(a, b)}) == [
        ("side_1", b),
        ("side_2", b),
        ("jaw", a),
        ("screw", b),
    ]
    assert collect_items(a, "box") == [("a", a)] and collect_items(b, "box") == [("box", b)]
    assert collect_items(None) == collect_items([]) == collect_items({"a": None}) == []


def test_every_item_has_a_name_of_its_own() -> None:
    clip = _Shape("clip")
    names = [name for name, _ in collect_items([clip, clip, _Shape("clip_2"), clip])]
    assert names == ["clip", "clip_2", "clip_2_2", "clip_3"]


def test_a_part_field_called_label_is_not_the_name_of_the_tuple() -> None:
    class Sign(NamedTuple):
        plate: Any
        label: Any

    plate, text = _Shape(), _Shape()
    assert collect_items([Sign(plate, text)]) == [("plate", plate), ("label", text)]


def test_builders_and_captured_shapes_are_unwrapped() -> None:
    shape = _Shape("own")
    builder = types.SimpleNamespace(part=shape)
    assert collect_items({"built": builder, "shown": CapturedShape(shape)}) == [("built", shape), ("shown", shape)]
    assert collect_items([CapturedShape(shape, "named"), CapturedShape(shape)]) == [("named", shape), ("own", shape)]


def test_the_viewer_names_the_fields_of_a_namedtuple() -> None:
    a, b = _Shape("a"), _Shape("b")
    assert _flatten_viewer_items(_Clamp(a, b))[:2] == ([a, b], ["jaw", "screw"])
    assert _flatten_viewer_items([_Clamp(a, [b, b])])[:2] == ([a, b, b], ["jaw", "screw", "screw"])


def test_running_a_layout(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr("slidercad.layouts.arrange_items", lambda result, root_name: ("arranged", result))
    original = _Shape("a")

    @export_layout("Flat")
    def flat(parts, params=None):
        parts["a"].label = "moved"
        return [parts["a"], params]

    @export_layout("Mill", arrange=False)
    def mill(parts):
        return parts

    @export_layout("Nothing")
    def nothing(parts):
        return []

    how, [moved, params] = run_layout(_spec(flat), {"a": original}, "params")
    assert (how, moved.label, params, original.label) == ("arranged", "moved", "params", "a")
    assert run_layout(_spec(flat), {"a": original}, None)[1][1] is None
    assert list(run_layout(_spec(mill), {"a": original}, "params")) == ["a"]
    with pytest.raises(ValueError, match="'nothing' returned no geometry"):
        run_layout(_spec(nothing), {"a": original}, None)


# --- Arranging real shapes ---


def _box(shape: Any) -> tuple[float, ...]:
    box = shape.bounding_box()
    return (box.min.X, box.min.Y, box.min.Z, box.max.X, box.max.Y, box.max.Z)


@pytest.mark.cad
def test_items_are_set_on_the_bed_in_a_centred_row() -> None:
    from build123d import Box, Pos, Rot

    parts = {
        "A": Pos(5, 40, -3) * Box(10, 20, 30),
        "B": Rot(0, 90, 0) * Box(4, 6, 16),
        "C": Pos(0, 0, 9) * Box(2, 2, 2),
    }
    arranged = arrange_items(parts)
    assert list(arranged) == ["A", "B", "C"]
    # 10 + 16 + 2 mm of parts and two gaps of 8 are 44 mm, so the row runs from -22.
    assert _box(arranged["A"]) == pytest.approx((-22, -10, 0, -12, 10, 30), abs=1e-4)
    assert _box(arranged["B"]) == pytest.approx((-4, -3, 0, 12, 3, 4), abs=1e-4)
    assert _box(arranged["C"]) == pytest.approx((20, -1, 0, 22, 1, 2), abs=1e-4)
    assert _box(parts["C"]) == pytest.approx((-1, -1, 8, 1, 1, 10), abs=1e-4)

    [left, right] = arrange_items([Box(2, 2, 2), Box(2, 2, 2)], gap=1.0).values()
    assert _box(right)[0] - _box(left)[3] == pytest.approx(1.0, abs=1e-4)


@pytest.mark.cad
def test_a_single_shape_comes_back_as_one() -> None:
    from build123d import Box, BuildPart, Pos

    lone = Pos(7, 8, 9) * Box(2, 4, 6)
    lone.label = "lone"
    arranged = arrange_items(lone)
    assert (_box(arranged), arranged.label) == (pytest.approx((-1, -2, 0, 1, 2, 6), abs=1e-4), "lone")
    assert list(arrange_items({"only": lone})) == ["only"]
    with BuildPart() as builder:
        Box(2, 2, 2)
    assert _box(arrange_items(builder))[2] == pytest.approx(0, abs=1e-4)
    with pytest.raises(TypeError, match="'width' is not a shape, but float"):
        arrange_items({"width": 3.0})


def _chain() -> Any:
    from build123d import Box, Color, Compound, Pos

    links = [Pos(0, 0, 5) * Box(10, 10, 10), Pos(12, 3, 7) * Box(4, 4, 4)]
    links[0].label, links[0].color = "big", Color(1, 0, 0)
    links[1].label, links[1].color = "small", Color(0, 1, 0)
    chain = Compound(children=links)
    chain.label, chain.color = "chain", Color(0, 0, 1)
    return chain


@pytest.mark.cad
def test_a_compound_stays_whole_and_keeps_its_look() -> None:
    from build123d import Box, Pos

    chain = Pos(100, 0, 20) * _chain()
    arranged = arrange_items([chain, Box(1, 1, 1)])["chain"]
    assert _box(arranged)[2] == pytest.approx(0, abs=1e-4)
    assert (arranged.label, tuple(arranged.color)[:3]) == ("chain", (0, 0, 1))
    assert [(c.label, tuple(c.color)[:3]) for c in arranged.children] == [("big", (1, 0, 0)), ("small", (0, 1, 0))]

    leaves, _, _ = _flatten_viewer_items(arranged)
    before, _, _ = _flatten_viewer_items(chain)
    apart = [[b - a for a, b in zip(_box(pair[0]), _box(pair[1]), strict=True)] for pair in (before, leaves)]
    assert apart[0] == pytest.approx(apart[1], abs=1e-4)


@pytest.mark.cad
def test_labels_and_colours_are_put_back_when_a_move_drops_them(monkeypatch: pytest.MonkeyPatch) -> None:
    from build123d import Compound

    moved = Compound.moved

    def forgetful(self: Any, loc: Any) -> Any:
        out = moved(self, loc)
        for shape in (out, *out.children):
            shape.label, shape.color = "", None
        return out

    monkeypatch.setattr(Compound, "moved", forgetful)
    arranged = arrange_items(_chain())
    assert arranged.label == "chain" and arranged.color is not None
    assert [child.label for child in arranged.children] == ["big", "small"]
    assert all(child.color is not None for child in arranged.children)


@pytest.mark.cad
def test_the_same_shape_twice_becomes_two() -> None:
    from build123d import Box, Compound

    clip = Box(2, 2, 2)
    clip.label = "clip"
    arranged = arrange_items([clip, clip])
    assert list(arranged) == ["clip", "clip_2"]
    assert len(Compound(children=list(arranged.values())).solids()) == 2
    assert clip.parent is None and _box(clip) == pytest.approx((-1, -1, -1, 1, 1, 1), abs=1e-4)

    parts = {"clip": clip}
    copy_parts(parts)["clip"].position = (50, 0, 0)
    assert _box(clip)[0] == pytest.approx(-1, abs=1e-4)


def test_a_move_that_gives_back_the_shape_itself_still_makes_a_copy(monkeypatch: pytest.MonkeyPatch) -> None:
    class Clip(_Shape):
        def bounding_box(self) -> Any:
            corner = types.SimpleNamespace(X=0, Y=0, Z=0)
            return types.SimpleNamespace(min=corner, max=corner)

        def moved(self, loc: Any) -> Any:
            return self

    monkeypatch.setitem(sys.modules, "build123d", types.SimpleNamespace(Location=lambda position: position))
    clip = Clip("clip", "red")
    first, second = arrange_items([clip, clip]).values()
    assert len({id(clip), id(first), id(second)}) == 3
    assert (first.label, second.color) == ("clip", "red")


# --- Moves of Compounds, for 3MF ---


class _At:
    """A location along one axis, as far as `_shape_location` and `_compose_location` look at one."""

    def __init__(self, x: float) -> None:
        self.x = x
        self.wrapped = types.SimpleNamespace(IsIdentity=lambda: x == 0)

    def __mul__(self, other: _At) -> _At:
        return _At(self.x + other.x)


class _Placed(_Shape):
    """A shape that has one parent, as in build123d."""

    def __init__(self, label: str = "", color: Any = None, children: tuple[Any, ...] = (), x: float = 0) -> None:
        super().__init__(label, color, tuple(children))
        self.location, self.parent = _At(x), None
        for child in self.children:
            assert child.parent is None, "it would be taken out of its own Compound"
            child.parent = self

    def __copy__(self) -> _Placed:
        return _Placed(self.label, self.color, tuple(map(copy.copy, self.children)), self.location.x)

    def moved(self, loc: _At) -> _Placed:
        moved = copy.copy(self)
        moved.location = loc * self.location
        return moved


def _tree(shape: Any) -> tuple[Any, ...]:
    return (shape.label, shape.color, shape.location.x, [_tree(child) for child in shape.children])


def _nodes(shape: Any) -> list[Any]:
    return [shape, *(node for child in shape.children for node in _nodes(child))]


@pytest.fixture
def placed_compounds(monkeypatch: pytest.MonkeyPatch) -> None:
    fake = types.SimpleNamespace(Compound=lambda children: _Placed(children=children))
    monkeypatch.setitem(sys.modules, "build123d", fake)


def test_only_a_compound_that_moved_is_rebuilt() -> None:
    inner = _Placed("inner", children=(_Placed("pin", x=3),))
    for shape in (_Placed("lone", x=5), _Placed("still", children=(inner, _Placed(x=1))), object()):
        assert _bake_compound_locations(shape) is shape


@pytest.mark.parametrize(
    ("outer_x", "inner_x", "baked"),
    [
        (100, 0, {"lid": 101, "pin": 102}),
        (0, 10, {"lid": 1, "pin": 12}),
        (100, 10, {"lid": 101, "pin": 112}),
        (0, 0.5, {"lid": 1, "pin": 2.5}),
    ],
)
def test_the_moves_of_compounds_go_to_what_is_in_them(
    placed_compounds: None, outer_x: float, inner_x: float, baked: dict[str, float]
) -> None:
    inner = _Placed("inner", "blue", (_Placed("pin", "red", x=2),), x=inner_x)
    outer = _Placed("outer", "green", (_Placed("lid", x=1), inner), x=outer_x)
    before, nodes = _tree(outer), _nodes(outer)
    parents = [node.parent for node in nodes]

    lid, pin = ("lid", None, baked["lid"], []), ("pin", "red", baked["pin"], [])
    made = _bake_compound_locations(outer)
    assert _tree(made) == ("outer", "green", 0, [lid, ("inner", "blue", 0, [pin])])

    assert _tree(outer) == before
    assert [node.parent for node in nodes] == parents
    assert not {id(node) for node in nodes} & {id(node) for node in _nodes(made)}


@pytest.mark.cad
def test_real_compounds_are_baked_where_they_were() -> None:
    from build123d import Box, Compound, Pos, Rot

    whole = Pos(100, 0, 1) * Compound(children=[Rot(0, 0, 90) * _chain(), Box(1, 2, 3)])
    whole.label = "whole"
    children, corners = whole.children, _box(whole)

    baked = _bake_compound_locations(whole)
    assert _box(baked) == pytest.approx(corners, abs=1e-4)
    chain, _ = baked.children
    for compound in (baked, chain):
        assert tuple(compound.location.position) == pytest.approx((0, 0, 0))
        assert tuple(compound.location.orientation) == pytest.approx((0, 0, 0))
    assert (baked.label, chain.label, [link.label for link in chain.children]) == ("whole", "chain", ["big", "small"])
    assert [tuple(shape.color)[:3] for shape in (chain, *chain.children)] == [(0, 0, 1), (1, 0, 0), (0, 1, 0)]
    assert whole.children == children and _box(whole) == corners


# --- `python model.py --layout` ---

_PEG = """
from dataclasses import dataclass
from build123d import Box, Pos
from slidercad import export_layout, param

CALLS = []

@dataclass
class PegParams:
    d: float = param(4.0)

def create(params: PegParams):
    peg = Pos(0, 0, 50) * Box(params.d, 2, 2)
    return {"Peg": peg, "Spare": peg}

def reference(params: PegParams):
    CALLS.append("reference")
    return Box(1, 1, 1)

@export_layout("3D print")
def flat(parts, params):
    \"\"\"Lying down.\"\"\"
    CALLS.append(("flat", params.d))
    return parts

@export_layout("Mill, side 2", arrange=False)
def mill(parts):
    CALLS.append("mill")
    return parts["Peg"]
"""


@pytest.fixture
def shown(monkeypatch: pytest.MonkeyPatch) -> list[tuple[Any, ...]]:
    """What the viewer was given, by each call."""
    calls: list[tuple[Any, ...]] = []
    monkeypatch.setattr("slidercad.runner.show_in_viewer", lambda *objs, **_: calls.append(objs))
    return calls


@pytest.fixture
def peg(load: _Load, monkeypatch: pytest.MonkeyPatch, shown: list[Any]) -> types.ModuleType:
    """The peg above, without CAD: its shapes are only labels, and what is written is recorded in WRITTEN."""
    fake: Any = types.ModuleType("build123d")

    class Shape:
        label, color, children = "", None, ()

        def __init__(self, *size: float, children: tuple[Any, ...] = ()) -> None:
            self.children = children

        def __rmul__(self, _: Any) -> Any:
            return copy.copy(self)

    written: list[Any] = []

    def export_stl(shape: Any, path: str) -> None:
        written.append((Path(path).name, [child.label for child in shape.children]))

    fake.Box, fake.Compound, fake.Pos, fake.export_stl = Shape, Shape, lambda *_: 1, export_stl
    monkeypatch.setitem(sys.modules, "build123d", fake)
    monkeypatch.setattr("slidercad.layouts.arrange_items", lambda result, _: result)
    module = load(_PEG)
    module.WRITTEN = written  # type: ignore[attr-defined]
    return module


def test_listing_layouts_builds_nothing(peg: types.ModuleType, capsys: pytest.CaptureFixture[str]) -> None:
    assert main(["--list-layouts"], module=peg) == []
    assert capsys.readouterr().out.splitlines() == [
        "assembled - Assembled",
        "flat - 3D print: Lying down.",
        "mill - Mill, side 2 (no auto-arrange)",
    ]
    assert peg.CALLS == []


def test_a_model_without_layouts_says_so_and_exports_as_ever(
    peg: types.ModuleType, load: _Load, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    plain = load(_PEG.partition("@export_layout")[0])
    main(["--list-layouts"], module=plain)
    assert capsys.readouterr().out.startswith("No export layouts")
    main(["--export", "stl", "--no-show", "--out", str(tmp_path)], module=plain)
    assert capsys.readouterr().err == ""
    assert peg.WRITTEN == [("peg.stl", ["Peg", "Spare"])]


@pytest.mark.parametrize(
    ("arguments", "written", "calls"),
    [
        ([], ("peg.stl", ["Peg", "Spare"]), [("flat", 4.0)]),
        (["--layout", "flat"], ("peg.stl", ["Peg", "Spare"]), [("flat", 4.0)]),
        (["--layout", "mill"], ("peg_mill.stl", []), ["mill"]),
        (["--layout", "assembled"], ("peg_assembled.stl", ["Peg", "Spare"]), ["reference"]),
    ],
)
def test_exporting_a_layout(
    peg: types.ModuleType,
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
    shown: list[Any],
    arguments: list[str],
    written: Any,
    calls: list[Any],
) -> None:
    main(["--export", "stl", "--out", str(tmp_path), *arguments], module=peg)
    assert (peg.WRITTEN, peg.CALLS, len(shown)) == ([written], calls, 1)
    note = "note: exporting layout 'flat' (3D print); use --layout assembled for Assembled\n"
    assert capsys.readouterr().err == ("" if arguments else note)


def test_showing_is_of_the_assembled_parts_unless_told(peg: types.ModuleType, shown: list[Any]) -> None:
    main([], module=peg)
    assert (peg.CALLS, len(shown[0])) == (["reference"], 2)
    peg.CALLS.clear()
    main(["--layout", "mill"], module=peg)
    assert (peg.CALLS, len(shown[1])) == (["mill"], 1)


def test_layouts_it_cannot_run_are_usage_errors(
    peg: types.ModuleType, load: _Load, capsys: pytest.CaptureFixture[str]
) -> None:
    with pytest.raises(SystemExit):
        main(["--layout", "nope"], module=peg)
    assert "assembled, flat, mill" in capsys.readouterr().err
    source = _IMPORT + "def create(): return 1\n@export_layout('F')\ndef flat(parts, params{}): return 1\n"
    with pytest.raises(SystemExit):
        main(["--layout", "flat"], module=load(source.format("")))
    assert "no params class" in capsys.readouterr().err
    assert main(["--layout", "flat"], module=load(source.format("=None"))) == []


@pytest.mark.cad
def test_the_same_shape_twice_is_exported_twice(load: _Load, tmp_path: Path) -> None:
    from build123d import import_step

    module = load(_PEG)
    out = ["--no-show", "--out", str(tmp_path)]
    main(["--export", "stl,step,3mf", *out], module=module)
    assert all((tmp_path / f"peg.{fmt}").stat().st_size for fmt in ("stl", "3mf"))
    row = import_step(str(tmp_path / "peg.step"))
    assert len(row.solids()) == 2
    assert _box(row) == pytest.approx((-8, -1, 0, 8, 1, 2), abs=1e-3)


@pytest.mark.cad
@pytest.mark.parametrize("held", ["whole", "{'whole': whole, 'lone': Box(2, 2, 2)}"])
def test_a_moved_compound_is_in_the_3mf_where_it_is(
    load: _Load, tmp_path: Path, monkeypatch: pytest.MonkeyPatch, held: str
) -> None:
    from build123d import Mesher

    given: list[Any] = []
    add_shape = Mesher.add_shape
    monkeypatch.setattr(Mesher, "add_shape", lambda self, shape: (given.append(shape), add_shape(self, shape)))
    source = (
        "from build123d import Box, Compound, Pos\n"
        "def create():\n"
        "    whole = Pos(100, 0, 0) * Compound(children=[Pos(10, 0, 0) * Compound(children=[Box(2, 2, 2)])])\n"
        f"    return {held}\n"
    )
    main(["--export", "3mf", "--no-show", "--out", str(tmp_path)], module=load(source))
    boxes = [_box(shape) for shape in Mesher().read(str(tmp_path / "peg.3mf"))]
    assert max(box[3] for box in boxes) == pytest.approx(111, abs=1e-3)

    # build123d 0.12 would leave out a move of the Compound it is given, so none may be left.
    [shape] = given
    assert all(node.location.position.X == 0 for node in _nodes(shape) if node.children)
