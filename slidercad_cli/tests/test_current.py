"""`--current` on `check`, `preview` and `export`: the model open in SliderCAD, with what is on screen."""

from __future__ import annotations

import json
import subprocess
import sys
import tempfile
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, geometry, render
from slidercad_cli import preview as cli_preview
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker.state import WorkerState

from .conftest import REPO_ROOT, SCREW, Library, on_screen, preset_entry

try:
    import numpy as np
except ModuleNotFoundError:
    np = None  # type: ignore[assignment]

COMMANDS = ("check", "preview", "export")
BUILDING = ("preview", "export")
PICKS = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}

Report = Callable[..., tuple[int, list[dict[str, Any]]]]


@pytest.fixture
def open_box(open_in_app: Callable[..., None]) -> Callable[..., None]:
    """Open the box on a preset, with these values changed from those of `big`."""

    def report(preset: str = "big", **changes: Any) -> None:
        open_in_app(model="lib/box", preset=preset, params=on_screen(**changes), component_presets=PICKS)

    return report


@pytest.fixture
def check_current(capsys: pytest.CaptureFixture[str]) -> Report:
    """Run `check --current --json`: its exit code and the checks of the one file it reports."""

    def run(*args: str) -> tuple[int, list[dict[str, Any]]]:
        capsys.readouterr()
        code = cli_main(["check", "--current", "--json", *args])
        report = json.loads(capsys.readouterr().out)
        assert set(report) == {"version", "ok", "strict", "files", "summary"}
        assert report["ok"] == (code == 0)
        [file] = report["files"]
        return code, file["checks"]

    return run


@pytest.fixture
def built(monkeypatch: pytest.MonkeyPatch, tmp_path: Path) -> list[dict[str, Any]]:
    """The values of each build. Nothing is tessellated: a picture is blank, and an export holds its width."""
    values: list[dict[str, Any]] = []
    build_shape = WorkerState.build_shape

    def build(self: WorkerState, model_id: str, params: dict[str, Any]) -> Any:
        values.append(params)
        return build_shape(self, model_id, params)

    def export(self: WorkerState, model_id: str, params: dict[str, Any], fmt: str, *, output_path: str, quality: str):
        path = Path(output_path)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(f"{fmt} {quality} {params['width']}", encoding="utf-8")
        return {"path": output_path}, None

    def write_png(path: Path, sheet: Any) -> None:
        path.parent.mkdir(parents=True, exist_ok=True)
        path.touch()

    monkeypatch.setattr(WorkerState, "build_shape", build)
    monkeypatch.setattr(WorkerState, "export", export)
    monkeypatch.setattr(tempfile, "gettempdir", lambda: str(tmp_path / "temp"))
    monkeypatch.setattr(render, "require_numpy", lambda: None)
    monkeypatch.setattr(render, "render_contact_sheet", lambda *_, **__: (None, 1.0))
    monkeypatch.setattr(render, "write_png", write_png)
    bounds = geometry.Bounds((0.0, 0.0, 0.0), (1.0, 1.0, 1.0))
    monkeypatch.setattr(cli_preview, "tessellate_shapes", lambda *_, **__: ([], [bounds]))
    return values


def _codes(checks: list[dict[str, Any]], severity: str = "error") -> list[str]:
    return [c["code"] for c in checks if c["severity"] == severity]


def _write_script(lib: Library) -> None:
    source = "from build123d import Align, Box\n\npart = Box(3, 2, 1, align=(Align.CENTER, Align.CENTER, Align.MIN))\n"
    (lib.root / "plain.py").write_text(source, encoding="utf-8")


# --- Arguments, and nothing to show ---


@pytest.mark.parametrize("command", COMMANDS)
def test_current_goes_with_no_target_or_preset(
    lib: Library, open_box: Callable[..., None], capsys: pytest.CaptureFixture[str], command: str
) -> None:
    def error(*args: str) -> str:
        assert cli_main([command, *args]) == 2
        return capsys.readouterr().err

    open_box()
    assert error().startswith(f"error: {command} takes ") and "--current" in error()
    assert "or --current" in error("lib/box", "--current")
    assert "change its values using --with" in error("--current", "--preset", "big")


