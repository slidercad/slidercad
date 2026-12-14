"""Qualifying a copied model's plain imports with the library it came from (no build123d needed)."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest
from conftest import http_request, running_worker_server

from slidercad_worker import errors, qualify_imports

NS = "shop"


@pytest.fixture
def source_root(tmp_path: Path) -> Path:
    """A library with a `components` package, a `utils.py` module and a `parts` folder."""
    root = tmp_path / "source"
    (root / "components" / "clip").mkdir(parents=True)
    (root / "components" / "clip" / "clip.py").write_text("X = 1\n")
    (root / "components" / "tab.py").write_text("Y = 1\n")
    (root / "utils.py").write_text("Z = 1\n")
    (root / "parts").mkdir()
    (root / "parts" / "arm.py").write_text("A = 1\n")
    return root


def rewrite(root: Path, text: str, moving: set[Path] | None = None, name: str = "model.py") -> str:
    model = root.parent / name
    model.write_bytes(text.encode("utf-8"))
    new = qualify_imports.plan(model, root, NS, moving or set())
    return text if new is None else new.decode("utf-8")


def test_from_import_of_a_library_module_gets_the_namespace(source_root: Path) -> None:
    assert rewrite(source_root, "from components.tab import Y\n") == "from shop.components.tab import Y\n"
    assert rewrite(source_root, "from utils import Z\n") == "from shop.utils import Z\n"
    # A package without __init__.py is a library folder too.
    assert rewrite(source_root, "from parts.arm import A\n") == "from shop.parts.arm import A\n"


def test_plain_import_keeps_the_name_it_binds(source_root: Path) -> None:
    assert rewrite(source_root, "import utils\nprint(utils.Z)\n") == "import shop.utils as utils\nprint(utils.Z)\n"
    assert rewrite(source_root, "import utils as u\n") == "import shop.utils as u\n"


def test_dotted_import_without_alias_qualifies_each_use(source_root: Path) -> None:
    src = "import components.tab\n\nprint(components.tab.Y)\nz = [components.tab.Y]\n"
    assert rewrite(source_root, src) == (
        "import shop.components.tab\n\nprint(shop.components.tab.Y)\nz = [shop.components.tab.Y]\n"
    )


def test_dotted_import_is_refused_when_its_name_is_used_for_something_else(source_root: Path) -> None:
    model = source_root.parent / "model.py"
    model.write_text("import components.tab\n\ndef f(components):\n    return components\n")
    with pytest.raises(errors.HttpError) as exc:
        qualify_imports.plan(model, source_root, NS, set())
    assert exc.value.status == 422 and "components" in exc.value.message


def test_imports_the_library_does_not_own_are_left_alone(source_root: Path) -> None:
    src = (
        "from __future__ import annotations\n"
        "import json\n"
        "import build123d as b3d\n"
        "from dataclasses import dataclass\n"
        "from other_library.components.tab import Y\n"
    )
    assert rewrite(source_root, src) == src


def test_relative_and_already_namespaced_imports_are_left_alone(source_root: Path) -> None:
    src = "from . import sibling\nfrom .tab import Y\nfrom ..components.tab import Y\nfrom shop.components.tab import Y\nimport shop.utils\n"
    assert rewrite(source_root, src) == src


def test_imports_inside_functions_and_try_blocks_are_rewritten(source_root: Path) -> None:
    src = "try:\n    from components.tab import Y\nexcept ImportError:\n    Y = 0\n\n\ndef f():\n    from utils import Z\n    return Z\n"
    assert rewrite(source_root, src) == src.replace("from components", f"from {NS}.components").replace(
        "from utils", f"from {NS}.utils"
    )


def test_comments_strings_and_line_endings_are_untouched(source_root: Path) -> None:
    src = '# from components.tab import Y\r\n"""from utils import Z"""\r\nfrom utils import Z  # keep\r\n'
    assert rewrite(source_root, src) == (
        '# from components.tab import Y\r\n"""from utils import Z"""\r\nfrom shop.utils import Z  # keep\r\n'
    )


def test_several_names_on_one_import_line(source_root: Path) -> None:
    assert rewrite(source_root, "import json, utils as u, components.tab as t\n") == (
        "import json, shop.utils as u, shop.components.tab as t\n"
    )


def test_a_file_that_moves_along_stays_plain(source_root: Path) -> None:
    moving = {(source_root / "components" / "tab.py").resolve()}
    src = "from components.tab import Y\nfrom utils import Z\n"
    assert rewrite(source_root, src, moving) == "from components.tab import Y\nfrom shop.utils import Z\n"
    # A moving file imported as `from package import module`.
    assert rewrite(source_root, "from components import tab\n", moving) == "from components import tab\n"


def test_importing_moving_and_staying_files_in_one_statement_is_refused(source_root: Path) -> None:
    moving = {(source_root / "components" / "tab.py").resolve()}
    model = source_root.parent / "model.py"
    model.write_text("from components import tab, clip\n")
    with pytest.raises(errors.HttpError):
        qualify_imports.plan(model, source_root, NS, moving)


def test_a_library_name_the_environment_provides_is_not_qualified(source_root: Path) -> None:
    (source_root / "json.py").write_text("")  # shadowed by the standard library, as at runtime
    assert rewrite(source_root, "import json\n") == "import json\n"


def test_a_file_that_does_not_parse_is_refused(source_root: Path) -> None:
    model = source_root.parent / "broken.py"
    model.write_text("from utils import (\n")
    with pytest.raises(errors.HttpError) as exc:
        qualify_imports.plan(model, source_root, NS, set())
    assert exc.value.status == 422


def test_apply_rewrites_in_place_and_reports_whether_anything_changed(source_root: Path) -> None:
    model = source_root.parent / "model.py"
    model.write_text("from utils import Z\n")
    assert qualify_imports.apply(model, source_root, NS, set()) is True
    assert model.read_text() == "from shop.utils import Z\n"
    assert qualify_imports.apply(model, source_root, NS, set()) is False


def _post(port: int, token: str, body: dict[str, Any]) -> tuple[int, dict[str, Any]]:
    status, _, raw = http_request(
        port, "POST", "/libraries/qualify-imports", headers={"Authorization": f"Bearer {token}"}, body=body
    )
    return status, json.loads(raw)


def test_endpoint_uses_the_source_librarys_manifest_namespace(tmp_path: Path) -> None:
    source, mine = tmp_path / "source", tmp_path / "mine"
    (source / "components").mkdir(parents=True)
    (source / "components" / "tab.py").write_text("Y = 1\n")
    (source / "library.json").write_text(json.dumps({"id": "slidercad_models"}))
    mine.mkdir()
    model = mine / "clip.py"
    model.write_text("from components.tab import Y\n")
    libs = [{"id": "models", "name": "Models", "path": str(source)}, {"id": "mine", "name": "Mine", "path": str(mine)}]

    with running_worker_server(libs) as (_, token, port):
        status, payload = _post(port, token, {"path": str(model), "source_library_id": "models"})
        assert status == 200 and payload == {"ok": True, "changed": True, "namespace": "slidercad_models"}
        assert model.read_text() == "from slidercad_models.components.tab import Y\n"

        status, payload = _post(port, token, {"path": str(model), "source_library_id": "nope"})
        assert status == 404

        outside = tmp_path / "elsewhere.py"
        outside.write_text("from components.tab import Y\n")
        status, payload = _post(port, token, {"path": str(outside), "source_library_id": "models"})
        assert status == 403 and outside.read_text() == "from components.tab import Y\n"

        status, _ = _post(port, token, {"path": str(source / "components"), "source_library_id": "models"})
        assert status == 403

        status, payload = _post(
            port, token, {"path": str(model), "source_library_id": "models", "moving": "components/tab.py"}
        )
        assert status == 400 and payload["error"] == "moving must be a list"
