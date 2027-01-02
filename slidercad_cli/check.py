"""`slidercad-cli check`: validate models, components, specs, presets, and geometry."""

from __future__ import annotations

import contextlib
import io
import json
import math
import os
import sys
import time
from collections.abc import Callable, Container, Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad._variables import VARIABLES_FILE, VariablesError, library_values
from slidercad.layouts import LayoutSpec
from slidercad.presets import LinkProblem, validate_preset_values, validate_presets

from slidercad_worker import (
    cad_warmup,
    coercion,
    discovery,
    dynamic,
    export,
    model_loader,
    tessellate,
)
from slidercad_worker import errors as worker_errors
from slidercad_worker.state import WorkerState

from . import (
    current,
    evaluate,
    geometry,
    items,
    presets,
    preview,
    printing,
    readme,
    render,
    sliders,
    variables,
    workspace,
)

_AddCheck = Callable[..., None]


class _Options(NamedTuple):
    """What the command line asks of each file."""

    preset: str | None = None
    settings: Sequence[str] = ()
    no_build: bool = False
    print_checks: bool = False
    sliders: bool = False
    timeout: float = 30.0
    only_paths: Sequence[str] = ()
    preview: str | None = None  # the PNG to draw, "" for a temporary one
    is_one_model: bool = False
    open_model: current.OpenModel | None = None

    @property
    def requested_key(self) -> str | None:
        """The one preset to check, or None for all of them."""
        return self.preset or presets.BASE if self.preset is not None or self.settings else None


class _Built(NamedTuple):
    """What building one set of values gave."""

    case: workspace.Case
    result: Any
    file_stem: str
    seconds: float
    reference: Any  # the geometry of `reference(params)`, None when there is none
    laid_out: Mapping[str, Any]  # what each export layout made of it, by key, without those that failed


