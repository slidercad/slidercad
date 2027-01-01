"""Export layouts in the worker: listing, rendering and exporting them, and what one that fails leaves alone."""

from __future__ import annotations

import io
import json
import struct
import zipfile
from collections.abc import Callable
from pathlib import Path
from typing import Any, NamedTuple

import pytest

from conftest import http_request, running_worker_server
from slidercad_worker import errors, export, tessellate
from slidercad_worker.state import WorkerState

# A model of shapes that are only a name and a place, so that it needs no build123d.
_CLAMP = """
from dataclasses import dataclass
from slidercad import export_layout, param
from parts.lug import lug_flat

CALLS = []

class Shape:
    color, children = None, ()

    def __init__(self, label, at=0):
        self.label, self.at = label, at

@dataclass
class ClampParams:
    width: float = param(10.0)
    kerf: float = param(0.1)

def create(params: ClampParams):
    CALLS.append("create")
    return {"Jaw": Shape("jaw"), "Lug": Shape("lug")}

def reference(params: ClampParams):
    CALLS.append("reference")
    return Shape("rail")

def export_filename(params: ClampParams) -> str:
    return f"clamp_{params.width:.0f}"

@export_layout("3D print")
def print_flat(parts, params):
    \"\"\"Both on their strongest side.\"\"\"
    CALLS.append(("print_flat", params.kerf))
    parts["Jaw"].at = 90
    return lug_flat(parts)

@export_layout("Mill, side 2", arrange=False)
def mill_back(parts):
    if FAILS:
        raise ValueError("no such side")
    return parts["Jaw"]

flat_again = print_flat
FAILS = False
"""

_LUG = """
__role__ = "component"
from slidercad import export_layout

def create(size: float = 3.0):
    return size

@export_layout("Lug, flat")
def lug_flat(parts):
    return parts
"""

ID = "lib/clamp"
VALUES = {"width": 20.0, "kerf": 0.2}


@pytest.fixture
def library(tmp_path: Path) -> Path:
    root = tmp_path / "lib"
    (root / "parts").mkdir(parents=True)
    (root / "clamp.py").write_text(_CLAMP, encoding="utf-8")
    (root / "parts" / "lug.py").write_text(_LUG, encoding="utf-8")
    return root


@pytest.fixture
def drawn(monkeypatch: pytest.MonkeyPatch) -> list[dict[str, Any]]:
    """What was tessellated, by each render: `jaw@90` is the jaw, moved to 90."""
    calls: list[dict[str, Any]] = []

    def tessellate_result(
        result: Any, name: str, *, preview_result: Any = None, meshes: Any = None, **_kwargs: Any
    ) -> Any:
        shapes = [f"{shape.label}@{shape.at}" for _, shape, *_ in tessellate.collect_named_parts(result, name)]
        calls.append({"shapes": shapes, "reference": preview_result is not None})
        return {"parts": []}, {}, []

    monkeypatch.setattr(tessellate, "tessellate_result", tessellate_result)
    return calls


@pytest.fixture
def written(monkeypatch: pytest.MonkeyPatch) -> None:
    """Have an exported file hold the parts that went in it."""

    def write(result: Any, fmt: str, path: Path, **_: Any) -> None:
        names = [f"{shape.label}@{shape.at}" for _, shape, *_ in tessellate.collect_named_parts(result, "model")]
        path.write_text(" ".join(names), encoding="utf-8")

    monkeypatch.setattr(export, "export_shape_to_file", write)


@pytest.fixture
def state(library: Path, cad_available: None, monkeypatch: pytest.MonkeyPatch) -> WorkerState:
    # Setting parts on the bed takes real shapes.
    monkeypatch.setattr("slidercad.layouts.arrange_items", lambda result, _: result)
    return WorkerState([{"id": "lib", "name": "Lib", "path": str(library)}])


def _module(state: WorkerState) -> Any:
    return state.load_model_module(ID)[1]


def _refused(status: int, call: Callable[[], Any]) -> str:
    with pytest.raises(errors.HttpError) as caught:
        call()
    assert caught.value.status == status
    return caught.value.message


# --- The schema ---


