"""WorkerState: the configured libraries, discovered models and caches, and every operation on them."""

from __future__ import annotations

import ast
from collections import OrderedDict
import dataclasses
import hashlib
import importlib
import importlib.util
import inspect
import json
import os
from pathlib import Path
import re
import sys
import tempfile
import threading
import time
import types
from typing import Any

from . import (
    cad_warmup,
    coercion,
    default_preset,
    discovery,
    errors,
    export,
    import_diagnostics,
    library_isolation,
    model_loader,
    presets,
    rename,
    schema,
    source_edit,
    tessellate,
    update_defaults,
)

MAX_RENDER_CACHE = 24

MAX_RENDER_CACHE_BYTES = 128 * 1024 * 1024


def _estimate_render_payload_bytes(payload: dict[str, Any]) -> int:
    """Estimate serialized payload size in O(#parts) without full JSON traversal."""
    total = 4096
    shapes = payload.get("shapes")
    if not isinstance(shapes, dict):
        return total
    parts = shapes.get("parts")
    if not isinstance(parts, list):
        return total
    for part in parts:
        total += 256
        shape = part.get("shape") if isinstance(part, dict) else None
        if isinstance(shape, dict):
            for buf in shape.values():
                if isinstance(buf, dict):
                    raw_buf = buf.get("buffer")
                    if isinstance(raw_buf, str):
                        total += len(raw_buf)
    return total


def _validate_model_id(model_id: str) -> None:
    if not isinstance(model_id, str) or not model_id:
        raise errors.HttpError(400, "Invalid model id")
    if any(ord(ch) < 32 for ch in model_id):
        raise errors.HttpError(400, "Invalid model id")
    if "\\" in model_id or ":" in model_id:
        raise errors.HttpError(400, "Invalid model id")
    if model_id.startswith("/") or model_id.endswith("/") or "//" in model_id:
        raise errors.HttpError(400, "Invalid model id")
    parts = model_id.split("/")
    if len(parts) < 2:
        raise errors.HttpError(400, "Invalid model id")
    if any(seg in ("", ".", "..") for seg in parts):
        raise errors.HttpError(400, "Invalid model id")


