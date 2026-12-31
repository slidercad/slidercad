"""Builds that reuse components and meshes: the same result as a fresh build, whatever changed in between."""

from __future__ import annotations

import json
import os
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker import cad_warmup, errors, reuse, tessellate
from slidercad_worker import state as state_mod
from slidercad_worker.state import WorkerState

pytestmark = pytest.mark.cad

# A component that is slow enough to be kept, whatever the machine. It counts how often it runs in a file,
# as anything it kept count in itself would show that it is not safe to reuse.
_RAIL = """
from dataclasses import dataclass
from build123d import Box, Color, Cylinder, Part, Pos
from helpers.sizes import WALL, bore

__role__ = "component"

@dataclass
class RailParams:
    length: float = 40.0
    hole: float = 4.0

def create(params: RailParams) -> Part:
    rail = Box(params.length, 10, WALL) - Cylinder(bore(params.hole), 50)
    rail.label, rail.color = "Rail", Color("red")
    return rail
"""

_HELPER = "WALL = 6.0\ndef bore(size): return size / 2\n"

_MODEL = """
from dataclasses import dataclass, field
from build123d import Align, Box, BuildPart, Compound, Location, Locations, Part, Pos, Rot, insert
from components.rail import RailParams, create as make_rail

@dataclass
class HookParams:
    reach: float = 20.0
    turn: float = 0.0
    shift: float = 0.0
    cut: float = 0.0
    both: bool = True
    in_builder: bool = False
    rail: RailParams = field(default_factory=RailParams)

def create(params: HookParams):
    rail = make_rail(params.rail)
    if params.cut:
        rail -= Box(params.cut, 50, 50)
        rail.label = "Cut rail"
    if params.in_builder:
        with BuildPart() as built, Locations((0, 0, 50)):
            insert(make_rail(params.rail))
        rail = built.part
    parts = {"Hook": Box(params.reach, 5, 5), "Rail": Pos(params.shift, 0, 20) * Rot(0, 0, params.turn) * rail}
    if params.both:
        parts["Second"] = Pos(0, 30, 0) * make_rail(params.rail)
    return parts

def reference(params: HookParams):
    return Pos(0, 0, -20) * make_rail(RailParams(length=80.0))
"""

ID = "lib/hook"


@pytest.fixture
def library(tmp_path: Path) -> Path:
    pytest.importorskip("build123d")
    pytest.importorskip("ocp_tessellate")
    cad_warmup.wait()
    root = tmp_path / "lib"
    for name, source in {"hook": _MODEL, "components/rail": _RAIL, "helpers/sizes": _HELPER}.items():
        _write(root / f"{name}.py", source)
    return root


