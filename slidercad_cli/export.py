"""`slidercad-cli export`: export a model to STL, STEP, or 3MF."""

from __future__ import annotations

import argparse
import sys
from collections.abc import Mapping
from pathlib import Path
from typing import Any

from slidercad_worker import cad_warmup
from slidercad_worker import export as worker_export
from slidercad_worker.state import WorkerState

from . import current, evaluate, items, workspace


def _normalize_formats(raw_formats: list[str] | None) -> list[str]:
    if not raw_formats:
        return ["stl"]
    seen: set[str] = set()
    formats: list[str] = []
    for raw in raw_formats:
        fmt = str(raw or "").strip().lower().lstrip(".")
        if fmt not in worker_export.ALLOWED_EXPORT_FORMATS:
            raise workspace.SetupError(f"Unsupported export format: {raw}")
        if fmt not in seen:
            seen.add(fmt)
            formats.append(fmt)
    return formats or ["stl"]


def _unique_stem(base_stem: str, case_key: str, used_stems: set[str]) -> str:
    if base_stem not in used_stems:
        used_stems.add(base_stem)
        return base_stem
    case_suffix = worker_export.sanitize_filename_stem(case_key, "preset")
    candidate = f"{base_stem}_{case_suffix}"
    if candidate not in used_stems:
        used_stems.add(candidate)
        return candidate
    idx = 2
    while f"{candidate}_{idx}" in used_stems:
        idx += 1
    unique = f"{candidate}_{idx}"
    used_stems.add(unique)
    return unique


def _stem_without_settings(state: WorkerState, meta: Mapping[str, Any], preset: str) -> str:
    [case] = workspace.resolve_model_cases(state, meta, preset_key=preset)
    return state.get_export_filename(str(meta["id"]), case.params)["export_filename"]


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli export` and return an exit code."""
    formats = _normalize_formats(getattr(args, "formats", None))
    if args.settings and args.all_presets:
        raise workspace.SetupError("--with changes one set of values, so it cannot go with --all-presets")
    open_model = current.resolve_flag(args, args.target, "an ID, or a model's file or folder")
    if open_model is not None:
        state, meta, lib_root = current.find_model(open_model, args.library)
    else:
        state, resolved_targets = items.open_targets([args.target], args.library)
        meta, lib_root = workspace.resolve_single_model(state, resolved_targets[0])

    if args.out:
        out_dir = Path(args.out).expanduser()
    else:
        out_dir = workspace.configured_export_dir() or lib_root / "exports"
    out_dir = out_dir.resolve()
    model_id = str(meta["id"])
    fallback_stem = Path(str(meta["path"])).stem

    settings: list[str] = args.settings
    with workspace.model_output_to_stderr() as stdout:
        try:
            if open_model is not None:
                case, settings = current.resolve_case(state, meta, open_model, args.settings)
                cases = [case]
            elif args.settings:
                cases = [evaluate.case_with(state, meta, args.preset, args.settings).case]
            else:
                cases = workspace.resolve_model_cases(
                    state,
                    meta,
                    preset_key=args.preset,
                    all_presets=bool(args.all_presets),
                )
        except workspace.SetupError:
            raise
        except Exception as exc:
            workspace.print_failure(workspace.resolve_failure(state, exc, lib_root))
            return 1

        used_stems: set[str] = set()
        for case_key, params_dict, preset in cases:
            if preset.get("user_layer"):
                print(f"note: {case_key} is exported with the user's changes to it", file=sys.stderr)
            try:
                _, _, _, raw_stem = state.build_shape(model_id, params_dict)
                stem = worker_export.sanitize_filename_stem(raw_stem, fallback_stem)
                if settings and stem == _stem_without_settings(state, meta, case_key):
                    # The model does not name its files by these values, and must not replace its usual one.
                    stem += evaluate.file_name_suffix(settings)
                stem = _unique_stem(stem, case_key, used_stems)
                for fmt in formats:
                    out_path = out_dir / f"{stem}.{fmt}"
                    info, _ = state.export(
                        model_id,
                        params_dict,
                        fmt,
                        output_path=str(out_path),
                        quality=args.quality,
                    )
                    if info and info.get("path"):
                        print(info["path"], file=stdout)
            except Exception as exc:
                if isinstance(exc, RuntimeError) and not cad_warmup.HAS_BUILD123D:
                    raise workspace.SetupError(str(exc)) from exc
                label = f"[{case_key}{evaluate.with_note(settings)}] "
                workspace.print_failure(workspace.failure(state, exc, lib_root), label)
                return 1

    return 0
