"""The worker's side of presets: where a model's presets.json lives, and the preset endpoints.

The Go side stores presets and ``slidercad.presets`` says what they mean. The endpoints run that
engine on data Go sends (the model's schema, its components' bundles and the stored presets), so
they read no file, import no model and take no lock: picking or saving a preset never waits for
a CAD build.
"""

from __future__ import annotations

from collections.abc import Mapping
from pathlib import Path
from typing import Any

from slidercad.presets import (
    clean_and_validate_save_links,
    effective_links,
    linkable_field_types,
    missing_spec_fields,
    normalize_component_presets,
    resolve_component_preset,
    resolve_preset,
    save_baseline,
    strip_bound,
    validate_preset_links,
)

from . import errors


def sidecar_path(model_dir: Path, stem: str) -> Path:
    """Project preset file for a model (docs/MODEL_CONTRACT.md, file scoping)."""
    return model_dir / ("presets.json" if model_dir.name == stem else f"{stem}.presets.json")


def resolve_all(body: Mapping[str, Any]) -> dict[str, Any]:
    """Every preset's values, for a model and for each component it links.

    A component preset's values leave out the pins of the group that holds it, which differ
    from one group to the next; the UI lays them over the values it is given.
    """
    defaults, fields, components = _model(body)
    variables = _mapping(body.get("variables"), "variables")
    presets: dict[str, Any] = {}
    preset_links: dict[str, dict[str, str]] = {}
    preset_errors: dict[str, str] = {}
    for p in _presets(body.get("presets")):
        key = p["key"]
        resolved = resolve_preset(defaults, fields, p, components, variables=variables)
        presets[key] = resolved
        if links := effective_links(fields, p, components, resolved=resolved):
            preset_links[key] = links
        if link_errs := validate_preset_links(fields, p, components, variables, resolved_values=resolved):
            preset_errors[key] = "; ".join(link_errs)
    by_component = {
        component_id: {
            p["key"]: resolve_component_preset(component_id, p["key"], components, variables=variables)
            for p in _presets(bundle.get("presets"))
        }
        for component_id, bundle in components.items()
    }
    return {
        "ok": True,
        "presets": presets,
        "components": by_component,
        "preset_links": preset_links,
        "preset_errors": preset_errors,
    }


def _apply_linked_values(
    params: dict[str, Any],
    fields: list[Any],
    components: Mapping[str, Any],
    links: Mapping[str, str],
    variables: Mapping[str, Any],
) -> dict[str, Any]:
    """Ensure ``params`` holds the exact resolved numeric values for every linked field."""
    if not links:
        return params
    linkable = linkable_field_types(fields, components)
    out = dict(params)
    for path, var_name in links.items():
        if var_name not in variables or path not in linkable:
            continue
        val = variables[var_name]
        resolved_val: int | float = int(val) if linkable[path] == "int" else float(val)
        *parents, leaf = path.split(".")
        curr: dict[str, Any] = out
        ok = True
        for seg in parents:
            nxt = curr.get(seg)
            if not isinstance(nxt, dict):
                ok = False
                break
            nxt_copy = dict(nxt)
            curr[seg] = nxt_copy
            curr = nxt_copy
        if ok:
            curr[leaf] = resolved_val
    return out


def prepare_save(body: Mapping[str, Any]) -> dict[str, Any]:
    """What saving the UI's current values as a preset stores, before Go diffs and writes it.

    Returns the ``component_presets`` worth keeping, the ``baseline`` they imply (what the
    preset's sparse ``params`` are measured against), the cleaned ``links``, and the values
    without the ``bind=`` fields, which a preset never stores. With ``below``, the library preset
    a user's changes sit on, both are measured against that preset instead of the model's defaults.
    """
    defaults, fields, components = _model(body)
    params = _mapping(body.get("params"), "params")
    variables = _mapping(body.get("variables"), "variables")
    raw_links = _mapping(body.get("links"), "links")
    if bool(body.get("is_spec")):
        missing = missing_spec_fields(fields, params, use_labels=True)
        if missing:
            raise errors.HttpError(422, f"Fill in required field(s) before saving: {', '.join(missing)}")
    cleaned_links, link_errors = clean_and_validate_save_links(fields, raw_links, params, components, variables)
    if link_errors:
        raise errors.HttpError(422, "; ".join(link_errors))
    params = _apply_linked_values(params, fields, components, cleaned_links, variables)
    chosen = {str(k): str(v) for k, v in _mapping(body.get("component_presets"), "component_presets").items()}
    below = _mapping(body.get("below"), "below") or None
    kept = normalize_component_presets(chosen, params, defaults, fields, components, below)
    return {
        "ok": True,
        "component_presets": kept,
        "baseline": save_baseline(defaults, fields, kept, components, below, variables=variables),
        "params": strip_bound(params, fields),
        "links": cleaned_links,
    }


def _model(body: Mapping[str, Any]) -> tuple[dict[str, Any], list[Any], dict[str, Any]]:
    fields = body.get("fields")
    if fields is None:
        fields = []
    if not isinstance(fields, list):
        raise errors.HttpError(400, "fields must be a list")
    return _mapping(body.get("defaults"), "defaults"), fields, _mapping(body.get("components"), "components")


def _mapping(value: Any, name: str) -> dict[str, Any]:
    if value is None:
        return {}
    if not isinstance(value, dict):
        raise errors.HttpError(400, f"{name} must be an object")
    return value


def _presets(value: Any) -> list[dict[str, Any]]:
    if value is None:
        return []
    if not isinstance(value, list) or not all(isinstance(p, dict) and isinstance(p.get("key"), str) for p in value):
        raise errors.HttpError(400, "presets must be a list of objects with a key")
    return value
