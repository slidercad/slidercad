"""Save the values in the UI as a model's new defaults, by editing its source.

The Params dataclass is the single source of a model's defaults, so "save as defaults" means
rewriting the default literals in that file. Every edit is a byte span (see source_edit): the
rest of the file stays exactly as the author wrote it. A field this module cannot rewrite
safely -- an expression rather than a literal, an Enum, a dataclass from another file -- is
reported as unsupported instead of guessed at.
"""

from __future__ import annotations

import ast
import dataclasses
import enum
import hashlib
import importlib.util
import inspect
import json
from collections.abc import Collection, Mapping
from pathlib import Path
from typing import Any

from slidercad import load_preset
from slidercad.class_presets import preset_links, preset_picks
from slidercad.params import group_start, is_spec

from . import coercion, errors, schema, source_edit


def _values_equal(a: Any, b: Any) -> bool:
    if isinstance(a, bool) or isinstance(b, bool):
        return type(a) is type(b) and a == b
    if isinstance(a, (int, float)) and isinstance(b, (int, float)):
        return float(a) == float(b)
    if isinstance(a, (list, tuple)) and isinstance(b, (list, tuple)):
        return len(a) == len(b) and all(_values_equal(x, y) for x, y in zip(a, b))
    return a == b


def _rewrite_group_call_source(
    call: ast.Call,
    src: source_edit.SourceFile,
    stmt_indent: str,
    *,
    include_enabled: bool | None,
    preset_key: str | None = None,
    params_dict: dict[str, Any] | None = None,
) -> str | None:
    """Rebuild a `group(...)` call preserving callee, factory, and non-managed kwargs.

    `preset=` and `params=` stay as they are written when `preset_key` and `params_dict` are None.
    """
    callee_src = src.segment(call.func)
    if callee_src is None:
        return None

    if len(call.args) > 1:
        return None
    factory_item: str | None = None
    if len(call.args) == 1:
        if isinstance(call.args[0], ast.Starred):
            return None
        factory_item = src.segment(call.args[0])
        if factory_item is None:
            return None

    other_kwargs: list[str] = []
    for kw in call.keywords:
        if kw.arg is None:
            return None
        if kw.arg == "factory":
            if factory_item is not None:
                return None
            factory_item = src.segment(kw)
            if factory_item is None:
                return None
            continue
        if kw.arg == "enabled":
            if not (isinstance(kw.value, ast.Constant) and isinstance(kw.value.value, bool)):
                return None
            continue
        if (kw.arg == "preset" and preset_key is not None) or (kw.arg == "params" and params_dict is not None):
            continue
        kw_src = src.segment(kw)
        if kw_src is None:
            return None
        other_kwargs.append(kw_src)

    if factory_item is None:
        return None

    args_out: list[str] = [factory_item]
    if include_enabled is not None:
        args_out.append(f"enabled={'True' if include_enabled else 'False'}")
    if preset_key:
        args_out.append(f"preset={json.dumps(preset_key, ensure_ascii=False)}")
    if params_dict:
        arg_indent = stmt_indent + "    "
        args_out.append(f"params={source_edit.format_params_dict_literal(params_dict, arg_indent)}")
    args_out.extend(other_kwargs)

    was_multiline = call.lineno != call.end_lineno
    if not was_multiline and not params_dict:
        return f"{callee_src}({', '.join(args_out)})"

    arg_indent = stmt_indent + "    "
    joined = ",\n".join(f"{arg_indent}{a}" for a in args_out)
    return f"{callee_src}(\n{joined},\n{stmt_indent})"


def _apply_component_preset_to_instance(instance: Any, overrides: dict[str, Any]) -> Any:
    """Apply sparse preset overrides to a dataclass instance using coercion.coerce_value."""
    if not dataclasses.is_dataclass(instance) or not isinstance(overrides, dict) or not overrides:
        return instance
    cls = type(instance)
    hints = schema.safe_get_type_hints(cls)
    updates: dict[str, Any] = {}
    for f in dataclasses.fields(cls):
        if f.name not in overrides:
            continue
        raw_val = overrides[f.name]
        cur_val = getattr(instance, f.name)
        target_type = hints.get(f.name, f.type)
        unwrapped, is_nullable = schema.unwrap_optional(target_type)
        if dataclasses.is_dataclass(unwrapped) or dataclasses.is_dataclass(cur_val):
            nested_cls = unwrapped if dataclasses.is_dataclass(unwrapped) else type(cur_val)
            if raw_val is None and is_nullable:
                updates[f.name] = None
            elif isinstance(raw_val, dict):
                base_nested = cur_val if dataclasses.is_dataclass(cur_val) else group_start(nested_cls, f.metadata)
                updates[f.name] = _apply_component_preset_to_instance(base_nested, raw_val)
        else:
            updates[f.name] = coercion.coerce_value(raw_val, target_type, cur_val)
    return dataclasses.replace(instance, **updates) if updates else instance


