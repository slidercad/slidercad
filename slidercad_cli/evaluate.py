"""What a model answers for one set of values: `show --preset KEY --with PATH=VALUE`.

The limits, visibility, Auto choices and unsuitable spec presets that a model's functions work out,
as the app would show them. Nothing is built.
"""

from __future__ import annotations

import hashlib
import json
import math
from collections.abc import Iterator, Mapping, Sequence
from typing import Any

from slidercad.presets import bind_values, resolve_component_preset

from slidercad_worker import export as worker_export
from slidercad_worker.state import WorkerState

from . import picks as preset_picks
from . import presets, workspace

Field = Mapping[str, Any]
Bundles = Mapping[str, Mapping[str, Any]]


def is_spec_group(field: Field) -> bool:
    return field.get("type") == "group" and field.get("component_role") == "spec"


def enabled_field(group: Field) -> Field | None:
    """The `enabled: bool` that switches a section on and off, as the app finds it."""
    if group.get("nullable"):
        return None
    children = group.get("children") or ()
    return next((c for c in children if c["name"] == "enabled" and c["type"] == "bool" and not c.get("nullable")), None)


def control_paths(fields: Sequence[Field], values: Mapping[str, Any]) -> Iterator[str]:
    """The path of each field and group that has a control for `values`, whatever its `when=` says.

    What is hidden, what `bind=` sets and what is in a section that is off have none.
    """
    for field in fields:
        if field.get("hidden"):
            continue
        yield field["path"]
        value = values.get(field["name"])
        if field["type"] != "group" or is_spec_group(field) or value is None:
            continue
        switch, bound = enabled_field(field), field.get("bind") or {}
        is_off = switch is not None and not value.get("enabled")
        children = [switch] if is_off else field.get("children") or ()
        yield from control_paths([child for child in children if child["name"] not in bound], value)


def case_with(
    state: WorkerState,
    meta: Mapping[str, Any],
    preset: str | None,
    settings: Sequence[str],
    on_screen: Sequence[str] = (),
    *,
    open_links: Mapping[str, str] | None = None,
) -> workspace.Case:
    """`preset` (default Base) with each `PATH=VALUE` applied in order: `on_screen`, then `settings`.

    The preset is as the app opens it. `open_links` are the links on screen, when that is where the values are from.

    Raises SetupError when one of `settings` is not one the model takes, and ValueError when the preset or one of
    `on_screen` is not.
    """
    [case] = workspace.resolve_model_cases(state, meta, preset_key=preset)
    if meta.get("parametric") is False:
        if settings or on_screen:
            raise workspace.SetupError("--with is for a model with parameters, and this is a plain script")
        return case

    apply_on_screen(case, on_screen)
    if open_links is not None:
        # The app reports those of the fields it shows.
        hidden = {path: link for path, link in case.links.items() if path not in case.engine.model.linkable}
        case.links = {**hidden, **open_links}
        case.overridden = {path: link for path, link in case.overridden.items() if case.links.get(path) == link}
    apply_settings(case, settings)
    return case


def apply_settings(case: workspace.Case, settings: Sequence[str]) -> None:
    """Change `case` by each `PATH=VALUE` in order, as edits in the app do, and apply `bind=`.

    Raises SetupError for a setting the model does not take, and ValueError for a component preset whose links
    cannot be used.
    """
    for setting in settings:
        _apply_setting(case, setting)
    bind_values(case.params, case.engine.fields)


def apply_on_screen(case: workspace.Case, changed: Sequence[str]) -> None:
    """`apply_settings` for what the user has changed in the app, which raises ValueError: nobody typed it here."""
    try:
        apply_settings(case, changed)
    except workspace.SetupError as exc:
        reason = str(exc).removeprefix("--with ")
        raise ValueError(f"The model no longer takes a value that is on screen in SliderCAD: {reason}") from exc


def field_answers(state: WorkerState, meta: Mapping[str, Any], case: workspace.Case) -> list[dict[str, Any]]:
    """An entry for each field and group of `case`: whether it shows, and its limits as the model gives them.

    Raises ValueError when the params class refuses the values.
    """
    spec_presets = workspace.spec_candidates(case.engine.fields, case.engine.components)
    answer = state.evaluate_dynamic(str(meta["id"]), case.params, spec_presets)
    if answer.get("error"):
        raise ValueError(answer["error"])
    return describe_fields(case, answer["fields"])


