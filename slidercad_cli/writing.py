"""What `defaults update` and `preset save` share: which models they write to, and which values they take.

Nothing is written until all of it has passed.
"""

from __future__ import annotations

import argparse
import contextlib
import json
import sys
from collections.abc import Callable, Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad.presets import component_links, resolve_preset

from slidercad_worker import coercion, library_isolation, model_loader
from slidercad_worker.state import WorkerState

from . import current, evaluate, items, presets, workspace
from . import picks as preset_picks

# The functions of a model whose failure leaves it unknown whether a value suits it.
_JUDGING_KEYWORDS = ("min", "max", "compatible", "preset")


class Refusal(Exception):
    """Values or a file that are not written, and why: exit code 1. `details` are for `--json`."""

    def __init__(self, message: str, *, lines: Sequence[str] = (), **details: Any) -> None:
        super().__init__(message)
        self.lines = lines  # what text output shows under the message
        self.details = details


class Target(NamedTuple):
    state: WorkerState
    item: dict[str, Any]  # as `items.find_item` gives it
    meta: dict[str, Any]
    library: dict[str, Any]
    open_model: current.OpenModel | None

    @property
    def id(self) -> str:
        return str(self.item["id"])

    @property
    def is_spec(self) -> bool:
        return self.item["kind"] == "spec"


class Draft(NamedTuple):
    """The values to write, and what they are made from."""

    values: evaluate.Values
    picks: dict[str, str]  # the preset of each component and spec group that the app shows a picker for
    defaults: dict[str, Any]
    fields: Sequence[evaluate.Field]
    bundles: evaluate.Bundles


def run(args: argparse.Namespace, write: Callable[[argparse.Namespace], tuple[dict[str, Any], str]]) -> int:
    """Run a command that returns its JSON payload and its text, print one of them, and return the exit code."""
    try:
        with workspace.model_output_to_stderr():
            payload, text = write(args)
    except Refusal as refusal:
        if args.json:
            _print_json({"ok": False, "error": str(refusal), **refusal.details})
        else:
            print("\n  ".join([f"error: {refusal}", *refusal.lines]), file=sys.stderr)
        return 1
    if args.json:
        _print_json({"ok": True, **payload})
    else:
        print(text)
    return 0


def _print_json(payload: Mapping[str, Any]) -> None:
    print(json.dumps({"version": 1, **payload}, indent=2, ensure_ascii=False))


def open_target(target: str, open_model: current.OpenModel | None, extra_libraries: Sequence[str]) -> Target:
    """The model, component or spec to write to: the open one, or the one with this ID or file.

    Raises SetupError for one that is not in a library of the user's, and Refusal for a file without parameters.
    """
    if open_model is not None:
        state, _, _ = current.find_model(open_model, extra_libraries)
        item = items.find_item(state, open_model.id, None)
    else:
        is_path = Path(target).expanduser().exists()
        state, resolved = workspace.build_workspace([target] if is_path else [], extra_libraries)
        item = items.find_item(state, target, resolved[0] if is_path else None)

    library, path = state.libraries.by_id[item["library_id"]], Path(item["path"]).resolve()
    if not library["registered"] or not library_isolation.path_is_within(path, [Path(library["root"])]):
        raise workspace.SetupError(
            f"Only files inside your own libraries are written to, and {path} is in none of them: "
            "add its library in SliderCAD, or name its folder with --library DIR"
        )
    if item["error"]:
        raise Refusal(item["error"])
    if item["kind"] in ("helper", "script"):
        raise Refusal(f"{item['id']} is a {item['kind']}, which has no parameters to save values for")
    return Target(state, item, state.models[item["id"]], library, open_model)


def is_read_only(target: Target) -> bool:
    """Whether any library holding the file is read-only."""
    path = Path(target.item["path"]).resolve()
    return bool(
        target.library["read_only"]
        or any(
            lib["read_only"] and library_isolation.path_is_within(path, [Path(lib["root"])])
            for lib in target.state.libraries
        )
    )


