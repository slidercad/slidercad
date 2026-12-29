"""Renaming and moving models, helpers and folders, with every import of them (no build123d needed)."""

from __future__ import annotations

import json
import os
from collections.abc import Mapping
from pathlib import Path
from typing import Any

import pytest

from conftest import http_request, running_worker_server
from slidercad_worker import errors, file_refactor, source_edit
from slidercad_worker.file_refactor import Request
from slidercad_worker.state import WorkerState

MODEL = "def create(): return None\n"
CLIP = f"class ClipParams: ...\n{MODEL}"


def write(root: Path, files: Mapping[str, str]) -> None:
    for rel, text in files.items():
        path = root / rel
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(text.encode("utf-8"))


def snapshot(*roots: Path) -> dict[str, bytes]:
    return {
        str(path.relative_to(root.parent)): path.read_bytes()
        for root in roots
        for path in sorted(root.rglob("*"))
        if path.is_file() and "__pycache__" not in path.parts
    }


def worker(*libraries: Path, read_only: tuple[str, ...] = ()) -> WorkerState:
    return WorkerState(
        [
            {"id": root.name, "name": root.name.title(), "path": str(root), "read_only": root.name in read_only}
            for root in libraries
        ]
    )


def do(state: WorkerState, kind: str, target: str, **change: Any) -> dict[str, Any]:
    """Preview a change and apply it. Returns the preview."""
    request = Request(kind, change.pop("library", "lib"), target, **change)
    preview = state.preview_refactor(request)
    assert preview["can_apply"], preview["unrewritable"]
    result = state.apply_refactor(request, preview["fingerprint"])
    assert result["ok"] and result["moved_models"] == preview["moved_models"]
    for moved in result["moved_models"]:
        assert moved["new_id"] in state.models
    return preview


def refused(state: WorkerState, kind: str, target: str, **change: Any) -> errors.HttpError:
    with pytest.raises(errors.HttpError) as caught:
        state.preview_refactor(Request(kind, change.pop("library", "lib"), target, **change))
    return caught.value


@pytest.fixture
def lib(tmp_path: Path) -> Path:
    """A library with a component in its own folder, one that shares a folder, and a helper."""
    root = tmp_path / "lib"
    write(
        root,
        {
            "parts/clip/clip.py": CLIP,
            "parts/clip/__init__.py": "from .clip import ClipParams, create\n",
            "parts/clip/presets.json": "{}",
            "parts/clip/README.md": "# Clip\n",
            "parts/clip/images/clip.png": "png",
            "parts/peg.py": MODEL,
            "parts/peg.presets.json": "{}",
            "gadgets/maths.py": "def half(x): return x / 2\n",
        },
    )
    return root


# --- Models ---


def test_display_name_alone_moves_nothing(lib: Path) -> None:
    write(lib, {"user.py": "from parts.clip import create\n"})
    preview = do(worker(lib), "model", "lib/parts/clip", name="Cable Clip")

    assert preview["changed"] and preview["rewrites"] == [] and preview["companion_files"] == []
    assert preview["source_path"] == preview["target_path"] == "parts/clip"
    assert preview["moved_models"] == [{"old_id": "lib/parts/clip", "new_id": "lib/parts/clip", "name": "Cable Clip"}]
    assert 'MODEL_NAME: str = "Cable Clip"' in (lib / "parts/clip/clip.py").read_text()


