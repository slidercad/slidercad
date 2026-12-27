# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""``group(bind=...)``: keep a nested field equal to a value of the class that declares the group.

A class with a bound group gets a ``__post_init__`` that copies each source into its target
whenever an instance is built: ``Params()``, ``Params(profile=...)``, ``dataclasses.replace()``
and SliderCAD's own construction all run it, so a model sees the same values in the app and in
a script. Building the first instance also gives the class a ``__setattr__`` that binds again
when a source or a bound group is assigned (``params.profile = other``, ``params.lug = Lug()``).

Only assignments on the declaring instance are seen: changing a field inside a source group
(``params.mount.style = "proud"``) binds nothing until the next assignment that does.
"""

from __future__ import annotations

import functools
import threading
import weakref
from dataclasses import Field, dataclass, fields, is_dataclass, replace
from typing import Any

from ._typing import field_hint, safe_get_type_hints, unwrap_optional, walk_field_path

_MISSING: Any = object()


@dataclass(frozen=True)
class _Plan:
    """What binding an instance of one class takes, worked out once."""

    binds: dict[str, dict[str, str]]  # bound group -> {target: source path}
    triggers: frozenset[str]  # the fields whose assignment can change a bound value
    max_passes: int


# The classes that have been checked and given their hooks.
_plans: weakref.WeakKeyDictionary[type, _Plan] = weakref.WeakKeyDictionary()


class _Paused(threading.local):
    """The ids of instances whose assignments do not bind now: being built, or being bound already.

    Kept here rather than on the instance, which may have slots and whose attributes are the author's.
    """

    def __init__(self) -> None:
        self.ids: set[int] = set()


_paused = _Paused()


class _BindingField(Field):
    """A dataclass field that, once named, gives its owning class the binding ``__post_init__``.

    ``__set_name__`` runs when the class body is created, before ``@dataclass`` reads it, so the
    generated ``__init__`` calls the hook like any ``__post_init__`` the author wrote.
    """

    __slots__ = ()

    def __set_name__(self, owner: type, name: str) -> None:
        own = owner.__dict__.get("__post_init__")
        if hasattr(own, "_after_binding"):
            return  # another bound group of this class installed it already
        inherited = next(
            (k.__dict__["__post_init__"] for k in owner.__mro__[1:] if "__post_init__" in k.__dict__), None
        )
        # An inherited hook would bind the same fields again, so only what it runs afterwards is kept.
        after = own or getattr(inherited, "_after_binding", inherited)

        def __post_init__(self: Any, *init_vars: Any) -> None:
            _prepare(type(self))
            _apply(self, rebuild=True)
            _paused.ids.discard(id(self))  # what the author's own hook assigns binds again
            if after is not None:
                after(self, *init_vars)

        __post_init__._after_binding = after  # type: ignore[attr-defined]
        owner.__post_init__ = __post_init__  # type: ignore[attr-defined]


def binding_field(f: Field) -> Field:
    """``f``, made to apply its owner's bindings. ``_BindingField`` adds no state, so this is safe."""
    f.__class__ = _BindingField
    return f


def _prepare(cls: type) -> None:
    """Check ``cls``'s bindings and install its hooks, the first time an instance of it is built."""
    if cls in _plans:
        return
    validate_bindings(cls)
    if not cls.__dataclass_params__.frozen:  # type: ignore[attr-defined]
        _install_hooks(cls)
    binds = {f.name: f.metadata["bind"] for f in fields(cls) if f.metadata.get("bind")}
    sources = [source for bind in binds.values() for source in bind.values()]
    # Each pass settles at least one more link of a chain, so there are never more passes than bindings.
    triggers = frozenset(binds) | {source.split(".")[0] for source in sources}
    _plans[cls] = _Plan(binds, triggers, max_passes=len(sources))


