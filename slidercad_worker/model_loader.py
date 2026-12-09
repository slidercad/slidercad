"""Import a model's file and run its code.

A parametric model is imported once and its create_<name>(params) entrypoint called per
build. A plain script (no Params dataclass) does its work at import time; its geometry is
whatever it passes to show() / show_object(), or failing that a top-level variable.

All model code runs inside running(), which turns import failures into messages a model
author can act on (see import_diagnostics) and leaves only the model's own library on
sys.path afterwards.
"""

from __future__ import annotations

import dataclasses
import hashlib
import importlib.util
import inspect
import re
import sys
import types
from collections.abc import Iterator
from contextlib import contextmanager
from pathlib import Path
from typing import Any

from . import cad_warmup, coercion, import_diagnostics, library_isolation, schema, tessellate


@contextmanager
def worker_exec_context() -> Iterator[None]:
    """Mark model execution as inside SliderCAD's worker so register_libraries() no-ops."""
    prev = getattr(sys, "_slidercad_worker", False)
    sys._slidercad_worker = True
    try:
        yield
    finally:
        sys._slidercad_worker = prev


def _is_script_shape(val: Any) -> bool:
    """Return True if val looks like a build123d Shape or builder instance."""
    if val is None or isinstance(val, type) or inspect.ismodule(val) or callable(val):
        return False
    if cad_warmup.HAS_BUILD123D:
        try:
            import build123d as b3d

            b3d_types = tuple(
                t
                for t in (
                    getattr(b3d, "Shape", None),
                    getattr(b3d, "BuildPart", None),
                    getattr(b3d, "BuildSketch", None),
                    getattr(b3d, "BuildLine", None),
                )
                if isinstance(t, type)
            )
            if b3d_types:
                return isinstance(val, b3d_types)
        except Exception:
            pass
    if hasattr(val, "wrapped"):
        return True
    for attr in ("part", "sketch", "line"):
        if hasattr(val, attr) and getattr(val, attr) is not None:
            return True
    return False


def _collect_ref_ids(ref_captured: Any) -> set[int]:
    """Collect object identity IDs for all shapes passed to show_reference()."""
    ref_ids: set[int] = set()

    def _walk(val: Any) -> None:
        if val is None:
            return
        if isinstance(val, tessellate.CapturedShape):
            val = val.shape
        if isinstance(val, dict):
            for v in val.values():
                _walk(v)
            return
        if isinstance(val, (list, tuple)):
            for sub in val:
                _walk(sub)
            return
        ref_ids.add(id(val))
        unwrapped = tessellate.unwrap_shape(val)
        if unwrapped is not None:
            ref_ids.add(id(unwrapped))

    for item in ref_captured:
        _walk(item)
    return ref_ids


def extract_script_geometry(
    module: Any,
    captured: list[Any],
    ref_captured: list[Any] | tuple[Any, ...] = (),
) -> Any:
    """Extract geometry from captured show()/show_object() calls or top-level module bindings."""
    if captured:
        return captured[0] if len(captured) == 1 else list(captured)

    ref_ids = _collect_ref_ids(ref_captured) if ref_captured else set()

    def _is_excluded(val: Any) -> bool:
        if not ref_ids:
            return False
        if id(val) in ref_ids:
            return True
        unwrapped = tessellate.unwrap_shape(val)
        return unwrapped is not None and id(unwrapped) in ref_ids

    priority_names = ("result", "part", "model", "compound", "assembly", "solid", "sketch", "shape", "obj")
    mod_dict = getattr(module, "__dict__", {})
    for name in priority_names:
        if name in mod_dict and _is_script_shape(mod_dict[name]) and not _is_excluded(mod_dict[name]):
            return mod_dict[name]

    for name, val in reversed(list(mod_dict.items())):
        if name.startswith("_"):
            continue
        if _is_script_shape(val) and not _is_excluded(val):
            return val

    raise ValueError(
        "Script produced no build123d geometry (call show() or assign a Part/Compound/BuildPart to a top-level variable)."
    )


def module_name(model_id: str) -> str:
    """The sys.modules name a model is imported under: unique per model, never importable by name."""
    mod_hash = hashlib.sha1(model_id.encode("utf-8")).hexdigest()[:8]
    return f"{library_isolation.MODEL_MODULE_PREFIX}{re.sub(r'[^a-zA-Z0-9_]', '_', model_id)}_{mod_hash}"


