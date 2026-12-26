"""`check`, `export` and `preview` take a model's ID, as `list` prints it, or its path."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from slidercad_cli import check, workspace
from slidercad_cli.__main__ import main as cli_main

from .test_cli import _write_model

_BOX = (
    "from dataclasses import dataclass\n\n"
    "@dataclass\n"
    "class BoxParams:\n"
    "    width: float = 10.0\n\n"
    "def create_box(p: BoxParams):\n"
    "    return p\n"
)


@pytest.fixture
def library(tmp_path: Path) -> Path:
    lib = tmp_path / "lib"
    _write_model(lib, "box", _BOX)
    (lib / "helpers").mkdir()
    (lib / "helpers" / "sizes.py").write_text("WIDTH = 10\n", encoding="utf-8")
    (lib / "library.json").write_text('{"id": "lib"}', encoding="utf-8")
    return lib


def test_check_takes_ids_and_a_path_that_exists_wins(
    library: Path, cad_warmup_done: None, monkeypatch: pytest.MonkeyPatch
) -> None:
    def checked(*targets: str) -> list[str]:
        _, report = check.run_check(targets, extra_libraries=[library], no_build=True)
        return [item["file"] for item in report["files"]]

    monkeypatch.chdir(library.parent)
    assert checked("lib/box", "lib/helpers/sizes") == ["lib/box/box.py", "lib/helpers/sizes.py"]

    # `lib/box` reads as an ID, but from here it is also a folder, holding another model.
    _write_model(
        library.parent / "elsewhere" / "lib" / "box", "other", _BOX.replace("Box", "Other").replace("box", "other")
    )
    monkeypatch.chdir(library.parent / "elsewhere")
    assert checked("lib/box") == ["lib/box/other/other.py"]


@pytest.mark.parametrize("command", [["check"], ["export"], ["preview"]])
def test_a_target_that_is_neither_is_one_clear_error(
    library: Path, command: list[str], capsys: pytest.CaptureFixture[str]
) -> None:
    if command == ["preview"]:
        pytest.importorskip("numpy")
    assert cli_main([*command, "lib/nothing", "--library", str(library)]) == 2
    err = capsys.readouterr().err
    assert "lib/nothing" in err and "slidercad-cli list" in err


def test_a_models_folder_stands_for_the_model(library: Path) -> None:
    state, [target] = workspace.build_workspace([library / "box"], [library])
    meta, _ = workspace.resolve_single_model(state, target)
    assert meta["id"] == "lib/box"

    state, [target] = workspace.build_workspace([library], [library])
    with pytest.raises(workspace.SetupError, match="folder"):
        workspace.resolve_single_model(state, target)


@pytest.mark.cad
def test_check_and_export_a_model_by_id(library: Path, tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    (library / "box" / "box.py").write_text(
        "from build123d import Box\n\ndef create_box(width: float = 10.0):\n    return Box(width, 10, 10)\n",
        encoding="utf-8",
    )
    assert cli_main(["check", "lib/box", "--library", str(library), "--json"]) == 0
    assert json.loads(capsys.readouterr().out)["files"][0]["id"] == "lib/box"
    out = tmp_path / "out"
    assert cli_main(["export", "lib/box", "--library", str(library), "--out", str(out)]) == 0
    assert (out / "box.stl").is_file()
