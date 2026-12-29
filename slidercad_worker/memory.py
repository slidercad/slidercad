"""Giving memory back between builds, so a worker that runs for days does not keep growing."""

from __future__ import annotations

import contextlib
import ctypes
import functools
import gc
import sys
from collections.abc import Callable

# A full collection and heap trim takes far longer than a young one, so only every so many builds.
FULL_GC_INTERVAL = 5


def clear_ocp_tessellate_cache() -> None:
    """Empty ocp_tessellate's own mesh cache, which repeats what WorkerState's RenderCache holds."""
    tessellator = sys.modules.get("ocp_tessellate.tessellator")
    if tessellator is not None:
        # The cache is not public API, so a version without it is no reason to fail a render.
        with contextlib.suppress(Exception):
            tessellator.cache.clear()


@functools.cache
def _malloc_trim() -> Callable[[int], int] | None:
    """glibc's malloc_trim, or None where the C library has none (musl)."""
    try:
        return ctypes.CDLL("libc.so.6").malloc_trim
    except (OSError, AttributeError):
        return None


def trim_process_heap() -> None:
    """Return freed heap to the system. glibc otherwise keeps it; elsewhere this does nothing."""
    if sys.platform != "linux":
        return
    malloc_trim = _malloc_trim()
    if malloc_trim is not None:
        with contextlib.suppress(Exception):
            malloc_trim(0)


def reclaim_after_build(build_count: int, *, full_interval: int = FULL_GC_INTERVAL) -> None:
    """Free the shapes that finished builds left behind; `build_count` includes the latest build.

    build123d's shapes hold reference cycles, which only the garbage collector frees. It counts
    Python objects and not the large OCCT shapes behind them, so left alone it runs far too rarely.
    """
    if build_count > 0 and build_count % full_interval == 0:
        gc.collect()
        trim_process_heap()
    else:
        gc.collect(0)


def reclaim_full() -> None:
    """Free all that can be freed, once the models and caches have been dropped."""
    clear_ocp_tessellate_cache()
    gc.collect()
    trim_process_heap()
