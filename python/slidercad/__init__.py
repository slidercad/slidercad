# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Parameter metadata, library resolution, and standalone export helpers for SliderCAD models."""

from __future__ import annotations

from .libraries import register_libraries
from .params import default_preset, group, param, param_list
from .reference import DEFAULT_REFERENCE_COLOR, REFERENCE_ATTR, is_reference, reference, strip_references
from .runner import get_exports_dir, run_model, show_in_viewer

__version__ = "0.1.1"

__all__ = [
    "DEFAULT_REFERENCE_COLOR",
    "REFERENCE_ATTR",
    "__version__",
    "default_preset",
    "get_exports_dir",
    "group",
    "is_reference",
    "param",
    "param_list",
    "reference",
    "register_libraries",
    "run_model",
    "show_in_viewer",
    "strip_references",
]
