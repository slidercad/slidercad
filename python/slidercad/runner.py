# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Standalone script runner and export helpers for build123d models.

Provides a shared ``__main__`` entrypoint helper so model scripts stay concise
and side-effect-free on import while still allowing quick standalone execution
and STL/STEP/3MF exports into the library's ``exports/`` folder.
"""

from __future__ import annotations

import inspect
from pathlib import Path
from typing import Any

from .libraries import _find_current_library_root
from .reference import strip_references


def get_exports_dir(
    output_dir: str | Path | None = None,
    *,
    caller_file: str | Path | None = None,
) -> Path:
    """Resolve the output directory for standalone exports.

    Defaults to ``<library_root>/exports`` (walking up from the caller's script
    to ``library.json``, ``components/``, ``utils/``, or ``.git``; falling back
    to the current working directory). Relative paths are resolved relative to
    that library root so files never scatter across subdirectories.
    """
    if output_dir is not None:
        path = Path(output_dir)
        if path.is_absolute():
            return path
    else:
        path = None

    if caller_file is None:
        frame = inspect.currentframe()
        try:
            caller = frame.f_back if frame is not None else None
            caller_file = caller.f_code.co_filename if caller is not None else ""
        finally:
            del frame

    root = _find_current_library_root(caller_file) or Path.cwd()
    if path is None:
        return root / "exports"
    return root / path


def show_in_viewer(*args: Any, **kwargs: Any) -> None:
    """Display generated geometry in ocp_viewer (or ocp_vscode fallback)."""
    try:
        from ocp_viewer import set_defaults, show  # type: ignore[import-not-found]

        set_defaults(orbit_control=True)
    except ImportError:
        try:
            from ocp_vscode import set_defaults, show  # type: ignore[import-not-found]

            set_defaults(orbit_control=True)
        except ImportError:
            return
    show(*args, **kwargs)


def run_model(
    part: Any,
    stem: str,
    *,
    stl: bool = False,
    step: bool = False,
    threemf: bool = False,
    output_dir: str | Path | None = None,
    show_part: bool = True,
    caller_file: str | Path | None = None,
) -> list[Path]:
    """Export requested formats to ``<library_root>/exports/`` and preview in viewer."""
    if caller_file is None:
        frame = inspect.currentframe()
        try:
            caller = frame.f_back if frame is not None else None
            caller_file = caller.f_code.co_filename if caller is not None else ""
        finally:
            del frame

    exported: list[Path] = []

    if stl or step or threemf:
        export_part = strip_references(part)
        if export_part is None:
            raise ValueError("Model returned only reference geometry; nothing to export.")
        exports_path = get_exports_dir(output_dir, caller_file=caller_file)
        exports_path.mkdir(parents=True, exist_ok=True)

        if stl:
            from build123d import export_stl  # type: ignore[import-not-found]

            stl_file = exports_path / f"{stem}.stl"
            export_stl(export_part, str(stl_file))
            exported.append(stl_file)
            print(f"Exported STL:  {stl_file}")

        if step:
            from build123d import export_step  # type: ignore[import-not-found]

            step_file = exports_path / f"{stem}.step"
            export_step(export_part, str(step_file))
            exported.append(step_file)
            print(f"Exported STEP: {step_file}")

        if threemf:
            from build123d import Mesher  # type: ignore[import-not-found]

            threemf_file = exports_path / f"{stem}.3mf"
            mesher = Mesher()
            mesher.add_shape(export_part)
            mesher.write(str(threemf_file))
            exported.append(threemf_file)
            print(f"Exported 3MF:  {threemf_file}")

    if show_part:
        show_in_viewer(part)

    return exported
