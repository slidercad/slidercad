"""`check --preview`: the picture of what has just been checked."""

from __future__ import annotations

import json
import os
import subprocess
import sys
import tempfile
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import preview, render, workspace
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker import model_loader
from slidercad_worker.state import WorkerState

from .test_cli import REPO_ROOT, _write_model
from .test_sliders import _SHAPE

_BOX = (
    _SHAPE
    + """
@dataclass
class BoxParams:
    width: float = param(10.0, max=50.0)

def create_box(p: BoxParams):
    if p.width == 13:
        raise KeyError("unlucky")
    return Shape(p.width)

def preview_box(p: BoxParams):
    return Shape(p.width * 2)
"""
)
_WIDE = {"base": {"label": "Small"}, "presets": {"wide": {"label": "Wide", "params": {"width": 40}}}}


@pytest.fixture
def drawn(tmp_path: Path, cad_available: None, monkeypatch: pytest.MonkeyPatch) -> list[tuple[Any, Any]]:
    """What was drawn, as (part, reference) widths, without numpy to draw it. Pictures go to a folder of the test's."""
    found: list[tuple[Any, Any]] = []

    def tessellate(result: Any, root_name: str, *, preview_result: Any = None) -> Any:
        box = preview.geometry.shape_bounds(result)
        found.append((result.max.X, preview_result.max.X if preview_result else None))
        return [], [box]

    monkeypatch.setattr(preview, "tessellate_shapes", tessellate)
    monkeypatch.setattr(render, "require_numpy", lambda: None)
    monkeypatch.setattr(render, "render_contact_sheet", lambda *_, **__: (None, 12.3456))
    monkeypatch.setattr(render, "write_png", lambda path, sheet: None)
    monkeypatch.setattr(tempfile, "gettempdir", lambda: str(tmp_path / "temp"))
    return found


def _check(capsys: pytest.CaptureFixture[str], *arguments: str) -> tuple[int, dict[str, Any]]:
    capsys.readouterr()
    code = cli_main(["check", *arguments, "--json"])
    [report] = json.loads(capsys.readouterr().out)["files"]
    return code, report


@pytest.mark.parametrize(
    ("options", "name", "widths"),
    [
        (["--preset", "base"], "box", (10, 20)),
        (["--preset", "wide"], "box_wide", (40, 80)),
        (["--with", "width=25"], "box_width_25", (25, 50)),
        (["--preset", "wide", "--with", "width=25"], "box_wide_width_25", (25, 50)),
    ],
)
def test_it_draws_what_was_checked_without_building_it_again(
    tmp_path: Path,
    drawn: list[tuple[Any, Any]],
    capsys: pytest.CaptureFixture[str],
    monkeypatch: pytest.MonkeyPatch,
    options: list[str],
    name: str,
    widths: tuple[float, float],
) -> None:
    calls: list[str] = []
    for method in ("build_shape", "build_preview"):
        real = getattr(WorkerState, method)

        def counted(self: WorkerState, *args: Any, _real: Any = real, _name: str = method, **kwargs: Any) -> Any:
            calls.append(_name)
            return _real(self, *args, **kwargs)

        monkeypatch.setattr(WorkerState, method, counted)
    model = str(_write_model(tmp_path, "box", _BOX, _WIDE))

    code, report = _check(capsys, model, *options, "--preview")

    path = str((tmp_path / "temp" / "slidercad-preview" / f"{name}.png").resolve())
    assert (code, report["preview"]) == (0, {"path": path, "scale": 12.35})
    [item] = [c for c in report["checks"] if c["code"] == "preview-image"]
    assert item["severity"] == "ok" and path in item["message"] and "path" not in item
    assert drawn == [widths]
    assert calls == ["build_shape", "build_preview"]

    chosen = tmp_path / "out" / "mine.png"
    assert _check(capsys, model, *options, "--preview", str(chosen))[1]["preview"]["path"] == str(chosen.resolve())


def test_a_model_without_presets_and_a_script_need_no_preset(
    tmp_path: Path, drawn: list[tuple[Any, Any]], capsys: pytest.CaptureFixture[str], monkeypatch: pytest.MonkeyPatch
) -> None:
    assert "preview" in _check(capsys, str(_write_model(tmp_path, "box", _BOX)), "--preview")[1]

    monkeypatch.setattr(model_loader, "_is_script_shape", lambda value: type(value).__name__ == "Shape")
    script = tmp_path / "plain.py"
    script.write_text(f"{_SHAPE}\nimport build123d\n\nresult = Shape(7.0)\n", encoding="utf-8")
    monkeypatch.setitem(sys.modules, "build123d", sys.modules.get("build123d") or type(sys)("build123d"))
    code, report = _check(capsys, str(script), "--preview")
    assert (code, report["kind"], Path(report["preview"]["path"]).name) == (0, "script", "plain.png")
    assert drawn == [(10, 20), (7, None)]