def _spec_holds(spec: Any, values: dict[str, Any]) -> bool:
    """Whether the UI's `values` for a spec group are those of the instance `spec`."""
    try:
        return coercion.instantiate_dataclass(type(spec), {**schema.serialize_default(spec), **values}, spec) == spec
    except (TypeError, ValueError):
        return False


def _nested_spec_refusal(path: str, owner_cls: type, spec_cls: type) -> dict[str, Any]:
    """The `unsupported` item for a spec inside a component that is on another preset than the component gives it."""
    way_out = "pick a component preset that uses it"
    if "." not in path:  # bind= reaches only the group's own fields
        way_out = f"declare a {spec_cls.__name__} on the model and bind= this one to it, or {way_out}"
    return {
        "path": path,
        "reason": f"the preset of a spec inside a component cannot be written to group(params=...): {way_out}",
        "reason_code": "nested_spec_preset",
        "owner_class": owner_cls,
    }


def _leaf_paths(values: Mapping[str, Any], prefix: str = "") -> dict[str, Any]:
    """Flatten nested mappings to dotted leaf paths."""
    leaves: dict[str, Any] = {}
    for key, val in values.items():
        sub = f"{prefix}.{key}" if prefix else key
        if isinstance(val, Mapping):
            leaves.update(_leaf_paths(val, sub))
        else:
            leaves[sub] = val
    return leaves


def _collect_sparse_component_overrides(
    cls: type,
    raw_override: dict[str, Any],
    base_instance: Any,
    prefix: str = "",
    *,
    skip_fields: Collection[str] = (),
    repicked: Collection[str] = (),
    written: Mapping[str, Any] | None = None,
    linked: Collection[str] = (),
    keep: Collection[str] = (),
) -> tuple[dict[str, Any], list[dict[str, Any]]]:
    """Return (sparse_dict, unsupported_items) comparing raw_override against base_instance.

    `repicked` holds the paths whose preset the user chose over the one `base_instance` uses, and
    `written` is the `params=` in the source now. What that sets of the paths in `linked`, which
    have their number from a variable, stays though it may be the same: without it they would follow
    the variable. `keep` holds relative paths newly unlinked from a variable that must be written
    explicitly even when their number equals `base_instance`.
    """
    written = written or {}
    hints = schema.safe_get_type_hints(cls)
    sparse: dict[str, Any] = {}
    unsupported: list[dict[str, Any]] = []

    for f in dataclasses.fields(cls):
        if f.name in skip_fields or f.name not in raw_override:
            continue
        field_path = f"{prefix}.{f.name}" if prefix else f.name
        target_type = hints.get(f.name, f.type)
        unwrapped, _ = schema.unwrap_optional(target_type)
        base_val = getattr(base_instance, f.name)
        val_override = raw_override[f.name]

        if dataclasses.is_dataclass(unwrapped) or dataclasses.is_dataclass(base_val):
            nested_cls = unwrapped if dataclasses.is_dataclass(unwrapped) else type(base_val)
            if val_override is None:
                if base_val is not None:
                    sparse[f.name] = None
            elif not isinstance(val_override, dict):
                pass
            elif is_spec(nested_cls):
                if base_val is None or field_path in repicked or not _spec_holds(base_val, val_override):
                    unsupported.append(_nested_spec_refusal(field_path, cls, nested_cls))
                    if base_val is not None and written.get(f.name, base_val) is None:
                        sparse[f.name] = None  # the source goes on switching it off
            else:
                nested_sparse, nested_unsup = _collect_sparse_component_overrides(
                    nested_cls,
                    val_override,
                    group_start(nested_cls, f.metadata) if base_val is None else base_val,
                    prefix=field_path,
                    skip_fields=f.metadata.get("bind") or (),
                    repicked=repicked,
                    written=written.get(f.name) if isinstance(written.get(f.name), Mapping) else None,
                    linked=linked,
                    keep=keep,
                )
                if nested_sparse or base_val is None:
                    sparse[f.name] = nested_sparse
                unsupported.extend(nested_unsup)
            continue

        coerced = coercion.coerce_value(val_override, target_type, base_val)
        if not _values_equal(coerced, base_val) or field_path in keep or (f.name in written and field_path in linked):
            if isinstance(coerced, enum.Enum):
                unsupported.append(
                    {
                        "path": field_path,
                        "reason": "Enum defaults cannot be updated automatically",
                        "reason_code": "enum_default",
                        "owner_class": cls,
                    }
                )
                continue
            try:
                source_edit.format_python_literal(coerced)
            except Exception as exc:
                unsupported.append(
                    {"path": field_path, "reason": str(exc), "reason_code": "unsupported_value", "owner_class": cls}
                )
                continue
            sparse[f.name] = coerced

    return sparse, unsupported


