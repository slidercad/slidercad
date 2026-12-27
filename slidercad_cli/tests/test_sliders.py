"""`check --sliders`: every control moved to its ends, and what that shows."""

from __future__ import annotations

import json
import multiprocessing
import os
import shutil
import stat
import sys
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, try_builds, workspace
from slidercad_cli.__main__ import main as cli_main

from .test_cli import REPO_ROOT, _write_model

# A box as SliderCAD reads one, without build123d.
_SHAPE = """
from dataclasses import dataclass
from typing import Literal
from slidercad import group, param

class _Vec:
    def __init__(self, x, y, z):
        self.X, self.Y, self.Z = x, y, z

class Shape:
    is_valid = True

    def __init__(self, x, y=10.0, z=10.0, low=0.0, solids=1):
        self.min, self.max = _Vec(0.0, 0.0, low), _Vec(x, y, low + z)
        self.volume = x * y * z
        self.count = solids

    def bounding_box(self):
        return self

    def solids(self):
        return [self] * self.count
"""

_BOX = (
    _SHAPE
    + """
@dataclass
class LipParams:
    enabled: bool = param(False)
    height: float = param(2.0, min=2.0, max=5.0)

@dataclass
class EarParams:
    size: float = param(3.0, min=3.0, max=4.0)

@dataclass
class InnerParams:
    width: float = param(1.0, min=1.0, max=9.0)

@dataclass
class TabParams:
    count: int = param(2, min=1, max=3)

@dataclass
class BoxParams:
    width: float = param(10.0, min=8.0, max=lambda p: p.depth * 2)
    depth: float = param(10.0, min=10.0, max=20.0)
    style: Literal["plain", "ribbed"] = param("plain")
    lip: LipParams = group(LipParams)
    ear: EarParams | None = group(EarParams, enabled=False)
    inner: InnerParams = group(InnerParams, bind={"width": "width"})
    tabs: TabParams = group(TabParams, when={"style": "ribbed"})
    idle: float = param(1.0, min=0.0, max=2.0)
    named: float = param(1.0, min=0.0, max=2.0)
    shown: float = param(1.0, min=0.0, max=2.0)

def create_box(p: BoxParams):
    if p.depth > 15:
        raise ValueError(f"depth {p.depth} is too deep")
    if p.width > 19:
        int("wide")
    lip = p.lip.height if p.lip.enabled else 0.0
    ear = p.ear.size if p.ear else 0.0
    ribs = p.tabs.count if p.style == "ribbed" else 0
    return Shape(p.width, p.depth + ribs, 10.0 + lip, low=-ear, solids=2 if lip > 4 else 1)

def preview_box(p: BoxParams):
    return Shape(1.0 + p.shown)

def export_filename(p: BoxParams) -> str:
    return f"box_{int(p.named)}"
"""
)


def _sweep(lib: Path, **options: Any) -> tuple[int, list[dict[str, Any]]]:
    code, report = check.run_check([lib], with_sliders=True, **options)
    return code, [c for f in report["files"] for c in f["checks"] if c["code"].startswith("slider")]


def _by_settings(checks: list[dict[str, Any]]) -> dict[str, str]:
    return {" ".join(c["with"]): c["code"].removeprefix("slider-") for c in checks if "with" in c}


def test_each_control_is_tried_at_its_ends(tmp_path: Path, cad_available: None) -> None:
    _write_model(tmp_path, "box", _BOX)

    code, checks = _sweep(tmp_path)

    assert code == 1
    assert _by_settings(checks) == {
        # The model's own limit on width is twice the depth.
        "width=20.0": "build-error",
        "depth=20.0": "refused",
        # A section that is off is switched on along with what is in it, by either kind of switch.
        "lip.enabled=true lip.height=5.0": "splits-part",
        # ear.size is then tried from there, where it lifts nothing that was on the bed.
        "ear={}": "off-the-bed",
        "idle=0.0": "no-effect",
    }
    assert [(c["severity"], c["key"], c["path"]) for c in checks[:2]] == [
        ("error", "base", "width"),
        ("warning", "base", "depth"),
    ]
    assert checks[0]["details"][0].startswith("at ")
    summary = checks[-1]
    assert summary["message"].startswith("sliders: 10 controls tried")
    # `bind=` sets inner.width, and nothing shows the tabs from Base.
    assert summary["details"] == ["not reached from any preset, so not tried: tabs.count"]


