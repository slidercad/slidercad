"""`slidercad-cli export`: export a model to STL, STEP, or 3MF."""

from __future__ import annotations

import argparse
import sys
from pathlib import Path

from slidercad_worker import cad_warmup
from slidercad_worker import errors as worker_errors
from slidercad_worker import export as worker_export

from . import workspace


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


def run(args: argparse.Namespace) -> int:
    """Execute `slidercad-cli export` and return an exit code."""
    formats = _normalize_formats(getattr(args, "formats", None))
    state, resolved_targets = workspace.build_workspace([args.file], args.library)
    meta, lib_root = workspace.resolve_single_model(state, resolved_targets[0])

    out_dir = Path(args.out).expanduser().resolve() if args.out else (lib_root / "exports").resolve()
    model_id = str(meta["id"])
    fallback_stem = Path(str(meta["path"])).stem

    try:
        cases = workspace.resolve_model_cases(
            state,
            meta,
            preset_key=args.preset,
            all_presets=bool(args.all_presets),
        )
    except (ValueError, TypeError, worker_errors.HttpError) as exc:
        print(f"error: {exc}", file=sys.stderr)
        return 1
    except Exception as exc:  # the model failed to import (a missing module, an error at top level)
        print(f"error: {workspace.import_error_message(exc, lib_root)}", file=sys.stderr)
        return 1

    used_stems: set[str] = set()
    for case_key, params_dict, preset in cases:
        if preset.get("user_layer"):
            print(f"note: {case_key} is exported with the user's changes to it", file=sys.stderr)
        try:
            _, _, _, raw_stem = state.build_shape(model_id, params_dict)
            stem = worker_export.sanitize_filename_stem(raw_stem, fallback_stem)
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
                    print(info["path"])
        except RuntimeError as exc:
            if not cad_warmup.HAS_BUILD123D:
                raise workspace.SetupError(str(exc)) from exc
            print(f"error: [{case_key}] {workspace.format_build_error(exc)}", file=sys.stderr)
            return 1
        except Exception as exc:
            print(f"error: [{case_key}] {workspace.format_build_error(exc)}", file=sys.stderr)
            return 1

    return 0
