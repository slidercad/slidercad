"""`slidercad-cli benchmark`: what opening a model and editing it takes."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import benchmark, workspace
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker import cad_warmup

from .test_cli import _write_model

_LUG = """__role__ = "component"

import build123d as bd


def create(size: float = 8.0) -> bd.Part:
    lug = bd.Box(size, size, size)
    for step in range(12):
        lug -= bd.Pos(0, 0, step * 0.3) * bd.Cylinder(1 + step * 0.1, size / 4)
    return bd.fillet(lug.edges().filter_by(bd.GeomType.LINE), 0.2)
"""

_MODEL = """from dataclasses import dataclass

import build123d as bd
from components.lug import create as make_lug


@dataclass
class ArmParams:
    reach: float = 20.0
    size: float = 8.0
    fail_ref: bool = False


def create(p: ArmParams):
    if p.reach < 0:
        raise ValueError("no reach")
    lug = make_lug(p.size)
    lug.label = "Lug"
    arm = bd.Pos(p.size, 0, 0) * bd.Box(p.reach, 4, 4)
    arm.label = "Arm"
    return bd.Compound(children=[lug, arm])


def reference(p: ArmParams):
    if p.fail_ref:
        raise RuntimeError("bad reference")
    return bd.Pos(0, 0, -20) * bd.Box(50, 50, 2)