def _collect_leaf_diffs(
    old_dict: dict[str, Any],
    new_dict: dict[str, Any],
    prefix: str,
) -> list[tuple[str, Any, Any]]:
    """Collect (dotted_path, old_val, new_val) leaf differences between two serialized dicts."""
    diffs: list[tuple[str, Any, Any]] = []
    for k, new_v in new_dict.items():
        if k not in old_dict:
            continue
        old_v = old_dict[k]
        sub_path = f"{prefix}.{k}" if prefix else k
        if isinstance(old_v, dict) and isinstance(new_v, dict):
            diffs.extend(_collect_leaf_diffs(old_v, new_v, sub_path))
        elif not _values_equal(old_v, new_v):
            diffs.append((sub_path, old_v, new_v))
    return diffs


def _locate_default_expr(stmt: ast.AnnAssign) -> tuple[ast.AST | None, str | None]:
    val = stmt.value
    if val is None:
        return None, "field has no inline default value"
    if isinstance(val, ast.Call):
        callee = ""
        if isinstance(val.func, ast.Name):
            callee = val.func.id
        elif isinstance(val.func, ast.Attribute):
            callee = val.func.attr
        if callee == "param":
            for kw in val.keywords:
                if kw.arg == "default":
                    return kw.value, None
            if len(val.args) >= 1:
                return val.args[0], None
            return None, "param() call has no default argument"
        if callee == "param_list":
            return None, "param_list() uses default_factory and cannot be updated automatically"
        if callee == "field":
            for kw in val.keywords:
                if kw.arg == "default":
                    return kw.value, None
            return None, "field() uses default_factory or has no default= argument"
        return None, f"uses non-standard call ({callee or 'call'})"
    return val, None


def _cls_is_in_file(cls: type, resolved_py: Path | None) -> bool:
    if resolved_py is None:
        return True
    try:
        cls_file = inspect.getsourcefile(cls)
    except Exception:
        cls_file = None
    return bool(cls_file and Path(cls_file).resolve() == resolved_py)


def _collect_default_changes(
    cls: type,
    overrides: dict[str, Any],
    prefix: str = "",
    *,
    resolved_py: Path | None = None,
    base: Any = None,
    written: Mapping[str, Any] | None = None,
) -> list[dict[str, Any]]:
    """Return leaf parameter changes comparing overrides against the defaults.

    Those are `base`'s values, or without it the class's own. `written` is the `params=` of the
    group that holds this class: what it sets, the class's source does not decide.
    """
    hints = schema.safe_get_type_hints(cls)
    written = written or {}

    default_instance = cls() if base is None else base
    changes: list[dict[str, Any]] = []

    for f in dataclasses.fields(cls):
        if f.name not in overrides:
            continue
        field_path = f"{prefix}.{f.name}" if prefix else f.name
        target_type = hints.get(f.name, f.type)
        unwrapped, _ = schema.unwrap_optional(target_type)
        default_val = getattr(default_instance, f.name)
        raw_override = overrides[f.name]

        if dataclasses.is_dataclass(unwrapped) or dataclasses.is_dataclass(default_val):
            nested_cls = unwrapped if dataclasses.is_dataclass(unwrapped) else type(default_val)
            if isinstance(raw_override, dict):
                # What bind= sets follows its source, so it is never a change of its own.
                bound = f.metadata.get("bind") or ()
                raw_override = {name: value for name, value in raw_override.items() if name not in bound}
            is_external = not _cls_is_in_file(nested_cls, resolved_py)
            is_toggled = (default_val is None) != (raw_override is None)
            if f.name in written and (is_toggled or (is_external and _differs(default_val, raw_override))):
                changes.append({"path": field_path, "owner_cls": cls, "set_by_group_params": True})
                continue
            if is_external:
                changes.append(
                    {
                        "path": field_path,
                        "owner_cls": cls,
                        "field_name": f.name,
                        "field_obj": f,
                        "nested_cls": nested_cls,
                        "default_val": default_val,
                        "raw_override": raw_override,
                        "external_group": True,
                    }
                )
                continue
            if is_toggled:
                changes.append(
                    {
                        "path": field_path,
                        "owner_cls": cls,
                        "field_name": f.name,
                        "old_value": schema.serialize_default(default_val),
                        "new_value": raw_override,
                        "typed_value": None,
                        "nullable_group_toggle": True,
                    }
                )
            if isinstance(raw_override, dict):
                changes.extend(
                    _collect_default_changes(
                        nested_cls,
                        raw_override,
                        prefix=field_path,
                        resolved_py=resolved_py,
                        base=group_start(nested_cls, f.metadata) if default_val is None else default_val,
                        written={**(f.metadata.get("group_params") or {}), **(written.get(f.name) or {})},
                    )
                )
            continue

        coerced = coercion.coerce_value(raw_override, target_type, default_val)
        if not _values_equal(coerced, default_val):
            changes.append(
                {
                    "path": field_path,
                    "owner_cls": cls,
                    "field_name": f.name,
                    "old_value": schema.serialize_default(default_val),
                    "new_value": schema.serialize_default(coerced),
                    "typed_value": coerced,
                    "set_by_group_params": f.name in written,
                }
            )

    return changes