def _starts(values: Sequence[workspace.Case], settings: Sequence[str]) -> list[sliders.Start]:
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
    layout: str | None = None,
    facts: Mapping[str, Any] | None = None,
    details: Sequence[str] = (),
    trace: Sequence[Mapping[str, Any]] = (),
    settings: Sequence[str] = (),
    overrides: Sequence[Mapping[str, Any]] = (),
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
    if layout is not None:
        item["layout"] = layout
    if facts is not None:
        item["geometry"] = dict(facts)
    if overrides:
        item["variable_overrides"] = list(overrides)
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
    printable: bool,
    print_checks: bool,
    code: str = "build",
    error_code: str = "geometry-error",
    label: str = "",
    **where: str | None,
) -> bool:
    """Report what was built, and what looks wrong with it. Returns False when it is not usable geometry.

    `printable` is for what `belongs_on_bed`, and `print_checks` is whether to look for what will not print well.
    """
    try:
        built = geometry.describe(result, str(meta["name"]))
    except geometry.GeometryError as exc:
        add(error_code, "error", f"{label}{exc}", **where)
        return False
    seconds = build_ms / 1000
    add(
        code,
        "ok",
        f"{label}{geometry.summary(built)}, built in {seconds:.1f} s",
        facts={**built.to_json(), "build_seconds": round(seconds, 3)},
        details=geometry.part_lines(built),
        **where,
    )
    for problem, message in geometry.problems(built, printable=printable):
        add(problem, "warning", f"{label}{message}", **where)
    if print_checks and printable:
        shapes = (shape for _, shape, *_ in tessellate.collect_named_parts(result, str(meta["name"])))
        verdict = printing.judge(built, shapes, printable=printable)
        for problem, message in printing.problems(verdict):
            add(problem, "warning", f"{label}{message}", **where)
        for remark in verdict.remarks():
            add("print", "ok", f"{label}{remark}", **where)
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
    draw: Callable[..., None],
    *,
    print_checks: bool,
) -> None:
    """Validate captured `show()` or top-level geometry for a Tier 1 script."""
    try:
        _, result, build_ms, file_stem = state.build_shape(model_id, {})
    except Exception as exc:
        if isinstance(exc, RuntimeError) and not cad_warmup.HAS_BUILD123D:
            raise workspace.SetupError(str(exc)) from exc
        _add_failure(add, "build-error", workspace.failure(state, exc, lib_root))
        return
    if _check_geometry(
        result,
        meta,
        build_ms,
        add,
        printable=geometry.belongs_on_bed(meta),
        print_checks=print_checks,
        code="script",
        label="script (no sliders): ",
    ):
        draw(result, file_stem, state.build_preview(model_id, {}))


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
    """Verify a spec rejects `base` and coerces each preset into its Params class.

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
    cases: Sequence[workspace.Case],
    has_preview: bool,
    lib_root: Path,
    add: _AddCheck,
    on_built: Callable[[_Built], None],
    *,
    print_checks: bool,
) -> list[workspace.Case]:
    """Build every case, its export layouts, and its reference geometry when there is any.

    Returns the cases whose parts built.
    """
    layouts = state.get_layouts(model_id)
    printable = geometry.belongs_on_bed(meta, layouts)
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
        if _check_geometry(
            result, meta, build_ms, add, printable=printable, print_checks=print_checks, label=label, key=case.key
        ):
            built.append(case)
            reference = _check_preview(state, model_id, meta, case, lib_root, add) if has_preview else None
            began = time.perf_counter()
            laid_out = _check_layouts(state, meta, layouts, case, result, lib_root, add, print_checks=print_checks)
            seconds = build_ms / 1000 + time.perf_counter() - began
            on_built(_Built(case, result, stem, seconds, reference, laid_out))
    return built


def _check_layouts(
    state: WorkerState,
    meta: Mapping[str, Any],
    layouts: Sequence[LayoutSpec],
    case: workspace.Case,
    assembled: Any,
    lib_root: Path,
    add: _AddCheck,
    *,
    print_checks: bool,
) -> dict[str, Any]:
    """Run each export layout on what was just built. Returns what those that work made of it, by key."""
    params_obj = state.last_build.get("params_obj")
    laid_out = {}
    for layout in layouts:
        where = {"key": case.key, "layout": layout.key}
        label = workspace.case_label(case.label, layout=layout)
        began = time.perf_counter()
        try:
            result = state.apply_layout(str(meta["id"]), layout.key, assembled, params_obj)
        except Exception as exc:
            _add_failure(add, "layout-error", workspace.failure(state, exc, lib_root), label=label, **where)
            continue
        if _check_geometry(
            result,
            meta,
            (time.perf_counter() - began) * 1000,
            add,
            printable=geometry.belongs_on_bed(meta, layouts, layout),
            print_checks=print_checks,
            code="layout",
            error_code="layout-error",
            label=label,
            **where,
        ):
            laid_out[layout.key] = result
    return laid_out


def _check_preview(
    state: WorkerState,
    model_id: str,
    meta: Mapping[str, Any],
    case: workspace.Case,
    lib_root: Path,
    add: _AddCheck,
) -> Any:
    """Build the reference geometry that goes with what was just built. Returns it when it is usable."""
    label = f"[{case.label}] preview"
    try:
        result = state.build_preview(model_id, case.params, params_obj=state.last_build.get("params_obj"))
        if result is None:
            return None
        reference = geometry.describe(result, str(meta["name"]), require_solids=False)
    except geometry.GeometryError as exc:
        add("preview-error", "error", f"{label} {exc}", key=case.key)
    except Exception as exc:
        found = workspace.failure(state, exc, lib_root)
        _add_failure(add, "preview-error", found, label=f"{label} failed: ", key=case.key)
    else:
        add("preview", "ok", f"{label} {geometry.size_text(reference.bounds)}", key=case.key)
        return result
    return None


def _check_export_filename(
    state: WorkerState,
    lib_root: Path,
    meta: Mapping[str, Any],
    module: Any,
    cases: Sequence[workspace.Case],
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
    """Whether any field, in any group, takes a function for any keyword, such as `max` or `callout`."""
    return any(f.get("dynamic") or _has_dynamic(f.get("children") or ()) for f in fields)


def _check_dynamic(answer: Mapping[str, Any], case: workspace.Case, inverted: set[str], add: _AddCheck) -> bool:
    """Report the model's functions (`max=`, `callout=`, ...) that failed on a preset's values. Returns whether any did.

    A function that fails only costs the app that one answer, so each failure is a warning, not an error. Limits
    that cross are left to `_check_limits`, which gives the fields it reported them for as `inverted`.
    """
    failed = False
    if answer.get("error"):
        failed = True
        message = f"[{case.label}] dynamic limits not evaluated: {answer['error']}"
        add("dynamic-error", "warning", message, key=case.key)
    for path, field_state in answer["fields"].items():
        for keyword, message in (field_state.get("errors") or {}).items():
            if path in inverted and dynamic.is_crossed_limit(message):
                continue
            failed = True
            add("dynamic-error", "warning", f"[{case.label}] {path} {keyword}=: {message}", key=case.key, path=path)
    return failed


def _check_limits(
    answer: Mapping[str, Any],
    case: workspace.Case,
    settings: Sequence[str],
    add: _AddCheck,
) -> set[str]:
    """Warn about values past the limits a model set, or on a preset its `compatible=` rules out.

    Limits are soft: sliders widen to fit a value past them and it still builds, but the model may
    not work as expected there, so these are warnings and not errors.

    Only what the app shows counts, and what `--with` changed. Returns the fields whose min is above their max.
    """
    inverted: set[str] = set()
    if answer.get("error"):  # the params class refuses these values, so building them says so
        return inverted
    controls = set(evaluate.control_paths(case.engine.fields, case.params))
    changed = {setting.partition("=")[0].strip() for setting in settings}
    for entry in evaluate.describe_fields(case, answer["fields"]):
        path = entry["path"]
        if path not in changed and not (entry["shown"] and path in controls):
            continue
        preset, unfit = entry.get("preset"), entry.get("incompatible") or {}
        if crossed := _crossed_limits(entry):
            inverted.add(path)
            code, message = "inverted-limits", f"{path}: {crossed}"
        elif end := entry.get("past"):
            code = "past-limit"
            direction = "below" if end == "min" else "above"
            message = (
                f"{path} = {entry['value']} is {direction} its set {end} of {entry[end]} "
                "— set limits exceeded and the model may not work as expected"
            )
        elif preset and preset in unfit:
            code, reason = "incompatible-spec-preset", f": {unfit[preset]}" if unfit[preset] else ""
            message = f"{path} is on {preset!r}, which its compatible= rules out{reason}"
        else:
            continue
        add(code, "warning", f"[{case.label}] {message}", key=case.key, path=path)
    return inverted


def _crossed_limits(entry: Mapping[str, Any]) -> str:
    """What is wrong when a field's min is above its max, or "" when it is not."""
    low, high = entry.get("min"), entry.get("max")
    if low is not None and high is not None and low > high:
        return f"its min of {low} is above its max of {high}"
    for keyword, error in (entry.get("errors") or {}).items():
        if keyword in ("min", "max") and dynamic.is_crossed_limit(error):
            return f"its min is above its max ({keyword}= {error})"
    return ""


