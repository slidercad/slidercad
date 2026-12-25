from __future__ import annotations

import shutil
import sys
from pathlib import Path

import pytest
from conftest import PARAMETRIC_SRC, _write

from slidercad_worker import import_diagnostics, library_isolation
from slidercad_worker.state import WorkerState


def test_missing_module_hint_points_at_where_the_module_went(tmp_path: Path) -> None:
    """A broken library import should name its own fix, not just its failure."""
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "gridfinity" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    _write(lib_dir / "utils" / "params.py", "def param(x):\n    return x\n")
    _write(lib_dir / "bin.py", PARAMETRIC_SRC)
    roots = [lib_dir]

    # What still resolves is left alone, including the discovery-skipped utils package.
    assert library_isolation.module_resolves_under_roots("gridfinity.clip", roots)
    assert library_isolation.module_resolves_under_roots("utils.params", roots)
    assert import_diagnostics._missing_module_hint("gridfinity.clip", roots) == ""
    assert import_diagnostics._missing_module_hint("utils.params", roots) == ""

    # The component moved out of components/, so the old import names the new location.
    hint = import_diagnostics._missing_module_hint("components.clip", roots)
    assert "'gridfinity.clip'" in hint, hint
    assert "update the import" in hint

    # An external package is not the library's problem and gets no hint.
    assert import_diagnostics._missing_module_hint("numpy.linalg", roots) == ""

    # Two candidates are reported rather than guessed between.
    _write(lib_dir / "rack" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    ambiguous = import_diagnostics._missing_module_hint("components.clip", roots)
    assert "'gridfinity.clip'" in ambiguous and "'rack.clip'" in ambiguous, ambiguous
    assert "right one" in ambiguous


def test_missing_module_hint_skips_unimportable_folder_names(tmp_path: Path) -> None:
    """A folder no import statement could name is never suggested as a fix."""
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "my parts" / "clip.py", PARAMETRIC_SRC)
    _write(lib_dir / "spare-parts" / "clip.py", PARAMETRIC_SRC)

    assert import_diagnostics._find_module_candidates("components.clip", [lib_dir]) == []
    assert import_diagnostics._missing_module_hint("components.clip", [lib_dir]) == ""


