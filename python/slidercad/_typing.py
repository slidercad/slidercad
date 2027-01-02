# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""What a params class declares: its fields, their resolved type hints, and Optional/Union helpers."""

from __future__ import annotations

import enum
import inspect
import sys
import types
from collections.abc import Callable
from dataclasses import MISSING, Field, fields, is_dataclass
from typing import Any, ForwardRef, Literal, Union, get_args, get_origin, get_type_hints

try:
    import annotationlib as _annotationlib
except ImportError:  # Python < 3.14
    _annotationlib = None  # type: ignore[assignment]


def is_union_type(tp: Any) -> bool:
    """Return True if ``tp`` is a ``Union`` or PEP 604 ``X | Y`` type."""
    origin = get_origin(tp)
    union_type = getattr(types, "UnionType", None)
    return origin is Union or (union_type is not None and origin is union_type)


def unwrap_optional(tp: Any) -> tuple[Any, bool]:
    """Split ``X | None`` (or ``Optional[X]``) into ``(X, True)``; any other type comes back as ``(tp, False)``."""
    if is_union_type(tp):
        args = get_args(tp)
        non_none = [a for a in args if a is not type(None)]
        has_none = len(non_none) < len(args)
        if has_none:
            if len(non_none) == 1:
                return non_none[0], True
            if len(non_none) > 1:
                return Union[tuple(non_none)], True  # noqa: UP007 -- built from a runtime tuple
    return tp, False


def number_kind(tp: Any, default: Any) -> str:
    """``"int"`` or ``"float"`` for a field of that type and default, as SliderCAD shows it, or "" for any other."""
    is_choice = get_origin(tp) is Literal or (isinstance(tp, type) and issubclass(tp, enum.Enum))
    if is_choice or tp is bool or isinstance(default, bool):
        return ""
    if tp is int or isinstance(default, int):
        return "int"
    if tp is float or isinstance(default, float):
        return "float"
    if is_union_type(tp) and all(member in (int, float) for member in get_args(tp)):
        return "float" if float in get_args(tp) else "int"
    return ""


def _evaluate_annotation(
    ann: Any,
    globalns: dict[str, Any],
    localns: dict[str, Any] | None = None,
) -> Any:
    if isinstance(ann, str):
        return eval(ann, globalns, localns if localns is not None else globalns)
    if hasattr(ann, "evaluate"):
        return ann.evaluate(globals=globalns, locals=localns)
    if isinstance(ann, ForwardRef):
        return ann._evaluate(globalns, localns, recursive_guard=frozenset())
    return ann


def _get_raw_annotations(obj: Any) -> dict[str, Any]:
    if _annotationlib is not None:
        try:
            return dict(inspect.get_annotations(obj, format=_annotationlib.Format.FORWARDREF))
        except Exception:
            pass
    try:
        return dict(inspect.get_annotations(obj))
    except Exception:
        return {}


def safe_get_type_hints(obj: Any) -> dict[str, Any]:
    """Resolve type hints per-field so one unresolvable forward-ref never drops sibling hints."""
    try:
        return get_type_hints(obj)
    except Exception:
        pass

    hints: dict[str, Any] = {}
    if inspect.isclass(obj):
        for base in reversed(obj.__mro__):
            if base is object:
                continue
            mod = sys.modules.get(getattr(base, "__module__", ""))
            base_globals = vars(mod) if mod is not None else {}
            raw_anns = _get_raw_annotations(base)
            for name, ann in raw_anns.items():
                try:
                    hints[name] = _evaluate_annotation(ann, base_globals)
                except Exception:
                    try:
                        hints[name] = _evaluate_annotation(ann, base_globals, dict(vars(base)))
                    except Exception:
                        continue
        return hints

    func_globals = getattr(obj, "__globals__", None)
    if func_globals is None:
        mod = sys.modules.get(getattr(obj, "__module__", ""))
        func_globals = vars(mod) if mod is not None else {}
    raw_anns = _get_raw_annotations(obj)
    for name, ann in raw_anns.items():
        try:
            hints[name] = _evaluate_annotation(ann, func_globals)
        except Exception:
            continue
    return hints


def safe_signature(func: Any) -> inspect.Signature:
    """``inspect.signature``, without failing on an annotation imported only under ``TYPE_CHECKING``.

    Python 3.14 evaluates annotations when they are read, so there a plain ``inspect.signature`` raises
    NameError for such a name. Here it comes back as a ``ForwardRef``.
    """
    if _annotationlib is not None:
        return inspect.signature(func, annotation_format=_annotationlib.Format.FORWARDREF)
    return inspect.signature(func)


def create_params_class(create: Callable[..., Any], module_name: Any) -> type | None:
    """The dataclass of the model's own module that ``create``'s first positional parameter is annotated with."""
    positional = (inspect.Parameter.POSITIONAL_ONLY, inspect.Parameter.POSITIONAL_OR_KEYWORD)
    first = next(iter(safe_signature(create).parameters.values()), None)
    if first is None or first.kind not in positional:
        return None
    annotation = safe_get_type_hints(create).get(first.name)
    if isinstance(annotation, type) and is_dataclass(annotation) and annotation.__module__ == module_name:
        return annotation
    return None


def public_fields(cls: Any) -> list[Field[Any]]:
    """The fields of a params class that are parameters: a leading underscore keeps one private to the class."""
    return [f for f in fields(cls) if not f.name.startswith("_")]


def has_default(f: Field[Any]) -> bool:
    """Whether a field may be left out when its class is built."""
    return f.default is not MISSING or f.default_factory is not MISSING


def field_hint(cls: type, name: str, hints: dict[str, Any] | None = None) -> Any:
    """Return the resolved type hint for ``cls``'s field ``name``, or its raw ``Field.type``."""
    resolved = hints if hints is not None else safe_get_type_hints(cls)
    if name in resolved:
        return resolved[name]
    for f in fields(cls):
        if f.name == name:
            return f.type
    return Any


def walk_field_path(cls: type, path: str) -> list[tuple[Any, bool]]:
    """The type of each field along a dotted ``path`` from ``cls``, and whether that field may be None.

    Raises ValueError naming the step that does not exist or is not a group.
    """
    steps: list[tuple[Any, bool]] = []
    current: Any = cls
    segments = path.split(".")
    for i, segment in enumerate(segments):
        if not (isinstance(current, type) and is_dataclass(current)):
            raise ValueError(f"{'.'.join(segments[:i])} is not a group, so {path!r} cannot reach into it")
        names = [f.name for f in public_fields(current)]
        if segment not in names:
            raise ValueError(f"{current.__name__} has no field {segment!r} (fields: {', '.join(names) or 'none'})")
        steps.append(unwrap_optional(field_hint(current, segment)))
        current = steps[-1][0]
    return steps