def test_renaming_a_model_takes_its_folder_and_rewrites_every_import(lib: Path) -> None:
    write(
        lib,
        {
            "a.py": "from parts.clip import ClipParams, create as create_clip\n",
            "b.py": "from parts.clip.clip import ClipParams  # the class\r\n",
            "c.py": "from parts import clip\nclip.create()\n",
            "tests/test_clip.py": "from parts.clip import create\n",
            "unrelated.py": "from gadgets import maths\n",
        },
    )
    unrelated = (lib / "unrelated.py").read_bytes()
    preview = do(worker(lib), "model", "lib/parts/clip", new_name="hook", name="Big Hook")

    assert not (lib / "parts/clip").exists()
    assert (lib / "parts/hook/images/clip.png").is_file()
    assert (lib / "parts/hook/__init__.py").read_text() == "from .hook import ClipParams, create\n"
    assert 'MODEL_NAME: str = "Big Hook"' in (lib / "parts/hook/hook.py").read_text()
    assert (lib / "a.py").read_text() == "from parts.hook import ClipParams, create as create_clip\n"
    assert (lib / "b.py").read_bytes() == b"from parts.hook.hook import ClipParams  # the class\r\n"
    assert (lib / "c.py").read_text() == "from parts import hook as clip\nclip.create()\n"
    assert (lib / "tests/test_clip.py").read_text() == "from parts.hook import create\n"
    assert (lib / "unrelated.py").read_bytes() == unrelated

    assert preview["companion_files"] == ["README.md", "__init__.py", "images/clip.png", "presets.json"]
    assert (preview["source_path"], preview["target_path"]) == ("parts/clip", "parts/hook")
    [change] = [r["changes"] for r in preview["rewrites"] if r["path"] == "c.py"]
    assert change == [{"line": 1, "old_text": "from parts import clip", "new_text": "from parts import hook as clip"}]


def test_a_model_is_called_after_its_new_file_unless_it_has_a_name(lib: Path) -> None:
    write(lib, {"named.py": f'MODEL_NAME = "Mine"\n{MODEL}'})
    state = worker(lib)
    assert do(state, "model", "lib/parts/peg", new_name="big_pin")["moved_models"][0]["name"] == "Big Pin"
    assert do(state, "model", "lib/named", new_name="other")["moved_models"][0]["name"] == "Mine"


def test_a_model_that_shares_its_folder_moves_alone_with_its_presets(lib: Path) -> None:
    write(lib, {"parts/clip/spring.py": MODEL, "user.py": "import parts.clip.clip as c\nimport parts.peg\n"})
    state = worker(lib)
    preview = do(state, "model", "lib/parts/clip", target_folder="gadgets")
    assert preview["companion_files"] == ["presets.json"]
    assert (lib / "gadgets/clip.py").is_file() and (lib / "gadgets/clip.presets.json").is_file()
    assert (lib / "parts/clip/spring.py").is_file() and (lib / "parts/clip/README.md").is_file()
    assert (lib / "user.py").read_text() == "import gadgets.clip as c\nimport parts.peg\n"
    # The package still offers what it did.
    assert (lib / "parts/clip/__init__.py").read_text() == "from gadgets.clip import ClipParams, create\n"

    do(state, "model", "lib/parts/peg", new_name="pin")
    assert (lib / "parts/pin.presets.json").is_file() and not (lib / "parts/peg.presets.json").exists()


def test_moving_a_model_to_the_root_and_back(lib: Path) -> None:
    before = snapshot(lib)
    write(lib, {"user.py": "from parts import clip, peg\n"})
    state = worker(lib)
    do(state, "model", "lib/parts/clip", target_folder="")
    assert (lib / "user.py").read_text() == "import clip\nfrom parts import peg\n"
    assert (lib / "clip/clip.py").is_file()

    (lib / "user.py").unlink()
    do(state, "model", "lib/clip", target_folder="parts")
    assert snapshot(lib) == before


def test_moved_models_still_load(lib: Path, cad_warmup_done: None) -> None:
    write(
        lib,
        {
            "box/box.py": (
                "import parts.clip\nfrom parts import peg\nfrom gadgets.maths import half\n"
                f"SIZE = half(4), parts.clip.create(), peg.create()\n{MODEL}"
            )
        },
    )
    state = worker(lib)
    state.load_model_module("lib/box")
    do(state, "folder", "parts", new_name="pieces")
    do(state, "helper", "gadgets/maths.py", new_name="numbers2", target_folder="pieces")
    do(state, "model", "lib/pieces/clip", new_name="hook")
    do(state, "model", "lib/box", target_folder="gadgets")
    _, module = state.load_model_module("lib/gadgets/box")
    assert module.SIZE == (2.0, None, None)


# --- Helpers and folders ---


