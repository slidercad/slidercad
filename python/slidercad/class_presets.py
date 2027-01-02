# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""``load_preset``: a model's preset in a script, resolved by the same engine SliderCAD uses.

SliderCAD hands ``slidercad.presets`` its worker's schema and the presets it stores. A script
has neither, so this module builds the same data from the params classes and the presets.json
beside each module, then turns the resolved values back into instances. Nothing that the user
saved in the app is visible here: not their presets, and not their variables. A link to a variable
gives the value in the ``variables.json`` of the library that holds the class it was made for.
"""

from __future__ import annotations

import inspect
from collections.abc import Mapping
from dataclasses import MISSING, Field, fields, is_dataclass, replace
from pathlib import Path
from typing import Any, TypeVar, get_args, get_origin

from ._typing import has_default, number_kind, public_fields, safe_get_type_hints, unwrap_optional
from ._variables import library_values
from .libraries import _find_current_library_root
from .params import (
    _check_field_names,
    _read_preset_entries,
    _typed,
    build_instance,
    group_start,
    is_spec,
    read_base_links,
    set_params,
    source_file,
    spec_preset_params,
)
from .presets import Resolved, Resolver, Variables, component_picks

T = TypeVar("T")


def load_preset(cls: type[T], key: str, /, **overrides: Any) -> T:
    """``cls`` built from its preset ``key``: the values SliderCAD shows when you pick that preset.

    ``key`` is a preset key in the presets.json beside ``cls``'s module, or ``"base"`` for the
    class defaults (a spec has no Base). Presets that name component presets for nested groups
    are layered the same way as in the app. A field linked to a variable, by the preset or by the
    ``links`` of Base under it, has the value in the library's ``variables.json``. One that cannot
    be used raises a ValueError.

    ``overrides`` are fields to change on top of the preset. A nested group or spec takes an
    instance, a dict of just the fields to change, or ``None`` to switch an optional one off;
    a dict for one that is off switches it on. ``bind=`` fields follow their sources, so
    overriding one directly has no effect.
    """
    key = key.strip()
    if is_spec(cls):
        instance = build_instance(cls, spec_preset_params(cls, key))
    else:
        resolved = _resolve(cls, key)
        if resolved.problems:
            raise ValueError(f"{cls.__name__} preset {key!r}: {'; '.join(resolved.problems)}")
        instance = build_instance(cls, resolved.values)
    return _override(cls, instance, overrides, f"load_preset({cls.__name__}, ...)") if overrides else instance


class _LibraryVariables(dict[str, dict[str, Any]]):
    """The variables of each library by its root, read when a link first needs them."""

    def __missing__(self, root: str) -> dict[str, Any]:
        found = self[root] = library_values(Path(root)) if root else {}
        return found


def _resolve(cls: type, key: str) -> Resolved:
    """What the preset ``key`` of ``cls`` gives, which for ``"base"`` is its defaults."""
    components: dict[str, dict[str, Any]] = {}
    schema = _fields(cls, "", set(), components)
    links = read_base_links(cls)
    preset = {"key": "base", "links": links} if key == "base" else _preset_entry(cls, key)
    numbers = _LibraryVariables()
    resolver = Resolver(components, Variables(_library_root(cls), effective=numbers, library=numbers))
    return resolver.resolve(resolver.model(_values(cls()), schema, links), preset)


def _library_root(cls: type) -> str:
    """The library that holds ``cls``, which is what a library goes by here, or "" for none."""
    src = source_file(cls)
    return str(_find_current_library_root(src) or "") if src else ""


def _override(cls: type[T], instance: T | None, overrides: Mapping[str, Any], where: str, prefix: str = "") -> T:
    """``instance`` with sparse ``overrides`` on top, or a new ``cls`` from them when there is none.

    ``where`` is the call errors name, and ``prefix`` the dotted path of ``instance`` inside it.
    """
    _check_field_names(cls, overrides, where, prefix=prefix)
    hints = safe_get_type_hints(cls)
    values: dict[str, Any] = {}
    for f in fields(cls):  # type: ignore[arg-type]
        if f.name in overrides:
            current = _field_default(f) if instance is None else getattr(instance, f.name)
            hint = hints.get(f.name, f.type)
            values[f.name] = _override_value(hint, f.metadata, current, overrides[f.name], where, prefix + f.name)
    if instance is not None:
        return replace(instance, **values)  # type: ignore[type-var]
    missing = [f.name for f in fields(cls) if f.init and not has_default(f) and f.name not in values]  # type: ignore[arg-type]
    if missing:
        raise ValueError(f"{where}: {prefix[:-1]!r} has no value yet, so its {cls.__name__} needs {', '.join(missing)}")
    return cls(**values)


def _override_value(hint: Any, meta: Mapping[str, Any], current: Any, value: Any, where: str, path: str) -> Any:
    """``value`` for the field at ``path``, turned into the type the field declares."""
    tp, is_nullable = unwrap_optional(hint)
    if get_origin(tp) is list and isinstance(value, list):
        (item,) = get_args(tp) or (Any,)
        return [_override_value(item, {}, None, v, where, f"{path}[{i}]") for i, v in enumerate(value)]
    if not (isinstance(tp, type) and is_dataclass(tp)):
        return _typed(value, hint)
    if isinstance(value, tp) or (value is None and is_nullable):
        return value
    if isinstance(value, Mapping):
        return _override(tp, group_start(tp, meta) if current is None else current, value, where, f"{path}.")
    if value is None:
        raise TypeError(f"{where}: {path!r} is not optional, so it cannot be None")
    expected = (
        f"a {tp.__name__}, a dict of its fields or None" if is_nullable else f"a {tp.__name__} or a dict of its fields"
    )
    raise TypeError(
        f"{where}: {path!r} is a group, so it takes {expected}, "
        f"not {type(value).__name__} (for one of its presets, pass load_preset({tp.__name__}, <key>))"
    )


def preset_picks(cls: type, key: str) -> dict[str, str]:
    """The preset that each component and spec inside ``cls`` is on under its preset ``key``, by path."""
    components: dict[str, dict[str, Any]] = {}
    schema = _fields(cls, "", set(), components)
    return component_picks(schema, components, None if key == "base" else _preset_entry(cls, key))


def preset_links(cls: type, key: str) -> set[str]:
    """The path of each field inside ``cls`` that has its number from a variable under its preset ``key``."""
    resolved = _resolve(cls, key)
    return {*resolved.links, *resolved.hidden_links}


def _fields(cls: type, prefix: str, hidden: set[str], components: dict[str, dict[str, Any]]) -> list[dict[str, Any]]:
    """``cls``'s fields as schema field dicts, registering each linked component's bundle."""
    hints = safe_get_type_hints(cls)
    out: list[dict[str, Any]] = []
    for f in fields(cls):
        path = prefix + f.name
        child, _ = unwrap_optional(hints.get(f.name, f.type))
        entry: dict[str, Any] = {"name": f.name, "path": path, "type": number_kind(child, f.default) or "value"}
        if f.name in hidden:
            entry["hidden"] = True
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
            start = _field_default(f)
            if start is None:
                start = group_start(child, f.metadata)
            if start is not None:
                entry["group_defaults"] = _values(start)
            if f.metadata.get("component_preset"):
                entry["component_preset"] = f.metadata["component_preset"]
            if f.metadata.get("bind"):
                entry["bind"] = dict(f.metadata["bind"])
            pins = _hidden_pins(f.metadata)
            if pins:
                entry["pinned_params"] = pins
            if linked:
                entry["component_id"] = _add_bundle(child, components)
                entry["set_params"] = set_params(child, f.metadata.get("group_params") or {})
        out.append(entry)
    return out


def _spec_defaults(cls: type) -> dict[str, Any]:
    """Optional fields of a spec default to ``None``; required fields have no default."""
    return {f.name: None for f in public_fields(cls) if f.default is None}


def _add_bundle(cls: type, components: dict[str, dict[str, Any]]) -> str:
    """Register ``cls``'s component bundle once, and return its id."""
    component_id = f"{cls.__module__}.{cls.__qualname__}"
    if component_id not in components:
        bundle: dict[str, Any] = {"library_id": _library_root(cls), "defaults": {}, "fields": [], "presets": []}
        components[component_id] = bundle  # before recursing, so a cycle stops here
        bundle["fields"] = _fields(cls, "", set(), components)
        bundle["defaults"] = _spec_defaults(cls) if is_spec(cls) else _values(cls())
        if is_spec(cls):
            bundle["role"] = "spec"
        bundle["presets"] = [
            {"key": "base", "links": read_base_links(cls)},
            *({**e, "key": k} for k, e in _read_preset_entries(cls).items() if isinstance(e, dict)),
        ]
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
