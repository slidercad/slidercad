"""`slidercad-cli show`: one item of a library in full, which is what it takes to reuse it."""

from __future__ import annotations

import json
import re
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad_worker.state import WorkerState

from . import evaluate, items, workspace

# What a parameter's entry keeps from its schema field, besides its path.
PARAMETER_KEYS = (
    "label",
    "type",
    "default",
    "unit",
    "min",
    "max",
    "step",
    "choices",
    "nullable",
    "hidden",
    "when",
    "dynamic",
    "description",
)

# How `show` words a keyword whose value is a function of the model's parameters.
DYNAMIC_NOTES = {
    "min": "min set by the model",
    "max": "max set by the model",
    "when": "shown when the model says so",
    "compatible": "presets filtered by the model",
    "preset": "Auto: preset chosen by the model",
}


def _normalize_tags(raw: Any) -> list[str]:
    """Trim, deduplicate by lowercase slug keeping first-seen label, and sort case-insensitively."""
    if not isinstance(raw, list):
        return []
    by_slug: dict[str, str] = {}
    for item in raw:
        if not isinstance(item, str):
            continue
        label = item.strip()
        slug = re.sub(r"[^a-z0-9]+", "-", label.lower()).strip("-")
        if slug and slug not in by_slug:
            by_slug[slug] = label
    return sorted(by_slug.values(), key=str.casefold)


def _preset(key: str, raw: Mapping[str, Any], preferred: bool) -> dict[str, Any]:
    verification = raw.get("verification")
    return {
        "key": key,
        "label": str(raw.get("label") or ("Base" if key == "base" else key)),
        "description": str(raw.get("description") or ""),
        "tags": _normalize_tags(raw.get("tags")),
        "preferred": preferred,
        "verification": str(verification.get("status") or "") if isinstance(verification, Mapping) else "",
        "params": raw.get("params") if isinstance(raw.get("params"), Mapping) else {},
    }


def _read_presets(presets_path: Path, is_spec: bool) -> tuple[list[str], list[dict[str, Any]], str]:
    """Tags, presets and any error from a presets.json. A spec has no base preset."""
    doc, error = workspace.read_presets_file(presets_path)
    if error or doc is None:
        return [], [], error
    preferred = str(doc.get("preferred") or "").strip()
    presets: list[dict[str, Any]] = []
    if not is_spec:
        base = doc.get("base")
        presets.append(_preset("base", base if isinstance(base, Mapping) else {}, preferred in ("", "base")))
    raw_presets = doc.get("presets")
    if isinstance(raw_presets, Mapping):
        presets.extend(
            _preset(str(key), raw, preferred == str(key))
            for key, raw in raw_presets.items()
            if isinstance(raw, Mapping)
        )
    if is_spec and not preferred and presets:
        presets[0]["preferred"] = True
    return _normalize_tags(doc.get("tags")), presets, ""


def _parameters(
    fields: Sequence[Mapping[str, Any]],
    prefix: str = "",
    optional_group: bool = False,
) -> Iterator[dict[str, Any]]:
    """Every parameter in order, by path. What a linked component or spec holds is left to its own `show`."""
    for field in fields:
        path = f"{prefix}{field['name']}"
        if field.get("component_id"):
            continue
        if field.get("type") == "group":
            yield from _parameters(
                field.get("children") or (),
                f"{path}.",
                optional_group=optional_group or bool(field.get("nullable")),
            )
            continue
        entry = {"path": path, **{key: field[key] for key in PARAMETER_KEYS if field.get(key) is not None}}
        if optional_group:
            entry["optional_group"] = True
        yield entry
        item = field.get("item")
        if isinstance(item, Mapping) and not item.get("component_id"):
            yield from _parameters(item.get("children") or (), f"{path}[].")


def _library_root(state: WorkerState, item: Mapping[str, Any]) -> Path:
    return next(Path(lib["root"]) for lib in state.libraries if lib["id"] == item["library_id"])


def run_show(
    target: str,
    *,
    preset: str | None = None,
    settings: Sequence[str] = (),
    extra_libraries: Sequence[str | Path] = (),
    config_path: Path | None = None,
) -> dict[str, Any]:
    """Everything about the item at path `target`, or with that ID.

    With a `preset` or any `PATH=VALUE` in `settings`, also what the model answers for those values.
    """
    is_path = Path(target).expanduser().exists()
    state, resolved = workspace.build_workspace([target] if is_path else [], extra_libraries, config_path=config_path)
    item = items.find_item(state, target, resolved[0] if is_path else None)
    path = Path(item["path"])
    evaluating = preset is not None or bool(settings)
    if evaluating and item["kind"] not in ("model", "component"):
        raise workspace.SetupError(
            f"--preset and --with are for a model or component, and {item['id']} is a {item['kind']}"
        )
    if item["kind"] == "helper":
        return {"version": 1, **item, "definitions": items.public_definitions(path)}

    meta = state.models[item["id"]]
    readme = path.parent / "README.md"
    has_readme = path.stem == path.parent.name and readme.is_file()
    presets_path = Path(str(meta["presets_path"]))
    result: dict[str, Any] = {
        "version": 1,
        **item,
        "readme": str(readme) if has_readme else "",
        "presets_file": str(presets_path) if presets_path.is_file() else "",
        "entrypoint": str(meta.get("entrypoint") or ""),
        "params_class": str(meta.get("params_class") or ""),
        "has_preview": bool(meta.get("has_preview")),
        "tags": [],
        "parameters": [],
        "presets": [],
        "links": [],
    }
    if item["kind"] == "script" or item["error"]:
        return result
    result["tags"], result["presets"], result["error"] = _read_presets(presets_path, item["kind"] == "spec")
    try:
        fields = state.get_schema(item["id"]).get("fields") or ()
    except Exception as exc:
        result["error"] = workspace.import_error_message(exc, _library_root(state, item))
        return result
    result["parameters"] = list(_parameters(fields))
    result["links"] = items.component_links(state, fields)
    if evaluating and not result["error"]:
        try:
            result["evaluated"] = evaluate.evaluate(state, meta, fields, preset, settings)
        except workspace.SetupError:
            raise
        except Exception as exc:
            result["error"] = f"Could not evaluate these values: {exc}"
    return result


