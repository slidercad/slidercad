# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Export layouts: how the parts that ``create`` returns are laid out for a machine to make them.

``create`` returns the parts assembled, where they go. A function marked ``@export_layout`` takes them and
returns them as one machine wants them: turned, a few at a time, in copies, or side by side on its bed.
"""

from __future__ import annotations

import copy
import inspect
from collections.abc import Callable, Mapping, Sequence
from dataclasses import dataclass, replace
from typing import Any, TypeVar

from ._shapes import (
    CapturedShape,
    _apply_location,
    fields_as_dict,
    is_namedtuple,
    shape_label,
    unique_name,
    unwrap_builder,
)
from ._typing import safe_signature

# The key that stands for what ``create`` returned, as it is.
ASSEMBLED = "assembled"

# How far apart ``arrange_items`` puts parts, in mm.
DEFAULT_GAP = 8.0

_ATTRIBUTE = "__slidercad_layout__"

_Function = TypeVar("_Function", bound=Callable[..., Any])


@dataclass(frozen=True)
class LayoutSpec:
    """What ``@export_layout`` recorded about a function."""

    key: str  # the function's name
    label: str
    description: str
    arrange: bool
    takes_params: bool
    requires_params: bool
    function: Callable[..., Any]


def export_layout(label: str, *, arrange: bool = True) -> Callable[[_Function], _Function]:
    """Mark a function as an export layout, which SliderCAD lists by its ``label``.

    The function takes the parts that ``create`` returned, and the params as well when it has a second
    argument. It returns the parts to export. With ``arrange``, they are then set on the bed in a row.
    It stays an ordinary function, so another model's layout can call it.
    """
    if not isinstance(label, str):
        raise TypeError(f"export_layout() takes a label, as in @export_layout('3D print'), got {type(label).__name__}")
    if not label.strip():
        raise ValueError("export_layout() needs a label that is not empty")
    if not isinstance(arrange, bool):
        raise TypeError(f"export_layout() arrange must be True or False, got {type(arrange).__name__}")

    def mark(function: _Function) -> _Function:
        key = getattr(function, "__name__", None)
        if not callable(function) or not isinstance(key, str):
            raise TypeError("@export_layout() goes on a function")
        if key == ASSEMBLED:
            raise ValueError(f"An export layout cannot be called {ASSEMBLED!r}, which is what create() returns")
        takes_params, requires_params = _check_signature(key, function)
        doc = inspect.getdoc(function) or ""
        spec = LayoutSpec(
            key=key,
            label=label.strip(),
            description=doc.splitlines()[0].strip() if doc else "",
            arrange=arrange,
            takes_params=takes_params,
            requires_params=requires_params,
            function=function,
        )
        setattr(function, _ATTRIBUTE, spec)
        return function

    return mark


def _check_signature(key: str, function: Callable[..., Any]) -> tuple[bool, bool]:
    """Whether a layout takes the params, and whether it needs them. Raises ValueError when it cannot be called."""
    parameters = safe_signature(function).parameters.values()
    positional = [p for p in parameters if p.kind in (p.POSITIONAL_ONLY, p.POSITIONAL_OR_KEYWORD)]
    required = [p for p in positional if p.default is p.empty]
    takes_any = any(p.kind is p.VAR_POSITIONAL for p in parameters)
    wanted = f"write it as def {key}(parts): or def {key}(parts, params):"
    if not positional and not takes_any:
        raise ValueError(f"Export layout {key!r} takes no parts: {wanted}")
    if len(required) > 2:
        raise ValueError(f"Export layout {key!r} needs {len(required)} arguments, but is given two at most: {wanted}")
    if by_keyword := [p.name for p in parameters if p.kind is p.KEYWORD_ONLY and p.default is p.empty]:
        raise ValueError(f"Export layout {key!r} needs {', '.join(by_keyword)}, which it is not given: {wanted}")
    return takes_any or len(positional) > 1, len(required) > 1


def discover_layouts(namespace: Mapping[str, Any], *, has_params: bool) -> list[LayoutSpec]:
    """The export layouts that a module defines, in order, from its ``vars()``.

    One it only imported belongs to the module it came from. ``has_params`` says whether the model's ``create``
    takes a params class. Raises ValueError for layouts that cannot be told apart, or cannot be called.
    """
    layouts: dict[str, LayoutSpec] = {}
    seen: set[int] = set()
    for value in list(namespace.values()):
        spec = getattr(value, _ATTRIBUTE, None) if callable(value) else None
        is_own = getattr(value, "__module__", None) == namespace.get("__name__")
        if not isinstance(spec, LayoutSpec) or not is_own or id(value) in seen:
            continue
        seen.add(id(value))
        if spec.key in layouts:
            raise ValueError(f"Two export layouts are called {spec.key!r}: give each function a name of its own")
        if spec.requires_params and not has_params:
            raise ValueError(
                f"Export layout {spec.key!r} needs params, but this model's create() takes no params class, so there "
                f"is no params object to give it: write it as def {spec.key}(parts):, or give params a default"
            )
        # Another decorator on top of @export_layout copies the spec, and is to run too.
        layouts[spec.key] = replace(spec, function=value)
    return list(layouts.values())


def find_layout(layouts: Sequence[LayoutSpec], key: str) -> LayoutSpec | None:
    """The layout called ``key``, or None for "" or "assembled". Raises ValueError when there is no such layout."""
    if key in ("", ASSEMBLED):
        return None
    for layout in layouts:
        if layout.key == key:
            return layout
    known = ", ".join([ASSEMBLED, *(layout.key for layout in layouts)])
    raise ValueError(f"Unknown export layout {key!r} (available: {known})")


def layout_filename_stem(base_stem: str, layouts: Sequence[LayoutSpec], layout: LayoutSpec | None) -> str:
    """The file name for an export of ``layout``, or of the assembled parts for None.

    The first layout is the usual export, so it has the plain name. So does a model without layouts.
    """
    if not layouts or (layout is not None and layout.key == layouts[0].key):
        return base_stem
    return f"{base_stem}_{layout.key if layout else ASSEMBLED}"


def first_layout_note(layout: LayoutSpec) -> str:
    """What to say when a model's first layout is exported because none was asked for."""
    return f"note: exporting layout {layout.key!r} ({layout.label}); use --layout {ASSEMBLED} for Assembled"


