"""`slidercad-cli show`: one item of a library in full, which is what it takes to reuse it."""

from __future__ import annotations

import json
import keyword
import re
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad._variables import VariablesError
from slidercad.layouts import ASSEMBLED

from slidercad_worker.state import WorkerState

from . import current, evaluate, items, presets, variables, workspace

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
    "callout",
    "description",
)

# How `show` words a keyword whose value is a function of the model's parameters.
DYNAMIC_NOTES = {
    "min": "min set by the model",
    "max": "max set by the model",
    "when": "shown when the model says so",
    "compatible": "presets filtered by the model",
    "preset": "Auto: preset chosen by the model",
    "callout": "callout set by the model",
}

# How many characters of values a line of text output holds before it only counts the rest.
MAX_VALUES_WIDTH = 100
# How many presets of a linked component or spec text output names before it only counts the rest.
MAX_LINK_PRESETS = 8


def _preset(
    preset: Mapping[str, Any],
    opens_on: str,
    overrides: Sequence[Mapping[str, Any]],
    user_verification: Mapping[str, str],
) -> dict[str, Any]:
    verification = preset.get("verification") or {}
    if overrides:
        # The library's is about its own values, which the user's variables have changed.
        verification = user_verification
    out: dict[str, Any] = {
        "key": preset["key"],
        "label": preset["label"],
        "description": preset.get("description") or "",
        "source": preset["source"],
        "tags": preset.get("tags") or [],
        "preferred": preset["key"] == opens_on,
        "verification": str(verification.get("status") or ""),
        "params": preset.get("params") or {},
        "component_presets": preset.get("component_presets") or {},
    }
    if links := preset.get("links"):
        out["links"] = dict(links)
    if layer := preset.get("user_layer"):
        out["user_layer"] = layer
    if overrides:
        out["variable_overrides"] = list(overrides)
    return out


def _with_variable_overrides(
    state: WorkerState, meta: Mapping[str, Any], known: workspace.ModelPresets
) -> list[dict[str, Any]]:
    """The entry of each preset, with the library's variables in it that the user has given another value."""
    engine = workspace.engine(state, meta, known.listing)
    return [
        _preset(
            entry,
            known.opens_on,
            engine.case(entry).variable_overrides(),
            known.user_verifications.get(entry["key"], {}),
        )
        for entry in known.listing
    ]


def _parameters(
    fields: Sequence[Mapping[str, Any]],
    defaults: Mapping[str, Any],
    prefix: str = "",
    optional_group: bool = False,
) -> Iterator[dict[str, Any]]:
    """Every parameter in order, by path. What a linked component or spec holds is left to its own `show`.

    `defaults` are the model's. A field's own default is that of its class, which `group(params=...)` can change.
    """
    for field in fields:
        path = f"{prefix}{field['name']}"
        if field.get("component_id"):
            continue
        if field.get("type") == "group":
            yield from _parameters(
                field.get("children") or (),
                defaults.get(field["name"]) or field.get("group_defaults") or {},
                f"{path}.",
                optional_group=optional_group or bool(field.get("nullable")),
            )
            continue
        known = {**field, "default": defaults.get(field["name"], field.get("default"))}
        entry = {"path": path, **{key: known[key] for key in PARAMETER_KEYS if known.get(key) is not None}}
        if optional_group:
            entry["optional_group"] = True
        yield entry
        item = field.get("item")
        if isinstance(item, Mapping) and not item.get("component_id"):
            yield from _parameters(item.get("children") or (), {}, f"{path}[].")


def _library_root(state: WorkerState, item: Mapping[str, Any]) -> Path:
    return next(Path(lib["root"]) for lib in state.libraries if lib["id"] == item["library_id"])


