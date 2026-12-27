from __future__ import annotations

import json
import struct
import zlib
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import pytest

try:
    import numpy as np
except ModuleNotFoundError:
    np = None  # type: ignore[assignment]

from slidercad_cli import geometry
from slidercad_cli import preview as cli_preview
from slidercad_cli import render as cli_render
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker.state import WorkerState

_REPO_ROOT = Path(__file__).resolve().parents[2]


def _make_cube_part(
    center: tuple[float, float, float] = (0.0, 0.0, 0.0),
    size: float = 10.0,
    rgb: tuple[int, int, int] = (85, 160, 227),
    is_reference: bool = False,
    alpha: float = 1.0,
) -> cli_render.MeshPart:
    h = size * 0.5
    verts, tris = _box_mesh([c - h for c in center], [c + h for c in center])
    edge_pairs = [
        (0, 1),
        (1, 2),
        (2, 3),
        (3, 0),
        (4, 5),
        (5, 6),
        (6, 7),
        (7, 4),
        (0, 4),
        (1, 5),
        (2, 6),
        (3, 7),
    ]
    edges = [np.array([verts[a], verts[b]], dtype=np.float64) for a, b in edge_pairs]
    return cli_render.MeshPart(
        vertices=verts, triangles=tris, edges=edges, rgb=rgb, is_reference=is_reference, alpha=alpha, solids=(12,)
    )


# The six faces of a box as corner numbers, wound to face out. Corners count x, then y, then z.
_BOX_FACES = ((0, 2, 3, 1), (4, 5, 7, 6), (0, 1, 5, 4), (2, 6, 7, 3), (0, 4, 6, 2), (1, 3, 7, 5))


def _box_mesh(low: Any, high: Any, skip: tuple[int, ...] = ()) -> tuple[np.ndarray, np.ndarray]:
    """A box's corners and triangles, without the faces numbered in `skip` (0 is the bottom)."""
    verts = np.array([[(high if i >> axis & 1 else low)[axis] for axis in range(3)] for i in range(8)], dtype=float)
    tris = [t for n, (a, b, c, d) in enumerate(_BOX_FACES) if n not in skip for t in ((a, b, c), (a, c, d))]
    return verts, np.array(tris)


def _solid(*meshes: tuple[np.ndarray, np.ndarray], rgb: tuple[int, int, int] = (200, 60, 60)) -> cli_render.MeshPart:
    """One solid from several surfaces."""
    offsets = np.cumsum([0, *(len(v) for v, _ in meshes[:-1])])
    triangles = np.concatenate([tris + offset for (_, tris), offset in zip(meshes, offsets, strict=True)])
    vertices = np.concatenate([v for v, _ in meshes])
    return cli_render.MeshPart(vertices, triangles, [], rgb, solids=(len(triangles),))


def _cavity(low: Any, high: Any, skip: tuple[int, ...] = ()) -> tuple[np.ndarray, np.ndarray]:
    """The inside of a hole in a solid, whose faces point into the hole."""
    verts, tris = _box_mesh(low, high, skip)
    return verts, tris[:, ::-1]


def _draw(*parts: cli_render.MeshPart, width: int = 384, axis: str = "y") -> dict[str, np.ndarray]:
    """Each view's tile, with the section through the middle."""
    printable = [p.vertices for p in parts if not p.is_reference]
    low, high = np.min(np.vstack(printable), axis=0), np.max(np.vstack(printable), axis=0)
    bounds = geometry.Bounds(tuple(low), tuple(high))
    section = cli_render.Section(axis, float((low + high)["xyz".index(axis)] / 2))
    sheet, _ = cli_render.render_contact_sheet(parts, bounds, section, width)
    tile = width // 3
    return {
        name: sheet[row * tile + 1 : (row + 1) * tile, column * tile + 1 : (column + 1) * tile]
        for row, names in enumerate(cli_render.VIEWS)
        for column, name in enumerate(names)
    }


def _has(tile: np.ndarray, rgb: Any) -> int:
    return int(np.all(tile == rgb, axis=2).sum())