class WorkerState:
    def __init__(self, libraries: list[dict[str, Any]] | None = None) -> None:
        self.lock = threading.RLock()
        self._seq_lock = threading.Lock()
        self._render_seq = 0
        self.libraries: list[dict[str, Any]] = []
        self.libraries_by_id: dict[str, dict[str, Any]] = {}
        self.library_errors: dict[str, str] = {}
        self.models: dict[str, dict[str, Any]] = {}
        self.loaded_modules: dict[str, Any] = {}
        self.last_build: dict[str, Any] = {}
        self._render_cache: OrderedDict[tuple[str, str], tuple[int, dict[str, Any]]] = OrderedDict()
        self._render_cache_bytes: int = 0
        self._ast_cache: dict[str, tuple[int, int, dict[str, Any] | None]] = {}
        # Last metadata that parsed cleanly, per file, so a model keeps its
        # identity while the maker is mid-edit. Evicted with _ast_cache.
        self._last_good_ast: dict[str, dict[str, Any]] = {}
        self._script_captures: dict[str, list[Any]] = {}
        self._active_library_id: str | None = None
        self._library_local_modules: dict[str, dict[str, Any]] = {}
        if libraries:
            self.configure(libraries)

    def _next_render_seq(self) -> int:
        with self._seq_lock:
            self._render_seq += 1
            return self._render_seq

    def _latest_render_seq(self) -> int:
        with self._seq_lock:
            return self._render_seq

    def _all_import_roots(self) -> list[Path]:
        roots: list[Path] = []
        seen: set[Path] = set()
        for lib in self.libraries:
            for r in lib["import_roots"]:
                if r not in seen:
                    seen.add(r)
                    roots.append(r)
        return roots

    def _remove_roots_from_sys_path(self, roots: list[Path]) -> None:
        root_strs = {str(r) for r in roots}
        sys.path[:] = [p for p in sys.path if p not in root_strs]

    def _install_import_roots(self, roots: list[Path]) -> None:
        """Append a library's import roots to sys.path, in order, without duplicates.

        Appending rather than prepending is deliberate. A library root is a folder the user
        organises freely, so it may hold a package whose name collides with a standard library
        or site-packages module -- a `platform/` or `socket/` part with an `__init__.py`, say.
        Ahead of sys.path such a package shadows the real module for the whole worker process,
        including imports build123d makes later. Behind it, the real module always wins and the
        collision costs only that one name, which discovery reports. Only the active library's
        roots are ever on sys.path (see _activate_library), so nothing is gained by placing them
        first: the library's own helpers are reachable either way.
        """
        for r in roots:
            r_str = str(r)
            if r_str in sys.path:
                sys.path.remove(r_str)
            sys.path.append(r_str)

    def _refresh_library_manifests(self) -> None:
        for lib in self.libraries:
            manifest, err = library_isolation.parse_library_manifest(lib["root"])
            manifest_id = manifest["id"]
            lib["manifest_id"] = manifest_id
            lib["default_namespace"] = manifest_id or library_isolation.normalize_namespace_id(lib["id"])
            lib["source"] = manifest["source"]
            lib["requires"] = manifest["requires"]
            lib["manifest_error"] = err

    def _resolve_library_namespaces(
        self, library_id: str
    ) -> tuple[dict[str, dict[str, Any]], dict[str, dict[str, Any]], dict[str, list[str]]]:
        """Resolve cross-library namespace aliases for `library_id`.

        Returns (resolved_by_alias, missing_requires, ambiguous_aliases).
        """
        lib = self.libraries_by_id.get(library_id)
        if lib is None:
            return {}, {}, {}

        others = [other for other in self.libraries if other["id"] != library_id]
        resolved: dict[str, dict[str, Any]] = {}
        missing_requires: dict[str, dict[str, Any]] = {}
        ambiguous: dict[str, list[str]] = {}

        # 1. Explicit `requires` entries in library.json (consumer-scoped aliases)
        for req in lib.get("requires") or []:
            alias = req["alias"]
            req_source = req.get("source", "")
            req_id = req.get("id", "")
            source_matches: list[dict[str, Any]] = []
            id_matches: list[dict[str, Any]] = []
            for other in others:
                other_source = other.get("source", "")
                if req_source and other_source:
                    if req_source == other_source:
                        source_matches.append(other)
                    continue
                if req_id and req_id in {
                    other.get("manifest_id", ""),
                    other.get("default_namespace", ""),
                    library_isolation.normalize_namespace_id(other.get("id", "")),
                }:
                    id_matches.append(other)
            matches = source_matches if source_matches else id_matches
            if len(matches) == 1:
                resolved[alias] = matches[0]
            elif len(matches) == 0:
                missing_requires[alias] = req
            else:
                ambiguous[alias] = [m["name"] for m in matches]

        # 2. Default namespaces for all other registered libraries
        by_ns: dict[str, list[dict[str, Any]]] = {}
        for other in others:
            ns = other.get("default_namespace", "")
            if not ns:
                continue
            by_ns.setdefault(ns, []).append(other)

        for ns, group in by_ns.items():
            if ns in resolved or ns in missing_requires or ns in ambiguous:
                continue
            if ns in sys.stdlib_module_names:
                continue
            if len(group) == 1:
                resolved[ns] = group[0]
            else:
                ambiguous[ns] = [m["name"] for m in group]

        return resolved, missing_requires, ambiguous

    def _install_library_namespaces(self, library_id: str) -> None:
        lib = self.libraries_by_id.get(library_id)
        active_roots: list[Path] = list(lib["import_roots"]) if lib else []
        resolved, _missing, _ambiguous = self._resolve_library_namespaces(library_id)
        all_roots = self._all_import_roots()
        other_roots = [r for r in all_roots if r not in active_roots]
        for alias, target_lib in resolved.items():
            if alias in sys.stdlib_module_names:
                continue
            # Never shadow a top-level module or package defined in the active library
            # (e.g., utils/, components/, or a local domain package).
            if import_diagnostics.module_resolves_under_roots(alias, active_roots):
                continue
            existing = sys.modules.get(alias)
            if existing is not None:
                if getattr(existing, "__slidercad_library_namespace__", False):
                    if library_isolation.module_belongs_to_roots(existing, target_lib["import_roots"]):
                        continue
                    sys.modules.pop(alias, None)
                elif library_isolation.module_belongs_to_roots(existing, active_roots):
                    # Preserve an already-imported local module/package of the active library
                    continue
                elif library_isolation.module_belongs_to_roots(existing, other_roots):
                    sys.modules.pop(alias, None)
                else:
                    # Do not shadow an already-imported stdlib or third-party package
                    continue
            else:
                saved_path = list(sys.path)
                try:
                    self._remove_roots_from_sys_path(all_roots)
                    if importlib.util.find_spec(alias) is not None:
                        continue
                except Exception:
                    pass
                finally:
                    sys.path[:] = saved_path
            sys.modules[alias] = library_isolation.make_library_namespace_module(alias, target_lib["import_roots"])

    def _activate_library(self, library_id: str) -> None:
        """Isolate sys.path and library-local modules (utils/, components/) for `library_id`."""
        lib = self.libraries_by_id.get(library_id)
        if lib is None:
            return

        if self._active_library_id == library_id:
            # Keep the roots present and in library order without moving them ahead of
            # the standard library; see _install_import_roots for why order matters.
            self._install_import_roots(lib["import_roots"])
            self._install_library_namespaces(library_id)
            return

        all_roots = self._all_import_roots()

        # 1. Snapshot and pop outgoing library-scoped modules (including any
        #    cross-library modules imported while the outgoing library was active)
        if self._active_library_id is not None:
            snapshot = self._library_local_modules.setdefault(self._active_library_id, {})
            for mod_name, mod in list(sys.modules.items()):
                if mod_name.startswith("code_cad_model_"):
                    continue
                if getattr(mod, "__slidercad_library_namespace__", False) or library_isolation.module_belongs_to_roots(
                    mod, all_roots
                ):
                    snapshot[mod_name] = mod
                    sys.modules.pop(mod_name, None)
            self._remove_roots_from_sys_path(all_roots)
        else:
            # Clear any stray local modules belonging to other libraries before first activation
            other_roots: list[Path] = []
            for other_id, other_lib in self.libraries_by_id.items():
                if other_id != library_id:
                    other_roots.extend(other_lib["import_roots"])
            if other_roots:
                for mod_name, mod in list(sys.modules.items()):
                    if mod_name.startswith("code_cad_model_"):
                        continue
                    if getattr(mod, "__slidercad_library_namespace__", False) or library_isolation.module_belongs_to_roots(
                        mod, other_roots
                    ):
                        sys.modules.pop(mod_name, None)
                self._remove_roots_from_sys_path(other_roots)

        # 2. Install incoming library roots on sys.path & restore its module snapshot
        self._install_import_roots(lib["import_roots"])

        cached_local = self._library_local_modules.get(library_id)
        if cached_local:
            for mod_name, mod in cached_local.items():
                sys.modules[mod_name] = mod

        self._install_library_namespaces(library_id)
        importlib.invalidate_caches()
        self._active_library_id = library_id

    def _evict_project_modules(self) -> None:
        """Evict loaded model and project helper modules from sys.modules for warm reload."""
        roots = self._all_import_roots()

        to_delete: list[str] = []
        for mod_name, mod in list(sys.modules.items()):
            if mod_name.startswith("code_cad_model_"):
                to_delete.append(mod_name)
                continue
            if getattr(mod, "__slidercad_library_namespace__", False) or library_isolation.module_belongs_to_roots(
                mod, roots
            ):
                to_delete.append(mod_name)

        for mod_name in to_delete:
            sys.modules.pop(mod_name, None)

        self._remove_roots_from_sys_path(roots)
        self._library_local_modules.clear()
        self._active_library_id = None
        self.loaded_modules.clear()
        self._script_captures.clear()
        self.last_build.clear()
        self._render_cache.clear()
        self._render_cache_bytes = 0
        ocp_tess_mod = sys.modules.get("ocp_tessellate.tessellator")
        if ocp_tess_mod is not None:
            ocp_cache = getattr(ocp_tess_mod, "cache", None)
            if ocp_cache is not None and hasattr(ocp_cache, "clear"):
                try:
                    ocp_cache.clear()
                except Exception:
                    pass
        importlib.invalidate_caches()

    def reload_project(self) -> tuple[list[dict[str, Any]], dict[str, str]]:
        """Warm-reload project scripts without restarting Python or re-importing build123d."""
        with self.lock:
            self._evict_project_modules()
            self._refresh_library_manifests()
            return self.discover_models()

    def configure(self, libraries: list[dict[str, Any]]) -> tuple[list[dict[str, Any]], dict[str, str]]:
        with self.lock:
            self._evict_project_modules()

            next_libs: list[dict[str, Any]] = []
            next_by_id: dict[str, dict[str, Any]] = {}
            for raw in libraries or []:
                if not isinstance(raw, dict):
                    continue
                raw_path = str(raw.get("path") or "").strip()
                if not raw_path:
                    continue
                root = Path(raw_path).expanduser().resolve()
                explicit_id = str(raw.get("id") or "").strip()
                if explicit_id:
                    if not re.fullmatch(r"[A-Za-z0-9._-]+", explicit_id) or explicit_id in (".", ".."):
                        raise errors.HttpError(400, f"Invalid library id: {explicit_id}")
                    lib_id = explicit_id
                else:
                    lib_id = re.sub(r"[^a-z0-9]+", "-", root.name.lower()).strip("-") or "library"
                lib_name = str(raw.get("name") or "").strip() or root.name or lib_id
                if lib_id in next_by_id:
                    continue
                entry = {
                    "id": lib_id,
                    "name": lib_name,
                    "path": str(root),
                    "root": root,
                    "import_roots": library_isolation.library_import_roots(root),
                }
                next_libs.append(entry)
                next_by_id[lib_id] = entry

            self.libraries = next_libs
            self.libraries_by_id = next_by_id
            self._refresh_library_manifests()
            return self.discover_models()

    def _merge_last_good_ast(self, cache_key: str, broken: dict[str, Any]) -> dict[str, Any]:
        """Preserve a model's identity across a transient parse failure.

        A watched file is syntactically broken for most of the time someone is
        typing in it. Retain whatever last parsed and swap in only the new
        error, so the Explorer row stays put instead of being reclassified on
        every stray keystroke. A file that has never parsed has nothing to
        retain and keeps `parametric` unset.
        """
        last_good = self._last_good_ast.get(cache_key)
        if last_good is None:
            return broken
        merged = dict(last_good)
        merged["parse_error"] = broken["parse_error"]
        return merged

    def discover_models(self) -> tuple[list[dict[str, Any]], dict[str, str]]:
        with self.lock:
            self.models.clear()
            self.library_errors.clear()
            if not self.libraries:
                self._ast_cache.clear()
                self._last_good_ast.clear()
                return [], {}

            found: list[dict[str, Any]] = []
            seen_files: set[str] = set()
            for lib in self.libraries:
                lib_id: str = lib["id"]
                lib_name: str = lib["name"]
                root: Path = lib["root"]
                if not root.exists() or not root.is_dir():
                    self.library_errors[lib_id] = f"Folder not found: {root}"
                    continue

                # Refresh import_roots in case components/ or utils/ was newly created
                lib["import_roots"] = library_isolation.library_import_roots(root)

                lib_models: list[dict[str, Any]] = []
                for dirpath, dirnames, filenames in os.walk(root):
                    is_root = Path(dirpath) == root
                    skip = (discovery.ALWAYS_SKIP_DIRS | discovery.ROOT_ONLY_SKIP_DIRS) if is_root else discovery.ALWAYS_SKIP_DIRS
                    dirnames[:] = sorted(
                        d for d in dirnames if d not in skip and not d.startswith(".")
                    )
                    for fname in sorted(filenames):
                        if not fname.endswith(".py"):
                            continue
                        if fname.startswith("_") or fname == "setup.py":
                            continue
                        py_file = Path(dirpath) / fname
                        cache_key = str(py_file)
                        seen_files.add(cache_key)
                        try:
                            st = py_file.stat()
                        except OSError:
                            continue

                        cached = self._ast_cache.get(cache_key)
                        if cached is not None and cached[0] == st.st_mtime_ns and cached[1] == st.st_size:
                            ast_info = cached[2]
                        else:
                            ast_info = discovery.inspect_script_ast(py_file)
                            if ast_info is not None:
                                if ast_info["parse_error"]:
                                    ast_info = self._merge_last_good_ast(cache_key, ast_info)
                                else:
                                    self._last_good_ast[cache_key] = ast_info
                            self._ast_cache[cache_key] = (st.st_mtime_ns, st.st_size, ast_info)

                        if ast_info is None:
                            continue
                        meta = discovery.build_model_info(py_file, lib_id, lib_name, root, ast_info)

                        # Guard against rare intra-library ID collision (e.g. foo/foo.py vs foo.py)
                        base_id = meta["id"]
                        unique_id = base_id
                        suffix = 2
                        while unique_id in self.models:
                            unique_id = f"{base_id}_{suffix}"
                            suffix += 1
                        meta["id"] = unique_id
                        self.models[unique_id] = meta
                        lib_models.append(meta)

                lib_models.sort(
                    key=lambda m: (
                        [f.lower() for f in m["folders"]],
                        0 if m.get("role") != "component" else 1,
                        m["name"].lower(),
                    )
                )
                found.extend(lib_models)

            for stale_key in [k for k in self._ast_cache if k not in seen_files]:
                del self._ast_cache[stale_key]
            for stale_key in [k for k in self._last_good_ast if k not in seen_files]:
                del self._last_good_ast[stale_key]

            return found, dict(self.library_errors)

    def _get_model_meta(self, model_id: str) -> dict[str, Any]:
        _validate_model_id(model_id)
        if model_id not in self.models:
            self.discover_models()
        if model_id not in self.models:
            raise errors.HttpError(404, f"Unknown model: {model_id}")
        return self.models[model_id]

    def _exec_script_with_capture(
        self,
        spec: Any,
        module: Any,
        mod_name: str,
    ) -> list[Any]:
        """Execute a Tier 1 arbitrary script while capturing show()/show_object() calls."""
        captured: list[Any] = []

        def _capture_show(*objs: Any, names: Any = None, colors: Any = None, **kwargs: Any) -> None:
            name_list = list(names) if isinstance(names, (list, tuple)) else None
            color_list = list(colors) if isinstance(colors, (list, tuple)) else None
            items: list[Any] = []

            def _flatten_into(val: Any) -> None:
                if val is None:
                    return
                if isinstance(val, (list, tuple)):
                    for sub in val:
                        _flatten_into(sub)
                else:
                    items.append(val)

            for obj in objs:
                _flatten_into(obj)
            for idx, obj in enumerate(items):
                if obj is None:
                    continue
                lbl = str(name_list[idx]) if name_list is not None and idx < len(name_list) and name_list[idx] is not None else ""
                col = color_list[idx] if color_list is not None and idx < len(color_list) else None
                if lbl or col is not None:
                    captured.append(tessellate.CapturedShape(obj, label=lbl, color=col))
                else:
                    captured.append(obj)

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
        mock_viewer.set_defaults = _noop  # type: ignore[attr-defined]
        mock_viewer.set_colormap = _noop  # type: ignore[attr-defined]
        mock_viewer.reset_show = _noop  # type: ignore[attr-defined]
        mock_viewer.show_all = _noop  # type: ignore[attr-defined]
        mock_viewer.show_clear = _noop  # type: ignore[attr-defined]

        orig_vscode = sys.modules.get("ocp_vscode")
        orig_viewer = sys.modules.get("ocp_viewer")
        sys.modules["ocp_vscode"] = mock_viewer
        sys.modules["ocp_viewer"] = mock_viewer
        try:
            spec.loader.exec_module(module)
        except Exception:
            sys.modules.pop(mod_name, None)
            raise
        finally:
            if orig_vscode is None:
                sys.modules.pop("ocp_vscode", None)
            else:
                sys.modules["ocp_vscode"] = orig_vscode
            if orig_viewer is None:
                sys.modules.pop("ocp_viewer", None)
            else:
                sys.modules["ocp_viewer"] = orig_viewer
        return captured

    def _load_model_module(self, model_id: str) -> tuple[dict[str, Any], Any]:
        meta = self._get_model_meta(model_id)
        if meta.get("parse_error"):
            raise errors.HttpError(422, meta["parse_error"])

        self._activate_library(meta["library_id"])
        if model_id in self.loaded_modules:
            return meta, self.loaded_modules[model_id]

        py_path = Path(meta["path"])
        cad_warmup.wait()
        mod_hash = hashlib.sha1(model_id.encode("utf-8")).hexdigest()[:8]
        mod_name = f"code_cad_model_{re.sub(r'[^a-zA-Z0-9_]', '_', model_id)}_{mod_hash}"
        spec = importlib.util.spec_from_file_location(mod_name, str(py_path))
        if spec is None or spec.loader is None:
            raise ImportError(f"Could not load module spec for {py_path}")

        module = importlib.util.module_from_spec(spec)
        sys.modules[mod_name] = module
        lib = self.libraries_by_id.get(meta["library_id"])
        import_roots: list[Path] = list(lib["import_roots"]) if lib else []
        before_modules = set(sys.modules.keys())
        try:
            with model_loader.worker_exec_context():
                if meta.get("parametric") is False:
                    captured = self._exec_script_with_capture(spec, module, mod_name)
                    self._script_captures[model_id] = captured
                else:
                    spec.loader.exec_module(module)
        except ModuleNotFoundError as exc:
            resolved_ns, missing_requires, ambiguous_aliases = self._resolve_library_namespaces(
                meta["library_id"]
            )
            enriched = import_diagnostics.enrich_missing_module(
                exc,
                import_roots,
                py_path,
                missing_requires=missing_requires,
                ambiguous_aliases=ambiguous_aliases,
                resolved_namespaces=resolved_ns,
                library_name=str(lib.get("name", "")) if lib else "",
            )
            sys.modules.pop(mod_name, None)
            import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
            # A moved helper or component is the common cause, so name where it went.
            raise enriched from exc
        except ImportError as exc:
            enriched = import_diagnostics.enrich_import_error(exc, import_roots, py_path)
            sys.modules.pop(mod_name, None)
            import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
            raise enriched from exc
        except Exception:
            sys.modules.pop(mod_name, None)
            import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
            raise
        finally:
            other_roots = [r for r in self._all_import_roots() if r not in import_roots]
            if other_roots:
                self._remove_roots_from_sys_path(other_roots)
        self.loaded_modules[model_id] = module
        return meta, module

    def _resolve_entrypoints(self, meta: dict[str, Any], module: Any) -> tuple[type | None, Any]:
        func = getattr(module, meta["entrypoint"], None)
        if func is None:
            raise AttributeError(f"Entrypoint {meta['entrypoint']} not found in {meta['path']}")

        params_cls = None
        # 1. Explicit type annotation on the first parameter of create_<model>(params: <Model>Params)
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

    def _build_component_path_index(self, library_id: str) -> dict[Path, dict[str, Any]]:
        """Map resolved .py file paths across configured libraries to discovered parametric metadata.

        Prefers entries from `library_id` if two libraries expose the same resolved file.
        """
        index: dict[Path, dict[str, Any]] = {}
        for meta in self.models.values():
            if meta.get("parametric") is not True:
                continue
            try:
                resolved = Path(meta["path"]).resolve()
            except OSError:
                continue
            existing = index.get(resolved)
            if existing is None or (
                meta.get("library_id") == library_id
                and existing.get("library_id") != library_id
            ):
                index[resolved] = meta
        return index

    def get_schema(self, model_id: str) -> dict[str, Any]:
        with self.lock:
            meta = self._get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("parametric") is False:
                return {
                    "ok": True,
                    "model": meta,
                    "description": meta.get("description", ""),
                    "fields": [],
                    "defaults": {},
                }

            meta, module = self._load_model_module(model_id)
            params_cls, func = self._resolve_entrypoints(meta, module)

            if params_cls is not None:
                comp_index = self._build_component_path_index(meta["library_id"])
                fields, defaults = schema.introspect_dataclass(
                    params_cls,
                    current_py_path=Path(meta["path"]).resolve(),
                    component_index=comp_index,
                )
            else:
                fields, defaults = schema.introspect_function_signature(func)

            declared_preset = default_preset.declared(params_cls) if params_cls is not None else None

            doc = meta.get("description") or inspect.getdoc(module) or inspect.getdoc(func) or ""
            resp: dict[str, Any] = {
                "ok": True,
                "model": meta,
                "description": doc.splitlines()[0] if doc else "",
                "fields": fields,
                "defaults": defaults,
            }
            if declared_preset is not None:
                resp["default_preset"] = declared_preset
            return resp

    def rename_model(
        self,
        model_id: str,
        name: str | None = None,
        file_stem: str | None = None,
    ) -> dict[str, Any]:
        with self.lock:
            meta = self._get_model_meta(model_id)
            py_file = Path(meta["path"]).resolve()
            lib_entry = self.libraries_by_id.get(meta.get("library_id", ""))
            lib_root = lib_entry["root"].resolve() if isinstance(lib_entry, dict) else None
            if lib_root is not None:
                try:
                    py_file.relative_to(lib_root)
                except ValueError as exc:
                    raise errors.HttpError(403, "Model path is outside its configured library root") from exc

            clean_name: str | None = None
            if name is not None:
                clean_name = name.strip()
                if not clean_name:
                    raise errors.HttpError(400, "Model name cannot be empty")
                if len(clean_name) > 120:
                    raise errors.HttpError(400, "Model name must be 120 characters or fewer")

            clean_stem: str | None = None
            if file_stem is not None:
                raw_stem = file_stem.strip()
                if raw_stem.lower().endswith(".py"):
                    raw_stem = raw_stem[:-3].strip()
                if not raw_stem:
                    raise errors.HttpError(400, "File name cannot be empty")
                if not rename.VALID_MODEL_STEM_RE.match(raw_stem) or raw_stem in ("__init__", "params"):
                    raise errors.HttpError(
                        400,
                        "File name must be a valid Python identifier (letters, digits, underscores; cannot start with a digit)",
                    )
                clean_stem = raw_stem

            old_stem = py_file.stem
            target_stem = clean_stem or old_stem
            name_changed = clean_name is not None and clean_name != meta["name"]
            stem_changed = target_stem != old_stem

            if not name_changed and not stem_changed:
                return {
                    "ok": True,
                    "old_model_id": model_id,
                    "model_id": model_id,
                    "name": meta["name"],
                    "rel_path": meta["rel_path"],
                    "path": str(py_file),
                    "changed": False,
                }

            # Plan and validate everything before touching disk, so a refusal changes nothing.
            moves_folder = stem_changed and py_file.parent.name == old_stem and py_file.parent != lib_root
            target_dir = py_file.parent.parent / target_stem if moves_folder else py_file.parent
            if stem_changed:
                skipped_dirs = set(discovery.ALWAYS_SKIP_DIRS)
                if target_dir.parent == lib_root:
                    skipped_dirs |= discovery.ROOT_ONLY_SKIP_DIRS
                if target_stem.startswith("_") or target_stem == "setup" or (moves_folder and target_stem in skipped_dirs):
                    raise errors.HttpError(400, f"'{target_stem}' is reserved; SliderCAD would not list a model with that name")
                if moves_folder and target_dir.exists() and not target_dir.samefile(py_file.parent):
                    raise errors.HttpError(409, f"A model folder named '{target_stem}' already exists")
                collision = py_file.parent / f"{target_stem}.py"
                if collision.exists() and not collision.samefile(py_file):
                    raise errors.HttpError(409, f"A file named '{target_stem}.py' already exists")

            new_source: bytes | None = None
            if clean_name is not None and (name_changed or not stem_changed):
                new_source = rename.plan_model_name_update(py_file, clean_name, target_stem)

            new_py_file = py_file
            if stem_changed:
                new_py_file = py_file.parent / f"{target_stem}.py"
                os.replace(py_file, new_py_file)
                if moves_folder:
                    os.replace(py_file.parent, target_dir)
                    new_py_file = target_dir / f"{target_stem}.py"
                else:
                    old_sidecar = presets.sidecar_path(py_file.parent, old_stem)
                    new_sidecar = presets.sidecar_path(py_file.parent, target_stem)
                    if old_sidecar.exists() and not new_sidecar.exists():
                        os.replace(old_sidecar, new_sidecar)

            if new_source is not None:
                source_edit.atomic_write_bytes(new_py_file, new_source)

            self.loaded_modules.pop(model_id, None)
            self._script_captures.pop(model_id, None)
            self._ast_cache.clear()
            self.models.clear()
            self._render_cache.clear()
            self._render_cache_bytes = 0
            self.discover_models()

            resolved_new = new_py_file.resolve()
            new_meta: dict[str, Any] | None = None
            for cand in self.models.values():
                if Path(cand["path"]).resolve() == resolved_new:
                    new_meta = cand
                    break
            if new_meta is None:
                raise errors.HttpError(500, "Renamed model could not be re-discovered")

            return {
                "ok": True,
                "old_model_id": model_id,
                "model_id": new_meta["id"],
                "name": new_meta["name"],
                "rel_path": new_meta["rel_path"],
                "path": new_meta["path"],
                "changed": True,
            }

    def update_defaults(
        self,
        model_id: str,
        params_dict: dict[str, Any],
        dry_run: bool = True,
        expected_sha256: str = "",
        new_default_preset: dict[str, Any] | None = None,
        component_presets: dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        with self.lock:
            meta = self._get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("parametric") is False:
                return {
                    "ok": False,
                    "error": "Model does not define a Params @dataclass; defaults cannot be updated automatically.",
                }

            meta, module = self._load_model_module(model_id)
            params_cls, _func = self._resolve_entrypoints(meta, module)
            if params_cls is None:
                return {
                    "ok": False,
                    "error": "Model does not define a Params @dataclass; defaults cannot be updated automatically.",
                }

            py_path = Path(meta["path"])
            lib_entry = self.libraries_by_id.get(meta.get("library_id", ""))
            lib_root = lib_entry.get("root") if isinstance(lib_entry, dict) else None
            raw_bytes, file_sha256, changes, unsupported, spans = update_defaults.plan_dataclass_default_updates(
                py_path,
                params_cls,
                params_dict if isinstance(params_dict, dict) else {},
                library_root=lib_root,
                component_presets=component_presets if isinstance(component_presets, dict) else None,
            )
            dp_info, dp_change, dp_spans, dp_error = default_preset.plan_default_preset_updates(
                py_path,
                raw_bytes,
                params_cls,
                lib_root,
                new_default_preset,
            )

            all_spans = [*spans, *dp_spans]
            base_resp: dict[str, Any] = {
                "ok": True,
                "file": str(py_path),
                "rel_path": meta.get("rel_path", py_path.name),
                "sha256": file_sha256,
                "changes": changes,
                "unsupported": unsupported,
                "default_preset": dp_info,
            }
            if dp_change is not None:
                base_resp["default_preset_change"] = dp_change
            if dry_run:
                if dp_error is not None and not changes:
                    return {**base_resp, "ok": False, "error": dp_error}
                return base_resp

            if dp_error is not None and not changes:
                return {**base_resp, "ok": False, "error": dp_error}

            if not changes and dp_change is None and unsupported:
                return {
                    **base_resp,
                    "ok": False,
                    "error": "None of the changed fields can be updated in this model file; no changes were written.",
                }

            expected_clean = expected_sha256.strip()
            if not expected_clean:
                raise errors.HttpError(
                    400,
                    "expected_sha256 is required when dry_run=false",
                    extra={k: v for k, v in base_resp.items() if k != "ok"},
                )
            if expected_clean != file_sha256:
                return {
                    **base_resp,
                    "ok": False,
                    "error": "File changed on disk since preview; please preview again before applying.",
                }
            if not all_spans:
                return {**base_resp, "updated": 0, "default_preset_updated": False}

            # Verify non-overlapping spans and splice in descending byte order
            sorted_spans = sorted(all_spans, key=lambda s: (s[0], s[1]), reverse=True)
            for i in range(len(sorted_spans) - 1):
                if sorted_spans[i][0] < sorted_spans[i + 1][1]:
                    return {
                        **base_resp,
                        "ok": False,
                        "error": "Overlapping source spans detected; aborted without modifying file.",
                    }

            patched = bytearray(raw_bytes)
            for start_b, end_b, repl_b in sorted_spans:
                patched[start_b:end_b] = repl_b
            new_bytes = bytes(patched)

            # Fail-closed syntax validation in memory before touching disk
            try:
                new_source = new_bytes.decode("utf-8-sig")
                ast.parse(new_source, filename=str(py_path))
            except Exception as exc:
                return {
                    **base_resp,
                    "ok": False,
                    "error": f"Generated Python failed syntax validation ({exc}); aborted without modifying file.",
                }

            try:
                source_edit.atomic_write_bytes(py_path, new_bytes)
            except Exception as exc:
                return {
                    **base_resp,
                    "ok": False,
                    "error": f"Failed to write updated file: {exc}",
                }

            # Remove any stale .pyc bytecode so same-second / same-length edits reload cleanly
            try:
                Path(importlib.util.cache_from_source(str(py_path))).unlink(missing_ok=True)
            except Exception:
                pass

            # Clear module/render/AST caches so subsequent schema/renders immediately reflect new defaults
            self._ast_cache.pop(str(py_path), None)
            self._evict_project_modules()
            self.discover_models()
            new_sha256 = hashlib.sha256(new_bytes).hexdigest()
            updated_dp_info = dict(dp_info)
            if dp_change is not None:
                updated_dp_info = {
                    "label": dp_change["new_label"],
                    "description": dp_change["new_description"],
                    "can_edit": True,
                }
            return {
                **base_resp,
                "sha256": new_sha256,
                "updated": len(changes),
                "default_preset": updated_dp_info,
                "default_preset_updated": dp_change is not None,
            }

    def _resolve_export_filename(
        self,
        meta: dict[str, Any],
        module: Any,
        params_cls: type | None,
        params_dict: dict[str, Any],
        params_obj: Any = None,
    ) -> str:
        fallback = export.sanitize_filename_stem(Path(meta["path"]).stem, "model")
        hook = getattr(module, "export_filename", None)
        if not callable(hook):
            return fallback
        try:
            if params_obj is None and params_cls is not None:
                params_obj = coercion.instantiate_dataclass(params_cls, params_dict)
            if params_obj is not None:
                raw = hook(params_obj)
            else:
                raw = hook(params_dict)
            if isinstance(raw, str) and raw.strip():
                return export.sanitize_filename_stem(raw, fallback)
        except Exception:
            pass
        return fallback

    def get_export_filename(self, model_id: str, params_dict: dict[str, Any]) -> dict[str, Any]:
        with self.lock:
            meta = self._get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("parametric") is False:
                fallback = export.sanitize_filename_stem(Path(meta["path"]).stem, "model")
                return {
                    "ok": True,
                    "export_filename": fallback,
                    "library_id": meta["library_id"],
                }

            meta, module = self._load_model_module(model_id)
            params_cls, _ = self._resolve_entrypoints(meta, module)
            stem = self._resolve_export_filename(meta, module, params_cls, params_dict)
            return {
                "ok": True,
                "export_filename": stem,
                "library_id": meta["library_id"],
            }

    def _build_shape(self, model_id: str, params_dict: dict[str, Any]) -> tuple[dict[str, Any], Any, float, str]:
        meta = self._get_model_meta(model_id)
        if meta.get("parse_error"):
            raise errors.HttpError(422, meta["parse_error"])

        cad_warmup.wait()
        if not cad_warmup.HAS_BUILD123D:
            raise RuntimeError(f"build123d is not available in {sys.executable}: {cad_warmup.BUILD123D_ERROR}")

        meta, module = self._load_model_module(model_id)

        if meta.get("parametric") is False:
            t0 = time.perf_counter()
            result = model_loader.extract_script_geometry(module, self._script_captures.get(model_id, []))
            build_ms = (time.perf_counter() - t0) * 1000.0
            export_stem = self._resolve_export_filename(meta, module, None, params_dict)
            self.last_build = {
                "model_id": model_id,
                "params_json": json.dumps(params_dict, sort_keys=True),
                "result": result,
                "meta": meta,
                "export_filename": export_stem,
            }
            return meta, result, build_ms, export_stem

        params_cls, func = self._resolve_entrypoints(meta, module)
        lib = self.libraries_by_id.get(meta["library_id"])
        import_roots: list[Path] = list(lib["import_roots"]) if lib else []
        py_path = Path(meta["path"])
        before_modules = set(sys.modules.keys())

        t0 = time.perf_counter()
        params_obj = None
        try:
            with model_loader.worker_exec_context():
                if params_cls is not None:
                    params_obj = coercion.instantiate_dataclass(params_cls, params_dict)
                    result = func(params_obj)
                else:
                    sig = inspect.signature(func)
                    hints = schema.safe_get_type_hints(func)
                    kwargs = {}
                    for name, p in sig.parameters.items():
                        if name in params_dict:
                            default_val = None if p.default is inspect.Parameter.empty else p.default
                            kwargs[name] = coercion.coerce_value(params_dict[name], hints.get(name, p.annotation), default_val)
                    result = func(**kwargs)
        except ModuleNotFoundError as exc:
            resolved_ns, missing_requires, ambiguous_aliases = self._resolve_library_namespaces(
                meta["library_id"]
            )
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
            raise enriched from exc
        except ImportError as exc:
            enriched = import_diagnostics.enrich_import_error(exc, import_roots, py_path)
            import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
            raise enriched from exc
        except Exception:
            import_diagnostics.evict_stale_namespace_modules(before_modules, import_roots)
            raise
        finally:
            other_roots = [r for r in self._all_import_roots() if r not in import_roots]
            if other_roots:
                self._remove_roots_from_sys_path(other_roots)

        build_ms = (time.perf_counter() - t0) * 1000.0
        export_stem = self._resolve_export_filename(meta, module, params_cls, params_dict, params_obj)
        self.last_build = {
            "model_id": model_id,
            "params_json": json.dumps(params_dict, sort_keys=True),
            "result": result,
            "meta": meta,
            "export_filename": export_stem,
        }
        return meta, result, build_ms, export_stem

    def render(self, model_id: str, params_dict: dict[str, Any]) -> dict[str, Any]:
        _validate_model_id(model_id)
        my_seq = self._next_render_seq()
        params_key = json.dumps(params_dict, sort_keys=True)
        cache_key = (model_id, params_key)

        with self.lock:
            if my_seq != self._latest_render_seq():
                return {"ok": False, "superseded": True, "model_id": model_id}

            meta = self._get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])

            cached_entry = self._render_cache.get(cache_key)
            if cached_entry is not None:
                _, cached = cached_entry
                self._render_cache.move_to_end(cache_key)
                return {**cached, "cached": True, "build_time_ms": 0.0, "tessellate_time_ms": 0.0}

            try:
                meta, result, build_ms, export_stem = self._build_shape(model_id, params_dict)
            except Exception:
                if my_seq != self._latest_render_seq():
                    return {"ok": False, "superseded": True, "model_id": model_id}
                raise
            if my_seq != self._latest_render_seq():
                return {"ok": False, "superseded": True, "model_id": model_id}

            try:
                file_mtime_ns = Path(meta["path"]).stat().st_mtime_ns
            except OSError:
                file_mtime_ns = 0
            params_hash = hashlib.sha1(params_key.encode("utf-8")).hexdigest()[:12]
            cache_prefix = f"{model_id}:{file_mtime_ns}:{params_hash}"

            t1 = time.perf_counter()
            shapes, bbox = tessellate.tessellate_result(result, meta["name"], cache_prefix=cache_prefix)
            tess_ms = (time.perf_counter() - t1) * 1000.0
            payload = {
                "ok": True,
                "cached": False,
                "model_id": model_id,
                "build_time_ms": round(build_ms, 1),
                "tessellate_time_ms": round(tess_ms, 1),
                "bbox": bbox,
                "shapes": shapes,
                "export_filename": export_stem,
            }
            entry_bytes = _estimate_render_payload_bytes(payload)
            if entry_bytes <= MAX_RENDER_CACHE_BYTES:
                if cache_key in self._render_cache:
                    old_bytes, _ = self._render_cache.pop(cache_key)
                    self._render_cache_bytes = max(0, self._render_cache_bytes - old_bytes)
                self._render_cache[cache_key] = (entry_bytes, payload)
                self._render_cache_bytes += entry_bytes
                self._render_cache.move_to_end(cache_key)
                while (
                    len(self._render_cache) > MAX_RENDER_CACHE
                    or self._render_cache_bytes > MAX_RENDER_CACHE_BYTES
                ):
                    _, (evicted_bytes, _) = self._render_cache.popitem(last=False)
                    self._render_cache_bytes = max(0, self._render_cache_bytes - evicted_bytes)
            return payload

    def export(
        self,
        model_id: str,
        params_dict: dict[str, Any],
        fmt: str,
        output_path: str = "",
        quality: str = "standard",
        linear_deflection: Any = None,
        angular_deflection: Any = None,
    ) -> tuple[dict[str, Any] | None, bytes | None]:
        fmt_lower = str(fmt or "").strip().lower().lstrip(".")
        if fmt_lower not in export.ALLOWED_EXPORT_FORMATS:
            raise errors.HttpError(400, f"Unsupported export format: {fmt}")
        lin_defl, ang_defl = export.resolve_export_deflection(quality, linear_deflection, angular_deflection)

        with self.lock:
            meta = self._get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])

            params_key = json.dumps(params_dict, sort_keys=True)
            if (
                self.last_build.get("model_id") == model_id
                and self.last_build.get("params_json") == params_key
                and self.last_build.get("result") is not None
            ):
                result = self.last_build["result"]
                export_stem = self.last_build.get("export_filename") or "model"
            else:
                _, result, _, export_stem = self._build_shape(model_id, params_dict)

            if output_path:
                out = Path(output_path).expanduser().resolve()
                out.parent.mkdir(parents=True, exist_ok=True)
                export.export_shape_to_file(
                    result,
                    fmt_lower,
                    out,
                    linear_deflection=lin_defl,
                    angular_deflection=ang_defl,
                )
                return {"ok": True, "path": str(out), "size": out.stat().st_size}, None

            safe_stem = export.sanitize_filename_stem(export_stem, "model")
            with tempfile.TemporaryDirectory() as tmpdir:
                out = Path(tmpdir) / f"{safe_stem}.{fmt_lower}"
                export.export_shape_to_file(
                    result,
                    fmt_lower,
                    out,
                    linear_deflection=lin_defl,
                    angular_deflection=ang_defl,
                )
                return None, out.read_bytes()
