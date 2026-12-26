"""What a model prints goes to stderr, so it never gets into a command's own output."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from slidercad_cli.__main__ import main as cli_main

from .test_cli import _write_model


def test_printing_model_functions_leave_json_readable(
    tmp_path: Path, cad_warmup_done: None, capsys: pytest.CaptureFixture[str]
) -> None:
    model = _write_model(
        tmp_path,
        "box",
        "from dataclasses import dataclass\n"
        "from slidercad import param\n\n"
        "def limit(p):\n"
        "    print('working out the limit')\n"
        "    return 50\n\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    width: float = param(10.0, max=limit)\n\n"
        "def create_box(p: BoxParams):\n"
        "    return p\n",
    )

    for command in (["check", str(model), "--no-build"], ["show", str(model), "--preset", "base"]):
        assert cli_main([*command, "--json"]) == 0
        captured = capsys.readouterr()
        json.loads(captured.out)
        assert "working out the limit" in captured.err


@pytest.mark.cad
def test_a_printing_build_leaves_only_paths_and_json_on_stdout(
    tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    model = _write_model(
        tmp_path,
        "box",
        "from build123d import Box\n\n"
        "def create_box(width: float = 10.0):\n"
        "    print('building')\n"
        "    return Box(width, 10, 10)\n\n"
        "def export_filename(params):\n"
        "    print('naming')\n"
        "    return 'box'\n",
    )

    assert cli_main(["check", str(model), "--json"]) == 0
    captured = capsys.readouterr()
    assert json.loads(captured.out)["ok"]
    assert "building" in captured.err

    out = tmp_path / "out"
    assert cli_main(["export", str(model), "--out", str(out)]) == 0
    captured = capsys.readouterr()
    assert captured.out.splitlines() == [str(out.resolve() / "box.stl")]
    assert "building" in captured.err
