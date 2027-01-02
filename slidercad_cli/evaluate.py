"""What a model answers for one set of values: `show --preset KEY --with PATH=VALUE`.

The limits, visibility, Auto choices and unsuitable spec presets that a model's functions work out,
as the app would show them. Nothing is built.
"""

from __future__ import annotations

import copy
import hashlib
import json
import math
from collections.abc import Iterator, Mapping, Sequence
from typing import Any, NamedTuple

from slidercad.presets import bind_values, resolve_component_preset

from slidercad_worker import dynamic
from slidercad_worker import export as worker_export
from slidercad_worker.state import WorkerState

from . import picks as preset_picks
from . import presets, workspace

Values = dict[str, Any]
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


class CaseWithPicks(NamedTuple):
    case: workspace.Case
    picks: dict[str, str]  # the preset each component or spec group is on, by its path


def case_with(
    state: WorkerState,
    meta: Mapping[str, Any],
    preset: str | None,
    settings: Sequence[str],
    on_screen: Sequence[str] = (),
) -> CaseWithPicks:
    """`preset` (default Base) with each `PATH=VALUE` applied in order: `on_screen`, then `settings`.

    The preset is as the app opens it.

    Raises SetupError when one of `settings` is not one the model takes, and ValueError when the preset or one of
    `on_screen` is not.
    """
    [case] = workspace.resolve_model_cases(state, meta, preset_key=preset)
    if meta.get("parametric") is False:
        if settings or on_screen:
            raise workspace.SetupError("--with is for a model with parameters, and this is a plain script")
        return CaseWithPicks(case, {})

    fields = state.get_schema(str(meta["id"])).get("fields") or []
    bundles = workspace.collect_component_bundles(state, fields)
    picks = preset_picks.all_picks(fields, bundles, case.preset)
    apply_on_screen(case.params, fields, bundles, picks, on_screen)
    apply_settings(case.params, fields, bundles, picks, settings)
    return CaseWithPicks(case, picks)


def apply_settings(
    values: Values, fields: Sequence[Field], bundles: Bundles, picks: dict[str, str], settings: Sequence[str]
) -> None:
    """Change `values` and `picks` by each `PATH=VALUE` in order, as edits in the app do, and apply `bind=`.

    Raises SetupError for a setting the model does not take.
    """
    for setting in settings:
        _apply_setting(values, fields, bundles, picks, setting)
    bind_values(values, fields)


def apply_on_screen(
    values: Values, fields: Sequence[Field], bundles: Bundles, picks: dict[str, str], changed: Sequence[str]
) -> None:
    """`apply_settings` for what the user has changed in the app, which raises ValueError: nobody typed it here."""
    try:
        apply_settings(values, fields, bundles, picks, changed)
    except workspace.SetupError as exc:
        reason = str(exc).removeprefix("--with ")
        raise ValueError(f"The model no longer takes a value that is on screen in SliderCAD: {reason}") from exc


def field_answers(
    state: WorkerState,
    meta: Mapping[str, Any],
    fields: Sequence[Field],
    values: Values,
    bundles: Bundles,
    picks: Mapping[str, str],
) -> list[dict[str, Any]]:
    """An entry for each field and group of `values`: whether it shows, and its limits as the model gives them.

    Raises ValueError when the params class refuses the values.
    """
    answer = state.evaluate_dynamic(str(meta["id"]), values, workspace.spec_candidates(fields, bundles))
    if answer.get("error"):
        raise ValueError(answer["error"])
    return describe_fields(fields, values, answer["fields"], bundles, picks)


def describe_fields(
    fields: Sequence[Field],
    values: Values,
    answers: Mapping[str, Mapping[str, Any]],
    bundles: Bundles,
    picks: Mapping[str, str],
) -> list[dict[str, Any]]:
    """`field_answers` from what `WorkerState.evaluate_dynamic` has already said of `values`."""
    picks = preset_picks.follow_bindings(picks, fields)
    return list(_field_answers(fields, values, values, answers, bundles, picks))


class Problem(NamedTuple):
    """A value that does not suit its model, in `message`, which names the parameter first."""

    code: str
    path: str
    message: str
    about: dict[str, Any]  # the value, and the limit or preset it is about


