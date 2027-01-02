"""`check --sliders`: move each of a model's controls to its ends, one at a time, and build.

The starting point is a preset that already builds. Each slider goes to the lowest and highest value it
offers, each switch is flipped and each choice and component preset picked, so what a user would only find
by moving it is found here.
"""

from __future__ import annotations

import contextlib
import copy
import itertools
import json
import math
import re
import sys
import time
from collections.abc import Callable, Iterable, Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad_worker.state import WorkerState

from . import evaluate, geometry, workspace
from .try_builds import Builder, Built, Failed, Outcome, Progress, Values, ending_on_sigterm

Field = Mapping[str, Any]

# A picker with more presets than this has a spread of them tried.
MAX_PICKS = 8
# How many neighbours of a control that seems to do nothing are moved to give it something to do.
_MAX_NEIGHBOURS = 4
# How many tries one line of text output names before it only counts the rest.
_MAX_LABELS = 6
# How often to say how far it is, in seconds: on a terminal, and where each line is kept, as in a log.
_TTY_HEARTBEAT_SECONDS = 3.0
_HEARTBEAT_SECONDS = 15.0
_TRIED_TYPES = ("int", "float", "bool", "enum")
_NUMBER = re.compile(r"-?\d+(?:\.\d+)?")


class Start(NamedTuple):
    """Values that a control is moved from."""

    key: str  # the preset
    params: Values
    picks: dict[str, str]  # the preset each component or spec group is on, by its path
    settings: tuple[str, ...] = ()  # what was changed from the preset to switch a section on


class _Control(NamedTuple):
    path: str
    kind: str  # "value", "switch" (of a section) or "picker" (of a component or spec preset)


class _At(NamedTuple):
    """A control as one start shows it."""

    start: Start
    field: Field
    entry: Mapping[str, Any]  # what `evaluate.field_answers` says about it


