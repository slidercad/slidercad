"""`slidercad-cli check`: validate models, components, specs, presets, and geometry."""

from __future__ import annotations

import contextlib
import io
import json
import os
import sys
from collections.abc import Callable, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad.presets import resolve_preset, validate_preset_values, validate_presets

from slidercad_worker import (
    cad_warmup,
    coercion,
    discovery,
    export,
    model_loader,
)
from slidercad_worker import errors as worker_errors
from slidercad_worker.state import WorkerState

from . import current, evaluate, geometry, items, presets, readme, sliders, workspace

_AddCheck = Callable[..., None]


class _Values(NamedTuple):
    """One set of a model's values to check."""

    key: str  # the preset they start from
    label: str  # what messages call them: the key, and anything `--with` changed
    params: dict[str, Any]
    picks: dict[str, str]  # the preset each component or spec group is on, by its path


def _starts(values: Sequence[_Values], settings: Sequence[str]) -> list[sliders.Start]:
    """Where `--sliders` moves each control from: these values, reached by `--with` when it was given."""
    return [sliders.Start(case.key, case.params, case.picks, tuple(settings)) for case in values]


def _check_item(
    code: str,
    severity: str,
    message: str,
    file_label: str,
    *,
    key: str | None = None,
    path: str | None = None,
    scope: str | None = None,
    facts: Mapping[str, Any] | None = None,
    details: Sequence[str] = (),
    trace: Sequence[Mapping[str, Any]] = (),
    settings: Sequence[str] = (),
) -> dict[str, Any]:
    """One result. `details` are the lines that text output adds under the message."""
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
    if settings:
        item["with"] = list(settings)
    if scope is not None:
        item["scope"] = scope
    if facts is not None:
        item["geometry"] = dict(facts)
    if details:
        item["details"] = list(details)
    if trace:
        item["trace"] = list(trace)
    return item


def _add_failure(
    add: _AddCheck,
    code: str,
    found: workspace.Failure,
    *,
    label: str = "",
    severity: str = "error",
    **where: str | None,
) -> None:
    """Report an exception from a model's code, with the lines that say where it was raised."""
    add(code, severity, f"{label}{found.message}", details=found.lines, trace=found.trace, **where)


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


def _check_geometry(
    result: Any,
    meta: Mapping[str, Any],
    build_ms: float,
    add: _AddCheck,
    *,
    code: str = "build",
    label: str = "",
    key: str | None = None,
) -> bool:
    """Report what was built, and what looks wrong with it. Returns False when it is not usable geometry."""
    try:
        built = geometry.describe(result, str(meta["name"]))
    except geometry.GeometryError as exc:
        add("geometry-error", "error", f"{label}{exc}", key=key)
        return False
    seconds = build_ms / 1000
    add(
        code,
        "ok",
        f"{label}{geometry.summary(built)}, built in {seconds:.1f} s",
        key=key,
        facts={**built.to_json(), "build_seconds": round(seconds, 3)},
        details=geometry.part_lines(built),
    )
    for problem, message in geometry.problems(built, printable=geometry.belongs_on_bed(meta)):
        add(problem, "warning", f"{label}{message}", key=key)
    return True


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
        message = workspace.import_error_message(exc, snapshot_root)
        _add_failure(add, "import-error", workspace.failure(state, exc, snapshot_root, message))
        return None
    finally:
        # Captured to see whether there was any; still shown, as it is how a script is debugged.
        sys.stderr.write(captured_out.getvalue())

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
    lib_root: Path,
    add: _AddCheck,
) -> None:
    """Validate captured `show()` or top-level geometry for a Tier 1 script."""
    try:
        _, result, build_ms, _ = state.build_shape(model_id, {})
    except Exception as exc:
        if isinstance(exc, RuntimeError) and not cad_warmup.HAS_BUILD123D:
            raise workspace.SetupError(str(exc)) from exc
        _add_failure(add, "build-error", workspace.failure(state, exc, lib_root))
        return
    _check_geometry(result, meta, build_ms, add, code="script", label="script (no sliders): ")


def _check_spec(
    state: WorkerState,
    lib_root: Path,
    meta: Mapping[str, Any],
    module: Any,
    file_label: str,
    preset_map: Mapping[str, Any],
    preset_filter: str | None,
    add: _AddCheck,
    settings: Sequence[str] = (),
) -> None:
    """Verify a spec rejects `base` and coerces each preset into `<Stem>Params`.

    `settings` are what was changed from the preset, for messages.
    """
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
            found = workspace.failure(state, exc, lib_root, str(exc))
            _add_failure(
                add, "spec-preset-error", found, label=f"Preset {pkey!r}{evaluate.with_note(settings)}: ", key=pkey
            )
            failed = True
    if not failed:
        add("spec", "ok", f"spec valid ({len(keys_to_check)} preset(s))")


