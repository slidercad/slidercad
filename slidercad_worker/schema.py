"""Turn a model's Params dataclass (or entrypoint signature) into the UI schema."""

from __future__ import annotations

import dataclasses
import enum
import inspect
import sys
import types
from pathlib import Path
from typing import Any, ForwardRef, Literal, Union, get_args, get_origin, get_type_hints

from slidercad.params import is_spec

from . import discovery

try:
    import annotationlib as _annotationlib
except ImportError:  # Python < 3.14
    _annotationlib = None  # type: ignore[assignment]


def is_union_type(tp: Any) -> bool:
    origin = get_origin(tp)
    union_type = getattr(types, "UnionType", None)
    return origin is Union or (union_type is not None and origin is union_type)


def unwrap_optional(tp: Any) -> tuple[Any, bool]:
    """Split `X | None` (or Optional[X]) into (X, True); any other type comes back as (tp, False)."""
    if is_union_type(tp):
        args = get_args(tp)
        non_none = [a for a in args if a is not type(None)]
        has_none = len(non_none) < len(args)
        if has_none:
            if len(non_none) == 1:
                return non_none[0], True
            if len(non_none) > 1:
                return Union[tuple(non_none)], True  # noqa: UP007 -- built from a runtime tuple
    return tp, False


def _evaluate_annotation(
    ann: Any,
    globalns: dict[str, Any],
    localns: dict[str, Any] | None = None,
) -> Any:
    if isinstance(ann, str):
        return eval(ann, globalns, localns if localns is not None else globalns)
    if hasattr(ann, "evaluate"):
        return ann.evaluate(globals=globalns, locals=localns)
    if isinstance(ann, ForwardRef):
        return ann._evaluate(globalns, localns, recursive_guard=frozenset())
    return ann


def _get_raw_annotations(obj: Any) -> dict[str, Any]:
    if _annotationlib is not None:
        try:
            return dict(inspect.get_annotations(obj, format=_annotationlib.Format.FORWARDREF))
        except Exception:
            pass
    try:
        return dict(inspect.get_annotations(obj))
    except Exception:
        return {}


def safe_get_type_hints(obj: Any) -> dict[str, Any]:
    """Resolve type hints per-field so one unresolvable forward-ref never drops sibling hints."""
    try:
        return get_type_hints(obj)
    except Exception:
        pass

    hints: dict[str, Any] = {}
    if inspect.isclass(obj):
        for base in reversed(obj.__mro__):
            if base is object:
                continue
            mod = sys.modules.get(getattr(base, "__module__", ""))
            base_globals = vars(mod) if mod is not None else {}
            raw_anns = _get_raw_annotations(base)
            for name, ann in raw_anns.items():
                try:
                    hints[name] = _evaluate_annotation(ann, base_globals)
                except Exception:
                    try:
                        hints[name] = _evaluate_annotation(ann, base_globals, dict(vars(base)))
                    except Exception:
                        continue
        return hints

    func_globals = getattr(obj, "__globals__", None)
    if func_globals is None:
        mod = sys.modules.get(getattr(obj, "__module__", ""))
        func_globals = vars(mod) if mod is not None else {}
    raw_anns = _get_raw_annotations(obj)
    for name, ann in raw_anns.items():
        try:
            hints[name] = _evaluate_annotation(ann, func_globals)
        except Exception:
            continue
    return hints


def serialize_default(val: Any) -> Any:
    """A default value as JSON for the UI: Enums by value, dataclasses as dicts, tuples as lists."""
    if isinstance(val, enum.Enum):
        return val.value
    if dataclasses.is_dataclass(val):
        return {f.name: serialize_default(getattr(val, f.name)) for f in dataclasses.fields(val)}
    if isinstance(val, (list, tuple)):
        return [serialize_default(v) for v in val]
    if isinstance(val, dict):
        return {str(k): serialize_default(v) for k, v in val.items()}
    return val


def _infer_numeric_bounds(name: str, default: float, is_int: bool) -> dict[str, Any]:
    """Provide sensible UI step values for numeric inputs."""
    step: float | int = 1 if is_int else 0.1
    if not is_int and isinstance(default, (int, float)):
        if abs(default) >= 10:
            step = 0.5
        elif abs(default) < 1 and default != 0:
            step = 0.05
    return {"step": step}