# What `presets.wrong_types` has said already when it finds the same value.
_TYPE_CODES = frozenset(
    {
        "invalid-base",
        "invalid-component-presets",
        "invalid-params",
        "invalid-preferred",
        "invalid-preset",
        "invalid-presets",
    }
)


def _link_diagnostics(
    engine: workspace.Engine, presets_doc: Mapping[str, Any], mistyped: Container[str | None], *, is_spec: bool
) -> Iterator[dict[str, Any]]:
    """What is wrong with the links in presets.json, as `validate_presets` reports the rest of it."""
    named = presets_doc.get("presets")
    entries = {**(named if isinstance(named, Mapping) else {}), presets.BASE: presets_doc.get(presets.BASE)}
    for key, entry in entries.items():
        if key in mistyped or not isinstance(entry, Mapping):
            continue
        if is_spec:
            reason = "cannot be linked: spec fields cannot be linked"
            problems = [
                LinkProblem("invalid-link", path, f"Field {path!r} {reason}") for path in entry.get("links") or ()
            ]
        else:
            problems = engine.resolver.link_problems(engine.model, entry)
        for problem in problems:
            message = f"Preset {key!r}: {problem}"
            yield {"code": problem.code, "severity": "error", "message": message, "key": key, "path": problem.path}


def _check_base_numbers(
    state: WorkerState, meta: Mapping[str, Any], engine: workspace.Engine, lib_root: Path, add: _AddCheck
) -> None:
    """Warn where the code has another number for a field that Base links than the library's variable.

    SliderCAD goes by the variable, and a script that runs the model as plain Python by the code.
    """
    shipped = engine.resolver.variables.library[str(meta["library_id"])]
    schema = state.get_schema(str(meta["id"]))
    for path, name in engine.base_links.items():
        if engine.resolver.link_problems(engine.model, {"links": {path: name}}):
            continue  # that has been reported
        number = int(shipped[name]) if engine.model.linkable[path] == "int" else shipped[name]
        in_code = _number_in_code(schema, path)
        if isinstance(in_code, (int, float)) and evaluate.is_noise(in_code, number):
            continue
        line = _default_line(state, str(meta["id"]), path, number)
        where = f" ({workspace.display_path(Path(meta['path']), lib_root)}:{line})" if line else ""
        message = (
            f"{path} is {in_code} in the code{where}, but Base links it to {name}, which is {number}: "
            f"write {number} in the code, or change {name} in {VARIABLES_FILE}"
        )
        add("default-mismatch", "warning", message, key=presets.BASE, path=path)


def _number_in_code(schema: Mapping[str, Any], path: str) -> Any:
    """The default of the field at `path`, which for one in a group that is off is what it has once it is on."""
    *groups, name = path.split(".")
    values, level = schema.get("defaults") or {}, schema.get("fields") or ()
    for group_name in groups:
        group = next(field for field in level if field["name"] == group_name)
        values, level = values.get(group_name) or group.get("group_defaults") or {}, group.get("children") or ()
    return values.get(name)


def _default_line(state: WorkerState, model_id: str, path: str, number: float) -> int | None:
    """The line of the model's file where the default at `path` would be changed, or None when it is not known."""
    try:
        plan = state.update_defaults(model_id, workspace.nested(path, number), dry_run=True)
    except Exception:
        return None
    # A component's field is changed in the group that holds the component.
    lines = {change["path"]: change["line"] for change in plan.get("changes") or ()}
    return next((lines[at] for at in (path, *_groups_around(path)) if at in lines), None)


