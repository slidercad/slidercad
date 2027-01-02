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
   the group's hidden fields (``group(params=...)``); a component preset named for a group
   inside that component goes on top;
3. the preset's own sparse ``params``;
4. the user's changes to it (``user_layer``), when the app has them: its own
   ``component_presets`` and sparse ``params``, measured against the preset below;
5. ``bind=`` values, outer groups first.
"""

from __future__ import annotations

import copy
import math
from collections.abc import Container, Iterator, Mapping, Sequence
from typing import Any

Values = dict[str, Any]
Fields = Sequence[Mapping[str, Any]]
Components = Mapping[str, Mapping[str, Any]]
Variables = Mapping[str, int | float]
Diagnostic = dict[str, Any]


def _is_finite_number(value: Any) -> bool:
    return isinstance(value, (int, float)) and not isinstance(value, bool) and math.isfinite(value)


def _is_whole_number(value: float) -> bool:
    return float(value) == math.trunc(float(value))


def linkable_field_types(fields: Fields, components: Components | None = None) -> dict[str, str]:
    """Dotted path -> ``"int"`` or ``"float"`` for every field that may link to a variable.

    Includes only visible, non-hidden, non-``bind=``-driven, non-spec, non-list scalar numeric fields.
    """
    comps = components or {}
    out: dict[str, str] = {}

    def walk(level: Fields, bound: Container[str]) -> None:
        for field in level:
            name = str(field["name"])
            if field.get("hidden") or name in bound:
                continue
            kind = field.get("type")
            if kind == "group":
                if _is_spec_group(field, comps):
                    continue
                walk(field.get("children") or (), field.get("bind") or ())
            elif kind in ("int", "float"):
                path = str(field.get("path") or name)
                out[path] = str(kind)

    walk(fields, ())
    return out


def effective_links(
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components | None = None,
    *,
    resolved: Mapping[str, Any] | None = None,
) -> dict[str, str]:
    """Active ``{dotted_path: var_name}`` links for ``preset`` after layering.

    A plain value in an upper layer's ``params``, a group turned off (``None``), or a new
    ``component_presets`` pick on an enclosing group clears any lower-layer link beneath it.
    Links targeting non-linkable fields or inside disabled (``None``) groups are omitted.
    """
    if not preset:
        return {}
    comps = components or {}
    linkable = linkable_field_types(fields, comps)
    active: dict[str, str] = {}
    _apply_layer_links_map(active, preset)
    user_layer = preset.get("user_layer")
    if isinstance(user_layer, Mapping):
        _clear_overridden_links(active, user_layer)
        _apply_layer_links_map(active, user_layer)

    out: dict[str, str] = {}
    for path, var_name in active.items():
        if path not in linkable:
            continue
        if resolved is not None and _ancestor_group_disabled(resolved, path):
            continue
        out[path] = var_name
    return out


def _apply_layer_links_map(active: dict[str, str], layer: Mapping[str, Any]) -> None:
    links = layer.get("links")
    if not isinstance(links, Mapping):
        return
    for raw_path, raw_var in links.items():
        if not isinstance(raw_var, str):
            continue
        path, var_name = str(raw_path).strip(), raw_var.strip()
        if path and var_name:
            active[path] = var_name


def _clear_overridden_links(active: dict[str, str], upper_layer: Mapping[str, Any]) -> None:
    if not active:
        return
    params = upper_layer.get("params")
    if isinstance(params, Mapping):
        for path in list(active):
            if _has_param_path(params, path) or _ancestor_explicitly_disabled(params, path):
                del active[path]
    comp_presets = upper_layer.get("component_presets")
    if isinstance(comp_presets, Mapping):
        picked_groups = {
            str(g).strip() for g, k in comp_presets.items() if isinstance(k, str) and str(g).strip() and k.strip()
        }
        for path in list(active):
            if any(path.startswith(f"{grp}.") for grp in picked_groups):
                del active[path]


def validate_preset_links(
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components | None = None,
    variables: Variables | None = None,
    resolved_values: Mapping[str, Any] | None = None,
) -> list[str]:
    """Validate ``links`` on ``preset`` (and its ``user_layer``) against ``fields`` and ``variables``.

    Returns human-readable error strings; an empty list means every link is valid.
    """
    if not preset:
        return []
    comps = components or {}
    vars_map = variables or {}
    linkable = linkable_field_types(fields, comps)
    errors: list[str] = []

    layers: list[Mapping[str, Any]] = [preset]
    user_layer = preset.get("user_layer")
    if isinstance(user_layer, Mapping):
        layers.append(user_layer)

    for layer in layers:
        raw_links = layer.get("links")
        if raw_links is None:
            continue
        if not isinstance(raw_links, Mapping):
            errors.append("Preset 'links' must be an object")
            continue
        params = layer.get("params") if isinstance(layer.get("params"), Mapping) else {}
        for raw_path, raw_var in raw_links.items():
            path = str(raw_path).strip()
            if not path:
                continue
            if not isinstance(raw_var, str) or not raw_var.strip():
                errors.append(f"Link for {path!r} must name a variable")
                continue
            if _has_param_path(params, path):
                errors.append(
                    f"Field {path!r} cannot have both a value in 'params' and a variable link in the same layer"
                )
            if path not in linkable:
                errors.append(_non_linkable_reason(fields, comps, path))

    active = effective_links(fields, preset, comps, resolved=resolved_values)
    for path, var_name in active.items():
        if var_name not in vars_map:
            errors.append(f"Field {path!r} links to unknown variable {var_name!r}")
            continue
        val = vars_map[var_name]
        if not _is_finite_number(val):
            errors.append(f"Variable {var_name!r} linked to {path!r} must be a finite number")
            continue
        if linkable[path] == "int" and not _is_whole_number(val):
            errors.append(f"Integer field {path!r} cannot link to non-integer variable {var_name!r} ({val})")
    return errors


def clean_and_validate_save_links(
    fields: Fields,
    raw_links: Mapping[str, Any] | None,
    params: Mapping[str, Any],
    components: Components | None = None,
    variables: Variables | None = None,
) -> tuple[dict[str, str], list[str]]:
    """Clean and validate links submitted to ``prepare_save``.

    Drops links inside disabled (``None``) groups in ``params``. Rejects non-linkable fields,
    unknown variables, non-finite values, and non-integer variables on ``int`` fields.
    """
    if not raw_links:
        return {}, []
    comps = components or {}
    vars_map = variables or {}
    linkable = linkable_field_types(fields, comps)
    cleaned: dict[str, str] = {}
    errors: list[str] = []

    for raw_path, raw_var in raw_links.items():
        path = str(raw_path).strip()
        if not path:
            continue
        if not isinstance(raw_var, str):
            errors.append(f"Link for {path!r} must name a variable")
            continue
        var_name = raw_var.strip()
        if not var_name:
            continue
        if _ancestor_group_disabled(params, path):
            continue
        if path not in linkable:
            errors.append(_non_linkable_reason(fields, comps, path))
            continue
        if var_name not in vars_map:
            errors.append(f"Field {path!r} links to unknown variable {var_name!r}")
            continue
        val = vars_map[var_name]
        if not _is_finite_number(val):
            errors.append(f"Variable {var_name!r} linked to {path!r} must be a finite number")
            continue
        if linkable[path] == "int" and not _is_whole_number(val):
            errors.append(f"Integer field {path!r} cannot link to non-integer variable {var_name!r} ({val})")
            continue
        cleaned[path] = var_name
    return cleaned, errors


def _non_linkable_reason(fields: Fields, components: Components, path: str) -> str:
    """Explain clearly why ``path`` cannot be linked to a variable."""
    segments = path.split(".")
    level = fields
    bound: Container[str] = ()
    for i, seg in enumerate(segments):
        field = next((f for f in level if str(f["name"]) == seg), None)
        if field is None:
            return f"Field {path!r} cannot be linked: unknown parameter"
        if field.get("hidden"):
            return f"Field {path!r} cannot be linked: hidden parameter"
        if seg in bound:
            return f"Field {path!r} cannot be linked: driven by bind="
        is_last = i == len(segments) - 1
        if field.get("type") == "group":
            if _is_spec_group(field, components):
                return f"Field {path!r} cannot be linked: spec fields cannot be linked"
            if is_last:
                return f"Field {path!r} cannot be linked: groups are not numeric fields"
            level = field.get("children") or ()
            bound = field.get("bind") or ()
            continue
        if not is_last:
            return f"Field {path!r} cannot be linked: unknown parameter"
        kind = str(field.get("type") or "")
        if kind == "list":
            return f"Field {path!r} cannot be linked: list fields are not scalar numeric fields"
        return f"Field {path!r} cannot be linked: type {kind!r} is not numeric"
    return f"Field {path!r} cannot be linked"


def resolve_preset(
    defaults: Mapping[str, Any],
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components,
    *,
    variables: Variables | None = None,
) -> Values:
    """The values ``preset`` gives a model whose defaults are ``defaults``; ``None`` gives the defaults."""
    return bind_values(_resolve(defaults, fields, preset, components, frozenset(), variables), fields)


def resolve_component_preset(
    component_id: str,
    key: str,
    components: Components,
    *,
    fallback: Mapping[str, Any] | None = None,
    pinned: Mapping[str, Any] | None = None,
    variables: Variables | None = None,
) -> Values:
    """The values a group takes when its component preset ``key`` is picked.

    ``fallback`` stands in for the component's defaults when its bundle has none (the group's
    own defaults); ``pinned`` is what the declaring model pins on the group's hidden fields.
    """
    bundle = components.get(component_id) or {}
    resolved = _component_values(component_id, key, components, fallback or {}, pinned, frozenset(), variables)
    return bind_values(resolved, bundle.get("fields") or ())


def save_baseline(
    defaults: Mapping[str, Any],
    fields: Fields,
    component_presets: Mapping[str, str],
    components: Components,
    below: Mapping[str, Any] | None = None,
    *,
    variables: Variables | None = None,
) -> Values:
    """What a preset saved with ``component_presets`` starts from, so it stores only what differs.

    That is the model's defaults, or for a user's changes to a preset, the preset ``below`` them,
    with ``component_presets`` applied just as opening the saved preset applies them.
    """
    baseline = _resolve(defaults, fields, below, components, frozenset(), variables)
    _layer(baseline, fields, component_presets, None, components, frozenset(), variables)
    return baseline


def component_picks(fields: Fields, components: Components, preset: Mapping[str, Any] | None = None) -> dict[str, str]:
    """The component preset each visible linked group is on under ``preset``; ``None`` is the model's defaults.

    A group nobody picked for is on what the component around it uses: the pick of that
    component's own preset, else the one its ``group(preset=...)`` declares, or Base.
    """
    return _picks(fields, components, preset, frozenset())


def normalize_component_presets(
    chosen: Mapping[str, str],
    current: Mapping[str, Any],
    defaults: Mapping[str, Any],
    fields: Fields,
    components: Components,
    below: Mapping[str, Any] | None = None,
) -> dict[str, str]:
    """The ``component_presets`` worth saving from the component presets ``chosen`` in the UI.

    Keeps only visible component groups that are on in ``current``, and of those only the picks
    that differ from where the group would be without them: on what the preset ``below`` (or the
    model) and the picks already kept for the groups around it give. A group that would be off
    records its pick to say the preset turns it on.
    """
    links = component_links(fields)
    picked = component_picks(fields, components, {"component_presets": chosen})
    without = component_picks(fields, components, below)
    baseline = save_baseline(defaults, fields, {}, components, below)
    out: dict[str, str] = {}
    for path, field in links.items():  # outer groups first
        if _group_is_disabled(current, path):
            continue  # a disabled group (or one under a disabled ancestor) carries no component preset
        turned_on = _get_path(current, path) is not None and _group_is_disabled(baseline, path)
        if picked[path] == without[path] and not turned_on:
            continue
        out[path] = picked[path]
        _pick(without, path, field, picked[path], components, frozenset())
        baseline = save_baseline(defaults, fields, out, components, below)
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


def _picks(
    fields: Fields, components: Components, preset: Mapping[str, Any] | None, visited: frozenset[str]
) -> dict[str, str]:
    links = component_links(fields)  # outer groups first
    picks: dict[str, str] = {}
    for path, field in links.items():
        if path not in picks:
            own = (field.get("component_preset") or "").strip() or "base"
            _pick(picks, path, field, own, components, visited)
    for layer in (preset or {}, (preset or {}).get("user_layer") or {}):
        named = layer.get("component_presets") or {}
        for path, field in links.items():
            if key := (named.get(path) or "").strip():
                _pick(picks, path, field, key, components, visited)
    return picks


def _pick(
    picks: dict[str, str],
    path: str,
    field: Mapping[str, Any],
    key: str,
    components: Components,
    visited: frozenset[str],
) -> None:
    """Put the group at ``path`` on ``key``, and the groups inside it on what that preset uses."""
    picks[path] = key
    component_id = field["component_id"]
    bundle = components.get(component_id)
    if bundle is None or component_id in visited:
        return
    preset = next((p for p in bundle.get("presets") or () if p.get("key") == key), None)
    inside = _picks(bundle.get("fields") or (), components, preset, visited | {component_id})
    visible = component_links(field.get("children") or ())  # the model may hide some of the component's groups
    picks.update({f"{path}.{inner}": inner_key for inner, inner_key in inside.items() if f"{path}.{inner}" in visible})


def _resolve(
    defaults: Mapping[str, Any],
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components,
    visited: frozenset[str],
    variables: Variables | None = None,
) -> Values:
    resolved = copy.deepcopy(dict(defaults))
    if preset:
        _apply_layer(resolved, fields, preset, components, visited, variables)
        user_layer = preset.get("user_layer")
        if isinstance(user_layer, Mapping):
            _apply_layer(resolved, fields, user_layer, components, visited, variables)
    return resolved


def _apply_layer(
    target: Values,
    fields: Fields,
    layer: Mapping[str, Any],
    components: Components,
    visited: frozenset[str],
    variables: Variables | None = None,
) -> None:
    params = layer.get("params")
    links = layer.get("links")
    _layer(
        target,
        fields,
        layer.get("component_presets") or {},
        params if isinstance(params, Mapping) else {},
        components,
        visited,
        variables,
        links if isinstance(links, Mapping) else {},
    )
    _apply_links(target, fields, links, components, variables)


def _apply_links(
    target: Values,
    fields: Fields,
    raw_links: Any,
    components: Components,
    variables: Variables | None,
) -> None:
    """Apply variable ``links`` for one layer onto ``target`` in place, before ``bind=`` runs."""
    if not variables or not isinstance(raw_links, Mapping):
        return
    linkable = linkable_field_types(fields, components)
    for raw_path, raw_var in raw_links.items():
        if not isinstance(raw_var, str):
            continue
        path, var_name = str(raw_path).strip(), raw_var.strip()
        field_type = linkable.get(path)
        if not field_type or not var_name or var_name not in variables:
            continue
        val = variables[var_name]
        if not _is_finite_number(val):
            continue
        if field_type == "int":
            if not _is_whole_number(val):
                continue
            resolved_val: int | float = int(val)
        else:
            resolved_val = float(val)
        _set_path(target, path, resolved_val)


def _component_values(
    component_id: str,
    key: str,
    components: Components,
    fallback: Mapping[str, Any],
    pinned: Mapping[str, Any] | None,
    visited: frozenset[str],
    variables: Variables | None = None,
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
        resolved = _resolve(
            defaults, bundle.get("fields") or (), preset, components, visited | {component_id}, variables
        )
    return _merge(resolved, pinned) if pinned else resolved


def _is_spec_group(field: Mapping[str, Any], components: Components) -> bool:
    if field.get("component_role") == "spec":
        return True
    comp_id = field.get("component_id")
    if not comp_id:
        return False
    return (components.get(str(comp_id)) or {}).get("role") == "spec"


def _layer(
    target: Values,
    fields: Fields,
    component_presets: Mapping[str, str],
    overrides: Mapping[str, Any] | None,
    components: Components,
    visited: frozenset[str],
    variables: Variables | None = None,
    links: Mapping[str, Any] = {},
) -> None:
    """Apply one preset's ``component_presets`` and sparse ``overrides`` to ``target`` in place.

    ``overrides`` is None below a group the preset does not mention, where only component
    presets or variable links can still apply. One named inside a group that is off turns
    that group on.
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
        is_spec_grp = _is_spec_group(field, components)
        override_map = None if is_spec_grp else (override if isinstance(override, Mapping) else None)
        key = (component_presets.get(field.get("path", "")) or "").strip() if field.get("component_id") else ""
        current = target.get(name)
        if key:
            fallback = field.get("group_defaults") or (current if isinstance(current, Mapping) else {})
            base = _component_values(
                field["component_id"], key, components, fallback, field.get("pinned_params"), visited, variables
            )
            _layer(base, children, component_presets, override_map, components, visited, variables, links)
            target[name] = base
        elif override_map is not None or (
            current is None and (_picks_inside(component_presets, field) or _links_inside(links, field))
        ):
            if isinstance(current, Mapping):
                base = copy.deepcopy(dict(current))
            else:
                base = copy.deepcopy(dict(field.get("group_defaults") or {}))
            _layer(base, children, component_presets, override_map, components, visited, variables, links)
            target[name] = base
        elif isinstance(current, dict):
            _layer(current, children, component_presets, None, components, visited, variables, links)


