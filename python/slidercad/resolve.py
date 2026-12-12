# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Build a Params instance the way SliderCAD does: project presets, then ``bind=`` values.

``params_for()`` is for a model's ``__main__`` block and other standalone runs. SliderCAD's
worker applies the same ``apply_bindings()`` to the values it receives, so a model builds the
same geometry in both. Standalone runs cannot see presets saved in the app's user scope.
"""

from __future__ import annotations

import inspect
import types
from dataclasses import fields, is_dataclass, replace
from pathlib import Path
from typing import Any, TypeVar, Union, get_args, get_origin, get_type_hints

from .params import (
    _apply_group_overrides,
    _coerce_to_hint,
    _load_component_preset_params,
    _read_preset_entries,
    build_spec_instance,
    is_spec,
    spec_preset_params,
)

T = TypeVar("T")


def _type_hints(cls: type) -> dict[str, Any]:
    try:
        return get_type_hints(cls)
    except Exception:
        return {f.name: f.type for f in fields(cls)}


def _unwrap(tp: Any) -> tuple[Any, bool]:
    """``(T, True)`` for ``T | None``, else ``(tp, False)``."""
    if get_origin(tp) in (Union, types.UnionType):
        args = get_args(tp)
        non_none = [a for a in args if a is not type(None)]
        if len(non_none) == 1 and len(args) == 2:
            return non_none[0], True
    return tp, False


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
        current, seg_nullable = _unwrap(_type_hints(current)[seg])
        nullable = nullable or seg_nullable
        walked.append(seg)
    return current, nullable


def validate_bindings(cls: type) -> None:
    """Raise ValueError for a ``bind=`` in ``cls`` or its nested groups that cannot work.

    A source must exist on the class that declares the group, and fit its target: the same
    type, and nullable only when the target is.
    """
    _validate(cls, set())


def _validate(cls: type, seen: set[type]) -> None:
    if cls in seen:
        return
    seen.add(cls)
    hints = _type_hints(cls)
    for f in fields(cls):
        child, _ = _unwrap(hints.get(f.name, f.type))
        if not (isinstance(child, type) and is_dataclass(child)):
            continue
        child_hints = _type_hints(child)
        for target, source in (f.metadata.get("bind") or {}).items():
            where = f"{cls.__name__}.{f.name}: bind {target!r} to {source!r}"
            try:
                src_type, src_nullable = _source_type(cls, source)
            except ValueError as err:
                raise ValueError(f"{where}: {err}") from None
            tgt_type, tgt_nullable = _unwrap(child_hints[target])
            if src_nullable and not tgt_nullable:
                raise ValueError(f"{where}: the source can be None but {child.__name__}.{target} cannot")
            if src_type != tgt_type:
                raise ValueError(f"{where}: the source is {_type_name(src_type)}, the target {_type_name(tgt_type)}")
        _validate(child, seen)


def _type_name(tp: Any) -> str:
    return getattr(tp, "__name__", None) or repr(tp)


def apply_bindings(instance: T) -> T:
    """A copy of ``instance`` with every ``bind=`` target set from its source, outer groups first.

    Outer first means a group's own bindings read values its parent has just bound into it.
    A disabled (None) group is left alone.
    """
    if not is_dataclass(instance) or isinstance(instance, type):
        return instance
    updates: dict[str, Any] = {}
    for f in fields(instance):
        child = getattr(instance, f.name)
        if not is_dataclass(child) or isinstance(child, type):
            continue
        bind = f.metadata.get("bind") or {}
        bound = replace(child, **{t: _read_path(instance, s) for t, s in bind.items()}) if bind else child
        bound = apply_bindings(bound)
        if bound is not child:
            updates[f.name] = bound
    return replace(instance, **updates) if updates else instance


def _read_path(obj: Any, path: str) -> Any:
    for seg in path.split("."):
        if obj is None:
            return None
        obj = getattr(obj, seg)
    return obj


def params_for(cls: type[T], preset: str | None = None, **overrides: Any) -> T:
    """Build ``cls`` as SliderCAD does: ``preset`` from its presets.json, then ``overrides``, then bindings.

    Use it in a model's ``__main__`` block. A plain ``cls()`` skips presets, and leaves every
    ``bind=`` target at its default. ``preset`` is a key in the presets.json beside ``cls``'s
    module (a spec requires one); ``overrides`` set top-level fields, a dict changing only the
    fields it names in a group. Presets saved in SliderCAD's user scope are not visible here.
    """
    validate_bindings(cls)
    key = (preset or "").strip()
    if is_spec(cls):
        if not key:
            raise ValueError(f"params_for({cls.__name__}) needs preset=<key>: a spec has no Base")
        instance = build_spec_instance(cls, spec_preset_params(cls, key))
    else:
        instance = cls()
        if key and key != "base":
            entry = _preset_entry(cls, key)
            component_presets = entry.get("component_presets")
            params = entry.get("params")
            instance = _layer(
                instance,
                component_presets if isinstance(component_presets, dict) else {},
                params if isinstance(params, dict) else {},
                "",
                set(),
            )
    if overrides:
        names = {f.name for f in fields(cls)}  # type: ignore[arg-type]
        unknown = sorted(set(overrides) - names)
        if unknown:
            raise TypeError(f"params_for({cls.__name__}) got unknown field(s): {', '.join(unknown)}")
        hints = _type_hints(cls)
        whole = {k: _coerce_to_hint(v, hints.get(k)) for k, v in overrides.items() if not isinstance(v, dict)}
        instance = replace(instance, **whole) if whole else instance  # type: ignore[type-var]
        instance = _apply_group_overrides(instance, {k: v for k, v in overrides.items() if isinstance(v, dict)})
    return apply_bindings(instance)


def _layer(instance: Any, component_presets: dict[str, Any], params: dict[str, Any], prefix: str, seen: set) -> Any:
    """Apply one preset to ``instance``: a component preset where one names a group, then sparse params.

    Mirrors the app's layering (``internal/server/components.go``): a group given a component
    preset starts from that component's own defaults and preset, keeps only the values its
    ``group(params=...)`` pins on hidden fields, then takes this preset's values for it.
    """
    hints = _type_hints(type(instance))
    updates: dict[str, Any] = {}
    for f in fields(instance):
        has_value = f.name in params
        value = params.get(f.name)
        current = getattr(instance, f.name)
        child_cls, _ = _unwrap(hints.get(f.name, f.type))
        if not (isinstance(child_cls, type) and is_dataclass(child_cls)):
            if has_value:
                updates[f.name] = _coerce_to_hint(value, hints.get(f.name, f.type))
            continue
        if has_value and value is None:
            updates[f.name] = None
            continue
        path = prefix + f.name
        comp_key = str(component_presets.get(path) or "").strip()
        if comp_key and _is_component(child_cls, type(instance)):
            base = _component_preset_instance(child_cls, comp_key, seen)
            base = _apply_group_overrides(base, _hidden_pins(f.metadata))
            if isinstance(value, dict):
                base = _layer(base, {}, value, "", seen)
            updates[f.name] = base
        elif isinstance(value, dict):
            start = current if current is not None else child_cls()
            updates[f.name] = _layer(start, component_presets, value, path + ".", seen)
        elif current is not None:
            layered = _layer(current, component_presets, {}, path + ".", seen)
            if layered is not current:
                updates[f.name] = layered
    return replace(instance, **updates) if updates else instance


def _is_component(child_cls: type, owner: type) -> bool:
    """Whether ``child_cls`` comes from another file, as the app's component links do."""
    try:
        child_file, owner_file = inspect.getsourcefile(child_cls), inspect.getsourcefile(owner)
    except TypeError:
        return False
    return bool(child_file and owner_file) and Path(child_file).resolve() != Path(owner_file).resolve()


