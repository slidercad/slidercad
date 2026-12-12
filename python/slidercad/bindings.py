# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""``group(bind=...)``: keep a nested field equal to a value of the class that declares the group.

A class with a bound group gets a ``__post_init__`` that copies each source into its target
whenever an instance is built: ``Params()``, ``Params(profile=...)``, ``dataclasses.replace()``
and SliderCAD's own construction all run it, so a model sees the same values in the app and in
a script. Assigning a source afterwards (``params.profile = other``) does not re-bind; build a
new instance with ``replace()`` instead.
"""

from __future__ import annotations

import types
import weakref
from dataclasses import Field, fields, is_dataclass, replace
from typing import Any, Union, get_args, get_origin, get_type_hints

_checked: weakref.WeakSet[type] = weakref.WeakSet()


class _BindingField(Field):
    """A dataclass field that, once named, gives its owning class the binding ``__post_init__``.

    ``__set_name__`` runs when the class body is created, before ``@dataclass`` reads it, so the
    generated ``__init__`` calls the hook like any ``__post_init__`` the author wrote.
    """

    __slots__ = ()

    def __set_name__(self, owner: type, name: str) -> None:
        own = owner.__dict__.get("__post_init__")
        if getattr(own, "_applies_bindings", False):
            return  # another bound group of this class installed it already
        inherited = next(
            (k.__dict__["__post_init__"] for k in owner.__mro__[1:] if "__post_init__" in k.__dict__), None
        )
        after = own or inherited

        def __post_init__(self: Any) -> None:
            _apply(self)
            if after is not None:
                after(self)

        __post_init__._applies_bindings = True  # type: ignore[attr-defined]
        owner.__post_init__ = __post_init__  # type: ignore[attr-defined]


def binding_field(f: Field) -> Field:
    """``f``, made to apply its owner's bindings. ``_BindingField`` adds no state, so this is safe."""
    f.__class__ = _BindingField
    return f


def _apply(instance: Any) -> None:
    """Set every bound field of ``instance`` from its source.

    ``replace()`` rebuilds the nested group, which runs its own ``__post_init__``, so a group's
    bindings read what its parent has just bound into it. A disabled (None) group is skipped.
    """
    cls = type(instance)
    if cls not in _checked:
        validate_bindings(cls)
        _checked.add(cls)
    for f in fields(instance):
        bind = f.metadata.get("bind")
        child = getattr(instance, f.name)
        if bind and child is not None:
            values = {target: _read_path(instance, source) for target, source in bind.items()}
            # object.__setattr__ so a frozen params class binds too.
            object.__setattr__(instance, f.name, replace(child, **values))


def _read_path(obj: Any, path: str) -> Any:
    for seg in path.split("."):
        if obj is None:
            return None
        obj = getattr(obj, seg)
    return obj


def validate_bindings(cls: type) -> None:
    """Raise ValueError for a ``bind=`` in ``cls`` or its nested groups that cannot work.

    A source must exist on the class that declares the group, and fit its target: the same
    type, and nullable only when the target is. Building an instance runs this once per class;
    SliderCAD also runs it when a model loads, to report the problem before any build.
    """
    _validate(cls, set())


def _validate(cls: type, seen: set[type]) -> None:
    if cls in seen:
        return
    seen.add(cls)
    hints = type_hints(cls)
    for f in fields(cls):
        child, _ = unwrap_optional(hints.get(f.name, f.type))
        if not (isinstance(child, type) and is_dataclass(child)):
            continue
        child_hints = type_hints(child)
        for target, source in (f.metadata.get("bind") or {}).items():
            where = f"{cls.__name__}.{f.name}: bind {target!r} to {source!r}"
            try:
                src_type, src_nullable = _source_type(cls, source)
            except ValueError as err:
                raise ValueError(f"{where}: {err}") from None
            tgt_type, tgt_nullable = unwrap_optional(child_hints[target])
            if src_nullable and not tgt_nullable:
                raise ValueError(f"{where}: the source can be None but {child.__name__}.{target} cannot")
            if src_type != tgt_type:
                raise ValueError(f"{where}: the source is {_type_name(src_type)}, the target {_type_name(tgt_type)}")
        _validate(child, seen)


def _source_type(owner: type, path: str) -> tuple[Any, bool]:
    """The type a ``bind=`` source path reaches from ``owner``, and whether it may be None."""
    current: Any = owner
    nullable = False
    walked: list[str] = []
    for seg in path.split("."):
        if not (isinstance(current, type) and is_dataclass(current)):
            raise ValueError(f"{'.'.join(walked)} is not a group, so {path!r} cannot reach into it")
        names = [f.name for f in fields(current) if not f.name.startswith("_")]
        if seg not in names:
            raise ValueError(f"{current.__name__} has no field {seg!r} (fields: {', '.join(names) or 'none'})")
        current, seg_nullable = unwrap_optional(type_hints(current)[seg])
        nullable = nullable or seg_nullable
        walked.append(seg)
    return current, nullable


def type_hints(cls: type) -> dict[str, Any]:
    """``cls``'s resolved field annotations, or the raw ones when a name cannot be resolved."""
    try:
        return get_type_hints(cls)
    except Exception:
        return {f.name: f.type for f in fields(cls)}


def unwrap_optional(tp: Any) -> tuple[Any, bool]:
    """``(T, True)`` for ``T | None``, else ``(tp, False)``."""
    if get_origin(tp) in (Union, types.UnionType):
        args = get_args(tp)
        non_none = [a for a in args if a is not type(None)]
        if len(non_none) == 1 and len(args) == 2:
            return non_none[0], True
    return tp, False


def _type_name(tp: Any) -> str:
    return getattr(tp, "__name__", None) or repr(tp)
