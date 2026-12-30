"""What `show` and `check` say of the callouts of a model's parameters, groups and links."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check
from slidercad_cli.__main__ import main as cli_main

from .test_cli import _write_model

_PIN = """
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class PinParams:
    d: float = param()
"""
_PINS = {"preferred": "thin", "presets": {"thin": {"label": "Thin", "params": {"d": 2.0}}}}
_PEG = """
from dataclasses import dataclass
from slidercad import group, param
from specs.pin.pin import PinParams

@dataclass
class TipParams:
    length: float = param(2.0)

@dataclass
class PegParams:
    width: float = param(10.0, callout=("warning", "Check the bed"))
    depth: float = param(5.0, callout=lambda p: ("critical", "Too deep") if p.depth > 8 else NOTHING)
    tip: TipParams = group(TipParams, callout="Printed apart")
    pin: PinParams = group(PinParams, preset="thin", callout="Steel only")
    spare: PinParams = group(PinParams, preset="thin", callout=lambda p: f"Spare for {p.width:g}")

def create(p: PegParams):
    return p
"""


def _library(tmp_path: Path, nothing: str = "None") -> Path:
    lib = tmp_path / "lib"
    lib.mkdir()
    (lib / "library.json").write_text('{"id": "lib"}', encoding="utf-8")
    _write_model(lib / "specs", "pin", _PIN, presets=_PINS)
    _write_model(lib, "peg", _PEG.replace("NOTHING", nothing))
    return lib


def _show(lib: Path, capsys: pytest.CaptureFixture[str], *args: str) -> str:
    assert cli_main(["show", "lib/peg", "--library", str(lib), *args]) == 0
    return capsys.readouterr().out


def test_show_gives_fixed_callouts_and_notes_dynamic_ones(
    tmp_path: Path, cad_warmup_done: None, capsys: pytest.CaptureFixture[str]
) -> None:
    lib = _library(tmp_path)
    payload = json.loads(_show(lib, capsys, "--json"))
    parameters = {p["path"]: p for p in payload["parameters"]}
    links = {link["group"]: link for link in payload["links"]}
    assert parameters["width"]["callout"] == {"severity": "warning", "text": "Check the bed"}
    assert links["pin"]["callout"] == {"severity": "info", "text": "Steel only"}
    for entry in (parameters["depth"], links["spare"]):
        assert entry["dynamic"] == ["callout"]
        assert "callout" not in entry

    lines = _show(lib, capsys).splitlines()
    assert lines[lines.index("  width = 10.0  [float, step 0.5]") + 1] == "      [warning] Check the bed"
    assert "  depth = 5.0  [float, step 0.1, callout set by the model]" in lines
    assert "  pin: spec lib/specs/pin, preset thin" in lines
    assert "      [info] Steel only" in lines
    assert "  spare: spec lib/specs/pin, preset thin (callout set by the model)" in lines


def test_show_with_values_gives_the_callouts_for_them(
    tmp_path: Path, cad_warmup_done: None, capsys: pytest.CaptureFixture[str]
) -> None:
    lib = _library(tmp_path)

    def shown(setting: str) -> dict[str, dict[str, Any]]:
        fields = json.loads(_show(lib, capsys, "--json", "--with", setting))["evaluated"]["fields"]
        return {f["path"]: f["callout"] for f in fields if "callout" in f}

    fixed = {
        "width": {"severity": "warning", "text": "Check the bed"},
        "tip": {"severity": "info", "text": "Printed apart"},
        "pin": {"severity": "info", "text": "Steel only"},
    }
    assert shown("width=4") == {**fixed, "spare": {"severity": "info", "text": "Spare for 4"}}
    assert shown("depth=9") == {
        **fixed,
        "depth": {"severity": "critical", "text": "Too deep"},
        "spare": {"severity": "info", "text": "Spare for 10"},
    }

    text = _show(lib, capsys, "--with", "depth=9")
    assert "  depth = 9\n      [critical] Too deep\n" in text
    assert "  tip: on\n      [info] Printed apart\n" in text  # a group that is on has a line for its callout
    assert "  spare: thin\n      [info] Spare for 10\n" in text


def _peg_checks(lib: Path) -> list[dict[str, Any]]:
    _, report = check.run_check([lib], no_build=True)
    return next(f for f in report["files"] if f["file"].endswith("peg.py"))["checks"]


@pytest.mark.parametrize("nothing", ["None", "''", "('warning', ' ')", "'Fine'"])
def test_check_passes_valid_callouts(tmp_path: Path, cad_available: None, nothing: str) -> None:
    checks = _peg_checks(_library(tmp_path, nothing))
    assert [c for c in checks if c["severity"] in ("warning", "error") and "callout" in c["message"]] == []
    assert [c["message"] for c in checks if c["code"] == "dynamic"] == ["dynamic limits evaluated (1 case(s))"]


@pytest.mark.parametrize(
    ("nothing", "message"),
    [
        ("p.missing", "AttributeError: 'PegParams' object has no attribute 'missing'"),
        ("('bad', 'Hot')", "severity must be one of 'info', 'warning', 'critical', got 'bad'"),
    ],
)
def test_check_warns_about_a_callout_that_fails(
    tmp_path: Path, cad_available: None, nothing: str, message: str
) -> None:
    failed = [c for c in _peg_checks(_library(tmp_path, nothing)) if c["code"] == "dynamic-error"]
    assert [(c["severity"], c["path"], c["message"]) for c in failed] == [
        ("warning", "depth", f"[base] depth callout=: {message}")
    ]


def test_check_fails_a_fixed_callout_that_is_wrong(tmp_path: Path, cad_available: None) -> None:
    lib = _library(tmp_path)
    source = _PEG.replace("NOTHING", "None").replace('("warning", "Check the bed")', '("Check the bed", "warning")')
    _write_model(lib, "peg", source)
    assert any(c["severity"] == "error" and "did you mean ('warning'" in c["message"] for c in _peg_checks(lib))