def describe_fields(case: workspace.Case, answers: Mapping[str, Mapping[str, Any]]) -> list[dict[str, Any]]:
    """`field_answers` from what `WorkerState.evaluate_dynamic` has already said of the values."""
    picks = preset_picks.follow_bindings(case.picks, case.engine.fields)
    entries = list(_field_answers(case.engine.fields, case.params, case.params, answers, case.engine.components, picks))
    for entry in entries:
        path = entry["path"]
        if "value" in entry and path in case.links:
            entry["linked_variable"] = case.links[path]
            if path in case.overridden:
                entry["library_value"] = case.library_value(path)
    return entries


def with_note(settings: Sequence[str]) -> str:
    """What follows a preset's key in a label when `--with` changed its values."""
    return f" with {', '.join(settings)}" if settings else ""


def file_name_suffix(settings: Sequence[str]) -> str:
    """What to add to a file name so that a model with these settings gets a file of its own, as `_width_40`."""
    if not settings:
        return ""
    named = "_".join(
        setting.partition("=")[0].rpartition(".")[2] + "_" + setting.partition("=")[2] for setting in settings
    )
    return f"_{shortened(worker_export.sanitize_filename_stem(named, 'changed'), named, 40)}"


def shortened(slug: str, named: str, longest: int) -> str:
    """A slug for a file name, with its end replaced by a hash of what it was made from when it is too long."""
    if len(slug) <= longest:
        return slug
    return f"{slug[: longest - 9]}_{hashlib.sha256(named.encode()).hexdigest()[:8]}"


def evaluate(
    state: WorkerState,
    meta: Mapping[str, Any],
    preset: str | None,
    settings: Sequence[str],
    on_screen: Sequence[str] = (),
    *,
    open_links: Mapping[str, str] | None = None,
) -> dict[str, Any]:
    """The model's answers for the values of `case_with`.

    Raises SetupError for a preset or setting it does not take, and ValueError when one of `on_screen` is not one it
    takes, or the params class refuses the values.
    """
    known = [str(entry["key"]) for entry in workspace.model_presets(state, meta).listing]
    if preset is not None and preset not in known:
        raise workspace.SetupError(f"Unknown preset {preset!r} (available: {', '.join(known)})")
    case = case_with(state, meta, preset, settings, on_screen, open_links=open_links)
    return {"preset": case.key, "with": [*on_screen, *settings], "fields": field_answers(state, meta, case)}


def _apply_setting(case: workspace.Case, setting: str) -> None:
    """Change one value, as an edit in the app does. An optional group on the way there is turned on."""
    path, equals, text = setting.partition("=")
    path = path.strip()
    if not equals or not path:
        raise workspace.SetupError(f"--with takes PATH=VALUE, got {setting!r}")

    *parents, name = path.split(".")
    level: Sequence[Field] = case.engine.fields
    values, bound = case.params, {}
    for parent in parents:
        group = next((f for f in level if f["name"] == parent and f.get("type") == "group"), None)
        if group is None:
            raise workspace.SetupError(f"--with {path}: no such parameter")
        if is_spec_group(group):
            raise workspace.SetupError(
                f"--with {path}: a spec's values are edited in the spec; pick a preset with --with {group['path']}=KEY"
            )
        if values.get(parent) is None:
            _put_group(case, group["path"], _starting(group))
        values, level, bound = values[parent], group.get("children") or (), group.get("bind") or {}

    field = next((f for f in level if f["name"] == name), None)
    if field is None:
        raise workspace.SetupError(f"--with {path}: no such parameter")
    if name in bound:
        raise workspace.SetupError(f"--with {path}: bind= sets this from {bound[name]}")
    if field.get("type") == "group":
        _apply_to_group(case, field, text, is_on=values.get(name) is not None)
    else:
        values[name] = _leaf_value(field, text)
        _unlink(case, path)


def _apply_to_group(case: workspace.Case, field: Field, text: str, *, is_on: bool) -> None:
    """`null` for off (or Auto), a preset key for a component or spec, `{}` to turn on any other group."""
    path = field["path"]
    if text == "null" and field.get("nullable"):
        workspace.set_value(case.params, path, None)
        _unlink(case, path)
        return
    if component_id := field.get("component_id"):
        options = workspace.named_presets(case.engine.components[component_id])
        if not is_spec_group(field):
            options.insert(0, presets.BASE)
        if text in options:
            # On the preset it starts from, a component also has the model's group(params=...), as when it is
            # switched on in the app.
            is_start = (
                not is_on and not is_spec_group(field) and text == (field.get("component_preset") or presets.BASE)
            )
            _put_group(case, path, _starting(field) if is_start else {"component_presets": {path: text}})
            preset_picks.pick(case.picks, path, text, case.engine.fields, case.engine.components)
            return
    else:
        if text == "{}":
            _put_group(case, path, _starting(field))
            return
        options = ["{}"]
    if field.get("nullable"):
        options = [*options, "null"]
    raise workspace.SetupError(f"--with {path}: {text!r} is not one of {', '.join(options)}")