def _check_builds(
    state: WorkerState,
    model_id: str,
    meta: Mapping[str, Any],
    cases: Sequence[_Values],
    has_preview: bool,
    lib_root: Path,
    add: _AddCheck,
    keep: Callable[[dict[str, Any], Any, str], None] | None = None,
) -> list[_Values]:
    """Build every case, and Base's reference geometry when there is any. Returns the cases that built.

    `keep` is given what each of those built, with its export file name.
    """
    built = []
    for case in cases:
        label = f"[{case.label}] "
        try:
            _, result, build_ms, stem = state.build_shape(model_id, case.params)
        except Exception as exc:
            if isinstance(exc, RuntimeError) and not cad_warmup.HAS_BUILD123D:
                raise workspace.SetupError(str(exc)) from exc
            found = workspace.failure(state, exc, lib_root)
            _add_failure(add, "build-error", found, label=label, key=case.key)
            continue
        if _check_geometry(result, meta, build_ms, add, label=label, key=case.key):
            built.append(case)
            if keep is not None:
                keep(case.params, result, stem, build_ms / 1000)
            if has_preview and case.key == "base":
                _check_preview(state, model_id, meta, case, lib_root, add)
    return built


def _check_preview(
    state: WorkerState,
    model_id: str,
    meta: Mapping[str, Any],
    case: _Values,
    lib_root: Path,
    add: _AddCheck,
) -> None:
    """Build Base's reference geometry."""
    label = f"[{case.label}] preview"
    try:
        result = state.build_preview(model_id, case.params)
        if result is None:
            return
        reference = geometry.describe(result, str(meta["name"]), require_solids=False)
    except geometry.GeometryError as exc:
        add("preview-error", "error", f"{label} {exc}", key="base")
    except Exception as exc:
        found = workspace.failure(state, exc, lib_root)
        _add_failure(add, "preview-error", found, label=f"{label} failed: ", key="base")
    else:
        add("preview", "ok", f"{label} {geometry.size_text(reference.bounds)}", key="base")


def _check_export_filename(
    state: WorkerState,
    lib_root: Path,
    meta: Mapping[str, Any],
    module: Any,
    cases: Sequence[_Values],
    add: _AddCheck,
) -> None:
    """Validate optional `export_filename(params)` returns a lowercase snake_case stem for every case."""
    export_hook = getattr(module, "export_filename", None)
    if not callable(export_hook):
        return
    params_cls, _ = model_loader.resolve_entrypoints(dict(meta), module)
    for case in cases:
        try:
            arg = coercion.instantiate_dataclass(params_cls, case.params) if params_cls is not None else case.params
            stem = export_hook(arg)
        except Exception as exc:
            found = workspace.failure(state, exc, lib_root)
            label = f"[{case.label}] export_filename() raised "
            _add_failure(add, "export-filename", found, label=label, key=case.key)
            return
        stem_err = export.validate_filename_stem(stem)
        if stem_err is not None:
            add("export-filename", "error", f"[{case.label}] {stem_err}", key=case.key)
            return
    add("export-filename", "ok", f"export_filename valid ({len(cases)} case(s))")


def _has_dynamic(fields: Sequence[Mapping[str, Any]]) -> bool:
    """Whether any field, in any group, takes a function for `min`, `max`, `when` or `compatible`."""
    return any(f.get("dynamic") or _has_dynamic(f.get("children") or ()) for f in fields)


def _check_dynamic(
    state: WorkerState,
    model_id: str,
    fields: Sequence[Mapping[str, Any]],
    components: Mapping[str, Mapping[str, Any]],
    cases: Sequence[_Values],
    add: _AddCheck,
) -> None:
    """Run the model's `min`/`max`/`when`/`compatible` functions on each preset's values.

    A function that fails only costs the app that one answer, so each failure is a warning, not an error.
    """
    if not _has_dynamic(fields):
        return
    spec_presets = workspace.spec_candidates(fields, components)
    failures = 0
    for case in cases:
        answer = state.evaluate_dynamic(model_id, case.params, spec_presets)
        if answer.get("error"):
            failures += 1
            add(
                "dynamic-error",
                "warning",
                f"[{case.label}] dynamic limits not evaluated: {answer['error']}",
                key=case.key,
            )
        for path, field_state in answer["fields"].items():
            for keyword, message in (field_state.get("errors") or {}).items():
                failures += 1
                message = f"[{case.label}] {path} {keyword}=: {message}"
                add("dynamic-error", "warning", message, key=case.key, path=path)
    if not failures:
        add("dynamic", "ok", f"dynamic limits evaluated ({len(cases)} case(s))")


