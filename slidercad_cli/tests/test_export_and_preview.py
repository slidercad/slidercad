from __future__ import annotations

import json
import math
import struct
import tempfile
import time
import zlib
from collections.abc import Callable, Sequence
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

needs_numpy = pytest.mark.skipif(np is None, reason="numpy is not installed")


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


@needs_numpy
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


@needs_numpy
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


@needs_numpy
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


@needs_numpy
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


@needs_numpy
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


@needs_numpy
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


@needs_numpy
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


@pytest.fixture
def fake_builds(monkeypatch: pytest.MonkeyPatch, cad_available: None) -> SimpleNamespace:
    """Builds a 20 mm cube, with a 10 mm one before it for reference, without CAD. Records what was asked for."""
    calls = SimpleNamespace(built=[], previews=[], tessellated=[])

    def fake_build_shape(
        self: WorkerState, model_id: str, params_dict: dict[str, Any]
    ) -> tuple[dict[str, Any], Any, float, str]:
        meta = self.get_model_meta(model_id)
        self.last_build = {"params_obj": params_dict}
        calls.built.append(params_dict)
        low, high = SimpleNamespace(X=-10, Y=-10, Z=-10), SimpleNamespace(X=10, Y=10, Z=10)
        cube = SimpleNamespace(
            bounding_box=lambda: SimpleNamespace(min=low, max=high), solids=lambda: [None], volume=8000.0
        )
        return meta, cube, 1.0, "box"

    def fake_build_preview(
        self: WorkerState, model_id: str, params_dict: dict[str, Any], *, params_obj: Any = None
    ) -> Any:
        calls.previews.append(True)
        return object()

    def fake_tessellate(
        result: Any, root_name: str, *, preview_result: Any = None
    ) -> tuple[list[cli_render.MeshPart], list[geometry.Bounds]]:
        calls.tessellated.append(True)
        parts = [_make_cube_part(size=20.0)]
        if preview_result is not None:
            parts.append(_make_cube_part(center=(0.0, -25.0, 0.0), size=10.0, is_reference=True, alpha=0.25))
        return parts, [geometry.Bounds((-10.0, -10.0, -10.0), (10.0, 10.0, 10.0))]

    monkeypatch.setattr(WorkerState, "build_shape", fake_build_shape)
    monkeypatch.setattr(WorkerState, "build_preview", fake_build_preview)
    monkeypatch.setattr(cli_preview, "tessellate_shapes", fake_tessellate)
    return calls


@needs_numpy
def test_cli_preview_mocked(tmp_path: Path, fake_builds: SimpleNamespace, capsys: pytest.CaptureFixture[str]) -> None:
    lib, model_py = _write_basic_library(tmp_path)
    preview_calls, built = fake_builds.previews, fake_builds.built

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