def test_the_schema_lists_the_models_own_layouts(state: WorkerState, library: Path) -> None:
    assert state.get_schema(ID)["layouts"] == [
        {
            "key": "print_flat",
            "label": "3D print",
            "description": "Both on their strongest side.",
            "arrange": True,
        },
        {"key": "mill_back", "label": "Mill, side 2", "description": "", "arrange": False},
    ]
    (library / "script.py").write_text("from build123d import Box\nshow(Box(1, 1, 1))\n", encoding="utf-8")
    (library / "size.presets.json").write_text('{"presets": {"m3": {"label": "M3", "params": {"d": 3}}}}')
    (library / "size.py").write_text(
        '__role__ = "spec"\nfrom dataclasses import dataclass\n@dataclass\nclass SizeParams:\n    d: float\n',
        encoding="utf-8",
    )
    state.discover_models()
    for name in ("script", "size"):
        assert state.get_schema(f"lib/{name}")["layouts"] == []


def test_a_layout_that_needs_params_the_model_has_not(state: WorkerState, library: Path) -> None:
    source = (
        "from slidercad import export_layout\n"
        "class S:\n    label, color, children, at = 's', None, (), 0\n"
        "def create(size: float = 1.0): return S()\n"
        "@export_layout('Flat')\ndef flat(parts, params{}): return parts\n"
    )
    for name, default in (("needs", ""), ("optional", "=None")):
        (library / f"{name}.py").write_text(source.format(default), encoding="utf-8")
    state.discover_models()
    for call in (
        lambda: state.get_schema("lib/needs"),
        lambda: state.apply_layout("lib/needs", "flat", None, None),
        lambda: state.render("lib/needs", {}, layout="flat"),
    ):
        message = _refused(422, call)
        assert "'flat'" in message and "def flat(parts):" in message and "default" in message
    assert [layout["key"] for layout in state.get_schema("lib/optional")["layouts"]] == ["flat"]
    assert state.apply_layout("lib/optional", "flat", "shape", None) == "shape"


# --- Parts by name ---


class _Pair(NamedTuple):
    top: Any
    label: Any


def test_the_fields_of_a_namedtuple_name_its_parts() -> None:
    from types import SimpleNamespace

    a, b = SimpleNamespace(label="", color=None), SimpleNamespace(label="own", color=None)
    names = [
        [name for name, *_ in tessellate.collect_named_parts(result, "Model")]
        for result in (_Pair(a, b), {"pair": _Pair(a, b)}, [_Pair(a, [b, a])], tessellate.CapturedShape(_Pair(a, b)))
    ]
    assert names == [["top", "label"], ["top", "label"], ["top", "own", "label_2"], ["top", "label"]]


# --- Rendering ---


def test_rendering_layouts_builds_the_model_once(state: WorkerState, drawn: list[dict[str, Any]]) -> None:
    assembled = state.render(ID, VALUES)
    flat = state.render(ID, VALUES, layout="print_flat")
    mill = state.render(ID, VALUES, layout="mill_back")

    assert _module(state).CALLS == ["create", "reference", ("print_flat", 0.2)]
    assert [call["shapes"] for call in drawn] == [["jaw@0", "lug@0"], ["jaw@90", "lug@0"], ["jaw@0"]]
    assert [call["reference"] for call in drawn] == [True, False, False]
    assert [r["export_filename"] for r in (assembled, flat, mill)] == [
        "clamp_20_assembled",
        "clamp_20",
        "clamp_20_mill_back",
    ]
    assert [r["parts"] for r in (assembled, flat, mill)] == [["Jaw", "Lug"], ["Jaw", "Lug"], ["jaw"]]

    # Each is kept, and "assembled" is the same as no layout.
    for layout in ("", "assembled", "print_flat", "mill_back"):
        assert state.render(ID, VALUES, layout=layout)["cached"]
    assert (ID, json.dumps(VALUES, sort_keys=True), False, "print_flat") in state._render_cache
    assert len(drawn) == 3


def test_a_layout_that_fails_leaves_the_assembled_parts(
    state: WorkerState, library: Path, drawn: list[dict[str, Any]]
) -> None:
    (library / "clamp.py").write_text(_CLAMP.replace("FAILS = False", "FAILS = True"), encoding="utf-8")
    state.render(ID, VALUES)

    def assert_fails(call: Callable[[], Any]) -> None:
        with pytest.raises(errors.LayoutError, match="no such side") as caught:
            call()
        assert (caught.value.layout, type(caught.value.original)) == ("mill_back", ValueError)

    assert_fails(lambda: state.render(ID, VALUES, layout="mill_back"))
    state._render_cache.clear()
    assert state.render(ID, VALUES)["ok"] and state.render(ID, VALUES, layout="print_flat")["ok"]
    assert _module(state).CALLS.count("create") == 1
    assert drawn[1]["shapes"] == ["jaw@0", "lug@0"]
    assert_fails(lambda: state.export(ID, VALUES, "stl", layout="mill_back"))