def _check_limits(
    state: WorkerState,
    meta: Mapping[str, Any],
    fields: Sequence[Mapping[str, Any]],
    components: Mapping[str, Mapping[str, Any]],
    values: _Values,
    settings: Sequence[str],
    add: _AddCheck,
) -> None:
    """Warn about a `--with` value that no slider reaches, as a failure there says little about the model."""
    try:
        entries = evaluate.field_answers(state, meta, fields, values.params, components, values.picks)
    except ValueError:  # the params class refuses these values, so building them says so
        return
    changed = {setting.partition("=")[0].strip() for setting in settings}
    for entry in entries:
        if (end := entry.get("past")) and entry["path"] in changed:
            message = f"{entry['path']} = {entry['value']} is past its {end} of {entry[end]}, which no slider reaches"
            add("past-limit", "warning", f"[{values.label}] {message}", key=values.key, path=entry["path"])


def _check_single_entry(
    state: WorkerState,
    entry: Mapping[str, Any],
    *,
    preset_filter: str | None,
    settings: Sequence[str],
    no_build: bool,
    with_sliders: bool,
    open_model: current.OpenModel | None = None,
) -> dict[str, Any]:
    py_path: Path = entry["path"]
    file_label = workspace.display_path(py_path, entry.get("lib_root"))
    checks: list[dict[str, Any]] = []

    def add(code: str, severity: str, message: str, **where: Any) -> None:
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
        _check_plain_script(state, model_id, meta, entry["lib_root"], add)
        return finish(**out_meta)

    lib_root: Path = entry["lib_root"]
    try:
        schema_resp = state.get_schema(model_id)
    except Exception as exc:
        message = exc.message if isinstance(exc, worker_errors.HttpError) else f"{type(exc).__name__}: {exc}"
        _add_failure(add, "schema-error", workspace.failure(state, exc, lib_root, message))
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
        message = f"{type(exc).__name__}: {exc}"
        _add_failure(add, "component-error", workspace.failure(state, exc, lib_root, message))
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

    sweep = sliders.Sweep(state, meta, lib_root) if with_sliders and role != "spec" else None
    keep = sweep.keep if sweep else None

    if open_model is not None:
        _check_open_state(
            state, meta, module, schema_resp, open_model, settings, lib_root, add, no_build=no_build, sweep=sweep
        )
        return finish(**out_meta)

    raw_presets = presets_doc.get("presets") or {}
    preset_map = raw_presets if isinstance(raw_presets, Mapping) else {}
    user_presets = _UserPresets(state, meta, presets_doc, preset_filter, add)

    def check_user_presets() -> list[_Values]:
        return _check_user_presets(
            state, meta, module, schema_resp, user_presets, lib_root, no_build=no_build, keep=keep
        )

    if role == "spec":
        is_the_users = preset_filter in user_presets.keys or user_presets.unreadable
        if preset_filter is None or preset_filter in preset_map or not is_the_users:
            _check_spec(state, lib_root, meta, module, file_label, preset_map, preset_filter, add)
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

    if settings:
        # One set of values, on the preset as the library ships it unless only the user has it.
        only_the_users = preset_filter not in (None, "base", *preset_map)
        case, picks = evaluate.case_with(state, meta, preset_filter, settings, with_user=only_the_users)
        values = [_Values(case.key, case.key + evaluate.with_note(settings), case.params, picks)]
        _check_limits(state, meta, fields, components, values[0], settings, add)
    else:
        values = [
            _Values(
                key,
                key,
                resolve_preset(defaults, fields, entry, components),
                dict((entry or {}).get("component_presets") or {}),
            )
            for key, entry in cases
        ]
    # A preset that is only the user's leaves nothing of the library's to build.
    if values and not no_build:
        values = _check_builds(state, model_id, meta, values, has_preview, lib_root, add, keep)
    if values:
        _check_answers(state, meta, module, fields, components, values, lib_root, add)
    user_values = [] if settings else check_user_presets()
    # The user's presets are only a starting point when one was asked for by name.
    if sweep and values:
        sweep.run(_starts(values, settings), fields, components, add)
    elif sweep and not cases and user_values:
        bundles = workspace.collect_component_bundles(state, fields)
        sweep.run(_starts(user_values, settings), fields, bundles, user_presets.add)
    return finish(**out_meta)