class Sweep:
    """The tries for one model. `keep` takes what the preset checks build, so none of it is built twice.

    A build that takes longer than `timeout` seconds is stopped. `only` limits the controls that are tried to
    those paths and what is under them.
    """

    def __init__(
        self,
        state: WorkerState,
        meta: Mapping[str, Any],
        lib_root: Path,
        *,
        timeout: float | None = None,
        only: Sequence[str] = (),
    ) -> None:
        self._state = state
        self._meta = meta
        self._only = only
        self._builder = Builder(state, meta, lib_root, timeout)
        self._engine: workspace.Engine  # given to `run`
        self._built: dict[str, Outcome] = {}
        self._reference: dict[str, tuple[geometry.Fingerprint, ...] | None] = {}
        self._preset_seconds: list[float] = []  # how long each preset took to build
        self._spread: dict[str, str] = {}  # pickers of which only some presets were tried
        self._builds = 0
        self._began = self._said_at = time.monotonic()

    def keep(self, params: Values, result: Any, file_stem: str, seconds: float, laid_out: Mapping[str, Any]) -> None:
        """Take a build, and what each export layout made of it, by key. One that failed is left out."""
        self._built[_cache_key(params)] = self._builder.measure(result, file_stem, laid_out)
        self._preset_seconds.append(seconds)

    def run(
        self,
        starts: Sequence[Start],
        engine: workspace.Engine,
        add: Callable[..., None],
    ) -> None:
        """Try every control from the first of `starts` that shows it, and report what goes wrong."""
        self._began = self._said_at = time.monotonic()
        self._engine = engine
        with ending_on_sigterm(), contextlib.closing(self._builder):
            # Where a layout already fails, that has been reported, and moving a control says nothing more.
            if starts := [start for start in starts if not isinstance(self._build(start.params), Failed)]:
                self._sweep(starts, add)

    def _sweep(self, starts: Sequence[Start], add: Callable[..., None]) -> None:
        found = self._controls(starts)
        # A component is built into a model, which may join its pieces, move it, or read a value it does not.
        is_model = (self._meta.get("role") or "model") == "model"
        tries = {
            control: self._tries(control, places[0])
            for control, places in found.items()
            if self._is_wanted(control.path)
        }
        self._build_ahead([params for each in tries.values() for _, params in each])
        effective: list[_Control] = []
        idle: list[_Control] = []
        for control in filter(tries.get, tries):
            changed = self._try(control, found[control][0].start, tries[control], add, is_model=is_model)
            (effective if changed else idle).append(control)

        for control in idle if is_model else ():
            if not self._matters_elsewhere(control, found, effective):
                self._report_no_effect(control, found[control][0], add)

        tried = len(effective) + len(idle)
        counts = f"{tried} control{'' if tried == 1 else 's'} tried, {self._builds} builds"
        message = f"sliders: {counts} in {time.monotonic() - self._began:.1f} s"
        details = [f"{path}: tried {spread} presets" for path, spread in self._spread.items() if self._is_wanted(path)]
        untried = set(_control_paths(self._engine.fields)) - {control.path for control in found}
        if untried := sorted(filter(self._is_wanted, untried)):
            details.append(f"not reached from any preset, so not tried: {_some(untried)}")
        add("sliders", "ok", message, details=details)

    def _try(
        self,
        control: _Control,
        start: Start,
        tries: Sequence[tuple[str, Values]],
        add: Callable[..., None],
        *,
        is_model: bool,
    ) -> bool:
        """Build each try and report what is wrong with it. Returns whether any of them changed something."""
        before = self._build(start.params)
        changed = False
        for setting, params in tries:
            outcome = self._build(params)
            settings = [*start.settings, setting]
            where = {"key": start.key, "path": control.path, "settings": settings}
            label = f"[{_label(start.key, settings)}]"
            if isinstance(outcome, Failed):
                changed = True
                code, severity = "slider-build-error", "error"
                if outcome.is_timeout:
                    code = "slider-timeout"
                elif outcome.is_refusal:
                    code, severity = "slider-refused", "warning"
                message = f"{label} {outcome.message}"
                add(code, severity, message, details=outcome.lines, trace=outcome.trace, **where)
                continue
            # A component's idle controls are not reported, so what they change does not have to be measured.
            changed = changed or (is_model and not self._same(start.params, params))
            if is_model:
                for code, message in _damage(before, outcome):
                    add(code, "warning", f"{label} {message}", **where)
        return changed

    def _report_no_effect(self, control: _Control, at: _At, add: Callable[..., None]) -> None:
        settings = [setting for setting, _ in self._tries(control, at)]
        values = ", ".join(setting.partition("=")[2] for setting in settings)
        add(
            "slider-no-effect",
            "warning",
            f"[{control.path}] changes nothing: what is built stays the same",
            key=at.start.key,
            path=control.path,
            settings=[*at.start.settings, settings[0]],
            details=[f"tried {values} from preset {at.start.key}"],
        )

    def _matters_elsewhere(
        self, control: _Control, found: Mapping[_Control, Sequence[_At]], effective: Sequence[_Control]
    ) -> bool:
        """Whether a control that did nothing where it was first tried has something to do after all."""
        # A switch may do no more than open a section.
        section = control.path.removesuffix(".enabled")
        inside = [o for o in found if o.path != control.path and o.path.startswith(f"{section}.")]
        if control.kind == "switch" and any(self._does_something(other, found, effective) for other in inside):
            return True
        # Another preset may give it something to work on.
        first, *others = found[control]
        if any(not self._same(at.start.params, params) for at in others for _, params in self._tries(control, at)):
            return True
        # So may a control beside it, as an overhang gives its chamfer angle.
        group = control.path.rpartition(".")[0]
        beside = (o for o in found if o.path != control.path and o.path.rpartition(".")[0] == group)
        neighbours = (other for other in beside if self._does_something(other, found, effective))
        for other in itertools.islice(neighbours, _MAX_NEIGHBOURS):
            moved = self._tries(other, found[other][0])[-1][0]
            changed = self._changed(first.start, moved)
            if changed is None or isinstance(self._build(changed[0]), Failed):
                continue
            params, picks = changed
            there = first._replace(start=first.start._replace(params=params, picks=picks))
            if any(not self._same(params, after) for _, after in self._tries(control, there)):
                return True
        return False

    def _does_something(
        self, control: _Control, found: Mapping[_Control, Sequence[_At]], effective: Sequence[_Control]
    ) -> bool:
        """Whether a control changes what is built. One that `only` leaves out has not been tried yet."""
        if control in effective or self._is_wanted(control.path):
            return control in effective
        at = found[control][0]
        return any(not self._same(at.start.params, params) for _, params in self._tries(control, at))

    def _is_wanted(self, path: str) -> bool:
        return not self._only or any(_is_under(path, wanted) for wanted in self._only)

    def _may_hold_wanted(self, section: str) -> bool:
        return self._is_wanted(section) or any(_is_under(wanted, section) for wanted in self._only)

    def _controls(self, starts: Sequence[Start]) -> dict[_Control, list[_At]]:
        """Every control that shows and does something, with each start where it does."""
        found: dict[_Control, list[_At]] = {}
        opened: set[str] = set()
        closed: dict[str, list[tuple[Start, Field]]] = {}  # sections that are off, by path
        for start in starts:
            self._walk(start, "", found, opened, closed)

        # What is in a section no preset has on can only be tried with the section switched on.
        def to_open(paths: Iterable[str]) -> list[str]:
            return [path for path in paths if path not in opened and self._may_hold_wanted(path)]

        pending = to_open(closed)
        while pending:
            path = pending.pop(0)
            for start, field in closed[path]:
                if (inside := self._switched_on(start, field)) is None:
                    continue
                known = set(closed)
                self._walk(inside, path, found, opened, closed)
                pending += to_open(path for path in closed if path not in known)
                break
        return found

    def _switched_on(self, start: Start, field: Field) -> Start | None:
        """`start` with the section switched on, or None when that does not build: the switch's try says so."""
        setting = self._switch_on(field)
        if setting is None:
            return None
        changed = self._changed(start, setting)
        if changed is None or isinstance(self._build(changed[0]), Failed):
            return None
        params, picks = changed
        return Start(start.key, params, picks, (*start.settings, setting))

    def _switch_on(self, field: Field) -> str | None:
        path = field["path"]
        if not field.get("nullable"):
            return f"{path}.enabled=true"
        component_id = field.get("component_id")
        if not component_id:
            return f"{path}={{}}"
        keys = workspace.named_presets(self._engine.components[component_id])
        declared = field.get("component_preset")
        if evaluate.is_spec_group(field):
            key = declared or next(iter(keys), None)
        else:
            key = declared or "base"
        return f"{path}={key}" if key else None

    def _walk(
        self,
        start: Start,
        under: str,
        found: dict[_Control, list[_At]],
        opened: set[str],
        closed: dict[str, list[tuple[Start, Field]]],
    ) -> None:
        """Add what `start` shows to `found`: everything, or only what is in the section `under`."""
        try:
            case = workspace.Case(start.key, start.key, {}, self._engine, start.params, start.picks)
            answers = evaluate.field_answers(self._state, self._meta, case)
        except ValueError:  # the params class refuses these values, so building them says so
            return
        entries = {entry["path"]: entry for entry in answers}

        def add(path: str, kind: str, field: Field) -> None:
            if not under or path.startswith(f"{under}.") or (path == under and kind == "picker"):
                found.setdefault(_Control(path, kind), []).append(_At(start, field, entries[field["path"]]))

        def walk(fields: Sequence[Field], values: Values, bound: Mapping[str, str], switch: str) -> None:
            for field in fields:
                path, name = field["path"], field["name"]
                entry = entries.get(path)
                if entry is None or not entry["shown"] or name in bound:
                    continue
                if field["type"] != "group":
                    if field["type"] in _TRIED_TYPES:
                        add(path, "switch" if path == switch else "value", field)
                    continue

                value = values.get(name)
                enabled = evaluate.enabled_field(field)
                is_auto = evaluate.is_spec_group(field) and _is_auto(field)
                if field.get("nullable") and not is_auto:
                    add(path, "switch", field)
                is_on = is_auto or (bool(value.get("enabled")) if enabled else value is not None)
                if not is_on:
                    closed.setdefault(path, []).append((start, field))
                else:
                    opened.add(path)
                    if field.get("component_id"):
                        add(path, "picker", field)
                if value is None or evaluate.is_spec_group(field):
                    continue
                children = field.get("children") or ()
                if enabled and not is_on:
                    # Only the switch does anything while the section is off.
                    children = [child for child in children if child["path"] == enabled["path"]]
                walk(children, value, field.get("bind") or {}, enabled["path"] if enabled else "")

        walk(self._engine.fields, start.params, {}, "")

    def _tries(self, control: _Control, at: _At) -> list[tuple[str, Values]]:
        """Each `PATH=VALUE` to try on `at.start`, with the values it gives."""
        path, field, entry = control.path, at.field, at.entry
        if control.kind == "picker":
            options = self._preset_options(field, entry)
        elif field["type"] == "group":  # the switch of an optional group
            off = at.start.params
            for name in path.split("."):
                off = off.get(name) if off is not None else None
            setting = self._switch_on(field) if off is None else f"{path}=null"
            changed = self._changed(at.start, setting) if setting else None
            return [(setting, changed[0])] if changed else []
        else:
            options = _values_to_try(field, entry)

        start = _cache_key(at.start.params)
        tries = []
        for option in options:
            setting = f"{path}={option}"
            changed = self._changed(at.start, setting)
            if changed and _cache_key(changed[0]) != start:
                tries.append((setting, changed[0]))
        if control.kind == "picker" and len(tries) > MAX_PICKS:
            self._spread[path] = f"{MAX_PICKS} of {len(tries)}"
            tries = [tries[round(i * (len(tries) - 1) / (MAX_PICKS - 1))] for i in range(MAX_PICKS)]
        return tries

    def _preset_options(self, field: Field, entry: Mapping[str, Any]) -> list[str]:
        keys = workspace.named_presets(self._engine.components[field["component_id"]])
        if not evaluate.is_spec_group(field):
            return ["base", *keys]
        unfit = entry.get("incompatible") or {}
        keys = [key for key in keys if key not in unfit]
        return [*keys, "null"] if _is_auto(field) else keys

    def _changed(self, start: Start, setting: str) -> tuple[Values, dict[str, str]] | None:
        """The values and picks after `setting`, or None when a link in them cannot be used.

        Such a link is in the presets of a component, whose own check reports it.
        """
        params = copy.deepcopy(start.params)
        case = workspace.Case(start.key, start.key, {}, self._engine, params, dict(start.picks))
        try:
            evaluate.apply_settings(case, [setting])
        except ValueError:
            return None
        return case.params, case.picks

    def _build(self, params: Values) -> Outcome:
        self._build_ahead([params])
        return self._built[_cache_key(params)]

    def _build_ahead(self, cases: Sequence[Values]) -> None:
        """Have the outcome of each case ready for `_build`, several at a time when that saves waiting."""
        missing = {key: params for params in cases if (key := _cache_key(params)) not in self._built}
        if not missing:
            return
        outcomes = self._builder.build_each(list(missing.values()), self._seconds_each(), self._progress())
        for key, outcome in zip(missing, outcomes, strict=True):
            self._built[key] = outcome
            self._builds += 1

    def _seconds_each(self) -> float:
        return sum(self._preset_seconds) / max(len(self._preset_seconds), 1)

    def _progress(self) -> Progress:
        """Says on stderr, every so often, how many builds are done, on top of those done so far."""
        before = self._builds

        def say(done: int, total: int) -> None:
            now = time.monotonic()
            if now - self._said_at < (_TTY_HEARTBEAT_SECONDS if sys.stderr.isatty() else _HEARTBEAT_SECONDS):
                return
            self._said_at = now
            counts = f"{before + done}/{before + total} builds ({now - self._began:.0f}s)"
            print(f"sliders: {self._meta['name']}: {counts}", file=sys.stderr, flush=True)

        return say

    def _same(self, before: Values, after: Values) -> bool:
        """Whether two sets of values give the same parts, export layouts, file name and reference geometry."""
        one, other = self._build(before), self._build(after)
        if isinstance(one, Failed) or isinstance(other, Failed):
            return False
        if one.file_stem != other.file_stem or not geometry.same_shape(one.shape, other.shape):
            return False
        if not all(geometry.same_shape(a.shape, b.shape) for a, b in zip(one.layouts, other.layouts, strict=True)):
            return False
        if not self._meta.get("has_preview"):
            return True
        one_reference, other_reference = self._reference_of(before), self._reference_of(after)
        if one_reference is None or other_reference is None:
            return False
        return geometry.same_shape(one_reference, other_reference)

    def _reference_of(self, params: Values) -> tuple[geometry.Fingerprint, ...] | None:
        key = _cache_key(params)
        if key not in self._reference:
            self._reference[key] = self._builder.reference_of(params, self._seconds_each(), self._progress())
        return self._reference[key]


