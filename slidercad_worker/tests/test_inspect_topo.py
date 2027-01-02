"""Exact B-Rep face and edge inspection for viewport selection."""

from __future__ import annotations

import array
import base64
import json
import subprocess
import sys
from pathlib import Path

import pytest

from conftest import REPO_ROOT, http_request, running_worker_server
from slidercad_worker import cad_warmup, drawn, errors, inspect_topo, tessellate
from slidercad_worker.drawn import MAX_DRAWN, DrawnCache
from slidercad_worker.state import WorkerState


def _decode_uint32(encoded: dict[str, str]) -> list[int]:
    raw = base64.b64decode(encoded["buffer"])
    arr = array.array("I")
    arr.frombytes(raw)
    if sys.byteorder != "little":
        arr.byteswap()
    return list(arr)


# GeomAbs_SurfaceType / GeomAbs_CurveType integer codes used by ocp_tessellate
_FACE_TYPE_TO_NAME = {
    0: "plane",
    1: "cylinder",
    2: "cone",
    3: "sphere",
    4: "torus",
    5: "bezier",
    6: "bspline",
    7: "revolution",
    8: "extrusion",
    9: "offset",
    10: "other",
}
_EDGE_TYPE_TO_NAME = {
    0: "line",
    1: "circle",
    2: "ellipse",
    3: "hyperbola",
    4: "parabola",
    5: "bezier",
    6: "bspline",
    7: "offset",
    8: "other",
}


def test_inspect_topo_imports_without_build123d_or_ocp() -> None:
    code = (
        "import sys\n"
        f"sys.path.insert(0, {str(REPO_ROOT / 'python')!r})\n"
        "sys.modules['build123d'] = sys.modules['OCP'] = None\n"
        "from slidercad_worker import inspect_topo\n"
        "assert callable(inspect_topo.inspect_element)\n"
    )
    subprocess.run([sys.executable, "-c", code], cwd=REPO_ROOT, check=True)


def test_inspect_element_rejects_bad_kind_and_index() -> None:
    with pytest.raises(errors.HttpError) as exc:
        inspect_topo.inspect_element(object(), part="P", part_id="/M/P", kind="vertex", index=0)
    assert exc.value.status == 400

    for bad_index in (-1, True, "0"):
        with pytest.raises(errors.HttpError) as exc:
            inspect_topo.inspect_element(object(), part="P", part_id="/M/P", kind="face", index=bad_index)  # type: ignore[arg-type]
        assert exc.value.status == 400


@pytest.mark.cad
def test_inspect_planar_face_and_line_edge_on_box() -> None:
    b3d = pytest.importorskip("build123d")
    box = b3d.Box(20, 10, 6, align=(b3d.Align.CENTER, b3d.Align.CENTER, b3d.Align.MIN))

    faces = [
        inspect_topo.inspect_element(box, part="Box", part_id="/Box/Box", kind="face", index=i)
        for i in range(len(box.faces()))
    ]
    top_faces = [f for f in faces if f["normal"] == [0.0, 0.0, 1.0]]
    assert len(top_faces) == 1
    top = top_faces[0]
    assert top["part"] == "Box"
    assert top["part_id"] == "/Box/Box"
    assert "reference" not in top
    assert top["kind"] == "face"
    assert top["geometry"] == "plane"
    assert top["area"] == pytest.approx(200.0, abs=1e-3)
    assert top["center"] == pytest.approx([0.0, 0.0, 6.0], abs=1e-3)
    assert top["bounds"]["min"] == pytest.approx([-10.0, -5.0, 6.0], abs=1e-3)
    assert top["bounds"]["max"] == pytest.approx([10.0, 5.0, 6.0], abs=1e-3)
    assert top["bounds"]["size"] == pytest.approx([20.0, 10.0, 0.0], abs=1e-3)

    edges = [
        inspect_topo.inspect_element(box, part="Box", part_id="/Box/Box", kind="edge", index=i)
        for i in range(len(box.edges()))
    ]
    long_edges = [e for e in edges if pytest.approx(20.0, abs=1e-3) == e["length"]]
    assert len(long_edges) == 4
    edge = long_edges[0]
    assert edge["kind"] == "edge"
    assert edge["geometry"] == "line"
    assert edge["direction"] == [1.0, 0.0, 0.0]
    assert "start" in edge and "end" in edge
    assert edge["center"][0] == pytest.approx(0.0, abs=1e-3)

    with pytest.raises(errors.HttpError) as exc:
        inspect_topo.inspect_element(box, part="Box", part_id="/Box/Box", kind="face", index=99)
    assert exc.value.status == 404