def test_current_is_not_every_preset(
    lib: Library, open_box: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    open_box()
    assert cli_main(["export", "--current", "--all-presets"]) == 2
    assert "--all-presets" in capsys.readouterr().err


@pytest.mark.parametrize("command", COMMANDS)
def test_current_says_why_there_is_nothing_open(
    open_in_app: Callable[..., None], monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str], command: str
) -> None:
    def no_numpy() -> None:
        raise AssertionError("numpy is not needed to say this")

    def error() -> str:
        assert cli_main([command, "--current"]) == 2
        captured = capsys.readouterr()
        assert captured.out == ""
        return captured.err

    monkeypatch.setattr(render, "require_numpy", no_numpy)
    monkeypatch.delenv("SLIDERCAD_OPEN_MODEL_FILE", raising=False)
    assert "comes with this version of SliderCAD" in error()
    monkeypatch.setenv("SLIDERCAD_OPEN_MODEL_FILE", "")
    assert error() == "SliderCAD is not running.\n"
    open_in_app(model="")
    assert error() == "No model is open in SliderCAD.\n"


@pytest.mark.parametrize("command", COMMANDS)
def test_current_model_that_has_been_removed(
    lib: Library, open_in_app: Callable[..., None], built: list[Any], capsys: pytest.CaptureFixture[str], command: str
) -> None:
    open_in_app(model="lib/gone", preset="base")
    assert cli_main([command, "--current"]) == 2
    assert "no longer in a library: lib/gone" in capsys.readouterr().err


@pytest.mark.parametrize("command", COMMANDS)
def test_current_is_found_by_its_id_and_not_as_a_path(
    lib: Library,
    open_box: Callable[..., None],
    built: list[dict[str, Any]],
    tmp_path: Path,
    monkeypatch: pytest.MonkeyPatch,
    command: str,
) -> None:
    """From a folder where `lib/box` is some other model."""
    elsewhere = tmp_path / "elsewhere" / "lib" / "box"
    elsewhere.mkdir(parents=True)
    (elsewhere / "box.py").write_text("raise RuntimeError('the wrong one')\n", encoding="utf-8")
    monkeypatch.chdir(tmp_path / "elsewhere")
    open_box()
    assert cli_main([command, "--current"]) == 0
    assert [params["width"] for params in built] == [80]


def test_the_cli_imports_without_build123d_or_numpy() -> None:
    code = (
        "import sys\n"
        "sys.modules['build123d'] = sys.modules['numpy'] = None\n"
        "from slidercad_cli import check, current, export, preview, show\n"
    )
    subprocess.run([sys.executable, "-c", code], cwd=REPO_ROOT, check=True)


# --- check ---


def test_check_current_checks_only_what_is_on_screen(
    lib: Library, open_box: Callable[..., None], built: list[dict[str, Any]], check_current: Report
) -> None:
    lib.save("box", presets={"mine": preset_entry(width=-1.0)})  # fails, but is not what is open
    open_box()
    code, checks = check_current()
    assert code == 0
    assert [(c["key"], c["message"].partition(" ")[0]) for c in checks if c["code"] == "build"] == [("big", "[big]")]

    built.clear()
    open_box(width=81.5, tab={"size": 6.0, "screw": {"d": 3.0}})
    code, checks = check_current("--with", "width=12")
    assert code == 0
    assert [(params["width"], params["tab"]["size"]) for params in built] == [(12, 6.0)]
    [build] = [c for c in checks if c["code"] == "build"]
    assert build["message"].startswith("[big with width=81.5, tab.size=6.0, width=12] ")


def test_check_current_uses_the_users_presets(
    lib: Library, open_box: Callable[..., None], built: list[dict[str, Any]], check_current: Report
) -> None:
    lib.save(
        "box",
        presets={
            "mine": {**preset_entry(width=-1.0), "component_presets": {"tab": "own"}},
            "big": {"params": {"lid": {"lip": 2.0}}},
        },
    )
    lib.save("components/tab", presets={"own": preset_entry(size=1.5)})

    # A change to a library preset
    open_box(lid={"lip": 2.0})
    code, checks = check_current()
    assert code == 0 and built[-1]["lid"] == {"lip": 2.0}
    assert any(c["message"].startswith("[big] ") for c in checks)

    # A preset of their own fails like any other when it is the open one.
    open_box("mine", width=-1.0, tab={"size": 1.5, "screw": {"d": 3.0}})
    code, checks = check_current()
    assert (code, _codes(checks)) == (1, ["build-error"])
    assert built[-1]["tab"]["size"] == 1.5
    assert not [c for c in checks if "scope" in c]