def _import_statement(item: Mapping[str, Any], meta: Mapping[str, Any]) -> str:
    """The line that brings a component or spec into another file of its library, or "" when none can.

    `create` is named the same in every file, so it is imported under a name of the component's own.
    """
    path = Path(item["path"])
    segments = list(Path(item["file"]).with_suffix("").parts)
    # The package <name>/ gives what <name>/<name>.py holds, when it has an __init__.py to do so.
    if segments[-2:-1] == [path.stem] and (path.parent / "__init__.py").is_file():
        segments.pop()
    if not all(segment.isidentifier() and not keyword.iskeyword(segment) for segment in segments):
        return ""
    names = [meta["params_class"]] if meta.get("params_class") else []
    if meta.get("entrypoint"):
        names.append(f"{meta['entrypoint']} as create_{path.stem}")
    return f"from {'.'.join(segments)} import {', '.join(names)}" if names else ""


def run_show(
    target: str,
    *,
    preset: str | None = None,
    settings: Sequence[str] = (),
    open_model: current.OpenModel | None = None,
    extra_libraries: Sequence[str | Path] = (),
    config_path: Path | None = None,
) -> dict[str, Any]:
    """Everything about the item at path `target`, or with that ID.

    With a `preset` or any `PATH=VALUE` in `settings`, also what the model answers for those values. With
    `open_model`, the model on screen in SliderCAD, `target` is its ID, and its preset and values are used.
    """
    is_path = open_model is None and Path(target).expanduser().exists()
    state, resolved = workspace.build_workspace([target] if is_path else [], extra_libraries, config_path=config_path)
    item = items.find_item(state, target, resolved[0] if is_path else None)
    path = Path(item["path"])
    has_geometry = item["kind"] in ("model", "component")
    evaluating = preset is not None or bool(settings)
    if evaluating and not has_geometry:
        raise workspace.SetupError(
            f"--preset and --with are for a model or component, and {item['id']} is a {item['kind']}"
        )
    if item["kind"] == "helper":
        return {
            "version": 1,
            **item,
            "definitions": items.public_definitions(path),
            "used_by": items.used_by(state, item),
        }

    meta = state.models[item["id"]]
    readme = path.parent / "README.md"
    has_readme = path.stem == path.parent.name and readme.is_file()
    result: dict[str, Any] = {
        "version": 1,
        **item,
        "readme": str(readme) if has_readme else "",
        "presets_file": "",
        "user_presets_file": "",
        "new_presets_file": "",
        "entrypoint": str(meta.get("entrypoint") or ""),
        "params_class": str(meta.get("params_class") or ""),
        "has_preview": bool(meta.get("has_preview")),
        "tags": [],
        "parameters": [],
        "presets": [],
        "layouts": [],
        "links": [],
    }
    if item["kind"] in ("component", "spec"):
        result["used_by"] = items.used_by(state, item)
        if statement := _import_statement(item, meta):
            result["import"] = statement
    changed: list[str] = []
    if open_model is not None:
        result["current"] = {"preset": open_model.preset, "changed": changed}
        if open_model.links:
            result["current"]["links"] = dict(open_model.links)
        if open_model.layout:
            result["current"]["layout"] = open_model.layout
        if open_model.error:
            result["current"]["error"] = current.screen_error(open_model.error, state)
    if item["kind"] == "script" or item["error"]:
        return result

    library_file, user_file = Path(str(meta["presets_path"])), workspace.user_presets_file(state, meta)
    to_user = state.libraries.by_id[meta["library_id"]]["new_presets"] == "user"
    result["presets_file"] = str(library_file) if library_file.is_file() else ""
    result["user_presets_file"] = str(user_file or "")
    result["new_presets_file"] = str(user_file if to_user else library_file)

    listing: list[dict[str, Any]] = []
    try:
        known = workspace.model_presets(state, meta)
        listing, result["tags"] = known.listing, known.tags
        result["presets"] = [_preset(entry, known.opens_on, [], {}) for entry in listing]
    except ValueError as exc:
        result["error"] = str(exc)
    try:
        schema = state.get_schema(item["id"])
    except Exception as exc:
        result["error"] = workspace.import_error_message(exc, _library_root(state, item))
        return result
    fields = schema.get("fields") or ()
    result["parameters"] = list(_parameters(fields, schema.get("defaults") or {}))
    result["layouts"] = schema.get("layouts") or []
    if open_model is not None and result["layouts"]:
        result["current"]["layout"] = open_model.layout
    result["links"] = items.component_links(state, fields, schema.get("defaults"))
    if has_geometry and not result["error"]:
        try:
            result["presets"] = _with_variable_overrides(state, meta, known)
        except VariablesError as exc:
            result["error"] = str(exc)
        except Exception:
            pass  # A component's presets cannot be read. `check` says why, and the rest is still known.

    # Without its values, which the app may still be loading, there is the rest to show.
    if open_model is not None and (open_model.preset or settings) and not result["error"]:
        try:
            preset, changed = current.resolve_state(state, meta, open_model, listing=listing)
        except ValueError as exc:
            result["error"] = str(exc)
            return result
        except Exception as exc:
            result["error"] = f"Could not compare what is on screen with its preset: {exc}"
            return result
        result["current"]["changed"] = changed
        evaluating = has_geometry
    if evaluating and not result["error"]:
        try:
            open_links = open_model.links if open_model is not None else None
            result["evaluated"] = evaluate.evaluate(
                state, meta, preset, settings, on_screen=changed, open_links=open_links
            )
        except workspace.SetupError:
            raise
        except Exception as exc:
            # What is on screen can be a moment behind the files, which is no reason to show nothing.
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
    if callout := parameter.get("callout"):
        lines.append(evaluate.callout_line(callout))
    return lines


