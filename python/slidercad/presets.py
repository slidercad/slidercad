# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Load a model's preset in a script, as SliderCAD does when you pick it in the app.

Standalone runs read the presets.json beside the model; presets saved in the app's user
scope are not visible here.
"""

from __future__ import annotations

import inspect
from dataclasses import fields, is_dataclass, replace
from pathlib import Path
from typing import Any, TypeVar

from .bindings import type_hints, unwrap_optional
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


def load_preset(cls: type[T], key: str) -> T:
    """``cls`` built from its preset ``key``: the values SliderCAD shows when you pick that preset.

    ``key`` is a preset key in the presets.json beside ``cls``'s module, or ``"base"`` for the
    class defaults (a spec has no Base). Presets that name component presets for nested groups
    are layered the same way as in the app. Change a value afterwards with
    ``dataclasses.replace()``, which keeps ``bind=`` fields in step.
    """
    key = key.strip()
    if is_spec(cls):
        return build_spec_instance(cls, spec_preset_params(cls, key))
    instance = cls()
    if key == "base":
        return instance
    entry = _preset_entry(cls, key)
    component_presets = entry.get("component_presets")
    params = entry.get("params")
    return _layer(
        instance,
        component_presets if isinstance(component_presets, dict) else {},
        params if isinstance(params, dict) else {},
        "",
        set(),
    )


def _layer(instance: Any, component_presets: dict[str, Any], params: dict[str, Any], prefix: str, seen: set) -> Any:
    """Apply one preset to ``instance``: a component preset where one names a group, then sparse params.

    Mirrors the app's layering (``internal/server/components.go``): a group given a component
    preset starts from that component's own defaults and preset, keeps only the values its
    ``group(params=...)`` pins on hidden fields, then takes this preset's values for it.
    """
    hints = type_hints(type(instance))
    updates: dict[str, Any] = {}
    for f in fields(instance):
        has_value = f.name in params
        value = params.get(f.name)
        current = getattr(instance, f.name)
        child_cls, _ = unwrap_optional(hints.get(f.name, f.type))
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