def _install_hooks(cls: type) -> None:
    """Make assignment on ``cls``'s instances bind again, except while ``__init__`` is still filling them in.

    This cannot happen when the class body is created: ``@dataclass(frozen=True)`` refuses a class
    that has a ``__setattr__``, and ``@dataclass`` writes ``__init__`` later. A hook inherited from a
    base class already covers ``cls``.
    """
    init, setattr_ = cls.__init__, cls.__setattr__  # type: ignore[misc]

    if not hasattr(init, "_pauses_binding"):

        @functools.wraps(init)
        def __init__(self: Any, /, *args: Any, **kwargs: Any) -> None:
            _paused.ids.add(id(self))
            try:
                init(self, *args, **kwargs)
            finally:
                _paused.ids.discard(id(self))

        __init__._pauses_binding = True  # type: ignore[attr-defined]
        cls.__init__ = __init__  # type: ignore[misc]

    if not hasattr(setattr_, "_binds_again"):

        @functools.wraps(setattr_)
        def __setattr__(self: Any, name: str, value: Any, /) -> None:
            setattr_(self, name, value)
            _reapply_for(self, name)

        __setattr__._binds_again = True  # type: ignore[attr-defined]
        cls.__setattr__ = __setattr__  # type: ignore[method-assign, assignment]


def _reapply_for(instance: Any, name: str) -> None:
    """Bind ``instance`` again after its attribute ``name`` was assigned, if a binding involves it."""
    # No plan yet: a subclass whose first instance is still being built, which binds when it is done.
    plan = _plans.get(type(instance))
    if plan is None or name not in plan.triggers or id(instance) in _paused.ids:
        return
    _paused.ids.add(id(instance))
    try:
        _apply(instance)
    finally:
        _paused.ids.discard(id(instance))


def _apply(instance: Any, *, rebuild: bool = False) -> None:
    """Set every bound field of ``instance`` from its source.

    ``replace()`` rebuilds the nested group, which runs its own ``__post_init__``, so a group's
    bindings read what its parent has just bound into it. A disabled (None) group is skipped, and so
    is anything not set yet, as when an instance is being copied. Passes repeat until nothing changes,
    so that a group can bind to a sibling that is itself bound, whichever is declared first.

    A group that already holds its sources' values is left alone, unless ``rebuild`` asks for a
    copy of each: a new instance does not share a bound group with whoever passed it in.
    """
    plan = _plans[type(instance)]
    for _ in range(plan.max_passes):
        changed = False
        for name, bind in plan.binds.items():
            child = getattr(instance, name, _MISSING)
            if child is None or child is _MISSING:
                continue
            values = {target: _read_path(instance, source) for target, source in bind.items()}
            values = {target: value for target, value in values.items() if value is not _MISSING}
            if rebuild or any(getattr(child, target, _MISSING) is not value for target, value in values.items()):
                # object.__setattr__ so a frozen params class binds too.
                object.__setattr__(instance, name, replace(child, **values))
                changed = True
        if not changed:
            return
        rebuild = False


def _read_path(obj: Any, path: str) -> Any:
    """The value at a dotted ``path``: None inside a disabled group, ``_MISSING`` where nothing is set yet."""
    for seg in path.split("."):
        if obj is None or obj is _MISSING:
            return obj
        obj = getattr(obj, seg, _MISSING)
    return obj


def validate_bindings(cls: type) -> None:
    """Raise ValueError for a ``bind=`` in ``cls`` or its nested groups that cannot work.

    A source must exist on the class that declares the group, and fit its target: the same
    type, and nullable only when the target is. Building the first instance of a class runs this;
    SliderCAD also runs it when a model loads, to report the problem before any build.
    """
    _validate(cls, set())


def _validate(cls: type, seen: set[type]) -> None:
    if cls in seen:
        return
    seen.add(cls)
    hints = safe_get_type_hints(cls)
    for f in fields(cls):
        child, _ = unwrap_optional(hints.get(f.name, f.type))
        if not (isinstance(child, type) and is_dataclass(child)):
            continue
        child_hints = safe_get_type_hints(child)
        for target, source in (f.metadata.get("bind") or {}).items():
            where = f"{cls.__name__}.{f.name}: bind {target!r} to {source!r}"
            try:
                steps = walk_field_path(cls, source)
            except ValueError as err:
                raise ValueError(f"{where}: {err}") from None
            src_type, src_nullable = steps[-1][0], any(nullable for _, nullable in steps)
            tgt_type, tgt_nullable = unwrap_optional(field_hint(child, target, child_hints))
            if src_nullable and not tgt_nullable:
                raise ValueError(f"{where}: the source can be None but {child.__name__}.{target} cannot")
            if src_type != tgt_type:
                raise ValueError(f"{where}: the source is {_type_name(src_type)}, the target {_type_name(tgt_type)}")
        _validate(child, seen)


def _type_name(tp: Any) -> str:
    return getattr(tp, "__name__", None) or repr(tp)