def test_a_field_another_preset_shows_is_tried_from_it(tmp_path: Path, cad_available: None) -> None:
    presets = {"presets": {"ribbed": {"label": "Ribbed", "params": {"style": "ribbed", "idle": 2.0}}}}
    _write_model(tmp_path, "box", _BOX, presets=presets)

    _, checks = _sweep(tmp_path)
    assert checks[-1]["message"].startswith("sliders: 11 controls tried")
    assert "details" not in checks[-1]

    _, checks = _sweep(tmp_path, preset="ribbed")
    assert {c["key"] for c in checks if "with" in c} == {"ribbed"}

    # With `--with`, those values are the start, and every try says how to get there.
    _, report = check.run_check([tmp_path / "box"], with_sliders=True, settings=["lip.enabled=true"])
    tries = [c["with"] for c in report["files"][0]["checks"] if "with" in c]
    assert tries and all(settings[0] == "lip.enabled=true" for settings in tries)


def test_a_component_picker_and_a_spec_picker_try_what_fits(tmp_path: Path, cad_available: None) -> None:
    lib = tmp_path / "lib"
    lib.mkdir()
    (lib / "library.json").write_text('{"id": "lib"}', encoding="utf-8")
    sizes = {f"s{n}": {"label": f"S{n}", "params": {"d": float(n)}} for n in range(1, 13)}
    _write_model(
        lib / "specs",
        "pin",
        '__role__ = "spec"\nfrom dataclasses import dataclass\nfrom slidercad import param\n\n'
        "@dataclass\nclass PinParams:\n    d: float = param()\n",
        presets={"preferred": "s1", "presets": sizes},
    )
    _write_model(
        lib,
        "peg",
        _SHAPE
        + """
from specs.pin.pin import PinParams

@dataclass
class PegParams:
    pin: PinParams = group(PinParams, preset="s1", compatible=lambda s, p: s.d < 12 or "too thick")

def create_peg(p: PegParams):
    if p.pin.d == 11:
        raise KeyError("pin")
    return Shape(p.pin.d)
""",
    )

    _, checks = _sweep(lib)
    assert _by_settings(checks) == {"pin=s11": "build-error"}
    assert checks[-1]["details"] == ["pin: tried 8 of 10 presets"]


def test_tries_that_fail_alike_are_one_line_of_text(tmp_path: Path, cad_available: None) -> None:
    _write_model(
        tmp_path,
        "box",
        _SHAPE
        + """
@dataclass
class BoxParams:
    a: int = param(5, min=1, max=9)
    b: bool = param(False)
    c: bool = param(False)

def create_box(p: BoxParams):
    if p.a != 5:
        raise ValueError(f"a must be 5, not {p.a}")
    if p.b or p.c:
        raise KeyError("flag")
    return Shape(10.0)
""",
    )
    _, report = check.run_check([tmp_path], with_sliders=True)
    text = check.format_human_report(report)
    assert "[a=1, a=9] the model refuses it: a must be 5, not 1" in text
    assert "[b=true, c=true] KeyError" in text


def test_sliders_exit_codes_and_json(tmp_path: Path, cad_available: None, capsys: pytest.CaptureFixture[str]) -> None:
    _write_model(
        tmp_path,
        "box",
        _SHAPE
        + """
@dataclass
class BoxParams:
    idle: int = param(5, min=1, max=9)

def create_box(p: BoxParams):
    print("building")
    return Shape(10.0)
""",
    )
    target = str(tmp_path / "box")

    assert cli_main(["check", target, "--sliders", "--json"]) == 0
    checks = json.loads(capsys.readouterr().out)["files"][0]["checks"]
    assert [c["with"] for c in checks if c["code"] == "slider-no-effect"] == [["idle=1"]]
    assert cli_main(["check", target, "--sliders", "--strict"]) == 1
    assert cli_main(["check", target, "--sliders", "--no-build"]) == 2
    assert "--no-build" in capsys.readouterr().err


