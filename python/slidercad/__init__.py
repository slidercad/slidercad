# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Parameter metadata, library resolution, and standalone export helpers for SliderCAD models."""

from __future__ import annotations

from .class_presets import load_preset
from .libraries import register_libraries
from .params import base_preset, group, param, param_list
from .runner import DEFAULT_REFERENCE_COLOR, get_exports_dir, run_model, show_in_viewer, show_reference

__version__ = "0.5.0"

__all__ = [
    "DEFAULT_REFERENCE_COLOR",
    "__version__",
    "base_preset",
    "get_exports_dir",
    "group",
    "load_preset",
    "param",
    "param_list",
    "register_libraries",
    "run_model",
    "show_in_viewer",
    "show_reference",
]

# Names a library written for an older SliderCAD may still import: (replacement, version that
# renamed it). Importing one fails with this message rather than Python's bare
# "cannot import name", which SliderCAD reads as a library needing a newer SliderCAD.
_RENAMED = {"default_preset": ("base_preset", "0.5.0")}


def __getattr__(name: str) -> object:
    if name in _RENAMED:
        new, version = _RENAMED[name]
        raise ImportError(
            f"slidercad {version} renamed {name!r} to {new!r}. This library was written for an older "
            f"SliderCAD: rename {name} to {new} in it, or update the library if you downloaded it."
        )
    raise AttributeError(f"module {__name__!r} has no attribute {name!r}")