def _check_open_state(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    schema_resp: Mapping[str, Any],
    open_model: current.OpenModel,
    settings: Sequence[str],
    lib_root: Path,
    add: _AddCheck,
    *,
    no_build: bool,
    sweep: sliders.Sweep | None,
) -> None:
    """Check only what is on screen in SliderCAD, with `settings` on top.

    The user's presets count here, and their problems like any other: this is what was asked about.
    """
    model_id = str(meta["id"])
    fields = schema_resp.get("fields") or []
    is_spec = meta.get("role") == "spec"
    try:
        preset, changed = current.resolve_state(state, meta, open_model, schema=schema_resp)
        components = workspace.collect_component_bundles(state, fields)
        if is_spec:
            entry = next(p for p in workspace.model_presets(state, meta).listing if p["key"] == preset)
            params = resolve_preset(schema_resp.get("defaults") or {}, fields, entry, components)
            evaluate.apply_on_screen(params, fields, components, {}, changed)
        else:
            case, picks = evaluate.case_with(state, meta, preset, settings, on_screen=changed)
    except workspace.SetupError:  # a --with the model does not take
        raise
    except Exception as exc:
        _add_failure(add, "current-error", workspace.resolve_failure(state, exc, lib_root))
        return

    if is_spec:
        only = {preset: {"params": params}}
        _check_spec(state, lib_root, meta, module, str(meta["rel_path"]), only, preset, add, changed)
        return

    settings = [*changed, *settings]
    values = [_Values(preset, preset + evaluate.with_note(settings), case.params, picks)]
    if settings:
        _check_limits(state, meta, fields, components, values[0], settings, add)
    if not no_build:
        keep = sweep.keep if sweep else None
        values = _check_builds(state, model_id, meta, values, bool(meta.get("has_preview")), lib_root, add, keep)
    if values:
        _check_answers(state, meta, module, fields, components, values, lib_root, add)
        if sweep:
            sweep.run(_starts(values, settings), fields, components, add)


def _check_answers(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    fields: Sequence[Mapping[str, Any]],
    components: Mapping[str, Mapping[str, Any]],
    cases: Sequence[_Values],
    lib_root: Path,
    add: _AddCheck,
) -> None:
    """Run what the model's code answers for each preset: its dynamic limits, then its export file name."""
    model_id = str(meta["id"])
    _check_dynamic(state, model_id, fields, components, cases, add)
    # Reading the linked components' schemas may have switched to another library; switch back.
    state.load_model_module(model_id)
    _check_export_filename(state, lib_root, meta, module, cases, add)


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

    def add(self, code: str, severity: str, message: str, **where: Any) -> None:
        if severity == "error" and self._only is None:
            severity = "warning"
        self._add(code, severity, f"user presets: {message}", scope="user", **where)


def _check_user_presets(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    schema_resp: Mapping[str, Any],
    user: _UserPresets,
    lib_root: Path,
    *,
    no_build: bool,
    keep: Callable[[dict[str, Any], Any, str], None] | None,
) -> list[_Values]:
    """Check what the user has saved for the model as the app opens it: with their component presets too.

    Returns those presets that built.
    """
    if not user.entries:
        return []
    fields = schema_resp.get("fields") or []
    try:
        components = workspace.collect_component_bundles(state, fields)
    except Exception as exc:
        message = f"{type(exc).__name__}: {exc}"
        _add_failure(user.add, "component-error", workspace.failure(state, exc, lib_root, message))
        return []

    is_spec = meta.get("role") == "spec"
    own = {preset["key"] for preset in user.presets if preset["source"] == "user"}
    problems = 0
    for key, entry in user.entries.items():
        for diag in validate_preset_values(fields, key, entry, components, is_spec=is_spec and key in own):
            user.add(diag["code"], diag["severity"], diag["message"], key=diag.get("key"), path=diag.get("path"))
            problems += 1
    if not user.presets:
        return []
    if not problems:
        user.add("schema", "ok", f"valid ({', '.join(user.keys)})")

    defaults = schema_resp.get("defaults") or {}
    cases = [
        _Values(
            preset["key"],
            preset["key"],
            resolve_preset(defaults, fields, preset, components),
            dict(preset.get("component_presets") or {}),
        )
        for preset in user.presets
    ]
    if is_spec:
        specs = {case.key: {"params": case.params} for case in cases}
        _check_spec(state, lib_root, meta, module, str(meta["rel_path"]), specs, None, user.add)
        return []
    if not no_build:
        cases = _check_builds(state, str(meta["id"]), meta, cases, False, lib_root, user.add, keep)
    if cases:
        _check_answers(state, meta, module, fields, components, cases, lib_root, user.add)
    return cases