def _starting(group: Field) -> dict[str, Any]:
    """A preset under which `group` has what it holds when it has just been switched on."""
    off = workspace.nested(group["path"], None) if group.get("nullable") else {}
    return {"params": off, "user_layer": {"params": workspace.nested(group["path"], {})}}


def _put_group(case: workspace.Case, path: str, preset: Mapping[str, Any]) -> None:
    """Give the group at `path` the values and links it has under `preset`. What `bind=` sets may still be off."""
    given = case.engine.resolver.resolve(case.engine.model, preset)
    inside = f"{path}."
    if wrong := [problem for problem in given.problems if problem.path.startswith(inside)]:
        raise ValueError("; ".join(wrong))
    workspace.set_value(case.params, path, workspace.value_at(given.values, path))
    _unlink(case, path)
    links = {**given.links, **given.hidden_links}
    case.links.update({p: link for p, link in links.items() if p.startswith(inside)})
    case.overridden.update({p: link for p, link in given.overridden.items() if p.startswith(inside)})


def _unlink(case: workspace.Case, path: str) -> None:
    """Drop the link of the field at `path`, or those of everything in that group."""
    for links in (case.links, case.overridden):
        for linked in [p for p in links if p == path or p.startswith(f"{path}.")]:
            del links[linked]


def _leaf_value(field: Field, text: str) -> Any:
    """`text` as the field's type. The worker would quietly use the default for a value it cannot read."""
    kind = field["type"]
    if text == "null" and field.get("nullable"):
        return None
    if kind == "str":
        return text
    if kind == "enum":
        if text in field["choices"]:
            return text
        raise workspace.SetupError(f"--with {field['path']}: {text!r} is not one of {', '.join(field['choices'])}")
    try:
        value = json.loads(text)
    except ValueError:
        value = None
    is_number = isinstance(value, (int, float)) and not isinstance(value, bool) and math.isfinite(value)
    fits = {
        "bool": isinstance(value, bool),
        "int": is_number and value == int(value),
        "float": is_number,
        "list": isinstance(value, list),
    }
    if not fits[kind]:
        wanted = {"bool": "true or false", "int": "a whole number", "float": "a number", "list": "a JSON list"}
        raise workspace.SetupError(f"--with {field['path']}: expected {wanted[kind]}, got {text!r}")
    return int(value) if kind == "int" else value


def _field_answers(
    fields: Sequence[Field],
    level: Mapping[str, Any],
    root: Mapping[str, Any],
    answers: Mapping[str, Mapping[str, Any]],
    bundles: Bundles,
    picks: Mapping[str, str],
    parent_shown: bool = True,
) -> Iterator[dict[str, Any]]:
    """An entry for each field and group in order. What an off group holds is left out, as is a spec's."""
    for field in fields:
        path, value = field["path"], level.get(field["name"])
        answer = answers.get(path) or {}
        shown = parent_shown and not field.get("hidden") and _is_shown(field, answer, root, level)
        entry: dict[str, Any] = {"path": path, "type": field["type"], "shown": shown}
        if is_spec_group(field):
            entry["type"] = "spec"
            entry.update(_spec_answer(field, value, answer, bundles, picks))
        elif field["type"] == "group":
            entry["on"] = value is not None
        else:
            entry["value"] = value
            if field.get("unit"):
                entry["unit"] = field["unit"]
            entry.update(_limits(field, answer, value))
        if callout := (answer if "callout" in (field.get("dynamic") or ()) else field).get("callout"):
            entry["callout"] = dict(callout)
        if answer.get("errors"):
            entry["errors"] = dict(answer["errors"])
        yield entry
        if entry.get("on"):
            children = field.get("children") or ()
            yield from _field_answers(children, value or {}, root, answers, bundles, picks, shown)


def _spec_answer(
    field: Field,
    value: Any,
    answer: Mapping[str, Any],
    bundles: Bundles,
    picks: Mapping[str, str],
) -> dict[str, Any]:
    """The preset in use ("" when off), whether Auto chose it, and the presets that do not fit."""
    is_auto = value is None and "preset" in (field.get("dynamic") or ())
    preset = str(answer.get("preset") or "") if is_auto else _preset_in_use(field, value, bundles, picks)
    out: dict[str, Any] = {"preset": preset, "auto": is_auto}
    if "compatible" in answer:
        out["incompatible"] = dict(answer["compatible"])
    return out


