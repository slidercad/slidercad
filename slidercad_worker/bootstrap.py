"""Ensure the bundled pure-Python slidercad package is first on sys.path.

This module must stay stdlib-only and import nothing from `slidercad`, because both
`slidercad_worker` and `slidercad_cli` call it before importing any module that touches
`slidercad`.
"""

from __future__ import annotations

import os
import sys
from pathlib import Path


def ensure_bundled_sdk(sdk_dir: str | Path | None = None) -> Path | None:
    """Put the bundled `slidercad` package first on `sys.path` and return its parent folder."""
    candidate: Path | None = None
    if sdk_dir:
        p = Path(sdk_dir).expanduser().resolve()
        if (p / "slidercad" / "__init__.py").is_file():
            candidate = p
    parent = Path(__file__).resolve().parent.parent
    if candidate is None and (parent / "slidercad" / "__init__.py").is_file():
        candidate = parent
    if candidate is None:
        repo_sdk = parent / "python"
        if (repo_sdk / "slidercad" / "__init__.py").is_file():
            candidate = repo_sdk.resolve()
    if candidate is None:
        return None
    cand_str = str(candidate)
    norm_cand = os.path.normcase(os.path.normpath(cand_str))
    sys.path[:] = [
        entry for entry in sys.path if not (entry and os.path.normcase(os.path.normpath(entry)) == norm_cand)
    ]
    sys.path.insert(0, cand_str)
    return candidate
