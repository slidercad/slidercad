"""`slidercad-cli check`: validate models, components, specs, presets, and geometry."""

from __future__ import annotations

import contextlib
import io
import json
import os
import re
import sys
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad.presets import resolve_preset, validate_presets

from slidercad_worker import (
    cad_warmup,
    coercion,
    discovery,
    model_loader,
    tessellate,
)
from slidercad_worker import (
    errors as worker_errors,
)
from slidercad_worker.state import WorkerState

from . import workspace

_EXPORT_EXTENSIONS = (".stl", ".step", ".stp", ".3mf")
_SNAKE_STEM_RE = re.compile(r"^[a-z0-9](?:[a-z0-9._-]*[a-z0-9])?$")


def _check_item(
    code: str,
    severity: str,
    message: str,
    file_label: str,
    *,
    key: str | None = None,
    path: str | None = None,
) -> dict[str, Any]:
    item: dict[str, Any] = {
        "code": code,
        "severity": severity,
        "message": message,
        "file": file_label,
    }
    if key is not None:
        item["key"] = key
    if path is not None:
        item["path"] = path
    return item


def _snapshot_library_files(root: Path) -> set[Path]:
    files: set[Path] = set()
    if not root.is_dir():
        return files
    for dirpath, dirnames, filenames in os.walk(root):
        dirnames[:] = [d for d in dirnames if d not in discovery.ALWAYS_SKIP_DIRS and not d.startswith(".")]
        base = Path(dirpath)
        for fname in filenames:
            files.add((base / fname).resolve())
    return files


def _shape_bbox(shape: Any) -> tuple[float, float, float, float, float, float] | None:
    bbox_fn = getattr(shape, "bounding_box", None)
    if callable(bbox_fn):
        bb = bbox_fn()
        if hasattr(bb, "min") and hasattr(bb, "max"):
            return (
                float(bb.min.X),
                float(bb.min.Y),
                float(bb.min.Z),
                float(bb.max.X),
                float(bb.max.Y),
                float(bb.max.Z),
            )
        if hasattr(bb, "size"):
            return (0.0, 0.0, 0.0, float(bb.size.X), float(bb.size.Y), float(bb.size.Z))
    wrapped = getattr(shape, "wrapped", None)
    if wrapped is not None:
        try:
            return tessellate._compute_bbox_bounds(wrapped)
        except Exception:
            return None
    return None


def _inspect_geometry(
    result: Any,
    root_name: str,
    *,
    require_solids: bool = True,
) -> tuple[dict[str, Any] | None, str | None]:
    """Validate build/preview geometry and return (metrics, error_message)."""
    if result is None:
        return None, "entrypoint returned None"
    parts = tessellate.collect_named_parts(result, root_name)
    if not parts:
        return None, "entrypoint produced no geometry"

    total_solids = 0
    total_volume = 0.0
    saw_volume = False
    bounds: list[float] | None = None

    for part_name, shp, _, _, _ in parts:
        valid_attr = getattr(shp, "is_valid", True)
        is_valid = valid_attr() if callable(valid_attr) else bool(valid_attr)
        if not is_valid:
            return None, f"geometry for {part_name!r} is not valid"

        solids_fn = getattr(shp, "solids", None)
        if callable(solids_fn):
            total_solids += len(solids_fn())

        vol = getattr(shp, "volume", None)
        if isinstance(vol, (int, float)) and not callable(vol):
            total_volume += float(vol)
            saw_volume = True

        bb = _shape_bbox(shp)
        if bb is not None:
            if bounds is None:
                bounds = list(bb)
            else:
                bounds[0] = min(bounds[0], bb[0])
                bounds[1] = min(bounds[1], bb[1])
                bounds[2] = min(bounds[2], bb[2])
                bounds[3] = max(bounds[3], bb[3])
                bounds[4] = max(bounds[4], bb[4])
                bounds[5] = max(bounds[5], bb[5])

    if bounds is None:
        return None, "geometry exposes no bounding box"

    dx = max(0.0, bounds[3] - bounds[0])
    dy = max(0.0, bounds[4] - bounds[1])
    dz = max(0.0, bounds[5] - bounds[2])
    if max(dx, dy, dz) <= 0.0:
        return None, "geometry has a zero bounding box"

    if require_solids:
        if total_solids < 1:
            return None, "geometry contains 0 solids"
        if saw_volume and total_volume <= 0.0:
            return None, f"geometry has non-positive volume ({total_volume})"

    return {"size": (dx, dy, dz), "solids": total_solids}, None


