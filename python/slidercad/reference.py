# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Reference geometry helpers for SliderCAD models and components.

Reference shapes (such as mating extrusions, panels, or hardware envelopes) are
rendered translucent in the 3D viewport with an instant visibility toggle, excluded
from the printable bounding box, and automatically stripped from STL/STEP/3MF
exports.
"""

from __future__ import annotations

from typing import Any, TypeVar

T = TypeVar("T")

REFERENCE_ATTR: str = "_slidercad_reference"
DEFAULT_REFERENCE_COLOR: tuple[float, float, float, float] = (0.55, 0.58, 0.64, 0.30)


def reference(
    shape: T,
    label: str = "Reference",
    *,
    color: Any = DEFAULT_REFERENCE_COLOR,
) -> T:
    """Mark a ``build123d`` shape as visual-only reference geometry.

    Reference shapes are shown in the viewport (and standalone ``ocp_viewer``)
    but are excluded from STL/STEP/3MF exports. Do not pass a reference shape into
    ``insert(...)`` inside ``BuildPart`` or boolean operations, as fusing destroys
    the reference tag; return it as a sibling in ``Compound(children=[...])`` or
    a list/tuple instead.
    """
    setattr(shape, REFERENCE_ATTR, True)
    if label:
        try:
            setattr(shape, "label", label)
        except Exception:
            pass
    if color is not None:
        resolved_color = color
        if isinstance(color, (tuple, list)) and len(color) in (3, 4):
            try:
                from build123d import Color  # type: ignore[import-not-found]

                resolved_color = Color(*color)
            except Exception:
                resolved_color = color
        try:
            setattr(shape, "color", resolved_color)
        except Exception:
            pass
    return shape


def is_reference(shape: Any) -> bool:
    """Return True if ``shape`` was tagged with :func:`reference`."""
    return bool(getattr(shape, REFERENCE_ATTR, False))


def strip_references(result: Any) -> Any:
    """Recursively remove reference shapes from ``result`` prior to CAD export."""
    if result is None or is_reference(result):
        return None
    if isinstance(result, dict):
        kept_dict = {}
        for k, v in result.items():
            cleaned = strip_references(v)
            if cleaned is not None:
                kept_dict[k] = cleaned
        return kept_dict or None
    if isinstance(result, (list, tuple)):
        kept_list = [c for c in (strip_references(v) for v in result) if c is not None]
        if not kept_list:
            return None
        return type(result)(kept_list)

    children = getattr(result, "children", None)
    if children:
        kept_children = [c for c in (strip_references(c) for c in children) if c is not None]
        if not kept_children:
            return None
        if len(kept_children) == len(children):
            return result
        if len(kept_children) == 1:
            return kept_children[0]
        try:
            from build123d import Compound  # type: ignore[import-not-found]

            comp = Compound(children=kept_children)
            lbl = getattr(result, "label", "")
            if lbl:
                comp.label = lbl
            return comp
        except Exception:
            return kept_children

    return result