def _component_preset_instance(cls: type, key: str, seen: set) -> Any:
    """A component built from one of its own presets, which may name presets of its own groups."""
    if is_spec(cls):
        return build_spec_instance(cls, spec_preset_params(cls, key))
    instance = cls()
    if key == "base" or cls in seen:
        return instance
    entry = _preset_entry(cls, key)
    nested = entry.get("component_presets")
    return _layer(
        instance,
        nested if isinstance(nested, dict) else {},
        _load_component_preset_params(cls, key),
        "",
        seen | {cls},
    )


def _preset_entry(cls: type, key: str) -> dict[str, Any]:
    """One preset of ``cls`` from the presets.json beside its module, or ValueError naming the presets it has."""
    entries = _read_preset_entries(cls)
    if key not in entries:
        known = ", ".join(entries) or "none"
        raise ValueError(f"{cls.__name__} has no preset {key!r} (its presets: {known})")
    entry = entries[key]
    return entry if isinstance(entry, dict) else {}


def _hidden_pins(meta: Any) -> dict[str, Any]:
    """The ``group(params=...)`` values on hidden fields, which a component preset does not replace."""
    pins = meta.get("group_params") or {}
    hidden = set(meta.get("hidden_fields") or ())
    return {k: v for k, v in pins.items() if k in hidden}