def test_helper_rename_and_move(lib: Path) -> None:
    write(lib, {"user.py": "from gadgets.maths import half\n", "parts/other.py": "from gadgets import maths\n"})
    state = worker(lib)
    preview = do(state, "helper", "gadgets/maths.py", new_name="sums", target_folder="parts")
    assert preview["moved_models"] == [] and preview["target_path"] == "parts/sums.py"
    assert (lib / "parts/sums.py").is_file()
    assert (lib / "user.py").read_text() == "from parts.sums import half\n"
    assert (lib / "parts/other.py").read_text() == "from parts import sums as maths\n"
    assert refused(state, "helper", "parts/sums.py", name="Sums").status == 400
    assert refused(state, "helper", "gadgets/maths.py", new_name="x").status == 404


def test_folder_rename_and_move_keep_a_subtree_working(lib: Path) -> None:
    write(
        lib,
        {
            "parts/deep/gear.py": f"from ..clip import create as c\nfrom . import teeth\n{MODEL}",
            "parts/deep/teeth.py": "import parts.peg\nN = parts.peg.create()\n",
            "parts/near.py": "from .deep.teeth import N\nfrom .deep import teeth, gear\n",
            "shelf/.keep": "",
        },
    )
    state = worker(lib)
    preview = do(state, "folder", "parts/deep", new_name="inner", target_folder="shelf")
    assert [m["new_id"] for m in preview["moved_models"]] == ["lib/shelf/inner/gear"]
    # What moved together keeps its relative import; what it left behind does not.
    assert (lib / "shelf/inner/gear.py").read_text().startswith("from parts.clip import create as c\nfrom . import t")
    assert (lib / "shelf/inner/teeth.py").read_text() == "import parts.peg\nN = parts.peg.create()\n"
    assert (
        lib / "parts/near.py"
    ).read_text() == "from shelf.inner.teeth import N\nfrom shelf.inner import teeth, gear\n"

    preview = do(state, "folder", "parts", new_name="pieces")
    assert {m["new_id"] for m in preview["moved_models"]} == {"lib/pieces/clip", "lib/pieces/peg"}
    assert (lib / "shelf/inner/teeth.py").read_text() == "import pieces.peg\nN = pieces.peg.create()\n"


def test_relative_imports_follow_a_change_of_depth(lib: Path) -> None:
    write(lib, {"parts/a/x.py": "from ..peg import create\nfrom .. import peg\n", "parts/b/c/.keep": ""})
    do(worker(lib), "helper", "parts/a/x.py", target_folder="parts/b/c")
    assert (lib / "parts/b/c/x.py").read_text() == "from ...peg import create\nfrom ... import peg\n"


def test_renaming_a_folder_keeps_presets_with_a_model_of_the_same_name(lib: Path) -> None:
    write(lib, {"parts/clip/spring.py": MODEL, "parts/clip/spring.presets.json": "[]"})
    state = worker(lib)
    do(state, "folder", "parts/clip", new_name="spring")
    assert (lib / "parts/spring/clip.presets.json").read_text() == "{}"
    assert (lib / "parts/spring/presets.json").read_text() == "[]"


# --- Import forms ---


@pytest.mark.parametrize(
    ("before", "after"),
    [
        ("from parts.peg import create\n", "from gadgets.pin import create\n"),
        ("from parts import peg\n", "from gadgets import pin as peg\n"),
        ("from parts import peg as p\n", "from gadgets import pin as p\n"),
        ("from parts import peg as pin\n", "from gadgets import pin\n"),
        ("from parts import peg, clip\n", "from gadgets import pin as peg\nfrom parts import clip\n"),
        (
            "def f():\n    from parts import clip, peg\n",
            "def f():\n    from parts import clip\n    from gadgets import pin as peg\n",
        ),
        ("from parts import (\n    peg,  # it\n)\n", "from gadgets import (\n    pin as peg,  # it\n)\n"),
        ("import parts.peg\nx = parts.peg.create()\n", "import gadgets.pin\nx = gadgets.pin.create()\n"),
        ("import parts.peg as p, json\n", "import gadgets.pin as p, json\n"),
        (
            "import parts.peg\nimport parts.clip\nx = parts.peg.y, parts.clip.y\n",
            "import gadgets.pin\nimport parts.clip\nx = gadgets.pin.y, parts.clip.y\n",
        ),
        ("from parts.peg import *\n", "from gadgets.pin import *\n"),
        # None of these is the module.
        ("import peg\nfrom other.parts import peg\n", "import peg\nfrom other.parts import peg\n"),
        ("'from parts import peg'  # parts.peg\n", "'from parts import peg'  # parts.peg\n"),
    ],
)
def test_import_forms(lib: Path, before: str, after: str) -> None:
    write(lib, {"user.py": before})
    do(worker(lib), "model", "lib/parts/peg", new_name="pin", target_folder="gadgets")
    assert (lib / "user.py").read_text() == after