def _groups_around(path: str) -> Iterator[str]:
    """The groups that hold the field at `path`, innermost first."""
    while path := path.rpartition(".")[0]:
        yield path


_LINK_CODES = frozenset({"invalid-link", "non-integer-variable", "unknown-variable"})


def _check_presets_file(
    engine: workspace.Engine,
    presets_doc: Mapping[str, Any],
    wrong: Sequence[tuple[str | None, str]],
    requested: str | None,
    *,
    is_spec: bool,
    add: _AddCheck,
) -> bool:
    """Report what is wrong in presets.json, besides the types in `wrong`. Returns whether to go on.

    With a `requested` preset, only what keeps that one from being resolved stops the check.
    """
    mistyped = {key for key, _ in wrong}
    can_go_on, is_valid = True, not wrong
    for diag in [
        *validate_presets(engine.fields, presets_doc, engine.components, is_spec=is_spec),
        *_link_diagnostics(engine, presets_doc, mistyped, is_spec=is_spec),
    ]:
        code, severity, key = str(diag["code"]), str(diag["severity"]), diag.get("key")
        if code in _TYPE_CODES and key in mistyped:
            continue
        add(code, severity, str(diag["message"]), key=key, path=diag.get("path"))
        if severity == "error":
            is_valid = False
            can_go_on = can_go_on and requested is not None and not _is_in_the_way(code, key, requested)
    if is_valid:
        add("schema", "ok", "schema and presets valid")
    return can_go_on


def _is_in_the_way(code: str, key: str | None, requested: str) -> bool:
    """Whether an error in presets.json keeps the preset `requested` from being resolved."""
    if code.endswith("-preferred"):  # which preset the model opens on, though `key` may name one
        return False
    if code in ("invalid-presets", "spec-no-presets"):
        return requested != presets.BASE
    # The links of Base are under every preset.
    return key == requested or (code in _LINK_CODES and key == presets.BASE)


