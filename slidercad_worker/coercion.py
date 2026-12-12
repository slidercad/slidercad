"""Convert JSON parameter values from the UI into the Python types a model declares."""

from __future__ import annotations

import dataclasses
import enum
import inspect
import json
from typing import Any, Literal, get_args, get_origin

from slidercad.resolve import apply_bindings

from . import schema


def _coerce_union_value(
    val: Any,
    union_args: tuple[Any, ...],
    is_nullable: bool,
    default_val: Any,
) -> Any:
    has_bool = bool in union_args
    has_int = int in union_args
    has_float = float in union_args
    has_str = str in union_args

    if isinstance(val, bool):
        if has_bool:
            return val
    elif isinstance(val, int):
        if has_int:
            return val
        if has_float:
            return float(val)
    elif isinstance(val, float):
        if has_float:
            return val
        if has_int:
            return round(val)
    elif isinstance(val, str):
        stripped = val.strip()
        if stripped == "":
            if not has_str:
                return None if (is_nullable or default_val is None) else default_val
            return ""
        if has_str:
            return val
    elif isinstance(val, dict):
        for member in union_args:
            if dataclasses.is_dataclass(member):
                return instantiate_dataclass(member, val)
    elif isinstance(val, (list, tuple)):
        for member in union_args:
            m_origin = get_origin(member)
            if m_origin in (list, tuple) or member in (list, tuple):
                return coerce_value(val, member, default_val)

    for member in union_args:
        if inspect.isclass(member) and issubclass(member, enum.Enum):
            for enum_member in member:
                if enum_member.value == val or str(enum_member.value) == str(val) or enum_member.name == str(val):
                    return enum_member
        elif get_origin(member) is Literal:
            for choice in get_args(member):
                if choice == val or str(choice) == str(val):
                    return choice

    if isinstance(val, str) and not has_str:
        stripped = val.strip()
        if has_bool and stripped.lower() in ("true", "false", "1", "0", "on", "off", "yes", "no"):
            return stripped.lower() in ("true", "1", "on", "yes")
        if has_int:
            try:
                return int(stripped)
            except ValueError:
                if not has_float:
                    try:
                        return round(float(stripped))
                    except ValueError:
                        pass
        if has_float:
            try:
                return float(stripped)
            except ValueError:
                pass
        for member in union_args:
            m_origin = get_origin(member)
            if m_origin in (list, tuple) or member in (list, tuple):
                return coerce_value(val, member, default_val)

    if has_str:
        return str(val)
    return None if is_nullable else default_val


def coerce_value(val: Any, target_type: Any, default_val: Any) -> Any:
    """Convert one JSON value to `target_type`, falling back to `default_val` when it cannot be.

    The UI sends what a slider or text box holds; this is where "3" becomes 3 for an int field,
    a list becomes a tuple for a tuple field, and an Enum value or name becomes the member.
    """
    unwrapped, is_nullable = schema.unwrap_optional(target_type)
    if val is None:
        return None if is_nullable else default_val

    if schema.is_union_type(unwrapped):
        return _coerce_union_value(val, get_args(unwrapped), is_nullable, default_val)

    if dataclasses.is_dataclass(unwrapped) or dataclasses.is_dataclass(default_val):
        cls = unwrapped if dataclasses.is_dataclass(unwrapped) else type(default_val)
        if isinstance(val, dict):
            return instantiate_dataclass(cls, val, default_val)
        return default_val if default_val is not None else cls()

    if inspect.isclass(unwrapped) and issubclass(unwrapped, enum.Enum):
        for member in unwrapped:
            if member.value == val or str(member.value) == str(val) or member.name == str(val):
                return member
        return unwrapped(val)

    origin = get_origin(unwrapped)
    if origin is Literal:
        choices = get_args(unwrapped)
        for c in choices:
            if c == val or str(c) == str(val):
                return c
        return default_val

    seq_type = origin if origin in (list, tuple) else (unwrapped if unwrapped in (list, tuple) else None)
    if seq_type is not None:
        if isinstance(val, str):
            stripped = val.strip()
            if stripped == "":
                return None if (is_nullable or default_val is None) else default_val
            try:
                parsed = json.loads(stripped)
                if isinstance(parsed, list):
                    val = parsed
                else:
                    val = [parsed]
            except Exception:
                val = [part.strip() for part in stripped.strip("[]()").split(",") if part.strip()]
        if isinstance(val, (list, tuple)):
            elem_args = get_args(unwrapped) if origin in (list, tuple) else ()
            if seq_type is tuple and elem_args and not (len(elem_args) == 2 and elem_args[1] is Ellipsis):
                coerced_items = [
                    coerce_value(item, elem_args[i] if i < len(elem_args) else Any, None) for i, item in enumerate(val)
                ]
                return tuple(coerced_items)
            elem_type = elem_args[0] if elem_args else Any
            coerced_items = [coerce_value(item, elem_type, None) if elem_type is not Any else item for item in val]
            return tuple(coerced_items) if seq_type is tuple else coerced_items
        return None if is_nullable else default_val

    if unwrapped is bool or isinstance(default_val, bool):
        if isinstance(val, bool):
            return val
        if isinstance(val, str):
            stripped = val.strip()
            if stripped == "":
                return None if (is_nullable or default_val is None) else default_val
            return stripped.lower() in ("true", "1", "on", "yes")
        return bool(val)

    if unwrapped is int or (isinstance(default_val, int) and not isinstance(default_val, bool)):
        if val == "":
            return None if (is_nullable or default_val is None) else default_val
        return round(float(val))

    if unwrapped is float or isinstance(default_val, float):
        if val == "":
            return None if (is_nullable or default_val is None) else default_val
        return float(val)

    return str(val)


def build_params(cls: type, values: dict[str, Any]) -> Any:
    """A model's Params instance from the UI's values, with its ``bind=`` targets set.

    The UI sends a bound field's unbound default, since it never shows one; binding here is
    what makes the model see the same values it gets from ``params_for()`` outside the app.
    """
    return apply_bindings(instantiate_dataclass(cls, values))


def instantiate_dataclass(cls: type, overrides: dict[str, Any], base: Any = None) -> Any:
    """Instantiate a dataclass safely, filtering unknown keys and coercing types.

    Fields `overrides` leaves out keep their default. A spec has none, so they come from `base`,
    an instance of the class such as the spec preset a model's group was designed around.
    """
    hints = schema.safe_get_type_hints(cls)
    if isinstance(base, cls):
        default_instance = base
    else:
        try:
            default_instance = cls()
        except TypeError:  # a spec: no field has a default
            default_instance = None
    valid_fields = {f.name: f for f in dataclasses.fields(cls)}
    kwargs: dict[str, Any] = {}
    missing: list[str] = []

    for name, f in valid_fields.items():
        default_val = getattr(default_instance, name) if default_instance is not None else None
        if name in overrides:
            kwargs[name] = coerce_value(overrides[name], hints.get(name, f.type), default_val)
        elif (
            default_instance is not None
            and f.default is dataclasses.MISSING
            and f.default_factory is dataclasses.MISSING
        ):
            kwargs[name] = default_val
        elif f.default is dataclasses.MISSING and f.default_factory is dataclasses.MISSING:
            missing.append(name)

    if missing:
        raise ValueError(f"{cls.__name__} needs a value for: {', '.join(missing)}")
    return cls(**kwargs)