def _flat_values(params: Mapping[str, Any], prefix: str = "") -> list[str]:
    """Nested group dicts as `group.field = value` items, for a preset's own line."""
    out: list[str] = []
    for name, value in params.items():
        path = f"{prefix}{name}"
        if isinstance(value, Mapping):
            out.extend(_flat_values(value, f"{path}."))
        else:
            out.append(f"{path} = {value}")
        if value == {}:
            out.append(f"{path} = {{}}")
    return out


def _override_values(layer: Mapping[str, Any]) -> list[str]:
    """What a preset, or the user's changes to one, sets: the presets it picks, its values, and its links."""
    links = [f"{path} = ={var}" for path, var in (layer.get("links") or {}).items()]
    return [*_flat_values(layer.get("component_presets") or {}), *_flat_values(layer.get("params") or {}), *links]


def _values_line(values: Sequence[str]) -> str:
    """As many of `values` as fit on one line, and how many more there are."""
    values = [" ".join(value.splitlines()) for value in values]
    text = more = ""
    for shown in range(len(values), 0, -1):
        text = ", ".join(values[:shown])
        more = f", +{len(values) - shown} more" if shown < len(values) else ""
        if len(text) + len(more) <= MAX_VALUES_WIDTH:
            return f"{text}{more}"
    return f"{text[: MAX_VALUES_WIDTH - len(more) - 3].rstrip()}...{more}"


def _origin(preset: Mapping[str, Any]) -> str:
    return presets.origin(preset, has_overrides=bool(preset.get("variable_overrides")))


def _preset_lines(preset: Mapping[str, Any], is_spec: bool) -> list[str]:
    notes = ["opens first"] if preset["preferred"] else []
    if preset["verification"] not in ("", "unverified"):
        notes.append(preset["verification"])
    if origin := _origin(preset):
        notes.append(origin)
    about = f": {preset['description']}" if preset["description"] else ""
    noted = f" ({', '.join(notes)})" if notes else ""
    lines = [f"  {preset['key']}{noted}  {preset['label']}{about}"]
    if is_spec:
        lines.append(f"      {', '.join(_flat_values(preset['params']))}")
    elif values := _override_values(preset):
        lines.append(f"      {_values_line(values)}")
    if changes := preset.get("user_layer"):
        lines.append(f"      User changes: {', '.join(_override_values(changes))}")
    if overrides := preset.get("variable_overrides"):
        lines.append(f"      User variables: {'; '.join(variables.override_texts(overrides))}")
    return lines