def _check_single_entry(
    state: WorkerState,
    entry: Mapping[str, Any],
    options: _Options,
    unknown_only: set[str],
) -> dict[str, Any]:
    """Check one file. Takes the `--only` paths that it has out of `unknown_only`."""
    preset_filter, settings, no_build = options.preset, options.settings, options.no_build
    py_path: Path = entry["path"]
    file_label = workspace.display_path(py_path, entry.get("lib_root"))
    checks: list[dict[str, Any]] = []
    drawn: dict[str, Any] = {}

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
            **drawn,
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

    def draw(
        result: Any,
        file_stem: str,
        reference: Any,
        label: str = "",
        key: str | None = None,
        used_settings: Sequence[str] = settings,
    ) -> None:
        """Draw for `--preview` what has just been built."""
        if options.preview is None or drawn:
            return
        try:
            picture = preview.write_picture(
                result,
                meta,
                file_stem,
                reference=reference,
                preset=None if is_plain_script else (key or preset_filter),
                settings=used_settings,
                out=options.preview,
            )
        except Exception as exc:
            found = workspace.failure(state, exc, entry["lib_root"])
            _add_failure(add, "preview-image", found, label=f"{label}preview image not drawn: ", key=key)
            return
        drawn["preview"] = {"path": str(picture.path), "scale": round(picture.scale, 2)}
        add("preview-image", "ok", f"{label}preview image: {picture.path} ({picture.scale:.2f} px/mm)", key=key)

    module = _check_import(state, model_id, meta, py_path, is_plain_script=is_plain_script, add=add)
    if module is None:
        return finish(**out_meta)

    if is_plain_script:
        _check_plain_script(state, model_id, meta, entry["lib_root"], add, draw, print_checks=options.print_checks)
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
    requested = options.requested_key
    raw_presets = presets_doc.get("presets") or {}
    wrong = presets.wrong_types(presets_doc)
    for key, message in wrong:
        add("invalid-type", "error", f"{message}, so SliderCAD does not read presets.json", key=key)
    has_requested = requested == presets.BASE or isinstance(raw_presets, Mapping)
    if wrong and (requested is None or not has_requested or any(key == requested for key, _ in wrong)):
        return finish(**out_meta)

    try:
        library_values(Path(state.libraries.by_id[meta["library_id"]]["root"]))
    except VariablesError as exc:
        add("invalid-variables", "error", str(exc))
        return finish(**out_meta)

    fields = schema_resp.get("fields") or []
    is_swept = options.sliders and role != "spec"
    if is_swept and options.only_paths:
        unknown = sliders.unknown_paths(fields, options.only_paths)
        if unknown and options.is_one_model:
            raise _unknown_only(unknown)
        unknown_only.intersection_update(unknown)
        is_swept = len(unknown) < len(options.only_paths)
    library_presets = presets.listing(presets_doc, {}, is_spec=role == "spec")
    try:
        engine = workspace.engine(state, meta, library_presets, with_user=False)
    except Exception as exc:
        message = f"{type(exc).__name__}: {exc}"
        _add_failure(add, "component-error", workspace.failure(state, exc, lib_root, message))
        return finish(**out_meta)

    can_go_on = _check_presets_file(engine, presets_doc, wrong, requested, is_spec=role == "spec", add=add)
    _check_base_numbers(state, meta, engine, lib_root, add)
    if not can_go_on:
        return finish(**out_meta)

    if (readme_source := readme.model_readme(py_path)) is not None:
        for problem in readme.heading_problems(readme_source, fields):
            add("readme-heading", "warning", problem)

    sweep = None
    if is_swept:
        sweep = sliders.Sweep(state, meta, lib_root, timeout=options.timeout, only=options.only_paths)

    if options.open_model is not None:
        _check_open_state(
            state,
            meta,
            module,
            options.open_model,
            settings,
            lib_root,
            add,
            no_build=no_build,
            print_checks=options.print_checks,
            sweep=sweep,
            draw=draw,
        )
        return finish(**out_meta)

    preset_map = raw_presets if isinstance(raw_presets, Mapping) else {}
    user_presets = _UserPresets(state, meta, presets_doc, preset_filter, add)

    def keep(built: _Built) -> None:
        if sweep:
            sweep.keep(built.case.params, built.result, built.file_stem, built.seconds, built.laid_out)

    def keep_and_draw(built: _Built) -> None:
        keep(built)
        draw(built.result, built.file_stem, built.reference, f"[{built.case.label}] ", built.case.key)

    def check_user_presets(on_built: Callable[[_Built], None]) -> list[workspace.Case]:
        return _check_user_presets(
            state,
            meta,
            module,
            user_presets,
            lib_root,
            no_build=no_build,
            print_checks=options.print_checks,
            on_built=on_built,
        )

    if role == "spec":
        is_the_users = preset_filter in user_presets.keys or user_presets.unreadable
        if preset_filter is None or preset_filter in preset_map or not is_the_users:
            _check_spec(state, lib_root, meta, module, file_label, preset_map, preset_filter, add)
        check_user_presets(keep)
        return finish(**out_meta)

    cases = library_presets
    if preset_filter is not None:
        known = list(dict.fromkeys([preset["key"] for preset in cases] + user_presets.keys))
        if preset_filter not in known:
            # It may well be in the user's file, which has been reported already.
            if not user_presets.unreadable:
                message = f"Unknown preset {preset_filter!r} (available: {', '.join(known)})"
                add("unknown-preset", "error", message, key=preset_filter)
            return finish(**out_meta)
        cases = [preset for preset in cases if preset["key"] == preset_filter]

    def resolve(preset: Mapping[str, Any]) -> workspace.Case | None:
        """Its values, or None after reporting a link that cannot be used.

        That is one of a component: those of the model's own presets.json are fine, or it would not get here.
        """
        key = preset["key"]
        try:
            case = engine.case(preset)
        except VariablesError as exc:
            add("component-error", "error", f"[{key}] {exc}", key=key)
            return None
        for problem in case.problems:
            add("component-error", "error", f"[{key}] {problem}", key=key, path=problem.path)
        return None if case.problems else case

    if settings:
        # One set of values, on the preset as the library ships it unless only the user has it.
        preset_entry = next((preset for preset in library_presets if preset["key"] == requested), None)
        if preset_entry is not None:
            start = resolve(preset_entry)
        else:
            engine_of_user = user_presets.engine(lib_root)
            start = next(iter(user_presets.resolve(engine_of_user)), None) if engine_of_user else None
        if start is None:
            return finish(**out_meta)
        try:
            evaluate.apply_settings(start, settings)
        except ValueError as exc:
            _add_failure(add, "component-error", workspace.failure(state, exc, lib_root, str(exc)), key=requested)
            return finish(**out_meta)
        start.label += evaluate.with_note(settings)
        values = [start]
    else:
        values = [found for preset in cases if (found := resolve(preset))]
    # A preset that is only the user's leaves nothing of the library's to build.
    built = values
    if values and not no_build:
        built = _check_builds(
            state, model_id, meta, values, has_preview, lib_root, add, keep_and_draw, print_checks=options.print_checks
        )
    if values:
        _check_answers(state, meta, module, values, built, lib_root, add, settings)
    user_values = [] if settings else check_user_presets(keep if cases else keep_and_draw)
    # The user's presets are only a starting point when one was asked for by name.
    if sweep and built:
        sweep.run(_starts(built, settings), built[0].engine, add)
    elif sweep and not cases and user_values:
        sweep.run(_starts(user_values, settings), user_values[0].engine, user_presets.add)
    return finish(**out_meta)