def _only_model(entries: Sequence[Mapping[str, Any]]) -> Mapping[str, Any]:
    """The one model or component whose values `--with` changes."""
    models = [entry for entry in entries if entry["kind"] == "model"]
    if len(models) == 1:
        meta = models[0]["meta"]
        if meta.get("parametric") is not False and meta.get("role") != "spec":
            return models[0]
    raise workspace.SetupError("--with needs exactly one model or component to check")


def run_check(
    targets: Sequence[str | Path],
    *,
    extra_libraries: Sequence[str | Path] = (),
    preset: str | None = None,
    settings: Sequence[str] = (),
    no_build: bool = False,
    strict: bool = False,
    with_sliders: bool = False,
    open_model: current.OpenModel | None = None,
    config_path: Path | None = None,
) -> tuple[int, dict[str, Any]]:
    """Run checks on `targets` and return `(exit_code, report_dict)`.

    With `open_model`, the model on screen in SliderCAD, only that is checked, with its preset and values.
    """
    if with_sliders and no_build:
        raise workspace.SetupError("--sliders builds the model, so it cannot go with --no-build")
    entries: list[dict[str, Any]]
    if open_model is not None:
        state, meta, lib_root = current.find_model(open_model, extra_libraries, config_path=config_path)
        entries = [{"kind": "model", "path": Path(meta["path"]).resolve(), "meta": meta, "lib_root": lib_root}]
    else:
        state, resolved_targets = items.open_targets(targets, extra_libraries, config_path=config_path)
        entries = workspace.resolve_targets(state, resolved_targets)
    if not entries:
        raise workspace.SetupError("No SliderCAD models found in the given path(s)")
    if settings:
        entries = [_only_model(entries)]

    with workspace.model_output_to_stderr():
        file_reports = [
            _check_single_entry(
                state,
                entry,
                preset_filter=preset,
                settings=settings,
                no_build=no_build,
                with_sliders=with_sliders,
                open_model=open_model,
            )
            for entry in entries
        ]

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


def _merge_presets(checks: Sequence[Mapping[str, Any]]) -> list[Mapping[str, Any]]:
    """Problems that differ only in their preset, as one that names them all."""
    groups: dict[Any, list[Mapping[str, Any]]] = {}
    for index, check in enumerate(checks):
        same: Any = index
        label = f"[{check.get('key')}] "
        if check["severity"] != "ok" and label in check["message"]:
            where = tuple(check.get("details") or ())
            same = (check["code"], check["severity"], *check["message"].split(label, 1), where)
        groups.setdefault(same, []).append(check)

    merged = []
    for group in groups.values():
        first = group[0]
        if len(group) > 1:
            keys = ", ".join(check["key"] for check in group)
            first = {**first, "message": first["message"].replace(f"[{first['key']}]", f"[{keys}]", 1)}
        merged.append(first)
    return merged


def format_human_report(report: Mapping[str, Any]) -> str:
    """Format a check report into grouped human-readable lines."""
    lines: list[str] = []
    tag_map = {"ok": "ok  ", "warning": "warn", "error": "FAIL"}
    for f in report.get("files") or []:
        kind = f.get("kind") or "model"
        lines.append(f"{f['file']} [{kind}]")
        for chk in _merge_presets(sliders.merge_tries(f.get("checks") or [])):
            tag = tag_map.get(chk["severity"], chk["severity"])
            lines.append(f"  {tag}  {chk['message']}")
            lines.extend(f"          {line}" for line in chk.get("details") or ())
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
    open_model = current.resolve_flag(args, args.targets, "IDs, files or folders")
    code, report = run_check(
        args.targets,
        extra_libraries=args.library or (),
        preset=args.preset,
        settings=args.settings,
        no_build=bool(args.no_build),
        strict=bool(args.strict),
        with_sliders=bool(args.sliders),
        open_model=open_model,
    )
    if args.json:
        print(json.dumps(report, indent=2))
    else:
        print(format_human_report(report))
    return code
