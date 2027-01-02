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

from slidercad.presets import LinkError, Resolver, Variables, base_links, missing_spec_fields
from slidercad.presets import prepare_save as prepare_preset_save

from . import errors


def sidecar_path(model_dir: Path, stem: str) -> Path:
    """Project preset file for a model (docs/MODEL_CONTRACT.md, file scoping)."""
    return model_dir / ("presets.json" if model_dir.name == stem else f"{stem}.presets.json")


def resolve_all(body: Mapping[str, Any]) -> dict[str, Any]:
    """Every preset's values and links, for a model and for each component it uses.

    A component preset's values leave out the pins of the group that holds it, which differ
    from one group to the next; the UI lays them over the values it is given. Links are as the
    model sees them: `<library id>/<name>` for a variable of another library than its own.
    Hidden links count toward the impact of a variable change but stay out of editable links.
    """
    defaults, fields, components = _model(body)
    presets = _presets(body.get("presets"))
    resolver = Resolver(components, _variables(body))
    model = resolver.model(defaults, fields, base_links(presets))
    resolved = {preset["key"]: resolver.resolve(model, preset) for preset in presets}
    # A saved number can conceal a Base or component link. Revert must show what will replace it.
    below = {
        preset["key"]: resolver.resolve(model, {**preset, "user_layer": None})
        for preset in presets
        if preset.get("user_layer")
    }
    by_component = {
        component_id: {
            preset["key"]: resolver.resolve_component(component_id, preset["key"])
            for preset in _presets(bundle.get("presets"))
        }
        for component_id, bundle in components.items()
    }
    return {
        "ok": True,
        "below": {key: {"params": given.values, "links": given.links} for key, given in below.items()},
        "group_starts": {
            path: {"params": given.values, "links": given.links} for path, given in resolver.group_starts(model).items()
        },
        "presets": {key: given.values for key, given in resolved.items()},
        "components": {
            component_id: {key: given.values for key, given in presets.items()}
            for component_id, presets in by_component.items()
        },
        "preset_errors": {key: "; ".join(given.problems) for key, given in resolved.items() if given.problems},
        "preset_links": {key: given.links for key, given in resolved.items()},
        "preset_hidden_links": {key: given.hidden_links for key, given in resolved.items()},
        "component_links": {
            component_id: {key: given.links for key, given in presets.items()}
            for component_id, presets in by_component.items()
        },
        "variable_overrides": {key: given.overridden for key, given in resolved.items()},
        "component_overrides": {
            component_id: {key: given.overridden for key, given in presets.items()}
            for component_id, presets in by_component.items()
        },
    }


def prepare_save(body: Mapping[str, Any]) -> dict[str, Any]:
    """What saving the UI's current values as a preset stores, before Go diffs and writes it.

    See `slidercad.presets.prepare_save` for the answer. With `below`, the library preset a user's
    changes sit on, they are measured against that preset instead of the model's defaults.
    """
    defaults, fields, components = _model(body)
    params = _mapping(body.get("params"), "params")
    links = _mapping(body.get("links"), "links")
    scope = body.get("scope") or "user"
    if scope not in ("user", "library"):
        raise errors.HttpError(400, "scope must be 'user' or 'library'")
    if bool(body.get("is_spec")):
        missing = missing_spec_fields(fields, params, use_labels=True)
        if missing:
            raise errors.HttpError(422, f"Fill in required field(s) before saving: {', '.join(missing)}")
        if links:
            raise errors.HttpError(422, "A spec's fields cannot be linked to variables")
    try:
        prepared = prepare_preset_save(
            defaults,
            fields,
            components,
            params,
            {str(k): str(v) for k, v in _mapping(body.get("component_presets"), "component_presets").items()},
            links,
            base=_mapping(body.get("base_links"), "base_links"),
            below=_mapping(body.get("below"), "below") or None,
            variables=_variables(body),
            to_library=scope == "library",
        )
    except LinkError as exc:
        raise errors.HttpError(422, str(exc)) from exc
    return {"ok": True, **prepared._asdict()}


def _variables(body: Mapping[str, Any]) -> Variables:
    effective, library = (
        {
            library_id: _mapping(numbers, f"{name}.{library_id}")
            for library_id, numbers in _mapping(body.get(name), name).items()
        }
        for name in ("variables", "library_variables")
    )
    return Variables(str(body.get("library_id") or ""), effective, library)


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