def _check_open_state(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    open_model: current.OpenModel,
    settings: Sequence[str],
    lib_root: Path,
    add: _AddCheck,
    *,
    no_build: bool,
    print_checks: bool,
    sweep: sliders.Sweep | None,
    draw: Callable[..., None],
) -> None:
    """Check only what is on screen in SliderCAD, with `settings` on top.

    The user's presets count here, and their problems like any other: this is what was asked about.
    """
    model_id = str(meta["id"])
    is_spec = meta.get("role") == "spec"
    try:
        preset, changed = current.resolve_state(state, meta, open_model)
        if is_spec:
            listing = workspace.model_presets(state, meta).listing
            case = workspace.engine(state, meta, listing).case(next(p for p in listing if p["key"] == preset))
            evaluate.apply_on_screen(case, changed)
        else:
            case = evaluate.case_with(state, meta, preset, settings, on_screen=changed, open_links=open_model.links)
    except workspace.SetupError:  # a --with the model does not take
        raise
    except Exception as exc:
        _add_failure(add, "current-error", workspace.resolve_failure(state, exc, lib_root))
        return

    if is_spec:
        only = {preset: {"params": case.params}}
        _check_spec(state, lib_root, meta, module, str(meta["rel_path"]), only, preset, add, changed)
        return

    effective = [*changed, *settings]
    case.label += evaluate.with_note(effective)
    values = [case]
    if overrides := case.variable_overrides():
        text = "; ".join(variables.override_texts(overrides))
        add("user-variables", "ok", f"[{case.label}] user variables: {text}", key=preset, overrides=overrides)

    def on_built(built: _Built) -> None:
        if sweep:
            sweep.keep(built.case.params, built.result, built.file_stem, built.seconds, built.laid_out)
        draw(built.result, built.file_stem, built.reference, f"[{built.case.label}] ", built.case.key, effective)

    built = values
    if not no_build:
        has_preview = bool(meta.get("has_preview"))
        built = _check_builds(
            state, model_id, meta, values, has_preview, lib_root, add, on_built, print_checks=print_checks
        )
    _check_answers(state, meta, module, values, built, lib_root, add, effective)
    if sweep and built:
        sweep.run(_starts(built, effective), built[0].engine, add)


def _check_answers(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    cases: Sequence[workspace.Case],
    built: Sequence[workspace.Case],
    lib_root: Path,
    add: _AddCheck,
    settings: Sequence[str] = (),
) -> None:
    """Run what the model's code answers for each preset: its dynamic limits, then its export file name.

    A preset that is not among those `built` only has its values held against its limits, which may be why.
    """
    model_id, engine = str(meta["id"]), cases[0].engine
    has_dynamic, has_failed = _has_dynamic(engine.fields), False
    spec_presets = workspace.spec_candidates(engine.fields, engine.components)
    for case in cases:
        answer = state.evaluate_dynamic(model_id, case.params, spec_presets) if has_dynamic else {"fields": {}}
        inverted = _check_limits(answer, case, settings, add)
        if case in built:
            has_failed = _check_dynamic(answer, case, inverted, add) or has_failed
    if not built:
        return
    if has_dynamic and not has_failed:
        add("dynamic", "ok", f"dynamic limits evaluated ({len(built)} case(s))")
    # Reading the linked components' schemas may have switched to another library; switch back.
    state.load_model_module(model_id)
    _check_export_filename(state, lib_root, meta, module, built, add)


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
        self._state, self._meta = state, meta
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
        self._listing = presets.listing(library_doc, doc, is_spec=is_spec)
        self.presets = [p for p in self._listing if presets.origin(p) and only in (None, p["key"])]
        entries = {key: entry or {} for key, entry in (doc.get("presets") or {}).items()} | {"base": doc.get("base")}
        if "base" in (doc.get("presets") or {}) and only in (None, "base"):
            self.add("reserved-preset-key", "warning", "'base' under 'presets' is reserved and ignored", key="base")
        if is_spec and entries.pop("base") is not None and only is None:
            self.add("spec-base-block", "warning", "A spec has no Base, so the 'base' block is ignored", key="base")
        self.entries = {str(key): e for key, e in entries.items() if e is not None and only in (None, key)}

    @property
    def keys(self) -> list[str]:
        return [preset["key"] for preset in self.presets]

    def engine(self, lib_root: Path) -> workspace.Engine | None:
        """What resolves them as the app does, with the user's component presets and variables."""
        try:
            return workspace.engine(self._state, self._meta, self._listing)
        except VariablesError as exc:
            self.add("invalid-variables", "error", str(exc))
        except Exception as exc:
            message = f"{type(exc).__name__}: {exc}"
            _add_failure(self.add, "component-error", workspace.failure(self._state, exc, lib_root, message))
        return None

    def resolve(self, engine: workspace.Engine) -> list[workspace.Case]:
        """The values of each, without those that have a link that cannot be used."""
        found = []
        for preset in self.presets:
            try:
                case = engine.case(preset)
            except VariablesError as exc:
                self.add("invalid-variables", "error", str(exc))
                return []
            for problem in case.problems:
                self.add(problem.code, "error", f"[{case.key}] {problem}", key=case.key, path=problem.path)
            if not case.problems:
                found.append(case)
        return found

    def add(self, code: str, severity: str, message: str, **where: Any) -> None:
        if severity == "error" and self._only is None:
            severity = "warning"
        self._add(code, severity, f"user presets: {message}", scope="user", **where)