def test_unknown_layouts_are_refused_without_a_build(state: WorkerState, library: Path) -> None:
    (library / "script.py").write_text("from build123d import Box\nshow(Box(1, 1, 1))\n", encoding="utf-8")
    state.discover_models()
    for model_id in (ID, "lib/script"):
        for call in (
            lambda model_id=model_id: state.render(model_id, {}, layout="nope"),
            lambda model_id=model_id: state.export(model_id, {}, "stl", layout="nope"),
            lambda model_id=model_id: state.get_export_filename(model_id, {}, layout="nope"),
        ):
            assert "Unknown export layout 'nope' (available: assembled" in _refused(400, call)
    assert "create" not in _module(state).CALLS


# --- Exporting ---


def test_export_names(state: WorkerState, library: Path) -> None:
    names = {
        layout: state.get_export_filename(ID, VALUES, layout=layout)["export_filename"]
        for layout in ("", "assembled", "print_flat", "mill_back")
    }
    assert names == {
        "": "clamp_20_assembled",
        "assembled": "clamp_20_assembled",
        "print_flat": "clamp_20",
        "mill_back": "clamp_20_mill_back",
    }
    (library / "plain.py").write_text("import types\ndef create(d: float = 1.0): ...\n", encoding="utf-8")
    state.discover_models()
    assert state.get_export_filename("lib/plain", {})["export_filename"] == "plain"
    assert state.get_export_filename("lib/plain", {}, layout="assembled")["export_filename"] == "plain"


def test_exporting_a_layout_and_some_of_its_parts(state: WorkerState, written: None, tmp_path: Path) -> None:
    assert state.export(ID, VALUES, "stl") == (None, b"jaw@0 lug@0")
    assert state.export(ID, VALUES, "stl", layout="print_flat") == (None, b"jaw@90 lug@0")
    assert state.export(ID, VALUES, "stl", layout="print_flat", parts=["Lug"]) == (None, b"lug@0")
    # In the model's order, each once.
    assert state.export(ID, VALUES, "stl", parts=["Lug", "Jaw", "Lug"]) == (None, b"jaw@0 lug@0")
    out = tmp_path / "out" / "one.stl"
    assert state.export(ID, VALUES, "stl", str(out), parts=["Jaw"])[0] == {"ok": True, "path": str(out), "size": 5}
    assert _module(state).CALLS.count("create") == 1


@pytest.mark.parametrize("parts", [[], ["Jaw", 3], "Jaw", ["Nut"], ["jaw"]])
def test_parts_that_are_not_there_are_refused(state: WorkerState, written: None, parts: Any) -> None:
    for separate in (True, False):
        message = _refused(400, lambda s=separate: state.export(ID, VALUES, "stl", parts=parts, separate_files=s))
        assert "part" in message
        if parts in (["Nut"], ["jaw"]):
            assert "available: Jaw, Lug" in message


def test_one_file_per_part(state: WorkerState, written: None, tmp_path: Path) -> None:
    out = tmp_path / "new" / "folder"
    info, raw = state.export(ID, VALUES, "stl", layout="print_flat", separate_files=True, output_dir=str(out))
    assert raw is None
    assert info == {
        "ok": True,
        "output_dir": str(out),
        "files": [
            {"part": "Jaw", "path": str(out / "clamp_20_jaw.stl"), "size": 6},
            {"part": "Lug", "path": str(out / "clamp_20_lug.stl"), "size": 5},
        ],
    }
    options: dict[str, Any] = {"separate_files": True, "output_dir": str(out), "stem_override": "mine"}
    info, _ = state.export(ID, VALUES, "step", parts=["Lug"], **options)
    assert info is not None and [Path(file["path"]).name for file in info["files"]] == ["mine_lug.step"]

    info, raw = state.export(ID, VALUES, "stl", separate_files=True)
    assert info is None and raw is not None
    with zipfile.ZipFile(io.BytesIO(raw)) as archive:
        contents = {name: archive.read(name) for name in archive.namelist()}
        assert {entry.compress_type for entry in archive.infolist()} == {zipfile.ZIP_DEFLATED}
    assert contents == {"clamp_20_assembled_jaw.stl": b"jaw@0", "clamp_20_assembled_lug.stl": b"lug@0"}

    one_file = str(out / "x.stl")
    _refused(400, lambda: state.export(ID, VALUES, "stl", one_file, separate_files=True))
    _refused(400, lambda: state.export(ID, VALUES, "stl", one_file, separate_files=True, output_dir=str(out)))
    _refused(400, lambda: state.export(ID, VALUES, "stl", output_dir=str(out)))


