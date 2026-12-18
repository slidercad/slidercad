from __future__ import annotations

import importlib.util
import json
import struct
import zlib
from pathlib import Path
from typing import Any

import pytest

try:
    import numpy as np
except ModuleNotFoundError:
    np = None  # type: ignore[assignment]

from slidercad_cli import preview as cli_preview
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker.state import WorkerState

_HAS_BUILD123D = importlib.util.find_spec("build123d") is not None
_REPO_ROOT = Path(__file__).resolve().parents[2]


def _make_cube_part(
    center: tuple[float, float, float] = (0.0, 0.0, 0.0),
    size: float = 10.0,
    rgb: tuple[int, int, int] = (85, 160, 227),
    is_reference: bool = False,
    alpha: float = 1.0,
) -> cli_preview.MeshPart:
    cx, cy, cz = center
    h = size * 0.5
    verts = np.array(
        [
            [cx - h, cy - h, cz - h],
            [cx + h, cy - h, cz - h],
            [cx + h, cy + h, cz - h],
            [cx - h, cy + h, cz - h],
            [cx - h, cy - h, cz + h],
            [cx + h, cy - h, cz + h],
            [cx + h, cy + h, cz + h],
            [cx - h, cy + h, cz + h],
        ],
        dtype=np.float64,
    )
    tris = np.array(
        [
            [0, 2, 1],
            [0, 3, 2],
            [4, 5, 6],
            [4, 6, 7],
            [0, 1, 5],
            [0, 5, 4],
            [2, 3, 7],
            [2, 7, 6],
            [0, 4, 7],
            [0, 7, 3],
            [1, 2, 6],
            [1, 6, 5],
        ],
        dtype=np.int32,
    )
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
    return cli_preview.MeshPart(
        vertices=verts, triangles=tris, edges=edges, rgb=rgb, is_reference=is_reference, alpha=alpha
    )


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
    cli_preview.write_png(out, arr)
    w, h, decoded = _decode_png(out.read_bytes())
    assert (w, h) == (16, 12)
    assert np.array_equal(decoded, arr)


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_render_contact_sheet_cube_and_depth_order() -> None:
    cube = _make_cube_part(center=(0.0, 0.0, 0.0), size=20.0, rgb=(200, 60, 60))
    sheet, info = cli_preview.render_contact_sheet([cube], size=128)
    assert sheet.shape == (128, 128, 3)
    assert info["scale_px_per_mm"] > 0.0

    # All four 64x64 quadrants should contain non-background pixels.
    bg = np.array(cli_preview._BG_RGB, dtype=np.uint8)
    for r0, r1, c0, c1 in [(0, 63, 0, 63), (0, 63, 65, 128), (65, 128, 0, 63), (65, 128, 65, 128)]:
        quad = sheet[r0:r1, c0:c1]
        assert np.any(np.any(quad != bg, axis=2))

    # Depth order test: in the front view (top-right quadrant), +Y is further away and -Y is closer.
    front_quad_verts_back = np.array([[-5.0, 10.0, -5.0], [5.0, 10.0, -5.0], [0.0, 10.0, 5.0]], dtype=np.float64)
    front_quad_verts_near = np.array([[-5.0, -10.0, -5.0], [5.0, -10.0, -5.0], [0.0, -10.0, 5.0]], dtype=np.float64)
    back_part = cli_preview.MeshPart(
        vertices=front_quad_verts_back,
        triangles=np.array([[0, 1, 2]], dtype=np.int32),
        edges=[],
        rgb=(220, 20, 20),
    )
    near_part = cli_preview.MeshPart(
        vertices=front_quad_verts_near,
        triangles=np.array([[0, 1, 2]], dtype=np.int32),
        edges=[],
        rgb=(20, 40, 220),
    )
    depth_sheet, _ = cli_preview.render_contact_sheet([near_part, back_part], size=128)
    # Center of top-right (front) tile must be blue-dominant (closer), not red.
    center_px = depth_sheet[32, 64 + 32]
    assert int(center_px[2]) > int(center_px[0]) + 50