def _decode_png(raw: bytes) -> tuple[int, int, np.ndarray]:
    assert raw[:8] == b"\x89PNG\r\n\x1a\n"
    pos = 8
    width = height = 0
    idat_parts: list[bytes] = []
    while pos < len(raw):
        length = struct.unpack(">I", raw[pos : pos + 4])[0]
        tag = raw[pos + 4 : pos + 8]
        data = raw[pos + 8 : pos + 8 + length]
        pos += 12 + length
        if tag == b"IHDR":
            width, height, bit_depth, color_type, *_ = struct.unpack(">IIBBBBB", data)
            assert bit_depth == 8
            assert color_type == 2
        elif tag == b"IDAT":
            idat_parts.append(data)
        elif tag == b"IEND":
            break
    decompressed = zlib.decompress(b"".join(idat_parts))
    rows = np.frombuffer(decompressed, dtype=np.uint8).reshape(height, width * 3 + 1)
    assert np.all(rows[:, 0] == 0)
    return width, height, rows[:, 1:].reshape(height, width, 3)


def _write_basic_library(tmp_path: Path, *, with_presets: bool = True) -> tuple[Path, Path]:
    lib = tmp_path / "lib"
    model_dir = lib / "box"
    model_dir.mkdir(parents=True)
    (lib / "library.json").write_text('{"id": "test-lib"}\n', encoding="utf-8")
    model_py = model_dir / "box.py"
    model_py.write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import param\n\n"
        "@dataclass\n"
        "class BoxParams:\n"
        '    width: float = param(10.0, min=1.0, max=100.0, unit="mm")\n\n'
        "def create_box(params: BoxParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    if with_presets:
        (model_dir / "presets.json").write_text(
            json.dumps(
                {
                    "base": {"label": "Default 10mm", "description": "Standard box"},
                    "presets": {
                        "wide": {"label": "Wide", "params": {"width": 40.0}},
                    },
                }
            ),
            encoding="utf-8",
        )
    return lib, model_py


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_png_round_trip(tmp_path: Path) -> None:
    arr = np.zeros((12, 16, 3), dtype=np.uint8)
    arr[0:6, :, 0] = 200
    arr[6:12, :, 1] = 150
    arr[:, 8:16, 2] = 90
    out = tmp_path / "out.png"
    cli_render.write_png(out, arr)
    w, h, decoded = _decode_png(out.read_bytes())
    assert (w, h) == (16, 12)
    assert np.array_equal(decoded, arr)


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_views_show_a_pocket_underneath_and_the_walls_of_a_section() -> None:
    low, high = (0, 0, 0), (20, 20, 10)
    solid = _draw(_solid(_box_mesh(low, high)))
    # A pocket up into the bottom: only the view from below can tell.
    ring = [((0, 0), (20, 5)), ((0, 15), (20, 20)), ((0, 5), (5, 15)), ((15, 5), (20, 15))]
    bottom = [_box_mesh((*a, 0), (*b, 1), skip=(1, 2, 3, 4, 5)) for a, b in ring]
    pocketed = _draw(_solid(_box_mesh(low, high, skip=(0,)), *bottom, _cavity((5, 5, 0), (15, 15, 6), skip=(0,))))
    assert not np.array_equal(pocketed["below"], solid["below"])
    assert np.array_equal(pocketed["front"], solid["front"])
    assert np.array_equal(pocketed["top"], solid["top"])

    # A closed hollow box looks solid from outside, and only the section shows its walls.
    hollow = _draw(_solid(_box_mesh(low, high), _cavity((2, 2, 2), (18, 18, 8))))
    for name in ("iso", "front", "right", "below", "top"):
        assert np.array_equal(hollow[name], solid[name])
    cut = np.round(np.array((200, 60, 60)) * 0.45 + 255 * 0.55)
    middle = hollow["section"].shape[0] // 2 + 4, hollow["section"].shape[1] // 2
    assert _has(solid["section"], cut) > _has(hollow["section"], cut) > 100
    assert np.array_equal(solid["section"][middle], cut)
    assert not np.array_equal(hollow["section"][middle], cut)
    assert not _has(hollow["front"], cut)


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_nearer_surfaces_hide_farther_ones() -> None:
    def triangle(y: float, size: float, rgb: tuple[int, int, int]) -> cli_render.MeshPart:
        verts = np.array([[-size, y, -size], [size, y, -size], [0.0, y, size]])
        return cli_render.MeshPart(verts, np.array([[0, 1, 2]]), [], rgb)

    # From the front -Y is nearer. A large triangle behind a small one, whichever is drawn first.
    near, far = triangle(-10.0, 1.0, (20, 40, 220)), triangle(10.0, 20.0, (220, 20, 20))
    for parts in ((near, far), (far, near)):
        front = _draw(*parts, width=600)["front"]
        row, column = front.shape[0] // 2 + 5, front.shape[1] // 2
        assert front[row, column, 2] > front[row, column, 0]
        assert front[row, column + 20, 0] > front[row, column + 20, 2]


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_reference_blending_and_framing() -> None:
    solid_cube = _make_cube_part(size=10.0, rgb=(200, 80, 40))

    # In the front view the reference cube covers the printable one.
    def front_red_minus_blue(alpha: float) -> int:
        ref = _make_cube_part(center=(0.0, -15.0, 0.0), size=10.0, rgb=(140, 148, 163), is_reference=True, alpha=alpha)
        front = _draw(solid_cube, ref)["front"]
        pixel = front[front.shape[0] // 2, front.shape[1] // 2 + 3]
        return int(pixel[0]) - int(pixel[2])

    assert front_red_minus_blue(0.25) > front_red_minus_blue(0.6) > 0  # the orange part shows through
    assert front_red_minus_blue(1.0) < 0  # a solid reference hides it

    # Large surroundings shrink the part only so far.
    bounds = geometry.Bounds((-5.0, -5.0, -5.0), (5.0, 5.0, 5.0))
    section = cli_render.Section("y", 0.0)
    huge = _make_cube_part(center=(500.0, 0.0, 0.0), size=400.0, is_reference=True, alpha=0.25)
    _, alone = cli_render.render_contact_sheet([solid_cube], bounds, section, 384)
    _, surrounded = cli_render.render_contact_sheet([solid_cube, huge], bounds, section, 384)
    assert surrounded == pytest.approx(alone / 1.6)


def _line_part(*points: tuple[float, float, float]) -> cli_render.MeshPart:
    """Reference geometry that is only a line, as the app would show it by default."""
    no_vertices, no_triangles = np.empty((0, 3)), np.empty((0, 3), dtype=np.int64)
    line = np.array(points, dtype=np.float64)
    return cli_render.MeshPart(no_vertices, no_triangles, [line], (140, 148, 163), is_reference=True, alpha=0.25)


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_a_reference_of_only_lines_is_drawn() -> None:
    cube, grey = _make_cube_part(size=10.0), cli_render._REF_EDGE_RGB
    # The front view looks along +Y, so -Y is in front of the cube.
    before = _draw(cube, _line_part((-3.0, -8.0, 1.0), (3.0, -8.0, 1.0)))
    behind = _draw(cube, _line_part((-3.0, 8.0, 1.0), (3.0, 8.0, 1.0)))
    beside = _draw(cube, _line_part((8.0, 0.0, -3.0), (8.0, 0.0, 3.0)))
    assert _has(before["front"], grey) > 20
    assert _has(behind["front"], grey) == 0
    assert _has(behind["top"], grey) > 20  # past the cube's edge, over the background
    assert _has(beside["front"], grey) > 20
    # A section through the middle removes what is on the viewer's side of it.
    assert _has(before["section"], grey) == 0
    assert _has(beside["section"], grey) > 20


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_a_shape_without_faces_is_not_tessellated() -> None:
    def tessellate(tolerance: float) -> None:
        raise AssertionError("there is nothing to tessellate")

    line = SimpleNamespace(solids=list, faces=list, tessellate=tessellate)
    vertices, triangles, solids = cli_preview._mesh(line, 0.1)
    assert (vertices.shape, vertices.dtype) == ((0, 3), np.float64)
    assert (triangles.shape, triangles.dtype) == ((0, 3), np.int64)
    assert solids == ()

    # A solid the kernel finds no triangles for
    solid = SimpleNamespace(faces=list, tessellate=lambda tolerance: ([], []))
    vertices, triangles, solids = cli_preview._mesh(SimpleNamespace(solids=lambda: [solid], faces=list), 0.1)
    assert (len(vertices), len(triangles), solids) == (0, 0, (0,))


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_views_are_labelled_unless_tiny() -> None:
    cube = _make_cube_part(size=10.0)
    text = cli_render._EDGE_RGB
    for tile in _draw(cube, width=768).values():
        assert _has(tile[:12], text) > 50
    for tile in _draw(cube, width=192).values():
        assert not _has(tile, cli_render._LABEL_BG_RGB)


def test_cli_export_mocked(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    cad_available: None,
    capsys: pytest.CaptureFixture[str],
) -> None:
    lib, model_py = _write_basic_library(tmp_path)
    calls: list[tuple[str, str, str, float]] = []

    def fake_build_shape(
        self: WorkerState, model_id: str, params_dict: dict[str, Any]
    ) -> tuple[dict[str, Any], Any, float, str]:
        meta = self.get_model_meta(model_id)
        return meta, object(), 1.0, "box"

    def fake_export(
        self: WorkerState,
        model_id: str,
        params_dict: dict[str, Any],
        fmt: str,
        output_path: str = "",
        quality: str = "standard",
        linear_deflection: Any = None,
        angular_deflection: Any = None,
    ) -> tuple[dict[str, Any] | None, bytes | None]:
        out = Path(output_path)
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(f"exported {fmt} {quality} {params_dict['width']}", encoding="utf-8")
        calls.append((out.name, fmt, quality, float(params_dict["width"])))
        return {"ok": True, "path": str(out), "size": out.stat().st_size}, None

    monkeypatch.setattr(WorkerState, "build_shape", fake_build_shape)
    monkeypatch.setattr(WorkerState, "export", fake_export)

    # Default STL into <lib>/exports/
    rc = cli_main(["export", str(model_py)])
    assert rc == 0
    out_lines = capsys.readouterr().out.strip().splitlines()
    assert out_lines == [str((lib / "exports" / "box.stl").resolve())]
    assert (lib / "exports" / "box.stl").is_file()

    # --all-presets + multiple formats + --quality + --out
    custom_out = tmp_path / "custom_exports"
    calls.clear()
    rc = cli_main(
        [
            "export",
            str(model_py),
            "--all-presets",
            "--format",
            "stl",
            "--format",
            "step",
            "--quality",
            "fine",
            "--out",
            str(custom_out),
        ]
    )
    assert rc == 0
    out_lines = capsys.readouterr().out.strip().splitlines()
    assert len(out_lines) == 4
    assert (custom_out / "box.stl").is_file()
    assert (custom_out / "box.step").is_file()
    assert (custom_out / "box_wide.stl").is_file()
    assert (custom_out / "box_wide.step").is_file()
    assert ("box_wide.stl", "stl", "fine", 40.0) in calls


def test_cli_export_errors(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    cad_available: None,
    capsys: pytest.CaptureFixture[str],
) -> None:
    lib, model_py = _write_basic_library(tmp_path)

    # Directory instead of file -> exit 2
    assert cli_main(["export", str(lib)]) == 2
    capsys.readouterr()

    # Unknown preset -> exit 1
    assert cli_main(["export", str(model_py), "--preset", "nope"]) == 1
    assert "Unknown preset" in capsys.readouterr().err

    # Spec -> exit 1
    spec_dir = lib / "spec_item"
    spec_dir.mkdir()
    spec_py = spec_dir / "spec_item.py"
    spec_py.write_text(
        '__role__ = "spec"\nfrom dataclasses import dataclass\nfrom slidercad import param\n\n'
        '@dataclass\nclass SpecItemParams:\n    d: float = param(unit="mm")\n',
        encoding="utf-8",
    )
    (spec_dir / "presets.json").write_text(
        json.dumps({"presets": {"p1": {"label": "P1", "preferred": True, "params": {"d": 5.0}}}}),
        encoding="utf-8",
    )
    assert cli_main(["export", str(spec_py)]) == 1
    assert "no 3D geometry" in capsys.readouterr().err

    # A model that fails to import -> exit 1 with one line, not a traceback
    broken_dir = lib / "broken"
    broken_dir.mkdir()
    broken_py = broken_dir / "broken.py"
    broken_py.write_text(
        "from dataclasses import dataclass\nfrom no_such_module import thing\n\n"
        "@dataclass\nclass BrokenParams:\n    w: float = 1.0\n\n"
        "def create_broken(params: BrokenParams):\n    return None\n",
        encoding="utf-8",
    )
    assert cli_main(["export", str(broken_py)]) == 1
    assert "error: ModuleNotFoundError: No module named 'no_such_module'" in capsys.readouterr().err

    # Missing build123d -> exit 2
    from slidercad_worker import cad_warmup

    monkeypatch.setattr(cad_warmup, "HAS_BUILD123D", False)
    assert cli_main(["export", str(model_py)]) == 2


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_cli_preview_mocked(
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    cad_available: None,
    capsys: pytest.CaptureFixture[str],
) -> None:
    lib, model_py = _write_basic_library(tmp_path)
    preview_calls: list[bool] = []
    built: list[dict[str, Any]] = []

    def fake_build_shape(
        self: WorkerState, model_id: str, params_dict: dict[str, Any]
    ) -> tuple[dict[str, Any], Any, float, str]:
        meta = self.get_model_meta(model_id)
        self.last_build = {"params_obj": params_dict}
        built.append(params_dict)
        low, high = SimpleNamespace(X=-10, Y=-10, Z=-10), SimpleNamespace(X=10, Y=10, Z=10)
        cube = SimpleNamespace(
            bounding_box=lambda: SimpleNamespace(min=low, max=high), solids=lambda: [None], volume=8000.0
        )
        return meta, cube, 1.0, "box"

    def fake_build_preview(
        self: WorkerState, model_id: str, params_dict: dict[str, Any], *, params_obj: Any = None
    ) -> Any:
        preview_calls.append(True)
        return object()

    def fake_tessellate(
        result: Any, root_name: str, *, preview_result: Any = None
    ) -> tuple[list[cli_render.MeshPart], list[geometry.Bounds]]:
        parts = [_make_cube_part(size=20.0)]
        if preview_result is not None:
            parts.append(_make_cube_part(center=(0.0, -25.0, 0.0), size=10.0, is_reference=True, alpha=0.25))
        return parts, [geometry.Bounds((-10.0, -10.0, -10.0), (10.0, 10.0, 10.0))]

    monkeypatch.setattr(WorkerState, "build_shape", fake_build_shape)
    monkeypatch.setattr(WorkerState, "build_preview", fake_build_preview)
    monkeypatch.setattr(cli_preview, "tessellate_shapes", fake_tessellate)

    # Default output in temp slidercad-preview/
    rc = cli_main(["preview", str(model_py), "--size", "384"])
    assert rc == 0
    stdout = capsys.readouterr().out
    lines = stdout.strip().splitlines()
    out_png = Path(lines[0])
    try:
        assert out_png.parent.name == "slidercad-preview"
        assert not out_png.is_relative_to(lib)
        assert out_png.is_file()
        w, h, _ = _decode_png(out_png.read_bytes())
        assert (w, h) == (384, 256)
        assert "views: iso, front, right; below, top, section" in stdout
        assert "section: across Y at 0 mm, seen from the front" in stdout
        assert "scale:" in stdout
        assert "20.0 x 20.0 x 20.0 mm, 8.0 cm³, 1 solid" in stdout
        assert "warning: the lowest point is 10.00 mm below the bed" in stdout
        assert len(preview_calls) == 1
    finally:
        out_png.unlink(missing_ok=True)

    # --with changes what is built, and gets a file of its own
    built.clear()
    assert cli_main(["preview", str(model_py), "--size", "192"]) == 0
    plain = Path(capsys.readouterr().out.splitlines()[0])
    assert cli_main(["preview", str(model_py), "--size", "192", "--with", "width=25"]) == 0
    changed = Path(capsys.readouterr().out.splitlines()[0])
    try:
        assert changed != plain and changed.is_file()
        assert [params["width"] for params in built] == [10.0, 25.0]
    finally:
        plain.unlink(missing_ok=True)
        changed.unlink(missing_ok=True)
    assert cli_main(["preview", str(model_py), "--with", "depth=1"]) == 2

    # So does each section, and the picture without reference geometry
    drawn: list[Path] = []
    options = ["x", "x=5", "x=-5", "y=5", "y=-5", "z=2.5", "z=-0.0"]
    capsys.readouterr()
    try:
        for extra in ([], *(["--section", value] for value in options), ["--no-reference"]):
            assert cli_main(["preview", str(model_py), "--size", "192", *extra]) == 0
            drawn.append(Path(capsys.readouterr().out.splitlines()[0]))
        assert cli_main(["preview", str(model_py), "--size", "192", "--section", "y=-5", "--no-reference"]) == 0
        drawn.append(Path(capsys.readouterr().out.splitlines()[0]))
        assert all(path.is_file() for path in drawn)
    finally:
        for path in drawn:
            path.unlink(missing_ok=True)
    suffixes = ["", "_sec_x_0", "_sec_x_5", "_sec_x_-5", "_sec_y_5", "_sec_y_-5", "_sec_z_2.5", "_sec_z_0"]
    assert [path.name for path in drawn] == [f"box{suffix}.png" for suffix in [*suffixes, "_noref", "_sec_y_-5_noref"]]

    # --out, --no-reference and --section
    preview_calls.clear()
    custom_png = tmp_path / "out" / "custom.png"
    options = ["--preset", "wide", "--out", str(custom_png), "--size", "200", "--no-reference"]
    capsys.readouterr()
    assert cli_main(["preview", str(model_py), *options, "--section", "z=2.5"]) == 0
    assert "section: across Z at 2.5 mm, seen from above" in capsys.readouterr().out
    w, h, _ = _decode_png(custom_png.read_bytes())
    assert (w, h) == (200, 132)
    assert preview_calls == []

    # Invalid size or plane -> exit 2
    assert cli_main(["preview", str(model_py), "--size", "16"]) == 2
    assert cli_main(["preview", str(model_py), "--section", "w"]) == 2
    capsys.readouterr()
    assert cli_main(["preview", str(model_py), "--section", "x=11"]) == 2
    assert "from -10.00 to 10.00 along X" in capsys.readouterr().err


@pytest.mark.cad
@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_cli_export_and_preview_demo_bin(tmp_path: Path) -> None:
    demo_lib = _REPO_ROOT / "examples" / "demo_library"
    demo_bin = demo_lib / "gridfinity_bin" / "gridfinity_bin.py"
    out_dir = tmp_path / "exports"
    assert cli_main(["export", str(demo_bin), "--library", str(demo_lib), "--out", str(out_dir)]) == 0
    stls = list(out_dir.glob("*.stl"))
    assert len(stls) == 1 and stls[0].stat().st_size > 0

    out_png = tmp_path / "bin_preview.png"
    assert cli_main(["preview", str(demo_bin), "--library", str(demo_lib), "--out", str(out_png), "--size", "384"]) == 0
    w, h, _ = _decode_png(out_png.read_bytes())
    assert (w, h) == (384, 256)


@pytest.mark.cad
@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_real_reference_lines_are_drawn() -> None:
    from build123d import Box, Edge, Wire

    lines = [Edge.make_line((-3, -8, 1), (3, -8, 1)), Wire.make_polygon([(8, 0, -3), (8, 0, 3), (12, 0, 3)])]
    parts, boxes = cli_preview.tessellate_shapes(Box(10, 10, 10), "Box", preview_result=lines)
    assert [len(part.triangles) for part in parts] == [12, 0, 0]
    assert len(boxes) == 1
    grey = cli_render._REF_EDGE_RGB
    cube, edge, wire = parts
    assert _has(_draw(cube, edge)["front"], grey) > 20
    assert _has(_draw(cube, wire)["front"], grey) > 20


@pytest.mark.cad
@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_solids_are_meshed_facing_out() -> None:
    from build123d import Box, Cylinder, Plane, Pos, Solid, mirror

    solid = (Pos(5, 7, 3) * (Box(10, 8, 6) - Cylinder(2, 10))).solids()[0]
    for shape in (solid, mirror(solid, about=Plane.YZ), Solid(solid.wrapped.Reversed())):
        vertices, triangles, solids = cli_preview._mesh(shape, 0.05)
        a, b, c = (vertices[triangles[:, corner]] for corner in range(3))
        assert np.einsum("ij,ij->", a, np.cross(b, c)) / 6 == pytest.approx(solid.volume, rel=0.01)
        assert solids == (len(triangles),)