def _validate_export_stem(raw: Any) -> str | None:
    if not isinstance(raw, str) or not raw.strip():
        return "export_filename() must return a non-empty string"
    if raw != raw.strip():
        return f"export_filename() returned leading/trailing whitespace: {raw!r}"
    if raw != raw.lower():
        return f"export_filename() must be lowercase: {raw!r}"
    if any(ch.isspace() for ch in raw) or "/" in raw or "\\" in raw:
        return f"export_filename() must be a filename stem without spaces or slashes: {raw!r}"
    if raw.lower().endswith(_EXPORT_EXTENSIONS):
        return f"export_filename() must not include a file extension: {raw!r}"
    if ".." in raw or not _SNAKE_STEM_RE.fullmatch(raw):
        return f"export_filename() must be a lowercase snake_case stem: {raw!r}"
    return None


def _format_build_error(exc: Exception) -> str:
    describe = getattr(worker_errors, "describe_build_error", None)
    if callable(describe):
        try:
            sentence = describe(exc)
            if isinstance(sentence, str) and sentence.strip():
                return f"{sentence.strip()} ({type(exc).__name__}: {exc})"
        except Exception:
            pass
    return f"{type(exc).__name__}: {exc}"


def _evict_single_model(state: WorkerState, model_id: str) -> None:
    """Drop `model_id` from loaded_modules/sys.modules so import side effects run fresh."""
    with state.lock:
        state.loaded_modules.pop(model_id, None)
        state._script_captures.pop(model_id, None)
        state._script_ref_captures.pop(model_id, None)
        sys.modules.pop(model_loader.module_name(model_id), None)


