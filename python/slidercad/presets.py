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
    below: Mapping[str, Any] | None = None,
) -> Values:
    """What a preset saved with ``component_presets`` starts from, so it stores only what differs.

    That is the model's defaults, or for a user's changes to a preset, the preset ``below`` them.
    Each group named in ``component_presets`` then takes that component preset's values.
    """
    baseline = _resolve(defaults, fields, below, components, frozenset())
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
    picks.update({f"{path}.{inner}": inner_key for inner, inner_key in inside.items()})


def _resolve(
    defaults: Mapping[str, Any],
    fields: Fields,
    preset: Mapping[str, Any] | None,
    components: Components,
    visited: frozenset[str],
) -> Values:
    resolved = copy.deepcopy(dict(defaults))
    if preset:
        _apply_layer(resolved, fields, preset, components, visited)
        user_layer = preset.get("user_layer")
        if isinstance(user_layer, Mapping):
            _apply_layer(resolved, fields, user_layer, components, visited)
    return resolved


def _apply_layer(
    target: Values,
    fields: Fields,
    layer: Mapping[str, Any],
    components: Components,
    visited: frozenset[str],
) -> None:
    params = layer.get("params")
    _layer(
        target,
        fields,
        layer.get("component_presets") or {},
        params if isinstance(params, Mapping) else {},
        components,
        visited,
    )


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
        is_spec_grp = _is_spec_group(field, components)
        override_map = None if is_spec_grp else (override if isinstance(override, Mapping) else None)
        key = (component_presets.get(field.get("path", "")) or "").strip() if field.get("component_id") else ""
        current = target.get(name)
        if key:
            fallback = field.get("group_defaults") or (current if isinstance(current, Mapping) else {})
            base = _component_values(
                field["component_id"], key, components, fallback, field.get("pinned_params"), visited
            )
            _layer(base, children, component_presets, override_map, components, visited)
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


def _set_path(values: Values, path: str, value: Any) -> None:
    *parents, last = path.split(".")
    for seg in parents:
        child = values.get(seg)
        if not isinstance(child, dict):
            child = values[seg] = {}
        values = child
    values[last] = value


def _diag(
    code: str,
    severity: str,
    message: str,
    *,
    key: str | None = None,
    path: str | None = None,
) -> dict[str, Any]:
    out: dict[str, Any] = {"code": code, "severity": severity, "message": message}
    if key is not None:
        out["key"] = key
    if path is not None:
        out["path"] = path
    return out


def _collect_field_maps(
    fields: Fields,
    groups_by_path: dict[str, Mapping[str, Any]],
    bound_paths: set[str],
    prefix: str = "",
) -> None:
    for field in fields:
        name = str(field["name"])
        path = str(field.get("path") or (f"{prefix}.{name}" if prefix else name))
        if field.get("type") == "group":
            groups_by_path[path] = field
            for target in field.get("bind") or {}:
                bound_paths.add(f"{path}.{target}")
            _collect_field_maps(field.get("children") or (), groups_by_path, bound_paths, path)