def _picks_inside(component_presets: Mapping[str, str], group: Mapping[str, Any]) -> bool:
    """True if ``component_presets`` names a component preset for a group inside ``group``."""
    prefix = f"{group.get('path', '')}."
    return any(
        path.startswith(prefix) and isinstance(key, str) and key.strip() != ""
        for path, key in component_presets.items()
    )


def _links_inside(links: Mapping[str, Any], group: Mapping[str, Any]) -> bool:
    """True if ``links`` links a field inside ``group``."""
    if not links:
        return False
    prefix = f"{group.get('path', '')}."
    return any(
        str(path).strip().startswith(prefix) and isinstance(var, str) and var.strip() != ""
        for path, var in links.items()
    )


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


def _set_path(target: Values, path: str, value: Any) -> bool:
    """Set leaf ``path`` in ``target`` only when every enclosing group already exists as a dict."""
    *parents, leaf = path.split(".")
    curr: Any = target
    for seg in parents:
        if not isinstance(curr, dict):
            return False
        nxt = curr.get(seg)
        if not isinstance(nxt, dict):
            return False
        curr = nxt
    if not isinstance(curr, dict):
        return False
    curr[leaf] = value
    return True


def _has_param_path(params: Mapping[str, Any], path: str) -> bool:
    """Return True if ``params`` sets a scalar/leaf value at ``path``."""
    *parents, leaf = path.split(".")
    curr: Any = params
    for seg in parents:
        if not isinstance(curr, Mapping) or seg not in curr:
            return False
        curr = curr[seg]
    return isinstance(curr, Mapping) and leaf in curr and not isinstance(curr[leaf], Mapping)