def _check_single_entry(
    state: WorkerState,
    entry: Mapping[str, Any],
    *,
    preset_filter: str | None,
    no_build: bool,
) -> dict[str, Any]:
    py_path: Path = entry["path"]
    lib_root: Path | None = entry.get("lib_root")
    file_label = workspace.display_path(py_path, lib_root)
    checks: list[dict[str, Any]] = []

    def add(code: str, severity: str, message: str, *, key: str | None = None, path: str | None = None) -> None:
        checks.append(_check_item(code, severity, message, file_label, key=key, path=path))

    def finish(
        *,
        model_id: str = "",
        kind: str = "unknown",
        tier: str = "unknown",
        entrypoint: str = "",
        has_preview: bool = False,
    ) -> dict[str, Any]:
        ok = not any(c["severity"] == "error" for c in checks)
        return {
            "file": file_label,
            "id": model_id,
            "kind": kind,
            "tier": tier,
            "entrypoint": entrypoint,
            "has_preview": has_preview,
            "ok": ok,
            "checks": checks,
        }

    entry_kind = entry["kind"]
    if entry_kind == "helper":
        add("helper", "ok", "helper module (skipped)")
        return finish(kind="helper", tier="helper")
    if entry_kind != "model":
        add("not-a-model", "ok", "not a SliderCAD model (skipped)")
        return finish(kind="unknown", tier="unknown")

    meta: dict[str, Any] = entry["meta"]
    model_id = str(meta["id"])
    role = str(meta.get("role") or "model")
    tier = workspace.model_tier(meta)
    entrypoint = str(meta.get("entrypoint") or "")
    has_preview = bool(meta.get("has_preview"))

    # 1. Parse errors and near-miss diagnostics from discovery.
    parse_error = str(meta.get("parse_error") or "").strip()
    if parse_error:
        add("parse-error", "error", parse_error)
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

    near_misses = meta.get("diagnostics") or []
    if near_misses:
        for diag in near_misses:
            add(
                str(diag.get("code") or "near-miss"),
                "error",
                str(diag.get("message") or "Near-miss naming diagnostic"),
            )
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

    is_plain_script = meta.get("parametric") is False
    if is_plain_script and no_build:
        add("script", "ok", "script (no sliders) — build skipped (--no-build)")
        return finish(model_id=model_id, kind="script", tier=tier, entrypoint=entrypoint, has_preview=has_preview)

    # 2. Import side-effect check.
    _evict_single_model(state, model_id)
    lib_entry = state.libraries.get(meta["library_id"])
    snapshot_root = Path(lib_entry["root"]) if lib_entry is not None else py_path.parent
    before_files = _snapshot_library_files(snapshot_root)
    captured_out = io.StringIO()
    try:
        with contextlib.redirect_stdout(captured_out):
            _, module = state.load_model_module(model_id)
    except Exception as exc:
        add("import-error", "error", f"{type(exc).__name__}: {exc}")
        return finish(
            model_id=model_id,
            kind="script" if is_plain_script else role,
            tier=tier,
            entrypoint=entrypoint,
            has_preview=has_preview,
        )

    after_files = _snapshot_library_files(snapshot_root)
    new_files = sorted(after_files - before_files)
    side_effect_errors: list[str] = []
    if not is_plain_script and captured_out.getvalue():
        side_effect_errors.append("import wrote to stdout")
    if new_files:
        rels = ", ".join(workspace.display_path(p, snapshot_root) for p in new_files)
        side_effect_errors.append(f"import created file(s): {rels}")
    if side_effect_errors:
        add("import-side-effect", "error", "; ".join(side_effect_errors))
        return finish(
            model_id=model_id,
            kind="script" if is_plain_script else role,
            tier=tier,
            entrypoint=entrypoint,
            has_preview=has_preview,
        )
    add("import", "ok", "import clean")

    # 8. Plain scripts: build captured show() geometry.
    if is_plain_script:
        try:
            _, result, _, _ = state.build_shape(model_id, {})
        except RuntimeError as exc:
            if not cad_warmup.HAS_BUILD123D:
                raise workspace.SetupError(str(exc)) from exc
            add("build-error", "error", _format_build_error(exc))
            return finish(model_id=model_id, kind="script", tier=tier, has_preview=has_preview)
        except Exception as exc:
            add("build-error", "error", _format_build_error(exc))
            return finish(model_id=model_id, kind="script", tier=tier, has_preview=has_preview)

        metrics, geom_err = _inspect_geometry(result, meta["name"], require_solids=True)
        if geom_err is not None or metrics is None:
            add("geometry-error", "error", geom_err or "invalid geometry")
            return finish(model_id=model_id, kind="script", tier=tier, has_preview=has_preview)
        dx, dy, dz = metrics["size"]
        solids = metrics["solids"]
        add("script", "ok", f"script (no sliders): {dx:.1f} x {dy:.1f} x {dz:.1f} mm, {solids} solid(s)")
        if solids > 1:
            add("multiple-solids", "warning", f"script produced {solids} solids (pieces may be disconnected)")
        return finish(model_id=model_id, kind="script", tier=tier, has_preview=has_preview)

    # 3. Schema and preset validation.
    try:
        schema_resp = state.get_schema(model_id)
    except worker_errors.HttpError as exc:
        add("schema-error", "error", exc.message)
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
    except Exception as exc:
        add("schema-error", "error", f"{type(exc).__name__}: {exc}")
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

    presets_path = Path(meta["presets_path"])
    presets_doc, presets_err = workspace.read_presets_file(presets_path)
    if presets_err or presets_doc is None:
        add("invalid-presets-json", "error", presets_err)
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

    fields = schema_resp.get("fields") or []
    defaults = schema_resp.get("defaults") or {}
    try:
        components = workspace.collect_component_bundles(state, fields)
    except Exception as exc:
        add("component-error", "error", f"{type(exc).__name__}: {exc}")
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

    preset_diags = validate_presets(fields, presets_doc, components, is_spec=(role == "spec"))
    for diag in preset_diags:
        add(
            str(diag["code"]),
            str(diag["severity"]),
            str(diag["message"]),
            key=diag.get("key"),
            path=diag.get("path"),
        )
    if any(c["severity"] == "error" for c in checks):
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
    add("schema", "ok", "schema and presets valid")

    raw_presets = presets_doc.get("presets") or {}
    preset_map = raw_presets if isinstance(raw_presets, Mapping) else {}

    # 7. Specs: no geometry, instantiate every preset to verify completeness/coercion.
    if role == "spec":
        if preset_filter == "base":
            add("spec-no-base", "error", "A spec has no Base preset", key="base")
            return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
        if preset_filter is not None and preset_filter not in preset_map:
            add("unknown-preset", "error", f"Unknown preset {preset_filter!r}", key=preset_filter)
            return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

        params_cls, _ = model_loader.resolve_entrypoints(meta, module)
        if params_cls is None:
            add("spec-error", "error", f"Spec dataclass not found in {file_label}")
            return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

        keys_to_check = [preset_filter] if preset_filter is not None else list(preset_map.keys())
        for pkey in keys_to_check:
            pentry = preset_map[pkey]
            try:
                coercion.instantiate_dataclass(params_cls, pentry.get("params") or {})
            except Exception as exc:
                add("spec-preset-error", "error", f"Preset {pkey!r}: {exc}", key=pkey)
                return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
        add("spec", "ok", f"spec valid ({len(keys_to_check)} preset(s))")
        return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

    # 4. Resolve Base + presets (or --preset KEY) and build each case.
    cases: list[tuple[str, Mapping[str, Any] | None]] = []
    if preset_filter is not None:
        if preset_filter == "base":
            cases.append(("base", None))
        elif preset_filter in preset_map:
            cases.append((preset_filter, preset_map[preset_filter]))
        else:
            known = ", ".join(["base", *preset_map.keys()])
            add("unknown-preset", "error", f"Unknown preset {preset_filter!r} (available: {known})", key=preset_filter)
            return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
    else:
        cases.append(("base", None))
        for pkey, pentry in preset_map.items():
            cases.append((str(pkey), pentry))

    resolved_cases: list[tuple[str, dict[str, Any]]] = [
        (case_key, resolve_preset(defaults, fields, pentry, components)) for case_key, pentry in cases
    ]

    if not no_build:
        for case_key, resolved_params in resolved_cases:
            try:
                _, result, _, _ = state.build_shape(model_id, resolved_params)
            except RuntimeError as exc:
                if not cad_warmup.HAS_BUILD123D:
                    raise workspace.SetupError(str(exc)) from exc
                add("build-error", "error", f"[{case_key}] {_format_build_error(exc)}", key=case_key)
                return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
            except Exception as exc:
                add("build-error", "error", f"[{case_key}] {_format_build_error(exc)}", key=case_key)
                return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)

            metrics, geom_err = _inspect_geometry(result, meta["name"], require_solids=True)
            if geom_err is not None or metrics is None:
                add("geometry-error", "error", f"[{case_key}] {geom_err or 'invalid geometry'}", key=case_key)
                return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
            dx, dy, dz = metrics["size"]
            solids = metrics["solids"]
            add("build", "ok", f"[{case_key}] {dx:.1f} x {dy:.1f} x {dz:.1f} mm, {solids} solid(s)", key=case_key)
            if solids > 1:
                add(
                    "multiple-solids",
                    "warning",
                    f"[{case_key}] {solids} solids (pieces may be disconnected)",
                    key=case_key,
                )

        # 5. preview_<stem> builds valid, non-empty geometry for Base when defined.
        base_case = next((rp for k, rp in resolved_cases if k == "base"), None)
        if has_preview and base_case is not None:
            try:
                preview_result = state.build_preview(model_id, base_case)
            except Exception as exc:
                add("preview-error", "error", f"[base] preview failed: {_format_build_error(exc)}", key="base")
                return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
            if preview_result is not None:
                p_metrics, p_err = _inspect_geometry(preview_result, meta["name"], require_solids=False)
                if p_err is not None or p_metrics is None:
                    add("preview-error", "error", f"[base] preview {p_err or 'invalid geometry'}", key="base")
                    return finish(
                        model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview
                    )
                pdx, pdy, pdz = p_metrics["size"]
                add("preview", "ok", f"[base] preview {pdx:.1f} x {pdy:.1f} x {pdz:.1f} mm", key="base")

    # 6. export_filename(params), when defined, gives a lowercase snake_case stem for every preset.
    export_hook = getattr(module, "export_filename", None)
    if callable(export_hook):
        params_cls, _ = model_loader.resolve_entrypoints(meta, module)
        for case_key, resolved_params in resolved_cases:
            try:
                arg = (
                    coercion.instantiate_dataclass(params_cls, resolved_params)
                    if params_cls is not None
                    else resolved_params
                )
                stem = export_hook(arg)
            except Exception as exc:
                add("export-filename", "error", f"[{case_key}] export_filename() raised: {exc}", key=case_key)
                return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
            stem_err = _validate_export_stem(stem)
            if stem_err is not None:
                add("export-filename", "error", f"[{case_key}] {stem_err}", key=case_key)
                return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)
        add("export-filename", "ok", f"export_filename valid ({len(resolved_cases)} case(s))")

    return finish(model_id=model_id, kind=role, tier=tier, entrypoint=entrypoint, has_preview=has_preview)