def test_a_top_level_module_keeps_the_name_it_was_bound_to(lib: Path) -> None:
    write(lib, {"sums.py": "N = 1\n", "user.py": "import sums\nx = sums.N\n"})
    do(worker(lib), "helper", "sums.py", target_folder="gadgets")
    assert (lib / "user.py").read_text() == "import gadgets.sums as sums\nx = sums.N\n"


def test_bytes_around_an_import_are_kept(lib: Path) -> None:
    write(lib, {"user.py": "\ufeff# caf\u00e9\r\nfrom  parts.peg  import create   # \u00e9\r\nx = 'parts.peg'"})
    do(worker(lib), "model", "lib/parts/peg", new_name="pin")
    assert (lib / "user.py").read_bytes().decode() == (
        "\ufeff# caf\u00e9\r\nfrom  parts.pin  import create   # \u00e9\r\nx = 'parts.peg'"
    )


def test_a_name_that_the_package_defines_is_not_the_module(lib: Path) -> None:
    write(
        lib,
        {
            "kit/__init__.py": "from .clamp import *\n",
            "kit/clamp.py": "def clamp(): return 1\n",
            "user.py": "from kit import clamp\n",
        },
    )
    do(worker(lib), "helper", "kit/clamp.py", new_name="vice")
    assert (lib / "kit/__init__.py").read_text() == "from .vice import *\n"
    assert (lib / "user.py").read_text() == "from kit import clamp\n"


@pytest.mark.parametrize(
    "source",
    [
        "from parts import peg, clip  # both\n",
        "from parts import (\n    peg,\n    clip,\n)\n",
        "if True: from parts import peg, clip\n",
        "import parts.peg\ndef f(parts): return parts.peg\n",
        "import parts.peg\nx = parts.peg.y, parts.clip.y\n",
        "import parts.peg\nx = (parts\n     .peg.y)\n",
        "import parts.peg\ngadgets = 1\nx = parts.peg.y\n",
    ],
)
def test_unsafe_imports_block_the_change(lib: Path, source: str) -> None:
    write(lib, {"user.py": source})
    state = worker(lib)
    before = snapshot(lib)
    request = Request("model", "lib", "lib/parts/peg", target_folder="gadgets")
    preview = state.preview_refactor(request)
    assert preview["can_apply"] is False
    [blocked] = preview["unrewritable"]
    assert blocked["path"] == "user.py" and blocked["library_id"] == "lib" and blocked["reason"]
    with pytest.raises(errors.HttpError) as caught:
        state.apply_refactor(request, preview["fingerprint"])
    assert caught.value.status == 422 and caught.value.extra["code"] == "imports_not_rewritable"
    assert snapshot(lib) == before


@pytest.mark.parametrize("name", ["my parts", "2parts", "class", "json"])
def test_a_folder_that_is_imported_needs_a_name_python_can_import(lib: Path, name: str) -> None:
    state = worker(lib)
    # Nothing imports from it yet but its own __init__.py, whose import does not name the folder.
    assert state.preview_refactor(Request("folder", "lib", "parts", new_name=name))["can_apply"]

    write(lib, {"user.py": "from parts.peg import create\n"})
    before = snapshot(lib)
    preview = state.preview_refactor(Request("folder", "lib", "parts", new_name=name))
    assert preview["can_apply"] is False and [u["path"] for u in preview["unrewritable"]] == ["user.py"]
    assert snapshot(lib) == before


# --- Several libraries ---


@pytest.fixture
def shop(tmp_path: Path) -> Path:
    root = tmp_path / "shop"
    write(root, {"library.json": '{"id": "the_shop"}', "stock/tray.py": MODEL})
    return root