@pytest.mark.cad
def test_inspect_cylindrical_faces_concave_hole_and_convex_pin_and_circle_edge() -> None:
    b3d = pytest.importorskip("build123d")
    plate = b3d.Box(30, 30, 8, align=(b3d.Align.CENTER, b3d.Align.CENTER, b3d.Align.MIN))
    hole = b3d.Cylinder(2.5, 8, align=(b3d.Align.CENTER, b3d.Align.CENTER, b3d.Align.MIN))
    pin = b3d.Pos(8, 0, 8) * b3d.Cylinder(2.0, 6, align=(b3d.Align.CENTER, b3d.Align.CENTER, b3d.Align.MIN))
    part = (plate - hole) + pin

    faces = [
        inspect_topo.inspect_element(part, part="Plate", part_id="/M/Plate", kind="face", index=i)
        for i in range(len(part.faces()))
    ]
    cyls = [f for f in faces if f["geometry"] == "cylinder"]
    concave = [c for c in cyls if c["curvature"] == "concave"]
    convex = [c for c in cyls if c["curvature"] == "convex"]
    assert len(concave) == 1
    assert len(convex) == 1

    h = concave[0]
    assert h["radius"] == pytest.approx(2.5, abs=1e-3)
    assert h["diameter"] == pytest.approx(5.0, abs=1e-3)
    assert h["axis"] == [0.0, 0.0, 1.0]
    assert h["arc_degrees"] == pytest.approx(360.0, abs=1e-2)
    assert h["area"] == pytest.approx(2.0 * 3.14159265 * 2.5 * 8.0, abs=0.05)

    p = convex[0]
    assert p["radius"] == pytest.approx(2.0, abs=1e-3)
    assert p["diameter"] == pytest.approx(4.0, abs=1e-3)
    assert p["axis"] == [0.0, 0.0, 1.0]
    assert p["arc_degrees"] == pytest.approx(360.0, abs=1e-2)

    edges = [
        inspect_topo.inspect_element(part, part="Plate", part_id="/M/Plate", kind="edge", index=i)
        for i in range(len(part.edges()))
    ]
    circles = [e for e in edges if e["geometry"] == "circle" and pytest.approx(5.0, abs=1e-3) == e["diameter"]]
    assert len(circles) >= 2
    circ = circles[0]
    assert circ["radius"] == pytest.approx(2.5, abs=1e-3)
    assert circ["axis"] == [0.0, 0.0, 1.0]
    assert circ["arc_degrees"] == pytest.approx(360.0, abs=1e-2)
    assert circ["center"][:2] == pytest.approx([0.0, 0.0], abs=1e-3)
    assert "start" not in circ and "end" not in circ


