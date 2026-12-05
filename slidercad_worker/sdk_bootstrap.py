"""Make the bundled slidercad package importable, and mark model code as running in the worker."""

from __future__ import annotations

from collections.abc import Iterator
from contextlib import contextmanager
import os
from pathlib import Path
import sys


def ensure_bundled_sdk(sdk_dir: str | Path | None = None) -> Path | None:
    """Ensure the bundled pure-Python slidercad package is importable on sys.path."""
    candidate: Path | None = None
    if sdk_dir:
        p = Path(sdk_dir).expanduser().resolve()
        if (p / "slidercad" / "__init__.py").is_file():
            candidate = p
    if candidate is None:
        repo_sdk = Path(__file__).resolve().parent.parent / "python"
        if (repo_sdk / "slidercad" / "__init__.py").is_file():
            candidate = repo_sdk.resolve()
    if candidate is None:
        return None
    cand_str = str(candidate)
    norm_cand = os.path.normcase(os.path.normpath(cand_str))
    sys.path[:] = [
        entry
        for entry in sys.path
        if not (entry and os.path.normcase(os.path.normpath(entry)) == norm_cand)
    ]
    sys.path.insert(0, cand_str)
    return candidate


@contextmanager
def worker_exec_context() -> Iterator[None]:
    """Mark model execution as inside SliderCAD's worker so register_libraries() no-ops."""
    prev = getattr(sys, "_slidercad_worker", False)
    setattr(sys, "_slidercad_worker", True)
    try:
        yield
    finally:
        setattr(sys, "_slidercad_worker", prev)