def value_problems(
    fields: Sequence[Field], values: Values, entries: Sequence[Mapping[str, Any]], settings: Sequence[str]
) -> Iterator[Problem]:
    """What is wrong with `values` by their `field_answers`: past a limit, crossed limits, or a spec that does not fit.

    Only what the app shows counts, and what `settings`, each a `PATH=VALUE`, changed.
    """
    for entry in checked_entries(fields, values, entries, settings):
        path, preset, unfit = entry["path"], entry.get("preset"), entry.get("incompatible") or {}
        if crossed := _crossed_limits(entry):
            limits = {end: entry[end] for end in ("min", "max") if end in entry}
            yield Problem("inverted-limits", path, f"{path}: {crossed}", limits)
        elif end := entry.get("past"):
            direction = "below" if end == "min" else "above"
            message = f"{path} = {entry['value']} is {direction} its set {end} of {entry[end]}"
            yield Problem("past-limit", path, message, {"value": entry["value"], end: entry[end]})
        elif preset and preset in unfit:
            reason = f": {unfit[preset]}" if unfit[preset] else ""
            message = f"{path} is on {preset!r}, which its compatible= rules out{reason}"
            yield Problem("incompatible-spec-preset", path, message, {"value": preset})


def checked_entries(
    fields: Sequence[Field], values: Values, entries: Sequence[Mapping[str, Any]], settings: Sequence[str]
) -> list[Mapping[str, Any]]:
    """Those of `entries` that the app shows a control for, or that one of `settings` changed."""
    controls = set(control_paths(fields, values))
    changed = {setting.partition("=")[0].strip() for setting in settings}
    return [e for e in entries if e["path"] in changed or (e["shown"] and e["path"] in controls)]


def _crossed_limits(entry: Mapping[str, Any]) -> str:
    """What is wrong when a field's min is above its max, or "" when it is not."""
    low, high = entry.get("min"), entry.get("max")
    if low is not None and high is not None and low > high:
        return f"its min of {low} is above its max of {high}"
    for keyword, error in (entry.get("errors") or {}).items():
        if keyword in ("min", "max") and dynamic.is_crossed_limit(error):
            return f"its min is above its max ({keyword}= {error})"
    return ""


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
    fields: Sequence[Field],
    preset: str | None,
    settings: Sequence[str],
    on_screen: Sequence[str] = (),
) -> dict[str, Any]:
    """The model's answers for the values of `case_with`.

    Raises SetupError for a preset or setting it does not take, and ValueError when one of `on_screen` is not one it
    takes, or the params class refuses the values.
    """
    listing = workspace.model_presets(state, meta).listing
    if preset is not None:
        workspace.find_preset(listing, preset)
    (preset_key, values, _), picks = case_with(state, meta, preset, settings, on_screen)
    bundles = workspace.collect_component_bundles(state, fields)
    return {
        "preset": preset_key,
        "with": [*on_screen, *settings],
        "fields": field_answers(state, meta, fields, values, bundles, picks),
    }


def _apply_setting(
    values: Values, fields: Sequence[Field], bundles: Bundles, picks: dict[str, str], setting: str
) -> None:
    """Change one value, as an edit in the app does. An optional group on the way there is turned on."""
    path, equals, text = setting.partition("=")
    path = path.strip()
    if not equals or not path:
        raise workspace.SetupError(f"--with takes PATH=VALUE, got {setting!r}")

    *parents, name = path.split(".")
    level: Sequence[Field] = fields
    bound: Mapping[str, str] = {}
    for parent in parents:
        group = next((f for f in level if f["name"] == parent and f.get("type") == "group"), None)
        if group is None:
            raise workspace.SetupError(f"--with {path}: no such parameter")
        if is_spec_group(group):
            raise workspace.SetupError(
                f"--with {path}: a spec's values are edited in the spec; pick a preset with --with {group['path']}=KEY"
            )
        if values.get(parent) is None:
            values[parent] = copy.deepcopy(group.get("group_defaults") or {})
        values, level, bound = values[parent], group.get("children") or (), group.get("bind") or {}

    field = next((f for f in level if f["name"] == name), None)
    if field is None:
        raise workspace.SetupError(f"--with {path}: no such parameter")
    if name in bound:
        raise workspace.SetupError(f"--with {path}: bind= sets this from {bound[name]}")
    if field.get("type") == "group":
        values[name] = _group_value(field, text, bundles, is_on=values.get(name) is not None)
        if field.get("component_id") and values[name] is not None:
            preset_picks.pick(picks, path, text, fields, bundles)
    else:
        values[name] = _leaf_value(field, text)