def test_check_current_refuses_a_setting_the_model_does_not_take(
    lib: Library, open_box: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    open_box()
    assert cli_main(["check", "--current", "--with", "widht=1"]) == 2
    assert "--with widht: no such parameter" in capsys.readouterr().err


def test_check_current_reports_values_it_cannot_use(
    lib: Library, open_in_app: Callable[..., None], open_box: Callable[..., None], check_current: Report
) -> None:
    def failure() -> str:
        code, checks = check_current()
        assert (code, _codes(checks)) == (1, ["current-error"])
        return next(c["message"] for c in checks if c["severity"] == "error")

    open_in_app(model="lib/box")
    assert failure() == "SliderCAD has not loaded this model's values yet"
    open_box("gone")
    assert failure() == "The preset open in SliderCAD is no longer there: gone"
    params = on_screen(tab={"size": 9.0, "screw": {"d": 3.0}})
    open_in_app(model="lib/box", preset="big", params=params, component_presets=PICKS | {"tab": "gone"})
    assert "on screen in SliderCAD: tab: 'gone' is not one of base, wide" in failure()
    lib.save("box")
    lib.user_file("box").write_text("{", encoding="utf-8")
    open_box()
    assert "Invalid JSON" in failure()


def test_check_current_says_why_a_model_did_not_load(
    lib: Library, open_in_app: Callable[..., None], check_current: Report
) -> None:
    source = lib.root / "box" / "box.py"
    source.write_text(f"import nothing_here\n{source.read_text(encoding='utf-8')}", encoding="utf-8")
    open_in_app(model="lib/box")
    code, checks = check_current()
    assert (code, _codes(checks)) == (1, ["import-error"])


def test_check_current_strict_and_no_build(
    lib: Library, open_box: Callable[..., None], built: list[Any], check_current: Report
) -> None:
    source = lib.root / "box" / "box.py"
    code = source.read_text(encoding="utf-8")
    source.write_text(code.replace('param(40.0, unit="mm")', 'param(40.0, max=90.0, unit="mm")'), encoding="utf-8")
    lib.save("box", presets={"mine": preset_entry(width=80)})
    open_box("mine", width=95)
    code, checks = check_current("--no-build")
    assert (code, _codes(checks, "warning"), built) == (0, ["past-limit"], [])
    code, checks = check_current("--no-build", "--strict")
    assert (code, _codes(checks, "warning")) == (1, ["past-limit"])


def test_check_current_for_a_spec(
    lib: Library, open_in_app: Callable[..., None], check_current: Report, capsys: pytest.CaptureFixture[str]
) -> None:
    refuses = "\n    def __post_init__(self):\n        if self.d < 0:\n            raise ValueError('negative')\n"
    (lib.root / "specs" / "screw" / "screw.py").write_text(SCREW + refuses, encoding="utf-8")
    lib.save("specs/screw", presets={"m5": preset_entry(d=5.0), "bad": preset_entry(d=-1.0)})

    open_in_app(model="lib/specs/screw", preset="m5", params={"d": 5.0})
    code, checks = check_current()
    assert code == 0 and checks[-1]["message"] == "spec valid (1 preset(s))"

    open_in_app(model="lib/specs/screw", preset="m5", params={"d": -5.0})
    code, checks = check_current()
    assert (code, checks[-1]["message"]) == (1, "Preset 'm5' with d=-5.0: negative")

    open_in_app(model="lib/specs/screw")
    code, checks = check_current()
    assert (code, _codes(checks)) == (1, ["current-error"])
    capsys.readouterr()
    assert cli_main(["check", "--current", "--with", "d=1"]) == 2
    assert "--with needs exactly one model or component" in capsys.readouterr().err


def test_check_current_for_a_plain_script(
    lib: Library, open_in_app: Callable[..., None], check_current: Report, capsys: pytest.CaptureFixture[str]
) -> None:
    _write_script(lib)
    open_in_app(model="lib/plain", preset="base")
    code, checks = check_current("--no-build")
    assert (code, [c["code"] for c in checks]) == (0, ["script"])
    capsys.readouterr()
    assert cli_main(["check", "--current", "--with", "width=1"]) == 2
    assert "--with needs exactly one model or component" in capsys.readouterr().err


def test_check_current_moves_sliders_from_what_is_on_screen(
    lib: Library, open_box: Callable[..., None], monkeypatch: pytest.MonkeyPatch, check_current: Report
) -> None:
    starts: list[Any] = []
    monkeypatch.setattr(check.sliders.Sweep, "keep", lambda *_: None)
    monkeypatch.setattr(check.sliders.Sweep, "run", lambda _self, each, *_: starts.extend(each))
    open_box(width=81.5)
    code, _ = check_current("--sliders", "--with", "style=ribbed")
    assert code == 0
    [start] = starts
    assert (start.key, start.settings) == ("big", ("width=81.5", "style=ribbed"))
    assert (start.params["width"], start.params["style"]) == (81.5, "ribbed")


# --- preview and export ---


@pytest.mark.parametrize("command", BUILDING)
def test_current_builds_what_is_on_screen_with_settings_on_top(
    lib: Library, open_box: Callable[..., None], built: list[dict[str, Any]], command: str
) -> None:
    open_box(width=81.5, style="ribbed")
    assert cli_main([command, "--current"]) == 0
    assert cli_main([command, "--current", "--with", "width=12"]) == 0
    assert [(params["width"], params["style"]) for params in built] == [(81.5, "ribbed"), (12, "ribbed")]


@pytest.mark.parametrize("command", BUILDING)
def test_current_that_cannot_be_built(
    lib: Library,
    open_in_app: Callable[..., None],
    open_box: Callable[..., None],
    built: list[Any],
    capsys: pytest.CaptureFixture[str],
    command: str,
) -> None:
    def error(code: int, *args: str) -> str:
        capsys.readouterr()
        assert cli_main([command, "--current", *args]) == code
        captured = capsys.readouterr()
        assert captured.out == ""
        return captured.err

    open_box("gone")
    assert error(1) == "error: The preset open in SliderCAD is no longer there: gone\n"
    open_in_app(model="lib/box")
    assert error(1) == "error: SliderCAD has not loaded this model's values yet\n"
    open_in_app(model="lib/specs/screw")
    assert "no 3D geometry" in error(1)
    open_box()
    assert "--with widht: no such parameter" in error(2, "--with", "widht=1")
    open_box(width=-5)
    assert "[big with width=-5, style=ribbed] ValueError: width is negative" in error(1, "--with", "style=ribbed")

    source = lib.root / "box" / "box.py"
    code = source.read_text(encoding="utf-8")
    open_in_app(model="lib/box")
    source.write_text(f"import nothing_here\n{code}", encoding="utf-8")
    assert "No module named 'nothing_here'" in error(1)
    source.write_text("class BoxParams(:\n", encoding="utf-8")
    assert "not loaded" not in error(1)

    _write_script(lib)
    open_in_app(model="lib/plain", preset="base")
    assert "plain script" in error(2, "--with", "width=1")


def test_preview_current_names_its_preset_and_file(
    lib: Library, open_box: Callable[..., None], built: list[Any], capsys: pytest.CaptureFixture[str]
) -> None:
    def preview(*args: str) -> tuple[str, str]:
        assert cli_main(["preview", "--current", *args]) == 0
        lines = capsys.readouterr().out.splitlines()
        return Path(lines[0]).name, lines[-1]

    open_box()
    assert preview() == ("box_big.png", "preset: big")
    open_box(width=81.5)
    assert preview() == ("box_big_width_81.5.png", "preset: big")
    assert preview("--with", "style=ribbed") == ("box_big_width_81.5_style_ribbed.png", "preset: big")
    open_box("base", width=40)
    assert preview() == ("box.png", "preset: base")

    lib.save("box", presets={"mine": preset_entry(width=80), "big": {"params": {"width": 70}}})
    open_box("mine")
    assert preview() == ("box_mine.png", "preset: mine, user preset")
    open_box("big", width=70)
    assert preview() == ("box_big.png", "preset: big, with user changes")


def test_export_current_does_not_replace_the_usual_file(
    lib: Library, open_box: Callable[..., None], built: list[Any], tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    out = tmp_path / "out"

    def export(*args: str) -> str:
        capsys.readouterr()
        assert cli_main(["export", "--current", "--out", str(out), *args]) == 0
        [path] = capsys.readouterr().out.splitlines()
        return Path(path).name

    open_box()
    assert export("--format", "step", "--quality", "fine") == "box.step"
    assert (out / "box.step").read_text(encoding="utf-8") == "step fine 80.0"
    open_box(width=81.5)
    assert export() == "box_width_81.5.stl"
    assert export("--with", "style=ribbed") == "box_width_81.5_style_ribbed.stl"

    # A model that names its files by the changed values needs nothing added, unless the name stays the same.
    source = lib.root / "box" / "box.py"
    names = "\ndef export_filename(p: BoxParams):\n    return f'box_{p.width:.0f}'\n"
    source.write_text(source.read_text(encoding="utf-8") + names, encoding="utf-8")
    open_box(width=95)
    assert export() == "box_95.stl"
    open_box(style="ribbed")
    assert export() == "box_80_style_ribbed.stl"


def test_export_current_notes_the_users_changes(
    lib: Library, open_box: Callable[..., None], built: list[dict[str, Any]], capsys: pytest.CaptureFixture[str]
) -> None:
    lib.save("box", presets={"big": {"params": {"width": 70}}})
    open_box(width=70)
    assert cli_main(["export", "--current"]) == 0
    captured = capsys.readouterr()
    assert captured.err == "note: big is exported with the user's changes to it\n"
    assert Path(captured.out.strip()).name == "box.stl"
    assert built[-1]["width"] == 70


# --- With build123d ---


@pytest.fixture
def open_block(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, open_in_app: Callable[..., None]) -> Library:
    """A real model, open on `wide` (40 mm) with its width changed to 25."""
    library = Library(tmp_path)
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(library.config))
    source = (
        "from dataclasses import dataclass\nfrom build123d import Align, Box\nfrom slidercad import param\n\n"
        "@dataclass\nclass BlockParams:\n"
        "    width: float = param(10.0, min=5.0, max=50.0)\n    height: float = param(4.0, min=1.0, max=9.0)\n\n"
        "def create_block(p: BlockParams):\n"
        "    return Box(p.width, 6, p.height, align=(Align.CENTER, Align.CENTER, Align.MIN))\n"
    )
    library.add("block", source, {"base": {"label": "Small"}, "presets": {"wide": preset_entry(width=40.0)}})
    open_in_app(model="lib/block", preset="wide", params={"width": 25, "height": 4})
    return library


@pytest.mark.cad
def test_check_current_with_sliders_builds_from_the_screen(open_block: Library, check_current: Report) -> None:
    code, checks = check_current("--sliders")
    assert code == 0, checks
    assert [c["geometry"]["size"] for c in checks if c["code"] == "build"] == [[25.0, 6.0, 4.0]]
    [swept] = [c for c in checks if c["code"] == "sliders"]
    assert "2 controls tried" in swept["message"]


@pytest.mark.cad
@pytest.mark.skipif(np is None, reason="numpy is not installed")
def test_preview_current_draws_the_screen(
    open_block: Library, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    png = tmp_path / "block.png"
    args = ["preview", "--current", "--with", "height=8", "--size", "192", "--out", str(png)]
    assert cli_main(args) == 0
    assert png.read_bytes().startswith(b"\x89PNG")
    out = capsys.readouterr().out
    assert "25.0 x 6.0 x 8.0 mm" in out and out.endswith("preset: wide\n")


@pytest.mark.cad
def test_export_current_writes_the_screen(open_block: Library, tmp_path: Path) -> None:
    from build123d import import_step

    out = tmp_path / "out"
    assert cli_main(["export", "--current", "--with", "height=8", "--format", "step", "--out", str(out)]) == 0
    size = import_step(out / "block_width_25_height_8.step").bounding_box().size
    assert (size.X, size.Y, size.Z) == pytest.approx((25, 6, 8), abs=1e-3)


@pytest.mark.cad
def test_current_plain_script(
    open_block: Library, open_in_app: Callable[..., None], check_current: Report, tmp_path: Path
) -> None:
    """A script has no values, so it needs none from the app."""
    _write_script(open_block)
    open_in_app(model="lib/plain")
    code, checks = check_current()
    assert (code, checks[-1]["geometry"]["size"]) == (0, [3.0, 2.0, 1.0])
    assert cli_main(["export", "--current", "--out", str(tmp_path / "out")]) == 0
    assert (tmp_path / "out" / "plain.stl").is_file()
