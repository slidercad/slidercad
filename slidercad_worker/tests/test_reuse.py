"""Builds that reuse components and meshes: the same result as a fresh build, whatever changed in between."""

from __future__ import annotations

import base64
import json
import os
from pathlib import Path
from typing import Any

import pytest

from conftest import http_request, running_worker_server
from slidercad_worker import cad_warmup, errors, http_api, reuse, tessellate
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


def test_parts_are_sent_with_where_they_go(library: Path) -> None:
    np = pytest.importorskip("numpy")
    _write(
        library / "tilted.py",
        "from build123d import Box, Pos, Rot\n"
        "def create(w: float = 10.0): return {'Tilted': Pos(10, 20, 30) * Rot(20, 35, 50) * Box(w, 6, 2)}\n",
    )
    state = _state(library)
    [part] = state.render("lib/tilted", {})["shapes"]["parts"]
    made = np.frombuffer(base64.b64decode(part["shape"]["vertices"]["buffer"]), "<f4").reshape(-1, 3)
    # As three.js takes it: the axis, and then the scalar.
    move, (*axis, scalar) = part["loc"]
    placed = made + 2 * np.cross(axis, np.cross(axis, made) + scalar * made) + move
    corners = [tuple(corner) for corner in state.last_build["result"]["Tilted"].vertices()]
    assert len(corners) == 8
    for corner in corners:
        assert np.linalg.norm(placed - corner, axis=1).min() < 1e-4
    for point in placed:
        assert np.linalg.norm(np.array(corners) - point, axis=1).min() < 1e-4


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


def test_presets_that_a_component_reads_as_it_builds(library: Path, tmp_path: Path) -> None:
    _write(
        library / "components" / "sized.py",
        "__role__ = 'component'\n"
        "from dataclasses import dataclass\nfrom build123d import Box\nfrom slidercad import load_preset\n"
        "@dataclass\nclass SizedParams:\n    width: float = 5.0\n"
        "def create(params: SizedParams = SizedParams()):\n"
        "    width = load_preset(SizedParams, 'wide').width\n    return Box(width, 5, 5)\n",
    )
    _write(
        library / "uses.py",
        "from components.sized import create as make_sized\ndef create(n: int = 1):\n    return make_sized()\n",
    )
    sidecar = library / "components" / "sized.presets.json"
    state = _state(library)
    for turn, width in enumerate((30.0, 40.0), start=1):
        _write(sidecar, json.dumps({"presets": {"wide": {"label": "Wide", "params": {"width": width}}}}))
        os.utime(sidecar, ns=(turn * 10**9, turn * 10**9))
        # Identical params must still see the updated sidecar (no stale _render_cache or last_build).
        assert state.render("lib/uses", {"n": 1})["bbox"]["dx"] == width
        assert state.render("lib/uses", {"n": 2})["reuse"]["components_reused"] == 1
        # Export straight after a sidecar edit must also rebuild rather than reuse stale last_build.
        next_width = width + 5.0
        _write(sidecar, json.dumps({"presets": {"wide": {"label": "Wide", "params": {"width": next_width}}}}))
        os.utime(sidecar, ns=((turn * 10 + 5) * 10**9, (turn * 10 + 5) * 10**9))
        from build123d import import_step

        out = tmp_path / f"sized_{turn}.step"
        state.export("lib/uses", {"n": 2}, "step", str(out))
        assert import_step(out).bounding_box().size.X == pytest.approx(next_width, abs=1e-3)