def _preset_in_use(
    field: Field,
    value: Any,
    bundles: Bundles,
    picks: Mapping[str, str],
) -> str:
    """The preset whose values the group holds, preferring the one picked when two are the same."""
    if value is None:
        return ""
    component_id, fallback = field["component_id"], field.get("group_defaults")
    keys = workspace.named_presets(bundles[component_id])
    first = [key for key in (picks.get(field["path"]), field.get("component_preset")) if key in keys]
    return next(
        (k for k in [*first, *keys] if resolve_component_preset(component_id, k, bundles, fallback=fallback) == value),
        "",
    )


def _limits(field: Field, answer: Mapping[str, Any], value: Any) -> dict[str, Any]:
    """The limits a control offers, and which of them the value is past.

    The model's limits for an int are rounded inwards, as the app does.
    """
    dynamic = field.get("dynamic") or ()
    out: dict[str, Any] = {}
    for keyword, inwards in (("min", math.ceil), ("max", math.floor)):
        limit = answer.get(keyword) if keyword in dynamic else field.get(keyword)
        if limit is not None:
            out[keyword] = inwards(limit) if keyword in dynamic and field["type"] == "int" else limit
    if isinstance(value, (int, float)):
        if "min" in out and value < out["min"] and not is_noise(value, out["min"]):
            out["past"] = "min"
        elif "max" in out and value > out["max"] and not is_noise(value, out["max"]):
            out["past"] = "max"
    return out


def is_noise(value: float, other: float) -> bool:
    """Whether two numbers differ by no more than rounding, as of a limit that a function works out."""
    return math.isclose(value, other, rel_tol=1e-9, abs_tol=1e-9)


def _is_shown(field: Field, answer: Mapping[str, Any], root: Mapping[str, Any], level: Mapping[str, Any]) -> bool:
    """The app's rule (`isFieldShown`): the model's answer, else the fixed condition."""
    if "when" in (field.get("dynamic") or ()):
        return answer.get("when") is not False
    for key, expected in (field.get("when") or {}).items():
        actual = workspace.value_at(root, key) if "." in key else level.get(key, root.get(key))
        options = expected if isinstance(expected, list) else [expected]
        # True == 1 in Python, but not to the app.
        if not any(actual == option and isinstance(actual, bool) == isinstance(option, bool) for option in options):
            return False
    return True


def _answer_line(entry: Mapping[str, Any]) -> str:
    notes: list[str] = []
    if entry["type"] == "spec":
        preset = entry["preset"]
        text = f": Auto ({preset or 'no preset'})" if entry["auto"] else f": {preset or 'off'}"
        if preset in entry.get("incompatible", {}):
            notes.append("does not fit")
    elif entry["type"] == "group":
        text = ": on" if entry["on"] else ": off"
    else:
        text = f" = {entry['value']}"
        if "unit" in entry and entry["value"] is not None:
            text += f" {entry['unit']}"
        if var := entry.get("linked_variable"):
            notes.append(f"={var}")
        if "library_value" in entry:
            notes.append(f"{entry['library_value']} in the library")
        if limits := limits_text(entry.get("min"), entry.get("max")):
            notes.append(limits)
        if "past" in entry:
            notes.append(f"past its {entry['past']}")
    if not entry["shown"]:
        notes.append("not shown")
    return f"  {entry['path']}{text}" + (f"  [{', '.join(notes)}]" if notes else "")


def limits_text(low: Any, high: Any) -> str:
    if low is not None and high is not None:
        return f"{low} to {high}"
    if low is not None:
        return f"at least {low}"
    return "" if high is None else f"at most {high}"


def callout_line(callout: Mapping[str, str]) -> str:
    """The line under a parameter, group or link for its callout."""
    return f"      [{callout['severity']}] {' '.join(callout['text'].split())}"


def format_lines(entries: Sequence[Mapping[str, Any]]) -> list[str]:
    """One line for each field, then its callout, its unsuitable presets and any function that failed."""
    lines: list[str] = []
    for entry in entries:
        # A group that is on and shown says nothing its fields do not.
        if entry["type"] != "group" or not entry["on"] or not entry["shown"] or entry.keys() & {"callout", "errors"}:
            lines.append(_answer_line(entry))
        if callout := entry.get("callout"):
            lines.append(callout_line(callout))
        for key, reason in entry.get("incompatible", {}).items():
            lines.append(f"      {key} does not fit" + (f": {reason}" if reason else ""))
        for keyword, message in entry.get("errors", {}).items():
            lines.append(f"      {keyword}= failed: {message}")
    return lines