def _validate_params_map(
    params_map: Mapping[str, Any],
    level_fields: Fields,
    preset_key: str,
    diagnostics: list[dict[str, Any]],
    components: Components,
    *,
    prefix: str = "",
    bound_names: frozenset[str] = frozenset(),
) -> None:
    by_name = {str(f["name"]): f for f in level_fields}
    for name, value in params_map.items():
        name_str = str(name)
        param_path = f"{prefix}.{name_str}" if prefix else name_str
        field = by_name.get(name_str)
        if field is None:
            diagnostics.append(
                _diag(
                    "unknown-param",
                    "error",
                    f"Preset {preset_key!r} sets unknown parameter {param_path!r}",
                    key=preset_key,
                    path=param_path,
                )
            )
            continue
        if name_str in bound_names:
            diagnostics.append(
                _diag(
                    "bound-param",
                    "warning",
                    f"Preset {preset_key!r} sets bound parameter {param_path!r}, which bind= overwrites",
                    key=preset_key,
                    path=param_path,
                )
            )
        choices = field.get("choices")
        if choices and value is not None and str(value) not in choices:
            diagnostics.append(
                _diag(
                    "unknown-choice",
                    "warning",
                    f"Preset {preset_key!r} sets {param_path!r} to {value!r}, which is not one of: {', '.join(choices)}",
                    key=preset_key,
                    path=param_path,
                )
            )
        if field.get("type") == "group":
            if value is None:
                if not field.get("nullable"):
                    diagnostics.append(
                        _diag(
                            "invalid-group-value",
                            "error",
                            f"Preset {preset_key!r} sets non-nullable group {param_path!r} to null",
                            key=preset_key,
                            path=param_path,
                        )
                    )
            elif isinstance(value, Mapping):
                if _is_spec_group(field, components):
                    diagnostics.append(
                        _diag(
                            "spec-param-override",
                            "error",
                            f"Preset {preset_key!r} overrides fields of spec group {param_path!r}; edit the spec or pick one of its presets in 'component_presets' instead",
                            key=preset_key,
                            path=param_path,
                        )
                    )
                else:
                    _validate_params_map(
                        value,
                        field.get("children") or (),
                        preset_key,
                        diagnostics,
                        components,
                        prefix=param_path,
                        bound_names=frozenset(str(k) for k in (field.get("bind") or {})),
                    )
            else:
                diagnostics.append(
                    _diag(
                        "invalid-group-value",
                        "error",
                        f"Preset {preset_key!r} sets group {param_path!r} to {type(value).__name__}, expected an object",
                        key=preset_key,
                        path=param_path,
                    )
                )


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
) -> list[dict[str, Any]]:
    """Validate what the preset entry ``key`` sets, its ``params`` and ``component_presets``, against the model.

    With ``is_spec`` the entry must also set every required field, as a spec's own presets do.
    """
    diagnostics: list[dict[str, Any]] = []
    groups_by_path: dict[str, Mapping[str, Any]] = {}
    bound_paths: set[str] = set()
    _collect_field_maps(fields, groups_by_path, bound_paths)

    if "params" in entry and entry["params"] is not None:
        params_map = entry["params"]
        if not isinstance(params_map, Mapping):
            diagnostics.append(_diag("invalid-params", "error", f"Preset {key!r} 'params' must be an object", key=key))
        else:
            _validate_params_map(params_map, fields, key, diagnostics, components)
            if is_spec:
                for path in missing_spec_fields(fields, params_map):
                    diagnostics.append(
                        _diag(
                            "spec-missing-field",
                            "error",
                            f"Preset {key!r} is missing required field {path!r}",
                            key=key,
                            path=path,
                        )
                    )
    elif is_spec:
        for path in missing_spec_fields(fields, {}):
            diagnostics.append(
                _diag(
                    "spec-missing-field",
                    "error",
                    f"Preset {key!r} is missing required field {path!r}",
                    key=key,
                    path=path,
                )
            )

    if "component_presets" in entry and entry["component_presets"] is not None:
        cp_map = entry["component_presets"]
        if not isinstance(cp_map, Mapping):
            diagnostics.append(
                _diag(
                    "invalid-component-presets",
                    "error",
                    f"Preset {key!r} 'component_presets' must be an object",
                    key=key,
                )
            )
            return diagnostics
        for raw_path, cp_val in cp_map.items():
            cp_path = str(raw_path)
            if cp_path in bound_paths:
                diagnostics.append(
                    _diag(
                        "bound-param",
                        "warning",
                        f"Preset {key!r} sets component_presets for bound group {cp_path!r}, which bind= overwrites",
                        key=key,
                        path=cp_path,
                    )
                )
            group_field = groups_by_path.get(cp_path)
            if group_field is None or not group_field.get("component_id"):
                diagnostics.append(
                    _diag(
                        "unknown-component-group",
                        "error",
                        f"Preset {key!r} references unknown or unlinked component group {cp_path!r}",
                        key=key,
                        path=cp_path,
                    )
                )
                continue
            comp_id = str(group_field["component_id"])
            bundle = components.get(comp_id)
            comp_role = str(group_field.get("component_role") or (bundle or {}).get("role") or "")
            wanted = cp_val.strip() if isinstance(cp_val, str) else ""
            if wanted == "base":
                if comp_role == "spec":
                    diagnostics.append(
                        _diag(
                            "spec-base-preset",
                            "error",
                            f"Preset {key!r} sets spec group {cp_path!r} to 'base', but a spec has no Base",
                            key=key,
                            path=cp_path,
                        )
                    )
                continue
            if not wanted:
                diagnostics.append(
                    _diag(
                        "unknown-component-preset",
                        "error",
                        f"Preset {key!r} has an empty component preset key for {cp_path!r}",
                        key=key,
                        path=cp_path,
                    )
                )
                continue
            if bundle is not None:
                known_keys = [
                    str(p["key"]) for p in (bundle.get("presets") or ()) if isinstance(p, Mapping) and "key" in p
                ]
                if wanted not in known_keys:
                    have = ", ".join(known_keys) or "none"
                    diagnostics.append(
                        _diag(
                            "unknown-component-preset",
                            "error",
                            f"Preset {key!r}: component {comp_id!r} for {cp_path!r} has no preset {wanted!r} (defines: {have})",
                            key=key,
                            path=cp_path,
                        )
                    )

    return diagnostics