def _ancestor_explicitly_disabled(params: Mapping[str, Any], path: str) -> bool:
    """Return True if any ancestor group of ``path`` is explicitly set to ``None`` in ``params``."""
    *parents, _ = path.split(".")
    curr: Any = params
    for seg in parents:
        if not isinstance(curr, Mapping) or seg not in curr:
            return False
        curr = curr[seg]
        if curr is None:
            return True
    return False


def _ancestor_group_disabled(values: Mapping[str, Any], path: str) -> bool:
    """Return True if any ancestor group of ``path`` is disabled (``None``) in ``values``."""
    *parents, _ = path.split(".")
    curr: Any = values
    for seg in parents:
        if not isinstance(curr, Mapping) or seg not in curr:
            return False
        curr = curr[seg]
        if curr is None:
            return True
    return False


def _group_is_disabled(values: Mapping[str, Any], path: str) -> bool:
    """Return True if ``path`` or any ancestor group is present in ``values`` with value ``None``."""
    curr: Any = values
    for seg in path.split("."):
        if not isinstance(curr, Mapping) or seg not in curr:
            return False
        curr = curr[seg]
        if curr is None:
            return True
    return False


def _error(code: str, message: str, key: str | None = None, path: str | None = None) -> Diagnostic:
    return _diagnostic("error", code, message, key, path)