def _differs(default_val: Any, raw_override: Any) -> bool:
    """Whether the UI's values for a group, as far as it gives them, are not those of `default_val`."""
    if default_val is None or not isinstance(raw_override, dict):
        return default_val is not raw_override
    return bool(_collect_leaf_diffs(schema.serialize_default(default_val), raw_override, ""))


class DefaultsPlan:
    """What update-defaults will do to one model file, collected one field at a time.

    `changes` and `unsupported` are reported to the UI as they are (the preview table);
    `spans` are the byte edits that carry out `changes`.
    """

    def __init__(self, src: source_edit.SourceFile, py_path: Path, library_root: Path | None) -> None:
        self.src = src
        self.py_path = py_path.resolve()
        self.library_root = library_root.resolve() if library_root is not None else None
        self.classes = src.top_level_classes()
        # Each: path, line, old_value, new_value, old_literal, new_literal.
        self.changes: list[dict[str, Any]] = []
        # Each: path, reason, reason_code, owner_class, in_library, and optionally
        # source_file / source_rel_path when the field lives in another file.
        self.unsupported: list[dict[str, Any]] = []
        self.spans: list[source_edit.Span] = []

    def edit(self, span: tuple[int, int], new_text: str) -> None:
        self.spans.append((span[0], span[1], new_text.encode("utf-8")))

    def change(self, path: str, line: int, old_value: Any, new_value: Any, old_literal: str, new_literal: str) -> None:
        self.changes.append(
            {
                "path": path,
                "line": line,
                "old_value": old_value,
                "new_value": new_value,
                "old_literal": old_literal,
                "new_literal": new_literal,
            }
        )

    def enabled_change(self, path: str, line: int, old: bool, new: bool) -> None:
        self.change(path, line, old, new, f"enabled={old}", f"enabled={new}")

    def refuse(
        self,
        path: str,
        reason: str,
        reason_code: str,
        owner_cls: type,
        *,
        source_file: str | None = None,
        source_rel_path: str | None = None,
        in_library: bool = False,
    ) -> None:
        entry: dict[str, Any] = {
            "path": path,
            "reason": reason,
            "reason_code": reason_code,
            "owner_class": owner_cls.__name__,
            "in_library": in_library,
        }
        if source_file:
            entry["source_file"] = source_file
        if source_rel_path:
            entry["source_rel_path"] = source_rel_path
        self.unsupported.append(entry)

    def refuse_external(self, path: str, owner_cls: type) -> None:
        """Refuse a field whose dataclass is defined in another file, saying which file.

        When that file is inside the library, the UI offers to open it instead.
        """
        try:
            cls_file = inspect.getsourcefile(owner_cls)
        except Exception:
            cls_file = None
        src_file: str | None = None
        src_rel: str | None = None
        in_lib = False
        if cls_file:
            resolved_cls_file = Path(cls_file).resolve()
            if self.library_root is not None:
                try:
                    src_rel = resolved_cls_file.relative_to(self.library_root).as_posix()
                    src_file = str(resolved_cls_file)
                    in_lib = True
                except ValueError:
                    src_rel = resolved_cls_file.name
            else:
                src_rel = resolved_cls_file.name
        self.refuse(
            path,
            "dataclass is defined outside this model file",
            "external_component",
            owner_cls,
            source_file=src_file,
            source_rel_path=src_rel,
            in_library=in_lib,
        )