def validate_presets(
    fields: Fields,
    presets_doc: Mapping[str, Any],
    components: Components,
    *,
    is_spec: bool = False,
) -> list[dict[str, Any]]:
    """Validate a `presets.json` document against a model's schema fields and component bundles.

    Pure data-in, data-out diagnostics (`{code, severity, message, key?, path?}`):
    - Top-level: invalid `presets` type, invalid/missing/unknown `preferred`, non-object `"base"` (or `base` / empty presets on a spec), and a warning for missing/generic `base.label` when a non-spec `presets.json` defines entries in `presets`.
    - Per preset: reserved key `"base"`, non-object entry, missing/blank `label`.
    - `params`: unknown field paths, invalid values for groups, and warnings for `bind=`-managed fields and unknown choices.
    - `component_presets`: unknown or unlinked group paths, `"base"` on a spec group, and missing component preset keys.
    """
    diagnostics: list[dict[str, Any]] = []
    raw_presets = presets_doc.get("presets")
    presets_is_valid_map = raw_presets is None or isinstance(raw_presets, Mapping)
    if not presets_is_valid_map:
        diagnostics.append(_diag("invalid-presets", "error", "'presets' in presets.json must be an object"))
    presets: Mapping[str, Any] = raw_presets if isinstance(raw_presets, Mapping) else {}

    if is_spec:
        if "base" in presets_doc and presets_doc.get("base") is not None:
            diagnostics.append(
                _diag(
                    "spec-base-block",
                    "error",
                    "A spec has no Base, so its presets.json must not define a 'base' block",
                )
            )
        if presets_is_valid_map and not presets:
            diagnostics.append(_diag("spec-no-presets", "error", "A spec requires at least one preset in presets.json"))
        preferred = presets_doc.get("preferred")
        if preferred is None or (isinstance(preferred, str) and not preferred.strip()):
            diagnostics.append(
                _diag("missing-preferred", "error", "A spec's presets.json must name a 'preferred' preset")
            )
        elif not isinstance(preferred, str):
            diagnostics.append(_diag("invalid-preferred", "error", "'preferred' in presets.json must be a string"))
        elif presets_is_valid_map and preferred not in presets:
            known = ", ".join(presets) or "none"
            diagnostics.append(
                _diag(
                    "unknown-preferred",
                    "error",
                    f"'preferred' preset {preferred!r} does not exist (defines: {known})",
                    key=preferred,
                )
            )
    else:
        raw_base = presets_doc.get("base")
        if raw_base is not None and not isinstance(raw_base, Mapping):
            diagnostics.append(_diag("invalid-base", "error", "'base' in presets.json must be an object", key="base"))
        elif presets:
            base_map = raw_base if isinstance(raw_base, Mapping) else {}
            base_label = base_map.get("label")
            if not isinstance(base_label, str) or not base_label.strip() or base_label.strip().lower() == "base":
                diagnostics.append(
                    _diag(
                        "missing-base-label",
                        "warning",
                        "Base preset has no descriptive label in presets.json (set 'base.label' instead of leaving it as 'Base')",
                        key="base",
                    )
                )

        if "preferred" in presets_doc and presets_doc.get("preferred") is not None:
            preferred = presets_doc.get("preferred")
            if not isinstance(preferred, str):
                diagnostics.append(_diag("invalid-preferred", "error", "'preferred' in presets.json must be a string"))
            elif preferred.strip():
                if preferred == "base":
                    diagnostics.append(
                        _diag(
                            "invalid-preferred",
                            "error",
                            "'preferred' cannot be 'base' in presets.json (omit 'preferred' to open on Base)",
                            key="base",
                        )
                    )
                elif presets_is_valid_map and preferred not in presets:
                    known = ", ".join(presets) or "none"
                    diagnostics.append(
                        _diag(
                            "unknown-preferred",
                            "error",
                            f"'preferred' preset {preferred!r} does not exist (defines: {known})",
                            key=preferred,
                        )
                    )

    for raw_key, entry in presets.items():
        key = str(raw_key)
        if key == "base":
            diagnostics.append(
                _diag(
                    "reserved-preset-key",
                    "error",
                    "Preset key 'base' is reserved for the model's defaults (use top-level 'base' for metadata)",
                    key=key,
                )
            )
            continue
        if not isinstance(entry, Mapping):
            diagnostics.append(_diag("invalid-preset", "error", f"Preset {key!r} must be an object", key=key))
            continue

        label = entry.get("label")
        if not isinstance(label, str) or not label.strip():
            diagnostics.append(_diag("missing-label", "error", f"Preset {key!r} has no label for the UI", key=key))

        diagnostics.extend(validate_preset_values(fields, key, entry, components, is_spec=is_spec))

    return diagnostics