def resolve_component_link(
    nested_cls: type,
    current_py_path: Path | None,
    component_index: dict[Path, dict[str, Any]] | None,
) -> tuple[str, str, str] | None:
    """Return (component_id, component_name, component_role) if `nested_cls` is another discovered parametric model/component/spec."""
    if not component_index:
        return None
    try:
        cls_file = inspect.getsourcefile(nested_cls)
    except Exception:
        return None
    if not cls_file:
        return None
    try:
        resolved = Path(cls_file).resolve()
    except OSError:
        return None
    if current_py_path is not None and resolved == current_py_path:
        return None
    target = component_index.get(resolved)
    if target is None:
        return None
    target_cls_name = str(target.get("params_class") or "").strip()
    if target_cls_name and nested_cls.__name__ != target_cls_name:
        return None
    return str(target["id"]), str(target["name"]), str(target.get("role") or "model")


def _introspect_list_item(
    elem_type: Any,
    sample_val: Any,
    meta: dict[str, Any],
    *,
    current_py_path: Path | None = None,
    component_index: dict[Path, dict[str, Any]] | None = None,
) -> dict[str, Any] | None:
    """Build a ParamField schema describing a single element of a list parameter."""
    elem_unwrapped, elem_nullable = unwrap_optional(elem_type)
    if (elem_unwrapped is Any or elem_unwrapped is None) and sample_val is not None:
        elem_unwrapped = type(sample_val)

    explicit_item_label = str(meta.get("item_label") or "").strip()

    if dataclasses.is_dataclass(elem_unwrapped):
        item_fields, item_defaults = introspect_dataclass(
            elem_unwrapped,
            prefix="",
            current_py_path=current_py_path,
            component_index=component_index,
        )
        item_doc = inspect.getdoc(elem_unwrapped) or ""
        item_desc = item_doc.splitlines()[0].strip() if item_doc else ""
        item_label = explicit_item_label or discovery.humanize_class_name(elem_unwrapped.__name__)
        item_schema: dict[str, Any] = {
            "name": "item",
            "path": "",
            "label": item_label,
            "type": "group",
            "default": item_defaults,
            "description": item_desc,
            "children": item_fields,
        }
        if elem_nullable:
            item_schema["nullable"] = True
            item_schema["group_defaults"] = item_defaults
        comp_link = resolve_component_link(elem_unwrapped, current_py_path, component_index)
        if comp_link is not None:
            item_schema["component_id"] = comp_link[0]
            item_schema["component_name"] = comp_link[1]
            item_schema["component_role"] = comp_link[2]
            item_schema.setdefault("group_defaults", item_defaults)
        return item_schema

    item_label = explicit_item_label or "Item"
    unit = str(meta.get("unit") or "").strip()
    origin = get_origin(elem_unwrapped)

    item_info: dict[str, Any] = {
        "name": "item",
        "path": "",
        "label": item_label,
        "description": "",
    }
    if unit:
        item_info["unit"] = unit
    if elem_nullable:
        item_info["nullable"] = True

    if origin is Literal:
        choices = [str(c) for c in get_args(elem_unwrapped)]
        item_info["type"] = "enum"
        item_info["choices"] = choices
        item_info["default"] = None if elem_nullable else (choices[0] if choices else "")
        return item_info
    if inspect.isclass(elem_unwrapped) and issubclass(elem_unwrapped, enum.Enum):
        choices = [str(m.value) for m in elem_unwrapped]
        item_info["type"] = "enum"
        item_info["choices"] = choices
        item_info["default"] = None if elem_nullable else (choices[0] if choices else "")
        return item_info
    if elem_unwrapped is bool:
        item_info["type"] = "bool"
        item_info["default"] = None if elem_nullable else False
        return item_info
    if elem_unwrapped is int:
        item_info["type"] = "int"
        default_int = int(meta["min"]) if "min" in meta else 0
        item_info["default"] = None if elem_nullable else default_int
        item_info["step"] = meta.get("step", 1)
        if "min" in meta:
            item_info["min"] = meta["min"]
        if "max" in meta:
            item_info["max"] = meta["max"]
        return item_info
    if elem_unwrapped is float:
        item_info["type"] = "float"
        default_float = float(meta["min"]) if "min" in meta else 0.0
        item_info["default"] = None if elem_nullable else default_float
        item_info["step"] = meta.get("step", 0.5)
        if "min" in meta:
            item_info["min"] = meta["min"]
        if "max" in meta:
            item_info["max"] = meta["max"]
        return item_info
    if elem_unwrapped is str:
        item_info["type"] = "str"
        item_info["default"] = None if elem_nullable else ""
        return item_info
    if is_union_type(elem_unwrapped):
        members = get_args(elem_unwrapped)
        if members and all(m in (int, float) for m in members):
            is_float_union = float in members
            item_info["type"] = "float" if is_float_union else "int"
            default_num: int | float = (
                (float(meta["min"]) if is_float_union else int(meta["min"]))
                if "min" in meta
                else (0.0 if is_float_union else 0)
            )
            item_info["default"] = None if elem_nullable else default_num
            item_info["step"] = meta.get("step", 0.5 if is_float_union else 1)
            if "min" in meta:
                item_info["min"] = meta["min"]
            if "max" in meta:
                item_info["max"] = meta["max"]
            return item_info
        if str in members:
            item_info["type"] = "str"
            item_info["default"] = None if elem_nullable else ""
            return item_info

    return None