def _cache_key(params: Values) -> str:
    return json.dumps(params, sort_keys=True, default=str)


def _is_under(path: str, group: str) -> bool:
    """Whether `path` is `group` itself or something in it."""
    return path == group or path.startswith(f"{group}.")


def unknown_paths(fields: Sequence[Field], paths: Iterable[str]) -> list[str]:
    """Those of `paths` that name no parameter or group of a model."""

    def every_path(level: Sequence[Field]) -> Iterator[str]:
        for field in level:
            yield field["path"]
            yield from every_path(field.get("children") or ())

    known = set(every_path(fields))
    return [path for path in paths if path not in known]


def _is_auto(group: Field) -> bool:
    """Whether an optional spec has an Auto, which the app offers as a choice rather than as off."""
    return bool(group.get("nullable")) and "preset" in (group.get("dynamic") or ())


def _values_to_try(field: Field, entry: Mapping[str, Any]) -> list[str]:
    """The text of each other value to try: a number's limits, the other state of a switch, each other choice."""
    value = entry.get("value")
    kind = field["type"]
    if kind == "bool":
        return [text for text, state in (("true", True), ("false", False)) if state is not value]
    if kind == "enum":
        choices = [c for c in field["choices"] if c != str(value)]
        return [*choices, "null"] if field.get("nullable") and value is not None else choices
    options = []
    for keyword, inwards in (("min", math.ceil), ("max", math.floor)):
        limit = entry.get(keyword)
        if limit is None or not math.isfinite(limit):
            continue
        number = inwards(limit) if kind == "int" else _short(limit, inwards)
        if number != value:
            options.append(json.dumps(number))
    return options


