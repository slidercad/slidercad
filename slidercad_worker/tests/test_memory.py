"""Memory given back between builds: what memory.py frees, and that builds and renders ask it to."""

from __future__ import annotations

import ctypes
import gc
import sys
from collections.abc import Iterator
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import pytest

from slidercad_worker import cad_warmup, memory, tessellate
from slidercad_worker.meshes import Bounds, MeshCache
from slidercad_worker.state import WorkerState


@pytest.fixture(autouse=True)
def fresh_malloc_trim() -> Iterator[None]:
    """Look malloc_trim up again in each test, and never leave a stand-in behind."""
    memory._malloc_trim.cache_clear()
    yield
    memory._malloc_trim.cache_clear()


@pytest.fixture
def ocp_cache(monkeypatch: pytest.MonkeyPatch) -> dict[str, str]:
    """A stand-in for ocp_tessellate's mesh cache, holding one mesh."""
    cache = {"mesh": "data"}
    monkeypatch.setitem(sys.modules, "ocp_tessellate.tessellator", SimpleNamespace(cache=cache))
    return cache


@pytest.fixture
def calls(monkeypatch: pytest.MonkeyPatch) -> list[str]:
    """The collections and trims asked for, in order, without running them."""
    seen: list[str] = []
    monkeypatch.setattr(gc, "collect", lambda generation=2: seen.append(f"gc{generation}"))
    monkeypatch.setattr(memory, "trim_process_heap", lambda: seen.append("trim"))
    return seen


def test_clearing_the_tessellator_cache(ocp_cache: dict[str, str]) -> None:
    memory.clear_ocp_tessellate_cache()
    assert ocp_cache == {}


class _BrokenCache:
    def clear(self) -> None:
        raise RuntimeError("broken")


@pytest.mark.parametrize("module", [None, SimpleNamespace(), SimpleNamespace(cache=_BrokenCache())])
def test_clearing_a_missing_or_broken_tessellator_cache_is_harmless(
    module: Any, monkeypatch: pytest.MonkeyPatch
) -> None:
    monkeypatch.setitem(sys.modules, "ocp_tessellate.tessellator", module)
    memory.clear_ocp_tessellate_cache()


def test_trim_calls_malloc_trim_and_looks_it_up_once(monkeypatch: pytest.MonkeyPatch) -> None:
    opened: list[str] = []
    trimmed: list[int] = []

    def open_library(name: str) -> SimpleNamespace:
        opened.append(name)
        return SimpleNamespace(malloc_trim=trimmed.append)

    monkeypatch.setattr(sys, "platform", "linux")
    monkeypatch.setattr(ctypes, "CDLL", open_library)
    memory.trim_process_heap()
    memory.trim_process_heap()
    assert opened == ["libc.so.6"]
    assert trimmed == [0, 0]


@pytest.mark.parametrize("platform", ["win32", "darwin"])
def test_trim_does_nothing_off_linux(platform: str, monkeypatch: pytest.MonkeyPatch) -> None:
    opened: list[str] = []
    monkeypatch.setattr(sys, "platform", platform)
    monkeypatch.setattr(ctypes, "CDLL", opened.append)
    memory.trim_process_heap()
    assert opened == []


def _no_library(name: str) -> Any:
    raise OSError(f"{name}: cannot open shared object file")


def _failing_trim(pad: int) -> int:
    raise OSError("trim failed")