"""


@pytest.mark.parametrize(
    ("vary", "settings"),
    [
        ("a.b=6,7.5", ["a.b=6", "a.b=7.5"]),
        ("style=round, flat", ["style=round", "style=flat"]),
        ("w=36:37:0.5", ["w=36.0", "w=36.5", "w=37.0"]),
        ("w=0:0.3:0.1", ["w=0.0", "w=0.1", "w=0.2", "w=0.3"]),  # as typed, without rounding errors
        ("w=3:1:-1", ["w=3", "w=2", "w=1"]),
    ],
)
def test_the_values_to_try(vary: str, settings: list[str]) -> None:
    assert benchmark.varied_values(vary) == settings


@pytest.mark.parametrize(
    "vary",
    [
        "w",
        "w=",
        "=1",
        "w=1:2:0",
        "w=1:2:x",
        "w=2:1:1",
        "w=2:1:2",
        "w=1:2:-2",
        "w=0:1e9:0.1",
        "w=1:nan:1",
        "w=0:1:inf",
        "w=0:inf:1",
        "w=-inf:0:1",
    ],
)
def test_values_that_make_no_sense(vary: str) -> None:
    with pytest.raises(workspace.SetupError, match="--vary"):
        benchmark.varied_values(vary)


def _row(total: float, **more: Any) -> dict[str, Any]:
    return {"total_ms": total, "parts_shown_ms": total / 2, "cached": False, "cache_mb": 1, "memory_mb": total, **more}


def test_the_summary_is_of_the_edits_that_were_built() -> None:
    rows = [_row(900), _row(30), _row(0, cached=True), {"error": "no"}, _row(10), _row(20)]
    summary = benchmark.summarize(rows)
    assert summary is not None
    assert (summary["edits"], summary["median_ms"], summary["p90_ms"], summary["max_ms"]) == (3, 20, 30, 30)
    assert (summary["memory_mb_half"], summary["memory_mb_end"]) == (10, 20)
    assert benchmark.summarize(rows[:1]) is None
    no_memory = benchmark.summarize([_row(900), _row(30, memory_mb=None)])
    assert no_memory is not None and "memory_mb_end" not in no_memory


@pytest.fixture
def arm(tmp_path: Path) -> str:
    cad_warmup.wait()
    if not cad_warmup.HAS_BUILD123D:
        pytest.skip("needs build123d")
    lib = tmp_path / "lib"
    (lib / "components").mkdir(parents=True, exist_ok=True)
    (lib / "library.json").write_text('{"id": "test_lib"}\n', encoding="utf-8")
    (lib / "components" / "lug.py").write_text(_LUG, encoding="utf-8")
    return str(_write_model(lib, "arm", _MODEL, None))


def _benchmark(capsys: pytest.CaptureFixture[str], *arguments: str) -> tuple[int, dict[str, Any]]:
    code = cli_main(["benchmark", *arguments, "--json"])
    return code, json.loads(capsys.readouterr().out)


def test_edits_reuse_what_did_not_change(arm: str, capsys: pytest.CaptureFixture[str]) -> None:
    code, report = _benchmark(capsys, arm, "--vary", "reach=25,30")
    opened, *edits = report["builds"]
    assert code == 0
    assert [row["edit"] for row in report["builds"]] == ["open", "reach=25", "reach=30"]
    assert (opened["components_reused"], opened["meshes_reused"], opened["meshes_built"]) == (0, 0, 3)
    for row in edits:
        assert (row["components_reused"], row["components_built"]) == (1, 0)
        assert (row["meshes_reused"], row["meshes_built"]) == (2, 1)
        assert 0 < row["sent_bytes"] < opened["sent_bytes"]
        assert 0 < row["parts_shown_ms"] <= row["total_ms"]
    assert report["summary"]["edits"] == 2


def test_opening_includes_importing_what_the_model_uses(arm: str, tmp_path: Path) -> None:
    lug = Path(arm).parents[1] / "components" / "lug.py"
    imports = tmp_path / "imports.txt"
    lug.write_text(f"{_LUG}\nwith open({str(imports)!r}, 'a') as log:\n    log.write('x')\n", encoding="utf-8")
    assert cli_main(["benchmark", arm, "--vary", "reach=25"]) == 0
    # Once to read the values, and once again as the model opens.
    assert imports.read_text(encoding="utf-8") == "xx"


def test_without_reuse_everything_is_built_again(arm: str, capsys: pytest.CaptureFixture[str]) -> None:
    code, report = _benchmark(capsys, arm, "--vary", "reach=25,20,25", "--with", "size=9", "--no-reuse")
    assert (code, report["reuse"], report["with"]) == (0, False, ["size=9"])
    for row in report["builds"]:
        assert row["cached"] is False
        assert (row["components_reused"], row["meshes_reused"], row["meshes_built"]) == (0, 0, 3)


def test_reference_failure_surfaces_as_error(arm: str, capsys: pytest.CaptureFixture[str]) -> None:
    code, report = _benchmark(capsys, arm, "--vary", "fail_ref=true", "--vary", "reach=25")
    _, failed, recovered = report["builds"]
    assert code == 1
    assert failed["edit"] == "fail_ref=true"
    assert "bad reference" in failed["error"]
    assert "error" not in recovered
    assert report["summary"]["edits"] == 1


def test_meshes_reused_never_goes_negative_after_eviction(monkeypatch: pytest.MonkeyPatch) -> None:
    class FakeState:
        def __init__(self) -> None:
            self.calls = 0

        def render(self, model_id: str, params: dict[str, Any], **kwargs: Any) -> dict[str, Any]:
            self.calls += 1
            if self.calls == 1:
                return {
                    "ok": True,
                    "cached": False,
                    "reference_pending": True,
                    "tessellate_time_ms": 10.0,
                    "stages": {"parts_ms": 20.0, "reference_ms": 0.0, "layout_ms": 0.0},
                    "reuse": {"components_reused": 0, "components_built": 0, "meshes_reused": 0, "meshes_built": 2},
                    "shapes": {"parts": [{"mesh": "a"}, {"mesh": "b"}]},
                }
            # Simulate meshes evicted before pass 2 so pass 2 reports fewer meshes_reused than pass 1 parts.
            return {
                "ok": True,
                "cached": False,
                "tessellate_time_ms": 15.0,
                "stages": {"parts_ms": 0.0, "reference_ms": 30.0, "layout_ms": 0.0},
                "reuse": {"components_reused": 0, "components_built": 0, "meshes_reused": 0, "meshes_built": 3},
                "shapes": {"parts": [{"mesh": "a"}, {"mesh": "b"}, {"mesh": "ref"}]},
            }

        def cache_bytes(self) -> int:
            return 0

    row, _ = benchmark.time_build(FakeState(), "lib/arm", benchmark.Edit("open", {}), benchmark.Screen(), reuse=True)  # type: ignore[arg-type]
    assert row["meshes_reused"] == 0


def test_the_app_has_only_the_meshes_on_screen() -> None:
    def answer(*parts: str, reference: str = "", pending: bool = False) -> dict[str, Any]:
        shapes = {"parts": [{"id": f"/m/{key}", "mesh": key} for key in (*parts, *filter(None, [reference]))]}
        return {"shapes": shapes, "reference_part_ids": [f"/m/{reference}"], "reference_pending": pending}

    screen = benchmark.Screen().after(answer("a", "b", reference="r1"))
    assert screen == (("a", "b"), ("r1",))
    # A part that the edit replaced is gone at once, and the reference geometry once its replacement is there.
    screen = screen.after(answer("a", "c", pending=True))
    assert screen == (("a", "c"), ("r1",))
    assert screen.after(answer("a", "c", reference="b")) == (("a", "c"), ("b",))


def test_an_edit_that_fails_does_not_end_the_session(arm: str, capsys: pytest.CaptureFixture[str]) -> None:
    code, report = _benchmark(capsys, arm, "--vary", "reach=-1,25")
    _, failed, after = report["builds"]
    assert code == 1
    assert failed == {"edit": "reach=-1", "error": "ValueError: no reach"}
    assert after["components_reused"] == 1

    assert cli_main(["benchmark", arm, "--vary", "reach=-1,25"]) == 1
    printed = capsys.readouterr().out
    assert "failed: ValueError: no reach" in printed
    assert "1 edits: median" in printed
