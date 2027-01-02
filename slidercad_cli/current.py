"""The model open in SliderCAD, for `--current` on `show`, `check`, `preview`, `measure` and `export`.

The running app keeps a small file with the model on screen (`internal/openmodel`). Only the launcher can
tell that the app is still running, so it names the file in SLIDERCAD_OPEN_MODEL_FILE, or leaves that empty.
"""

from __future__ import annotations

import argparse
import copy
import json
import os
import re
import types
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad.layouts import LayoutSpec, find_layout
from slidercad.presets import resolve_preset

from slidercad_worker import errors as worker_errors
from slidercad_worker.state import WorkerState

from . import evaluate, presets, workspace
from . import picks as preset_picks

OPEN_MODEL_ENV = "SLIDERCAD_OPEN_MODEL_FILE"

# What it means that one of these failed, for which the app has no plain words.
_STAGE_SUMMARIES = {
    "reference": "The part built, but its reference geometry did not.",
    "layout": "The part built, but its export layout did not.",
}


class NothingOpen(Exception):
    """There is no open model. The message says why, for the user."""


_EMPTY_LINKS: Mapping[str, str] = types.MappingProxyType({})


class OpenModel(NamedTuple):
    id: str
    preset: str  # "" while the model loads, or when it could not be loaded
    params: dict[str, Any]
    component_presets: dict[str, str]
    error: dict[str, str] | None  # what failed on screen: stage, message, and maybe summary and traceback
    layout: str = ""  # the export layout on screen, "" for the assembled parts
    links: Mapping[str, str] = _EMPTY_LINKS  # active variable links on screen


def read() -> OpenModel:
    """The model on screen, or NothingOpen."""
    path = os.environ.get(OPEN_MODEL_ENV)
    if path is None:
        raise NothingOpen(
            "Only the slidercad-cli command that comes with this version of SliderCAD can tell which model is open."
        )
    try:
        state = json.loads(Path(path).read_text(encoding="utf-8")) if path else None
    except (OSError, ValueError):  # it has just quit
        state = None
    if not isinstance(state, dict):
        raise NothingOpen("SliderCAD is not running.")
    if not state.get("model"):
        raise NothingOpen("No model is open in SliderCAD.")
    return OpenModel(
        str(state["model"]),
        str(state.get("preset") or ""),
        dict(state.get("params") or {}),
        dict(state.get("component_presets") or {}),
        dict(state["error"]) if state.get("error") else None,
        str(state.get("layout") or ""),
        dict(state.get("links") or {}),
    )


def resolve_flag(args: argparse.Namespace, target: str | Sequence[str] | None, takes: str) -> OpenModel | None:
    """The model on screen when `--current` was given, else None. `takes` says what `target` may be.

    Raises SetupError for arguments that do not go together, and NothingOpen.
    """
    if args.current == bool(target):
        raise workspace.SetupError(f"{args.command} takes {takes}, or --current for the model open in SliderCAD")
    if not args.current:
        return None
    if args.preset is not None:
        raise workspace.SetupError("--current already has the preset that is open; change its values using --with")
    if getattr(args, "all_presets", False):
        raise workspace.SetupError("--current is the one preset that is open, so it cannot go with --all-presets")
    return read()


def find_model(
    open_model: OpenModel, extra_libraries: Sequence[str | Path] = (), *, config_path: Path | None = None
) -> tuple[WorkerState, dict[str, Any], Path]:
    """A workspace, and the open model's `meta` and library root in it.

    Found by its ID alone, which could also read as a path from the working directory.
    """
    state, _ = workspace.build_workspace([], extra_libraries, config_path=config_path)
    meta = state.models.get(open_model.id)
    if meta is None:
        raise workspace.SetupError(f"The model open in SliderCAD is no longer in a library: {open_model.id}")
    return state, meta, Path(state.libraries.by_id[meta["library_id"]]["root"])


class OpenState(NamedTuple):
    preset: str
    changed: list[str]  # what `changed_values` gives


def resolve_state(
    state: WorkerState,
    meta: Mapping[str, Any],
    open_model: OpenModel,
    *,
    schema: Mapping[str, Any] | None = None,
    listing: Sequence[Mapping[str, Any]] | None = None,
) -> OpenState:
    """The open preset, which may be the user's, and what has been changed from it.

    Raises ValueError when the app has no values yet, or the preset is gone or cannot be read.
    """
    if meta.get("parametric") is False:
        return OpenState(presets.BASE, [])
    if not open_model.preset:
        raise ValueError("SliderCAD has not loaded this model's values yet")
    if listing is None:
        listing = workspace.model_presets(state, meta).listing
    entry = next((entry for entry in listing if entry["key"] == open_model.preset), None)
    if entry is None:
        raise ValueError(f"The preset open in SliderCAD is no longer there: {open_model.preset}")
    if schema is None:
        schema = state.get_schema(str(meta["id"]))
    fields = schema.get("fields") or []
    bundles = workspace.collect_component_bundles(state, fields)
    vars_map = workspace.user_variable_values(state)
    return OpenState(
        open_model.preset,
        changed_values(open_model, entry, schema.get("defaults") or {}, fields, bundles, variables=vars_map),
    )