def test_importers_in_other_libraries_keep_their_name_for_the_library(lib: Path, tmp_path: Path) -> None:
    other = tmp_path / "other"
    write(lib, {"library.json": '{"id": "base_lib"}'})
    write(
        other,
        {
            "library.json": json.dumps({"requires": [{"id": "base_lib", "as": "base"}]}),
            "alias.py": "from base.parts.clip import create\nimport base.parts.peg as peg\n",
            "default.py": "from base_lib.parts import clip\n",
            "dotted.py": "import base.parts.clip\nx = base.parts.clip.create()\n",
        },
    )
    preview = do(worker(lib, other), "model", "lib/parts/clip", new_name="hook")
    assert (other / "alias.py").read_text() == "from base.parts.hook import create\nimport base.parts.peg as peg\n"
    assert (other / "default.py").read_text() == "from base_lib.parts import hook as clip\n"
    assert (other / "dotted.py").read_text() == "import base.parts.hook\nx = base.parts.hook.create()\n"
    assert {(r["library_id"], r["library_name"]) for r in preview["rewrites"]} == {("lib", "Lib"), ("other", "Other")}


def test_moving_to_another_library(lib: Path, shop: Path) -> None:
    write(
        lib,
        {
            "parts/clip/clip.py": (
                f"from gadgets.maths import half\nfrom the_shop.stock.tray import create as tray\n{CLIP}"
            ),
            "user.py": "from parts.clip import ClipParams\nfrom parts import clip, peg\n",
        },
    )
    write(shop, {"stock/user.py": "from lib.parts.clip import create\n"})
    state = worker(lib, shop)
    preview = do(state, "model", "lib/parts/clip", target_library_id="shop", target_folder="stock")

    assert (preview["target_library_id"], preview["target_library_name"]) == ("shop", "Shop")
    assert preview["moved_models"] == [{"old_id": "lib/parts/clip", "new_id": "shop/stock/clip", "name": "Clip"}]
    assert (shop / "stock/clip/clip.py").read_text() == (
        f"from lib.gadgets.maths import half\nfrom stock.tray import create as tray\n{CLIP}"
    )
    assert (shop / "stock/clip/__init__.py").read_text() == "from .clip import ClipParams, create\n"
    assert (shop / "stock/user.py").read_text() == "from stock.clip import create\n"
    assert (lib / "user.py").read_text() == (
        "from the_shop.stock.clip import ClipParams\nfrom the_shop.stock import clip\nfrom parts import peg\n"
    )


def test_moving_a_shared_file_to_another_library_takes_its_presets(lib: Path, shop: Path) -> None:
    do(worker(lib, shop), "model", "lib/parts/peg", target_library_id="shop", target_folder="")
    assert (shop / "peg.py").is_file() and (shop / "peg.presets.json").is_file()


def test_a_library_without_a_usable_namespace_blocks_the_move(lib: Path, shop: Path) -> None:
    # The importing library has a folder of the same name, which hides the other library.
    write(lib, {"the_shop/x.py": "X = 1\n", "user.py": "from parts.peg import create\n"})
    preview = worker(lib, shop).preview_refactor(
        Request("model", "lib", "lib/parts/peg", target_library_id="shop", target_folder="stock")
    )
    assert preview["can_apply"] is False
    assert [u["path"] for u in preview["unrewritable"]] == ["user.py"]


def test_read_only_importers_are_named_and_left_alone(lib: Path, shop: Path) -> None:
    write(shop, {"stock/user.py": "from lib.parts.peg import create\n"})
    before = snapshot(shop)
    preview = do(worker(lib, shop, read_only=("shop",)), "model", "lib/parts/peg", new_name="pin")
    assert preview["read_only_importers"] == [{"library_id": "shop", "library_name": "Shop", "path": "stock/user.py"}]
    assert preview["rewrites"] == [] and snapshot(shop) == before


def test_read_only_libraries_are_not_changed(lib: Path, shop: Path) -> None:
    state = worker(lib, shop, read_only=("shop",))
    assert refused(state, "model", "shop/stock/tray", library="shop", new_name="x").status == 403
    assert refused(state, "model", "lib/parts/peg", target_library_id="shop", target_folder="").status == 403