def _warning(code: str, message: str, key: str | None = None, path: str | None = None) -> Diagnostic:
    return _diagnostic("warning", code, message, key, path)


def _diagnostic(severity: str, code: str, message: str, key: str | None, path: str | None) -> Diagnostic:
    out: Diagnostic = {"code": code, "severity": severity, "message": message}
    if key is not None:
        out["key"] = key
    if path is not None:
        out["path"] = path
    return out


def missing_spec_fields(fields: Fields, params: Mapping[str, Any], *, use_labels: bool = False) -> list[str]:
    """Paths (or display labels) of required spec fields missing or null in ``params``.

    A schema field is required when it carries no ``default`` key. Optional groups that are
    omitted or ``None`` are skipped; present groups are checked recursively.
    """
    sep = " · " if use_labels else "."
    missing: list[str] = []

    def walk(level_fields: Fields, values: Mapping[str, Any], prefix: str) -> None:
        for field in level_fields:
            name = str(field["name"])
            label = str(field.get("label") or name) if use_labels else name
            path = f"{prefix}{sep}{label}" if prefix else label
            is_required = "default" not in field
            is_nullable = bool(field.get("nullable"))
            if name not in values:
                if is_required:
                    missing.append(path)
                continue
            val = values[name]
            if val is None:
                if not is_nullable:
                    missing.append(path)
                continue
            if field.get("type") == "group" and isinstance(val, Mapping):
                walk(field.get("children") or (), val, path)

    walk(fields, params, "")
    return missing


