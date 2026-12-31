"""Evaluate the functions a model gives `min`, `max`, `when`, `compatible`, `preset` and `callout`.

SliderCAD asks on every value change, apart from any build, so this only runs the model's own
functions on the values it was sent: no geometry, and nothing it returns is written back to a
value. A function that fails costs only its own answer, reported beside the others.
"""

from __future__ import annotations

import dataclasses
import math
import sys
from collections.abc import Callable, Mapping
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from slidercad._typing import safe_get_type_hints, unwrap_optional
from slidercad.callout import normalize_callout
from slidercad.params import build_instance, is_spec

from . import schema


@dataclass(frozen=True)
class DynamicEntry:
    """One function to run: where its field is, which keyword it serves, and what it reads."""

    path: str
    keyword: str
    function: Callable[..., Any]
    scope_path: str  # the group whose instance is `p`; "" is the model's own params
    spec_cls: type | None  # for `compatible`: the spec whose presets are tried
    fixed_limits: Mapping[str, Any]  # the field's fixed `min`/`max`, which a dynamic one must not cross


def build_plan(
    params_cls: type,
    current_py_path: Path | None,
    component_index: dict[Path, dict[str, Any]] | None,
) -> list[DynamicEntry]:
    """Every function under `params_cls`, each with the group whose instance it reads.

    A function reads the params of the model or component that declares it, so entering a
    linked component starts a new scope: the component's functions see the same object whether
    it is opened alone or inside a model. A linked spec is not entered, since only the spec
    edits its fields. List items are not entered either; the schema rejects functions there.
    """
    plan: list[DynamicEntry] = []

    def walk(cls: type, prefix: str, scope_path: str) -> None:
        hints = safe_get_type_hints(cls)
        for f in dataclasses.fields(cls):
            if f.name.startswith("_"):
                continue
            path = f"{prefix}.{f.name}" if prefix else f.name
            nested, _ = unwrap_optional(hints.get(f.name, f.type))
            is_group = isinstance(nested, type) and dataclasses.is_dataclass(nested)
            for keyword in schema.dynamic_keywords(f.metadata):
                spec_cls = nested if keyword in ("compatible", "preset") and is_group and is_spec(nested) else None
                function = schema.dynamic_function(f.metadata, keyword)
                limits = schema.static_limits(f.metadata)
                plan.append(DynamicEntry(path, keyword, function, scope_path, spec_cls, limits))
            if not is_group:
                continue
            link = schema.resolve_component_link(nested, current_py_path, component_index)
            if link is not None and link[2] == "spec":
                continue
            walk(nested, path, path if link is not None else scope_path)

    walk(params_cls, "", "")
    return plan


def _lookup(root: Any, path: str) -> tuple[bool, Any]:
    """(reachable, value) of the group at dotted `path`; not reachable when a group on the way is None."""
    value = root
    for name in path.split(".") if path else ():
        if value is None:
            return False, None
        value = getattr(value, name)
    return value is not None, value


class NotANumber(Exception):
    """A `min`/`max` function returned something other than a finite real number."""

    def __init__(self, value: Any) -> None:
        super().__init__(f"returned {value!r}, not a number")


class BadPreset(Exception):
    """A `preset` function returned something that is not one of the spec's preset keys."""


class BadCallout(Exception):
    """A `callout` function returned something that is not a callout."""


def _number(value: Any) -> float | int:
    """`value` if it is a finite real number, else NotANumber."""
    if isinstance(value, bool) or not isinstance(value, (int, float)) or not math.isfinite(value):
        raise NotANumber(value)
    return value


def _callout(value: Any) -> dict[str, str] | None:
    """`value` as the schema gives a fixed callout, None when there is nothing to show, else BadCallout."""
    try:
        callout = normalize_callout(value)
    except (TypeError, ValueError) as exc:
        # The keyword is named wherever the error is shown.
        raise BadCallout(str(exc).removeprefix("callout= ")) from exc
    return {"severity": callout[0], "text": callout[1]} if callout else None


def _fit_reason(verdict: Any) -> str | None:
    """None when `verdict` says the preset fits, else its reason ("" when it gave none).

    Only False or a string rule a preset out, so a helper that returns a problem or None
    can be passed as `compatible` as it is.
    """
    if isinstance(verdict, str):
        return verdict
    return "" if verdict is False else None


def _error_text(exc: Exception) -> str:
    """The one-line form of a failure shown to the user."""
    if isinstance(exc, (NotANumber, BadPreset, BadCallout)):
        return str(exc)
    return f"{type(exc).__name__}: {exc}"


