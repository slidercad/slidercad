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
from pathlib import Path
from typing import Any

from slidercad.params import build_spec_instance, is_spec, spec_preset_params

from . import base_preset, coercion, errors, presets, schema, source_edit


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
    preset_key: str,
    params_dict: dict[str, Any],
) -> str | None:
    """Rebuild a `group(...)` call preserving callee, factory, and non-managed kwargs."""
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
        if kw.arg in ("preset", "params"):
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
                base_nested = cur_val if dataclasses.is_dataclass(cur_val) else nested_cls()
                updates[f.name] = _apply_component_preset_to_instance(base_nested, raw_val)
        else:
            updates[f.name] = coercion.coerce_value(raw_val, target_type, cur_val)
    return dataclasses.replace(instance, **updates) if updates else instance


def _preset_base_instance(nested_cls: type, preset_key: str) -> Any:
    """The instance a group starts from: its component's preset layered on the component's defaults.

    A spec has no defaults and no Base, so it is built from its preset alone.
    """
    if is_spec(nested_cls):
        return build_spec_instance(nested_cls, spec_preset_params(nested_cls, preset_key))
    return _apply_component_preset_to_instance(
        nested_cls(), presets.load_component_preset_params(nested_cls, preset_key)
    )


def _collect_sparse_component_overrides(
    cls: type,
    raw_override: dict[str, Any],
    base_instance: Any,
    prefix: str = "",
    *,
    skip_fields: set[str] | None = None,
) -> tuple[dict[str, Any], list[dict[str, Any]]]:
    """Return (sparse_dict, unsupported_items) comparing raw_override against base_instance."""
    hints = schema.safe_get_type_hints(cls)
    sparse: dict[str, Any] = {}
    unsupported: list[dict[str, Any]] = []

    for f in dataclasses.fields(cls):
        if skip_fields and f.name in skip_fields:
            continue
        if f.name not in raw_override:
            continue
        field_path = f"{prefix}.{f.name}" if prefix else f.name
        target_type = hints.get(f.name, f.type)
        unwrapped, _ = schema.unwrap_optional(target_type)
        base_val = getattr(base_instance, f.name)
        val_override = raw_override[f.name]

        if dataclasses.is_dataclass(unwrapped) or dataclasses.is_dataclass(base_val):
            nested_cls = unwrapped if dataclasses.is_dataclass(unwrapped) else type(base_val)
            if (base_val is None) != (val_override is None):
                if val_override is None:
                    sparse[f.name] = None
                elif isinstance(val_override, dict):
                    nested_sparse, nested_unsup = _collect_sparse_component_overrides(
                        nested_cls, val_override, nested_cls(), prefix=field_path
                    )
                    sparse[f.name] = nested_sparse
                    unsupported.extend(nested_unsup)
            elif isinstance(val_override, dict):
                nested_base = base_val if dataclasses.is_dataclass(base_val) else nested_cls()
                nested_sparse, nested_unsup = _collect_sparse_component_overrides(
                    nested_cls, val_override, nested_base, prefix=field_path
                )
                if nested_sparse:
                    sparse[f.name] = nested_sparse
                unsupported.extend(nested_unsup)
            continue

        coerced = coercion.coerce_value(val_override, target_type, base_val)
        if not _values_equal(coerced, base_val):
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
) -> list[dict[str, Any]]:
    """Return leaf parameter changes comparing overrides against canonical dataclass defaults."""
    hints = schema.safe_get_type_hints(cls)

    default_instance = cls()
    changes: list[dict[str, Any]] = []

    for f in dataclasses.fields(cls):
        if f.name not in overrides:
            continue
        field_path = f"{prefix}.{f.name}" if prefix else f.name
        target_type = hints.get(f.name, f.type)
        unwrapped, is_nullable = schema.unwrap_optional(target_type)
        default_val = getattr(default_instance, f.name)
        raw_override = overrides[f.name]

        if dataclasses.is_dataclass(unwrapped) or dataclasses.is_dataclass(default_val):
            nested_cls = unwrapped if dataclasses.is_dataclass(unwrapped) else type(default_val)
            if resolved_py is not None and not _cls_is_in_file(nested_cls, resolved_py):
                changes.append(
                    {
                        "path": field_path,
                        "owner_cls": cls,
                        "field_name": f.name,
                        "field_obj": f,
                        "nested_cls": nested_cls,
                        "default_val": default_val,
                        "raw_override": raw_override,
                        "is_nullable": is_nullable,
                        "external_group": True,
                    }
                )
                continue
            if (default_val is None) != (raw_override is None):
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
                }
            )

    return changes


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
) -> DefaultsPlan:
    """Plan the edits that make `overrides` (the UI's current values) the model's defaults.

    Each changed field is one of three kinds, planned by its own function: a plain default
    literal, an optional group switched on or off, or a component group (a dataclass from
    another file, written as a group(...) call with a preset and sparse params).
    """
    plan = DefaultsPlan(src, py_path, library_root)
    for ch in _collect_default_changes(params_cls, overrides, resolved_py=plan.py_path):
        path = ch["path"]
        owner_cls = ch["owner_cls"]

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
            _plan_component_group(plan, ch, field_stmt, component_presets or {}, component_index)
        elif ch.get("nullable_group_toggle"):
            _plan_group_toggle(plan, ch, field_stmt)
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


