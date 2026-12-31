"""What `check` says of each preset's values, and which mistakes keep it from building the one it was asked for."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker.state import WorkerState

from .test_cli import _write_model
from .test_sliders import _SHAPE

_PEG = (
    _SHAPE
    + """
from specs.pin.pin import PinParams

@dataclass
class InnerParams:
    width: float = param(1.0, max=5.0)

@dataclass
class LipParams:
    enabled: bool = param(False)
    height: float = param(9.0, max=5.0)

@dataclass
class PegParams:
    width: float = param(10.0, min=1.0, max=50.0)
    depth: float = param(10.0, max=lambda p: p.width * 2)
    ribbed: bool = param(False)
    ribs: int = param(9, max=5, when={"ribbed": True})
    inner: InnerParams = group(InnerParams, bind={"width": "width"})
    lip: LipParams = group(LipParams)
    pin: PinParams = group(PinParams, preset="thin", compatible=lambda s, p: s.d < p.width or "too thick")

def create(p: PegParams):
    if p.width == 13:
        raise KeyError("unlucky")
    return Shape(p.width)
"""
)
_PIN = (
    '__role__ = "spec"\nfrom dataclasses import dataclass\nfrom slidercad import param\n\n'
    "@dataclass\nclass PinParams:\n    d: float = param()\n"
)
_PINS = {
    "preferred": "thin",
    "presets": {k: {"label": k, "params": {"d": d}} for k, d in (("thin", 1.0), ("fat", 8.0))},
}


_EXCEEDED = "set limits exceeded and the model may not work as expected"


def _library(tmp_path: Path, presets: dict[str, Any], source: str = _PEG, **more: Any) -> Path:
    lib = tmp_path / "lib"
    lib.mkdir()
    (lib / "library.json").write_text('{"id": "lib"}', encoding="utf-8")
    _write_model(lib / "specs", "pin", _PIN, _PINS)
    doc = {"base": {"label": "Standard"}, "presets": presets, **more}
    return _write_model(lib, "peg", source, doc)


def _preset(picks: dict[str, str] | None = None, **params: Any) -> dict[str, Any]:
    return {"label": "A preset", "params": params, "component_presets": picks or {}}


def _checks(model: Path, **options: Any) -> list[dict[str, Any]]:
    _, report = check.run_check([model], **options)
    return report["files"][0]["checks"]


def _found(checks: list[dict[str, Any]], *severities: str) -> list[tuple[str, str | None, str | None]]:
    return [(c["code"], c.get("key"), c.get("path")) for c in checks if c["severity"] in severities]


@pytest.mark.parametrize("no_build", [True, False])
def test_values_past_a_limit_or_ruled_out_are_warned_about(tmp_path: Path, cad_available: None, no_build: bool) -> None:
    model = _library(
        tmp_path,
        {
            "wide": _preset(width=60.0),
            "deep": _preset(depth=30.0),
            "ribbed": _preset(ribbed=True),
            "lipped": _preset(lip={"enabled": True}),
            "thick": _preset({"pin": "fat"}, width=6.0),
        },
    )
    checks = _checks(model, no_build=no_build)

    # Base has the same values in `ribs`, `inner.width` and `lip.height`, but shows none of them.
    assert _found(checks, "warning", "error") == [
        ("past-limit", "wide", "width"),
        ("past-limit", "deep", "depth"),
        ("past-limit", "ribbed", "ribs"),
        ("past-limit", "lipped", "lip.height"),
        ("incompatible-spec-preset", "thick", "pin"),
    ]
    messages = {c["key"]: c["message"] for c in checks if c["severity"] == "warning"}
    assert messages["deep"] == f"[deep] depth = 30.0 is above its set max of 20.0 — {_EXCEEDED}"
    assert messages["thick"] == "[thick] pin is on 'fat', which its compatible= rules out: too thick"
    assert [c["message"] for c in checks if c["code"] == "dynamic"] == ["dynamic limits evaluated (6 case(s))"]


@pytest.mark.parametrize(
    ("options", "sizes"),
    [
        ({}, {"base": (2.0, 80.0), "swapped": (70.0, 1.0)}),
        ({"settings": ["width=99.5", "height=0.5"]}, {"base": (99.5, 0.5)}),
    ],
)
def test_static_limits_are_soft(
    tmp_path: Path, cad_available: None, options: dict[str, Any], sizes: dict[str, tuple[float, float]]
) -> None:
    source = (
        _SHAPE
        + """
@dataclass
class BoxParams:
    width: float = param(2.0, min=5.0, max=50.0)
    height: float = param(80.0, min=5.0, max=50.0)

def create(p: BoxParams):
    return Shape(p.width, p.height)