def validate_preset_values(
    fields: Fields,
    key: str,
    entry: Mapping[str, Any],
    components: Components,
    *,
    is_spec: bool = False,
) -> list[Diagnostic]:
    """Validate what the preset entry ``key`` sets, its ``params`` and ``component_presets``, against the model.

    With ``is_spec`` the entry must also set every required field, as a spec's own presets do.
    """
    diagnostics: list[Diagnostic] = []

    params = entry.get("params")
    if params is None or isinstance(params, Mapping):
        params = params or {}
        diagnostics.extend(_check_params(params, fields, key, components))
        if is_spec:
            for path in missing_spec_fields(fields, params):
                message = f"Preset {key!r} is missing required field {path!r}"
                diagnostics.append(_error("spec-missing-field", message, key, path))
    else:
        diagnostics.append(_error("invalid-params", f"Preset {key!r} 'params' must be an object", key))

    picks = entry.get("component_presets")
    if picks is None or isinstance(picks, Mapping):
        diagnostics.extend(_check_component_presets(picks or {}, fields, key, components))
    else:
        message = f"Preset {key!r} 'component_presets' must be an object"
        diagnostics.append(_error("invalid-component-presets", message, key))
    return diagnostics


def _check_params(
    params: Mapping[str, Any],
    fields: Fields,
    key: str,
    components: Components,
    *,
    prefix: str = "",
    bound: Container[str] = (),
) -> Iterator[Diagnostic]:
    """Check the values preset ``key`` sets at one level; ``bound`` names the fields there that ``bind=`` sets."""
    by_name = {str(field["name"]): field for field in fields}
    for name, value in params.items():
        path = f"{prefix}{name}"
        field = by_name.get(str(name))
        if field is None:
            yield _error("unknown-param", f"Preset {key!r} sets unknown parameter {path!r}", key, path)
            continue
        if name in bound:
            message = f"Preset {key!r} sets bound parameter {path!r}, which bind= overwrites"
            yield _warning("bound-param", message, key, path)
        choices = field.get("choices")
        if choices and value is not None and str(value) not in choices:
            message = f"Preset {key!r} sets {path!r} to {value!r}, which is not one of: {', '.join(choices)}"
            yield _warning("unknown-choice", message, key, path)
        if field.get("type") == "group":
            yield from _check_group(value, field, key, components, path)


