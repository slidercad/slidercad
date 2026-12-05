"""Background import of build123d / OCP, and what it found.

The CAD stack takes seconds to import, so the worker prints READY first and imports it
on a background thread. Anything that needs CAD calls wait_for_cad_warmup() first.
"""

from __future__ import annotations

from importlib import metadata as importlib_metadata
import threading


# Warmed up on a background thread right after the HTTP server prints READY,
# so directory discovery (GET /models) returns immediately without blocking on
# OpenCASCADE / build123d DLL imports.
HAS_BUILD123D = False
BUILD123D_ERROR = ""
HAS_OCP_TESSELLATE = False
_CAD_WARMUP_DONE = threading.Event()
_CAD_WARMUP_STARTED = False
_CAD_WARMUP_LOCK = threading.Lock()


def package_version(dist_name: str) -> str:
    try:
        return importlib_metadata.version(dist_name)
    except Exception:
        return ""


def _warmup_cad_imports() -> None:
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

    _CAD_WARMUP_DONE.set()


def start_cad_warmup() -> None:
    global _CAD_WARMUP_STARTED
    with _CAD_WARMUP_LOCK:
        if _CAD_WARMUP_STARTED:
            return
        _CAD_WARMUP_STARTED = True
        t = threading.Thread(target=_warmup_cad_imports, name="cad-warmup", daemon=True)
        t.start()


def wait_for_cad_warmup() -> None:
    start_cad_warmup()
    _CAD_WARMUP_DONE.wait()