@pytest.mark.cad
def test_index_parity_with_ocp_tessellate() -> None:
    b3d = pytest.importorskip("build123d")
    pytest.importorskip("ocp_tessellate")
    cad_warmup.wait()

    plate = b3d.Box(24, 16, 6, align=(b3d.Align.CENTER, b3d.Align.CENTER, b3d.Align.MIN))
    hole = b3d.Pos(4, 2, 0) * b3d.Cylinder(3.0, 6, align=(b3d.Align.CENTER, b3d.Align.CENTER, b3d.Align.MIN))
    # Move the solid off origin to confirm _placement keeps exact index parity.
    moved = b3d.Pos(10, -5, 2) * b3d.Rot(0, 0, 30) * (plate - hole)

    shapes, _, _ = tessellate.tessellate_result(moved, "Bracket")
    [viewer_part] = shapes["parts"]
    tpf = _decode_uint32(viewer_part["shape"]["triangles_per_face"])
    spe = _decode_uint32(viewer_part["shape"]["segments_per_edge"])
    face_types = _decode_uint32(viewer_part["shape"]["face_types"])
    edge_types = _decode_uint32(viewer_part["shape"]["edge_types"])

    _, named = tessellate.named_viewer_parts(moved, "Bracket")
    [(part_id, clean_name, shape, *_)] = named
    assert part_id == viewer_part["id"]
    assert clean_name == viewer_part["name"]

    assert len(tpf) == len(face_types)
    for idx, ftype in enumerate(face_types):
        el = inspect_topo.inspect_element(shape, part=clean_name, part_id=part_id, kind="face", index=idx)
        assert el["geometry"] == _FACE_TYPE_TO_NAME[ftype]

    assert len(spe) == len(edge_types)
    for idx, etype in enumerate(edge_types):
        el = inspect_topo.inspect_element(shape, part=clean_name, part_id=part_id, kind="edge", index=idx)
        assert el["geometry"] == _EDGE_TYPE_TO_NAME[etype]