def _check_user_presets(
    state: WorkerState,
    meta: Mapping[str, Any],
    module: Any,
    user: _UserPresets,
    lib_root: Path,
    *,
    no_build: bool,
    print_checks: bool,
    on_built: Callable[[_Built], None],
) -> list[workspace.Case]:
    """Check what the user has saved for the model as the app opens it: with their component presets too.

    Returns those presets that built.
    """
    if not user.entries:
        return []
    engine = user.engine(lib_root)
    if engine is None:
        return []

    is_spec = meta.get("role") == "spec"
    own = {preset["key"] for preset in user.presets if preset["source"] == "user"}
    problems = 0
    for key, entry in user.entries.items():
        for diag in validate_preset_values(
            engine.fields, key, entry, engine.components, is_spec=is_spec and key in own
        ):
            user.add(diag["code"], diag["severity"], diag["message"], key=diag.get("key"), path=diag.get("path"))
            problems += 1
    if not user.presets:
        return []
    cases = user.resolve(engine)
    if not problems and len(cases) == len(user.presets):
        user.add("schema", "ok", f"valid ({', '.join(user.keys)})")
    if not cases:
        return []
    if is_spec:
        specs = {case.key: {"params": case.params} for case in cases}
        _check_spec(state, lib_root, meta, module, str(meta["rel_path"]), specs, None, user.add)
        return []
    built = cases
    if not no_build:
        has_preview = bool(meta.get("has_preview"))
        built = _check_builds(
            state, str(meta["id"]), meta, cases, has_preview, lib_root, user.add, on_built, print_checks=print_checks
        )
    _check_answers(state, meta, module, cases, built, lib_root, user.add)
    return built


def _only_model(entries: Sequence[Mapping[str, Any]], option: str, *, allow_script: bool = False) -> Mapping[str, Any]:
    """The one model or component that `option` is about."""
    models = [entry for entry in entries if entry["kind"] == "model"]
    if len(models) == 1:
        meta = models[0]["meta"]
        if meta.get("role") != "spec" and (allow_script or meta.get("parametric") is not False):
            return models[0]
    script = ", or one script," if allow_script else ""
    raise workspace.SetupError(f"{option} needs exactly one model or component{script} to check")


def _require_one_picture(entries: Sequence[Mapping[str, Any]], options: _Options) -> None:
    """Raise SetupError unless `--preview` has one thing to draw and somewhere to put it."""
    if options.no_build:
        raise workspace.SetupError("--preview draws what is built, so it cannot go with --no-build")
    # A PNG would write over the model in `check --preview hook.py other.py`.
    if options.preview and Path(options.preview).suffix.lower() != ".png":
        raise workspace.SetupError(
            f"--preview takes a .png file, got {options.preview!r} (put --preview after what is checked)"
        )
    meta = _only_model(entries, "--preview", allow_script=True)["meta"]
    if meta.get("parametric") is not False and options.requested_key is None and options.open_model is None:
        doc, _ = presets.read_file(Path(meta["presets_path"]))
        in_file = doc.get("presets")
        if keys := [key for key in in_file if key != presets.BASE] if isinstance(in_file, Mapping) else []:
            known = ", ".join([presets.BASE, *keys])
            raise workspace.SetupError(f"--preview draws one preset: name it with --preset ({known}), or use --with")
    render.require_numpy()


def _unknown_only(paths: Sequence[str]) -> workspace.SetupError:
    return workspace.SetupError(f"--only {', '.join(paths)}: no such parameter or group")


