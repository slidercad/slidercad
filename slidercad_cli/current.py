"""The model open in SliderCAD, for `slidercad-cli show --current`.

The running app keeps a small file with the model on screen (`internal/openmodel`). Only the launcher can
tell that the app is still running, so it names the file in SLIDERCAD_OPEN_MODEL_FILE, or leaves that empty.
"""

from __future__ import annotations

import copy
import json
import os
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad.presets import component_picks, resolve_preset

from . import evaluate, presets

OPEN_MODEL_ENV = "SLIDERCAD_OPEN_MODEL_FILE"


class NothingOpen(Exception):
    """There is no open model to show. The message says why, for the user."""


class OpenModel(NamedTuple):
    id: str
    preset: str  # "" while the model loads, or when it could not be loaded
    params: dict[str, Any]
    component_presets: dict[str, str]


def read() -> OpenModel:
    """The model on screen, or NothingOpen."""
    path = os.environ.get(OPEN_MODEL_ENV)
    if path is None:
        raise NothingOpen(
            "Only the slidercad-cli command that comes with this version of SliderCAD can show the current model."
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
    )


def changed_values(
    open_model: OpenModel,
    preset: Mapping[str, Any],
    defaults: Mapping[str, Any],
    fields: Sequence[evaluate.Field],
    bundles: evaluate.Bundles,
) -> list[str]:
    """What the user has changed from the preset and not saved, each as `--with` takes it."""
    before = resolve_preset(defaults, fields, preset, bundles)
    picks = component_picks(fields, bundles, preset)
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
                old = evaluate.component_values(field, pick, bundles)
                # The groups inside it move to what the picked preset uses.
                inside = component_picks(all_fields, bundles, {"component_presets": {path: pick}})
                picks_before.update({p: key for p, key in inside.items() if p.startswith(f"{path}.")})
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
