"""`slidercad-cli preset save`: add a preset or change one, in the library's presets or the user's own."""

from __future__ import annotations

import argparse
import copy
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad_worker import presets as worker_presets

from . import current, preset_store, presets, show, workspace, writing


def schema_shape(defaults: Mapping[str, Any], fields: Sequence[Mapping[str, Any]]) -> dict[str, Any]:
    """`defaults` with every group a preset may fill in place, those that are off too (`buildSchemaShape` in Go)."""
    shape = copy.deepcopy(dict(defaults))
    for field in fields:
        name = field["name"]
        if field["type"] != "group":
            shape.setdefault(name, None)  # a spec's fields have no default
            continue
        group = shape.get(name)
        shape[name] = schema_shape(
            group if isinstance(group, Mapping) else field.get("group_defaults") or {}, field.get("children") or ()
        )
    return shape


def _choose_scope(asked: str | None, target: writing.Target, key: str, user_path: Path | None) -> str:
    """Where to save: where `--scope` says, else where the preset is, else where the app puts new ones.

    Raises Refusal for a place that cannot be written to.
    """
    if key == presets.BASE and (asked == "library" or user_path is None):
        raise writing.Refusal(
            "The values of base are the model's defaults, in its code: change them with `defaults update`"
        )
    scope = asked
    if scope is None:
        saved = presets.load(user_path).get("presets") if user_path is not None else None
        scope = "user" if key == presets.BASE or key in (saved or {}) else target.library["new_presets"]
    if scope == "user" and user_path is None:
        raise writing.Refusal(
            f"{target.library['name']} is not one of SliderCAD's libraries, so there are no user presets for it: "
            "use --scope library"
        )
    if scope == "library" and writing.is_read_only(target):
        hint = ": use --scope user to save it with your own presets" if user_path is not None else ""
        raise writing.Refusal(f"{target.library['name']} is a read-only library{hint}")
    return scope


def _label_for(key: str) -> str:
    return key.replace("_", " ").replace("-", " ").strip().title() or key


def _save(args: argparse.Namespace) -> tuple[dict[str, Any], str]:
    words = [word for word in (args.first, args.second) if word is not None]
    if len(words) != (1 if args.current else 2):
        raise workspace.SetupError("preset save takes ID_OR_FILE KEY, or --current KEY for the model open in SliderCAD")
    *named, key = [word.strip() for word in words]
    target_arg = named[0] if named else ""
    open_model = current.resolve_flag(args, target_arg, "ID_OR_FILE KEY")
    target = writing.open_target(target_arg, open_model, args.library)
    if key == presets.BASE and target.is_spec:
        raise workspace.SetupError("A spec has no base preset")

    with writing.refusing_errors(target):
        user_path = workspace.user_presets_file(target.state, target.meta)
        listing = workspace.model_presets(target.state, target.meta).listing
        existing = next((entry for entry in listing if entry["key"] == key), None)
        if existing is None and (not key or any(char.isspace() or not char.isprintable() for char in key)):
            raise workspace.SetupError(f"A preset's key cannot be empty or hold spaces, got {key!r}")
        scope = _choose_scope(args.scope, target, key, user_path)

        if scope == "library" and existing is not None and existing["source"] == "user":
            raise writing.Refusal(
                f"{key} is one of your own presets: use --scope user, or move it to the library in SliderCAD"
            )

        start = args.preset
        if start is None and existing is not None:
            start = key
        draft = writing.draft(target, listing, start, args.settings)
        # The user's changes to a library preset are measured against that preset, as the library has it.
        is_change = scope == "user" and existing is not None and existing["source"] == "library"
        below = {k: v for k, v in existing.items() if k != "user_layer"} if existing and is_change else None
        prepared = worker_presets.prepare_save(
            {
                "is_spec": target.is_spec,
                "defaults": draft.defaults,
                "fields": draft.fields,
                "components": draft.bundles,
                "params": draft.values,
                "component_presets": draft.picks,
                "below": below,
            }
        )
        writing.check_values(target, draft, args.settings)

        user_root = target.library["user_presets_root"]
        saved = preset_store.save(
            {
                "model_id": target.id,
                "model_dir": str(Path(target.item["path"]).parent),
                "user_root": str(user_root.absolute()) if user_root is not None else "",
                "library_only": user_root is None,
                "key": key,
                "scope": scope,
                "label": _label_for(key) if args.label is None and existing is None else args.label,
                "description": args.description,
                "values": {
                    # A spec has no Base to differ from, so its own presets hold every value.
                    "full_snapshot": target.is_spec and below is None,
                    "params": prepared["params"],
                    "baseline": prepared["baseline"],
                    "schema_shape": schema_shape(draft.defaults, draft.fields),
                    "component_presets": prepared["component_presets"],
                },
            }
        )

    report = {
        "id": target.id,
        **saved,
        "component_presets": saved.get("component_presets") or {},
        "params": saved.get("params") or {},
    }
    return report, _format_text(report, is_change or key == presets.BASE)


def _format_text(report: Mapping[str, Any], is_change: bool) -> str:
    """What was done and where, then what the preset holds. `is_change` is for the user's changes to a preset."""
    preset = f'preset {report["key"]}, "{report["label"]}", of {report["id"]}'
    done = {
        "created": f"Created {preset}",
        "updated": f"Saved your changes to {preset}" if is_change else f"Updated {preset}",
        "cleared": f"Dropped your changes to {preset}, as they no longer change anything",
        "unchanged": f"Nothing to change in {preset}",
    }
    whose = "your own presets" if report["scope"] == "user" else "the library's presets"
    lines = [done[report["action"]], f"  File:        {report['path']} ({whose})"]
    if report["description"]:
        lines.append(f"  Description: {report['description']}")
    lines.append(f"  Values:      {', '.join(show.override_values(report)) or 'none of its own'}")
    if report["verification_reset"]:
        lines.append("It is unverified again, as its values changed")
    return "\n".join(lines)


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli preset save` and return an exit code."""
    return writing.run(args, _save)