def evaluate(
    plan: list[DynamicEntry],
    root: Any,
    spec_presets: Mapping[str, Mapping[str, Mapping[str, Any]]],
    model_id: str,
) -> dict[str, dict[str, Any]]:
    """Run the plan against the params object `root`: the answers by field path.

    A path appears only when it has a result or an error. An entry whose group is switched off
    (None) is skipped, as its field is not shown then.
    """
    fields: dict[str, dict[str, Any]] = {}

    def record(entry: DynamicEntry, result: Any = None, error: str | None = None) -> None:
        state = fields.setdefault(entry.path, {})
        if error is not None:
            state.setdefault("errors", {})[entry.keyword] = error
            sys.stderr.write(f"[worker] dynamic {model_id} {entry.path} {entry.keyword}: {error}\n")
            sys.stderr.flush()
        else:
            state[entry.keyword] = result

    for entry in plan:
        if not _lookup(root, entry.path.rpartition(".")[0])[0]:
            continue
        _, scope = _lookup(root, entry.scope_path)  # an ancestor of the field, so reachable too
        try:
            if entry.keyword in ("min", "max"):
                record(entry, _number(entry.function(scope)))
            elif entry.keyword == "when":
                record(entry, bool(entry.function(scope)))
            elif entry.keyword == "preset":
                record(entry, _auto_preset(entry, scope, spec_presets.get(entry.path)))
            elif entry.keyword == "callout":
                if (callout := _callout(entry.function(scope))) is not None:
                    record(entry, callout)
            else:
                _evaluate_compatible(entry, scope, spec_presets.get(entry.path), record)
        except Exception as exc:
            record(entry, error=_error_text(exc))
    _reject_crossed_limits(plan, fields, record)
    return fields


_CROSSED = ("below the minimum of", "above the maximum of")


def is_crossed_limit(error: str) -> bool:
    """Whether a `min` or `max` error of `evaluate` says that the field's min is above its max."""
    return error.startswith("returned ") and any(text in error for text in _CROSSED)


def _reject_crossed_limits(
    plan: list[DynamicEntry], fields: dict[str, dict[str, Any]], record: Callable[..., None]
) -> None:
    """Turn a `max` below the field's `min`, or a `min` above its `max`, into that keyword's error.

    No value could meet both, so the answer is the model's mistake, reported like any other.
    When both limits are functions, `max` takes the blame.
    """
    for entry in plan:
        state = fields.get(entry.path, {})
        if entry.keyword not in state or entry.keyword not in ("min", "max"):
            continue
        if entry.keyword == "min" and "max" in state:
            continue
        low = state.get("min", entry.fixed_limits.get("min"))
        high = state.get("max", entry.fixed_limits.get("max"))
        if low is None or high is None or high >= low:
            continue
        value = state.pop(entry.keyword)
        below, above = _CROSSED
        bound = f"{below} {low:g}" if entry.keyword == "max" else f"{above} {high:g}"
        record(entry, error=f"returned {value:g}, {bound}")


def _auto_preset(entry: DynamicEntry, scope: Any, candidates: Mapping[str, Any] | None) -> str:
    """The preset key Auto stands for: a non-empty string, and one of `candidates` when they are sent."""
    key = entry.function(scope)
    if not isinstance(key, str) or not key:
        raise BadPreset(f"returned {key!r}, not a preset key")
    if candidates is not None and key not in candidates:
        name = entry.spec_cls.__name__ if entry.spec_cls else "the spec"
        raise BadPreset(f"returned {key!r}, which is not a preset of {name}")
    return key


def _evaluate_compatible(
    entry: DynamicEntry,
    scope: Any,
    candidates: Mapping[str, Mapping[str, Any]] | None,
    record: Callable[..., None],
) -> None:
    """Record the presets of one spec group that do not fit, and the first candidate that failed.

    A candidate that cannot be built or judged stays selectable, so one broken preset never
    greys out the others.
    """
    if candidates is None or entry.spec_cls is None:
        return
    unfit: dict[str, str] = {}
    failure: str | None = None
    for key, values in candidates.items():
        try:
            reason = _fit_reason(entry.function(build_instance(entry.spec_cls, values), scope))
        except Exception as exc:
            failure = failure or f"{key}: {_error_text(exc)}"
            continue
        if reason is not None:
            unfit[key] = reason
    record(entry, unfit)
    if failure is not None:
        record(entry, error=failure)