def plan_field_defaults(
    src: source_edit.SourceFile,
    py_path: Path,
    params_cls: type,
    overrides: dict[str, Any],
    library_root: Path | None = None,
    component_presets: dict[str, Any] | None = None,
    component_index: dict[Path, dict[str, Any]] | None = None,
    keep: Collection[str] | None = None,
) -> DefaultsPlan:
    """Plan the edits that make `overrides` (the UI's current values) the model's defaults.

    Each changed field is one of three kinds, planned by its own function: a plain default
    literal, an optional group switched on or off, or a component group (a dataclass from
    another file, written as a group(...) call with a preset and sparse params).
    """
    plan = DefaultsPlan(src, py_path, library_root)
    keep_paths = set(keep or ())
    for ch in _collect_default_changes(params_cls, overrides, resolved_py=plan.py_path):
        path = ch["path"]
        owner_cls = ch["owner_cls"]

        if ch.get("set_by_group_params"):
            reason = "params= on the group that holds this field sets its default; change it there"
            plan.refuse(path, reason, "set_by_group_params", owner_cls)
            continue
        if isinstance(ch.get("typed_value"), enum.Enum):
            plan.refuse(path, "Enum defaults cannot be updated automatically", "enum_default", owner_cls)
            continue
        if not _cls_is_in_file(owner_cls, plan.py_path):
            plan.refuse_external(path, owner_cls)
            continue

        field_stmt = _locate_field(plan, path, owner_cls, ch["field_name"])
        if field_stmt is None:
            continue
        if ch.get("external_group"):
            _plan_component_group(plan, ch, field_stmt, component_presets or {}, component_index, keep=keep_paths)
        elif ch.get("nullable_group_toggle"):
            _plan_group_toggle(plan, ch, field_stmt, enable=ch["new_value"] is not None)
        else:
            _plan_literal_default(plan, ch, field_stmt)
    return plan


def _locate_field(plan: DefaultsPlan, path: str, owner_cls: type, field_name: str) -> ast.AnnAssign | None:
    """The `name: type = default` line declaring a field, if it can be found unambiguously."""
    matches = plan.classes.get(owner_cls.__name__, [])
    if len(matches) != 1:
        plan.refuse(path, f"class {owner_cls.__name__} not uniquely located", "class_not_located", owner_cls)
        return None
    ann_matches = [
        stmt
        for stmt in matches[0].body
        if isinstance(stmt, ast.AnnAssign) and isinstance(stmt.target, ast.Name) and stmt.target.id == field_name
    ]
    if len(ann_matches) != 1:
        plan.refuse(path, f"field {field_name} not uniquely located", "field_not_located", owner_cls)
        return None
    return ann_matches[0]


def _plan_literal_default(plan: DefaultsPlan, ch: dict[str, Any], field_stmt: ast.AnnAssign) -> None:
    """Replace a field's default literal (`x: float = 1.0`, `param(1.0, ...)`, `field(default=1.0)`)."""
    path = ch["path"]
    owner_cls = ch["owner_cls"]
    expr, err_reason = _locate_default_expr(field_stmt)
    if expr is None or err_reason is not None:
        plan.refuse(path, err_reason or "default expression not found", "default_expr_not_found", owner_cls)
        return
    if not source_edit.is_safe_literal_expr(expr):
        plan.refuse(path, "uses a non-literal expression", "non_literal_expression", owner_cls)
        return
    span = plan.src.span(expr)
    if span is None:
        plan.refuse(path, "source span unavailable", "source_span_unavailable", owner_cls)
        return
    try:
        replacement = source_edit.format_python_literal(ch["typed_value"])
    except Exception as exc:
        plan.refuse(path, str(exc), "unsupported_value", owner_cls)
        return

    plan.edit(span, replacement)
    plan.change(path, expr.lineno, ch["old_value"], ch["new_value"], plan.src.text(*span), replacement)


