# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Validation for ``when=`` conditional-visibility rules on parameter fields and groups."""

from __future__ import annotations

import enum
from collections.abc import Callable
from dataclasses import fields, is_dataclass
from typing import Any, Literal, get_args, get_origin

from ._typing import field_hint, is_union_type, safe_get_type_hints, unwrap_optional
from .dynamic import check_function, is_dynamic


def check_when_shape(when: Any) -> dict[str, Any] | Callable[..., Any]:
    """Validate ``when=`` at field-definition time: a function must take the params, a dict is checked in full."""
    if is_dynamic(when):
        return check_function(when, "when", 1)
    if not isinstance(when, dict):
        raise TypeError(f'when= must be a dict of {{"field": value}}, got {when!r}')
    if not when:
        raise ValueError("when= must not be empty")

    normalized: dict[str, Any] = {}
    for key, expected in when.items():
        if not isinstance(key, str) or not key:
            raise ValueError(f"when= keys must be non-empty field paths, got {key!r}")
        segments = key.split(".")
        if not all(seg.isidentifier() for seg in segments):
            raise ValueError(f"when= key {key!r} must be a field name or dotted field path")

        if isinstance(expected, (dict, set)):
            raise TypeError(f"when[{key!r}] must be a scalar or non-empty list/tuple of scalars, got {expected!r}")
        if isinstance(expected, (list, tuple)):
            if len(expected) == 0:
                raise ValueError(f"when[{key!r}] list must not be empty")
            for item in expected:
                if isinstance(item, (list, tuple, dict, set)):
                    raise TypeError(f"when[{key!r}] list items must be scalars, got {item!r}")
            normalized[key] = list(expected)
        else:
            normalized[key] = expected

    return normalized


def validate_when(cls: type) -> None:
    """Raise ValueError for any ``when=`` rule in ``cls`` or its nested groups that cannot match.

    Dotted keys resolve from ``cls``; bare keys resolve in the declaring group first, then fall
    back to ``cls``. Verifies that every target exists, is not the field itself, and that each
    expected value is compatible with the target's type, ``Literal``/``Enum`` choices, and
    nullability.
    """
    _validate_group(cls, cls, "", frozenset({cls}))


def _validate_group(
    root_cls: type,
    group_cls: type,
    group_path: str,
    ancestors: frozenset[type],
) -> None:
    hints = safe_get_type_hints(group_cls)
    for f in fields(group_cls):
        if f.name.startswith("_"):
            continue
        field_path = f"{group_path}.{f.name}" if group_path else f.name
        raw_when = f.metadata.get("when")
        if isinstance(raw_when, dict):  # a function is checked when SliderCAD calls it
            when_map = check_when_shape(raw_when)
            for key, expected in when_map.items():
                where = f"{root_cls.__name__}.{field_path}: when {key!r}"
                try:
                    target_type, target_nullable = _resolve_target(root_cls, group_cls, group_path, f.name, key)
                    items = expected if isinstance(expected, list) else [expected]
                    for val in items:
                        _check_expected_value(target_type, target_nullable, val)
                except (TypeError, ValueError) as err:
                    raise ValueError(f"{where}: {err}") from None

        child, _ = unwrap_optional(hints.get(f.name, f.type))
        if isinstance(child, type) and is_dataclass(child) and child not in ancestors:
            _validate_group(root_cls, child, field_path, ancestors | {child})


def _public_field_names(cls: type) -> list[str]:
    return [f.name for f in fields(cls) if not f.name.startswith("_")]


def _resolve_target(
    root_cls: type,
    group_cls: type,
    group_path: str,
    declaring_field: str,
    key: str,
) -> tuple[Any, bool]:
    field_path = f"{group_path}.{declaring_field}" if group_path else declaring_field
    if "." in key:
        current: Any = root_cls
        last_nullable = False
        walked: list[str] = []
        for seg in key.split("."):
            if not (isinstance(current, type) and is_dataclass(current)):
                raise ValueError(f"{'.'.join(walked)} is not a group, so {key!r} cannot reach into it")
            names = _public_field_names(current)
            if seg not in names:
                raise ValueError(f"{current.__name__} has no field {seg!r} (fields: {', '.join(names) or 'none'})")
            current, last_nullable = unwrap_optional(field_hint(current, seg))
            walked.append(seg)
        if key == field_path:
            raise ValueError("a field cannot depend on itself")
        return current, last_nullable

    group_names = _public_field_names(group_cls)
    if key in group_names:
        if key == declaring_field:
            raise ValueError("a field cannot depend on itself")
        return unwrap_optional(field_hint(group_cls, key))

    if group_cls is not root_cls:
        root_names = _public_field_names(root_cls)
        if key in root_names:
            return unwrap_optional(field_hint(root_cls, key))
        valid = f"{group_cls.__name__} fields: {', '.join(group_names) or 'none'}; {root_cls.__name__} fields: {', '.join(root_names) or 'none'}"
    else:
        valid = f"fields: {', '.join(group_names) or 'none'}"

    raise ValueError(f"{group_cls.__name__} has no field {key!r} ({valid})")


def _check_expected_value(target_type: Any, target_nullable: bool, val: Any) -> None:
    if target_type is Any or isinstance(target_type, str):
        return

    origin = get_origin(target_type)
    if origin is Literal:
        choices = get_args(target_type)
        if val is None:
            if target_nullable or any(c is None for c in choices):
                return
            raise ValueError(f"cannot compare against None (valid choices: {', '.join(repr(c) for c in choices)})")
        if any(val == c and type(val) is type(c) for c in choices):
            return
        raise ValueError(f"invalid choice {val!r} (valid choices: {', '.join(repr(c) for c in choices)})")

    if val is None:
        if target_nullable:
            return
        raise ValueError("cannot compare against None because the target field is not optional")

    if is_union_type(target_type):
        for member in get_args(target_type):
            try:
                _check_expected_value(member, False, val)
                return
            except ValueError:
                continue
        raise ValueError(f"value {val!r} does not match {target_type!r}")

    if isinstance(target_type, type) and issubclass(target_type, enum.Enum):
        if isinstance(val, target_type):
            return
        choices = [m.value for m in target_type]
        if not isinstance(val, enum.Enum) and any(val == c and type(val) is type(c) for c in choices):
            return
        raise ValueError(f"invalid choice {val!r} (valid choices: {', '.join(repr(c) for c in choices)})")

    if isinstance(target_type, type) and is_dataclass(target_type):
        raise ValueError(
            f"target is a parameter group and can only be compared against None (when optional), got {val!r}"
        )

    if target_type is bool:
        if not isinstance(val, bool):
            raise ValueError(f"expected bool, got {type(val).__name__} ({val!r})")
    elif target_type is int:
        if isinstance(val, bool) or not isinstance(val, int):
            raise ValueError(f"expected int, got {type(val).__name__} ({val!r})")
    elif target_type is float:
        if isinstance(val, bool) or not isinstance(val, (int, float)):
            raise ValueError(f"expected float, got {type(val).__name__} ({val!r})")
    elif target_type is str and not isinstance(val, str):
        raise ValueError(f"expected str, got {type(val).__name__} ({val!r})")