@pytest.fixture
def draw(
    tmp_path: Path, fake_builds: SimpleNamespace, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> Callable[..., str]:
    """Runs `preview` on a mocked model with these options, and gives what it prints."""
    monkeypatch.setattr(tempfile, "tempdir", str(tmp_path / "temp"))
    _, model_py = _write_basic_library(tmp_path)

    def run(*options: str) -> str:
        capsys.readouterr()
        assert cli_main(["preview", str(model_py), "--size", "384", *options]) == 0
        return capsys.readouterr().out

    return run


@needs_numpy
def test_preview_prints_bounds_build_time_and_reference(draw: Callable[..., str]) -> None:
    lines = draw().splitlines()
    assert "20.0 x 20.0 x 20.0 mm, 8.0 cm³, 1 solid, built in 0.0 s" in lines
    assert "bounds: X -10.00 to 10.00, Y -10.00 to 10.00, Z -10.00 to 10.00" in lines
    where = "X -5.00 to 5.00, Y -30.00 to -20.00, Z -5.00 to 5.00"
    assert f"reference: 10.0 x 10.0 x 10.0 mm at {where}" in lines
    assert "focus:" not in "\n".join(lines)
    assert "reference:" not in draw("--no-reference")


@needs_numpy
def test_preview_of_geometry_that_is_not_valid(draw: Callable[..., str], monkeypatch: pytest.MonkeyPatch) -> None:
    def describe(*_: Any, **__: Any) -> geometry.Geometry:
        raise geometry.GeometryError("geometry contains 0 solids")

    monkeypatch.setattr(geometry, "describe", describe)
    lines = draw().splitlines()
    assert "20.0 x 20.0 x 20.0 mm, built in 0.0 s" in lines
    assert "warning: geometry contains 0 solids" in lines
    out = json.loads(draw("--json"))
    assert out["geometry"] is None
    assert out["warnings"] == [{"code": "geometry-error", "message": "geometry contains 0 solids"}]


@needs_numpy
def test_reference_bounds_without_a_shape_to_measure() -> None:
    line, cube = _line_part((8.0, 0.0, -3.0), (8.0, 2.0, 3.0)), _make_cube_part(size=4.0, is_reference=True)
    bounds = geometry.Bounds((-2.0, -2.0, -3.0), (8.0, 2.0, 3.0))
    assert cli_preview._reference(object(), [_make_cube_part(size=50.0), line, cube]) == (bounds, 2)
    assert cli_preview._reference(object(), [_make_cube_part()]) is None


@needs_numpy
def test_preview_json(draw: Callable[..., str]) -> None:
    out = json.loads(draw("--json"))
    assert Path(out["path"]).is_file()
    assert out["views"] == [["iso", "front", "right"], ["below", "top", "section"]]
    assert out["scale"] > 0
    assert out["focus"] is None
    assert out["sections"] == [{"axis": "y", "at": 0.0, "seen_from": "front"}]
    assert out["bounds"] == {"size": [20, 20, 20], "min": [-10, -10, -10], "max": [10, 10, 10]}
    assert (out["geometry"]["volume"], out["geometry"]["solids"]) == (8000.0, 1)
    assert [warning["code"] for warning in out["warnings"]] == ["off-the-bed"]
    assert out["reference"] == {"size": [10, 10, 10], "min": [-5, -30, -5], "max": [5, -20, 5], "parts": 1}
    assert out["built_seconds"] == 0.001
    assert out["preset"] == {"key": "base", "origin": None}

    options = ("--views", "front", "--focus", "1,2,-3", "--radius", "4", "--no-reference", "--preset", "wide")
    out = json.loads(draw("--json", *options))
    assert (out["views"], out["sections"], out["reference"]) == ([["front"]], [], None)
    assert out["focus"] == {"point": [1.0, 2.0, -3.0], "radius": 4.0}
    assert out["preset"]["key"] == "wide"


@needs_numpy
def test_preview_draws_several_sections_of_one_build(draw: Callable[..., str], fake_builds: SimpleNamespace) -> None:
    lines = draw("--section", "x=0", "--section", "z=2.5").splitlines()
    assert (len(fake_builds.built), len(fake_builds.previews), len(fake_builds.tessellated)) == (1, 1, 1)
    assert "views: iso, front, right; below, top, section(x=0); section(z=2.5) (top to bottom)" in lines
    assert [line for line in lines if line.startswith("section:")] == [
        "section: across X at 0 mm, seen from the right",
        "section: across Z at 2.5 mm, seen from above",
    ]
    path = Path(lines[0])
    assert path.name == "box_sec_x_0_sec_z_2.5.png"
    width, height, sheet = _decode_png(path.read_bytes())
    assert (width, height) == (384, 384)
    # The last row holds one tile, and what is left of it is empty but for the lines between tiles.
    assert np.all(sheet[257:, 129:256] == cli_render._BG_RGB)
    assert not np.all(sheet[257:, 1:128] == cli_render._BG_RGB)

    lines = draw("--views", "section", "--section", "x", "--section", "y=3").splitlines()
    assert "views: section(x=0), section(y=3)" in lines
    assert _decode_png(Path(lines[0]).read_bytes())[:2] == (384, 192)

    # However many there are, the name is one a file can have.
    many = [option for at in range(30) for option in ("--section", f"x={at / 7}")]
    assert len(Path(draw(*many).splitlines()[0]).name) < 200


@needs_numpy
@pytest.mark.parametrize(
    ("views", "size", "layout"),
    [
        ("front", (384, 384), "front"),
        (" Top , FRONT", (384, 192), "top, front"),
        ("iso,front,right", (384, 128), "iso, front, right"),
        ("iso,front,right,top", (384, 384), "iso, front; right, top (top row; bottom row)"),
        ("iso,front,right,top,below", (384, 256), "iso, front, right; top, below (top row; bottom row)"),
    ],
)
def test_preview_views(draw: Callable[..., str], views: str, size: tuple[int, int], layout: str) -> None:
    lines = draw("--views", views).splitlines()
    assert f"views: {layout}" in lines
    assert not [line for line in lines if line.startswith("section:")]
    path = Path(lines[0])
    assert path.name == f"box_views_{'_'.join(name.strip().lower() for name in views.split(','))}.png"
    assert _decode_png(path.read_bytes())[:2] == size


@needs_numpy
def test_preview_focus(draw: Callable[..., str]) -> None:
    lines = draw("--focus", "10,0,5", "--radius", "5").splitlines()
    assert "focus: (10.00, 0.00, 5.00), radius 5.00 mm" in lines
    assert Path(lines[0]).name == "box_focus_10_0_5_r5.png"
    whole, near = (json.loads(draw("--json", *o))["scale"] for o in ((), ("--focus=-10,0,5", "--radius", "5")))
    assert near > 2 * whole


@needs_numpy
@pytest.mark.parametrize(
    ("options", "message"),
    [
        (["--views", ""], "--views takes names"),
        (["--views", "front,,top"], "--views takes names"),
        (["--views", "front,back"], "iso, front, right, below, top, section"),
        (["--views", "front,Front"], "more than once"),
        (["--views", "section,section"], "repeat --section"),
        (["--views", "front", "--section", "x"], "add section to --views"),
        (["--focus", "1,2,3"], "go together"),
        (["--radius", "3"], "go together"),
        *((["--focus", point, "--radius", "3"], "--focus takes") for point in ("1,2", "1,2,3,4", "1,a,3", "1,nan,3")),
        *((["--focus", "1,2,3", f"--radius={r}"], "--radius takes") for r in ("0", "-1", "nan", "inf", "wide", "")),
    ],
)
def test_preview_refuses_options(
    tmp_path: Path,
    fake_builds: SimpleNamespace,
    capsys: pytest.CaptureFixture[str],
    options: list[str],
    message: str,
) -> None:
    _, model_py = _write_basic_library(tmp_path)
    assert cli_main(["preview", str(model_py), *options]) == 2
    assert message in capsys.readouterr().err
    assert not fake_builds.built


def _tile(
    *parts: cli_render.MeshPart,
    view: str,
    sections: Sequence[cli_render.Section] = (),
    focus: cli_render.Focus | None = None,
    size: int = 300,
) -> np.ndarray:
    """One view alone, below its label."""
    points = np.vstack([p.vertices for p in parts if not p.is_reference])
    bounds = geometry.Bounds(tuple(points.min(axis=0)), tuple(points.max(axis=0)))
    views = [view] if view == "section" or not sections else [view, "section"]
    # A view beside its sections is one tile of a row or grid, all of one size.
    count = len(views) - 1 + len(sections) if "section" in views else 1
    columns = 2 if count == 4 else min(3, count)
    sheet, _ = cli_render.render_contact_sheet(parts, bounds, sections, size * columns, views=views, focus=focus)
    tile = sheet[:size, : size - 1]
    labelled = np.all(tile[:, -1] == cli_render._LABEL_BG_RGB, axis=1)
    return tile[int(labelled.sum()) : -1]


def _where(tile: np.ndarray, rgb: Any) -> tuple[set[int], set[int]]:
    """The rows and columns that hold a colour."""
    rows, columns = np.nonzero(np.all(tile == rgb, axis=2))
    return set(rows.tolist()), set(columns.tolist())


@needs_numpy
def test_focus_frames_its_point() -> None:
    # A small cube that is far from the middle of what is drawn
    big, small = _make_cube_part(size=100.0), _make_cube_part((80.0, 0.0, 40.0), 2.0, rgb=(200, 60, 60))
    tile = _tile(big, small, view="front", focus=cli_render.Focus((80.0, 0.0, 40.0), 2.0))
    rows, columns = _where(tile, cli_render._EDGE_RGB)
    height, width, _ = tile.shape
    assert (min(rows) + max(rows)) / 2 == pytest.approx(height / 2, abs=2)
    assert (min(columns) + max(columns)) / 2 == pytest.approx(width / 2, abs=2)
    # 2 mm out of the 4 that fill nine tenths of the height
    assert max(rows) - min(rows) == pytest.approx(height * 0.45, abs=2)


@needs_numpy
def test_zooming_far_in_draws_only_what_is_in_view(monkeypatch: pytest.MonkeyPatch) -> None:
    drawn = []
    expand = cli_render._expand

    def counted(np_mod: Any, counts: np.ndarray) -> tuple[np.ndarray, np.ndarray]:
        drawn.append(int(counts.sum()))
        return expand(np_mod, counts)

    monkeypatch.setattr(cli_render, "_expand", counted)
    beam = _solid(_box_mesh((0, 0, 0), (100_000, 100_000, 100_000)))
    corners = [np.array([[0.0, 0.0, z], [100_000.0, 100_000.0 * (z % 2), z]]) for z in range(200)]
    beam.edges = corners
    bounds = geometry.Bounds((0.0, 0.0, 0.0), (100_000.0, 100_000.0, 100_000.0))
    section = cli_render.Section("y", 1.0)
    start = time.perf_counter()
    for radius in (0.5, 1e-15):
        focus = cli_render.Focus((0.0, 0.0, 0.0), radius)
        cli_render.render_contact_sheet([beam], bounds, section, 768, focus=focus)
    assert max(drawn) < 1_000_000
    assert time.perf_counter() - start < 20


@needs_numpy
def test_clipped_edges_keep_their_place() -> None:
    # A line across the view, from far outside it on both sides, over a part that is out of view
    part = _make_cube_part((0.0, 500.0, 500.0), 1.0)
    part.edges = [np.array([[-900.0, 0.0, -450.0], [900.0, 0.0, 450.0]]), np.array([[-900.0, 0, 50], [900.0, 0, 50]])]
    tile = _tile(part, view="front", focus=cli_render.Focus((0.0, 0.0, 0.0), 10.0))
    rows, columns = np.nonzero(np.all(tile == cli_render._EDGE_RGB, axis=2))
    height, width, _ = tile.shape
    assert len(set(columns.tolist())) > width * 0.95
    assert np.abs((height / 2 - rows) - (columns - width / 2) / 2).max() < 2


@needs_numpy
def test_the_bed_is_drawn_behind_the_part_in_views_from_the_side() -> None:
    bed = cli_render._BED_LINE_RGB
    cube = _solid(_box_mesh((-5, -5, -5), (5, 5, 5)))
    for name, axis in (("front", None), ("right", None), ("section", "x"), ("section", "y")):
        sections = [cli_render.Section(axis, 0.0)] if axis else []
        tile = _tile(cube, view=name, sections=sections)
        rows, columns = _where(tile, bed)
        assert rows == {tile.shape[0] // 2}
        assert 0 in columns and tile.shape[1] - 1 in columns
        assert tile.shape[1] // 2 not in columns  # the part hides it
        # The bed is only drawn over what was empty.
        above = tile[tile.shape[0] // 2 - 3]
        assert columns == set(np.flatnonzero(np.all(above == cli_render._BG_RGB, axis=1)).tolist())
    for name, axis in (("iso", None), ("below", None), ("top", None), ("section", "z")):
        sections = [cli_render.Section(axis, 0.0)] if axis else []
        assert not _has(_tile(cube, view=name, sections=sections), bed)
    assert not _has(_tile(cube, view="front", focus=cli_render.Focus((0.0, 0.0, 4.0), 2.0)), bed)
    # Lines have no depth of their own over the background, and still are not painted over.
    line = _line_part((-9.0, 0.0, 0.0), (9.0, 0.0, 0.0))
    assert _has(_tile(cube, line, view="front"), cli_render._REF_EDGE_RGB) > 50


@needs_numpy
def test_sections_are_marked_on_the_other_views() -> None:
    red = cli_render._SECTION_LINE_RGB
    cube = _solid(_box_mesh((-5, -5, -5), (5, 5, 5)))
    cuts = {axis: cli_render.Section(axis, 2.0) for axis in "xyz"}

    def marks(view: str, *axes: str) -> tuple[set[int], set[int]]:
        return _where(_tile(cube, view=view, sections=[cuts[axis] for axis in axes]), red)

    rows, columns = marks("top", "x")
    assert len(columns) == 1 and min(columns) > 150  # upright, and right of the middle
    assert 0.5 < len(rows) / (max(rows) + 1) < 0.7  # dashes
    rows, columns = marks("top", "y")
    assert len(rows) == 1 and max(rows) < 144 and len(columns) > 150
    for view in ("front", "right"):
        rows, columns = marks(view, "z")
        assert len(rows) == 1 and max(rows) < 144 and len(columns) > 150
        assert marks(view, "x", "y") == (set(), set())
    assert marks("top", "z") == (set(), set())
    assert marks("iso", "x", "y", "z") == (set(), set())
    assert marks("top") == (set(), set())

    # Two cuts across the same axis, and one across another
    several = [cli_render.Section("x", -3.0), cuts["x"], cuts["y"]]
    top = np.all(_tile(cube, view="top", sections=several) == red, axis=2)
    assert (top.sum(axis=0) > 100).sum() == 2
    assert (top.sum(axis=1) > 100).sum() == 1
    # Out of view
    focus = cli_render.Focus((-4.0, 0.0, 0.0), 1.0)
    assert not _has(_tile(cube, view="top", sections=[cuts["x"]], focus=focus), red)


@needs_numpy
@pytest.mark.parametrize(
    ("geom_type", "straight"),
    [("LINE", True), ("GeomType.LINE", True), ("BSPLINE", False), ("GeomType.BSPLINE", False), ("CIRCLE", False)],
)
def test_only_straight_edges_are_drawn_from_two_points(geom_type: str, straight: bool) -> None:
    def position_at(t: float) -> SimpleNamespace:
        return SimpleNamespace(X=t, Y=math.sin(math.pi * t), Z=0.0)

    edge = SimpleNamespace(geom_type=geom_type, length=3.0, position_at=position_at)
    (points,) = cli_preview._sample_shape_edges(SimpleNamespace(edges=lambda: [edge]))
    assert len(points) == 2 if straight else len(points) >= 8
    assert (points[:, 1].max() > 0.9) is not straight


@pytest.mark.cad
@needs_numpy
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
@needs_numpy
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
@needs_numpy
def test_solids_are_meshed_facing_out() -> None:
    from build123d import Box, Cylinder, Plane, Pos, Solid, mirror

    solid = (Pos(5, 7, 3) * (Box(10, 8, 6) - Cylinder(2, 10))).solids()[0]
    for shape in (solid, mirror(solid, about=Plane.YZ), Solid(solid.wrapped.Reversed())):
        vertices, triangles, solids = cli_preview._mesh(shape, 0.05)
        a, b, c = (vertices[triangles[:, corner]] for corner in range(3))
        assert np.einsum("ij,ij->", a, np.cross(b, c)) / 6 == pytest.approx(solid.volume, rel=0.01)
        assert solids == (len(triangles),)


@pytest.mark.cad
@needs_numpy
def test_a_real_spline_is_drawn_as_a_curve() -> None:
    from build123d import Edge

    (points,) = cli_preview._sample_shape_edges(Edge.make_spline([(0, 0, 0), (5, 4, 0), (10, 0, 0)]))
    assert len(points) >= 8
    assert points[:, 1].max() > 3.5
