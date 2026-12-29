"""Giving memory back between builds, so a worker that runs for days does not keep growing."""

from __future__ import annotations

import contextlib
import ctypes
import functools
import gc
import sys
from collections.abc import Callable

# Trimming is only worth its few milliseconds once some freed heap has built up.
TRIM_INTERVAL = 5


def freeze_imported_stack() -> None:
    """Leave what is loaded now out of later collections. Call it once, after importing build123d.

    The CAD stack is never unloaded, and going through it is nearly all a full collection costs.
    """
    gc.collect()
    gc.freeze()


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


def reclaim_after_build(build_count: int, *, trim_interval: int = TRIM_INTERVAL) -> None:
    """Free the shapes that finished builds left behind; `build_count` includes the latest build.

    build123d's shapes hold reference cycles, which only the garbage collector frees. It counts
    Python objects and not the large OCCT shapes behind them, so left alone it runs far too rarely.
    The collection is a full one, as a replaced result has already outlived the one after its own build.
    """
    gc.collect()
    if build_count > 0 and build_count % trim_interval == 0:
        trim_process_heap()


def reclaim_full() -> None:
    """Free all that can be freed, once the models and caches have been dropped."""
    clear_ocp_tessellate_cache()
    gc.collect()
    trim_process_heap()