def _layout_lines(layout: Mapping[str, Any]) -> list[str]:
    placed = "" if layout["arrange"] else "  [not arranged]"
    lines = [f"  {layout['key']}  {layout['label']}{placed}"]
    if layout["description"]:
        lines.append(f"      {layout['description']}")
    return lines


def _link_flags(link: Mapping[str, Any]) -> list[str]:
    """Whether the group is there at all: optional, off to start with, or only under a condition."""
    flags: list[str] = []
    if link.get("nullable") and "preset" not in link["dynamic"]:  # An Auto spec is never off.
        flags.append("optional")
    if link.get("enabled") is False:
        flags.append("off by default")
    if when := link.get("when"):
        flags.append(f"only when {_condition(when)}")
    if "when" in link["dynamic"]:
        flags.append(DYNAMIC_NOTES["when"])
    return flags


def _link_lines(link: Mapping[str, Any]) -> list[str]:
    preset = f", preset {link['preset']}" if link["preset"] else ""
    notes = [f"bound to {link['bound_to']}"] if link.get("bound_to") else []
    notes.extend(DYNAMIC_NOTES[k] for k in link["dynamic"] if k in ("compatible", "preset", "callout"))
    noted = f" ({', '.join(notes)})" if notes else ""
    flags = _link_flags(link)
    flagged = f"  [{', '.join(flags)}]" if flags else ""
    lines = [f"  {link['group']}: {link['kind']} {link['id']}{preset}{noted}{flagged}"]
    if callout := link.get("callout"):
        lines.append(evaluate.callout_line(callout))
    if bind := link.get("bind"):
        lines.append(f"      bind: {', '.join(f'{child}={parent}' for child, parent in bind.items())}")
    if pinned := link.get("pinned_params"):
        lines.append(f"      pinned: {_values_line(_flat_values(pinned))}")
    if keys := link["presets"]:
        more = f", +{len(keys) - MAX_LINK_PRESETS} more" if len(keys) > MAX_LINK_PRESETS else ""
        lines.append(f"      presets: {', '.join(keys[:MAX_LINK_PRESETS])}{more}")
    return lines


def _where_presets_are(payload: Mapping[str, Any]) -> dict[str, str]:
    """The files its presets are in, there or not, and which of them the app would add a new one to."""
    new_file = payload.get("new_presets_file")
    if not new_file:
        return {}
    user_file = payload["user_presets_file"]
    is_new = "" if user_file and Path(user_file).is_file() else " (none yet)"
    return {
        "Presets file": payload["presets_file"] or "none yet",
        "User presets": f"{user_file}{is_new}" if user_file else "",
        "New presets": "go in the user presets file" if new_file == user_file else f"go in {new_file}",
    }


def _changed_text(setting: str) -> str:
    """`PATH=VALUE` for a list of them: a value that would not stand apart there is quoted, as in JSON."""
    path, _, value = setting.partition("=")
    if value and not re.search(r'[\s,"]', value):
        return setting
    try:
        is_list = isinstance(json.loads(value), list)
    except ValueError:
        is_list = False
    # Its brackets already hold a list together, and quotes would make it look like text.
    return setting if is_list else f"{path}={json.dumps(value, ensure_ascii=False)}"