def _declared_default(f: dataclasses.Field[Any], instance: Any) -> tuple[Any, bool]:
    """(value, has_default) for a dataclass field: from `instance` when there is one, else from the field."""
    if instance is not None:
        return getattr(instance, f.name), True
    if f.default is not dataclasses.MISSING:
        return f.default, True
    if f.default_factory is not dataclasses.MISSING:
        return f.default_factory(), True
    return None, False


def introspect_dataclass(
    cls: type,
    prefix: str = "",
    *,
    instance: Any = None,
    current_py_path: Path | None = None,
    component_index: dict[Path, dict[str, Any]] | None = None,
) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """Introspect a @dataclass into UI schema fields and canonical default dict.

    A spec's fields have no default, so its fields carry no `default` and `defaults` omits them.
    `instance` is the value to read defaults from when `cls()` cannot be built, such as the spec
    preset a model's group was designed around. No other dataclass may leave a field without one.
    """
    hints = safe_get_type_hints(cls)

    spec = is_spec(cls)
    if instance is None:
        try:
            instance = cls()
        except TypeError:
            if not spec:
                missing = [f.name for f in dataclasses.fields(cls) if _declared_default(f, None)[1] is False]
                raise ValueError(
                    f"{cls.__name__} has no default for field '{missing[0] if missing else '?'}': "
                    "only a spec's fields may omit one"
                ) from None
    fields_schema: list[dict[str, Any]] = []
    defaults: dict[str, Any] = {}

    for f in dataclasses.fields(cls):
        if f.name.startswith("_"):
            continue

        raw_type = hints.get(f.name, f.type)
        unwrapped, is_nullable = unwrap_optional(raw_type)
        default_val, has_default = _declared_default(f, instance)
        serialized_default = serialize_default(default_val)
        if has_default:
            defaults[f.name] = serialized_default

        field_path = f"{prefix}.{f.name}" if prefix else f.name
        meta = dict(f.metadata) if f.metadata else {}
        desc = str(meta.get("description") or "").strip()
        label = str(meta.get("label") or "").strip() or discovery.humanize_name(f.name)
        unit = str(meta.get("unit") or "").strip()

        # Nested dataclass -> explicit collapsible section (toggleable if nullable or has `enabled: bool`)
        if dataclasses.is_dataclass(unwrapped) or dataclasses.is_dataclass(default_val):
            nested_cls = unwrapped if dataclasses.is_dataclass(unwrapped) else type(default_val)
            nested_fields, nested_defaults = introspect_dataclass(
                nested_cls,
                prefix=field_path,
                instance=default_val if is_spec(nested_cls) and isinstance(default_val, nested_cls) else None,
                current_py_path=current_py_path,
                component_index=component_index,
            )
            comp_link = resolve_component_link(nested_cls, current_py_path, component_index)
            effective_hidden: set[str] = set()
            if "hidden_fields" in meta:
                effective_hidden = set(meta.get("hidden_fields") or ())
                if effective_hidden:
                    for child_field in nested_fields:
                        if child_field.get("name") in effective_hidden:
                            child_field["hidden"] = True
            elif comp_link is not None and comp_link[2] == "spec":
                for child_field in nested_fields:
                    child_field["hidden"] = True
                    child_name = child_field.get("name")
                    if isinstance(child_name, str):
                        effective_hidden.add(child_name)
            if is_nullable and default_val is None:
                group_default_val: Any = None
            elif dataclasses.is_dataclass(default_val):
                group_default_val = serialize_default(default_val)
            else:
                group_default_val = nested_defaults
            if has_default:
                defaults[f.name] = group_default_val
            if not desc:
                nested_doc = inspect.getdoc(nested_cls) or ""
                desc = nested_doc.splitlines()[0].strip() if nested_doc else ""
            group_info: dict[str, Any] = {
                "name": f.name,
                "path": field_path,
                "label": label,
                "type": "group",
                "default": group_default_val,
                "description": desc,
                "children": nested_fields,
            }
            if not has_default:
                del group_info["default"]
            if is_nullable:
                group_info["nullable"] = True
                group_info["group_defaults"] = nested_defaults
            if comp_link is not None:
                group_info["component_id"] = comp_link[0]
                group_info["component_name"] = comp_link[1]
                group_info["component_role"] = comp_link[2]
                group_info.setdefault("group_defaults", nested_defaults)
            raw_group_params = meta.get("group_params")
            if isinstance(raw_group_params, dict) and effective_hidden:
                pinned = {k: v for k, v in raw_group_params.items() if k in effective_hidden}
                if pinned:
                    group_info["pinned_params"] = serialize_default(pinned)
            comp_preset = str(meta.get("component_preset") or "").strip()
            if comp_preset and comp_preset != "base" and not (is_nullable and default_val is None):
                group_info["component_preset"] = comp_preset
            if "when" in meta and isinstance(meta["when"], dict):
                group_info["when"] = meta["when"]
            if meta.get("bind"):
                group_info["bind"] = dict(meta["bind"])
            fields_schema.append(group_info)
            continue

        origin = get_origin(unwrapped)
        field_info: dict[str, Any] = {
            "name": f.name,
            "path": field_path,
            "label": label,
            "default": serialized_default,
            "description": desc,
        }
        if unit:
            field_info["unit"] = unit
        if is_nullable:
            field_info["nullable"] = True
        if "when" in meta and isinstance(meta["when"], dict):
            field_info["when"] = meta["when"]

        if origin is list or unwrapped is list:
            elem_args = get_args(unwrapped)
            elem_type = elem_args[0] if elem_args else Any
            sample_val = default_val[0] if isinstance(default_val, list) and len(default_val) > 0 else None
            item_schema = _introspect_list_item(
                elem_type,
                sample_val,
                meta,
                current_py_path=current_py_path,
                component_index=component_index,
            )
            if item_schema is not None:
                field_info["type"] = "list"
                field_info["item"] = item_schema
                field_info["default"] = (
                    None
                    if (is_nullable and serialized_default is None)
                    else (serialized_default if isinstance(serialized_default, list) else [])
                )
                if not has_default:
                    field_info.pop("default", None)
                fields_schema.append(field_info)
                continue

        if origin is Literal:
            choices = list(get_args(unwrapped))
            field_info["type"] = "enum"
            field_info["choices"] = [str(c) for c in choices]
            field_info["default"] = None if (is_nullable and serialized_default is None) else str(serialized_default)
        elif inspect.isclass(unwrapped) and issubclass(unwrapped, enum.Enum):
            field_info["type"] = "enum"
            field_info["choices"] = [str(m.value) for m in unwrapped]
            field_info["default"] = None if (is_nullable and serialized_default is None) else str(serialized_default)
        elif unwrapped is bool or isinstance(default_val, bool):
            field_info["type"] = "bool"
        elif unwrapped is int or (isinstance(default_val, int) and not isinstance(default_val, bool)):
            field_info["type"] = "int"
            num_default = int(default_val) if default_val is not None else 0
            bounds = _infer_numeric_bounds(f.name, num_default, is_int=True)
            field_info["step"] = meta.get("step", bounds["step"])
            if "min" in meta:
                field_info["min"] = meta["min"]
            if "max" in meta:
                field_info["max"] = meta["max"]
        elif unwrapped is float or isinstance(default_val, float):
            field_info["type"] = "float"
            num_default = float(default_val) if default_val is not None else 0.0
            bounds = _infer_numeric_bounds(f.name, num_default, is_int=False)
            field_info["step"] = meta.get("step", bounds["step"])
            if "min" in meta:
                field_info["min"] = meta["min"]
            if "max" in meta:
                field_info["max"] = meta["max"]
        elif is_union_type(unwrapped) and all(m in (int, float) for m in get_args(unwrapped)):
            members = get_args(unwrapped)
            is_float_union = float in members
            field_info["type"] = "float" if is_float_union else "int"
            num_default = (
                (float(default_val) if is_float_union else int(default_val))
                if default_val is not None
                else (0.0 if is_float_union else 0)
            )
            bounds = _infer_numeric_bounds(f.name, num_default, is_int=not is_float_union)
            field_info["step"] = meta.get("step", bounds["step"])
            if "min" in meta:
                field_info["min"] = meta["min"]
            if "max" in meta:
                field_info["max"] = meta["max"]
        else:
            field_info["type"] = "str"
            field_info["default"] = (
                None
                if (is_nullable and serialized_default is None)
                else ("" if serialized_default is None else str(serialized_default))
            )

        if not has_default:
            field_info.pop("default", None)
        fields_schema.append(field_info)

    return fields_schema, defaults