"""
    )
    doc = {"base": {"label": "Standard"}, "presets": {"swapped": _preset(width=70.0, height=1.0)}}
    code, report = check.run_check([_write_model(tmp_path, "box", source, doc)], **options)
    checks = report["files"][0]["checks"]

    assert (code, _found(checks, "error")) == (0, [])
    warned = [
        (c["code"], c["key"], c["path"], c["message"].partition("] ")[2]) for c in checks if c["severity"] == "warning"
    ]

    def warning(key: str, path: str, value: float) -> tuple[str, str, str, str]:
        limit = "below its set min of 5.0" if value < 5 else "above its set max of 50.0"
        return "past-limit", key, path, f"{path} = {value} is {limit} — {_EXCEEDED}"

    assert warned == [
        warning(key, path, value)
        for key, size in sizes.items()
        for path, value in zip(("width", "height"), size, strict=True)
    ]
    # The size built is made of the values `create` was given.
    built = {c["key"]: c["message"] for c in checks if c["code"] == "build"}
    assert built.keys() == sizes.keys()
    for key, (width, height) in sizes.items():
        assert f"{width} x {height} x 10.0 mm" in built[key]


def test_a_preset_that_does_not_build_still_says_it_is_past_a_limit(tmp_path: Path, cad_available: None) -> None:
    model = _library(tmp_path, {"bad": _preset(width=13.0, depth=99.0)})
    assert _found(_checks(model), "warning", "error") == [("build-error", "bad", None), ("past-limit", "bad", "depth")]


@pytest.mark.parametrize(
    ("limits", "message"),
    [
        ("min=20.0, max=5.0", "its min of 20.0 is above its max of 5.0"),
        ("min=20.0, max=lambda p: 5.0", "its min is above its max (max= returned 5, below the minimum of 20)"),
        ("min=lambda p: 20.0, max=5.0", "its min is above its max (min= returned 20, above the maximum of 5)"),
    ],
)
def test_limits_the_wrong_way_round_are_said_once(
    tmp_path: Path, cad_available: None, limits: str, message: str
) -> None:
    source = (
        f"{_SHAPE}\n@dataclass\nclass BoxParams:\n    width: float = param(10.0, {limits})\n\n"
        "def create(p: BoxParams):\n    return Shape(p.width)\n"
    )
    warned = [c for c in _checks(_write_model(tmp_path, "box", source)) if c["severity"] != "ok"]
    assert [(c["code"], c["path"], c["message"]) for c in warned] == [
        ("inverted-limits", "width", f"[base] width: {message}")
    ]


def test_dynamic_functions_run_once_for_each_preset(
    tmp_path: Path, cad_available: None, monkeypatch: pytest.MonkeyPatch
) -> None:
    calls: list[float] = []
    evaluate_dynamic = WorkerState.evaluate_dynamic

    def counted(self: WorkerState, model_id: str, params: dict[str, Any], *rest: Any) -> Any:
        calls.append(params["width"])
        return evaluate_dynamic(self, model_id, params, *rest)

    monkeypatch.setattr(WorkerState, "evaluate_dynamic", counted)
    _checks(_library(tmp_path, {"wide": _preset(width=20.0)}))
    assert calls == [10.0, 20.0]


def test_a_changed_value_is_checked_even_where_it_does_not_show(tmp_path: Path, cad_available: None) -> None:
    checks = _checks(_library(tmp_path, {}), settings=["ribs=7"])
    assert _found(checks, "warning") == [("past-limit", "base", "ribs")]


_STALE = {"stale": _preset(gone=1.0), "wide": _preset(width=20.0)}


@pytest.mark.parametrize(
    ("options", "built"),
    [
        ({"preset": "base"}, "base"),
        ({"preset": "wide"}, "wide"),
        ({"settings": ["width=12"]}, "base"),
        ({"preset": "wide", "settings": ["width=12"]}, "wide"),
    ],
)
@pytest.mark.parametrize(
    ("doc", "error"),
    [
        ({"presets": _STALE}, "unknown-param"),
        ({"presets": _STALE, "preferred": "nope"}, "unknown-preferred"),
        ({"presets": {**_STALE, "stale": {"label": 5}}}, "invalid-type"),
        ({"presets": {**_STALE, "stale": "text"}}, "invalid-type"),
        ({"presets": _STALE, "tags": "desk"}, "invalid-type"),
    ],
)
def test_a_mistake_in_another_preset_does_not_stop_the_one_asked_for(
    tmp_path: Path, cad_available: None, options: dict[str, Any], built: str, doc: dict[str, Any], error: str
) -> None:
    model = _library(tmp_path, **doc)
    code, report = check.run_check([model], **options)
    checks = report["files"][0]["checks"]

    assert code == 1
    assert error in [c["code"] for c in checks if c["severity"] == "error"]
    assert [c["key"] for c in checks if c["code"] == "build"] == [built]
    assert not any(c["code"] == "schema" for c in checks)
    # Every preset is checked without one to ask for, so there the file has to be right first.
    assert not any(c["code"] == "build" for c in _checks(model))


@pytest.mark.parametrize(
    ("presets", "requested", "error"),
    [
        (_STALE, "stale", "unknown-param"),
        ({"stale": "text"}, "stale", "invalid-type"),
        ({"stale": _preset({"pin": "gone"})}, "stale", "unknown-component-preset"),
        ("text", "wide", "invalid-type"),
    ],
)
def test_a_mistake_in_the_preset_asked_for_stops_the_check(
    tmp_path: Path, cad_available: None, presets: Any, requested: str, error: str
) -> None:
    checks = _checks(_library(tmp_path, presets), preset=requested)
    assert [c["code"] for c in checks if c["severity"] == "error"] == [error]
    assert not any(c["code"] == "build" for c in checks)


def test_base_builds_when_presets_is_not_an_object(tmp_path: Path, cad_available: None) -> None:
    checks = _checks(_library(tmp_path, "text"), preset="base")  # type: ignore[arg-type]
    assert [c["code"] for c in checks if c["severity"] == "error"] == ["invalid-type"]
    assert [c["key"] for c in checks if c["code"] == "build"] == ["base"]


def test_reference_geometry_is_built_for_every_preset(
    tmp_path: Path, cad_available: None, monkeypatch: pytest.MonkeyPatch
) -> None:
    source = (
        _SHAPE
        + """
