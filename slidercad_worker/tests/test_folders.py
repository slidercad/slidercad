"""Which folders are empty, what a folder holds, and what imports from it."""

from __future__ import annotations

import json
import os
from pathlib import Path

import pytest
from conftest import http_request, running_worker_server

from slidercad_worker import errors, folders
from slidercad_worker.state import WorkerState

MODEL = "def create_{stem}(): return None\n"


def write(path: Path, text: str = "") -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")
    return path


def model(root: Path, rel: str) -> Path:
    return write(root / rel, MODEL.format(stem=Path(rel).stem))


def worker(**libraries: Path) -> WorkerState:
    return WorkerState([{"id": key, "name": key.title(), "path": str(path)} for key, path in libraries.items()])


def symlink(target: Path, link: Path) -> None:
    try:
        os.symlink(target, link, target_is_directory=target.is_dir())
    except OSError:
        pytest.skip("symlinks unsupported here")


def test_empty_folders_hold_only_generated_leftovers(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    for folder in ("new", "parts/clips", "cached", "tools/exports", "finder", "assets/fresh"):
        (root / folder).mkdir(parents=True)
    write(root / "cached/__pycache__/old.cpython-314.pyc")
    write(root / "cached/.mypy_cache/3.14/cache.json")
    write(root / "finder/.DS_Store")
    write(root / "finder/Thumbs.db")
    write(root / "finder/Desktop.ini")
    # Everything below keeps its folder from being empty, or is never listed.
    write(root / "assets/logo.svg")
    write(root / "hidden/.keep")
    write(root / "notes/__pycache__/notes.txt")
    model(root, "bin/bin.py")
    for folder in (".git/refs", ".venv", "exports", "tests", "build", "node_modules", "holds_venv/.venv"):
        (root / folder).mkdir(parents=True)

    assert sorted(folders.empty_folders(root)) == [
        "assets/fresh",
        "cached",
        "finder",
        "new",
        "parts",
        "parts/clips",
        "tools",
        "tools/exports",
    ]


def test_empty_folders_do_not_follow_links(tmp_path: Path) -> None:
    root, outside = tmp_path / "lib", tmp_path / "outside"
    (outside / "inner").mkdir(parents=True)
    (root / "holder").mkdir(parents=True)
    symlink(outside, root / "holder/link")
    symlink(outside, root / "linked")

    assert folders.empty_folders(root) == []


def test_models_payload_lists_empty_folders_with_labels(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    (root / "spare_parts").mkdir(parents=True)

    with running_worker_server(libraries=[{"id": "lib", "name": "Lib", "path": str(root)}], auth_token="t") as server:
        _state, token, port = server
        status, _, raw = http_request(port, "GET", "/models", headers={"Authorization": f"Bearer {token}"})

    payload = json.loads(raw)
    assert status == 200
    assert payload["models"] == []
    assert payload["empty_folders"] == [{"library_id": "lib", "path": "spare_parts", "labels": ["Spare Parts"]}]


def test_describe_empty_folder_lists_what_to_remove_in_order(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    write(root / "old/sub/__pycache__/x.pyc")
    write(root / "old/.DS_Store")

    described = worker(lib=root).describe_folder("lib", "old")

    assert described["empty"] is True
    assert described["models"] == []
    assert described["other_files"] == {"count": 0, "names": []}
    assert described["leftovers"] == [".DS_Store", "sub/__pycache__/x.pyc", "sub/__pycache__", "sub"]


def test_describe_counts_models_other_files_and_a_repository(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    model(root, "shelf/bin/bin.py")
    model(root, "shelf/loose.py")
    write(root / "shelf/bin/presets.json", "{}")
    write(root / "shelf/.git/HEAD", "ref")
    write(root / "shelf/.hidden")
    write(root / "shelf/__pycache__/x.pyc")
    for number in range(10):
        write(root / f"shelf/assets/{number}.png")

    described = worker(lib=root).describe_folder("lib", "shelf")

    assert described["empty"] is False
    assert described["leftovers"] == []
    assert sorted(m["id"] for m in described["models"]) == ["lib/shelf/bin", "lib/shelf/loose"]
    assert described["other_files"]["count"] == 12
    assert described["other_files"]["names"][:2] == [".hidden", "assets/0.png"]
    assert len(described["other_files"]["names"]) == 8
    assert described["repository"] is True


def test_describe_counts_a_link_without_following_it(tmp_path: Path) -> None:
    root, outside = tmp_path / "lib", tmp_path / "outside"
    write(outside / "keep.txt")
    (root / "folder").mkdir(parents=True)
    symlink(outside, root / "folder/link")

    described = worker(lib=root).describe_folder("lib", "folder")

    assert described["empty"] is False
    assert described["other_files"] == {"count": 1, "names": ["link"]}


def test_fingerprint_changes_with_the_contents_but_not_with_bytecode(tmp_path: Path) -> None:
    root = tmp_path / "lib"
    kept = write(root / "folder/notes.txt", "one")
    state = worker(lib=root)

    def current() -> str:
        return state.describe_folder("lib", "folder", imports=False)["fingerprint"]

    first = current()
    write(root / "folder/__pycache__/x.pyc")
    assert current() == first
    kept.write_text("three", encoding="utf-8")
    edited = current()
    assert edited != first
    (root / "folder/added").mkdir()
    assert current() != edited


@pytest.mark.parametrize("path", ["", ".", "..", "../lib2", "folder/../..", "/etc"])
def test_describe_refuses_paths_outside_the_library(tmp_path: Path, path: str) -> None:
    root = tmp_path / "lib"
    (root / "folder").mkdir(parents=True)

    with pytest.raises(errors.HttpError):
        worker(lib=root).describe_folder("lib", path)


def test_imported_by_finds_plain_relative_and_namespaced_imports(tmp_path: Path) -> None:
    mine, shop = tmp_path / "mine", tmp_path / "shop"
    write(mine / "library.json", json.dumps({"id": "mine_lib"}))
    write(mine / "parts/clips/clip.py", "from . import profile\n")
    write(mine / "parts/clips/profile.py")
    write(mine / "parts/other.py")
    write(mine / "plain.py", "from parts.clips.clip import Clip\n")
    write(mine / "submodule.py", "def build():\n    from parts import clips\n")
    write(mine / "dotted.py", "import parts.clips.profile\n")
    write(mine / "parts/relative.py", "from .clips import clip\n")
    write(mine / "parts/parent.py", "from parts import other\n")
    write(shop / "namespaced.py", "from mine_lib.parts.clips import clip\n")
    # Its own `parts` wins over any namespace, and is not the folder asked about.
    write(shop / "parts/clips/clip.py")
    write(shop / "own.py", "from parts.clips import clip\n")

    described = worker(mine=mine, shop=shop).describe_folder("mine", "parts/clips")

    assert described["imports_checked"] is True
    assert sorted((ref["library_id"], ref["path"]) for ref in described["imported_by"]) == [
        ("mine", "dotted.py"),
        ("mine", "parts/relative.py"),
        ("mine", "plain.py"),
        ("mine", "submodule.py"),
        ("shop", "namespaced.py"),
    ]


def test_imported_by_follows_a_required_alias(tmp_path: Path) -> None:
    mine, shop = tmp_path / "mine", tmp_path / "shop"
    write(mine / "library.json", json.dumps({"id": "mine_lib"}))
    write(mine / "clips/clip.py")
    write(shop / "library.json", json.dumps({"requires": [{"id": "mine_lib", "as": "base"}]}))
    write(shop / "model.py", "import base.clips.clip\n")

    described = worker(mine=mine, shop=shop).describe_folder("mine", "clips")

    assert [ref["path"] for ref in described["imported_by"]] == ["model.py"]


@pytest.mark.parametrize("broken", ["syntax", "missing"])
def test_imports_that_cannot_be_checked_are_reported(tmp_path: Path, broken: str) -> None:
    root = tmp_path / "lib"
    write(root / "clips/note.txt")
    write(root / "user.py", "import clips\n")
    libraries = {"lib": root}
    if broken == "syntax":
        write(root / "half_typed.py", "def (:\n")
    else:
        libraries["gone"] = tmp_path / "gone"

    described = worker(**libraries).describe_folder("lib", "clips")

    assert described["imports_checked"] is False
    assert [ref["path"] for ref in described["imported_by"]] == ["user.py"]


def test_a_failed_import_scan_is_not_no_imports(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    root = tmp_path / "lib"
    write(root / "clips/note.txt")

    def fail(*_args: object) -> None:
        raise RuntimeError("scan failed")

    monkeypatch.setattr("slidercad_worker.folder_imports.importers", fail)

    described = worker(lib=root).describe_folder("lib", "clips")

    assert described["imports_checked"] is False
