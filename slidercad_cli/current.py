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


class OpenModel(NamedTuple):
    id: str
    preset: str  # "" while the model loads, or when it could not be loaded
    params: dict[str, Any]
    component_presets: dict[str, str]
    error: dict[str, str] | None  # what failed on screen: stage, message, and maybe summary and traceback
    layout: str = ""  # the export layout on screen, "" for the assembled parts
    selection: tuple[dict[str, Any], ...] = ()  # selected viewport faces/edges, empty when none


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
    raw_selection = state.get("selection")
    selection = (
        tuple(dict(item) for item in raw_selection if isinstance(item, dict)) if isinstance(raw_selection, list) else ()
    )
    return OpenModel(
        str(state["model"]),
        str(state.get("preset") or ""),
        dict(state.get("params") or {}),
        dict(state.get("component_presets") or {}),
        dict(state["error"]) if state.get("error") else None,
        str(state.get("layout") or ""),
        selection,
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
    return OpenState(
        open_model.preset, changed_values(open_model, entry, schema.get("defaults") or {}, fields, bundles)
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
) -> list[str]:
    """What the user has changed from the preset and not saved, each as `--with` takes it."""
    before = resolve_preset(defaults, fields, preset, bundles)
    picks = preset_picks.all_picks(fields, bundles, preset)
    return list(_changes(fields, open_model.params, before, open_model.component_presets, picks, bundles, fields))


def _changes(
    level: Sequence[evaluate.Field],
    now: Mapping[str, Any],
    before: Mapping[str, Any],
    picks_now: Mapping[str, str],
    picks_before: dict[str, str],
    bundles: evaluate.Bundles,
    all_fields: Sequence[evaluate.Field],
    bound: Mapping[str, str] | None = None,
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
                old = values_of(field, pick, bundles)
                preset_picks.pick(picks_before, path, pick, all_fields, bundles)
            if evaluate.is_spec_group(field):
                continue  # A model only picks a spec's preset. Its values are edited in the spec.
        elif old is None:
            yield f"{path}={{}}"
            old = copy.deepcopy(field.get("group_defaults") or {})
        yield from _changes(
            field.get("children") or (), value, old, picks_now, picks_before, bundles, all_fields, field.get("bind")
        )


def _as_text(field: evaluate.Field, value: Any) -> str:
    if value is not None and field["type"] in ("str", "enum"):
        return str(value)
    return json.dumps(value, ensure_ascii=False)


_FACE_GEOMETRY_NAMES = {
    "plane": "planar face",
    "cylinder": "cylindrical face",
    "cone": "conical face",
    "sphere": "spherical face",
    "torus": "toroidal face",
    "bezier": "bezier face",
    "bspline": "B-spline face",
    "revolution": "revolved face",
    "extrusion": "extruded face",
    "offset": "offset face",
}

_EDGE_GEOMETRY_NAMES = {
    "line": "line edge",
    "circle": "circular edge",
    "ellipse": "elliptical edge",
    "hyperbola": "hyperbolic edge",
    "parabola": "parabolic edge",
    "bezier": "bezier edge",
    "bspline": "B-spline edge",
    "offset": "offset edge",
}


def _fmt_num(value: Any, decimals: int = 2) -> str:
    try:
        num = round(float(value), decimals) + 0.0
    except (TypeError, ValueError):
        return str(value)
    return f"{num:.{decimals}f}".rstrip("0").rstrip(".")


def _fmt_vec(vec: Sequence[Any], decimals: int = 3) -> str:
    return "(" + ", ".join(_fmt_num(v, decimals) for v in vec) + ")"


def _is_num(value: Any) -> bool:
    return isinstance(value, (int, float)) and not isinstance(value, bool)


def selection_lines(selection: Sequence[Mapping[str, Any]]) -> list[str]:
    """Selected viewport faces or edges formatted for `show --current` text output."""
    if not selection:
        return []
    lines = ["Selected in viewport:"]
    for el in selection:
        kind = str(el.get("kind") or "element")
        index = el.get("index")
        part = str(el.get("part") or "")
        geom = str(el.get("geometry") or "")
        ref_tag = " (reference)" if el.get("reference") else ""

        if kind == "face":
            geom_label = _FACE_GEOMETRY_NAMES.get(geom, f"{geom} face" if geom and geom != "other" else "face")
        elif kind == "edge":
            geom_label = _EDGE_GEOMETRY_NAMES.get(geom, f"{geom} edge" if geom and geom != "other" else "edge")
        else:
            geom_label = geom or kind
        if curvature := el.get("curvature"):
            geom_label = f"{curvature} {geom_label}"

        metrics: list[str] = [geom_label]
        diameter, radius = el.get("diameter"), el.get("radius")
        major_radius, minor_radius = el.get("major_radius"), el.get("minor_radius")
        min_diameter, max_diameter = el.get("min_diameter"), el.get("max_diameter")
        if _is_num(major_radius) and _is_num(minor_radius):
            metrics.append(f"major radius {_fmt_num(major_radius)} mm, minor radius {_fmt_num(minor_radius)} mm")
        elif _is_num(major_radius) and _is_num(radius):
            metrics.append(f"major radius {_fmt_num(major_radius)} mm, minor radius {_fmt_num(radius)} mm")
        elif _is_num(min_diameter) and _is_num(max_diameter):
            metrics.append(f"diameter {_fmt_num(min_diameter)} to {_fmt_num(max_diameter)} mm")
        elif _is_num(diameter) and _is_num(radius):
            metrics.append(f"diameter {_fmt_num(diameter)} mm (radius {_fmt_num(radius)} mm)")
        elif _is_num(diameter):
            metrics.append(f"diameter {_fmt_num(diameter)} mm")
        elif _is_num(radius):
            metrics.append(f"radius {_fmt_num(radius)} mm")

        arc = el.get("arc_degrees")
        if _is_num(arc) and (float(arc) < 359.5 or geom in ("cylinder", "circle")):
            metrics.append(f"arc {_fmt_num(arc, 1)}°")
        if _is_num(el.get("area")):
            metrics.append(f"area {_fmt_num(el['area'])} mm²")
        if _is_num(el.get("length")):
            metrics.append(f"length {_fmt_num(el['length'])} mm")

        idx_text = f" #{index}" if index is not None else ""
        part_text = f' on "{part}"{ref_tag}' if part else ref_tag
        lines.append(f"  {kind}{idx_text}{part_text} — {', '.join(metrics)}")

        pose: list[str] = []
        if isinstance(center := el.get("center"), Sequence) and len(center) == 3:
            pose.append(f"center {_fmt_vec(center, 2)} mm")
        if isinstance(normal := el.get("normal"), Sequence) and len(normal) == 3:
            pose.append(f"normal {_fmt_vec(normal, 4)}")
        if isinstance(axis := el.get("axis"), Sequence) and len(axis) == 3:
            pose.append(f"axis {_fmt_vec(axis, 4)}")
        if isinstance(direction := el.get("direction"), Sequence) and len(direction) == 3:
            pose.append(f"direction {_fmt_vec(direction, 4)}")
        if pose:
            lines.append(f"    {', '.join(pose)}")

        start, end = el.get("start"), el.get("end")
        if isinstance(start, Sequence) and len(start) == 3 and isinstance(end, Sequence) and len(end) == 3:
            lines.append(f"    start {_fmt_vec(start, 2)} to end {_fmt_vec(end, 2)} mm")

        bounds = el.get("bounds")
        if isinstance(bounds, Mapping):
            bmin, bmax, bsize = bounds.get("min"), bounds.get("max"), bounds.get("size")
            if (
                isinstance(bmin, Sequence)
                and len(bmin) == 3
                and isinstance(bmax, Sequence)
                and len(bmax) == 3
                and isinstance(bsize, Sequence)
                and len(bsize) == 3
            ):
                axes_text = ", ".join(
                    f"{axis_name} {_fmt_num(bmin[i], 2)} to {_fmt_num(bmax[i], 2)} ({_fmt_num(bsize[i], 2)} mm)"
                    for i, axis_name in enumerate(("X", "Y", "Z"))
                )
                lines.append(f"    bounds {axes_text}")
    return lines