def run_check(
    targets: Sequence[str | Path],
    *,
    extra_libraries: Sequence[str | Path] = (),
    preset: str | None = None,
    settings: Sequence[str] = (),
    no_build: bool = False,
    strict: bool = False,
    print_checks: bool = False,
    with_sliders: bool = False,
    timeout: float = 30.0,
    only_paths: Sequence[str] = (),
    preview: str | None = None,
    open_model: current.OpenModel | None = None,
    config_path: Path | None = None,
) -> tuple[int, dict[str, Any]]:
    """Run checks on `targets` and return `(exit_code, report_dict)`.

    With `open_model`, the model on screen in SliderCAD, only that is checked, with its preset and values.
    """
    if with_sliders and no_build:
        raise workspace.SetupError("--sliders builds the model, so it cannot go with --no-build")
    if print_checks and no_build:
        raise workspace.SetupError("--print judges what is built, so it cannot go with --no-build")
    if only_paths and not with_sliders:
        raise workspace.SetupError("--only picks what --sliders tries, so it needs --sliders")
    if not (math.isfinite(timeout) and timeout > 0):
        raise workspace.SetupError("--timeout must be a number of seconds above 0")
    entries: list[dict[str, Any]]
    if open_model is not None:
        state, meta, lib_root = current.find_model(open_model, extra_libraries, config_path=config_path)
        entries = [{"kind": "model", "path": Path(meta["path"]).resolve(), "meta": meta, "lib_root": lib_root}]
    else:
        state, resolved_targets = items.open_targets(targets, extra_libraries, config_path=config_path)
        entries = workspace.resolve_targets(state, resolved_targets)
    if not entries:
        raise workspace.SetupError("No SliderCAD models found in the given path(s)")
    options = _Options(
        preset=preset,
        settings=settings,
        no_build=no_build,
        print_checks=print_checks,
        sliders=with_sliders,
        timeout=timeout,
        only_paths=[path.strip() for path in only_paths],
        preview=preview,
        is_one_model=sum(entry["kind"] == "model" for entry in entries) == 1,
        open_model=open_model,
    )
    if settings:
        entries = [_only_model(entries, "--with")]
    if preview is not None:
        _require_one_picture(entries, options)

    unknown_only = set(options.only_paths)
    with workspace.model_output_to_stderr():
        file_reports = [_check_single_entry(state, entry, options, unknown_only) for entry in entries]
    if unknown_only:
        unknown = _unknown_only(sorted(unknown_only))
        # A model that does not load may be the one that has it, and what is wrong with that comes first.
        if not any(check["severity"] == "error" for f in file_reports for check in f["checks"]):
            raise unknown
        print(f"warning: {unknown}", file=sys.stderr)

    def fails(check: Mapping[str, Any]) -> bool:
        # The user's own presets never fail their library's check, unless one was asked for by name. What prints
        # badly never does, as its author may well mean it.
        strictly = (
            strict and (preset is not None or check.get("scope") != "user") and check["code"] not in printing.ADVICE
        )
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


def _preset_label(check: Mapping[str, Any], keys: str) -> str:
    """What a check's message names its preset by, as `case_label` writes it, with `keys` in its place."""
    return f"[{keys} / {check['layout']}] " if "layout" in check else f"[{keys}] "


def _merge_presets(checks: Sequence[Mapping[str, Any]]) -> list[Mapping[str, Any]]:
    """Problems that differ only in their preset, as one that names them all."""
    groups: dict[Any, list[Mapping[str, Any]]] = {}
    for index, check in enumerate(checks):
        same: Any = index
        label = _preset_label(check, str(check.get("key")))
        if check["severity"] != "ok" and label in check["message"]:
            where = tuple(check.get("details") or ())
            same = (check["code"], check["severity"], *check["message"].split(label, 1), where, check.get("layout"))
        groups.setdefault(same, []).append(check)

    merged = []
    for group in groups.values():
        first = group[0]
        if len(group) > 1:
            keys = ", ".join(check["key"] for check in group)
            label = _preset_label(first, first["key"])
            first = {**first, "message": first["message"].replace(label, _preset_label(first, keys), 1)}
        merged.append(first)
    return merged


def format_human_report(report: Mapping[str, Any], *, quiet: bool = False) -> str:
    """Format a check report into grouped human-readable lines, with `quiet` only those that need attention."""
    lines: list[str] = []
    tag_map = {"ok": "ok  ", "warning": "warn", "error": "FAIL"}
    for f in report.get("files") or []:
        checks = [chk for chk in f.get("checks") or [] if not quiet or chk["severity"] != "ok"]
        if quiet and not checks:
            continue
        kind = f.get("kind") or "model"
        lines.append(f"{f['file']} [{kind}]")
        for chk in _merge_presets(sliders.merge_tries(checks)):
            tag = tag_map.get(chk["severity"], chk["severity"])
            lines.append(f"  {tag}  {chk['message']}")
            lines.extend(f"          {line}" for line in chk.get("details") or ())
    summary = report["summary"]
    if lines:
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
        print_checks=args.print_checks,
        with_sliders=bool(args.sliders),
        timeout=args.timeout,
        only_paths=args.only_paths,
        preview=args.preview,
        open_model=open_model,
    )
    if args.json:
        print(json.dumps(report, indent=2))
    else:
        print(format_human_report(report, quiet=args.quiet))
    return code