# --- Refusals ---


@pytest.mark.parametrize(
    ("kind", "target", "change", "status"),
    [
        ("model", "lib/parts/clip", {"new_name": "peg"}, 409),
        ("model", "lib/parts/peg", {"new_name": "clip"}, 409),
        ("model", "lib/parts/peg", {"new_name": "Peg-2"}, 400),
        ("model", "lib/parts/peg", {"new_name": "params"}, 400),
        ("model", "lib/parts/peg", {"new_name": "_peg"}, 400),
        ("model", "lib/parts/peg", {"new_name": "setup"}, 400),
        ("model", "lib/parts/peg", {"name": "  "}, 400),
        ("model", "lib/parts/peg", {"target_folder": "nowhere"}, 400),
        ("model", "lib/parts/peg", {"target_folder": "../lib"}, 400),
        ("model", "lib/parts/peg", {"target_folder": "/tmp"}, 400),
        ("model", "lib/parts/peg", {"target_library_id": "nope"}, 404),
        ("model", "lib/nope", {"new_name": "x"}, 404),
        ("folder", "parts", {"new_name": "gadgets"}, 409),
        ("folder", "parts", {"new_name": "tests"}, 400),
        ("folder", "parts/clip", {"new_name": "build"}, 400),
        ("folder", "parts", {"new_name": ".parts"}, 400),
        ("folder", "parts", {"new_name": "a/b"}, 400),
        ("folder", "parts", {"new_name": ".."}, 400),
        ("folder", "parts", {"target_folder": "parts"}, 400),
        ("folder", "parts", {"target_folder": "parts/clip"}, 400),
        ("folder", "", {"new_name": "x"}, 400),
        ("folder", "../lib", {"new_name": "x"}, 400),
        ("folder", "parts/../parts", {"new_name": "x"}, 400),
    ],
)
def test_refusals(lib: Path, kind: str, target: str, change: dict[str, str], status: int) -> None:
    before = snapshot(lib)
    assert refused(worker(lib), kind, target, **change).status == status
    assert snapshot(lib) == before


def test_links_out_of_the_library_are_refused(lib: Path, tmp_path: Path) -> None:
    (tmp_path / "outside").mkdir()
    try:
        os.symlink(tmp_path / "outside", lib / "out", target_is_directory=True)
    except OSError:
        pytest.skip("symlinks unsupported here")
    state = worker(lib)
    assert refused(state, "model", "lib/parts/peg", target_folder="out").status == 400
    assert refused(state, "folder", "out", new_name="in").status == 400


def test_a_folder_holding_a_library_is_refused(lib: Path) -> None:
    write(lib, {"parts/nested/thing.py": MODEL})
    assert refused(worker(lib, lib / "parts/nested"), "folder", "parts", new_name="x").status == 409


def test_a_library_inside_another_follows_its_ids(tmp_path: Path) -> None:
    outer = tmp_path / "outer"
    write(outer, {"inner/a/peg.py": MODEL, "inner/user.py": "from a.peg import create\n"})
    preview = do(worker(outer, outer / "inner"), "model", "outer/inner/a/peg", library="outer", new_name="pin")
    assert {m["new_id"] for m in preview["moved_models"]} == {"outer/inner/a/pin", "inner/a/pin"}
    assert (outer / "inner/user.py").read_text() == "from a.pin import create\n"


def test_no_change_is_no_change(lib: Path) -> None:
    before = snapshot(lib)
    state = worker(lib)
    for change in ({}, {"new_name": "peg"}, {"name": "Peg"}, {"target_folder": "parts"}):
        preview = do(state, "model", "lib/parts/peg", **change)
        assert preview["changed"] is False and preview["moved_models"] == []
    assert snapshot(lib) == before


# --- Preview, fingerprint and rollback ---