def _plan_group_toggle(plan: DefaultsPlan, ch: dict[str, Any], field_stmt: ast.AnnAssign, *, enable: bool) -> None:
    """Switch an optional group(...) on or off by default, through its enabled= argument alone."""
    path = ch["path"]
    owner_cls = ch["owner_cls"]
    if not source_edit.is_group_call(field_stmt.value):
        plan.refuse(
            path,
            "Optional group enabled/disabled default cannot be updated automatically",
            "nullable_group_toggle",
            owner_cls,
        )
        return
    call_node = field_stmt.value
    assert isinstance(call_node, ast.Call)
    enabled_kw = next((kw for kw in call_node.keywords if kw.arg == "enabled"), None)

    if enabled_kw is not None:
        # enabled= is already written out: flip just its value.
        if not (isinstance(enabled_kw.value, ast.Constant) and isinstance(enabled_kw.value.value, bool)):
            plan.refuse(path, "uses a non-literal expression", "non_literal_expression", owner_cls)
            return
        span = plan.src.span(enabled_kw.value)
        if span is None:
            plan.refuse(path, "source span unavailable", "source_span_unavailable", owner_cls)
            return
        plan.edit(span, "True" if enable else "False")
        plan.enabled_change(path, enabled_kw.value.lineno, not enable, enable)
        return

    # No enabled= yet: rewrite the call with one.
    span = plan.src.span(call_node)
    if span is None:
        plan.refuse(path, "source span unavailable", "source_span_unavailable", owner_cls)
        return
    new_call_src = _rewrite_group_call_source(
        call_node,
        plan.src,
        plan.src.indent_of(field_stmt.lineno),
        include_enabled=enable,
    )
    if new_call_src is None:
        plan.refuse(path, "uses a non-standard group() call", "non_literal_expression", owner_cls)
        return
    plan.edit(span, new_call_src)
    plan.enabled_change(path, call_node.lineno, not enable, enable)