@pytest.fixture(autouse=True)
def keep_every_component(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(reuse, "MIN_BUILD_MS", 0.0)
    monkeypatch.setattr("sys.dont_write_bytecode", True)


def _write(path: Path, source: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(source, encoding="utf-8")


def _state(root: Path, *, reuse: bool = True) -> WorkerState:
    return WorkerState([{"id": "lib", "name": "Lib", "path": str(root)}], reuse=reuse)


def _described(payload: dict[str, Any], shape: Any) -> Any:
    """What a build gives, in a form that is the same however it came about."""
    solids = [
        (
            name,
            colour,
            alpha,
            [round(n, 5) for n in (part.volume, part.area, *part.center())],
        )
        for name, part, colour, alpha, _ in tessellate.collect_named_parts(shape, "Hook")
    ]
    drawn = [(part["name"], part["color"], part["alpha"]) for part in payload["shapes"]["parts"]]
    box = {side: round(at, 4) for side, at in {**payload["bbox"], **payload["shapes"]["bb"]}.items()}
    return solids, drawn, box, payload["parts"], payload.get("reference_part_ids")


def _assert_as_fresh(state: WorkerState, root: Path, params: dict[str, Any], model_id: str = ID) -> dict[str, Any]:
    payload = state.render(model_id, params)
    fresh = _state(root, reuse=False)
    try:
        expected = fresh.render(model_id, params)
        assert _described(payload, state.last_build["result"]) == _described(expected, fresh.last_build["result"])
    finally:
        fresh.configure([])
    return payload


EDITS: list[dict[str, Any]] = [
    {"reach": 21.0},
    {"shift": 15.0},
    {"turn": 90.0},
    {"turn": 33.0, "shift": -7.0},
    {"cut": 8.0},
    {"both": False},
    {"in_builder": True},
    {"rail": {"hole": 5.0}},
    {"rail": {"length": 80.0}},
    {"reach": 20.5},
]


def test_every_edit_gives_what_a_fresh_build_does(library: Path) -> None:
    state = _state(library)
    state.render(ID, {})
    for edit in EDITS:
        _assert_as_fresh(state, library, edit)


def test_an_edit_rebuilds_and_meshes_only_what_it_changes(library: Path) -> None:
    state = _state(library)
    first = state.render(ID, {})
    # The rail twice and the longer one of the reference, all of them kept, the second one from the first.
    assert first["reuse"] == {"components_reused": 1, "components_built": 2, "meshes_reused": 1, "meshes_built": 3}

    longer = state.render(ID, {"reach": 25.0})
    assert longer["reuse"] == {"components_reused": 3, "components_built": 0, "meshes_reused": 3, "meshes_built": 1}

    # A part that only moves keeps its mesh.
    moved = state.render(ID, {"reach": 25.0, "shift": 5.0, "turn": 30.0})
    assert moved["reuse"]["meshes_built"] == 0
    [before], [after] = ([p for p in r["shapes"]["parts"] if p["name"] == "Rail"] for r in (longer, moved))
    assert after["mesh"] == before["mesh"] and after["loc"] != before["loc"]


def test_without_reuse_nothing_is_kept(library: Path) -> None:
    state = _state(library, reuse=False)
    for reach in (20.0, 21.0):
        state.render(ID, {"reach": reach})
        assert (state.components.reused, state.components.built, len(state.components)) == (0, 0, 0)


@pytest.mark.parametrize(
    "file, source",
    [
        ("helpers/sizes", _HELPER.replace("6.0", "9.0")),
        ("helpers/sizes", _HELPER.replace("size / 2", "size")),
        ("components/rail", _RAIL.replace("10, WALL", "14, WALL")),
        ("hook", _MODEL.replace("5, 5)", "7, 7)")),
    ],
    ids=["a constant", "a helper", "a component", "the model"],
)
def test_edited_source_is_built_again(library: Path, file: str, source: str) -> None:
    state = _state(library)
    before = state.render(ID, {"reach": 22.0})
    _write(library / f"{file}.py", source)
    state.reload_project()
    after = _assert_as_fresh(state, library, {"reach": 22.0})
    assert after["bbox"] != before["bbox"] or after["shapes"]["parts"] != before["shapes"]["parts"]


def test_presets_that_a_component_reads_as_it_builds(library: Path) -> None:
    _write(
        library / "components" / "sized.py",
        "from dataclasses import dataclass\nfrom build123d import Box\nfrom slidercad import load_preset\n"
        "@dataclass\nclass SizedParams:\n    width: float = 5.0\n"
        "def block():\n    width = load_preset(SizedParams, 'wide').width\n    return Box(width, 5, 5)\n",
    )
    _write(library / "uses.py", "from components.sized import block\ndef create(n: int = 1):\n    return block()\n")
    sidecar = library / "components" / "sized.presets.json"
    state = _state(library)
    for turn, width in enumerate((30.0, 40.0)):
        _write(sidecar, json.dumps({"presets": {"wide": {"label": "Wide", "params": {"width": width}}}}))
        os.utime(sidecar, ns=(turn, turn))
        state._render_cache.clear()
        # Another value each time, so that the last build is not what is drawn.
        assert state.render("lib/uses", {"n": turn})["bbox"]["dx"] == width
        assert state.render("lib/uses", {"n": turn + 10})["reuse"]["components_reused"] == 1


def test_a_component_that_changes_what_it_is_given_or_reads_is_not_reused(library: Path) -> None:
    _write(
        library / "changing.py",
        "from build123d import Box\nSEEN = []\n"
        "def grows(sizes):\n    sizes.append(1)\n    return Box(sum(sizes), 5, 5)\n"
        "def counts():\n    SEEN.append(1)\n    return Box(len(SEEN), 5, 5)\n"
        "def create(n: int = 1):\n"
        "    sizes = [10]\n    return {'a': grows(sizes), 'b': Box(1, len(sizes), 1), 'c': counts()}\n",
    )
    state = _state(library)
    for count in range(1, 5):
        payload = state.render("lib/changing", {"n": count})
        widths = [round(part.bounding_box().size.X, 3) for part in state.last_build["result"].values()]
        assert widths == [11.0, 1.0, float(count)]
        assert payload["reuse"]["components_reused"] == 0


def test_a_failing_build_is_that_of_the_model_itself(library: Path) -> None:
    """A copy does not know which edges are new. Such a model is built again from scratch, and from then on only so."""
    _write(
        library / "selects.py",
        "from build123d import Box, Pos, Select\n"
        "def block():\n    return Box(20, 20, 20) - Box(5, 5, 50)\n"
        "def create(n: int = 1):\n    part = block()\n"
        "    if n > 5:\n        raise ValueError(f'{n} is too many')\n"
        "    if not hasattr(part, 'topo_children') or len(part.edges(Select.NEW)) == 0:\n"
        "        raise RuntimeError('no new edges')\n"
        "    return part\n",
    )
    state = _state(library)
    with pytest.raises(ValueError, match="6 is too many"):
        state.render("lib/selects", {"n": 6})
    with pytest.raises(ValueError, match="7 is too many"):
        state.render("lib/selects", {"n": 7})


def test_exports_are_of_the_values_and_layout_asked_for(library: Path, tmp_path: Path) -> None:
    from build123d import import_step

    _write(
        library / "hook.py",
        _MODEL + "\nfrom slidercad import export_layout\n"
        "@export_layout('Flat', arrange=False)\ndef flat(parts):\n"
        "    parts['Rail'].label = 'moved'\n    return {'Rail': Pos(500, 0, 0) * parts['Rail']}\n",
    )
    state = _state(library)
    for reach in (20.0, 26.0, 33.0):
        params = {"reach": reach, "shift": reach}
        state.render(ID, {"reach": reach + 1, "shift": 0.0})
        for layout, low in (("", None), ("flat", 480.0 + reach)):
            out = tmp_path / f"{layout}{reach}.step"
            state.export(ID, params, "step", str(out), layout=layout)
            box = import_step(out).bounding_box()
            if layout:
                assert box.min.X == pytest.approx(low, abs=1e-3)
            else:
                assert box.max.X == pytest.approx(reach + 20.0, abs=1e-3)
        # What a layout did to its parts stays out of the assembled model and of later builds.
        assert [part["name"] for part in state.render(ID, params)["shapes"]["parts"]][:3] == ["Hook", "Rail", "Second"]


def test_exporting_does_not_change_the_meshes_on_screen(library: Path, tmp_path: Path) -> None:
    state = _state(library)
    before = state.render(ID, {})
    state.export(ID, {}, "stl", str(tmp_path / "a.stl"), quality="fine")
    state._render_cache.clear()
    state.meshes.clear()
    after = state.render(ID, {})
    triangles = [[part["shape"]["triangles"] for part in payload["shapes"]["parts"]] for payload in (before, after)]
    assert triangles[0] == triangles[1]


def test_shapes_that_are_only_triangles_have_meshes_of_their_own(library: Path, tmp_path: Path) -> None:
    from build123d import Box, export_stl

    for size in (5, 9):
        export_stl(Box(size, size, size), tmp_path / f"{size}.stl")
    _write(
        library / "scan.py",
        f"from build123d import import_stl\ndef create(size: int = 5):\n    return import_stl(f'{tmp_path}/{{size}}.stl')\n",
    )
    state = _state(library)
    payloads = [state.render("lib/scan", {"size": size}) for size in (5, 9)]
    assert [payload["bbox"]["dx"] for payload in payloads] == [5.0, 9.0]
    assert payloads[0]["shapes"]["parts"][0]["shape"] != payloads[1]["shapes"]["parts"][0]["shape"]


# --- What the page is sent ---


def test_meshes_the_page_has_are_left_out(library: Path) -> None:
    state = _state(library)
    first = state.render(ID, {})
    known = [part["mesh"] for part in first["shapes"]["parts"]]
    assert all("shape" in part for part in first["shapes"]["parts"])
    for params in ({"reach": 27.0}, {"reach": 27.0}):  # built, then from the cache
        payload = state.render(ID, params, known_meshes=known)
        assert [part["name"] for part in payload["shapes"]["parts"] if "shape" in part] == ["Hook"]
    # What one page left out, another still gets.
    assert all("shape" in part for part in state.render(ID, {"reach": 27.0})["shapes"]["parts"])


def test_slow_reference_geometry_can_come_after_the_parts(library: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    state = _state(library)
    parts = state.render(ID, {}, defer_reference=True)
    assert parts["reference_pending"] and parts["has_preview"] and "reference_part_ids" not in parts
    known = [part["mesh"] for part in parts["shapes"]["parts"]]

    whole = state.render(ID, {}, known_meshes=known)
    assert "reference_pending" not in whole and len(whole["reference_part_ids"]) == 1
    assert whole["stages"]["parts_ms"] == 0.0
    assert [part["name"] for part in whole["shapes"]["parts"] if "shape" in part] == [
        whole["shapes"]["parts"][-1]["name"]
    ]

    # It was quick, so from now on it comes with the parts. When it is slow again, it does not.
    assert "reference_pending" not in state.render(ID, {"reach": 23.0}, defer_reference=True)
    monkeypatch.setattr(state_mod, "SLOW_REFERENCE_MS", -1.0)
    assert state.render(ID, {"reach": 24.0}, defer_reference=True)["reference_pending"]
    # A whole render that is there already is never split.
    assert state.render(ID, {"reach": 23.0}, defer_reference=True)["cached"]


# --- Memory ---


def test_caches_stay_within_their_bounds(library: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(reuse, "MAX_ENTRIES", 4)
    monkeypatch.setattr("slidercad_worker.meshes.MAX_MESH_BYTES", 200_000)
    state = _state(library)
    for step in range(12):
        state.render(ID, {"reach": 20.0 + step, "rail": {"hole": 3.0 + step / 10}})
        assert len(state.components) <= 4
        assert state.meshes.bytes <= 200_000
    kept = sum(entry.size for entry in state.components._entries.values())
    assert state.components.bytes == kept > 0

    monkeypatch.setattr(reuse, "MAX_BYTES", kept // 2)
    state.render(ID, {"rail": {"hole": 5.5}})
    assert state.components.bytes <= kept // 2


def test_closing_a_model_frees_what_it_holds(library: Path) -> None:
    state = _state(library)
    _write(library / "other.py", "from build123d import Box\ndef create(w: float = 1.0):\n    return Box(w, 1, 1)\n")
    state.discover_models()
    state.render("lib/other", {})
    state.render(ID, {})
    assert len(state.components) and len(state.meshes)

    assert state.close_model(ID)["ok"]
    assert ID not in state.loaded_modules and not state.last_build
    assert (len(state.components), state.components.bytes, len(state.meshes), state.meshes.bytes) == (0, 0, 0, 0)
    assert [key[0] for key in state._render_cache._entries] == ["lib/other"]
    # It opens again as if for the first time.
    assert _assert_as_fresh(state, library, {})["reuse"]["components_built"] == 2


# --- What a model prints ---


def test_printed_output_comes_with_the_render_or_the_error(library: Path) -> None:
    _write(
        library / "talks.py",
        "from build123d import Box\nprint('imported')\n"
        "def create(w: float = 1.0):\n    print('width', w)\n    if w > 5:\n        raise ValueError('wide')\n"
        "    return Box(w, 1, 1)\n",
    )
    state = _state(library)
    assert state.render("lib/talks", {"w": 2.0})["output"] == "imported\nwidth 2.0\n"
    assert state.render("lib/talks", {"w": 3.0})["output"] == "imported\nwidth 3.0\n"
    with pytest.raises(ValueError, match="wide") as failed:
        state.render("lib/talks", {"w": 6.0})
    assert getattr(failed.value, errors.OUTPUT) == "width 6.0\n"
    assert "output" not in state.render(ID, {})