def _group_value(field: Field, text: str, bundles: Bundles, *, is_on: bool) -> Values | None:
    """`null` for off (or Auto), a preset key for a component or spec, `{}` to turn on any other group."""
    path = field["path"]
    if text == "null" and field.get("nullable"):
        return None
    component_id = field.get("component_id")
    if component_id:
        keys = [str(p["key"]) for p in bundles[component_id]["presets"]]
        if not is_spec_group(field):
            keys.insert(0, "base")
        if text in keys:
            return component_values(field, text, bundles) if is_on else switched_on(field, text, bundles)
        options = keys
    else:
        if text == "{}":
            return copy.deepcopy(field.get("group_defaults") or field.get("default") or {})
        options = ["{}"]
    if field.get("nullable"):
        options = [*options, "null"]
    raise workspace.SetupError(f"--with {path}: {text!r} is not one of {', '.join(options)}")


def switched_on(field: Field, key: str, bundles: Bundles) -> Values:
    """What an off component or spec group holds once it is on with the preset `key`.

    On the preset it starts from, a component also has the model's `group(params=...)`, as when it is switched
    on in the app.
    """
    if not is_spec_group(field) and key == (field.get("component_preset") or presets.BASE):
        return copy.deepcopy(field["group_defaults"])
    return component_values(field, key, bundles)


def component_values(field: Field, key: str, bundles: Bundles) -> Values:
    return resolve_component_preset(
        field["component_id"], key, bundles, fallback=field.get("group_defaults"), pinned=field.get("pinned_params")
    )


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
    field: Field, value: Any, answer: Mapping[str, Any], bundles: Bundles, picks: Mapping[str, str]
) -> dict[str, Any]:
    """The preset in use ("" when off), whether Auto chose it, and the presets that do not fit."""
    is_auto = value is None and "preset" in (field.get("dynamic") or ())
    preset = str(answer.get("preset") or "") if is_auto else _preset_in_use(field, value, bundles, picks)
    out: dict[str, Any] = {"preset": preset, "auto": is_auto}
    if "compatible" in answer:
        out["incompatible"] = dict(answer["compatible"])
    return out


def _preset_in_use(field: Field, value: Any, bundles: Bundles, picks: Mapping[str, str]) -> str:
    """The preset whose values the group holds, preferring the one picked when two are the same."""
    if value is None:
        return ""
    keys = [str(p["key"]) for p in bundles[field["component_id"]]["presets"]]
    first = [key for key in (picks.get(field["path"]), field.get("component_preset")) if key in keys]
    return next((key for key in [*first, *keys] if component_values(field, key, bundles) == value), "")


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
        if "min" in out and value < out["min"] and not _is_noise(value, out["min"]):
            out["past"] = "min"
        elif "max" in out and value > out["max"] and not _is_noise(value, out["max"]):
            out["past"] = "max"
    return out


def _is_noise(value: float, limit: float) -> bool:
    """Whether they differ by no more than the rounding of a limit that a function works out."""
    return math.isclose(value, limit, rel_tol=1e-9, abs_tol=1e-9)


def _is_shown(field: Field, answer: Mapping[str, Any], root: Mapping[str, Any], level: Mapping[str, Any]) -> bool:
    """The app's rule (`isFieldShown`): the model's answer, else the fixed condition."""
    if "when" in (field.get("dynamic") or ()):
        return answer.get("when") is not False
    for key, expected in (field.get("when") or {}).items():
        actual = _at_path(root, key) if "." in key else level.get(key, root.get(key))
        options = expected if isinstance(expected, list) else [expected]
        # True == 1 in Python, but not to the app.
        if not any(actual == option and isinstance(actual, bool) == isinstance(option, bool) for option in options):
            return False
    return True


def _at_path(values: Any, path: str) -> Any:
    for name in path.split("."):
        values = values.get(name) if isinstance(values, Mapping) else None
    return values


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