@contextmanager
def running(meta: dict[str, Any], libraries: library_isolation.Libraries) -> Iterator[None]:
    """Run model code from `meta`'s library, explaining any import failure it raises.

    On failure, namespace packages the code left half-imported are dropped so the next attempt
    starts clean. Either way, only the model's own library roots are left on sys.path.
    """
    library_id = meta["library_id"]
    lib = libraries.get(library_id)
    import_roots: list[Path] = list(lib["import_roots"]) if lib else []
    py_path = Path(meta["path"])
    before_modules = set(sys.modules.keys())
    try:
        with worker_exec_context():
            yield
    except ModuleNotFoundError as exc:
        resolved_ns, missing_requires, ambiguous_aliases = libraries.resolve_namespaces(library_id)
        enriched = import_diagnostics.enrich_missing_module(
            exc,
            import_roots,
            py_path,
            missing_requires=missing_requires,
            ambiguous_aliases=ambiguous_aliases,
            resolved_namespaces=resolved_ns,
            library_name=str(lib.get("name", "")) if lib else "",
        )
        import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
        # A moved helper or component is the common cause, so name where it went.
        raise enriched from exc
    except ImportError as exc:
        enriched = import_diagnostics.enrich_import_error(exc, import_roots, py_path)
        import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
        raise enriched from exc
    except Exception:
        import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
        raise
    finally:
        libraries.remove_roots_except(import_roots)


def load(
    model_id: str, meta: dict[str, Any], libraries: library_isolation.Libraries
) -> tuple[Any, tuple[list[Any], list[Any]] | None]:
    """Import a model's file. Returns (module, captured): `captured` is `(printable, reference)`
    for a plain script, and None for a parametric model.

    The caller activates the model's library first.
    """
    py_path = Path(meta["path"])
    cad_warmup.wait()
    mod_name = module_name(model_id)
    spec = importlib.util.spec_from_file_location(mod_name, str(py_path))
    if spec is None or spec.loader is None:
        raise ImportError(f"Could not load module spec for {py_path}")

    module = importlib.util.module_from_spec(spec)
    sys.modules[mod_name] = module
    captured: tuple[list[Any], list[Any]] | None = None
    try:
        with running(meta, libraries):
            if meta.get("parametric") is False:
                captured = _exec_capturing_show(spec, module)
            else:
                spec.loader.exec_module(module)
    except Exception:
        sys.modules.pop(mod_name, None)
        raise
    return module, captured


def resolve_preview_entrypoint(meta: dict[str, Any], module: Any) -> Any:
    """Return the optional `preview_<stem>(params)` callable on `module`, or None."""
    stem = Path(meta["path"]).stem
    fn = getattr(module, f"preview_{stem}", None)
    return fn if callable(fn) else None


def resolve_entrypoints(meta: dict[str, Any], module: Any) -> tuple[type | None, Any]:
    """Find a parametric model's entrypoint function and its Params dataclass (if any)."""
    entrypoint_name = str(meta.get("entrypoint") or "").strip()
    is_data_only_spec = meta.get("role") == "spec" and not entrypoint_name

    func = None
    if not is_data_only_spec:
        func = getattr(module, entrypoint_name, None)
        if func is None:
            raise AttributeError(f"Entrypoint {entrypoint_name} not found in {meta['path']}")

    params_cls = None
    # 1. Explicit type annotation on the first parameter of create_<model>(params: <Model>Params)
    if func is not None:
        try:
            sig = inspect.signature(func)
            hints = schema.safe_get_type_hints(func)
            first_param = next(iter(sig.parameters.values()), None)
            if first_param is not None:
                ann = hints.get(first_param.name, first_param.annotation)
                if inspect.isclass(ann) and dataclasses.is_dataclass(ann):
                    params_cls = ann
        except Exception:
            pass

    # 2. Discovered params_class name from AST
    if params_cls is None and meta.get("params_class") and hasattr(module, meta["params_class"]):
        candidate = getattr(module, meta["params_class"])
        if dataclasses.is_dataclass(candidate) and isinstance(candidate, type):
            params_cls = candidate

    # 3. Fallback: scan module for a *Params dataclass
    if params_cls is None:
        for attr_name in dir(module):
            if attr_name.endswith("Params"):
                candidate = getattr(module, attr_name)
                if dataclasses.is_dataclass(candidate) and isinstance(candidate, type):
                    params_cls = candidate
                    break

    return params_cls, func


def call_entrypoint(func: Any, params_cls: type | None, params_dict: dict[str, Any]) -> tuple[Any, Any]:
    """Call a model's entrypoint with the UI's parameter values. Returns (result, params_obj).

    With a Params dataclass the values become one instance of it; otherwise each is passed as a
    keyword argument, coerced to the parameter's annotation. `params_obj` is None in that case.
    """
    if params_cls is not None:
        params_obj = coercion.instantiate_dataclass(params_cls, params_dict)
        return func(params_obj), params_obj
    sig = inspect.signature(func)
    hints = schema.safe_get_type_hints(func)
    kwargs = {}
    for name, p in sig.parameters.items():
        if name in params_dict:
            default_val = None if p.default is inspect.Parameter.empty else p.default
            kwargs[name] = coercion.coerce_value(params_dict[name], hints.get(name, p.annotation), default_val)
    return func(**kwargs), None


