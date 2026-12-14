from __future__ import annotations

import sys
import threading
from pathlib import Path

REPO_ROOT = Path(__file__).resolve().parents[2]
PYTHON_PKG_DIR = REPO_ROOT / "python"
for _p in (PYTHON_PKG_DIR, REPO_ROOT):
    if str(_p) not in sys.path:
        sys.path.insert(0, str(_p))

import pytest

from slidercad_worker import cad_warmup


@pytest.fixture(autouse=True)
def isolated_slidercad_env(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """Prevent host SliderCAD config.json or env overrides from leaking into CLI tests."""
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(tmp_path / "nonexistent-config.json"))
    monkeypatch.delenv("SLIDERCAD_LIBRARIES_JSON", raising=False)
    monkeypatch.delenv("SLIDERCAD_SDK_DIR", raising=False)
    monkeypatch.setattr(sys, "dont_write_bytecode", True)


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
