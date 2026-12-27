from __future__ import annotations

import importlib.util
import json
import sys
import threading
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
PYTHON_PKG_DIR = REPO_ROOT / "python"
for _p in (PYTHON_PKG_DIR, REPO_ROOT):
    if str(_p) not in sys.path:
        sys.path.insert(0, str(_p))

import pytest

from slidercad_worker import cad_warmup, library_isolation

HAS_BUILD123D = importlib.util.find_spec("build123d") is not None


def pytest_configure(config: pytest.Config) -> None:
    config.addinivalue_line("markers", "cad: needs real build123d; CI's e2e job runs only these, with -m cad")


def pytest_collection_modifyitems(items: list[pytest.Item]) -> None:
    if HAS_BUILD123D:
        return
    skip = pytest.mark.skip(reason="build123d is not installed")
    for item in items:
        if item.get_closest_marker("cad"):
            item.add_marker(skip)


@pytest.fixture(autouse=True)
def isolated_slidercad_env(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[None]:
    """Keep the host's SliderCAD config out of each test, and each test's libraries out of the next.

    The CLI runs once per process, so it leaves its libraries importable when it finishes.
    """
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(tmp_path / "nonexistent-config.json"))
    monkeypatch.delenv("SLIDERCAD_LIBRARIES_JSON", raising=False)
    monkeypatch.delenv("SLIDERCAD_SDK_DIR", raising=False)
    monkeypatch.setattr(sys, "dont_write_bytecode", True)
    monkeypatch.setattr(sys, "path", list(sys.path))
    yield
    # Found before any is removed, as a namespace package finds its folders through its parent's.
    leaving = [n for n, m in list(sys.modules.items()) if library_isolation.module_belongs_to_roots(m, [tmp_path])]
    for name in leaving:
        del sys.modules[name]


@pytest.fixture
def cad_warmup_done(monkeypatch: pytest.MonkeyPatch) -> None:
    """Mark CAD warmup finished without importing build123d."""
    done = threading.Event()
    done.set()
    monkeypatch.setattr(cad_warmup, "_DONE", done)
    monkeypatch.setattr(cad_warmup, "_STARTED", True)


@pytest.fixture
def cad_available(cad_warmup_done: None, monkeypatch: pytest.MonkeyPatch) -> None:
    """Mark CAD warmup finished and pretend build123d is available for mocked build tests."""
    monkeypatch.setattr(cad_warmup, "HAS_BUILD123D", True)


@pytest.fixture
def open_in_app(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Callable[..., None]:
    """Report a model as open in SliderCAD, for `--current`."""

    def report(**state: Any) -> None:
        path = tmp_path / "app-1.json"
        path.write_text(json.dumps(state), encoding="utf-8")
        monkeypatch.setenv("SLIDERCAD_OPEN_MODEL_FILE", str(path))

    return report
