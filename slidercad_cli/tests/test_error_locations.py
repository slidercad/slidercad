"""Where `check`, `export` and `preview` say a model's code failed."""

from __future__ import annotations

import json
from pathlib import Path

import pytest

from slidercad_cli import check
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker import errors as worker_errors

from .test_cli import _write_model

_BOX = (
    "from dataclasses import dataclass\n"
    "from helpers.boom import boom\n\n"
    "@dataclass\n"
    "class BoxParams:\n"
    "    width: float = 10.0\n\n"
    "boom(\n"
    "    3,\n"
    ")\n\n"
    "def create_box(p: BoxParams):\n"
    "    return p\n"
)


def _failing_library(tmp_path: Path, helper: str) -> Path:
    lib = tmp_path / "lib"
    (lib / "helpers").mkdir(parents=True)
    (lib / "library.json").write_text('{"id": "lib"}', encoding="utf-8")
    (lib / "helpers" / "boom.py").write_text(helper, encoding="utf-8")
    _write_model(lib, "box", _BOX)
    return lib


def test_an_error_names_the_library_files_and_lines_it_came_through(
    tmp_path: Path, cad_warmup_done: None, capsys: pytest.CaptureFixture[str]
) -> None:
    lib = _failing_library(tmp_path, "def boom(n):\n    raise KeyError(n)\n")

    assert cli_main(["check", str(lib / "box"), "--no-build", "--json"]) == 1
    [item] = json.loads(capsys.readouterr().out)["files"][0]["checks"]
    assert item["message"] == "KeyError: 3"
    assert [(Path(f["file"]).name, f["line"], f["function"]) for f in item["trace"]] == [
        ("boom.py", 2, "boom"),
        ("box.py", 8, "<module>"),
    ]
    assert item["details"][0].endswith("helpers/boom.py:2 in boom: raise KeyError(n)")
    assert item["details"][1].startswith("from ")

    assert cli_main(["export", str(lib / "box" / "box.py"), "--out", str(tmp_path / "out")]) == 1
    err = capsys.readouterr().err
    assert "error: KeyError: 3" in err
    assert "boom.py:2 in boom: raise KeyError(n)" in err


@pytest.mark.parametrize(
    ("helper", "where"),
    [
        ("import not_a_module_anywhere\n", "boom.py:1"),  # reworded on the way out
        ("def boom(n):\n    return (\n", "boom.py:2"),  # no frame of its own
        ("def boom(n):\n    boom(n)\n", "boom.py:2"),  # a long chain of one line
    ],
)
def test_an_error_is_placed_however_it_was_raised(
    tmp_path: Path, cad_warmup_done: None, helper: str, where: str
) -> None:
    lib = _failing_library(tmp_path, helper)

    _, report = check.run_check([lib / "box"], no_build=True)
    [item] = report["files"][0]["checks"]
    assert where in item["details"][0]
    assert len(item["trace"]) <= 3


def test_frames_outside_the_libraries_are_left_out(tmp_path: Path) -> None:
    try:
        json.loads("{")
    except ValueError as exc:
        assert worker_errors.library_frames(exc, [tmp_path]) == []


def test_presets_that_fail_alike_are_one_line_of_text() -> None:
    def failed(key: str, message: str) -> dict[str, object]:
        return {"code": "build-error", "severity": "error", "key": key, "message": f"[{key}] {message}"}

    checks = [failed("base", "boom"), failed("a", "other"), failed("b", "boom")]
    report = {
        "ok": False,
        "files": [{"file": "box.py", "checks": checks}],
        "summary": {"files": 1, "passed": 0, "failed": 1, "warnings": 0, "errors": 3},
    }
    text = check.format_human_report(report)
    assert "[base, b] boom" in text
    assert text.count("boom") == 1
    assert "[a] other" in text