@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_render_contact_sheet_reference_blending() -> None:
    solid_cube = _make_cube_part(center=(0.0, 0.0, 0.0), size=10.0, rgb=(200, 80, 40), is_reference=False)

    # In the front view the reference cube covers the printable one.
    def front_red_minus_blue(alpha: float) -> int:
        ref = _make_cube_part(center=(0.0, -15.0, 0.0), size=10.0, rgb=(140, 148, 163), is_reference=True, alpha=alpha)
        sheet, _ = cli_preview.render_contact_sheet([solid_cube, ref], size=128)
        pixel = sheet[32, 64 + 32]
        return int(pixel[0]) - int(pixel[2])

    assert front_red_minus_blue(0.25) > front_red_minus_blue(0.6) > 0  # the orange part shows through
    assert front_red_minus_blue(1.0) < 0  # a solid reference hides it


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

    def fake_build_shape(
        self: WorkerState, model_id: str, params_dict: dict[str, Any]
    ) -> tuple[dict[str, Any], Any, float, str]:
        meta = self.get_model_meta(model_id)
        self.last_build = {"params_obj": params_dict}
        return meta, object(), 1.0, "box"

    def fake_build_preview(
        self: WorkerState, model_id: str, params_dict: dict[str, Any], *, params_obj: Any = None
    ) -> Any:
        preview_calls.append(True)
        return object()

    def fake_tessellate(
        result: Any, root_name: str, *, preview_result: Any = None
    ) -> tuple[list[cli_preview.MeshPart], tuple[float, float, float]]:
        parts = [_make_cube_part(size=20.0)]
        if preview_result is not None:
            parts.append(_make_cube_part(center=(0.0, -25.0, 0.0), size=10.0, is_reference=True, alpha=0.25))
        return parts, (20.0, 20.0, 20.0)

    monkeypatch.setattr(WorkerState, "build_shape", fake_build_shape)
    monkeypatch.setattr(WorkerState, "build_preview", fake_build_preview)
    monkeypatch.setattr(cli_preview, "tessellate_shapes", fake_tessellate)

    # Default output in temp slidercad-preview/
    rc = cli_main(["preview", str(model_py), "--size", "128"])
    assert rc == 0
    stdout = capsys.readouterr().out
    lines = stdout.strip().splitlines()
    out_png = Path(lines[0])
    try:
        assert out_png.parent.name == "slidercad-preview"
        assert not out_png.is_relative_to(lib)
        assert out_png.is_file()
        w, h, _ = _decode_png(out_png.read_bytes())
        assert (w, h) == (128, 128)
        assert "views: top-left=iso, top-right=front, bottom-left=top, bottom-right=right" in stdout
        assert "scale:" in stdout
        assert "bbox: 20.0 x 20.0 x 20.0 mm" in stdout
        assert len(preview_calls) == 1
    finally:
        out_png.unlink(missing_ok=True)

    # --out and --no-reference
    preview_calls.clear()
    custom_png = tmp_path / "out" / "custom.png"
    rc = cli_main(
        ["preview", str(model_py), "--preset", "wide", "--out", str(custom_png), "--size", "160", "--no-reference"]
    )
    assert rc == 0
    assert custom_png.is_file()
    w, h, _ = _decode_png(custom_png.read_bytes())
    assert (w, h) == (160, 160)
    assert preview_calls == []

    # Invalid size -> exit 2
    assert cli_main(["preview", str(model_py), "--size", "16"]) == 2


@pytest.mark.skipif(np is None or not _HAS_BUILD123D, reason="numpy/build123d is not installed")
def test_cli_export_and_preview_demo_bin(tmp_path: Path) -> None:
    demo_lib = _REPO_ROOT / "examples" / "demo_library"
    demo_bin = demo_lib / "gridfinity_bin" / "gridfinity_bin.py"
    out_dir = tmp_path / "exports"
    assert cli_main(["export", str(demo_bin), "--library", str(demo_lib), "--out", str(out_dir)]) == 0
    stls = list(out_dir.glob("*.stl"))
    assert len(stls) == 1 and stls[0].stat().st_size > 0

    out_png = tmp_path / "bin_preview.png"
    assert cli_main(["preview", str(demo_bin), "--library", str(demo_lib), "--out", str(out_png), "--size", "256"]) == 0
    w, h, _ = _decode_png(out_png.read_bytes())
    assert (w, h) == (256, 256)
