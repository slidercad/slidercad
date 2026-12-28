# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""What the runner, the export layouts and SliderCAD's worker share for reading what a model returned."""

from __future__ import annotations

import copy
from dataclasses import dataclass
from typing import Any


@dataclass
class CapturedShape:
    """A shape that a plain script passed to ``show()``, with the name and colour it gave there."""

    shape: Any
    label: str = ""
    color: Any = None


def is_namedtuple(val: Any) -> bool:
    return isinstance(val, tuple) and hasattr(val, "_fields") and isinstance(val._fields, tuple)


def fields_as_dict(val: Any) -> Any:
    """A NamedTuple as a dict of its fields, so that it is read like one. Anything else as it is."""
    return dict(zip(val._fields, val, strict=True)) if is_namedtuple(val) else val


def unwrap_builder(obj: Any) -> Any:
    """What a BuildPart, BuildSketch or BuildLine has built. Anything else as it is."""
    for attr in ("part", "sketch", "line"):
        built = getattr(obj, attr, None)
        if built is not None:
            return built
    return obj


def shape_label(val: Any) -> str:
    """The name a shape was given, or "" when it has none."""
    label = getattr(val, "label", "")
    if isinstance(val, CapturedShape):
        label = label or getattr(val.shape, "label", "")
    # A NamedTuple may have a part in a field called `label`.
    return label if isinstance(label, str) else ""


def unique_name(name: str, taken: set[str]) -> str:
    """``name``, or ``name_2``, ``name_3`` and so on when it is ``taken``. Adds what it returns to ``taken``."""
    unique, count = name, 1
    while unique in taken:
        count += 1
        unique = f"{name}_{count}"
    taken.add(unique)
    return unique


def _shape_location(obj: Any) -> Any:
    """Where a shape has been moved to, or None when it has not moved or has no location."""
    if getattr(obj, "is_empty", False):
        return None
    try:
        loc = getattr(obj, "location", None)
    except ValueError:  # An empty Compound has no location to give.
        return None
    is_identity = getattr(getattr(loc, "wrapped", None), "IsIdentity", None)
    return None if callable(is_identity) and is_identity() else loc


def _compose_location(parent_loc: Any, child_loc: Any) -> Any:
    """The location of something placed at ``child_loc`` inside a parent at ``parent_loc``."""
    if parent_loc is None:
        return child_loc
    return parent_loc if child_loc is None else parent_loc * child_loc


def _apply_location(shape: Any, loc: Any) -> Any:
    """A copy of ``shape`` moved by ``loc``, or ``shape`` itself when there is nothing to do."""
    if loc is None or not callable(getattr(shape, "moved", None)):
        return shape
    moved = shape.moved(loc)
    if moved is not shape:
        _keep_look(moved, shape)
    return moved


def _moved_copy(shape: Any, loc: Any) -> Any:
    """A copy of ``shape`` moved by ``loc``, and still a copy when there is nothing to do."""
    moved = _apply_location(shape, loc)
    if moved is shape:
        moved = copy.copy(shape)
        _keep_look(moved, shape)
    return moved


def _bake_compound_locations(shape: Any) -> Any:
    """``shape`` with the moves of its Compounds made by their children instead, for a 3MF.

    build123d 0.12 writes a Compound's children without the Compound's own move. ``shape`` is left as it is,
    and is returned itself when none of its Compounds has moved.
    """
    return _baked(shape, None) if _has_moved_compound(shape) else shape


def _has_moved_compound(shape: Any) -> bool:
    children = getattr(shape, "children", None) or ()
    return bool(children) and (_shape_location(shape) is not None or any(map(_has_moved_compound, children)))


def _baked(shape: Any, parent_loc: Any) -> Any:
    """A copy of ``shape`` moved by ``parent_loc``, in which only what has no children has a location."""
    children = getattr(shape, "children", None)
    if not children:
        # Always a copy, as a shape has one parent and is to stay in the Compound it came from.
        return _moved_copy(shape, parent_loc)

    from build123d import Compound  # type: ignore[import-not-found]

    loc = _compose_location(parent_loc, _shape_location(shape))
    baked = Compound(children=[_baked(child, loc) for child in children])
    _keep_look(baked, shape)
    return baked


def _keep_look(copied: Any, original: Any) -> None:
    """Give a copy the labels and colours that build123d 0.12 may leave off it and its children."""
    label, color = getattr(original, "label", None), getattr(original, "color", None)
    if label and not getattr(copied, "label", None):
        copied.label = label
    if color is not None and getattr(copied, "color", None) is None:
        copied.color = color
    for child, original_child in zip(
        getattr(copied, "children", None) or (), getattr(original, "children", None) or (), strict=False
    ):
        _keep_look(child, original_child)
