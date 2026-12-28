# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Parameter metadata, library resolution, and standalone export helpers for SliderCAD models."""

from __future__ import annotations

from .class_presets import load_preset
from .layouts import export_layout
from .libraries import register_libraries
from .params import group, param, param_list
from .runner import (
    DEFAULT_REFERENCE_COLOR,
    EXPORT_FORMATS,
    ExportFormat,
    get_exports_dir,
    main,
    run_model,
    show_in_viewer,
    show_reference,
)

__version__ = "0.15.0"

__all__ = [
    "DEFAULT_REFERENCE_COLOR",
    "EXPORT_FORMATS",
    "ExportFormat",
    "__version__",
    "export_layout",
    "get_exports_dir",
    "group",
    "load_preset",
    "main",
    "param",
    "param_list",
    "register_libraries",
    "run_model",
    "show_in_viewer",
    "show_reference",
]