def test_presets_saved_halfway_through_a_build_do_not_leave_old_parts_behind(
    library: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    sidecar = library / "sized.presets.json"

    def save(width: float) -> None:
        _write(sidecar, json.dumps({"presets": {"wide": {"label": "Wide", "params": {"width": width}}}}))
        os.utime(sidecar, ns=(int(width) * 10**9, int(width) * 10**9))

    _write(
        library / "sized.py",
        "from dataclasses import dataclass\nfrom build123d import Box, Pos\nfrom slidercad import load_preset\n"
        "@dataclass\nclass SizedParams:\n    width: float = 5.0\n"
        "def create(params: SizedParams):\n    return Box(load_preset(SizedParams, 'wide').width, 5, 5)\n"
        "def reference(params: SizedParams):\n    return Pos(0, 0, -20) * Box(5, 5, 5)\n",
    )
    save(30.0)
    state = _state(library)
    build_reference = state._build_preview_with_output

    def save_first(*args: Any, **kwargs: Any) -> Any:
        save(40.0)
        return build_reference(*args, **kwargs)

    with monkeypatch.context() as patched:
        patched.setattr(state, "_build_preview_with_output", save_first)
        assert state.render("lib/sized", {})["bbox"]["dx"] == 30.0
    assert state.render("lib/sized", {})["bbox"]["dx"] == 40.0


def test_only_declared_component_create_is_reused_and_init_reexports_work(library: Path) -> None:
    _write(
        library / "helpers" / "plain.py", "from build123d import Box\ndef block(w: float = 5.0): return Box(w, 5, 5)\n"
    )
    _write(
        library / "components" / "pkg" / "pkg.py",
        "__role__ = 'component'\nfrom dataclasses import dataclass\nfrom build123d import Box\n"
        "@dataclass\nclass PkgParams:\n    w: float = 10.0\n"
        "def create(params: PkgParams): return Box(params.w, 6, 6)\n"
        "def make_bar(w: float): return create(PkgParams(w=w))\n",
    )
    _write(library / "components" / "pkg" / "__init__.py", "from .pkg import PkgParams, create, make_bar\n")
    _write(
        library / "uses_pkg.py",
        "from build123d import Pos\n"
        "from components.pkg import PkgParams, create as make_pkg, make_bar\n"
        "from helpers.plain import block\n"
        "def create(shift: float = 0.0):\n"
        "    return {'a': make_pkg(PkgParams(w=12.0)), 'b': Pos(0, 20, 0) * make_bar(12.0), "
        "'c': Pos(shift, 40, 0) * block(8.0)}\n",
    )
    state = _state(library)
    first = state.render("lib/uses_pkg", {"shift": 0.0})
    # make_pkg builds PkgParams(12), make_bar calls create(PkgParams(12)) and reuses it; plain helper is not reused.
    assert first["reuse"]["components_built"] == 1
    assert first["reuse"]["components_reused"] == 1
    second = state.render("lib/uses_pkg", {"shift": 5.0})
    assert second["reuse"]["components_built"] == 0
    assert second["reuse"]["components_reused"] == 2


def test_mutable_default_on_component_does_not_return_stale_geometry(library: Path) -> None:
    _write(
        library / "components" / "cfg_part.py",
        "__role__ = 'component'\nfrom dataclasses import dataclass\nfrom build123d import Box\n"
        "@dataclass\nclass Settings:\n    width: float = 5.0\n"
        "config = Settings()\n"
        "def create(settings: Settings = config):\n    return Box(settings.width, 5, 5)\n",
    )
    _write(
        library / "uses_cfg.py",
        "from components import cfg_part\n"
        "def create(w: float = 5.0):\n"
        "    cfg_part.config.width = w\n"
        "    return cfg_part.create()\n",
    )
    state = _state(library)
    assert state.render("lib/uses_cfg", {"w": 5.0})["bbox"]["dx"] == pytest.approx(5.0)
    assert state.render("lib/uses_cfg", {"w": 11.0})["bbox"]["dx"] == pytest.approx(11.0)


def test_a_component_that_changes_what_it_is_given_or_reads_is_not_reused(library: Path) -> None:
    _write(
        library / "components" / "grows.py",
        "__role__ = 'component'\nfrom build123d import Box\n"
        "def create(sizes):\n    sizes.append(1)\n    return Box(sum(sizes), 5, 5)\n",
    )
    _write(
        library / "components" / "counts.py",
        "__role__ = 'component'\nfrom build123d import Box\nSEEN = []\n"
        "def create():\n    SEEN.append(1)\n    return Box(len(SEEN), 5, 5)\n",
    )
    _write(
        library / "changing.py",
        "from build123d import Box\n"
        "from components.grows import create as grows\n"
        "from components.counts import create as counts\n"
        "def create(n: int = 1):\n"
        "    sizes = [10]\n    return {'a': grows(sizes), 'b': Box(1, len(sizes), 1), 'c': counts()}\n",
    )
    state = _state(library)
    for count in range(1, 5):
        payload = state.render("lib/changing", {"n": count})
        widths = [round(part.bounding_box().size.X, 3) for part in state.last_build["result"].values()]
        assert widths == [11.0, 1.0, float(count)]
        assert payload["reuse"]["components_reused"] == 0


def test_a_component_that_tells_its_arguments_apart_by_identity(library: Path) -> None:
    _write(
        library / "components/pair.py",
        "from dataclasses import dataclass\nfrom build123d import Box\n__role__ = 'component'\n"
        "@dataclass\nclass End:\n    size: float = 4.0\n"
        "def create(left, right): return Box(10 if left is right else 20, left.size, right.size)\n",
    )
    _write(
        library / "bar.py",
        "from components.pair import End, create as make_pair\n"
        "def create(shared: bool = True):\n    end = End()\n    return make_pair(end, end if shared else End())\n",
    )
    state = _state(library)
    for shared in (True, False):
        payload = _assert_as_fresh(state, library, {"shared": shared}, "lib/bar")
        assert payload["bbox"]["dx"] == pytest.approx(10 if shared else 20)


def test_a_long_argument_counts_towards_the_limit(library: Path) -> None:
    _write(
        library / "components/wave.py",
        "from build123d import Box\n__role__ = 'component'\n"
        "def create(heights): return Box(len(heights), 1, max(heights))\n",
    )
    _write(
        library / "sound.py",
        "from components.wave import create as make_wave\n"
        "def create(count: int = 5000): return make_wave([1 + i / 7 for i in range(count)])\n",
    )
    state = _state(library)
    state.render("lib/sound", {})
    assert len(state.components) == 1
    assert state.components.bytes > 5000 * 100


def test_operation_history_preserved_and_errors_never_double_execute(library: Path) -> None:
    """Models referencing Select keep full history, and exceptions never re-run the model."""
    _write(
        library / "components" / "cut_block.py",
        "__role__ = 'component'\nfrom build123d import Box\n"
        "def create(size: float = 20.0):\n    return Box(size, size, size) - Box(5, 5, 50)\n",
    )
    _write(
        library / "selects.py",
        "from build123d import Select\nfrom components.cut_block import create as make_block\n"
        "def create(n: int = 1):\n"
        "    part = make_block(20.0)\n"
        "    assert len(part.edges(Select.NEW)) > 0\n"
        "    return part\n",
    )
    state = _state(library)
    # First and second calls both keep Select.NEW working because reuse is disabled for models naming Select.
    assert state.render("lib/selects", {"n": 1})["bbox"]["dx"] == pytest.approx(20.0)
    assert state.render("lib/selects", {"n": 2})["bbox"]["dx"] == pytest.approx(20.0)

    # A failing build after a component reuse hit runs create() once, never twice.
    _write(
        library / "fails_once.py",
        "from components.cut_block import create as make_block\n"
        "RUNS = 0\n"
        "def create(n: int = 1):\n"
        "    global RUNS\n"
        "    RUNS += 1\n"
        "    part = make_block(20.0)\n"
        "    if n > 1:\n        raise ValueError(f'boom {n}')\n"
        "    return part\n",
    )
    state.discover_models()
    state.render("lib/fails_once", {"n": 1})
    mod = state.loaded_modules["lib/fails_once"]
    assert mod.RUNS == 1
    with pytest.raises(ValueError, match="boom 2"):
        state.render("lib/fails_once", {"n": 2})
    assert mod.RUNS == 2  # ran once on the failing call, never retried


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


def _width_of_rail(path: Path) -> float:
    b3d = pytest.importorskip("build123d")
    return round(b3d.import_step(str(path)).bounding_box().size.X, 3)


_WIDE = "from components.rail import RailParams, create as make_rail\ndef create(w: float = 10.0): return %s\n"


def test_comparison_builds_leave_the_current_export_alone(library: Path, tmp_path: Path) -> None:
    # The two workers get the same model ID and parameter values, each with its own library root.
    snapshot = tmp_path / "snapshot"
    source = (
        "from build123d import Box\n"
        "def create(width: float = 20):\n"
        "    if width <= {inset}: raise ValueError('No width left')\n"
        "    return Box(width - {inset}, 10, 5)\n"
    )
    _write(library / "rail.py", source.format(inset=0))
    _write(snapshot / "rail.py", source.format(inset=5))
    current, before = _state(library), _state(snapshot)
    model = "lib/rail"
    params = {"width": 20.0}
    now = current.render(model, params)
    old = before.render(model, params, include_preview=False)
    assert old["bbox"]["dx"] == pytest.approx(15.0, abs=1e-3)
    assert old["shapes"]["parts"][0]["mesh"] != now["shapes"]["parts"][0]["mesh"]

    params = {"width": 4.0}
    current.render(model, params)
    with pytest.raises(ValueError, match="No width left"):
        before.render(model, params, include_preview=False)
    out = tmp_path / "current.step"
    current.export(model, params, "step", str(out))
    assert _width_of_rail(out) == 4.0


def test_an_export_is_right_even_when_a_shape_was_wrongly_reused(
    library: Path, tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    _write(library / "wide.py", _WIDE % "make_rail(RailParams(length=w))")
    state, out = _state(library), tmp_path / "rail.step"
    first = state.render("lib/wide", {"w": 50.0})["bbox"]
    info, _ = state.export("lib/wide", {"w": 50.0}, "step", str(out))
    assert "view_outdated" not in (info or {})
    right = _state(library, reuse=False).render("lib/wide", {"w": 70.0})["bbox"]
    assert right != first

    with monkeypatch.context() as patched:
        patched.setattr("slidercad_worker.purity.depends_on", lambda *_: "always the same")
        state.render("lib/wide", {"w": 50.0}, from_scratch=True)
        assert state.render("lib/wide", {"w": 70.0})["bbox"] == first  # wrong, as it is made to be
        info, _ = state.export("lib/wide", {"w": 70.0}, "step", str(out))
        assert info and info["view_outdated"] is True
        assert "lib/wide was shown outdated" in capsys.readouterr().err
        # It is said once, what follows is right, and the model is not trusted with reuse again.
        info, _ = state.export("lib/wide", {"w": 70.0}, "step", str(out))
        assert info and "view_outdated" not in info
        for width in (70.0, 50.0, 70.0):
            state._render_cache.clear()
            assert state.render("lib/wide", {"w": width})["bbox"] == (right if width == 70.0 else first)
    assert state.components.reused == 0


def test_an_export_as_bytes_says_so_too(library: Path) -> None:
    source = library / "wide.py"
    _write(source, _WIDE % "make_rail(RailParams(length=w))")
    state = _state(library)
    state.render("lib/wide", {})
    assert state.export("lib/wide", {}, "step")[0] is None
    state.render("lib/wide", {})
    _write(source, _WIDE % "make_rail(RailParams(length=2 * w))")
    info, raw = state.export("lib/wide", {}, "step")
    assert info == {"view_outdated": True} and raw
    assert not state._distrusted  # the edit explains it

    # So it does when the worker was told of it, and the page has yet to ask for the model again.
    state.render("lib/wide", {})
    _write(source, _WIDE % "make_rail(RailParams(length=3 * w))")
    state.reload_project()
    assert state.export("lib/wide", {}, "step")[0] == {"view_outdated": True}
    assert not state._distrusted


def test_the_api_rebuilds_and_says_when_the_view_was_outdated(library: Path) -> None:
    source = library / "wide.py"
    _write(source, _WIDE % "make_rail(RailParams(length=w))")
    with running_worker_server([{"id": "lib", "name": "Lib", "path": str(library)}]) as (_, token, port):

        def post(action: str, **body: Any) -> tuple[int, dict[str, str], bytes]:
            path, headers = f"/models/lib%2Fwide/{action}", {"Authorization": f"Bearer {token}"}
            return http_request(port, "POST", path, headers=headers, body={"params": {}, **body})

        for body, cached in (({}, False), ({}, True), ({"from_scratch": True}, False), ({"from_scratch": False}, True)):
            assert json.loads(post("render", **body)[2])["cached"] is cached
        assert http_api.VIEW_OUTDATED_HEADER.lower() not in post("export", format="step")[1]
        _write(source, _WIDE % "make_rail(RailParams(length=2 * w))")
        status, headers, raw = post("export", format="step")
        assert (status, headers[http_api.VIEW_OUTDATED_HEADER.lower()], raw[:3]) == (200, "1", b"ISO")


def test_a_file_that_no_one_watches_is_read_again_when_told_to(library: Path, tmp_path: Path) -> None:
    b3d = pytest.importorskip("build123d")
    part, out = tmp_path / "elsewhere.step", tmp_path / "out.step"
    _write(
        library / "bought.py", f"from build123d import import_step\ndef create(): return import_step({str(part)!r})\n"
    )
    state = _state(library)
    for width, build in (
        (10.0, lambda: state.render("lib/bought", {})),
        (20.0, lambda: state.render("lib/bought", {}, from_scratch=True)),
        (30.0, lambda: state.export("lib/bought", {}, "step", str(out))),
    ):
        b3d.export_step(b3d.Box(width, 1, 1), str(part))
        build()
        assert state.render("lib/bought", {})["bbox"]["dx"] == width
    assert _width_of_rail(out) == 30.0


@pytest.mark.parametrize("file", ["hook.py", "components/rail.py", "helpers/late.py", "components/rail.presets.json"])
def test_an_edited_file_is_noticed_without_being_told(library: Path, file: str) -> None:
    """Also one that is imported as the model builds, or whose package cannot be looked into for what it imports."""
    _write(library / "helpers/late.py", "EXTRA = 1.0\n")
    _write(
        library / "hook.py",
        "import yaml_like\n" + _MODEL.replace("    return parts\n", "    from helpers import late\n    return parts\n"),
    )
    _write(library / "yaml_like/__init__.py", "")
    state = _state(library)
    state.render(ID, {})
    assert state.render(ID, {})["cached"]
    path = library / file
    _write(path, (path.read_text(encoding="utf-8") if path.exists() else '{"presets": {}}') + "\n")
    assert not state.render(ID, {})["cached"]
    assert state.render(ID, {})["cached"]
    _write(path, path.read_text(encoding="utf-8") + "\n")
    state.get_schema(ID)
    assert not state._render_cache


def test_what_tells_a_part_from_another(library: Path) -> None:
    """Holes moved apart evenly leave its volume, its centre and its box as they were."""
    _write(
        library / "drilled.py",
        "from build123d import Box, Cylinder, Pos, Rot\n"
        "def create(apart: float = 10.0, turn: float = 0.0, shift: float = 0.0, label: str = 'Plate'):\n"
        "    plate = Box(60, 20, 5) - Pos(apart, 0, 0) * Cylinder(2, 5) - Pos(-apart, 0, 0) * Cylinder(2, 5)\n"
        "    return {label: Pos(shift, 0, 0) * Rot(0, 0, turn) * plate}\n",
    )
    state = _state(library)

    def measures(**params: Any) -> Any:
        payload = state.render("lib/drilled", params)
        assert all("measure" not in part for part in payload["shapes"]["parts"])
        return state._shown["lib/drilled", json.dumps(params, sort_keys=True)][1]

    plain = measures()
    assert tessellate.same_measures(plain, measures(apart=10.0))
    for other in ({"apart": 10.01}, {"turn": 90.0}, {"turn": 180.0, "shift": 0.01}, {"label": "Sheet"}):
        assert not tessellate.same_measures(plain, measures(**other)), other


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


def test_closing_a_model_that_came_from_the_render_cache_frees_it_too(library: Path) -> None:
    _write(library / "other.py", "from build123d import Box\ndef create(w: float = 1.0): return Box(w, 1, 1)\n")
    state = _state(library)
    state.render(ID, {})
    state.render("lib/other", {})
    assert state.render(ID, {})["cached"]

    state.close_model(ID)
    assert (len(state.components), len(state.meshes), state.last_build) == (0, 0, {})


def test_a_part_that_is_turned_ever_so_slightly_has_its_own_bounds(library: Path) -> None:
    _write(
        library / "sheet.py",
        "from build123d import Box, Rot\n"
        "def create(turn: float = 0.0): return {'Sheet': Rot(0, 0, turn) * Box(10000, 10000, 1)}\n",
    )
    state = _state(library)
    for turn in (0.0, 5e-5, 90.0, 90.00005):
        bounds = state.render("lib/sheet", {"turn": turn})["bbox"]
        exact = tessellate._exact_bounds(state.last_build["result"]["Sheet"].wrapped)
        assert bounds["dx"] == pytest.approx(exact[3] - exact[0], abs=1e-3)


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


def test_build_output_does_not_accumulate_across_reference_failures_or_layouts(library: Path) -> None:
    _write(
        library / "chatty.py",
        "from build123d import Box\nfrom slidercad import export_layout\n"
        "def create(w: float = 4.0):\n    print('parts')\n    return Box(w, 4, 4)\n"
        "def reference(w: float = 4.0):\n    print('ref')\n    raise RuntimeError('bad ref')\n"
        "@export_layout('Flat')\ndef flat(part):\n    print('flat')\n    return part\n",
    )
    state = _state(library)
    first = state.render("lib/chatty", {"w": 4.0})
    second = state.render("lib/chatty", {"w": 4.0})
    assert first["output"] == "parts\nref\n"
    assert second["output"] == "parts\nref\n"
    flat = state.render("lib/chatty", {"w": 4.0}, layout="flat")
    assert flat["output"] == "parts\nflat\n"


def test_render_cache_counts_what_each_payload_has_of_its_own(monkeypatch: pytest.MonkeyPatch) -> None:
    buffer = {"v": {"buffer": "x" * 60}}
    many = {"shapes": {"parts": [{"mesh": "same", "shape": buffer}] * 1000}, "output": "o" * 5000}
    cache = state_mod.RenderCache()
    cache.put(("m", "p" * 3000, True, ""), many)
    size = cache.bytes
    assert size > 1000 * 256 + 5000 + 3000

    monkeypatch.setattr(state_mod, "MAX_RENDER_CACHE_BYTES", 2 * size)
    for step in range(4):
        cache.put(("m", f"{step}" * 3000, True, ""), many)
    assert (len(cache), cache.bytes <= 2 * size) == (2, True)
    cache.drop_model("m")
    assert (len(cache), cache.bytes) == (0, 0)


def test_render_cache_accounts_for_distinct_buffers_even_with_same_mesh_hash(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(state_mod, "MAX_RENDER_CACHE_BYTES", 100)
    monkeypatch.setattr(state_mod, "_own_bytes", lambda key, payload: 0)
    cache = state_mod.RenderCache()
    shared = "x" * 60
    p1 = {"shapes": {"parts": [{"mesh": "same", "shape": {"v": {"buffer": shared}}}]}}
    p2 = {"shapes": {"parts": [{"mesh": "same", "shape": {"v": {"buffer": shared}}}]}}
    cache.put(("m", "1", True, ""), p1)
    cache.put(("m", "2", True, ""), p2)
    assert len(cache) == 2 and cache.bytes == 60  # shared string counted once

    # Distinct string buffer with the SAME mesh hash must be counted separately and trigger eviction.
    distinct = "".join(["y"] * 60)
    p3 = {"shapes": {"parts": [{"mesh": "same", "shape": {"v": {"buffer": distinct}}}]}}
    cache.put(("m", "3", True, ""), p3)
    assert cache.bytes <= 100
    assert len(cache) == 1 and cache.bytes == 60


def test_mesh_cache_bounds_tiny_meshes_and_forgets_discarded_shapes(
    library: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    from slidercad_worker import meshes as meshes_mod

    monkeypatch.setattr(meshes_mod, "MAX_MESH_ENTRIES", 4)
    cache = meshes_mod.MeshCache()
    for i in range(10):
        cache.put(meshes_mod.Mesh(f"k{i}", {"v": {"buffer": "a"}}, (0.0, 0.0, 0.0, 1.0, 1.0, 1.0), (0.0,) * 7))
    assert len(cache) == 4 and cache.bytes == 4

    # Reference and layout shapes must not stay in MeshCache._shape_keys after tessellation.
    _write(
        library / "layered.py",
        "from build123d import Box, Pos\nfrom slidercad import export_layout\n"
        "def create(w: float = 5.0): return Box(w, 5, 5)\n"
        "def reference(w: float = 5.0): return Pos(0, 0, -10) * Box(30, 30, 2)\n"
        "@export_layout('Flat')\ndef flat(part): return Box(12, 12, 2)\n",
    )
    state = _state(library)
    state.render("lib/layered", {"w": 5.0})
    assembled_keys = set(state.meshes._shape_keys)
    assert len(assembled_keys) == 1  # only the assembled printable shape, not the reference shape
    state.render("lib/layered", {"w": 5.0}, layout="flat")
    assert set(state.meshes._shape_keys) == assembled_keys  # layout shape was not retained


def test_superseded_tessellation_stops_early_and_late_close_does_not_cancel_other_model(
    library: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    _write(
        library / "multi.py",
        "from build123d import Box, Pos\n"
        "def create(w: float = 5.0):\n"
        "    return {'A': Box(w, 2, 2), 'B': Pos(20, 0, 0) * Box(w, 3, 3), 'C': Pos(40, 0, 0) * Box(w, 4, 4)}\n",
    )
    _write(library / "other.py", "from build123d import Box\ndef create(w: float = 5.0): return Box(w, 2, 2)\n")
    state = _state(library)
    state.discover_models()

    # Supersede mid-tessellation after the first part: remaining parts must not be meshed or cached.
    meshed = 0
    real_mesh_part = tessellate._mesh_part

    def supersede_after_first(*args: Any, **kwargs: Any) -> Any:
        nonlocal meshed
        meshed += 1
        res = real_mesh_part(*args, **kwargs)
        if meshed == 1:
            state._next_render_seq()
        return res

    monkeypatch.setattr(tessellate, "_mesh_part", supersede_after_first)
    ans = state.render("lib/multi", {"w": 6.0})
    assert ans == {"ok": False, "superseded": True, "model_id": "lib/multi"}
    assert meshed == 1
    assert len(state._render_cache) == 0

    # A late close_model(A) arriving from another thread during render(B) must NOT supersede render(B)
    # or wipe B's last_build once it runs.
    import threading

    monkeypatch.setattr(tessellate, "_mesh_part", real_mesh_part)
    state.render("lib/multi", {"w": 5.0})
    entered_b = threading.Event()
    close_started = threading.Event()
    close_done = threading.Event()

    def close_a_thread() -> None:
        entered_b.wait(timeout=5.0)
        close_started.set()
        state.close_model("lib/multi")
        close_done.set()

    def pause_mid_b(*args: Any, **kwargs: Any) -> Any:
        entered_b.set()
        close_started.wait(timeout=5.0)
        # Give close_model(A) a moment to record _closed_seq before tessellation finishes.
        deadline = threading.Event()
        for _ in range(20):
            with state._seq_lock:
                if "lib/multi" in state._closed_seq:
                    break
            deadline.wait(0.01)
        return real_mesh_part(*args, **kwargs)

    monkeypatch.setattr(tessellate, "_mesh_part", pause_mid_b)
    closer = threading.Thread(target=close_a_thread)
    closer.start()
    b_res = state.render("lib/other", {"w": 7.0})
    closer.join(timeout=5.0)
    assert close_done.is_set()
    assert b_res["ok"] is True and b_res["bbox"]["dx"] == pytest.approx(7.0)
    assert state.last_build.get("model_id") == "lib/other"

    # Closing the same model during its own render DOES supersede it.
    closed_same = False

    def close_same_mid_render(*args: Any, **kwargs: Any) -> Any:
        nonlocal closed_same
        if not closed_same:
            closed_same = True
            with state._seq_lock:
                state._closed_seq["lib/other"] = max(state._closed_seq.get("lib/other", 0), state._render_seq)
        return real_mesh_part(*args, **kwargs)

    monkeypatch.setattr(tessellate, "_mesh_part", close_same_mid_render)
    same_res = state.render("lib/other", {"w": 8.0})
    assert same_res == {"ok": False, "superseded": True, "model_id": "lib/other"}