def run_check(
    targets: Sequence[str | Path],
    *,
    extra_libraries: Sequence[str | Path] = (),
    preset: str | None = None,
    no_build: bool = False,
    strict: bool = False,
    config_path: Path | None = None,
) -> tuple[int, dict[str, Any]]:
    """Run checks on `targets` and return `(exit_code, report_dict)`."""
    state, resolved_targets = workspace.build_workspace(targets, extra_libraries, config_path=config_path)
    entries = workspace.resolve_targets(state, resolved_targets)
    if not entries:
        raise workspace.SetupError("No SliderCAD models found in the given path(s)")

    file_reports: list[dict[str, Any]] = []
    for entry in entries:
        file_reports.append(
            _check_single_entry(
                state,
                entry,
                preset_filter=preset,
                no_build=no_build,
            )
        )

    warnings = sum(1 for f in file_reports for c in f["checks"] if c["severity"] == "warning")
    errors = sum(1 for f in file_reports for c in f["checks"] if c["severity"] == "error")
    passed = sum(
        1 for f in file_reports if f["ok"] and not (strict and any(c["severity"] == "warning" for c in f["checks"]))
    )
    failed = len(file_reports) - passed
    overall_ok = errors == 0 and (not strict or warnings == 0)

    report = {
        "version": 1,
        "ok": overall_ok,
        "strict": strict,
        "files": file_reports,
        "summary": {
            "files": len(file_reports),
            "passed": passed,
            "failed": failed,
            "warnings": warnings,
            "errors": errors,
        },
    }
    return (0 if overall_ok else 1), report


def format_human_report(report: Mapping[str, Any]) -> str:
    """Format a check report into grouped human-readable lines."""
    lines: list[str] = []
    tag_map = {"ok": "ok  ", "warning": "warn", "error": "FAIL"}
    for f in report.get("files") or []:
        kind = f.get("kind") or "model"
        lines.append(f"{f['file']} [{kind}]")
        for chk in f.get("checks") or []:
            tag = tag_map.get(chk["severity"], chk["severity"])
            lines.append(f"  {tag}  {chk['message']}")
    summary = report["summary"]
    lines.append("")
    status = "PASS" if report["ok"] else "FAIL"
    lines.append(
        f"{status}: {summary['passed']}/{summary['files']} file(s) passed, "
        f"{summary['errors']} error(s), {summary['warnings']} warning(s)"
    )
    return "\n".join(lines)


def run(args: Any) -> int:
    """CLI entrypoint for `slidercad-cli check`."""
    code, report = run_check(
        args.paths,
        extra_libraries=args.library or (),
        preset=args.preset,
        no_build=bool(args.no_build),
        strict=bool(args.strict),
    )
    if args.json:
        print(json.dumps(report, indent=2))
    else:
        print(format_human_report(report))
    return code