def resolve_case(
    state: WorkerState, meta: Mapping[str, Any], open_model: OpenModel, settings: Sequence[str]
) -> tuple[workspace.Case, list[str]]:
    """The values on screen with `settings` on top, to build, and everything that was changed from the preset.

    Raises SetupError when one of `settings` is not one the model takes, and ValueError as `resolve_state` does.
    """
    workspace.require_geometry(meta)
    # First, as a model that does not import has no values on screen either, and this says why.
    schema = None if meta.get("parametric") is False else state.get_schema(str(meta["id"]))
    preset, changed = resolve_state(state, meta, open_model, schema=schema)
    case = evaluate.case_with(state, meta, preset, settings, on_screen=changed).case
    return case, [*changed, *settings]


def resolve_layout(
    state: WorkerState, meta: Mapping[str, Any], open_model: OpenModel | None, asked: str | None
) -> LayoutSpec | None:
    """The export layout that `--layout` asks for, else the one on screen. None is for the assembled parts.

    Raises SetupError for one that the model does not have.
    """
    layouts = state.get_layouts(str(meta["id"]))
    if asked is None:
        # One that has just left the code is no longer on screen either.
        on_screen = open_model.layout if open_model else ""
        return next((layout for layout in layouts if layout.key == on_screen), None)
    try:
        return find_layout(layouts, asked)
    except ValueError as exc:
        raise workspace.SetupError(f"--layout: {exc}") from exc


def screen_error(error: Mapping[str, str], state: WorkerState) -> dict[str, Any]:
    """The error on screen, with `trace`, the library lines that raised it, when its traceback names any."""
    trace = worker_errors.printed_library_frames(error.get("traceback") or "", workspace.library_roots(state))
    return {**error, "trace": trace} if trace else dict(error)


def error_lines(error: Mapping[str, Any], lib_root: Path) -> list[str]:
    """What failed and where, for text output."""
    message, summary = error["message"], error.get("summary")
    # The app's message leaves out the exception's type, without which a KeyError is only a name.
    named = re.findall(rf"^([A-Za-z_][\w.]*): {re.escape(message)}", error.get("traceback") or "", re.MULTILINE)
    if named:
        message = f"{named[-1]}: {message}"
    summary = _STAGE_SUMMARIES.get(error["stage"], summary)
    label = "Warning on screen: " if error["stage"] == "reference" else "Error on screen: "
    first, *rest = (f"{summary} ({message})" if summary else message).splitlines()
    indent = " " * len(label)
    places = workspace.trace_lines(error.get("trace") or (), lib_root)
    return [f"{label}{first}", *(f"{indent}{line}" for line in [*rest, *places])]


def changed_values(
    open_model: OpenModel,
    preset: Mapping[str, Any],
    defaults: Mapping[str, Any],
    fields: Sequence[evaluate.Field],
    bundles: evaluate.Bundles,
    *,
    variables: Mapping[str, float | int] | None = None,
) -> list[str]:
    """What the user has changed from the preset and not saved, each as `--with` takes it."""
    before = resolve_preset(defaults, fields, preset, bundles, variables=variables)
    picks = preset_picks.all_picks(fields, bundles, preset)
    return list(
        _changes(
            fields,
            open_model.params,
            before,
            open_model.component_presets,
            picks,
            bundles,
            fields,
            variables=variables,
        )
    )


def _changes(
    level: Sequence[evaluate.Field],
    now: Mapping[str, Any],
    before: Mapping[str, Any],
    picks_now: Mapping[str, str],
    picks_before: dict[str, str],
    bundles: evaluate.Bundles,
    all_fields: Sequence[evaluate.Field],
    bound: Mapping[str, str] | None = None,
    *,
    variables: Mapping[str, float | int] | None = None,
) -> Iterator[str]:
    for field in level:
        name, path = field["name"], field["path"]
        # What bind= sets follows from another value. What the model has since dropped is gone.
        if name not in now or name in (bound or {}) or field.get("hidden"):
            continue
        value, old = now[name], before.get(name)
        if field["type"] != "group":
            if value != old:
                yield f"{path}={_as_text(field, value)}"
            continue
        if value is None:
            if old is not None:
                yield f"{path}=null"
            continue
        if not isinstance(value, Mapping):
            continue  # It has just become a group in the code, and the app has yet to reload.
        if field.get("component_id"):
            pick = picks_now.get(path) or presets.BASE
            if old is None or pick != picks_before.get(path):
                yield f"{path}={pick}"
                values_of = evaluate.switched_on if old is None else evaluate.component_values
                old = values_of(field, pick, bundles, variables=variables)
                preset_picks.pick(picks_before, path, pick, all_fields, bundles)
            if evaluate.is_spec_group(field):
                continue  # A model only picks a spec's preset. Its values are edited in the spec.
        elif old is None:
            yield f"{path}={{}}"
            old = copy.deepcopy(field.get("group_defaults") or {})
        yield from _changes(
            field.get("children") or (),
            value,
            old,
            picks_now,
            picks_before,
            bundles,
            all_fields,
            field.get("bind"),
            variables=variables,
        )


def _as_text(field: evaluate.Field, value: Any) -> str:
    if value is not None and field["type"] in ("str", "enum"):
        return str(value)
    return json.dumps(value, ensure_ascii=False)