def introspect_function_signature(func: Any) -> tuple[list[dict[str, Any]], dict[str, Any]]:
    """Fallback introspection for scripts with build(a: float = 10.0, ...) functions."""
    sig = inspect.signature(func)
    hints = safe_get_type_hints(func)

    fields_schema: list[dict[str, Any]] = []
    defaults: dict[str, Any] = {}

    for param_name, param in sig.parameters.items():
        if param.kind in (inspect.Parameter.VAR_POSITIONAL, inspect.Parameter.VAR_KEYWORD):
            continue
        default_val = None if param.default is inspect.Parameter.empty else param.default
        raw_type = hints.get(param_name, param.annotation)
        if raw_type is not inspect.Parameter.empty:
            unwrapped, is_nullable = unwrap_optional(raw_type)
        else:
            unwrapped, is_nullable = type(default_val), default_val is None

        serialized_default = serialize_default(default_val)
        defaults[param_name] = serialized_default

        field_info: dict[str, Any] = {
            "name": param_name,
            "path": param_name,
            "label": discovery.humanize_name(param_name),
            "default": serialized_default,
            "description": "",
        }
        if is_nullable:
            field_info["nullable"] = True

        origin = get_origin(unwrapped)
        if origin is Literal:
            field_info["type"] = "enum"
            field_info["choices"] = [str(c) for c in get_args(unwrapped)]
        elif inspect.isclass(unwrapped) and issubclass(unwrapped, enum.Enum):
            field_info["type"] = "enum"
            field_info["choices"] = [str(m.value) for m in unwrapped]
        elif unwrapped is bool or isinstance(default_val, bool):
            field_info["type"] = "bool"
            field_info["default"] = (
                None
                if (is_nullable and default_val is None)
                else (bool(default_val) if default_val is not None else False)
            )
        elif unwrapped is int or (isinstance(default_val, int) and not isinstance(default_val, bool)):
            field_info["type"] = "int"
            field_info["step"] = 1
            field_info["default"] = (
                None if (is_nullable and default_val is None) else (int(default_val) if default_val is not None else 0)
            )
        elif unwrapped is float or isinstance(default_val, float):
            field_info["type"] = "float"
            field_info["step"] = 0.5
            field_info["default"] = (
                None
                if (is_nullable and default_val is None)
                else (float(default_val) if default_val is not None else 0.0)
            )
        elif is_union_type(unwrapped) and all(m in (int, float) for m in get_args(unwrapped)):
            is_float_union = float in get_args(unwrapped)
            field_info["type"] = "float" if is_float_union else "int"
            field_info["step"] = 0.5 if is_float_union else 1
            field_info["default"] = (
                None
                if (is_nullable and default_val is None)
                else (
                    (float(default_val) if is_float_union else int(default_val))
                    if default_val is not None
                    else (0.0 if is_float_union else 0)
                )
            )
        else:
            field_info["type"] = "str"
            field_info["default"] = (
                None if (is_nullable and default_val is None) else ("" if default_val is None else str(default_val))
            )

        fields_schema.append(field_info)

    return fields_schema, defaults