@pytest.mark.cad
def test_worker_state_inspect_multipart_reference_layout_cache_and_http(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    pytest.importorskip("build123d")
    pytest.importorskip("ocp_tessellate")
    cad_warmup.wait()

    model_src = """
from dataclasses import dataclass
from build123d import Align, Box, Cylinder, Pos, Rot
from slidercad import export_layout, param

@dataclass
class BracketParams:
    width: float = param(20.0, min=10.0, max=60.0, unit="mm")

def create(p: BracketParams):
    base = Box(p.width, 10, 4, align=(Align.CENTER, Align.CENTER, Align.MIN))
    peg = Pos(0, 0, 4) * Cylinder(2.0, 5, align=(Align.CENTER, Align.CENTER, Align.MIN))
    return {"Base": base, "Peg": peg}

def reference(p: BracketParams):
    rail = Pos(0, 0, -4) * Box(30, 6, 4, align=(Align.CENTER, Align.CENTER, Align.MIN))
    return {"Rail": rail}

@export_layout("Print flat")
def print_flat(parts):
    return {"Base": Rot(90, 0, 0) * parts["Base"]}
"""
    (tmp_path / "bracket.py").write_text(model_src, encoding="utf-8")
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])

    rendered = state.render("lib/bracket", {"width": 20.0})
    assert rendered["ok"] is True

    # Immediate inspect on printable part
    resp = state.inspect_selection("lib/bracket", {"width": 20.0}, part_id="/Bracket/Base", kind="face", index=0)
    assert resp["ok"] is True
    assert resp["element"]["part"] == "Base"
    assert resp["element"]["part_id"] == "/Bracket/Base"
    assert "reference" not in resp["element"]

    # Immediate inspect on reference part
    ref_resp = state.inspect_selection("lib/bracket", {"width": 20.0}, part_id="/Bracket/Rail", kind="face", index=0)
    assert ref_resp["ok"] is True
    assert ref_resp["element"]["part"] == "Rail"
    assert ref_resp["element"]["reference"] is True

    # Drawing the parts alone keeps the reference geometry that was drawn for the same values
    state.render("lib/bracket", {"width": 20.0}, include_preview=False)
    rail = {"part_id": "/Bracket/Rail", "kind": "face", "index": 0}
    assert state.inspect_selection("lib/bracket", {"width": 20.0}, **rail)["element"]["reference"] is True

    # Layout inspect returns rotated world-space bounds/normals
    layout_render = state.render("lib/bracket", {"width": 20.0}, layout="print_flat")
    assert layout_render["ok"] is True
    # Base (20 x 10 x 4) rotated 90° around X -> size ~ 20 x 4 x 10 in world space
    layout_faces = [
        state.inspect_selection(
            "lib/bracket", {"width": 20.0}, part_id="/Bracket/Base", kind="face", index=i, layout="print_flat"
        )["element"]
        for i in range(6)
    ]
    z_max = max(f["bounds"]["max"][2] for f in layout_faces)
    z_min = min(f["bounds"]["min"][2] for f in layout_faces)
    assert z_max - z_min == pytest.approx(10.0, abs=1e-3)

    # Going back to earlier values measures what was drawn for them, without another build
    state.render("lib/bracket", {"width": 30.0})
    assert state.render("lib/bracket", {"width": 20.0})["cached"] is True
    with monkeypatch.context() as patched:
        patched.setattr(state, "_assembled", lambda *_: pytest.fail("built again"))
        assert state.inspect_selection("lib/bracket", {"width": 20.0}, **rail)["element"]["part"] == "Rail"

    # An export reads the code again, but leaves what is on screen
    state.export("lib/bracket", {"width": 20.0}, fmt="stl")
    with monkeypatch.context() as patched:
        patched.setattr(state, "_assembled", lambda *_: pytest.fail("built again"))
        assert state.inspect_selection("lib/bracket", {"width": 20.0}, **rail)["element"]["part"] == "Rail"
    state.render("lib/bracket", {"width": 20.0})

    # After many other renders they are built again, as the code is still what was drawn
    for width in range(31, 31 + MAX_DRAWN):
        state.render("lib/bracket", {"width": float(width)})
    assert state.render("lib/bracket", {"width": 20.0})["cached"] is True
    assert state.inspect_selection("lib/bracket", {"width": 20.0}, **rail)["element"]["reference"] is True

    # An index into what was drawn says nothing about code edited since, nor about what was never drawn
    def assert_outdated() -> None:
        with pytest.raises(errors.HttpError) as exc_info:
            state.inspect_selection("lib/bracket", {"width": 20.0}, **rail)
        assert (exc_info.value.status, exc_info.value.extra["code"]) == (409, "view_outdated")

    (tmp_path / "bracket.py").write_text(model_src.replace("Box(30, 6, 4", "Box(32, 6, 4"), encoding="utf-8")
    assert_outdated()
    state.render("lib/bracket", {"width": 20.0})
    assert state.inspect_selection("lib/bracket", {"width": 20.0}, **rail)["ok"] is True
    state.close_model("lib/bracket")
    assert_outdated()

    # HTTP API route POST /models/{id}/inspect
    with running_worker_server(auth_token="tok", libraries=[{"id": "lib", "name": "Lib", "path": str(tmp_path)}]) as (
        server_state,
        token,
        port,
    ):
        for params in ({"width": 20.0}, {}):
            server_state.render("lib/bracket", params)
        headers = {"Authorization": f"Bearer {token}", "Content-Type": "application/json"}
        status, _, raw = http_request(
            port,
            "POST",
            "/models/lib%2Fbracket/inspect",
            headers=headers,
            body=json.dumps({"params": {"width": 20.0}, "part_id": "/Bracket/Base", "kind": "face", "index": 0}).encode(
                "utf-8"
            ),
        )
        assert status == 200
        data = json.loads(raw)
        assert data["ok"] is True
        assert data["element"]["part"] == "Base"

        # 400 on invalid kind / index
        for bad_body in (
            {"params": {}, "part_id": "/Bracket/Base", "kind": "vertex", "index": 0},
            {"params": {}, "part_id": "/Bracket/Base", "kind": "face", "index": -1},
            {"params": {}, "part_id": "/Bracket/Base", "kind": "face", "index": True},
        ):
            status, _, _ = http_request(
                port,
                "POST",
                "/models/lib%2Fbracket/inspect",
                headers=headers,
                body=json.dumps(bad_body).encode("utf-8"),
            )
            assert status == 400

        # 404 on unknown part or out-of-range index
        for missing_body in (
            {"params": {}, "part_id": "/Bracket/NoSuchPart", "kind": "face", "index": 0},
            {"params": {}, "part_id": "/Bracket/Base", "kind": "face", "index": 999},
        ):
            status, _, _ = http_request(
                port,
                "POST",
                "/models/lib%2Fbracket/inspect",
                headers=headers,
                body=json.dumps(missing_body).encode("utf-8"),
            )
            assert status == 404


