"""Background import of build123d / OCP, and what it found.

The CAD stack takes seconds to import, so the worker prints READY first and imports it
on a background thread. Anything that needs CAD calls wait() first.
"""

from __future__ import annotations

import threading
from importlib import metadata as importlib_metadata

from . import memory

# Warmed up on a background thread right after the HTTP server prints READY,
# so directory discovery (GET /models) returns immediately without blocking on
# OpenCASCADE / build123d DLL imports.
HAS_BUILD123D = False
BUILD123D_ERROR = ""
HAS_OCP_TESSELLATE = False
_DONE = threading.Event()
_STARTED = False
_LOCK = threading.Lock()


def package_version(dist_name: str) -> str:
    try:
        return importlib_metadata.version(dist_name)
    except Exception:
        return ""


def _import_cad_stack() -> None:
    global HAS_BUILD123D, BUILD123D_ERROR, HAS_OCP_TESSELLATE
    try:
        import build123d as b3d  # noqa: F401

        HAS_BUILD123D = True
        BUILD123D_ERROR = ""
    except Exception as exc:  # pragma: no cover - environment dependent
        HAS_BUILD123D = False
        BUILD123D_ERROR = str(exc)

    try:
        import ocp_tessellate  # noqa: F401

        HAS_OCP_TESSELLATE = True
    except Exception:
        HAS_OCP_TESSELLATE = False

    if HAS_BUILD123D:
        memory.freeze_imported_stack()
    _DONE.set()


def start() -> None:
    global _STARTED
    with _LOCK:
        if _STARTED:
            return
        _STARTED = True
        t = threading.Thread(target=_import_cad_stack, name="cad-warmup", daemon=True)
        t.start()


def wait() -> None:
    start()
    _DONE.wait()