def _plan_component_group(
    plan: DefaultsPlan,
    ch: dict[str, Any],
    field_stmt: ast.AnnAssign,
    component_presets: dict[str, Any],
    component_index: dict[Path, dict[str, Any]] | None = None,
    *,
    keep: Collection[str] = (),
) -> None:
    """Rewrite a component's group(...) call: whether it is on, its preset, and its params.

    The component's dataclass lives in another file, so its own defaults are never touched.
    What this model stores is which preset it starts from and the few values it overrides on
    top of that preset (`params`), keeping the call as short as the values allow.
    """
    path = ch["path"]
    owner_cls = ch["owner_cls"]
    nested_cls = ch["nested_cls"]
    default_val = ch["default_val"]
    raw_override = ch["raw_override"]

    if not source_edit.is_group_call(field_stmt.value):
        # Not a group(...) call, so there is nothing in this file to rewrite: explain per field.
        if (default_val is None) != (raw_override is None):
            plan.refuse(
                path,
                "Optional group enabled/disabled default cannot be updated automatically",
                "nullable_group_toggle",
                owner_cls,
            )
        elif isinstance(raw_override, dict):
            for leaf in _collect_default_changes(nested_cls, raw_override, prefix=path, base=default_val):
                plan.refuse_external(leaf["path"], leaf["owner_cls"])
        return

    call_node = field_stmt.value
    assert isinstance(call_node, ast.Call)
    span = plan.src.span(call_node)
    if span is None:
        plan.refuse(path, "source span unavailable", "source_span_unavailable", owner_cls)
        return

    metadata = ch["field_obj"].metadata
    if metadata.get("auto_preset") is not None:
        # Auto's default is None and the preset comes from the model's function, so only code can change it.
        if raw_override is not None:
            plan.refuse(
                path,
                "An Auto spec group's preset is chosen by the model's function and cannot be updated automatically",
                "auto_preset_group",
                owner_cls,
            )
        return

    was_enabled = default_val is not None
    if raw_override is None:
        if was_enabled:
            _plan_group_toggle(plan, ch, field_stmt, enable=False)
        return

    # What the source gives the group when it is on, and what it should give instead.
    start = default_val if was_enabled else group_start(nested_cls, metadata)
    # What bind= sets is not the group's to change, so it is the same on both sides.
    bound = {target: getattr(start, target) for target in metadata.get("bind") or ()}
    cur_serialized = schema.serialize_default(_on_base(nested_cls, metadata, start, bound))
    cur_preset = str(metadata.get("component_preset") or "").strip()
    new_preset = _picked_preset(component_presets.get(path), cur_preset, is_spec(nested_cls))
    preset_inst = load_preset(nested_cls, new_preset or "base")
    if new_preset == cur_preset:
        raw_override = _filled_in(raw_override, cur_serialized)
    keep_sub = {p.removeprefix(f"{path}.") for p in keep if p.startswith(f"{path}.")}
    new_params_dict: dict[str, Any] = {}
    if not is_spec(nested_cls):  # a spec's values are edited only in the spec
        new_params_dict = _component_params(
            plan, ch, preset_inst, new_preset, component_presets, component_index, raw_override, keep=keep_sub
        )

    preset_inst = dataclasses.replace(preset_inst, **bound)
    new_serialized = schema.serialize_default(_apply_component_preset_to_instance(preset_inst, new_params_dict))

    cur_params_leaves = _leaf_paths(schema.serialize_default(metadata.get("group_params") or {}))
    new_params_leaves = _leaf_paths(schema.serialize_default(new_params_dict))
    kept_changes = [
        (sub_path, new_params_leaves[sub_path])
        for sub_path in sorted(keep_sub)
        if sub_path in new_params_leaves and sub_path not in cur_params_leaves
    ]

    if cur_preset == new_preset and _values_equal(cur_serialized, new_serialized) and not kept_changes:
        if not was_enabled:
            _plan_group_toggle(plan, ch, field_stmt, enable=True)
        return

    has_enabled_kw = any(kw.arg == "enabled" for kw in call_node.keywords)
    new_call_src = _rewrite_group_call_source(
        call_node,
        plan.src,
        plan.src.indent_of(field_stmt.lineno),
        include_enabled=True if has_enabled_kw else None,
        preset_key=new_preset,
        params_dict=new_params_dict,
    )
    if new_call_src is None:
        plan.refuse(path, "uses a non-standard group() call", "non_literal_expression", owner_cls)
        return

    plan.edit(span, new_call_src)
    # One call is rewritten, but the preview lists each value that changes within it.
    call_line = call_node.lineno
    if not was_enabled:
        plan.enabled_change(path, call_line, False, True)
    if cur_preset != new_preset:
        plan.change(
            f"{path} (preset)",
            call_line,
            cur_preset or "base",
            new_preset or "base",
            json.dumps(cur_preset, ensure_ascii=False) if cur_preset else "base",
            json.dumps(new_preset, ensure_ascii=False) if new_preset else "base",
        )
    # A group that was off had no values on screen to compare with, so another preset says it all.
    before = cur_serialized
    if not was_enabled and cur_preset != new_preset:
        before = schema.serialize_default(preset_inst)
    leaf_diffs = _collect_leaf_diffs(before, new_serialized, "")
    diffed_paths = {sub_path for sub_path, _, _ in leaf_diffs}
    for sub_path, old_v, new_v in leaf_diffs:
        plan.change(
            f"{path}.{sub_path}",
            call_line,
            old_v,
            new_v,
            source_edit.format_python_literal(old_v),
            source_edit.format_python_literal(new_v),
        )
    for sub_path, new_v in kept_changes:
        if sub_path not in diffed_paths:
            lit = source_edit.format_python_literal(new_v)
            plan.change(f"{path}.{sub_path}", call_line, new_v, new_v, lit, lit)


def _on_base(cls: type, metadata: Mapping[str, Any], start: Any, bound: dict[str, Any]) -> Any:
    """`start`, or for a plain `group(Component)` what the app shows: the component's Base, with its variables.

    Python gives such a group the numbers in the component's source, which its variables may have left behind.
    """
    if metadata.get("component_preset") or metadata.get("group_params"):
        return start
    if not _values_equal(start, dataclasses.replace(cls(), **bound)):
        return start  # the params= of a group around this one
    return dataclasses.replace(load_preset(cls, "base"), **bound)


def _filled_in(values: Mapping[str, Any], current: Mapping[str, Any]) -> dict[str, Any]:
    """`values`, which may be only what changes, with the rest as it is in `current`."""
    return {
        **current,
        **{
            name: _filled_in(value, current[name])
            if isinstance(value, Mapping) and isinstance(current.get(name), Mapping)
            else value
            for name, value in values.items()
        },
    }


def _picked_preset(picked: Any, declared: str, nested_is_spec: bool) -> str:
    """The preset key to write for a group, "" for Base: the user's pick, else the one it declares."""
    key = str(picked or "").strip() or declared
    if key == "base":
        return declared if nested_is_spec else ""  # a spec has no Base to go to
    return key


