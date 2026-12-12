# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""What a preset means: the one implementation of preset layering, for SliderCAD and scripts.

Everything here is pure data in, data out, in the shape the worker's schema uses: ``values`` are
JSON-like dicts, ``fields`` are schema field dicts (``name``, ``path``, ``type``, ``children``,
and on a group ``component_id``, ``pinned_params``, ``group_defaults`` and ``bind``), and
``components`` maps a component id to its bundle (``defaults``, ``fields``, ``presets``, each
preset a dict with ``key``, ``params`` and ``component_presets``). Nothing here reads a file or
imports a model, so SliderCAD can resolve presets without waiting for a CAD build, and a script
(``load_preset``) runs the same code on data built from its classes.

A preset resolves in layers:

1. the model's defaults;
2. for each group the preset names a component preset for (``component_presets``), that
   component's defaults and preset, resolved the same way, then the values the model pins on
   the group's hidden fields (``group(params=...)``);
3. the preset's own sparse ``params``;
4. ``bind=`` values, outer groups first.
"""

from __future__ import annotations

import copy
from collections.abc import Mapping, Sequence
from typing import Any

Values = dict[str, Any]
Fields = Sequence[Mapping[str, Any]]
Components = Mapping[str, Mapping[str, Any]]


def resolve_preset(
    defaults: Mapping[str, Any],
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components,
) -> Values:
    """The values ``preset`` gives a model whose defaults are ``defaults``; ``None`` gives the defaults."""
    return bind_values(_resolve(defaults, fields, preset, components, frozenset()), fields)


def resolve_component_preset(
    component_id: str,
    key: str,
    components: Components,
    *,
    fallback: Mapping[str, Any] | None = None,
    pinned: Mapping[str, Any] | None = None,
) -> Values:
    """The values a group takes when its component preset ``key`` is picked.

    ``fallback`` stands in for the component's defaults when its bundle has none (the group's
    own defaults); ``pinned`` is what the declaring model pins on the group's hidden fields.
    """
    bundle = components.get(component_id) or {}
    resolved = _component_values(component_id, key, components, fallback or {}, pinned, frozenset())
    return bind_values(resolved, bundle.get("fields") or ())


def save_baseline(
    defaults: Mapping[str, Any],
    fields: Fields,
    component_presets: Mapping[str, str],
    components: Components,
) -> Values:
    """What a preset saved with ``component_presets`` starts from, so it stores only what differs.

    Each group named in ``component_presets`` takes that component preset's values in place of
    the model's defaults.
    """
    baseline = copy.deepcopy(dict(defaults))
    links = component_links(fields)
    for path, key in component_presets.items():
        field = links.get(path)
        if field is None:
            continue
        fallback = field.get("group_defaults") or _get_path(baseline, path)
        values = _component_values(
            field["component_id"],
            key,
            components,
            fallback if isinstance(fallback, Mapping) else {},
            field.get("pinned_params"),
            frozenset(),
        )
        _set_path(baseline, path, values)
    return baseline


def normalize_component_presets(
    chosen: Mapping[str, str],
    current: Mapping[str, Any],
    defaults: Mapping[str, Any],
    fields: Fields,
) -> dict[str, str]:
    """The ``component_presets`` worth saving from the component presets picked in the UI.

    Keeps only visible component groups that are on in ``current``. A group's own preset (the
    one its ``group(preset=...)`` declares, or Base) is implied, so it is left out, except that
    a group off by default records ``"base"`` to say the preset turns it on.
    """
    out: dict[str, str] = {}
    for path, field in component_links(fields).items():
        value = _get_path(current, path)
        if _has_path(current, path) and value is None:
            continue  # a disabled group carries no component preset
        off_by_default = _has_path(defaults, path) and _get_path(defaults, path) is None
        own = (field.get("component_preset") or "").strip() or "base"
        key = (chosen.get(path) or "").strip()
        if not key:
            if off_by_default and value is not None:
                out[path] = "base"
        elif key != own or off_by_default:
            out[path] = key
    return out


def strip_bound(params: Mapping[str, Any], fields: Fields) -> Values:
    """``params`` without the fields ``bind=`` sets, which a saved preset never needs."""
    out = dict(params)
    for field in fields:
        name = field["name"]
        child = out.get(name)
        if field.get("type") != "group" or not isinstance(child, Mapping):
            continue
        kept = strip_bound(child, field.get("children") or ())
        for target in field.get("bind") or {}:
            kept.pop(target, None)
        if kept:
            out[name] = kept
        else:
            del out[name]
    return out


def bind_values(values: Values, fields: Fields) -> Values:
    """``values`` with every ``bind=`` target set from its source, outer groups first.

    A source path is read from the values of the level that declares the group, as in a params
    class. A disabled (None) group is skipped. Changes and returns ``values``.
    """
    for field in fields:
        child = values.get(field["name"])
        if field.get("type") != "group" or not isinstance(child, dict):
            continue
        for target, source in (field.get("bind") or {}).items():
            child[target] = copy.deepcopy(_get_path(values, source))
        bind_values(child, field.get("children") or ())
    return values


def component_links(fields: Fields) -> dict[str, Mapping[str, Any]]:
    """Every visible group linked to a component, by path, at any depth."""
    links: dict[str, Mapping[str, Any]] = {}
    for field in fields:
        if field.get("hidden") or field.get("type") != "group":
            continue
        if field.get("component_id"):
            links[field["path"]] = field
        links.update(component_links(field.get("children") or ()))
    return links


def _resolve(
    defaults: Mapping[str, Any],
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components,
    visited: frozenset[str],
) -> Values:
    resolved = copy.deepcopy(dict(defaults))
    if preset:
        params = preset.get("params")
        _layer(
            resolved,
            fields,
            preset.get("component_presets") or {},
            params if isinstance(params, Mapping) else {},
            components,
            visited,
        )
    return resolved


def _component_values(
    component_id: str,
    key: str,
    components: Components,
    fallback: Mapping[str, Any],
    pinned: Mapping[str, Any] | None,
    visited: frozenset[str],
) -> Values:
    """A component's values for its preset ``key``, then the pins of the group that holds it.

    ``visited`` stops a component whose presets reach back to itself.
    """
    bundle = components.get(component_id)
    defaults = (bundle or {}).get("defaults") or fallback
    key = (key or "").strip()
    preset = None
    if bundle is not None and key not in ("", "base") and component_id not in visited:
        preset = next((p for p in bundle.get("presets") or () if p.get("key") == key), None)
    if preset is None:
        resolved = copy.deepcopy(dict(defaults))
    else:
        resolved = _resolve(defaults, bundle.get("fields") or (), preset, components, visited | {component_id})
    return _merge(resolved, pinned) if pinned else resolved


def _layer(
    target: Values,
    fields: Fields,
    component_presets: Mapping[str, str],
    overrides: Mapping[str, Any] | None,
    components: Components,
    visited: frozenset[str],
) -> None:
    """Apply one preset's ``component_presets`` and sparse ``overrides`` to ``target`` in place.

    ``overrides`` is None below a group the preset does not mention, where only component
    presets can still apply.
    """
    for field in fields:
        name = field["name"]
        has_override = overrides is not None and name in overrides
        override = overrides.get(name) if has_override else None  # type: ignore[union-attr]
        if field.get("type") != "group":
            if has_override:
                target[name] = copy.deepcopy(override)
            continue
        if has_override and override is None:
            target[name] = None  # the preset disables a nullable group
            continue
        children = field.get("children") or ()
        override_map = override if isinstance(override, Mapping) else None
        key = (component_presets.get(field.get("path", "")) or "").strip() if field.get("component_id") else ""
        current = target.get(name)
        if key:
            fallback = field.get("group_defaults") or (current if isinstance(current, Mapping) else {})
            base = _component_values(
                field["component_id"], key, components, fallback, field.get("pinned_params"), visited
            )
            if override_map is not None:
                _layer(base, children, {}, override_map, components, visited)
            target[name] = base
        elif override_map is not None:
            if isinstance(current, Mapping):
                base = copy.deepcopy(dict(current))
            else:
                base = copy.deepcopy(dict(field.get("group_defaults") or {}))
            _layer(base, children, component_presets, override_map, components, visited)
            target[name] = base
        elif isinstance(current, dict):
            _layer(current, children, component_presets, None, components, visited)


def _merge(base: Mapping[str, Any], top: Mapping[str, Any]) -> Values:
    """``base`` with ``top`` laid over it, nested dicts merged rather than replaced."""
    out = copy.deepcopy(dict(base))
    for key, value in top.items():
        below = out.get(key)
        if isinstance(value, Mapping) and isinstance(below, Mapping):
            out[key] = _merge(below, value)
        else:
            out[key] = copy.deepcopy(value)
    return out


def _get_path(values: Any, path: str) -> Any:
    for seg in path.split("."):
        if not isinstance(values, Mapping):
            return None
        values = values.get(seg)
    return values


def _has_path(values: Any, path: str) -> bool:
    for seg in path.split("."):
        if not isinstance(values, Mapping) or seg not in values:
            return False
        values = values[seg]
    return True


def _set_path(values: Values, path: str, value: Any) -> None:
    *parents, last = path.split(".")
    for seg in parents:
        child = values.get(seg)
        if not isinstance(child, dict):
            child = values[seg] = {}
        values = child
    values[last] = value