def _exec_capturing_show(spec: Any, module: Any) -> tuple[list[Any], list[Any]]:
    """Execute a plain script while capturing its show()/show_object()/show_reference() calls.

    Scripts written for the OCP CAD Viewer import ocp_vscode (or ocp_viewer) and call show().
    For the length of the import both names resolve to a stand-in that records the shapes
    instead of sending them to a viewer.
    """
    captured: list[Any] = []
    ref_captured: list[Any] = []

    def _record(target: list[Any], *objs: Any, names: Any = None, colors: Any = None) -> None:
        name_list = list(names) if isinstance(names, (list, tuple)) else None
        color_list = list(colors) if isinstance(colors, (list, tuple)) else None
        items: list[Any] = []

        def _flatten_into(val: Any, dict_label: str = "") -> None:
            if val is None:
                return
            if isinstance(val, dict):
                for k, v in val.items():
                    _flatten_into(v, str(k))
                return
            if isinstance(val, (list, tuple)):
                for sub in val:
                    _flatten_into(sub, dict_label)
                return
            if dict_label:
                if isinstance(val, tessellate.CapturedShape):
                    if not val.label:
                        val = tessellate.CapturedShape(val.shape, label=dict_label, color=val.color)
                else:
                    val = tessellate.CapturedShape(val, label=dict_label)
            items.append(val)

        for obj in objs:
            _flatten_into(obj)
        for idx, obj in enumerate(items):
            if obj is None:
                continue
            lbl = (
                str(name_list[idx])
                if name_list is not None and idx < len(name_list) and name_list[idx] is not None
                else ""
            )
            col = color_list[idx] if color_list is not None and idx < len(color_list) else None
            if lbl or col is not None:
                target.append(tessellate.CapturedShape(obj, label=lbl, color=col))
            else:
                target.append(obj)

    def _capture_show(*objs: Any, names: Any = None, colors: Any = None, **kwargs: Any) -> None:
        _record(captured, *objs, names=names, colors=colors)

    def _capture_show_reference(*objs: Any, names: Any = None, colors: Any = None, **kwargs: Any) -> None:
        _record(ref_captured, *objs, names=names, colors=colors)

    def _capture_show_object(obj: Any, name: str | None = None, options: Any = None, **kwargs: Any) -> None:
        if obj is None:
            return
        col = options.get("color") if isinstance(options, dict) else kwargs.get("color")
        lbl = str(name) if name else ""
        if lbl or col is not None:
            captured.append(tessellate.CapturedShape(obj, label=lbl, color=col))
        else:
            captured.append(obj)

    def _noop(*args: Any, **kwargs: Any) -> None:
        return None

    mock_viewer = types.ModuleType("ocp_vscode")
    mock_viewer.show = _capture_show  # type: ignore[attr-defined]
    mock_viewer.show_object = _capture_show_object  # type: ignore[attr-defined]
    mock_viewer.show_reference = _capture_show_reference  # type: ignore[attr-defined]
    mock_viewer.set_defaults = _noop  # type: ignore[attr-defined]
    mock_viewer.set_colormap = _noop  # type: ignore[attr-defined]
    mock_viewer.reset_show = _noop  # type: ignore[attr-defined]
    mock_viewer.show_all = _noop  # type: ignore[attr-defined]
    mock_viewer.show_clear = _noop  # type: ignore[attr-defined]

    prev_ref_hook = None
    runner_mod = None
    try:
        import slidercad.runner as runner_mod  # type: ignore[import-not-found]

        prev_ref_hook = runner_mod._set_reference_capture(_capture_show_reference)
    except Exception:
        runner_mod = None

    orig_vscode = sys.modules.get("ocp_vscode")
    orig_viewer = sys.modules.get("ocp_viewer")
    sys.modules["ocp_vscode"] = mock_viewer
    sys.modules["ocp_viewer"] = mock_viewer
    try:
        spec.loader.exec_module(module)
    finally:
        if runner_mod is not None:
            runner_mod._set_reference_capture(prev_ref_hook)
        if orig_vscode is None:
            sys.modules.pop("ocp_vscode", None)
        else:
            sys.modules["ocp_vscode"] = orig_vscode
        if orig_viewer is None:
            sys.modules.pop("ocp_viewer", None)
        else:
            sys.modules["ocp_viewer"] = orig_viewer
    return captured, ref_captured