def test_a_preview_touches_nothing_and_goes_stale(lib: Path) -> None:
    write(lib, {"user.py": "from parts.clip import create\n"})
    state = worker(lib)
    request = Request("model", "lib", "lib/parts/clip", new_name="hook")
    before = snapshot(lib)
    fingerprint = state.preview_refactor(request)["fingerprint"]
    assert snapshot(lib) == before

    def status(**change: str) -> int:
        with pytest.raises(errors.HttpError) as caught:
            state.apply_refactor(Request("model", "lib", "lib/parts/clip", **change), fingerprint)
        return caught.value.status

    assert status(new_name="other") == 409
    for rel, text in {
        "user.py": "from parts.clip import create  # edited\n",
        "new_user.py": "from parts import clip\n",
        "parts/clip/notes.txt": "new",
    }.items():
        old = (lib / rel).read_bytes() if (lib / rel).exists() else None
        write(lib, {rel: text})
        assert status(new_name="hook") == 409
        (lib / rel).unlink() if old is None else (lib / rel).write_bytes(old)
    with pytest.raises(errors.HttpError) as caught:
        state.apply_refactor(request, "")
    assert caught.value.status == 400
    assert snapshot(lib) == before


@pytest.mark.parametrize("failing", [1, 2, 3, 4])
def test_a_failure_puts_everything_back(lib: Path, monkeypatch: pytest.MonkeyPatch, failing: int) -> None:
    write(lib, {"a.py": "from parts.clip import create\n"})
    state = worker(lib)
    before = snapshot(lib)
    request = Request("model", "lib", "lib/parts/clip", name="Big Hook", new_name="hook")
    fingerprint = state.preview_refactor(request)["fingerprint"]

    # a.py, the folder, the file in it, then __init__.py and clip.py: each is one replacement.
    calls = 0
    replace = source_edit.replace_with_retry

    def flaky(*args: Any, **kwargs: Any) -> None:
        nonlocal calls
        calls += 1
        if calls == failing:
            raise OSError("disk full")
        replace(*args, **kwargs)

    monkeypatch.setattr(source_edit, "replace_with_retry", flaky)
    with pytest.raises(errors.HttpError) as caught:
        state.apply_refactor(request, fingerprint)
    assert caught.value.status == 500 and "disk full" in caught.value.message
    assert snapshot(lib) == before
    assert "lib/parts/clip" in state.models


def test_moving_to_another_drive_copies(lib: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    replace = source_edit.replace_with_retry

    def across(src: Path, dst: Path, **kwargs: Any) -> None:
        if src.name == dst.name:  # the direct rename; those of the copy have names of their own
            raise OSError(18, "Invalid cross-device link")
        replace(src, dst, **kwargs)

    monkeypatch.setattr(source_edit, "replace_with_retry", across)
    before = snapshot(lib / "parts/clip")
    file_refactor._move(lib / "parts/clip", lib / "gadgets/clip")
    assert snapshot(lib / "gadgets/clip") == before
    assert sorted(path.name for path in (lib / "parts").iterdir()) == ["peg.presets.json", "peg.py"]


def test_files_that_do_not_parse_are_reported(lib: Path) -> None:
    write(lib, {"broken.py": "from parts.clip import (\n"})
    assert do(worker(lib), "model", "lib/parts/clip", new_name="hook")["imports_checked"] is False


def test_the_routes(lib: Path) -> None:
    libraries = [{"id": "lib", "name": "Lib", "path": str(lib)}]
    with running_worker_server(libraries) as (_, token, port):

        def post(path: str, **body: Any) -> tuple[int, dict[str, Any]]:
            headers = {"Authorization": f"Bearer {token}"}
            status, _, raw = http_request(port, "POST", path, headers=headers, body=body)
            return status, json.loads(raw)

        body = {"kind": "model", "library_id": "lib", "model_id": "lib/parts/clip", "new_name": "hook"}
        status, preview = post("/refactor/preview", **body)
        assert status == 200 and preview["can_apply"] is True
        status, stale = post("/refactor/apply", **body, fingerprint="old")
        assert status == 409 and stale["code"] == "refactor_changed"
        status, result = post("/refactor/apply", **body, fingerprint=preview["fingerprint"])
        assert status == 200
        assert (result["new_model_id"], result["new_path"]) == ("lib/parts/hook", "parts/hook")
        assert [file["path"] for file in result["rewritten_files"]] == ["parts/clip/__init__.py"]
        assert post("/refactor/preview", kind="library")[0] == 400