def _short(limit: float, inwards: Callable[[float], int]) -> float:
    """`limit` without the float noise of a worked-out one, unless that would take it past the limit."""
    short = round(limit, 6)
    past = short < limit if inwards is math.ceil else short > limit
    return limit if past else short


def _damage(before: Built, after: Built) -> Iterator[tuple[str, str]]:
    """What is wrong with `after` that was not so before, as (code, message)."""
    split = list(_splits(before.geometry, after.geometry))
    yield from split
    if not after.layouts:
        yield from _lifts(before.geometry, after.geometry)
    for old, new in zip(before.layouts, after.layouts, strict=True):
        found = [] if split else list(_splits(old.geometry, new.geometry))  # not the same split once more
        if new.arrange:
            found += _lifts(old.geometry, new.geometry)
        yield from ((code, f"export layout {new.key!r}: {message}") for code, message in found)


def _splits(before: geometry.Geometry, after: geometry.Geometry) -> Iterator[tuple[str, str]]:
    earlier = {part.name: part for part in before.parts}
    for part in after.parts:
        if (old := earlier.get(part.name)) is None:
            continue
        if old.solids == 1 and part.solids > 1:
            yield "slider-splits-part", f"{part.name!r} becomes {part.solids} separate solids that do not join"


def _lifts(before: geometry.Geometry, after: geometry.Geometry) -> Iterator[tuple[str, str]]:
    # Only the whole of it: a part may well be off the bed where the model shows its parts put together.
    if before.is_on_bed:
        for code, message in geometry.problems(after, printable=True):
            if code == "off-the-bed":
                yield "slider-off-the-bed", message