def _current_lines(payload: Mapping[str, Any]) -> list[str]:
    """What is on screen, first: which model it is, its file, and how its values differ from its preset."""
    lines = [f"Current model in SliderCAD: {payload['name']}", f"File:           {payload['path']}"]
    key, changed = payload["current"]["preset"], payload["current"]["changed"]
    if entry := next((entry for entry in payload["presets"] if entry["key"] == key), None):
        about = [key, f'"{entry["label"]}"', _origin(entry)]
        lines.append(f"Preset:         {', '.join(filter(None, about))}")
        lines.append(f"Changed values: {', '.join(map(_changed_text, changed)) or 'none'}")
    if current_links := payload["current"].get("links"):
        evaluated = payload.get("evaluated")
        by_path = {f["path"]: f for f in (evaluated or {}).get("fields") or ()}
        parts = []
        for field_path, var_name in current_links.items():
            info = by_path.get(field_path)
            if evaluated is not None and (info is None or not info.get("linked_variable")):
                continue
            if info and info.get("value") is not None:
                unit = f" {info['unit']}" if info.get("unit") else ""
                shipped = f", {info['library_value']}{unit} in the library" if "library_value" in info else ""
                parts.append(f"{field_path} = {var_name} ({info['value']}{unit}{shipped})")
            else:
                parts.append(f"{field_path} = {var_name}")
        if parts:
            lines.append(f"Linked fields:  {', '.join(parts)}")
    if (key := payload["current"].get("layout")) is not None:
        label = next((layout["label"] for layout in payload["layouts"] if layout["key"] == key), "")
        lines.append(f"Layout:         {key or ASSEMBLED}" + (f', "{label}"' if label else ""))
    if error := payload["current"].get("error"):
        lib_root = Path(payload["path"]).parents[len(Path(payload["file"]).parts) - 1]
        lines.extend(current.error_lines(error, lib_root))
    return lines


def format_text(payload: Mapping[str, Any]) -> str:
    """What it is and where, then its parameters, presets and links, or the code a helper offers, and what uses it."""
    is_spec = payload["kind"] == "spec"
    is_current = "current" in payload
    facts = {
        "Type": f"{payload['kind']}, {items.KIND_BY_KEY[payload['kind']].meaning}",
        "ID": payload["id"],
        "File": "" if is_current else payload["path"],
        "README": payload.get("readme"),
        **_where_presets_are(payload),
        "Parameters": payload.get("params_class"),
        "Builds with": payload.get("entrypoint"),
        "Import": payload.get("import"),
        "Tags": ", ".join(payload.get("tags") or ()),
        "Error": payload["error"],
    }
    lines = [*_current_lines(payload), ""] if is_current else [payload["name"]]
    if payload["description"]:
        lines.append(payload["description"])
    if lines[-1]:
        lines.append("")
    lines.extend(f"{f'{name}:':<14}{value}" for name, value in facts.items() if value)

    def section(title: str, body: list[str]) -> None:
        if body:
            lines.extend(["", title, *body])

    values: tuple[str, list[str]] = ("", [])
    if evaluated := payload.get("evaluated"):
        title = ", ".join([f"WITH PRESET {evaluated['preset']}", *evaluated["with"]])
        values = (title, evaluate.format_lines(evaluated["fields"]))
    if is_current:
        section(*values)  # What is on screen is what was asked for.
    title = "PARAMETERS" if is_spec else "PARAMETERS AND THEIR DEFAULTS"
    section(title, [line for p in payload.get("parameters") or () for line in _parameter_lines(p, is_spec)])
    section("PRESETS", [line for p in payload.get("presets") or () for line in _preset_lines(p, is_spec)])
    section("EXPORT LAYOUTS", [line for layout in payload.get("layouts") or () for line in _layout_lines(layout)])
    section("USES", [line for link in payload.get("links") or () for line in _link_lines(link)])
    section(
        "DEFINES",
        [
            line
            for d in payload.get("definitions") or ()
            for line in (f"  {d['signature']}", f"      {d['description']}")
            if line.strip()
        ],
    )
    section("USED BY", [f"  {item_id}" for item_id in payload.get("used_by") or ()])
    if not is_current:
        section(*values)
    return "\n".join(lines)


def run(args: Any) -> int:
    """CLI entrypoint for `slidercad-cli show`: 1 when the item could not be read in full."""
    open_model = current.resolve_flag(args, args.target, "an ID or a file")
    with workspace.model_output_to_stderr():
        payload = run_show(
            open_model.id if open_model else args.target,
            preset=args.preset,
            settings=args.settings,
            open_model=open_model,
            extra_libraries=args.library,
        )
    print(json.dumps(payload, indent=2, ensure_ascii=False) if args.json else format_text(payload))
    return 1 if payload["error"] else 0