def _check_group(
    value: Any, field: Mapping[str, Any], key: str, components: Components, path: str
) -> Iterator[Diagnostic]:
    """Check what preset ``key`` sets the group at ``path`` to: null, or the values inside it."""
    if value is None:
        if not field.get("nullable"):
            message = f"Preset {key!r} sets non-nullable group {path!r} to null"
            yield _error("invalid-group-value", message, key, path)
    elif not isinstance(value, Mapping):
        message = f"Preset {key!r} sets group {path!r} to {type(value).__name__}, expected an object"
        yield _error("invalid-group-value", message, key, path)
    elif _is_spec_group(field, components):
        message = (
            f"Preset {key!r} overrides fields of spec group {path!r}; "
            "edit the spec or pick one of its presets in 'component_presets' instead"
        )
        yield _error("spec-param-override", message, key, path)
    else:
        children, bound = field.get("children") or (), field.get("bind") or {}
        yield from _check_params(value, children, key, components, prefix=f"{path}.", bound=bound)


def _check_component_presets(
    picks: Mapping[str, Any], fields: Fields, key: str, components: Components
) -> Iterator[Diagnostic]:
    """Check that preset ``key`` picks component presets that exist, for groups that take one."""
    groups = dict(_all_groups(fields))
    bound_paths = {f"{path}.{target}" for path, group in groups.items() for target in group.get("bind") or {}}
    for path, picked in picks.items():
        if path in bound_paths:
            message = f"Preset {key!r} sets component_presets for bound group {path!r}, which bind= overwrites"
            yield _warning("bound-param", message, key, path)
        group = groups.get(path)
        if group is None or not group.get("component_id"):
            message = f"Preset {key!r} references unknown or unlinked component group {path!r}"
            yield _error("unknown-component-group", message, key, path)
            continue
        wanted = picked.strip() if isinstance(picked, str) else ""
        if not wanted:
            message = f"Preset {key!r} has an empty component preset key for {path!r}"
            yield _error("unknown-component-preset", message, key, path)
            continue
        if wanted == "base":
            if _is_spec_group(group, components):
                message = f"Preset {key!r} sets spec group {path!r} to 'base', but a spec has no Base"
                yield _error("spec-base-preset", message, key, path)
            continue
        component_id = str(group["component_id"])
        bundle = components.get(component_id)
        if bundle is None:
            continue
        known = [str(p["key"]) for p in bundle.get("presets") or () if isinstance(p, Mapping) and "key" in p]
        if wanted not in known:
            message = (
                f"Preset {key!r}: component {component_id!r} for {path!r} has no preset {wanted!r} "
                f"(defines: {', '.join(known) or 'none'})"
            )
            yield _error("unknown-component-preset", message, key, path)