@pytest.mark.cad
def test_real_cad_sliders(tmp_path: Path) -> None:
    _write_model(
        tmp_path,
        "plate",
        """
from dataclasses import dataclass
from build123d import Box, Cylinder, Pos
from slidercad import param

@dataclass
class PlateParams:
    hole: float = param(2.0, min=2.0, max=30.0)
    spread: float = param(5.0, min=4.0, max=6.0)
    idle: float = param(1.0, min=0.0, max=2.0)

def create_plate(p: PlateParams):
    if p.hole > 25:
        raise ValueError("hole wider than the plate")
    plate = Box(20, 20, 4)
    # Two small holes that move apart, which leaves the volume, area, box and centre as they were.
    plate -= Pos(p.spread) * Cylinder(1, 4) + Pos(-p.spread) * Cylinder(1, 4)
    plate -= Cylinder(p.hole / 2, 4)
    return Pos(0, 0, 2) * plate
""",
    )
    code, checks = _sweep(tmp_path)
    assert code == 0
    assert _by_settings(checks) == {"hole=30.0": "refused", "idle=0.0": "no-effect"}


def _sdk_in_use() -> str:
    import slidercad

    return str(slidercad.__file__)


def test_a_spawned_process_uses_the_bundled_sdk(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    decoy, bundled, lib = tmp_path / "decoy", tmp_path / "bundled", tmp_path / "lib"
    (decoy / "slidercad").mkdir(parents=True)
    (decoy / "slidercad" / "__init__.py").write_text("raise ImportError('not the bundled SDK')\n", encoding="utf-8")
    shutil.copytree(REPO_ROOT / "python" / "slidercad", bundled / "slidercad")
    state, [model] = workspace.build_workspace([_write_model(lib, "box", _BOX)])
    meta, lib_root = workspace.resolve_single_model(state, model)
    libraries = [{key: entry[key] for key in ("id", "name", "path")} for entry in state.libraries]

    monkeypatch.setenv("SLIDERCAD_SDK_DIR", str(bundled))
    monkeypatch.setenv("PYTHONPATH", os.pathsep.join([str(decoy), str(REPO_ROOT)]))
    monkeypatch.setattr(sys, "path", [str(decoy), *sys.path])  # a spawned process starts with its parent's
    context = multiprocessing.get_context("spawn")
    setup = (libraries, str(meta["id"]), lib_root)
    with ProcessPoolExecutor(1, context, initializer=try_builds._start_process, initargs=setup) as pool:
        assert Path(pool.submit(_sdk_in_use).result()).resolve() == (bundled / "slidercad" / "__init__.py").resolve()


@pytest.mark.parametrize("was_closed", [False, True])
def test_silencing_stderr_leaves_no_descriptor_behind(was_closed: bool, monkeypatch: pytest.MonkeyPatch) -> None:
    opened: list[int] = []
    real_open = os.open

    def recording_open(*args: Any) -> int:
        opened.append(real_open(*args))
        return opened[-1]

    saved = os.dup(2)
    try:
        if was_closed:
            os.close(2)
        monkeypatch.setattr(os, "open", recording_open)
        try_builds._silence_stderr()
        monkeypatch.undo()
        is_device = stat.S_ISCHR(os.fstat(2).st_mode)
        os.write(2, b"nobody sees this")
    finally:
        os.dup2(saved, 2)
        os.close(saved)

    assert is_device
    assert len(opened) == 1 and (opened[0] == 2) is was_closed
    if not was_closed:
        with pytest.raises(OSError):
            os.fstat(opened[0])


@pytest.mark.cad
def test_builds_in_other_processes_match_builds_in_this_one(tmp_path: Path) -> None:
    (tmp_path / "sizes.py").write_text("DEPTH = 10\n", encoding="utf-8")
    source = (
        "from build123d import Box\n\nfrom sizes import DEPTH\n\n"
        "def create_box(width: float = 10.0):\n"
        "    print('building')\n"
        "    if width < 0:\n"
        "        raise ValueError('too narrow')\n"
        "    return Box(width, DEPTH, 10)\n"
    )
    (tmp_path / "library.json").write_text('{"id": "lib"}', encoding="utf-8")
    state, [model] = workspace.build_workspace([_write_model(tmp_path, "box", source)])
    meta, lib_root = workspace.resolve_single_model(state, model)
    builder = try_builds.Builder(state, meta, lib_root)
    cases = [{"width": 5.0}, {"width": -1.0}, {"width": 7.0}]

    apart = list(builder.build_each(cases, seconds_each=try_builds._WORTH_IT_SECONDS))

    assert apart == [builder.build(case) for case in cases]
    assert [isinstance(outcome, try_builds.Failed) for outcome in apart] == [False, True, False]
    assert not list(tmp_path.rglob("__pycache__"))
