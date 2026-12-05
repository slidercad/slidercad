"""Small filesystem helpers: atomic replace with Windows retries, and path containment."""

from __future__ import annotations

import os
from pathlib import Path
import tempfile
import time


def _replace_with_retry(
    src: Path,
    dst: Path,
    attempts: int = 8,
    initial_delay: float = 0.05,
) -> None:
    """Atomically replace dst with src, retrying transient Windows AV/editor locks."""
    delay = initial_delay
    for attempt in range(attempts):
        try:
            os.replace(src, dst)
            return
        except PermissionError:
            if attempt >= attempts - 1:
                raise
            time.sleep(delay)
            delay *= 1.5
        except OSError as exc:
            if getattr(exc, "winerror", None) in (5, 32) and attempt < attempts - 1:
                time.sleep(delay)
                delay *= 1.5
                continue
            raise


def path_is_within(candidate: Path, roots: list[Path]) -> bool:
    for root in roots:
        try:
            candidate.relative_to(root)
            return True
        except ValueError:
            continue
    return False


def atomic_write_bytes(path: Path, data: bytes) -> None:
    """Atomically replace an existing file's contents, preserving its mode."""
    st_mode = path.stat().st_mode
    fd, tmp_name = tempfile.mkstemp(dir=str(path.parent), prefix=f".{path.name}.", suffix=".tmp")
    tmp_path = Path(tmp_name)
    try:
        with os.fdopen(fd, "wb") as handle:
            handle.write(data)
        os.chmod(tmp_path, st_mode)
        _replace_with_retry(tmp_path, path)
    finally:
        try:
            tmp_path.unlink(missing_ok=True)
        except OSError:
            pass