def _all_groups(fields: Fields, prefix: str = "") -> Iterator[tuple[str, Mapping[str, Any]]]:
    """Every group by path, at any depth, hidden and unlinked ones included."""
    for field in fields:
        if field.get("type") == "group":
            path = str(field.get("path") or f"{prefix}{field['name']}")
            yield path, field
            yield from _all_groups(field.get("children") or (), f"{path}.")


def validate_presets(
    fields: Fields,
    presets_doc: Mapping[str, Any],
    components: Components,
    *,
    is_spec: bool = False,
) -> list[Diagnostic]:
    """Validate a `presets.json` document against a model's schema fields and component bundles.

    Pure data-in, data-out diagnostics (`{code, severity, message, key?, path?}`):
    - Top-level: invalid `presets` type, invalid/missing/unknown `preferred`, non-object `"base"` (or `base` / empty presets on a spec), and a warning for missing/generic `base.label` when a non-spec `presets.json` defines entries in `presets`.
    - Per preset: reserved key `"base"`, non-object entry, missing/blank `label`.
    - `params`: unknown field paths, invalid values for groups, and warnings for `bind=`-managed fields and unknown choices.
    - `component_presets`: unknown or unlinked group paths, `"base"` on a spec group, and missing component preset keys.
    """
    diagnostics: list[Diagnostic] = []
    presets = presets_doc.get("presets")
    if presets is None:
        presets = {}
    elif not isinstance(presets, Mapping):
        diagnostics.append(_error("invalid-presets", "'presets' in presets.json must be an object"))
        presets = None

    diagnostics.extend(_check_base(presets_doc.get("base"), bool(presets), is_spec))
    if is_spec and presets is not None and not presets:
        diagnostics.append(_error("spec-no-presets", "A spec requires at least one preset in presets.json"))
    diagnostics.extend(_check_preferred(presets_doc.get("preferred"), presets, is_spec))

    for key, entry in (presets or {}).items():
        if key == "base":
            message = "Preset key 'base' is reserved for the model's defaults (use top-level 'base' for metadata)"
            diagnostics.append(_error("reserved-preset-key", message, key))
            continue
        if not isinstance(entry, Mapping):
            diagnostics.append(_error("invalid-preset", f"Preset {key!r} must be an object", key))
            continue
        label = entry.get("label")
        if not isinstance(label, str) or not label.strip():
            diagnostics.append(_error("missing-label", f"Preset {key!r} has no label for the UI", key))
        diagnostics.extend(validate_preset_values(fields, key, entry, components, is_spec=is_spec))
    return diagnostics