def _plan_group_toggle(plan: DefaultsPlan, ch: dict[str, Any], field_stmt: ast.AnnAssign) -> None:
    """Switch an optional group(...) on or off by default, through its enabled= argument."""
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
    old_enabled = ch["old_value"] is not None
    target_enabled = ch["new_value"] is not None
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
        plan.edit(span, "True" if target_enabled else "False")
        plan.enabled_change(path, enabled_kw.value.lineno or field_stmt.lineno, old_enabled, target_enabled)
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
        include_enabled=target_enabled,
        preset_key="",
        params_dict={},
    )
    if new_call_src is None:
        plan.refuse(path, "uses a non-standard group() call", "non_literal_expression", owner_cls)
        return
    plan.edit(span, new_call_src)
    plan.enabled_change(path, call_node.lineno or field_stmt.lineno, old_enabled, target_enabled)


def _plan_component_group(
    plan: DefaultsPlan,
    ch: dict[str, Any],
    field_stmt: ast.AnnAssign,
    component_presets: dict[str, Any],
    component_index: dict[Path, dict[str, Any]] | None = None,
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
            for leaf in _collect_default_changes(nested_cls, raw_override, prefix=path, resolved_py=None):
                plan.refuse_external(leaf["path"], leaf["owner_cls"])
        return

    call_node = field_stmt.value
    assert isinstance(call_node, ast.Call)
    span = plan.src.span(call_node)
    if span is None:
        plan.refuse(path, "source span unavailable", "source_span_unavailable", owner_cls)
        return

    cur_enabled = default_val is not None
    cur_preset = str(ch["field_obj"].metadata.get("component_preset") or "").strip() if cur_enabled else ""
    cur_serialized = schema.serialize_default(default_val) if cur_enabled else None

    new_enabled = raw_override is not None
    req_preset = str(component_presets.get(path, "") or "").strip()
    new_preset = "" if (not new_enabled or req_preset in ("", "base")) else req_preset

    if new_enabled:
        if is_spec(nested_cls) and not new_preset:
            # A spec has no Base to fall back to: an unchanged selection keeps the group's own preset.
            new_preset = cur_preset
        preset_base_inst = _preset_base_instance(nested_cls, new_preset)
        raw_dict = raw_override if isinstance(raw_override, dict) else {}
        field_meta = ch["field_obj"].metadata
        if "hidden_fields" in field_meta:
            hidden_fields = set(field_meta.get("hidden_fields") or ())
        else:
            comp_link = schema.resolve_component_link(nested_cls, plan.py_path, component_index)
            if comp_link is not None and comp_link[2] == "spec":
                hidden_fields = {f.name for f in dataclasses.fields(nested_cls)}
            else:
                hidden_fields = set()
        new_params_dict, comp_unsup = _collect_sparse_component_overrides(
            nested_cls,
            raw_dict,
            preset_base_inst,
            skip_fields=hidden_fields or None,
        )
        if hidden_fields:
            preserved_hidden: dict[str, Any] = {}
            raw_group_params = field_meta.get("group_params")
            if isinstance(raw_group_params, dict):
                for k, v in raw_group_params.items():
                    if k in hidden_fields:
                        preserved_hidden[k] = schema.serialize_default(v)
            elif cur_enabled and cur_preset == new_preset:
                cur_default_dict = schema.serialize_default(default_val)
                if isinstance(cur_default_dict, dict):
                    hidden_only = {k: v for k, v in cur_default_dict.items() if k in hidden_fields}
                    if hidden_only:
                        preserved_hidden, _ = _collect_sparse_component_overrides(
                            nested_cls,
                            hidden_only,
                            preset_base_inst,
                        )
            if preserved_hidden:
                merged = dict(preserved_hidden)
                merged.update(new_params_dict)
                new_params_dict = merged
        for u in comp_unsup:
            plan.refuse(f"{path}.{u['path']}", u["reason"], u["reason_code"], u["owner_class"])
        new_inst = _apply_component_preset_to_instance(preset_base_inst, new_params_dict)
        new_serialized = schema.serialize_default(new_inst)
    else:
        preset_base_inst = None
        new_params_dict = {}
        new_serialized = None

    if not cur_enabled and not new_enabled:
        return
    if cur_enabled and new_enabled and cur_preset == new_preset and _values_equal(cur_serialized, new_serialized):
        return

    has_enabled_kw = any(kw.arg == "enabled" for kw in call_node.keywords)
    include_enabled: bool | None = False if not new_enabled else (True if has_enabled_kw else None)
    new_call_src = _rewrite_group_call_source(
        call_node,
        plan.src,
        plan.src.indent_of(field_stmt.lineno),
        include_enabled=include_enabled,
        preset_key=new_preset,
        params_dict=new_params_dict,
    )
    if new_call_src is None:
        plan.refuse(path, "uses a non-standard group() call", "non_literal_expression", owner_cls)
        return

    plan.edit(span, new_call_src)
    # One call is rewritten, but the preview lists each value that changes within it.
    call_line = call_node.lineno or field_stmt.lineno
    if cur_enabled != new_enabled:
        plan.enabled_change(path, call_line, cur_enabled, new_enabled)
    if cur_preset != new_preset and (new_enabled or cur_preset != ""):
        plan.change(
            f"{path} (preset)",
            call_line,
            cur_preset or "base",
            new_preset or "base",
            json.dumps(cur_preset, ensure_ascii=False) if cur_preset else "base",
            json.dumps(new_preset, ensure_ascii=False) if new_preset else "base",
        )
    if not (new_enabled and isinstance(new_serialized, dict)):
        return
    if cur_enabled and isinstance(cur_serialized, dict):
        before = cur_serialized
    elif not cur_enabled and new_params_dict and preset_base_inst is not None:
        before = schema.serialize_default(preset_base_inst)
        if not isinstance(before, dict):
            return
    else:
        return
    for sub_path, old_v, new_v in _collect_leaf_diffs(before, new_serialized, ""):
        plan.change(
            f"{path}.{sub_path}",
            call_line,
            old_v,
            new_v,
            source_edit.format_python_literal(old_v),
            source_edit.format_python_literal(new_v),
        )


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
    new_base_preset: dict[str, Any] | None,
    component_presets: dict[str, Any] | None,
    component_index: dict[Path, dict[str, Any]] | None = None,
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
    )
    bp_info, bp_change, bp_spans, bp_error = base_preset.plan_base_preset_updates(
        src, py_path, params_cls, library_root, new_base_preset
    )
    changes = plan.changes

    base_resp: dict[str, Any] = {
        "ok": True,
        "file": str(py_path),
        "rel_path": rel_path,
        "sha256": src.sha256,
        "changes": changes,
        "unsupported": plan.unsupported,
        "base_preset": bp_info,
    }
    if bp_change is not None:
        base_resp["base_preset_change"] = bp_change

    def fail(error: str) -> tuple[dict[str, Any], bool]:
        return {**base_resp, "ok": False, "error": error}, False

    if bp_error is not None and not changes:
        return fail(bp_error)
    if dry_run:
        return base_resp, False

    if not changes and bp_change is None and plan.unsupported:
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

    all_spans = [*plan.spans, *bp_spans]
    if not all_spans:
        return {**base_resp, "updated": 0, "base_preset_updated": False}, False

    try:
        new_bytes = source_edit.apply_spans(src, all_spans, str(py_path))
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

    updated_dp_info = dict(bp_info)
    if bp_change is not None:
        updated_dp_info = {
            "label": bp_change["new_label"],
            "description": bp_change["new_description"],
            "can_edit": True,
        }
    return {
        **base_resp,
        "sha256": hashlib.sha256(new_bytes).hexdigest(),
        "updated": len(changes),
        "base_preset": updated_dp_info,
        "base_preset_updated": bp_change is not None,
    }, True