def test_model_load_reports_where_a_moved_import_went(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "gridfinity" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    # The model still imports the component from its old home, before anything else.
    _write(
        lib_dir / "bin.py",
        "from components.clip import ClipParams\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    units: int = 2\n"
        "def create_bin(params: BinParams):\n"
        "    return None\n",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        state.discover_models()
        with pytest.raises(ModuleNotFoundError) as excinfo:
            state.load_model_module("lib/bin")
        message = str(excinfo.value)
        assert "components.clip" in message
        assert "'gridfinity.clip'" in message, message
        # The original failure is preserved as the cause, so the traceback still points at the file.
        assert isinstance(excinfo.value.__cause__, ModuleNotFoundError)
    finally:
        state._evict_project_modules()


def test_stale_pycache_namespace_package_diagnostic_and_recovery(tmp_path: Path, cad_warmup_done: None) -> None:
    shared_dir = tmp_path / "shared"
    user_dir = tmp_path / "user"

    # Real component lives in sibling `shared` library
    _write(shared_dir / "components" / "__init__.py", "")
    _write(shared_dir / "components" / "clip" / "__init__.py", "from .clip import ClipParams\n")
    _write(
        shared_dir / "components" / "clip" / "clip.py",
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class ClipParams:\n"
        "    width: float = 10.0\n"
        "def create_clip(params: ClipParams):\n"
        "    return params\n",
    )

    # Stale __pycache__-only directory left behind in `user` library after git deleted sources
    stale_dir = user_dir / "components" / "clip"
    (stale_dir / "__pycache__").mkdir(parents=True)
    (stale_dir / "__pycache__" / "clip.cpython-314.pyc").write_bytes(b"stale")

    _write(
        user_dir / "bin.py",
        "from pathlib import Path\n"
        "import sys\n"
        "try:\n"
        "    from components.clip import ClipParams\n"
        "except ImportError:\n"
        "    _shared = Path(__file__).resolve().parents[1] / 'shared'\n"
        "    if _shared.is_dir() and str(_shared) not in sys.path:\n"
        "        sys.path.append(str(_shared))\n"
        "    from components.clip import ClipParams\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    width: float = 20.0\n"
        "def create_bin(params: BinParams):\n"
        "    return params\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "shared", "name": "Shared", "path": str(shared_dir)},
            {"id": "user", "name": "User", "path": str(user_dir)},
        ]
    )
    try:
        state.discover_models()
        with pytest.raises(ImportError) as excinfo:
            state.load_model_module("user/bin")
        message = str(excinfo.value)
        assert str(stale_dir.resolve()) in message, message
        assert "__pycache__" in message, message
        assert "empty namespace package" in message, message
        assert isinstance(excinfo.value.__cause__, ImportError)

        # Poisoned namespace packages must be evicted so deleting the folder recovers in-place.
        assert "components" not in sys.modules
        assert "components.clip" not in sys.modules

        shutil.rmtree(user_dir / "components")
        _meta, mod = state.load_model_module("user/bin")
        assert hasattr(mod, "BinParams")
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.path[:] = orig_sys_path


def test_stale_empty_namespace_dir_also_surfaces_moved_module_hint(tmp_path: Path, cad_warmup_done: None) -> None:
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "gridfinity" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    stale_dir = lib_dir / "components" / "clip"
    stale_dir.mkdir(parents=True)
    _write(
        lib_dir / "bin.py",
        "from components.clip import ClipParams\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    units: int = 2\n"
        "def create_bin(params: BinParams):\n"
        "    return None\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        state.discover_models()
        with pytest.raises(ImportError) as excinfo:
            state.load_model_module("lib/bin")
        message = str(excinfo.value)
        assert str(stale_dir.resolve()) in message, message
        assert "empty namespace package" in message, message
        assert "'gridfinity.clip'" in message, message
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.path[:] = orig_sys_path


def test_real_package_missing_symbol_not_flagged_as_stale_namespace(tmp_path: Path, cad_warmup_done: None) -> None:
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "components" / "__init__.py", "")
    _write(lib_dir / "components" / "clip.py", "EXISTING = 1\n")
    _write(
        lib_dir / "bin.py",
        "from components.clip import MissingSymbol\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    units: int = 2\n"
        "def create_bin(params: BinParams):\n"
        "    return None\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        state.discover_models()
        with pytest.raises(ImportError) as excinfo:
            state.load_model_module("lib/bin")
        message = str(excinfo.value)
        assert "MissingSymbol" in message
        assert "empty namespace package" not in message
        assert "__pycache__" not in message
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.path[:] = orig_sys_path


def test_build_shape_enriches_lazy_cross_library_import_failure(tmp_path: Path, cad_available: None) -> None:
    """A lazy bare import inside create_*() fails cleanly with a namespaced import hint."""
    shared_dir = tmp_path / "shared"
    user_dir = tmp_path / "user"

    _write(shared_dir / "components" / "__init__.py", "")
    _write(shared_dir / "components" / "clip.py", "VAL = 99\n")
    _write(
        user_dir / "lazy_box.py",
        "from dataclasses import dataclass\n"
        "from pathlib import Path\n"
        "import sys\n"
        "_shared = Path(__file__).resolve().parents[1] / 'shared'\n"
        "if str(_shared) not in sys.path:\n"
        "    sys.path.append(str(_shared))\n"
        "@dataclass\n"
        "class LazyBoxParams:\n"
        "    width: float = 10.0\n"
        "def create_lazy_box(params: LazyBoxParams):\n"
        "    from components.clip import VAL\n"
        "    return VAL\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "shared", "name": "Shared", "path": str(shared_dir)},
            {"id": "user", "name": "User", "path": str(user_dir)},
        ]
    )
    try:
        state.discover_models()
        with pytest.raises(ModuleNotFoundError) as excinfo:
            state.build_shape("user/lazy_box", {})
        msg = str(excinfo.value)
        assert "shared.components" in msg, msg
        assert str(shared_dir.resolve()) not in sys.path
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path
