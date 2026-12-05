"""Pick the geometry to show for a plain script (no Params dataclass)."""

from __future__ import annotations

from collections.abc import Iterator
from contextlib import contextmanager
import inspect
import sys
from typing import Any

from . import cad_warmup


@contextmanager
def worker_exec_context() -> Iterator[None]:
    """Mark model execution as inside SliderCAD's worker so register_libraries() no-ops."""
    prev = getattr(sys, "_slidercad_worker", False)
    setattr(sys, "_slidercad_worker", True)
    try:
        yield
    finally:
        setattr(sys, "_slidercad_worker", prev)


def _is_script_shape(val: Any) -> bool:
    """Return True if val looks like a build123d Shape or builder instance."""
    if val is None or isinstance(val, type) or inspect.ismodule(val) or callable(val):
        return False
    if cad_warmup.HAS_BUILD123D:
        try:
            import build123d as b3d

            b3d_types = tuple(
                t for t in (
                    getattr(b3d, "Shape", None),
                    getattr(b3d, "BuildPart", None),
                    getattr(b3d, "BuildSketch", None),
                    getattr(b3d, "BuildLine", None),
                )
                if isinstance(t, type)
            )
            if b3d_types:
                return isinstance(val, b3d_types)
        except Exception:
            pass
    if hasattr(val, "wrapped"):
        return True
    for attr in ("part", "sketch", "line"):
        if hasattr(val, attr) and getattr(val, attr) is not None:
            return True
    return False


def extract_script_geometry(module: Any, captured: list[Any]) -> Any:
    """Extract geometry from captured show()/show_object() calls or top-level module bindings."""
    if captured:
        return captured[0] if len(captured) == 1 else list(captured)

    priority_names = ("result", "part", "model", "compound", "assembly", "solid", "sketch", "shape", "obj")
    mod_dict = getattr(module, "__dict__", {})
    for name in priority_names:
        if name in mod_dict and _is_script_shape(mod_dict[name]):
            return mod_dict[name]

    for name, val in reversed(list(mod_dict.items())):
        if name.startswith("_"):
            continue
        if _is_script_shape(val):
            return val

    raise ValueError(
        "Script produced no build123d geometry (call show() or assign a Part/Compound/BuildPart to a top-level variable)."
    )