def test_a_build_that_fails_is_what_the_check_reports(
    tmp_path: Path, drawn: list[tuple[Any, Any]], capsys: pytest.CaptureFixture[str], monkeypatch: pytest.MonkeyPatch
) -> None:
    model = str(_write_model(tmp_path, "box", _BOX))
    code, report = _check(capsys, model, "--with", "width=13", "--preview")
    assert (code, drawn, "preview" in report) == (1, [], False)

    def full(path: Path, sheet: Any) -> None:
        raise OSError("disk full")

    monkeypatch.setattr(render, "write_png", full)
    code, report = _check(capsys, model, "--preview")
    assert (code, "preview" in report) == (1, False)
    assert [c["code"] for c in report["checks"] if c["severity"] == "error"] == ["preview-image"]


@pytest.mark.parametrize(
    ("arguments", "message"),
    [
        (["box", "--no-build", "--preview"], "--no-build"),
        (["box", "--preview"], "--preset (base, wide)"),
        ([".", "--preview"], "exactly one model"),
        (["pin", "--preview"], "exactly one model"),
        (["helper.py", "--preview"], "exactly one model"),
        # The next model would be written over.
        (["box", "--preset", "base", "--preview", "tray/tray.py"], "takes a .png file"),
    ],
)
def test_it_needs_one_thing_to_draw(
    tmp_path: Path,
    drawn: list[tuple[Any, Any]],
    capsys: pytest.CaptureFixture[str],
    monkeypatch: pytest.MonkeyPatch,
    arguments: list[str],
    message: str,
) -> None:
    _write_model(tmp_path, "box", _BOX, _WIDE)
    _write_model(tmp_path, "tray", _BOX.replace("Box", "Tray").replace("_box", "_tray"))
    pin = '__role__ = "spec"\nfrom dataclasses import dataclass\n\n@dataclass\nclass PinParams:\n    d: float\n'
    _write_model(tmp_path, "pin", pin)
    (tmp_path / "helper.py").write_text('__role__ = "helper"\n', encoding="utf-8")
    monkeypatch.chdir(tmp_path)

    assert cli_main(["check", *arguments]) == 2
    captured = capsys.readouterr()
    assert message in captured.err and captured.out == ""
    assert drawn == []


def test_missing_numpy_is_said_before_anything_is_built(
    tmp_path: Path, cad_available: None, capsys: pytest.CaptureFixture[str], monkeypatch: pytest.MonkeyPatch
) -> None:
    def missing() -> None:
        raise workspace.SetupError("numpy is required")

    monkeypatch.setattr(render, "require_numpy", missing)
    monkeypatch.setattr(WorkerState, "build_shape", lambda *_: pytest.fail("built"))
    assert cli_main(["check", str(_write_model(tmp_path, "box", _BOX)), "--preview"]) == 2
    assert "numpy is required" in capsys.readouterr().err


def test_the_cli_imports_without_numpy_or_build123d() -> None:
    modules = [f"slidercad_cli.{path.stem}" for path in (REPO_ROOT / "slidercad_cli").glob("[!_]*.py")]
    code = (
        "import importlib, sys\n"
        "sys.modules.update(dict.fromkeys(['numpy', 'build123d', 'OCP', 'ocp_tessellate']))\n"
        f"for name in {[*modules, 'slidercad_cli.__main__']!r}:\n    importlib.import_module(name)\n"
    )
    env = {**os.environ, "PYTHONPATH": os.pathsep.join([str(REPO_ROOT), str(REPO_ROOT / "python")])}
    subprocess.run([sys.executable, "-c", code], env=env, check=True, capture_output=True)


@pytest.mark.cad
def test_the_real_picture_is_the_one_preview_draws(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    pytest.importorskip("numpy")
    source = (
        "from build123d import Box, Pos\n\n"
        "def create_block(width: float = 10.0):\n    return Pos(0, 0, 5) * Box(width, 10, 10)\n\n"
        "def preview_block(width: float = 10.0):\n    return Pos(0, 20, 5) * Box(width, 10, 10)\n"
    )
    model = str(_write_model(tmp_path, "block", source))
    checked, previewed = tmp_path / "checked.png", tmp_path / "previewed.png"
    code, report = _check(capsys, model, "--with", "width=20", "--preview", str(checked))
    assert (code, report["preview"]["path"]) == (0, str(checked.resolve()))
    assert cli_main(["preview", model, "--with", "width=20", "--out", str(previewed)]) == 0
    assert f"scale: {report['preview']['scale']:.2f} px/mm" in capsys.readouterr().out
    assert checked.read_bytes() == previewed.read_bytes()
