# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""``load_preset``: a model's preset in a script, resolved by the same engine SliderCAD uses.

SliderCAD hands ``slidercad.presets`` its worker's schema and the presets it stores. A script
has neither, so this module builds the same data from the params classes and the presets.json
beside each module, then turns the resolved values back into instances. Presets saved in the
app's user scope are not visible here.
"""

from __future__ import annotations

import enum
import inspect
from dataclasses import MISSING, Field, fields, is_dataclass
from pathlib import Path
from typing import Any, TypeVar, get_args, get_origin

from ._typing import safe_get_type_hints, unwrap_optional
from .params import _coerce_to_hint, _read_preset_entries, build_spec_instance, is_spec, spec_preset_params
from .presets import resolve_preset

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
    components: dict[str, dict[str, Any]] = {}
    schema = _fields(cls, "", set(), components)
    preset = None if key == "base" else _preset_entry(cls, key)
    return _build(cls, resolve_preset(_values(cls()), schema, preset, components))


def _fields(cls: type, prefix: str, hidden: set[str], components: dict[str, dict[str, Any]]) -> list[dict[str, Any]]:
    """``cls``'s fields as schema field dicts, registering each linked component's bundle."""
    hints = safe_get_type_hints(cls)
    out: list[dict[str, Any]] = []
    for f in fields(cls):
        path = prefix + f.name
        entry: dict[str, Any] = {"name": f.name, "path": path, "type": "value"}
        if f.name in hidden:
            entry["hidden"] = True
        child, _ = unwrap_optional(hints.get(f.name, f.type))
        if isinstance(child, type) and is_dataclass(child):
            linked = _is_component(child, cls)
            if linked and is_spec(child):
                # As in SliderCAD, a linked spec shows only its preset picker.
                child_hidden = [c.name for c in fields(child)]
                entry["component_role"] = "spec"
            else:
                child_hidden = f.metadata.get("hidden_fields") or ()
            entry["type"] = "group"
            entry["children"] = _fields(child, path + ".", set(child_hidden), components)
            default = _field_default(f)
            if default is not None:
                entry["group_defaults"] = _values(default)
            elif linked and is_spec(child) and (comp_preset := str(f.metadata.get("component_preset") or "").strip()):
                entry["component_preset"] = comp_preset
                entry["group_defaults"] = _values(build_spec_instance(child, spec_preset_params(child, comp_preset)))
            if f.metadata.get("bind"):
                entry["bind"] = dict(f.metadata["bind"])
            pins = _hidden_pins(f.metadata)
            if pins:
                entry["pinned_params"] = pins
            if linked:
                entry["component_id"] = _add_bundle(child, components)
        out.append(entry)
    return out


def _spec_defaults(cls: type) -> dict[str, Any]:
    """Optional fields of a spec default to ``None``; required fields have no default."""
    return {f.name: None for f in fields(cls) if not f.name.startswith("_") and f.default is None}


def _add_bundle(cls: type, components: dict[str, dict[str, Any]]) -> str:
    """Register ``cls``'s component bundle once, and return its id."""
    component_id = f"{cls.__module__}.{cls.__qualname__}"
    if component_id not in components:
        bundle: dict[str, Any] = {"defaults": {}, "fields": [], "presets": []}
        components[component_id] = bundle  # before recursing, so a cycle stops here
        bundle["fields"] = _fields(cls, "", set(), components)
        bundle["defaults"] = _spec_defaults(cls) if is_spec(cls) else _values(cls())
        if is_spec(cls):
            bundle["role"] = "spec"
        bundle["presets"] = [{**e, "key": k} for k, e in _read_preset_entries(cls).items() if isinstance(e, dict)]
    return component_id


def _is_component(child_cls: type, owner: type) -> bool:
    """Whether ``child_cls`` comes from another file, as the app's component links do."""
    try:
        child_file, owner_file = inspect.getsourcefile(child_cls), inspect.getsourcefile(owner)
    except TypeError:
        return False
    return bool(child_file and owner_file) and Path(child_file).resolve() != Path(owner_file).resolve()


def _field_default(f: Field) -> Any:
    if f.default_factory is not MISSING:
        return f.default_factory()
    return None if f.default is MISSING else f.default


def _hidden_pins(meta: Any) -> dict[str, Any]:
    """The ``group(params=...)`` values on hidden fields, which a component preset does not replace."""
    pins = meta.get("group_params") or {}
    hidden = set(meta.get("hidden_fields") or ())
    return {k: v for k, v in pins.items() if k in hidden}


def _preset_entry(cls: type, key: str) -> dict[str, Any]:
    """One preset of ``cls`` from the presets.json beside its module, or ValueError naming the presets it has."""
    entries = _read_preset_entries(cls)
    if key not in entries:
        known = ", ".join(entries) or "none"
        raise ValueError(f"{cls.__name__} has no preset {key!r} (its presets: {known})")
    entry = entries[key]
    return entry if isinstance(entry, dict) else {}


def _values(obj: Any) -> Any:
    """A params instance as the engine's values: groups become dicts, everything else stays as is."""
    if is_dataclass(obj) and not isinstance(obj, type):
        return {f.name: _values(getattr(obj, f.name)) for f in fields(obj)}
    return obj


def _build(cls: type[T], values: dict[str, Any]) -> T:
    """An instance of ``cls`` from resolved values, turning preset JSON into the declared types."""
    hints = safe_get_type_hints(cls)
    kwargs = {
        f.name: _typed(values[f.name], hints.get(f.name, f.type)) for f in fields(cls) if f.init and f.name in values
    }
    return cls(**kwargs)


def _typed(value: Any, hint: Any) -> Any:
    tp, _ = unwrap_optional(hint)
    if value is None:
        return None
    if isinstance(tp, type) and is_dataclass(tp):
        return _build(tp, value) if isinstance(value, dict) else value
    if isinstance(tp, type) and issubclass(tp, enum.Enum):
        return value if isinstance(value, tp) else tp(value)
    if get_origin(tp) is list and isinstance(value, list):
        (item,) = get_args(tp) or (Any,)
        return [_typed(v, item) for v in value]
    return _coerce_to_hint(value, tp)
