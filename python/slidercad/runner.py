# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Standalone script runner and export helpers for build123d models.

Provides a shared ``__main__`` entrypoint helper so model scripts stay concise
and side-effect-free on import while still allowing quick standalone execution
and STL/STEP/3MF exports into the library's ``exports/`` folder.
"""

from __future__ import annotations

import inspect
from collections.abc import Callable
from pathlib import Path
from typing import Any

from .libraries import _find_current_library_root

DEFAULT_REFERENCE_COLOR: tuple[float, float, float, float] = (0.55, 0.58, 0.64, 0.25)

_reference_capture_hook: Callable[..., None] | None = None


def _set_reference_capture(hook: Callable[..., None] | None) -> Callable[..., None] | None:
    """Install or restore a worker capture hook for show_reference(); returns previous hook."""
    global _reference_capture_hook
    prev = _reference_capture_hook
    _reference_capture_hook = hook
    return prev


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


def _flatten_viewer_items(*objs: Any) -> tuple[list[Any], list[str] | None, list[Any]]:
    """Flatten nested lists/tuples/dicts/Compounds into (items, dict_names_or_none, item_colors)."""
    items: list[Any] = []
    labels: list[str] = []
    item_colors: list[Any] = []
    has_dict = False

    def _walk(val: Any, inherited_label: str = "", inherited_color: Any = None) -> None:
        nonlocal has_dict
        if val is None:
            return
        if isinstance(val, dict):
            has_dict = True
            for k, v in val.items():
                _walk(v, str(k), inherited_color)
            return
        if isinstance(val, (list, tuple)):
            for sub in val:
                _walk(sub, inherited_label, inherited_color)
            return
        val_color = getattr(val, "color", None)
        eff_color = val_color if val_color is not None else inherited_color
        children = getattr(val, "children", None)
        if isinstance(children, (list, tuple)) and len(children) > 0:
            for child in children:
                _walk(child, inherited_label, eff_color)
            return
        items.append(val)
        labels.append(inherited_label or getattr(val, "label", "") or "")
        item_colors.append(eff_color)

    for obj in objs:
        _walk(obj)
    return items, (labels if has_dict else None), item_colors


def show_reference(*objs: Any, names: Any = None, colors: Any = None, **kwargs: Any) -> None:
    """Display context/reference geometry in translucent grey (or capture it inside SliderCAD)."""
    if _reference_capture_hook is not None:
        _reference_capture_hook(*objs, names=names, colors=colors, **kwargs)
        return
    flat, auto_names, item_colors = _flatten_viewer_items(*objs)
    if not flat:
        return
    if names is None and auto_names is not None:
        names = auto_names
    if colors is None:
        colors = [c if c is not None else DEFAULT_REFERENCE_COLOR for c in item_colors]
    show_in_viewer(*flat, names=names, colors=colors, **kwargs)


def run_model(
    part: Any,
    stem: str,
    *,
    preview: Any = None,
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
        exports_path = get_exports_dir(output_dir, caller_file=caller_file)
        exports_path.mkdir(parents=True, exist_ok=True)

        if stl:
            from build123d import export_stl  # type: ignore[import-not-found]

            stl_file = exports_path / f"{stem}.stl"
            export_stl(part, str(stl_file))
            exported.append(stl_file)
            print(f"Exported STL:  {stl_file}")

        if step:
            from build123d import export_step  # type: ignore[import-not-found]

            step_file = exports_path / f"{stem}.step"
            export_step(part, str(step_file))
            exported.append(step_file)
            print(f"Exported STEP: {step_file}")

        if threemf:
            from build123d import Mesher  # type: ignore[import-not-found]

            threemf_file = exports_path / f"{stem}.3mf"
            mesher = Mesher()
            mesher.add_shape(part)
            mesher.write(str(threemf_file))
            exported.append(threemf_file)
            print(f"Exported 3MF:  {threemf_file}")

    if show_part:
        if preview is not None:
            if _reference_capture_hook is not None:
                show_in_viewer(part)
                show_reference(preview)
            else:
                preview_objs, preview_names, preview_colors = _flatten_viewer_items(preview)
                if not preview_objs:
                    show_in_viewer(part)
                else:
                    all_colors = [
                        getattr(part, "color", None),
                        *(c if c is not None else DEFAULT_REFERENCE_COLOR for c in preview_colors),
                    ]
                    if preview_names is not None:
                        part_label = getattr(part, "label", None) or stem
                        show_in_viewer(
                            part,
                            *preview_objs,
                            names=[part_label, *preview_names],
                            colors=all_colors,
                        )
                    else:
                        show_in_viewer(part, *preview_objs, colors=all_colors)
        else:
            show_in_viewer(part)

    return exported