def _component_params(
    plan: DefaultsPlan,
    ch: dict[str, Any],
    preset_inst: Any,
    preset_key: str,
    component_presets: dict[str, Any],
    component_index: dict[Path, dict[str, Any]] | None,
    raw_override: dict[str, Any],
    *,
    keep: Collection[str] = (),
) -> dict[str, Any]:
    """The `params=` that turns the component's preset into the UI's values, refusing what it cannot say."""
    path, nested_cls, metadata = ch["path"], ch["nested_cls"], ch["field_obj"].metadata
    written = metadata.get("group_params") or {}
    is_same_preset = preset_key == str(metadata.get("component_preset") or "").strip()
    hidden = schema.hidden_child_names(
        nested_cls, metadata, schema.resolve_component_link(nested_cls, plan.py_path, component_index)
    )
    chosen = {p.removeprefix(f"{path}."): key for p, key in component_presets.items() if p.startswith(f"{path}.")}
    sparse, refused = _collect_sparse_component_overrides(
        nested_cls,
        raw_override,
        preset_inst,
        skip_fields=hidden,
        repicked={
            p
            for p, key in preset_picks(nested_cls, preset_key or "base").items()
            if str(chosen.get(p) or "").strip() not in ("", key)
        },
        written=written,
        linked=preset_links(nested_cls, preset_key or "base") if is_same_preset and written else (),
        keep=keep,
    )
    for item in refused:
        plan.refuse(f"{path}.{item['path']}", item["reason"], item["reason_code"], item["owner_class"])
    # The author's pins on hidden fields are not on screen, and stay.
    pinned = {name: schema.serialize_default(value) for name, value in written.items() if name in hidden}
    return {**pinned, **sparse}


_NO_PARAMS_CLASS = "Model does not define a Params @dataclass; defaults cannot be updated automatically."


def apply_to_file(
    py_path: Path,
    rel_path: str,
    params_cls: type | None,
    library_root: Path | None,
    params_dict: dict[str, Any],
    *,
    dry_run: bool,
    expected_sha256: str,
    component_presets: dict[str, Any] | None,
    component_index: dict[Path, dict[str, Any]] | None = None,
    keep: Collection[str] | None = None,
) -> tuple[dict[str, Any], bool]:
    """Preview, or write, the UI's current values as the model's defaults.

    A dry run returns the preview: what would change and what cannot be changed
    automatically, plus the file's sha256. Applying requires that sha256 back, so an edit
    made to the file after the preview is never overwritten. Returns (response, written).
    """
    if params_cls is None:
        return {"ok": False, "error": _NO_PARAMS_CLASS}, False

    src = source_edit.SourceFile.read(py_path)
    plan = plan_field_defaults(
        src,
        py_path,
        params_cls,
        params_dict if isinstance(params_dict, dict) else {},
        library_root=library_root,
        component_presets=component_presets if isinstance(component_presets, dict) else None,
        component_index=component_index,
        keep=keep,
    )
    changes = plan.changes

    base_resp: dict[str, Any] = {
        "ok": True,
        "file": str(py_path),
        "rel_path": rel_path,
        "sha256": src.sha256,
        "changes": changes,
        "unsupported": plan.unsupported,
    }

    def fail(error: str) -> tuple[dict[str, Any], bool]:
        return {**base_resp, "ok": False, "error": error}, False

    if dry_run:
        return base_resp, False

    if not changes and plan.unsupported:
        return fail("None of the changed fields can be updated in this model file; no changes were written.")

    expected_clean = expected_sha256.strip()
    if not expected_clean:
        raise errors.HttpError(
            400,
            "expected_sha256 is required when dry_run=false",
            extra={k: v for k, v in base_resp.items() if k != "ok"},
        )
    if expected_clean != src.sha256:
        return fail("File changed on disk since preview; please preview again before applying.")

    if not plan.spans:
        return {**base_resp, "updated": 0}, False

    try:
        new_bytes = source_edit.apply_spans(src, plan.spans, str(py_path))
    except source_edit.EditRejected as exc:
        return fail(str(exc))
    try:
        source_edit.atomic_write_bytes(py_path, new_bytes)
    except Exception as exc:
        return fail(f"Failed to write updated file: {exc}")

    # A same-second, same-size edit can look unchanged to the bytecode cache; drop it.
    try:
        Path(importlib.util.cache_from_source(str(py_path))).unlink(missing_ok=True)
    except Exception:
        pass

    return {
        **base_resp,
        "sha256": hashlib.sha256(new_bytes).hexdigest(),
        "updated": len(changes),
    }, True