@pytest.mark.parametrize(
    "open_library",
    [_no_library, lambda name: SimpleNamespace(), lambda name: SimpleNamespace(malloc_trim=_failing_trim)],
    ids=["no glibc", "no malloc_trim", "malloc_trim fails"],
)
def test_trim_never_raises(open_library: Any, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(sys, "platform", "linux")
    monkeypatch.setattr(ctypes, "CDLL", open_library)
    memory.trim_process_heap()


def test_every_build_collects_and_every_few_trim(calls: list[str]) -> None:
    for count in range(1, memory.TRIM_INTERVAL + 2):
        memory.reclaim_after_build(count)
    assert calls == ["gc2"] * memory.TRIM_INTERVAL + ["trim", "gc2"]


def test_the_trim_interval_can_be_set_and_no_builds_do_not_trim(calls: list[str]) -> None:
    memory.reclaim_after_build(0, trim_interval=2)
    memory.reclaim_after_build(2, trim_interval=2)
    assert calls == ["gc2", "gc2", "trim"]


def test_freezing_collects_first_so_no_garbage_is_kept(calls: list[str], monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(gc, "freeze", lambda: calls.append("freeze"))
    memory.freeze_imported_stack()
    assert calls == ["gc2", "freeze"]


def test_reclaim_full(calls: list[str], ocp_cache: dict[str, str]) -> None:
    memory.reclaim_full()
    assert ocp_cache == {}
    assert calls == ["gc2", "trim"]


@pytest.mark.parametrize("fails", [False, True])
def test_tessellating_leaves_no_mesh_in_the_tessellator(
    fails: bool, ocp_cache: dict[str, str], monkeypatch: pytest.MonkeyPatch
) -> None:
    def tessellate_shape(shape: Any) -> tuple[dict[str, Any], Bounds]:
        ocp_cache[shape.label] = "data"
        if fails and shape.label == "second":
            raise RuntimeError("bad shape")
        return {}, (0.0, 0.0, 0.0, 0.0, 0.0, 0.0)

    monkeypatch.setattr(tessellate, "_tessellate_shape", tessellate_shape)
    monkeypatch.setattr(tessellate, "_placement", tessellate._Placement)
    monkeypatch.setattr(MeshCache, "key_of", lambda _, shape: shape.label)
    parts = [SimpleNamespace(label="first"), SimpleNamespace(label="second")]
    if fails:
        with pytest.raises(RuntimeError, match="bad shape"):
            tessellate.tessellate_result(parts, "Model")
    else:
        tessellate.tessellate_result(parts, "Model")
    assert ocp_cache == {}


def _library(folder: Path, source: str) -> WorkerState:
    (folder / "block.py").write_text(source, encoding="utf-8")
    return WorkerState([{"id": "lib", "name": "Lib", "path": str(folder)}])


def test_builds_and_reloads_reclaim_memory(
    tmp_path: Path, cad_available: None, monkeypatch: pytest.MonkeyPatch
) -> None:
    state = _library(tmp_path, "def create(size: float = 4.0):\n    return [size]\n")
    counts: list[int] = []
    full: list[bool] = []
    monkeypatch.setattr(memory, "reclaim_after_build", counts.append)
    monkeypatch.setattr(memory, "reclaim_full", lambda: full.append(True))

    for size in (1.0, 2.0, 3.0):
        state.build_shape("lib/block", {"size": size})
    assert counts == [1, 2, 3]
    assert full == []

    state.reload_project()
    assert full == [True]


# Keeps a weak reference to each part it makes. A part refers to itself, as build123d's shapes do.
CYCLIC_MODEL = """
import weakref

made = []

class Part:
    def __init__(self):
        self.itself = self
        made.append(weakref.ref(self))

def create(size: float = 4.0):
    part = Part()
    if size < 0:
        raise ValueError("too small")
    return part
"""


@pytest.fixture
def no_automatic_gc() -> Iterator[None]:
    """Leave only the collections the worker asks for, so that Python's own cannot hide a missing one."""
    gc.disable()
    yield
    gc.enable()


def _alive(state: WorkerState) -> list[bool]:
    return [ref() is not None for ref in state.loaded_modules["lib/block"].made]


def test_a_replaced_result_is_freed_by_the_very_next_build(
    tmp_path: Path, cad_available: None, no_automatic_gc: None
) -> None:
    state = _library(tmp_path, CYCLIC_MODEL)
    state.build_shape("lib/block", {"size": 1.0})
    assert _alive(state) == [True]
    state.build_shape("lib/block", {"size": 2.0})
    assert _alive(state) == [False, True]


def test_failed_builds_are_counted_and_freed(
    tmp_path: Path, cad_available: None, no_automatic_gc: None, monkeypatch: pytest.MonkeyPatch
) -> None:
    counts: list[int] = []
    reclaim = memory.reclaim_after_build

    def counting_reclaim(build_count: int) -> None:
        counts.append(build_count)
        reclaim(build_count)

    monkeypatch.setattr(memory, "reclaim_after_build", counting_reclaim)
    state = _library(tmp_path, CYCLIC_MODEL)
    for size in (-1.0, -2.0):
        with pytest.raises(ValueError, match="too small"):
            state.build_shape("lib/block", {"size": size})
    assert counts == [1, 2]
    assert _alive(state)[0] is False

    state.build_shape("lib/block", {"size": 1.0})
    assert counts == [1, 2, 3]
    assert _alive(state) == [False, False, True]


@pytest.mark.cad
def test_real_renders_leave_the_tessellator_cache_empty(tmp_path: Path) -> None:
    pytest.importorskip("build123d")
    tessellator = pytest.importorskip("ocp_tessellate.tessellator")
    cad_warmup.wait()
    assert gc.get_freeze_count() > 0  # so that collecting on every build stays cheap
    state = _library(
        tmp_path, "from build123d import Box\ndef create(size: float = 4.0):\n    return Box(size, 2, 2)\n"
    )
    for size in (3.0, 4.0, 5.0):
        payload = state.render("lib/block", {"size": size})
        assert payload["bbox"]["dx"] == pytest.approx(size, abs=1e-3)
        assert len(tessellator.cache) == 0
