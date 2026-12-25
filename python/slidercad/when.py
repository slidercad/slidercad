# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Validation for ``when=`` conditional-visibility rules on parameter fields and groups."""

from __future__ import annotations

import enum
from collections.abc import Callable, Sequence
from dataclasses import is_dataclass
from typing import Any, Literal, get_args, get_origin

from ._typing import (
    field_hint,
    is_union_type,
    public_fields,
    safe_get_type_hints,
    unwrap_optional,
    walk_field_path,
)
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
    for f in public_fields(group_cls):
        field_path = f"{group_path}.{f.name}" if group_path else f.name
        raw_when = f.metadata.get("when")
        if isinstance(raw_when, dict):  # a function is checked when SliderCAD calls it
            when_map = check_when_shape(raw_when)
            for key, expected in when_map.items():
                where = f"{root_cls.__name__}.{field_path}: when {key!r}"
                try:
                    target_type, target_nullable = _resolve_target(root_cls, group_cls, field_path, key)
                    items = expected if isinstance(expected, list) else [expected]
                    for val in items:
                        _check_expected_value(target_type, target_nullable, val)
                except (TypeError, ValueError) as err:
                    raise ValueError(f"{where}: {err}") from None

        child, _ = unwrap_optional(hints.get(f.name, f.type))
        if isinstance(child, type) and is_dataclass(child) and child not in ancestors:
            _validate_group(root_cls, child, field_path, ancestors | {child})


def _resolve_target(root_cls: type, group_cls: type, field_path: str, key: str) -> tuple[Any, bool]:
    """The type of the field that ``key`` names in a rule on ``field_path``, and whether it may be None."""
    if "." in key:
        target = walk_field_path(root_cls, key)[-1]
        if key == field_path:
            raise ValueError("a field cannot depend on itself")
        return target

    group_names = [f.name for f in public_fields(group_cls)]
    if key in group_names:
        if key == field_path.rpartition(".")[2]:
            raise ValueError("a field cannot depend on itself")
        return unwrap_optional(field_hint(group_cls, key))

    if group_cls is not root_cls:
        root_names = [f.name for f in public_fields(root_cls)]
        if key in root_names:
            return unwrap_optional(field_hint(root_cls, key))
        valid = f"{group_cls.__name__} fields: {', '.join(group_names) or 'none'}; {root_cls.__name__} fields: {', '.join(root_names) or 'none'}"
    else:
        valid = f"fields: {', '.join(group_names) or 'none'}"

    raise ValueError(f"{group_cls.__name__} has no field {key!r} ({valid})")


def _check_expected_value(target_type: Any, target_nullable: bool, val: Any) -> None:
    """Raise ValueError if a field of ``target_type`` can never equal ``val``."""
    if target_type is Any or isinstance(target_type, str):
        return

    if get_origin(target_type) is Literal:
        choices = get_args(target_type)
        if val is None and (target_nullable or None in choices):
            return
        if val is None:
            raise ValueError(f"cannot compare against None (valid choices: {_listed(choices)})")
        _check_choice(val, choices)
        return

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
        if not isinstance(val, target_type):
            _check_choice(val, [member.value for member in target_type])
        return

    if isinstance(target_type, type) and is_dataclass(target_type):
        raise ValueError(
            f"target is a parameter group and can only be compared against None (when optional), got {val!r}"
        )

    if target_type in (bool, int, float, str):
        fits = isinstance(val, (int, float) if target_type is float else target_type)
        if not fits or (isinstance(val, bool) and target_type is not bool):  # a bool is an int in Python
            raise ValueError(f"expected {target_type.__name__}, got {type(val).__name__} ({val!r})")


def _check_choice(val: Any, choices: Sequence[Any]) -> None:
    if not any(val == choice and type(val) is type(choice) for choice in choices):
        raise ValueError(f"invalid choice {val!r} (valid choices: {_listed(choices)})")


def _listed(choices: Sequence[Any]) -> str:
    return ", ".join(repr(choice) for choice in choices)
