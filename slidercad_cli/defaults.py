"""`slidercad-cli defaults update`: make values the model's defaults, in its code."""

from __future__ import annotations

import argparse
import sys
from collections.abc import Mapping
from pathlib import Path
from typing import Any

from . import current, preset_store, presets, workspace, writing


def _reset_base_verification(meta: Mapping[str, Any]) -> bool:
    """Put Base's verification back to unverified, as it was for the old defaults. Returns whether there was one.

    The defaults are written by now, so a presets file that cannot be changed is only a warning.
    """
    doc, error = presets.read_file(Path(str(meta["presets_path"])))
    try:
        if error:
            raise ValueError(error)
        if not presets.is_tested(doc.get(presets.BASE)):
            return False
        return preset_store.downgrade_base_verification(Path(str(meta["path"])))
    except (ValueError, workspace.SetupError) as exc:
        print(f"warning: the defaults were updated, but not the verification of Base: {exc}", file=sys.stderr)
        return False


def _update(args: argparse.Namespace) -> tuple[dict[str, Any], str]:
    open_model = current.resolve_flag(args, args.target, "an ID or a model's file")
    if open_model is None and args.preset is None and not args.settings:
        raise workspace.SetupError(
            "defaults update needs new values: --with PATH=VALUE, --from PRESET, or --current for those on screen"
        )
    target = writing.open_target(args.target, open_model, args.library)
    if target.is_spec:
        raise writing.Refusal(
            f"{target.id} is a spec, which has no defaults in its code: change its presets with `preset save`"
        )
    if writing.is_read_only(target):
        raise writing.Refusal(f"{target.library['name']} is a read-only library, so its models cannot be changed")

    with writing.refusing_errors(target):
        # Values that come from no preset do not need a presets file that can be read.
        starts_from_preset = open_model is not None or args.preset is not None
        listing = workspace.model_presets(target.state, target.meta).listing if starts_from_preset else []
        draft = writing.draft(target, listing, args.preset, args.settings)
        writing.check_values(target, draft, args.settings)

        answer = target.state.update_defaults(target.id, draft.values, component_presets=draft.picks)
        if answer["ok"] and answer["changes"] and not args.dry_run:
            answer = target.state.update_defaults(
                target.id,
                draft.values,
                dry_run=False,
                expected_sha256=answer["sha256"],
                component_presets=draft.picks,
            )

    report = {
        "id": target.id,
        "file": target.item["file"],
        "path": target.item["path"],
        "dry_run": args.dry_run,
        "updated": answer.get("updated", 0),
        "sha256": answer.get("sha256", ""),
        "changes": answer.get("changes", []),
        "unsupported": answer.get("unsupported", []),
        "verification_reset": False,
    }
    unsupported = [f"{field['path']}: {field['reason']}" for field in report["unsupported"]]
    if not answer["ok"]:
        raise writing.Refusal(answer["error"], lines=unsupported, **report)
    if unsupported and not report["changes"]:
        raise writing.Refusal(
            "None of these values can be updated in the model's code, so nothing was written",
            lines=unsupported,
            **report,
        )
    if report["updated"]:
        report["verification_reset"] = _reset_base_verification(target.meta)
    return report, _format_text(report, unsupported)


def _format_text(report: Mapping[str, Any], unsupported: list[str]) -> str:
    if not report["changes"]:
        return f"Nothing to change: these are the defaults of {report['id']} already"
    done = "Would update" if report["dry_run"] else "Updated"
    lines = [f"{done} the defaults of {report['id']} in {report['path']}"]
    lines += [f"  {change['path']}: {change['old_literal']} -> {change['new_literal']}" for change in report["changes"]]
    if unsupported:
        lines += ["These cannot be updated automatically:", *(f"  {field}" for field in unsupported)]
    if report["verification_reset"]:
        lines.append("Base is unverified again, as its values changed")
    return "\n".join(lines)


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli defaults update` and return an exit code."""
    return writing.run(args, _update)
