"""`slidercad-cli check`: validate models, components, specs, presets, and geometry."""

from __future__ import annotations

import contextlib
import io
import json
import os
from collections.abc import Callable, Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad.presets import resolve_preset, validate_preset_values, validate_presets

from slidercad_worker import (
    cad_warmup,
    coercion,
    discovery,
    export,
    model_loader,
    tessellate,
)
from slidercad_worker import errors as worker_errors
from slidercad_worker.state import WorkerState

from . import presets, readme, workspace

_AddCheck = Callable[..., None]


def _check_item(
    code: str,
    severity: str,
    message: str,
    file_label: str,
    *,
    key: str | None = None,
    path: str | None = None,
    scope: str | None = None,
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
    if scope is not None:
        item["scope"] = scope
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
            return tessellate.compute_bbox_bounds(wrapped)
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


def _check_import(
    state: WorkerState,
    model_id: str,
    meta: Mapping[str, Any],
    py_path: Path,
    *,
    is_plain_script: bool,
    add: _AddCheck,
) -> Any | None:
    """Import `model_id` cleanly, verifying no stdout or new files are written."""
    state.evict_model(model_id)
    lib_entry = state.libraries.get(meta["library_id"])
    snapshot_root = Path(lib_entry["root"]) if lib_entry is not None else py_path.parent
    before_files = _snapshot_library_files(snapshot_root)
    captured_out = io.StringIO()
    try:
        with contextlib.redirect_stdout(captured_out):
            _, module = state.load_model_module(model_id)
    except Exception as exc:
        add("import-error", "error", workspace.import_error_message(exc, snapshot_root))
        return None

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
        return None
    add("import", "ok", "import clean")
    return module


def _check_plain_script(
    state: WorkerState,
    model_id: str,
    meta: Mapping[str, Any],
    add: _AddCheck,
) -> None:
    """Validate captured `show()` or top-level geometry for a Tier 1 script."""
    try:
        _, result, _, _ = state.build_shape(model_id, {})
    except RuntimeError as exc:
        if not cad_warmup.HAS_BUILD123D:
            raise workspace.SetupError(str(exc)) from exc
        add("build-error", "error", workspace.format_build_error(exc))
        return
    except Exception as exc:
        add("build-error", "error", workspace.format_build_error(exc))
        return

    metrics, geom_err = _inspect_geometry(result, meta["name"], require_solids=True)
    if geom_err is not None or metrics is None:
        add("geometry-error", "error", geom_err or "invalid geometry")
        return
    dx, dy, dz = metrics["size"]
    solids = metrics["solids"]
    add("script", "ok", f"script (no sliders): {dx:.1f} x {dy:.1f} x {dz:.1f} mm, {solids} solid(s)")
    if solids > 1:
        add("multiple-solids", "warning", f"script produced {solids} solids (pieces may be disconnected)")


def _check_spec(
    meta: Mapping[str, Any],
    module: Any,
    file_label: str,
    preset_map: Mapping[str, Any],
    preset_filter: str | None,
    add: _AddCheck,
) -> None:
    """Verify a spec rejects `base` and coerces each preset into `<Stem>Params`."""
    if preset_filter == "base":
        add("spec-no-base", "error", "A spec has no Base preset", key="base")
        return
    if preset_filter is not None and preset_filter not in preset_map:
        add("unknown-preset", "error", f"Unknown preset {preset_filter!r}", key=preset_filter)
        return

    params_cls, _ = model_loader.resolve_entrypoints(dict(meta), module)
    if params_cls is None:
        add("spec-error", "error", f"Spec dataclass not found in {file_label}")
        return

    keys_to_check = [preset_filter] if preset_filter is not None else list(preset_map.keys())
    failed = False
    for pkey in keys_to_check:
        pentry = preset_map[pkey]
        try:
            coercion.instantiate_dataclass(params_cls, pentry.get("params") or {})
        except Exception as exc:
            add("spec-preset-error", "error", f"Preset {pkey!r}: {exc}", key=pkey)
            failed = True
    if not failed:
        add("spec", "ok", f"spec valid ({len(keys_to_check)} preset(s))")


def _check_builds(
    state: WorkerState,
    model_id: str,
    meta: Mapping[str, Any],
    resolved_cases: Sequence[tuple[str, dict[str, Any]]],
    has_preview: bool,
    add: _AddCheck,
) -> bool:
    """Build each resolved preset case (and Base preview when defined). Returns False on error."""
    for case_key, resolved_params in resolved_cases:
        try:
            _, result, _, _ = state.build_shape(model_id, resolved_params)
        except RuntimeError as exc:
            if not cad_warmup.HAS_BUILD123D:
                raise workspace.SetupError(str(exc)) from exc
            add("build-error", "error", f"[{case_key}] {workspace.format_build_error(exc)}", key=case_key)
            return False
        except Exception as exc:
            add("build-error", "error", f"[{case_key}] {workspace.format_build_error(exc)}", key=case_key)
            return False

        metrics, geom_err = _inspect_geometry(result, meta["name"], require_solids=True)
        if geom_err is not None or metrics is None:
            add("geometry-error", "error", f"[{case_key}] {geom_err or 'invalid geometry'}", key=case_key)
            return False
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

    base_case = next((rp for k, rp in resolved_cases if k == "base"), None)
    if has_preview and base_case is not None:
        try:
            preview_result = state.build_preview(model_id, base_case)
        except Exception as exc:
            add("preview-error", "error", f"[base] preview failed: {workspace.format_build_error(exc)}", key="base")
            return False
        if preview_result is not None:
            p_metrics, p_err = _inspect_geometry(preview_result, meta["name"], require_solids=False)
            if p_err is not None or p_metrics is None:
                add("preview-error", "error", f"[base] preview {p_err or 'invalid geometry'}", key="base")
                return False
            pdx, pdy, pdz = p_metrics["size"]
            add("preview", "ok", f"[base] preview {pdx:.1f} x {pdy:.1f} x {pdz:.1f} mm", key="base")
    return True


def _check_export_filename(
    meta: Mapping[str, Any],
    module: Any,
    resolved_cases: Sequence[tuple[str, dict[str, Any]]],
    add: _AddCheck,
) -> None:
    """Validate optional `export_filename(params)` returns a lowercase snake_case stem for every case."""
    export_hook = getattr(module, "export_filename", None)
    if not callable(export_hook):
        return
    params_cls, _ = model_loader.resolve_entrypoints(dict(meta), module)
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
            return
        stem_err = export.validate_filename_stem(stem)
        if stem_err is not None:
            add("export-filename", "error", f"[{case_key}] {stem_err}", key=case_key)
            return
    add("export-filename", "ok", f"export_filename valid ({len(resolved_cases)} case(s))")


def _has_dynamic(fields: Sequence[Mapping[str, Any]]) -> bool:
    """Whether any field, in any group, takes a function for `min`, `max`, `when` or `compatible`."""
    return any(f.get("dynamic") or _has_dynamic(f.get("children") or ()) for f in fields)


def _check_dynamic(
    state: WorkerState,
    model_id: str,
    fields: Sequence[Mapping[str, Any]],
    components: Mapping[str, Mapping[str, Any]],
    resolved_cases: Sequence[tuple[str, dict[str, Any]]],
    add: _AddCheck,
) -> None:
    """Run the model's `min`/`max`/`when`/`compatible` functions on each preset's values.

    A function that fails only costs the app that one answer, so each failure is a warning, not an error.
    """
    if not _has_dynamic(fields):
        return
    spec_presets = workspace.spec_candidates(fields, components)
    failures = 0
    for case_key, resolved_params in resolved_cases:
        answer = state.evaluate_dynamic(model_id, resolved_params, spec_presets)
        if answer.get("error"):
            failures += 1
            add(
                "dynamic-error",
                "warning",
                f"[{case_key}] dynamic limits not evaluated: {answer['error']}",
                key=case_key,
            )
        for path, field_state in answer["fields"].items():
            for keyword, message in (field_state.get("errors") or {}).items():
                failures += 1
                add("dynamic-error", "warning", f"[{case_key}] {path} {keyword}=: {message}", key=case_key, path=path)
    if not failures:
        add("dynamic", "ok", f"dynamic limits evaluated ({len(resolved_cases)} case(s))")


def _check_single_entry(
    state: WorkerState,
    entry: Mapping[str, Any],
    *,
    preset_filter: str | None,
    no_build: bool,
) -> dict[str, Any]:
    py_path: Path = entry["path"]
    file_label = workspace.display_path(py_path, entry.get("lib_root"))
    checks: list[dict[str, Any]] = []

    def add(code: str, severity: str, message: str, **where: str | None) -> None:
        checks.append(_check_item(code, severity, message, file_label, **where))

    def finish(
        *,
        model_id: str = "",
        kind: str = "unknown",
        tier: str = "unknown",
        entrypoint: str = "",
        has_preview: bool = False,
    ) -> dict[str, Any]:
        return {
            "file": file_label,
            "id": model_id,
            "kind": kind,
            "tier": tier,
            "entrypoint": entrypoint,
            "has_preview": has_preview,
            "checks": checks,
        }

    if entry["kind"] == "helper":
        add("helper", "ok", "helper module (skipped)")
        return finish(kind="helper", tier="helper")
    if entry["kind"] != "model":
        add("not-a-model", "ok", "not a SliderCAD model (skipped)")
        return finish()

    meta: dict[str, Any] = entry["meta"]
    model_id = str(meta["id"])
    role = str(meta.get("role") or "model")
    tier = workspace.model_tier(meta)
    entrypoint = str(meta.get("entrypoint") or "")
    has_preview = bool(meta.get("has_preview"))
    is_plain_script = meta.get("parametric") is False
    kind = "script" if is_plain_script else role
    out_meta = {
        "model_id": model_id,
        "kind": kind,
        "tier": tier,
        "entrypoint": entrypoint,
        "has_preview": has_preview,
    }

    if parse_error := str(meta.get("parse_error") or "").strip():
        add("parse-error", "error", parse_error)
        return finish(**out_meta)

    if near_misses := (meta.get("diagnostics") or []):
        for diag in near_misses:
            add(str(diag.get("code") or "near-miss"), "error", str(diag.get("message") or "Near-miss diagnostic"))
        return finish(**out_meta)

    if is_plain_script and no_build:
        add("script", "ok", "script (no sliders) — build skipped (--no-build)")
        return finish(**out_meta)

    module = _check_import(state, model_id, meta, py_path, is_plain_script=is_plain_script, add=add)
    if module is None:
        return finish(**out_meta)

    if is_plain_script:
        _check_plain_script(state, model_id, meta, add)
        return finish(**out_meta)

    try:
        schema_resp = state.get_schema(model_id)
    except worker_errors.HttpError as exc:
        add("schema-error", "error", exc.message)
        return finish(**out_meta)
    except Exception as exc:
        add("schema-error", "error", f"{type(exc).__name__}: {exc}")
        return finish(**out_meta)

    # The library is checked as it ships, so nothing of the user's counts until _check_user_presets.
    presets_doc, presets_err = presets.read_file(Path(meta["presets_path"]))
    if presets_err:
        add("invalid-presets-json", "error", presets_err)
        return finish(**out_meta)
    if wrong := presets.wrong_types(presets_doc):
        for key, message in wrong:
            add("invalid-type", "error", f"{message}, so SliderCAD does not read presets.json", key=key)
        return finish(**out_meta)

    fields = schema_resp.get("fields") or []
    defaults = schema_resp.get("defaults") or {}
    try:
        components = workspace.collect_component_bundles(state, fields, with_user=False)
    except Exception as exc:
        add("component-error", "error", f"{type(exc).__name__}: {exc}")
        return finish(**out_meta)

    for diag in validate_presets(fields, presets_doc, components, is_spec=(role == "spec")):
        add(
            str(diag["code"]),
            str(diag["severity"]),
            str(diag["message"]),
            key=diag.get("key"),
            path=diag.get("path"),
        )
    if any(c["severity"] == "error" for c in checks):
        return finish(**out_meta)
    add("schema", "ok", "schema and presets valid")

    if (readme_source := readme.model_readme(py_path)) is not None:
        for problem in readme.heading_problems(readme_source, fields):
            add("readme-heading", "warning", problem)

    raw_presets = presets_doc.get("presets") or {}
    preset_map = raw_presets if isinstance(raw_presets, Mapping) else {}
    user_presets = _UserPresets(state, meta, presets_doc, preset_filter, add)

    def check_user_presets() -> None:
        _check_user_presets(state, meta, module, schema_resp, user_presets, no_build=no_build)

    if role == "spec":
        is_the_users = preset_filter in user_presets.keys or user_presets.unreadable
        if preset_filter is None or preset_filter in preset_map or not is_the_users:
            _check_spec(meta, module, file_label, preset_map, preset_filter, add)
        check_user_presets()
        return finish(**out_meta)

    cases: list[tuple[str, Mapping[str, Any] | None]] = [("base", None), *preset_map.items()]
    if preset_filter is not None:
        known = list(dict.fromkeys([key for key, _ in cases] + user_presets.keys))
        if preset_filter not in known:
            # It may well be in the user's file, which has been reported already.
            if not user_presets.unreadable:
                message = f"Unknown preset {preset_filter!r} (available: {', '.join(known)})"
                add("unknown-preset", "error", message, key=preset_filter)
            return finish(**out_meta)
        cases = [case for case in cases if case[0] == preset_filter]

    # A preset that is only the user's leaves nothing of the library's to build.
    if cases:
        resolved_cases = [(key, resolve_preset(defaults, fields, entry, components)) for key, entry in cases]
        if not no_build and not _check_builds(state, model_id, meta, resolved_cases, has_preview, add):
            return finish(**out_meta)
        _check_answers(state, meta, module, fields, components, resolved_cases, add)
    check_user_presets()
    return finish(**out_meta)


def _check_answers(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    fields: Sequence[Mapping[str, Any]],
    components: Mapping[str, Mapping[str, Any]],
    cases: Sequence[tuple[str, dict[str, Any]]],
    add: _AddCheck,
) -> None:
    """Run what the model's code answers for each preset: its dynamic limits, then its export file name."""
    model_id = str(meta["id"])
    _check_dynamic(state, model_id, fields, components, cases, add)
    # Reading the linked components' schemas may have switched to another library; switch back.
    state.load_model_module(model_id)
    _check_export_filename(meta, module, cases, add)


class _UserPresets:
    """The user's own presets for a model and their changes to its library's, or to one of them (`only`).

    None of it is the library's fault, so a problem here is a warning, which not even `--strict` counts. Asked
    about one preset by name, that preset is what is being checked, and its errors are errors.
    """

    def __init__(
        self,
        state: WorkerState,
        meta: Mapping[str, Any],
        library_doc: Mapping[str, Any],
        only: str | None,
        add: _AddCheck,
    ) -> None:
        self._only = only
        self._add = add
        self.unreadable = False
        self.entries: dict[str, Any] = {}  # as they are in the file, by key
        self.presets: list[dict[str, Any]] = []  # as the app opens them
        path = workspace.user_presets_file(state, meta)
        try:
            doc = presets.load(path) if path is not None else {}
        except ValueError as exc:
            self.add("invalid-user-presets", "error", str(exc))
            self.unreadable = True
            return
        is_spec = meta.get("role") == "spec"
        listing = presets.listing(library_doc, doc, is_spec=is_spec)
        self.presets = [p for p in listing if presets.origin(p) and only in (None, p["key"])]
        entries = {key: entry or {} for key, entry in (doc.get("presets") or {}).items()} | {"base": doc.get("base")}
        if "base" in (doc.get("presets") or {}) and only in (None, "base"):
            self.add("reserved-preset-key", "warning", "'base' under 'presets' is reserved and ignored", key="base")
        if is_spec and entries.pop("base") is not None and only is None:
            self.add("spec-base-block", "warning", "A spec has no Base, so the 'base' block is ignored", key="base")
        self.entries = {str(key): e for key, e in entries.items() if e is not None and only in (None, key)}

    @property
    def keys(self) -> list[str]:
        return [preset["key"] for preset in self.presets]

    def add(self, code: str, severity: str, message: str, **where: str | None) -> None:
        if severity == "error" and self._only is None:
            severity = "warning"
        self._add(code, severity, f"user presets: {message}", scope="user", **where)


def _check_user_presets(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    schema_resp: Mapping[str, Any],
    user: _UserPresets,
    *,
    no_build: bool,
) -> None:
    """Check what the user has saved for the model as the app opens it: with their component presets too."""
    if not user.entries:
        return
    fields = schema_resp.get("fields") or []
    try:
        components = workspace.collect_component_bundles(state, fields)
    except Exception as exc:
        user.add("component-error", "error", f"{type(exc).__name__}: {exc}")
        return

    is_spec = meta.get("role") == "spec"
    own = {preset["key"] for preset in user.presets if preset["source"] == "user"}
    problems = 0
    for key, entry in user.entries.items():
        for diag in validate_preset_values(fields, key, entry, components, is_spec=is_spec and key in own):
            user.add(diag["code"], diag["severity"], diag["message"], key=diag.get("key"), path=diag.get("path"))
            problems += 1
    if not user.presets:
        return
    if not problems:
        user.add("schema", "ok", f"valid ({', '.join(user.keys)})")

    defaults = schema_resp.get("defaults") or {}
    cases = [(preset["key"], resolve_preset(defaults, fields, preset, components)) for preset in user.presets]
    if is_spec:
        _check_spec(meta, module, str(meta["rel_path"]), {k: {"params": p} for k, p in cases}, None, user.add)
        return
    if not no_build:
        # One at a time, as _check_builds stops at the first that fails.
        cases = [case for case in cases if _check_builds(state, str(meta["id"]), meta, [case], False, user.add)]
    if cases:
        _check_answers(state, meta, module, fields, components, cases, user.add)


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

    file_reports = [_check_single_entry(state, entry, preset_filter=preset, no_build=no_build) for entry in entries]

    def fails(check: Mapping[str, Any]) -> bool:
        # The user's own presets never fail their library's check, unless one was asked for by name.
        strictly = strict and (preset is not None or check.get("scope") != "user")
        return check["severity"] == "error" or (strictly and check["severity"] == "warning")

    for report_of_file in file_reports:
        report_of_file["ok"] = not any(fails(c) for c in report_of_file["checks"])

    warnings = sum(1 for f in file_reports for c in f["checks"] if c["severity"] == "warning")
    errors = sum(1 for f in file_reports for c in f["checks"] if c["severity"] == "error")
    failed = sum(1 for f in file_reports if not f["ok"])
    passed = len(file_reports) - failed
    overall_ok = failed == 0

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
