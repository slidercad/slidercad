"""Helpers, the files folders hold besides models, and what deleting one item takes with it."""

from __future__ import annotations

import os
from pathlib import Path

import pytest
from test_file_refactor import MODEL, worker, write

from slidercad_worker import errors
from slidercad_worker.state import WorkerState


def payload(state: WorkerState) -> dict:
    return state.models_payload(state.discover_models)


def test_helpers_are_listed_apart_from_models(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    write(
        root,
        {
            "bin.py": MODEL,
            "wide_tools/maths.py": '"""Sums.\n\nMore."""\nX = 1\n',
            "wide_tools/threads/threads.py": '__role__ = "helper"\nimport build123d\n',
            "alone.py": "X = 1\n",
            "test_alone.py": "import pytest\n",
            "test_rig.py": "X = 1\n",
            "_private.py": "",
            "setup.py": "",
            "tests/util.py": "",
            "broken.py": "def (\n",
        },
    )
    answer = payload(worker(root))
    assert sorted(m["id"] for m in answer["models"]) == ["lib/bin", "lib/broken"]
    assert [h["id"] for h in answer["helpers"]] == [
        "lib/alone",
        "lib/test_rig",
        "lib/wide_tools/maths",
        "lib/wide_tools/threads",
    ]
    assert answer["helpers"][2] == {
        "id": "lib/wide_tools/maths",
        "local_id": "wide_tools/maths",
        "library_id": "lib",
        "library_name": "Lib",
        "folders": ["wide_tools"],
        "folder_labels": ["Wide Tools"],
        "name": "Maths",
        "path": str(root / "wide_tools/maths.py"),
        "rel_path": "wide_tools/maths.py",
        "description": "Sums.",
        "dir": str(root / "wide_tools"),
    }


def test_a_helper_that_changes_is_read_again(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    write(root, {"maths.py": '"""One."""\n'})
    state = worker(root)
    write(root, {"maths.py": '"""Another."""\n'})
    assert payload(state)["helpers"][0]["description"] == "Another."
    write(root, {"maths.py": f"{MODEL}\n"})
    assert payload(state)["helpers"] == []


def test_other_files_are_counted_in_the_folder_the_explorer_shows(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    write(
        root,
        {
            # Nothing here counts: the library's own files, and generated or hidden ones.
            **dict.fromkeys(("library.json", "README.md", "AGENTS.md", "LICENSE", "pyproject.toml", "ruff.toml"), ""),
            **dict.fromkeys((".gitignore", "Thumbs.db", "__pycache__/a.pyc", "exports/a.stl", "build/x"), ""),
            "notes.txt": "",
            "assets/logo.svg": "",
            "grid/bin.py": MODEL,
            "grid/bin.presets.json": "{}",
            "grid/maths.py": "X = 1\n",
            "grid/__init__.py": "",
            "grid/README.md": "",
            "grid/assets/diagram.png": "",
            "grid/assets/deep/other.png": "",
            # A model's own folder is its row, not its parent's files.
            "grid/lid/lid.py": MODEL,
            "grid/lid/presets.json": "{}",
            "grid/lid/README.md": "",
            "grid/lid/images/lid.png": "",
            # Nor when something else shows that folder.
            "grid/lid/spare/hinge.py": MODEL,
            "grid/lid/spare/hinge.step": "",
            "clean/peg.py": MODEL,
            "media/only.png": "",
        },
    )
    (root / "empty").mkdir()
    answer = payload(worker(root))
    assert answer["folder_other_files"] == [
        {"library_id": "lib", "path": "", "count": 3},
        {"library_id": "lib", "path": "grid", "count": 3},
        {"library_id": "lib", "path": "grid/lid", "count": 2},
        {"library_id": "lib", "path": "grid/lid/spare", "count": 1},
    ]
    assert [folder["path"] for folder in answer["empty_folders"]] == ["empty"]


def test_a_link_counts_as_a_file(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    write(root, {"a.py": MODEL})
    (tmp_path / "outside").mkdir()
    write(tmp_path / "outside", {"many.txt": "", "files.txt": ""})
    try:
        os.symlink(tmp_path / "outside", root / "linked", target_is_directory=True)
    except OSError:
        pytest.skip("symlinks unsupported here")
    assert payload(worker(root))["folder_other_files"] == [{"library_id": "lib", "path": "", "count": 1}]


def test_no_libraries_means_empty_lists() -> None:
    answer = payload(WorkerState())
    assert answer["models"] == answer["helpers"] == answer["folder_other_files"] == []


@pytest.fixture
def shelf(tmp_path: Path) -> Path:
    root = tmp_path / "lib"
    write(
        root,
        {
            "shelf/bin/bin.py": MODEL,
            "shelf/bin/__init__.py": "from .bin import create\n",
            "shelf/bin/presets.json": "{}",
            "shelf/bin/.git/HEAD": "ref",
            "shelf/bin/__pycache__/bin.pyc": "",
            "shelf/peg.py": MODEL,
            "shelf/peg.presets.json": "{}",
            "maths.py": "X = 1\n",
            "user.py": "from shelf.bin import create\nfrom shelf import peg\nimport maths\n",
        },
    )
    return root


def test_deleting_a_model_in_its_own_folder_takes_the_folder(shelf: Path) -> None:
    described = worker(shelf).describe_item_delete("lib", "model", "lib/shelf/bin")
    assert described["is_folder"] is True and described["repository"] is True
    assert (described["name"], described["path"]) == ("Bin", "shelf/bin")
    assert described["files"] == ["shelf/bin/__init__.py", "shelf/bin/bin.py", "shelf/bin/presets.json"]
    assert described["file_count"] == 3
    assert [ref["path"] for ref in described["imported_by"]] == ["user.py"]
    assert described["imports_checked"] is True
    assert described["trash_paths"] == [str(shelf / "shelf/bin")]


def test_deleting_a_model_beside_others_takes_its_files(shelf: Path) -> None:
    state = worker(shelf)
    described = state.describe_item_delete("lib", "model", "lib/shelf/peg")
    assert described["is_folder"] is False and described["repository"] is False
    assert described["files"] == ["shelf/peg.presets.json", "shelf/peg.py"]
    assert described["trash_paths"] == [str(shelf / "shelf/peg.py"), str(shelf / "shelf/peg.presets.json")]
    assert [ref["path"] for ref in described["imported_by"]] == ["user.py"]

    # Another model in its folder makes a folder shared.
    write(shelf, {"shelf/bin/lid.py": MODEL})
    described = state.describe_item_delete("lib", "model", "lib/shelf/bin")
    assert described["files"] == ["shelf/bin/bin.py", "shelf/bin/presets.json"]
    assert {ref["path"] for ref in described["imported_by"]} == {"shelf/bin/__init__.py"}


def test_deleting_a_helper(shelf: Path) -> None:
    state = worker(shelf)
    described = state.describe_item_delete("lib", "helper", "maths.py")
    assert (described["kind"], described["name"], described["files"]) == ("helper", "Maths", ["maths.py"])
    assert [ref["path"] for ref in described["imported_by"]] == ["user.py"]
    for library, kind, target in (
        ("lib", "helper", "shelf/peg.py"),
        ("lib", "model", "lib/nope"),
        ("nope", "model", "lib/shelf/peg"),
        ("lib", "folder", "shelf"),
    ):
        with pytest.raises(errors.HttpError):
            state.describe_item_delete(library, kind, target)


def test_the_fingerprint_follows_the_files(shelf: Path) -> None:
    state = worker(shelf)

    def current(target: str) -> str:
        return state.describe_item_delete("lib", "model", target)["fingerprint"]

    own, loose = current("lib/shelf/bin"), current("lib/shelf/peg")
    write(shelf, {"shelf/bin/__pycache__/more.pyc": ""})
    assert (current("lib/shelf/bin"), current("lib/shelf/peg")) == (own, loose)
    write(shelf, {"shelf/bin/notes.txt": "", "shelf/peg.presets.json": "{} "})
    assert current("lib/shelf/bin") != own and current("lib/shelf/peg") != loose