def _condition(when: Mapping[str, Any]) -> str:
    def options(value: Any) -> str:
        return " or ".join(map(str, value)) if isinstance(value, list) else str(value)

    return " and ".join(f"{name} is {options(value)}" for name, value in when.items())


def _parameter_lines(parameter: Mapping[str, Any], is_spec: bool) -> list[str]:
    details = [str(parameter["type"])]
    if "choices" in parameter:
        details.append(" | ".join(map(str, parameter["choices"])))
    low, high, step = (parameter.get(key) for key in ("min", "max", "step"))
    if limits := evaluate.limits_text(low, high):
        details.append(limits)
    if step is not None and parameter["type"] == "float":
        details.append(f"step {step}")
    if parameter.get("hidden"):
        details.append("not shown in the app")
    if isinstance(parameter.get("when"), Mapping):
        details.append(f"only when {_condition(parameter['when'])}")
    details.extend(DYNAMIC_NOTES[keyword] for keyword in parameter.get("dynamic") or ())

    unit = parameter.get("unit") or ""
    default = parameter.get("default")
    if is_spec:
        if parameter.get("optional_group"):
            details.append("optional group")
        elif parameter.get("nullable"):
            details.append("optional")
        value = f" ({unit})" if unit else ""  # Its values are in its presets.
    elif default is None:
        value = f" = None ({unit})" if unit else " = None"
    else:
        value = f" = {default} {unit}".rstrip()
    lines = [f"  {parameter['path']}{value}  [{', '.join(details)}]"]
    if parameter.get("description"):
        lines.append(f"      {parameter['description']}")
    return lines


def _flat_spec_values(params: Mapping[str, Any], prefix: str = "") -> list[str]:
    """Flatten nested group dicts into `group.field = value` items for spec preset display."""
    out: list[str] = []
    for name, value in params.items():
        path = f"{prefix}{name}"
        if isinstance(value, Mapping):
            out.extend(_flat_spec_values(value, f"{path}."))
        else:
            out.append(f"{path} = {value}")
    return out


def _preset_lines(preset: Mapping[str, Any], is_spec: bool) -> list[str]:
    notes = ["opens first"] if preset["preferred"] else []
    if preset["verification"] not in ("", "unverified"):
        notes.append(preset["verification"])
    about = f": {preset['description']}" if preset["description"] else ""
    noted = f" ({', '.join(notes)})" if notes else ""
    lines = [f"  {preset['key']}{noted}  {preset['label']}{about}"]
    if is_spec:
        lines.append(f"      {', '.join(_flat_spec_values(preset['params']))}")
    return lines


def _link_line(link: Mapping[str, Any]) -> str:
    preset = f", preset {link['preset']}" if link["preset"] else ""
    notes = [DYNAMIC_NOTES[k] for k in link["dynamic"] if k in ("compatible", "preset")]
    filtered = f" ({', '.join(notes)})" if notes else ""
    return f"  {link['group']}: {link['kind']} {link['id']}{preset}{filtered}"


def format_text(payload: Mapping[str, Any]) -> str:
    """What it is and where, then its parameters, presets and links, or the code a helper offers."""
    is_spec = payload["kind"] == "spec"
    facts = {
        "Type": f"{payload['kind']}, {items.KIND_BY_KEY[payload['kind']].meaning}",
        "ID": payload["id"],
        "File": payload["path"],
        "README": payload.get("readme"),
        "Presets file": payload.get("presets_file"),
        "Parameters": payload.get("params_class"),
        "Builds with": payload.get("entrypoint"),
        "Tags": ", ".join(payload.get("tags") or ()),
        "Error": payload["error"],
    }
    lines = [payload["name"]]
    if payload["description"]:
        lines.append(payload["description"])
    lines.append("")
    lines.extend(f"{f'{name}:':<14}{value}" for name, value in facts.items() if value)

    def section(title: str, body: list[str]) -> None:
        if body:
            lines.extend(["", title, *body])

    section("PARAMETERS", [line for p in payload.get("parameters") or () for line in _parameter_lines(p, is_spec)])
    section("PRESETS", [line for p in payload.get("presets") or () for line in _preset_lines(p, is_spec)])
    section("USES", [_link_line(link) for link in payload.get("links") or ()])
    section(
        "DEFINES",
        [
            line
            for d in payload.get("definitions") or ()
            for line in (f"  {d['signature']}", f"      {d['description']}")
            if line.strip()
        ],
    )
    if evaluated := payload.get("evaluated"):
        title = ", ".join([f"WITH PRESET {evaluated['preset']}", *evaluated["with"]])
        section(title, evaluate.format_lines(evaluated["fields"]))
    return "\n".join(lines)


def run(args: Any) -> int:
    """CLI entrypoint for `slidercad-cli show`: 1 when the item could not be read in full."""
    payload = run_show(args.target, preset=args.preset, settings=args.settings, extra_libraries=args.library)
    print(json.dumps(payload, indent=2, ensure_ascii=False) if args.json else format_text(payload))
    return 1 if payload["error"] else 0