def _check_base(base: Any, has_presets: bool, is_spec: bool) -> Iterator[Diagnostic]:
    if is_spec:
        if base is not None:
            message = "A spec has no Base, so its presets.json must not define a 'base' block"
            yield _error("spec-base-block", message)
    elif base is not None and not isinstance(base, Mapping):
        yield _error("invalid-base", "'base' in presets.json must be an object", "base")
    elif has_presets:
        label = (base or {}).get("label")
        if not isinstance(label, str) or label.strip().lower() in ("", "base"):
            message = (
                "Base preset has no descriptive label in presets.json "
                "(set 'base.label' instead of leaving it as 'Base')"
            )
            yield _warning("missing-base-label", message, "base")


def _check_preferred(preferred: Any, presets: Mapping[str, Any] | None, is_spec: bool) -> Iterator[Diagnostic]:
    """Check which preset the model opens on. ``presets`` is None when the document's own are unusable."""
    if preferred is None or (isinstance(preferred, str) and not preferred.strip()):
        if is_spec:
            yield _error("missing-preferred", "A spec's presets.json must name a 'preferred' preset")
    elif not isinstance(preferred, str):
        yield _error("invalid-preferred", "'preferred' in presets.json must be a string")
    elif preferred == "base" and not is_spec:
        message = "'preferred' cannot be 'base' in presets.json (omit 'preferred' to open on Base)"
        yield _error("invalid-preferred", message, "base")
    elif presets is not None and preferred not in presets:
        message = f"'preferred' preset {preferred!r} does not exist (defines: {', '.join(presets) or 'none'})"
        yield _error("unknown-preferred", message, preferred)