def _label(preset: str, settings: Sequence[str]) -> str:
    """How a try reads: the settings for `show --with`, after the preset when it is not Base."""
    text = " ".join(settings)
    return text if preset == "base" else f"{preset}: {text}"


def _control_paths(fields: Sequence[Field]) -> Iterator[str]:
    """The path of every parameter that has a control to try, leaving out what a spec or `bind=` sets."""
    for field in fields:
        if field.get("hidden"):
            continue
        if field["type"] in _TRIED_TYPES:
            yield field["path"]
        elif field["type"] == "group" and not evaluate.is_spec_group(field):
            bound = field.get("bind") or {}
            yield from _control_paths([c for c in field.get("children") or () if c["name"] not in bound])


def _some(names: Sequence[str]) -> str:
    """The first few of `names`, and how many more there are."""
    more = f" and {len(names) - _MAX_LABELS} more" if len(names) > _MAX_LABELS else ""
    return ", ".join(names[:_MAX_LABELS]) + more


def merge_tries(checks: Sequence[Mapping[str, Any]]) -> list[Mapping[str, Any]]:
    """For text output, tries that went wrong the same way as one line that names them all.

    Those of one parameter are the same way when their messages differ only in their numbers, as both ends
    of a slider often do. Those of different parameters only when the messages are the same.
    """

    class Line(NamedTuple):
        labels: list[str]  # the tries it names, none for a check that is not a try
        before: str
        after: str  # the message around them
        check: Mapping[str, Any]

    def merge(lines: list[Line], same: Callable[[Line], Any]) -> list[Line]:
        merged: dict[Any, Line] = {}
        for index, line in enumerate(lines):
            key = same(line) if line.labels else index
            if key in merged:
                merged[key].labels.extend(line.labels)
            else:
                merged[key] = line._replace(labels=list(line.labels))
        return list(merged.values())

    def alike(line: Line, after: str) -> tuple[Any, ...]:
        check = line.check
        return check["code"], check["severity"], line.before, after, tuple(check.get("details") or ())

    lines = []
    for check in checks:
        label = ""
        if "with" in check:
            label = check["path"] if check["code"] == "slider-no-effect" else _label(check["key"], check["with"])
        before, found, after = check["message"].partition(f"[{label}] ")
        lines.append(Line([label] if label and found else [], before, after, check))
    lines = merge(lines, lambda line: (line.check.get("path"), alike(line, _NUMBER.sub("#", line.after))))
    lines = merge(lines, lambda line: alike(line, line.after))
    return [
        {**line.check, "message": f"{line.before}[{_some(line.labels)}] {line.after}"} if line.labels else line.check
        for line in lines
    ]