@contextlib.contextmanager
def refusing_errors(target: Target) -> Iterator[None]:
    """Make an error of the model's own code, presets or file a Refusal that says where it is from."""
    try:
        yield
    except (Refusal, workspace.SetupError):
        raise
    except Exception as exc:
        found = workspace.resolve_failure(target.state, exc, Path(target.library["root"]))
        trace = {"trace": found.trace} if found.trace else {}
        raise Refusal(found.message, lines=found.lines, **trace) from exc


def draft(target: Target, listing: Sequence[Mapping[str, Any]], start: str | None, settings: Sequence[str]) -> Draft:
    """The values on screen, or those of the preset `start`, or the model's defaults, with `settings` on top.

    A spec has no defaults, so without a preset it starts from nothing. Raises SetupError for a preset or a
    setting that the model does not have.
    """
    state, meta = target.state, target.meta
    schema = state.get_schema(target.id)
    fields, defaults = schema.get("fields") or [], schema.get("defaults") or {}
    bundles = workspace.collect_component_bundles(state, fields)
    on_screen: list[str] = []
    if target.open_model is not None:
        start, on_screen = current.resolve_state(state, meta, target.open_model, schema=schema, listing=listing)
    preset = workspace.find_preset(listing, start) if start is not None else None

    values = {} if preset is None and target.is_spec else resolve_preset(defaults, fields, preset, bundles)
    picks = preset_picks.all_picks(fields, bundles, preset)
    evaluate.apply_on_screen(values, fields, bundles, picks, on_screen)
    evaluate.apply_settings(values, fields, bundles, picks, settings)
    shown = component_links(fields)
    return Draft(values, {path: key for path, key in picks.items() if path in shown}, defaults, fields, bundles)


def _group_is_off(values: Mapping[str, Any], path: str) -> bool:
    """Whether `path`, or a group around it, is `None` in `values`."""
    curr: Any = values
    for part in path.split("."):
        if not isinstance(curr, Mapping) or part not in curr:
            return False
        curr = curr[part]
        if curr is None:
            return True
    return False


def check_values(target: Target, draft: Draft, settings: Sequence[str]) -> None:
    """Raise Refusal for values that the model refuses, that are past a limit, or that it cannot judge."""
    state, (values, picks, _, fields, bundles) = target.state, draft
    for path, group in component_links(fields).items():
        if _group_is_off(values, path):
            continue
        known = [preset["key"] for preset in bundles[group["component_id"]]["presets"]]
        if not evaluate.is_spec_group(group):
            known.insert(0, presets.BASE)
        if picks[path] not in known:
            raise Refusal(f"{path} uses the preset {picks[path]!r}, which {group['component_id']} does not have")

    meta, module = state.load_model_module(target.id)
    params_cls, _ = model_loader.resolve_entrypoints(meta, module)
    if params_cls is not None:
        with model_loader.running(meta, state.libraries):
            coercion.instantiate_dataclass(params_cls, values)

    entries = evaluate.field_answers(state, meta, fields, values, bundles, picks)
    problems = list(evaluate.value_problems(fields, values, entries, settings))
    crossed = {problem.path for problem in problems if problem.code == "inverted-limits"}
    for entry in evaluate.checked_entries(fields, values, entries, settings):
        for keyword, error in (entry.get("errors") or {}).items():
            if keyword in _JUDGING_KEYWORDS and entry["path"] not in crossed:
                message = f"{entry['path']}: its {keyword}= failed, so its value cannot be checked: {error}"
                problems.append(evaluate.Problem("dynamic-error", entry["path"], message, {"keyword": keyword}))
    if problems:
        raise Refusal(
            f"Nothing was saved: {'; '.join(problem.message for problem in problems)}",
            violations=[{"path": p.path, "code": p.code, "message": p.message, **p.about} for p in problems],
        )