def test_part_files_replace_others_only_when_told_to(state: WorkerState, written: None, tmp_path: Path) -> None:
    lug = tmp_path / "clamp_20_lug.stl"
    lug.write_text("mine", encoding="utf-8")
    options: dict[str, Any] = {"layout": "print_flat", "separate_files": True, "output_dir": str(tmp_path)}
    with pytest.raises(errors.HttpError) as refused:
        state.export(ID, VALUES, "stl", **options)
    assert (refused.value.status, refused.value.extra) == (409, {"existing": ["clamp_20_lug.stl"]})
    assert lug.read_text(encoding="utf-8") == "mine" and list(tmp_path.glob("*.stl")) == [lug]

    # Only the parts that are exported count.
    state.export(ID, VALUES, "stl", parts=["Jaw"], **options)
    assert lug.read_text(encoding="utf-8") == "mine"
    state.export(ID, VALUES, "stl", replace_existing=True, **options)
    assert lug.read_bytes() == b"lug@0"


def test_part_files_have_names_of_their_own() -> None:
    items = [(name, None) for name in ("clip", "clip_2", "Clip", "Top / Lid", "???")]
    assert list(export.part_filenames("box", items, "stl").values()) == [
        "box_clip.stl",
        "box_clip_2.stl",
        "box_clip_3.stl",
        "box_lid.stl",
        "box_part.stl",
    ]


# --- Over HTTP ---


def test_the_api_takes_layouts(
    library: Path,
    cad_available: None,
    drawn: list[dict[str, Any]],
    written: None,
    monkeypatch: pytest.MonkeyPatch,
    tmp_path: Path,
) -> None:
    monkeypatch.setattr("slidercad.layouts.arrange_items", lambda result, _: result)
    with running_worker_server([{"id": "lib", "name": "Lib", "path": str(library)}]) as (_, token, port):

        def post(action: str, **body: Any) -> tuple[int, dict[str, str], bytes]:
            headers = {"Authorization": f"Bearer {token}"}
            return http_request(
                port, "POST", f"/models/lib%2Fclamp/{action}", headers=headers, body={"params": VALUES, **body}
            )

        def answer(action: str, **body: Any) -> dict[str, Any]:
            status, _, raw = post(action, **body)
            assert status == 200, raw
            return json.loads(raw)

        # Without a layout it is always the assembled parts, though an export dialog may start on another.
        for assembled in ({}, {"layout": ""}, {"layout": None}, {"layout": "assembled"}):
            assert answer("render", **assembled)["export_filename"] == "clamp_20_assembled"
            assert answer("export-name", **assembled)["export_filename"] == "clamp_20_assembled"
            assert post("export", format="stl", **assembled)[2] == b"jaw@0 lug@0"
        assert answer("render", layout="print_flat")["parts"] == ["Jaw", "Lug"]
        assert answer("export-name", layout="mill_back")["export_filename"] == "clamp_20_mill_back"

        status, headers, raw = post("export", format="stl", layout="print_flat", parts=["Jaw"])
        assert (status, headers["content-type"], raw) == (200, "application/octet-stream", b"jaw@90")
        status, headers, raw = post("export", format="stl", separate_files=True)
        assert (status, headers["content-type"], raw[:2]) == (200, "application/zip", b"PK")
        out = str(tmp_path / "out")
        assert len(answer("export", format="stl", separate_files=True, output_dir=out)["files"]) == 2

        again = {"format": "stl", "separate_files": True, "output_dir": out}
        status, _, raw = post("export", **again)
        assert (status, len(json.loads(raw)["existing"])) == (409, 2)
        assert len(answer("export", replace_existing=True, **again)["files"]) == 2

        named = {"format": "stl", "layout": "print_flat", "separate_files": True, "stem_override": "mine"}
        files = answer("export", output_dir=out, **named)["files"]
        assert [Path(file["path"]).name for file in files] == ["mine_jaw.stl", "mine_lug.stl"]
        with zipfile.ZipFile(io.BytesIO(post("export", **named)[2])) as archive:
            assert archive.namelist() == ["mine_jaw.stl", "mine_lug.stl"]

        for action, wrong in [
            ("render", {"layout": "nope"}),
            ("render", {"layout": 3}),
            ("export-name", {"layout": "nope"}),
            ("export", {"format": "stl", "layout": "nope"}),
            ("export", {"format": "stl", "parts": []}),
            ("export", {"format": "stl", "parts": "Jaw"}),
            ("export", {"format": "stl", "parts": ["Nut"]}),
            ("export", {"format": "stl", "separate_files": "yes"}),
            ("export", {"format": "stl", "separate_files": True, "output_path": out}),
            ("export", {"format": "stl", "separate_files": True, "stem_override": 3}),
        ]:
            assert post(action, **wrong)[0] == 400, wrong

        (library / "clamp.py").write_text(_CLAMP.replace("FAILS = False", "FAILS = True"), encoding="utf-8")
        assert not answer("render")["cached"]
        for action in ("render", "export"):
            status, _, raw = post(action, format="stl", layout="mill_back")
            body = json.loads(raw)
            assert (status, body["stage"], body["error"]) == (500, "layout", "no such side")
            assert body["traceback"].endswith("ValueError: no such side\n") and "LayoutError" not in body["traceback"]
            assert answer("render")["cached"] is (action == "render")


