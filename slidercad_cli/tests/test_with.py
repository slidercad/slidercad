"""`--with PATH=VALUE` on `check` and `export`."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from slidercad_cli import check, workspace
from slidercad_cli.__main__ import main as cli_main

from .test_cli import _write_model

_BOX = (
    "from dataclasses import dataclass\n\nfrom slidercad import param\n\n"
    "@dataclass\n"
    "class BoxParams:\n"
    "    width: float = param(10.0, max=50.0)\n\n"
    "def create_box(p: BoxParams):\n"
    "    return p\n\n"
    "def export_filename(p: BoxParams):\n"
    "    return f'box_{p.width:.0f}'\n"
)
_PRESETS = {"base": {"label": "Small"}, "presets": {"wide": {"label": "Wide", "params": {"width": 40}}}}


@pytest.mark.parametrize(("preset", "label"), [(None, "[base with width=80]"), ("wide", "[wide with width=80]")])
def test_check_with_checks_only_those_values(
    tmp_path: Path, cad_warmup_done: None, preset: str | None, label: str
) -> None:
    model = _write_model(
        tmp_path, "box", _BOX.replace("return f'box_{p.width:.0f}'", "return f'Box {p.width}'"), _PRESETS
    )

    code, report = check.run_check([model], preset=preset, settings=["width=80"], no_build=True)

    assert code == 1
    failures = [c["message"] for c in report["files"][0]["checks"] if c["severity"] == "error"]
    assert len(failures) == 1
    assert failures[0].startswith(label) and "80.0" in failures[0]
    assert [c["path"] for c in report["files"][0]["checks"] if c["code"] == "past-limit"] == ["width"]


@pytest.mark.parametrize(
    ("arguments", "message"),
    [
        (["check", "box", "--with", "depth=1"], "--with depth: no such parameter"),
        (["export", "box", "--with", "width=wide"], "expected a number"),
        (["export", "box", "--with", "width=1", "--all-presets"], "--all-presets"),
        (["check", "box", "other", "--with", "width=1"], "exactly one model"),
    ],
)
def test_with_refuses_what_it_cannot_apply(
    tmp_path: Path,
    cad_warmup_done: None,
    monkeypatch: pytest.MonkeyPatch,
    capsys: pytest.CaptureFixture[str],
    arguments: list[str],
    message: str,
) -> None:
    _write_model(tmp_path, "box", _BOX, _PRESETS)
    _write_model(tmp_path, "other", _BOX.replace("Box", "Other").replace("create_box", "create_other"))
    monkeypatch.chdir(tmp_path)

    assert cli_main(arguments) == 2
    assert message in capsys.readouterr().err


def test_a_users_changes_stay_out_of_check_with(tmp_path: Path, cad_warmup_done: None) -> None:
    lib = tmp_path / "lib"
    _write_model(lib, "box", _BOX, _PRESETS)
    config = tmp_path / "config.json"
    config.write_text(json.dumps({"libraries": [{"id": "lib", "path": str(lib)}]}), encoding="utf-8")
    state, _ = workspace.build_workspace([], config_path=config)
    user_file = workspace.user_presets_file(state, state.models["lib/box"])
    assert user_file is not None
    user_file.parent.mkdir(parents=True)
    user_file.write_text(json.dumps({"base": {"params": {"width": "broken"}}}), encoding="utf-8")

    code, report = check.run_check([lib / "box"], settings=["width=20"], no_build=True, strict=True, config_path=config)

    assert code == 0, report
    assert not [c for c in report["files"][0]["checks"] if c.get("scope") == "user"]


@pytest.mark.cad
def test_export_with_a_changed_value(tmp_path: Path) -> None:
    model = _write_model(
        tmp_path,
        "box",
        _BOX.replace("@dataclass\nclass", "from build123d import Box\n\n@dataclass\nclass").replace(
            "    return p\n", "    return Box(p.width, 1, 1)\n"
        ),
    )

    assert cli_main(["export", str(model), "--with", "width=25", "--out", str(tmp_path / "out")]) == 0
    assert (tmp_path / "out" / "box_25.stl").is_file()

    # A model that does not name its files by its values keeps its usual export.
    model.write_text(model.read_text(encoding="utf-8").replace("def export_filename", "def _unused"), encoding="utf-8")
    assert cli_main(["export", str(model), "--with", "width=25", "--out", str(tmp_path / "out")]) == 0
    assert (tmp_path / "out" / "box_width_25.stl").is_file()