def test_drawn_shapes_are_kept_within_a_number_of_bytes(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(drawn.reuse, "shape_size", len)
    monkeypatch.setattr(drawn, "MAX_DRAWN_BYTES", 100)
    cache = DrawnCache()

    def put(model_id: str, size: int) -> None:
        cache.put((model_id, "", ""), {"/part": ("part", "x" * size, False)})

    put("a", 40)
    put("b", 40)
    assert (len(cache), cache.bytes) == (2, 80)
    assert cache.get(("a", "", ""))
    put("c", 40)
    assert not cache.get(("b", "", "")), "the least recently used makes way"
    put("big", 500)
    assert (len(cache), cache.bytes) == (1, 500), "what is on screen stays, whatever its size"
    cache.drop_model("big")
    assert (len(cache), cache.bytes) == (0, 0)


@pytest.mark.cad
def test_inspect_cone_has_a_diameter_at_either_end() -> None:
    b3d = pytest.importorskip("build123d")
    sink = b3d.Box(20, 20, 4) - b3d.Cone(2, 4, 4)
    faces = [inspect_topo.inspect_element(sink, part="p", part_id="/p", kind="face", index=i) for i in range(7)]
    (cone,) = [face for face in faces if face["geometry"] == "cone"]
    assert (cone["min_diameter"], cone["max_diameter"]) == (4.0, 8.0)
    assert cone["curvature"] == "concave"
    assert "diameter" not in cone


@pytest.mark.cad
def test_inspect_curved_bounds_stay_exact_after_tessellation(tmp_path: Path) -> None:
    """After render() tessellates a curved shape, inspect_selection still reports exact analytical bounds."""
    model_dir = tmp_path / "cylinder_part"
    model_dir.mkdir()
    (model_dir / "cylinder_part.py").write_text(
        """
from dataclasses import dataclass
from build123d import Align, BuildPart, Cylinder
from slidercad import param


@dataclass
class CylinderPartParams:
    radius: float = param(15.0, min=5.0, max=50.0, unit="mm")
    height: float = param(20.0, min=5.0, max=50.0, unit="mm")


def create(params: CylinderPartParams):
    with BuildPart() as bp:
        Cylinder(params.radius, params.height, align=(Align.CENTER, Align.CENTER, Align.MIN))
    return bp.part
""",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    rendered = state.render("lib/cylinder_part", {"radius": 15.0, "height": 20.0})
    assert rendered["ok"] is True

    part_id = rendered["shapes"]["parts"][0]["id"]
    faces = [
        state.inspect_selection(
            "lib/cylinder_part", {"radius": 15.0, "height": 20.0}, part_id=part_id, kind="face", index=i
        )["element"]
        for i in range(3)
    ]
    cyl_face = next(f for f in faces if f["geometry"] == "cylinder")
    assert cyl_face["diameter"] == pytest.approx(30.0, abs=1e-4)
    assert cyl_face["bounds"]["size"][0] == pytest.approx(30.0, abs=1e-3)
    assert cyl_face["bounds"]["size"][1] == pytest.approx(30.0, abs=1e-3)
    assert cyl_face["bounds"]["size"][2] == pytest.approx(20.0, abs=1e-3)

    edges = [
        state.inspect_selection(
            "lib/cylinder_part", {"radius": 15.0, "height": 20.0}, part_id=part_id, kind="edge", index=i
        )["element"]
        for i in range(3)
    ]
    circ_edge = next(e for e in edges if e["geometry"] == "circle")
    assert circ_edge["diameter"] == pytest.approx(30.0, abs=1e-4)
    assert circ_edge["bounds"]["size"][0] == pytest.approx(30.0, abs=1e-3)
    assert circ_edge["bounds"]["size"][1] == pytest.approx(30.0, abs=1e-3)