# --- With real shapes ---


@pytest.mark.cad
def test_real_parts_are_arranged_and_exported(tmp_path: Path) -> None:
    from build123d import Mesher, import_step

    root = tmp_path / "lib"
    root.mkdir()
    (root / "clips.py").write_text(
        "from build123d import Box, Compound, Pos\n"
        "from slidercad import export_layout\n"
        "def create(size: float = 4.0):\n"
        "    clip = Pos(0, 0, 50) * Box(size, 2, 2)\n"
        "    clip.label = 'clip'\n"
        "    pair = Pos(0, 30, 0) * Compound(label='pair', children=[Box(2, 2, 2), Pos(5, 0, 0) * Box(2, 2, 2)])\n"
        "    return [clip, clip, pair]\n"
        "@export_layout('3D print')\n"
        "def flat(parts):\n"
        "    return parts\n",
        encoding="utf-8",
    )
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(root)}])

    def corners(path: Path) -> list[tuple[float, ...]]:
        if path.suffix == ".stl":  # as reading it drops one of two clips in the same place
            floats = [struct.unpack_from("<12f", path.read_bytes(), at) for at in range(84, path.stat().st_size, 50)]
            return [facet[i : i + 3] for facet in floats for i in (3, 6, 9)]
        read = [import_step(str(path))] if path.suffix == ".step" else Mesher().read(str(path))
        return [(v.X, v.Y, v.Z) for shape in read for v in shape.vertices()]

    def bounds(path: Path) -> tuple[float, ...]:
        axes = list(zip(*corners(path), strict=True))
        return (*map(min, axes), *map(max, axes))

    # Clips of 4 mm and a pair of 7, with 8 between them, are 31 mm.
    row = pytest.approx((-15.5, -1, 0, 15.5, 1, 2), abs=1e-3)
    for fmt in ("step", "stl", "3mf"):
        for name, layout, expected in [
            ("row", "flat", row),
            ("assembled", "", pytest.approx((-2, -1, -1, 6, 31, 51), abs=1e-3)),
        ]:
            path = tmp_path / f"{name}.{fmt}"
            state.export("lib/clips", {}, fmt, str(path), layout=layout)
            assert bounds(path) == expected, path.name

        pair = tmp_path / f"pair.{fmt}"
        state.export("lib/clips", {}, fmt, str(pair), layout="flat", parts=["pair"])
        assert bounds(pair) == pytest.approx((8.5, -1, 0, 15.5, 1, 2), abs=1e-3)

        info, _ = state.export("lib/clips", {}, fmt, layout="flat", separate_files=True, output_dir=str(tmp_path))
        assert info is not None
        paths = [Path(file["path"]) for file in info["files"]]
        assert [path.stem for path in paths] == ["clips_clip", "clips_clip_2", "clips_pair"]
        assert bounds(paths[1]) == pytest.approx((-3.5, -1, 0, 0.5, 1, 2), abs=1e-3)
        assert bounds(paths[2]) == pytest.approx((8.5, -1, 0, 15.5, 1, 2), abs=1e-3)


@pytest.mark.cad
def test_real_layouts_are_drawn_where_they_are(tmp_path: Path) -> None:
    pytest.importorskip("ocp_tessellate")
    (tmp_path / "peg.py").write_text(
        "from build123d import Box, Pos\n"
        "from slidercad import export_layout\n"
        "def create(size: float = 4.0):\n"
        "    return {'Peg': Pos(0, 0, 50) * Box(size, 2, 2)}\n"
        "@export_layout('3D print')\n"
        "def flat(parts):\n"
        "    return parts\n",
        encoding="utf-8",
    )
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    heights = [state.render("lib/peg", {}, layout=layout)["bbox"]["zmin"] for layout in ("", "flat", "assembled")]
    assert heights == pytest.approx([49, 0, 49], abs=1e-3)