@dataclass
class BoxParams:
    width: float = param(10.0)

def create(p: BoxParams):
    p.is_built = True
    return Shape(p.width)

def reference(p: BoxParams):
    assert p.is_built, "not the params that the part was built from"
    if p.width == 30:
        raise KeyError("no room")
    return Shape(p.width * 2)
"""
    )
    presets = {"base": {"label": "S"}, "presets": {"wide": _preset(width=20.0), "huge": _preset(width=30.0)}}
    lib = tmp_path / "lib"
    model = _write_model(lib, "box", source, presets)

    checks = _checks(model)
    assert [c["message"] for c in checks if c["code"] == "preview"] == [
        "[base] preview 20.0 x 10.0 x 10.0 mm",
        "[wide] preview 40.0 x 10.0 x 10.0 mm",
    ]
    assert [(c["key"], "KeyError" in c["message"]) for c in checks if c["severity"] == "error"] == [("huge", True)]

    # A user's own preset fails nothing unless it is the one asked for.
    presets["presets"].pop("huge")
    (lib / "box" / "presets.json").write_text(json.dumps(presets), encoding="utf-8")
    config = tmp_path / "config.json"
    config.write_text(json.dumps({"libraries": [{"id": "lib", "path": str(lib)}]}), encoding="utf-8")
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(config))
    from slidercad_cli import presets as cli_presets

    user_file = cli_presets.user_file(tmp_path / "presets", "lib/box")
    user_file.parent.mkdir(parents=True)
    user_file.write_text(json.dumps({"presets": {"mine": _preset(width=30.0)}}), encoding="utf-8")
    code, report = check.run_check([model])
    mine = [c for c in report["files"][0]["checks"] if c["code"] == "preview-error"]
    assert (code, [(c["key"], c["severity"], c["scope"]) for c in mine]) == (0, [("mine", "warning", "user")])
    assert check.run_check([model], preset="mine")[0] == 1


def test_quiet_shows_only_what_needs_attention(
    tmp_path: Path, cad_available: None, capsys: pytest.CaptureFixture[str]
) -> None:
    lib = _library(tmp_path, {"wide": _preset(width=60.0)}).parents[1]

    assert cli_main(["check", str(lib), "--quiet"]) == 0
    lines = capsys.readouterr().out.splitlines()
    assert lines[0].endswith("peg/peg.py [model]")
    assert lines[1:] == [
        f"  warn  [wide] width = 60.0 is above its set max of 50.0 — {_EXCEEDED}",
        "",
        "PASS: 2/2 file(s) passed, 0 error(s), 1 warning(s)",
    ]
    assert cli_main(["check", str(lib), "-q", "--preset", "thin"]) == 1
    capsys.readouterr()
    assert cli_main(["check", str(lib / "specs"), "-q"]) == 0
    assert capsys.readouterr().out == "PASS: 1/1 file(s) passed, 0 error(s), 0 warning(s)\n"