def run_layout(layout: LayoutSpec, parts: Any, params: Any, root_name: str = "model") -> Any:
    """What ``layout`` makes of the ``parts`` that ``create`` returned, which are left as they are.

    ``params`` is None for a model without a params class.
    """
    copied = copy_parts(parts)
    if layout.takes_params and params is not None:
        result = layout.function(copied, params)
    else:
        result = layout.function(copied)
    if not collect_items(result, root_name):
        raise ValueError(f"Export layout {layout.key!r} returned no geometry")
    return arrange_items(result, root_name) if layout.arrange else result


def copy_parts(val: Any) -> Any:
    """A copy of what ``create`` returned that can be moved and relabelled without changing the original.

    Shapes are copied with ``copy.copy``, which shares their geometry and so takes next to no time.
    """
    if val is None:
        return None
    if isinstance(val, dict):
        return {key: copy_parts(item) for key, item in val.items()}
    if is_namedtuple(val):
        return type(val)._make(copy_parts(item) for item in val)
    if isinstance(val, list):
        return [copy_parts(item) for item in val]
    if isinstance(val, tuple):
        return tuple(copy_parts(item) for item in val)
    return copy.copy(val)


def collect_items(result: Any, root_name: str = "model") -> list[tuple[str, Any]]:
    """The separate pieces of what a model or layout returned, each with a name of its own.

    A dict, list, tuple or NamedTuple holds separate pieces. A Part or Compound is one piece, however many
    children it has. The names are the ones that the viewer and ``slidercad-cli`` give them.
    """
    items: list[tuple[str, Any]] = []
    taken: set[str] = set()

    def add(name: str, val: Any) -> None:
        val = fields_as_dict(val)
        if isinstance(val, CapturedShape):
            name, val = val.label or name, fields_as_dict(val.shape)
        if isinstance(val, dict):
            for key, item in val.items():
                add(str(key), item)
        elif isinstance(val, (list, tuple)):
            for index, item in enumerate(val):
                add(shape_label(item) or f"{name}_{index + 1}", item)
        else:
            built = unwrap_builder(val)
            if built is not None:
                items.append((unique_name(name, taken), built))

    if isinstance(result, (list, tuple)) and not is_namedtuple(result):
        add("Part", result)
    else:
        add(shape_label(result) or root_name, result)
    return items


def arrange_items(result: Any, root_name: str = "model", *, gap: float = DEFAULT_GAP) -> Any:
    """Set each piece on the bed (Z = 0), in a row along X with ``gap`` mm between them, centred on the origin.

    Returns moved copies: a dict by name, or a single shape for a single shape. Turning a piece is the layout's
    own work, as only it knows which side goes down.
    """
    from build123d import Location  # type: ignore[import-not-found]

    boxes = [(name, shape, _bounding_box(name, shape)) for name, shape in collect_items(result, root_name)]
    if not boxes:
        return result
    width = sum(box.max.X - box.min.X for _, _, box in boxes) + gap * (len(boxes) - 1)
    left = -width / 2
    arranged: dict[str, Any] = {}
    for name, shape, box in boxes:
        to_place = Location((left - box.min.X, -(box.min.Y + box.max.Y) / 2, -box.min.Z))
        arranged[name] = _apply_location(shape, to_place)
        left += box.max.X - box.min.X + gap
    is_container = isinstance(result, (dict, list, tuple))
    return arranged if is_container else next(iter(arranged.values()))


def _bounding_box(name: str, shape: Any) -> Any:
    find_box = getattr(shape, "bounding_box", None)
    if not callable(find_box):
        raise TypeError(f"{name!r} is not a shape, but {type(shape).__name__}")
    return find_box()
