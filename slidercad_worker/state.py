"""WorkerState: the configured libraries, discovered models and caches, and every operation on them."""

from __future__ import annotations

import importlib
import inspect
import json
import sys
import tempfile
import threading
import time
import traceback
from collections import Counter, OrderedDict
from collections.abc import Callable, Collection
from pathlib import Path
from typing import Any, TypeVar

from slidercad.bindings import validate_bindings
from slidercad.layouts import ASSEMBLED, LayoutSpec, collect_items, discover_layouts, find_layout, run_layout
from slidercad.params import check_spec_presets
from slidercad.when import validate_when

from . import (
    build_output,
    cad_warmup,
    coercion,
    discovery,
    dynamic,
    errors,
    export,
    file_refactor,
    folder_imports,
    folders,
    imported_code,
    inspect_topo,
    library_isolation,
    library_items,
    memory,
    model_loader,
    presets,
    qualify_imports,
    schema,
    tessellate,
    update_defaults,
)
from .meshes import MeshCache
from .reuse import ComponentCache

MAX_RENDER_CACHE = 24

MAX_RENDER_CACHE_BYTES = 128 * 1024 * 1024

# How many builds it is remembered of what the app was shown.
MAX_SHOWN = 64

# Reference geometry that takes longer than this to build is worth showing the parts without it first.
SLOW_REFERENCE_MS = 250.0

# How many of a folder's other files its description names; the rest are only counted.
MAX_NAMED_FILES = 8

_T = TypeVar("_T")


RenderKey = tuple[str, str, bool, str]

# The name and the measure of each part: see tessellate.
Measures = list[tuple[str, list[float]]]


def _held_text(payload: dict[str, Any]) -> dict[int, int]:
    """How long each encoded buffer that a render payload holds is, by the identity of its text."""
    shapes = payload.get("shapes")
    parts = shapes.get("parts") if isinstance(shapes, dict) else ()
    return {
        id(buffer["buffer"]): len(buffer["buffer"])
        for part in parts or ()
        if isinstance(part, dict) and isinstance(part.get("shape"), dict)
        for buffer in part["shape"].values()
        if isinstance(buffer, dict) and isinstance(buffer.get("buffer"), str)
    }


# Roughly what a payload takes besides its meshes: by itself, and for each of its parts.
_PAYLOAD_BYTES = 4096
_PART_BYTES = 1024


def _own_bytes(key: RenderKey, payload: dict[str, Any]) -> int:
    """Roughly how much a kept payload takes that no other shares."""
    parts = payload["shapes"].get("parts") or ()
    return _PAYLOAD_BYTES + _PART_BYTES * len(parts) + len(key[1]) + len(payload.get("output", ""))


def _for_page(payload: dict[str, Any], known: Collection[str]) -> dict[str, Any]:
    """A payload without the measures of its parts, and without the meshes in `known`, which the page has."""
    shapes = payload["shapes"]
    parts = [
        {
            name: value
            for name, value in part.items()
            if name != "measure" and not (name == "shape" and part["mesh"] in known)
        }
        for part in shapes["parts"]
    ]
    return {**payload, "shapes": {**shapes, "parts": parts}}


def _measures(shapes: dict[str, Any], reference_part_ids: Collection[str]) -> Measures | None:
    """What tells the geometry of the printable parts from any other, or None when some has nothing that does."""
    printable = [part for part in shapes.get("parts") or () if part.get("id") not in reference_part_ids]
    if not all("measure" in part for part in printable):
        return None
    return [(part["name"], part["measure"]) for part in printable]


class RenderCache:
    """Recent render payloads by (model id, params JSON, with reference, layout), least recently used out first.

    Bounded both by entry count and by size, since one detailed model can outweigh dozens of simple
    ones. Payloads often share the buffers of their meshes, which count once. The same mesh made twice
    does not share any, so it is the buffers that are counted and not the meshes.
    """

    def __init__(self) -> None:
        # With each payload, its buffers and what it takes besides them.
        self._entries: OrderedDict[RenderKey, tuple[dict[int, int], int, dict[str, Any]]] = OrderedDict()
        # By identity, which is safe as every buffer counted here is held by an entry.
        self._users: Counter[int] = Counter()
        self.bytes = 0

    def __len__(self) -> int:
        return len(self._entries)

    def __contains__(self, key: RenderKey) -> bool:
        return key in self._entries

    def get(self, key: RenderKey) -> dict[str, Any] | None:
        entry = self._entries.get(key)
        if entry is None:
            return None
        self._entries.move_to_end(key)
        return entry[2]

    def put(self, key: RenderKey, payload: dict[str, Any]) -> None:
        """Store a payload, evicting the least recently used until both limits hold. A payload
        larger than the whole byte budget is not cached at all.
        """
        sizes = _held_text(payload)
        own = _own_bytes(key, payload)
        if own + sum(sizes.values()) > MAX_RENDER_CACHE_BYTES:
            return
        self._drop(key)
        self._entries[key] = (sizes, own, payload)
        self.bytes += own
        for text, size in sizes.items():
            if not self._users[text]:
                self.bytes += size
            self._users[text] += 1
        while len(self._entries) > MAX_RENDER_CACHE or self.bytes > MAX_RENDER_CACHE_BYTES:
            self._drop(next(iter(self._entries)))

    def _drop(self, key: RenderKey) -> None:
        sizes, own, _ = self._entries.pop(key, ({}, 0, None))
        self.bytes -= own
        for text, size in sizes.items():
            self._users[text] -= 1
            if not self._users[text]:
                del self._users[text]
                self.bytes -= size

    def drop_model(self, model_id: str) -> None:
        for key in [key for key in self._entries if key[0] == model_id]:
            self._drop(key)

    def clear(self) -> None:
        self._entries.clear()
        self._users.clear()
        self.bytes = 0


def _file_stamp(path: Path) -> tuple[int, int] | None:
    """What changes when a file is written, or None when there is no such file."""
    try:
        stat = path.stat()
    except OSError:
        return None
    return stat.st_mtime_ns, stat.st_size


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
    """Everything the worker knows, and every operation the HTTP API offers on it.

    Each public method serves one route in http_api and holds `lock` for its whole run:
    model code imports into one shared interpreter, so builds never overlap. Renders are the
    exception to waiting in line. Each takes a sequence number before queueing for the lock,
    and one that is no longer the newest when its turn comes (or when its build finishes)
    returns {"superseded": true} instead of a stale result, so dragging a slider never makes
    the viewer replay every intermediate value.

    With `reuse`, a build takes the components that did not change from the ones before it (see
    reuse.ComponentCache). Without, every build runs all of the model's code.

    A wrong shape is far worse than a slow one, so what was kept is never all there is to go by. Every render
    checks the files that the loaded code came from, and an export builds from scratch and tells when the app
    was shown something else.
    """

    def __init__(self, libraries: list[dict[str, Any]] | None = None, *, reuse: bool = True) -> None:
        self.lock = threading.RLock()
        self._seq_lock = threading.Lock()
        self._render_seq = 0
        # Highest render sequence closed per model; closes only supersede that model's own renders.
        self._closed_seq: dict[str, int] = {}
        self.libraries = library_isolation.Libraries()
        self.library_errors: dict[str, str] = {}
        # Discovered models by id, rebuilt by every discover_models().
        self.models: dict[str, dict[str, Any]] = {}
        # The Python files that are not models, for others to import: found by the same scans.
        self.helpers: list[dict[str, Any]] = []
        # Imported model modules by id, and what each plain script passed to show().
        self.loaded_modules: dict[str, Any] = {}
        self._script_captures: dict[str, list[Any]] = {}
        self._script_ref_captures: dict[str, list[Any]] = {}
        # The functions each loaded model gave min/max/when/compatible/preset/callout; see dynamic.build_plan.
        self._dynamic_plans: dict[str, list[dynamic.DynamicEntry]] = {}
        # The most recent build, so an export straight after a render reuses its geometry.
        self.last_build: dict[str, Any] = {}
        # The single latest rendered view's world-space parts for B-Rep selection inspection.
        self._rendered_parts: dict[str, Any] = {}
        # The model of the latest render, also when that came from the render cache and left last_build alone.
        self._last_rendered = ""
        # Builds so far, which paces memory.reclaim_after_build().
        self._build_count = 0
        self._render_cache = RenderCache()
        self.meshes = MeshCache()
        self.components = ComponentCache(enabled=reuse, meshes_cache=self.meshes)
        # The loaded models whose builds may reuse components.
        self._reusing: set[str] = set()
        # The files of all loaded code, and the presets that may be beside each, with what tells whether it changed.
        self._source_files: dict[Path, tuple[int, int] | None] = {}
        # How often something changed that models are made from, as far as is known.
        self._edits = 0
        # What the app was last shown for a model and its values, and after how many of those edits. It outlives
        # the caches, as what is on screen does.
        self._shown: OrderedDict[tuple[str, str], tuple[int, Measures]] = OrderedDict()
        # Models that were shown something else than a build from scratch gives, until some of their code is edited.
        self._distrusted: set[str] = set()
        # What each loaded model printed while it was imported.
        self._import_output: dict[str, str] = {}
        # How long each model's reference geometry last took to build.
        self._reference_ms: dict[str, float] = {}
        # Per-file discovery results; see discovery.read_model_file.
        self._ast_cache: dict[str, tuple[int, int, dict[str, Any] | None]] = {}
        self._last_good_ast: dict[str, dict[str, Any]] = {}
        self._helper_cache: dict[str, tuple[int, int, dict[str, str] | None]] = {}
        if libraries:
            self.configure(libraries)

    def cache_bytes(self) -> int:
        """The size of what is kept to be used again: components, meshes and whole renders."""
        return self.components.bytes + self.meshes.bytes + self._render_cache.bytes

    def _next_render_seq(self) -> int:
        with self._seq_lock:
            self._render_seq += 1
            return self._render_seq

    def _is_superseded(self, model_id: str, seq: int) -> bool:
        with self._seq_lock:
            return seq != self._render_seq or seq <= self._closed_seq.get(model_id, 0)

    def evict_model(self, model_id: str) -> None:
        """Drop `model_id`'s imported module and script captures so its next load runs fresh."""
        with self.lock:
            for kept in (
                self.loaded_modules,
                self._script_captures,
                self._script_ref_captures,
                self._dynamic_plans,
                self._import_output,
                self._reference_ms,
            ):
                kept.pop(model_id, None)
            self._reusing.discard(model_id)
            sys.modules.pop(model_loader.module_name(model_id), None)

    def _drop_geometry(self, *, keep_meshes: bool = False) -> None:
        """Let go of the last build and of all that later builds could have reused.

        Meshes may be kept, as each is found by the very geometry it was made from.
        """
        self.last_build = {}
        self._rendered_parts = {}
        self.components.clear()
        if keep_meshes:
            self.meshes.forget_shapes()
        else:
            self.meshes.clear()

    def clear_caches(self) -> None:
        """Drop every cached render, build, component and mesh so the next render builds from scratch."""
        with self.lock:
            self._drop_geometry()
            self._render_cache.clear()

    def close_model(self, model_id: str) -> dict[str, Any]:
        """Free the memory that `model_id` holds: its module, its geometry and its renders.

        A render of `model_id` that is under way or waiting is superseded; a render of another
        model is left alone.
        """
        _validate_model_id(model_id)
        with self._seq_lock:
            self._closed_seq[model_id] = max(self._closed_seq.get(model_id, 0), self._render_seq)
        with self.lock:
            self.evict_model(model_id)
            self._render_cache.drop_model(model_id)
            for shown in [key for key in self._shown if key[0] == model_id]:
                del self._shown[shown]
            if self._rendered_parts.get("key", (None,))[0] == model_id:
                self._rendered_parts = {}
            if self._last_rendered == model_id:
                self._drop_geometry()
            memory.reclaim_full()
            return {"ok": True, "model_id": model_id}

    def _evict_project_modules(self, *, keep_meshes: bool = False) -> None:
        """Forget every imported model and library module, for a warm reload."""
        self.libraries.unload_all()
        self.loaded_modules.clear()
        self._script_captures.clear()
        self._script_ref_captures.clear()
        self._dynamic_plans.clear()
        self._import_output.clear()
        self._source_files.clear()
        self._reference_ms.clear()
        self._reusing.clear()
        self._drop_geometry(keep_meshes=keep_meshes)
        self._render_cache.clear()
        memory.reclaim_full()
        importlib.invalidate_caches()

    def reload_project(
        self, *, keep_meshes: bool = False, edited: bool = True
    ) -> tuple[list[dict[str, Any]], dict[str, str]]:
        """Warm-reload project scripts without restarting Python or re-importing build123d.

        `edited` says that something changed, which is why the app asks for this.
        """
        with self.lock:
            if edited:
                self._edits += 1
                self._distrusted.clear()
            self._evict_project_modules(keep_meshes=keep_meshes)
            return self.discover_models()

    def configure(self, libraries: list[dict[str, Any]]) -> tuple[list[dict[str, Any]], dict[str, str]]:
        with self.lock:
            self._evict_project_modules()
            self.libraries.configure(libraries)
            return self.discover_models()

    def discover_models(self) -> tuple[list[dict[str, Any]], dict[str, str]]:
        """Rescan every library for models. Returns (models in Explorer order, errors by library id)."""
        with self.lock:
            # Manifests are edited outside the app, so read them on every scan rather than
            # only on /reload.
            self.libraries.refresh_manifests()
            self.models.clear()
            self.helpers.clear()
            self.library_errors.clear()
            found: list[dict[str, Any]] = []
            seen_files: set[str] = set()
            for lib in self.libraries:
                root: Path = lib["root"]
                if not root.exists() or not root.is_dir():
                    self.library_errors[lib["id"]] = f"Folder not found: {root}"
                    continue

                lib_models: list[dict[str, Any]] = []
                lib_helpers: list[dict[str, Any]] = []
                for py_file in discovery.iter_model_files(root):
                    seen_files.add(str(py_file))
                    ast_info = discovery.read_model_file(py_file, self._ast_cache, self._last_good_ast)
                    if ast_info is None:
                        source = discovery.read_helper_file(py_file, self._helper_cache)
                        if source is not None:
                            lib_helpers.append(
                                discovery.build_helper_info(py_file, lib["id"], lib["name"], root, source)
                            )
                        continue
                    meta = discovery.build_model_info(py_file, lib["id"], lib["name"], root, ast_info)
                    meta["id"] = discovery.unique_id(meta["id"], self.models)
                    self.models[meta["id"]] = meta
                    lib_models.append(meta)

                lib_models.sort(key=discovery.explorer_sort_key)
                found.extend(lib_models)
                lib_helpers.sort(key=discovery.explorer_sort_key)
                self.helpers.extend(lib_helpers)

            cache: dict[str, Any]
            for cache in (self._ast_cache, self._last_good_ast, self._helper_cache):
                for stale_key in [k for k in cache if k not in seen_files]:
                    del cache[stale_key]

            return found, dict(self.library_errors)

    def models_payload(self, scan: Callable[[], tuple[list[dict[str, Any]], dict[str, str]]]) -> dict[str, Any]:
        """Run `scan` (a discover/configure/reload call) and describe the result in one lock hold.

        Models and library metadata come from the same configuration, so a concurrent
        /configure cannot pair one config's models with another's libraries.
        """
        with self.lock:
            models, lib_errors = scan()
            empty_folders = self.empty_folders()
            return {
                "ok": True,
                "models": models,
                "helpers": list(self.helpers),
                "library_errors": lib_errors,
                "libraries": self.library_info(),
                "empty_folders": empty_folders,
            }

    def empty_folders(self) -> list[dict[str, Any]]:
        """The folders that hold nothing, which no model's path would show the Explorer."""
        with self.lock:
            return [
                {
                    "library_id": lib["id"],
                    "path": rel,
                    "labels": [discovery.humanize_name(segment) for segment in rel.split("/")],
                }
                for lib in self.libraries
                for rel in folders.empty_folders(lib["root"])
            ]

    def describe_folder(self, library_id: str, path: str, imports: bool = True) -> dict[str, Any]:
        """What deleting the folder `path` of a library would take with it.

        `leftovers` lists everything in an empty folder, in the order it can be removed. With
        `imports`, also which files elsewhere import from the folder.
        """
        with self.lock:
            lib = self.libraries.get(library_id)
            if lib is None:
                raise errors.HttpError(404, f"Unknown library: {library_id}")
            root: Path = lib["root"]
            folder = root / path
            if not path or ".." in Path(path).parts or folder == root or not folder.is_relative_to(root):
                raise errors.HttpError(400, "Folder must be inside the library")
            if not folder.is_dir():
                raise errors.HttpError(404, f"Folder not found: {path}")

            try:
                contents = list(folders.entries(str(folder)))
            except OSError as exc:
                raise errors.HttpError(422, f"Could not read everything in this folder: {exc}") from exc
            empty = folders.is_empty(contents)

            found, _ = self.discover_models()
            models = [
                meta for meta in found if meta["library_id"] == library_id and Path(meta["path"]).is_relative_to(folder)
            ]
            model_files = {Path(meta["path"]).relative_to(folder).as_posix() for meta in models}
            others = [
                entry.path
                for entry in contents
                if entry.kind in ("file", "link") and not entry.generated and entry.path not in model_files
            ]

            imported_by: list[dict[str, str]] = []
            imports_checked = True
            if imports and not empty:
                try:
                    imported_by, imports_checked = folder_imports.importers(self.libraries, folder)
                except Exception:
                    traceback.print_exc()
                    imports_checked = False

            return {
                "ok": True,
                "empty": empty,
                "models": [{"id": meta["id"], "name": meta["name"]} for meta in models],
                "other_files": {"count": len(others), "names": sorted(others)[:MAX_NAMED_FILES]},
                "repository": any(entry.kind == "repository" for entry in contents),
                "imported_by": imported_by,
                "imports_checked": imports_checked,
                "leftovers": [entry.path for entry in contents] if empty else [],
                "fingerprint": folders.fingerprint(contents),
            }

    def describe_item_delete(self, library_id: str, kind: str, target: str) -> dict[str, Any]:
        """What deleting a model (`target` is its ID) or a helper (its path in the library) takes with it."""
        with self.lock:
            self.discover_models()
            item = library_items.find(self.libraries, self.models.values(), self.helpers, library_id, kind, target)
            return library_items.describe_delete(self.libraries, item)

    def library_info(self) -> dict[str, dict[str, Any]]:
        """Each library's library.json reading and its unmet `requires`, by library id.

        Sent with every models response so the app can offer to install a missing
        dependency without asking the worker separately; cheap, and never waits for
        the CAD stack to finish importing.
        """
        with self.lock:
            info: dict[str, dict[str, Any]] = {}
            for lib in self.libraries:
                _, missing, _ = self.libraries.resolve_namespaces(lib["id"])
                info[lib["id"]] = {
                    "manifest_id": lib.get("manifest_id", ""),
                    "source": lib.get("source", ""),
                    "manifest_error": lib.get("manifest_error", ""),
                    "missing_requires": [
                        {"alias": alias, "id": req.get("id", ""), "source": req.get("source", "")}
                        for alias, req in missing.items()
                    ],
                }
            return info

    def get_model_meta(self, model_id: str) -> dict[str, Any]:
        """Return discovery metadata for `model_id`, scanning libraries if needed."""
        with self.lock:
            _validate_model_id(model_id)
            if model_id not in self.models:
                self.discover_models()
            if model_id not in self.models:
                raise errors.HttpError(404, f"Unknown model: {model_id}")
            return self.models[model_id]

    def load_model_module(self, model_id: str) -> tuple[dict[str, Any], Any]:
        """Return the model's metadata and imported module, importing it on first use."""
        with self.lock:
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])

            self.libraries.activate(meta["library_id"])
            if model_id in self.loaded_modules:
                return meta, self.loaded_modules[model_id]

            with build_output.recorded() as output:
                try:
                    module, captured = model_loader.load(model_id, meta, self.libraries)
                except Exception as exc:
                    setattr(exc, errors.OUTPUT, output.text)
                    raise
            self._import_output[model_id] = output.text
            if captured is not None:
                printable_cap, ref_cap = captured
                self._script_captures[model_id] = printable_cap
                if ref_cap:
                    self._script_ref_captures[model_id] = ref_cap
            self.loaded_modules[model_id] = module
            self._note_source_files()
            self._install_stand_ins(meta, module)
            return meta, module

    def _install_stand_ins(self, meta: dict[str, Any], module: Any) -> None:
        """Let builds of `module` reuse the components it imports, unless some of its code speaks against that."""
        if meta.get("parametric") is False or not self.components.enabled or meta["id"] in self._distrusted:
            return
        try:
            inspected = imported_code.inspect_modules(module, self.libraries.is_library_module)
        except Exception:  # code that cannot be read is no reason to fail, only not to reuse anything
            return
        if len(inspected.modules) > 1 and not inspected.uses_history:
            self.components.install(inspected.modules[1:], inspected.modules)
            self._reusing.add(meta["id"])

    def _note_source_files(self) -> None:
        """Remember how the files of the code loaded since the last time are now, and the presets beside them."""
        for source in self.libraries.loaded_files():
            if source not in self._source_files:
                for path in (source, presets.sidecar_path(source.parent, source.stem)):
                    self._source_files[path] = _file_stamp(path)

    def _source_changed(self) -> bool:
        return any(_file_stamp(path) != stamp for path, stamp in self._source_files.items())

    def _notice_changed_source(self) -> None:
        """Use nothing from before some code or a presets.json was edited, which any code may read.

        The app reloads the worker on an edit too, but a moment later, and only where it can watch the files.
        Not to be called between the parts of a render and its reference geometry: an edit in between would
        count as noticed, and the parts from before it would stay in the render cache.
        """
        if self._source_changed():
            self.reload_project(keep_meshes=True)

    def _run_model(self, meta: dict[str, Any], run: Callable[[], _T]) -> tuple[_T, str]:
        """What `run`, a call of the model's own functions, returns, and what it printed."""
        with build_output.recorded() as output, model_loader.running(meta, self.libraries):
            loaded = len(sys.modules)
            try:
                with self.components.building(meta["id"] in self._reusing):
                    return run(), output.text
            except Exception as exc:
                setattr(exc, errors.OUTPUT, output.text)
                raise
            finally:
                if len(sys.modules) != loaded:  # an import inside a function
                    self._note_source_files()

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
            if existing is None or (meta.get("library_id") == library_id and existing.get("library_id") != library_id):
                index[resolved] = meta
        return index

    def get_schema(self, model_id: str) -> dict[str, Any]:
        """The model's parameter schema, defaults and metadata, for building its slider panel."""
        with self.lock:
            self._notice_changed_source()
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("parametric") is False:
                return {
                    "ok": True,
                    "model": meta,
                    "description": meta.get("description", ""),
                    "fields": [],
                    "defaults": {},
                    "layouts": [],
                }

            meta, module = self.load_model_module(model_id)
            params_cls, func = model_loader.resolve_entrypoints(meta, module)

            if params_cls is not None:
                try:
                    if meta.get("role") == "spec":
                        check_spec_presets(params_cls)
                    validate_bindings(params_cls)
                    validate_when(params_cls)
                except ValueError as exc:
                    raise errors.HttpError(422, str(exc)) from exc
                comp_index = self._build_component_path_index(meta["library_id"])
                try:
                    fields, defaults = schema.introspect_dataclass(
                        params_cls,
                        current_py_path=Path(meta["path"]).resolve(),
                        component_index=comp_index,
                    )
                except ValueError as exc:
                    raise errors.HttpError(422, str(exc)) from exc
                self._dynamic_plans[model_id] = dynamic.build_plan(params_cls, Path(meta["path"]).resolve(), comp_index)
            else:
                fields, defaults = schema.introspect_function_signature(func)

            doc = (
                meta.get("description")
                or inspect.getdoc(module)
                or (inspect.getdoc(func) if func is not None else "")
                or ""
            )
            return {
                "ok": True,
                "model": meta,
                "description": doc.splitlines()[0] if doc else "",
                "fields": fields,
                "defaults": defaults,
                "layouts": [
                    {
                        "key": layout.key,
                        "label": layout.label,
                        "description": layout.description,
                        "arrange": layout.arrange,
                    }
                    for layout in self.get_layouts(model_id)
                ],
            }

    def get_layouts(self, model_id: str) -> list[LayoutSpec]:
        """The model's export layouts, in the order it defines them. A plain script or a spec has none."""
        with self.lock:
            meta = self.get_model_meta(model_id)
            if meta.get("parametric") is False or meta.get("role") == "spec":
                return []
            meta, module = self.load_model_module(model_id)
            params_cls, _ = model_loader.resolve_entrypoints(meta, module)
            try:
                return discover_layouts(vars(module), has_params=params_cls is not None)
            except ValueError as exc:
                raise errors.HttpError(422, str(exc)) from exc

    def find_layout(self, model_id: str, key: str) -> LayoutSpec | None:
        """The model's layout called `key`, or None for its assembled parts: "" or "assembled"."""
        try:
            return find_layout(self.get_layouts(model_id), key)
        except ValueError as exc:
            raise errors.HttpError(400, str(exc)) from exc

    def _apply_layout_with_output(self, model_id: str, key: str, assembled: Any, params_obj: Any) -> tuple[Any, str]:
        with self.lock:
            layout = self.find_layout(model_id, key)
            if layout is None:
                return assembled, ""
            meta, _ = self.load_model_module(model_id)
            try:
                return self._run_model(meta, lambda: run_layout(layout, assembled, params_obj, meta["name"]))
            except Exception as exc:
                raise errors.LayoutError(layout.key, exc) from exc

    def apply_layout(self, model_id: str, key: str, assembled: Any, params_obj: Any) -> Any:
        """What the layout `key` makes of `assembled`, which the model built with `params_obj`.

        Leaves `assembled` as it is. Raises LayoutError when the layout fails.
        """
        result, _ = self._apply_layout_with_output(model_id, key, assembled, params_obj)
        return result

    def layout_stem(self, model_id: str, base_stem: str, key: str) -> str:
        """The export file name for the layout `key`, given what the model calls its exports."""
        return export.layout_stem(base_stem, self.get_layouts(model_id), self.find_layout(model_id, key))

    def evaluate_dynamic(
        self,
        model_id: str,
        params_dict: dict[str, Any],
        spec_presets: dict[str, dict[str, dict[str, Any]]],
    ) -> dict[str, Any]:
        """Run the model's `min`/`max`/`when`/`compatible`/`preset`/`callout` functions on `params_dict`.

        `spec_presets` holds, for each spec group with `compatible`, every preset's complete
        values by key. Answers by field path; see dynamic.evaluate. Holds the lock because the
        functions are model code and so share the interpreter with builds.
        """
        with self.lock:
            if self.get_model_meta(model_id).get("parametric") is False:
                return {"ok": True, "fields": {}}  # a plain script has nothing to evaluate; do not run it
            meta, module = self.load_model_module(model_id)
            params_cls, _ = model_loader.resolve_entrypoints(meta, module)
            if params_cls is None:
                return {"ok": True, "fields": {}}
            if model_id not in self._dynamic_plans:
                self._dynamic_plans[model_id] = dynamic.build_plan(
                    params_cls,
                    Path(meta["path"]).resolve(),
                    self._build_component_path_index(meta["library_id"]),
                )
            plan = self._dynamic_plans[model_id]
            if not plan:
                return {"ok": True, "fields": {}}
            with model_loader.running(meta, self.libraries):
                try:
                    root = coercion.instantiate_dataclass(params_cls, params_dict)
                except Exception as exc:
                    return {"ok": True, "fields": {}, "error": str(exc)}
                return {"ok": True, "fields": dynamic.evaluate(plan, root, spec_presets, model_id)}

    def _plan_refactor(self, request: file_refactor.Request) -> file_refactor.Plan:
        self.discover_models()
        return file_refactor.plan(self.libraries, self.models.values(), self.helpers, request)

    def _carry_out(self, plan: file_refactor.Plan) -> None:
        try:
            file_refactor.apply(plan)
        finally:
            # _ast_cache is keyed by (mtime_ns, size), so untouched libraries stay warm while
            # discover_models drops moved/removed paths and re-parses rewritten files.
            self._evict_project_modules()
            self.discover_models()

    def _model_at(self, path: Path) -> dict[str, Any] | None:
        return next((meta for meta in self.models.values() if Path(meta["path"]) == path), None)

    def preview_refactor(self, request: file_refactor.Request) -> dict[str, Any]:
        """What renaming or moving a model, helper or folder would do (see file_refactor). Changes nothing."""
        with self.lock:
            return self._plan_refactor(request).preview()

    def apply_refactor(self, request: file_refactor.Request, fingerprint: str) -> dict[str, Any]:
        """Do what preview_refactor described, provided that everything is still as it was then."""
        with self.lock:
            plan = self._plan_refactor(request)
            if plan.changed and not fingerprint:
                raise errors.refused(400, "invalid_request", "The fingerprint of the preview is required")
            if plan.changed and fingerprint != plan.fingerprint:
                raise errors.refused(409, "refactor_changed", "The files have changed. Check the change again.")
            if plan.changed:
                self._carry_out(plan)
            model = self._model_at(plan.relocate(plan.py_file)) if plan.py_file else None
            return {
                "ok": True,
                "changed": plan.changed,
                "moved_models": plan.moved_models,
                "rewritten_files": [
                    {key: ref[key] for key in ("library_id", "library_name", "path")} for ref in plan.rewrites
                ],
                "new_model_id": model["id"] if model else "",
                "new_path": plan.target.relative_to(plan.target_lib["root"]).as_posix(),
            }

    def copy_item(
        self,
        library_id: str,
        kind: str,
        target: str,
        new_name: str,
        name: str | None = None,
    ) -> dict[str, Any]:
        """Copy a model or helper beside the original with a new stem and optional display name."""
        with self.lock:
            self.discover_models()
            dest_py = library_items.copy_item(
                self.libraries, self.models.values(), self.helpers, library_id, kind, target, new_name, name
            )
            self._evict_project_modules()
            self.discover_models()
            lib = self.libraries.get(library_id)
            assert lib is not None
            model = self._model_at(dest_py) if kind == "model" else None
            return {
                "ok": True,
                "new_model_id": model["id"] if model else "",
                "new_path": dest_py.relative_to(lib["root"]).as_posix(),
            }

    def rename_model(
        self,
        model_id: str,
        name: str | None = None,
        file_stem: str | None = None,
    ) -> dict[str, Any]:
        """Rename a model's display name, its file, or both, along with the imports of it."""
        with self.lock:
            library_id = self.get_model_meta(model_id)["library_id"]
            plan = self._plan_refactor(
                file_refactor.Request("model", library_id, model_id, name=name, new_name=file_stem)
            )
            if plan.changed:
                self._carry_out(plan)
            assert plan.py_file is not None
            meta = self._model_at(plan.relocate(plan.py_file))
            if meta is None:
                raise errors.HttpError(500, "Renamed model could not be re-discovered")
            return {
                "ok": True,
                "old_model_id": model_id,
                "model_id": meta["id"],
                "name": meta["name"],
                "rel_path": meta["rel_path"],
                "path": meta["path"],
                "changed": plan.changed,
            }

    def qualify_imports(self, path: str, source_library_id: str, moving: list[str]) -> dict[str, Any]:
        """Qualify the plain imports in `path`, a model copied out of `source_library_id`, with that
        library's namespace (see qualify_imports). `moving` lists the files, relative to the source
        library, that move along with it."""
        with self.lock:
            source = self.libraries.get(source_library_id)
            if source is None:
                raise errors.HttpError(404, f"Unknown library: {source_library_id}")
            namespace = source.get("default_namespace", "")
            if not namespace:
                raise errors.HttpError(422, f"Library {source_library_id} has no namespace to import it by")
            py_file = Path(path).resolve()
            if py_file.suffix != ".py" or not any(
                py_file.is_relative_to(lib["root"].resolve()) for lib in self.libraries
            ):
                raise errors.HttpError(403, "Model path is outside the configured libraries")
            root = source["root"].resolve()
            changed = qualify_imports.apply(py_file, root, namespace, {(root / rel).resolve() for rel in moving})
            self._ast_cache.clear()
            return {"ok": True, "changed": changed, "namespace": namespace}

    def update_defaults(
        self,
        model_id: str,
        params_dict: dict[str, Any],
        dry_run: bool = True,
        expected_sha256: str = "",
        component_presets: dict[str, Any] | None = None,
    ) -> dict[str, Any]:
        """Preview, or write, `params_dict` as the model's defaults (see update_defaults.apply_to_file)."""
        with self.lock:
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("role") == "spec":
                raise errors.HttpError(
                    400, "A spec has no defaults in its code to update: its values live in its presets."
                )
            params_cls = None
            if meta.get("parametric") is not False:
                meta, module = self.load_model_module(model_id)
                params_cls, _func = model_loader.resolve_entrypoints(meta, module)

            py_path = Path(meta["path"])
            lib_entry = self.libraries.get(meta.get("library_id", ""))
            comp_index = self._build_component_path_index(meta["library_id"])
            response, written = update_defaults.apply_to_file(
                py_path,
                meta.get("rel_path", py_path.name),
                params_cls,
                lib_entry.get("root") if isinstance(lib_entry, dict) else None,
                params_dict,
                dry_run=dry_run,
                expected_sha256=expected_sha256,
                component_presets=component_presets,
                component_index=comp_index,
            )
            if written:
                # Forget everything built from the old source, so the next schema or render
                # sees the new defaults.
                self._ast_cache.pop(str(py_path), None)
                self._evict_project_modules()
                self.discover_models()
            return response

    def get_export_filename(self, model_id: str, params_dict: dict[str, Any], *, layout: str = "") -> dict[str, Any]:
        """The file name an export of the model with `params_dict` would get, without building it."""
        with self.lock:
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("role") == "spec":
                raise errors.HttpError(400, "A spec holds values only and has no 3D geometry.")
            if meta.get("parametric") is False:
                fallback = export.sanitize_filename_stem(Path(meta["path"]).stem, "model")
                return {
                    "ok": True,
                    "export_filename": self.layout_stem(model_id, fallback, layout),
                    "library_id": meta["library_id"],
                }

            meta, module = self.load_model_module(model_id)
            params_cls, _ = model_loader.resolve_entrypoints(meta, module)
            stem = export.filename_stem(meta, module, params_cls, params_dict)
            return {
                "ok": True,
                "export_filename": self.layout_stem(model_id, stem, layout),
                "library_id": meta["library_id"],
            }

    def build_shape(self, model_id: str, params_dict: dict[str, Any]) -> tuple[dict[str, Any], Any, float, str]:
        """Run the model with `params_dict`. Returns (meta, result, build_ms, export_stem)."""
        with self.lock:
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("role") == "spec":
                raise errors.HttpError(400, "A spec holds values only and has no 3D geometry.")

            cad_warmup.wait()
            if not cad_warmup.HAS_BUILD123D:
                raise RuntimeError(f"build123d is not available in {sys.executable}: {cad_warmup.BUILD123D_ERROR}")

            self._notice_changed_source()
            meta, module = self.load_model_module(model_id)
            self.meshes.forget_shapes()
            self._rendered_parts = {}
            try:
                params_obj: Any = None
                parts_output = ""

                if meta.get("parametric") is False:
                    # A plain script already ran when it was imported; pick out what it showed.
                    t0 = time.perf_counter()
                    result = model_loader.extract_script_geometry(
                        module,
                        self._script_captures.get(model_id, []),
                        self._script_ref_captures.get(model_id, []),
                    )
                    build_ms = (time.perf_counter() - t0) * 1000.0
                    export_stem = export.filename_stem(meta, module, None, params_dict)
                else:
                    params_cls, func = model_loader.resolve_entrypoints(meta, module)
                    t0 = time.perf_counter()
                    (result, params_obj), parts_output = self._run_model(
                        meta, lambda: model_loader.call_entrypoint(func, params_cls, params_dict)
                    )
                    build_ms = (time.perf_counter() - t0) * 1000.0
                    export_stem = export.filename_stem(meta, module, params_cls, params_dict, params_obj)

                self.last_build = {
                    "model_id": model_id,
                    "params_json": json.dumps(params_dict, sort_keys=True),
                    "result": result,
                    "params_obj": params_obj,
                    "meta": meta,
                    "export_filename": export_stem,
                    "output": parts_output,
                }
                return meta, result, build_ms, export_stem
            finally:
                # A build that failed leaves shapes behind too.
                self._build_count += 1
                memory.reclaim_after_build(self._build_count)

    def _assembled(self, model_id: str, params_dict: dict[str, Any]) -> tuple[Any, float, str]:
        """What the model builds with `params_dict`: (result, build_ms, export_stem).

        That is the last build when its model and params match, so that switching its layout, or writing
        several files of it, does not build it again.
        """
        if (
            self.last_build.get("model_id") == model_id
            and self.last_build.get("params_json") == json.dumps(params_dict, sort_keys=True)
            and self.last_build.get("result") is not None
        ):
            return self.last_build["result"], 0.0, self.last_build.get("export_filename") or "model"
        _, result, build_ms, export_stem = self.build_shape(model_id, params_dict)
        return result, build_ms, export_stem

    def _build_preview_with_output(
        self, model_id: str, params_dict: dict[str, Any], *, params_obj: Any = None
    ) -> tuple[Any, str]:
        with self.lock:
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("parametric") is False:
                self.load_model_module(model_id)
                return self._script_ref_captures.get(model_id) or None, ""

            cad_warmup.wait()
            if not cad_warmup.HAS_BUILD123D:
                raise RuntimeError(f"build123d is not available in {sys.executable}: {cad_warmup.BUILD123D_ERROR}")

            meta, module = self.load_model_module(model_id)
            preview_fn = model_loader.resolve_preview_entrypoint(meta, module)
            if preview_fn is None:
                return None, ""
            if params_obj is not None:
                return self._run_model(meta, lambda: preview_fn(params_obj))
            params_cls, _ = model_loader.resolve_entrypoints(meta, module)
            (result, _), output = self._run_model(
                meta, lambda: model_loader.call_entrypoint(preview_fn, params_cls, params_dict)
            )
            return result, output

    def build_preview(self, model_id: str, params_dict: dict[str, Any], *, params_obj: Any = None) -> Any:
        """Return reference/context geometry for `model_id` (captured `show_reference` or `reference(params)`), or None."""
        with self.lock:
            self._notice_changed_source()
            result, _ = self._build_preview_with_output(model_id, params_dict, params_obj=params_obj)
            return result

    def render(
        self,
        model_id: str,
        params_dict: dict[str, Any],
        *,
        include_preview: bool = True,
        layout: str = "",
        defer_reference: bool = False,
        known_meshes: Collection[str] = (),
        from_scratch: bool = False,
    ) -> dict[str, Any]:
        """Build and tessellate the model for the viewer, or answer {"superseded": true} when a newer
        render has been requested meanwhile (see the class docstring).

        Draws the assembled parts, with their reference geometry, or the export layout called `layout`, without.
        With `defer_reference`, reference geometry that is likely to be slow is left out and the payload
        says `reference_pending`: the caller shows the parts and asks again without it, which builds
        only the reference. Parts whose mesh is in `known_meshes` come without it. With `from_scratch`,
        reads the model's code again and uses nothing that was made before.
        """
        layout = "" if layout == ASSEMBLED else layout
        _validate_model_id(model_id)
        my_seq = self._next_render_seq()
        requested = time.perf_counter()
        params_key = json.dumps(params_dict, sort_keys=True)
        superseded = {"ok": False, "superseded": True, "model_id": model_id}

        def is_superseded() -> bool:
            return self._is_superseded(model_id, my_seq)

        with self.lock, self.components.refreshing(from_scratch):
            if is_superseded():
                return superseded
            waited_ms = (time.perf_counter() - requested) * 1000.0
            self._last_rendered = model_id
            if from_scratch:
                self.reload_project(edited=self._source_changed())
            else:
                self._notice_changed_source()

            def answer(payload: dict[str, Any]) -> dict[str, Any]:
                if not layout:
                    self._note_shown(model_id, params_key, payload)
                total_ms = (time.perf_counter() - requested) * 1000.0
                times = {"waited_ms": round(waited_ms, 1), "worker_ms": round(total_ms, 1)}
                return _for_page({**payload, **times}, known_meshes)

            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])

            # Reference geometry is what the parts go on, which is where they are only when assembled.
            want_preview = (
                bool(include_preview)
                and not layout
                and (bool(meta.get("has_preview")) or meta.get("parametric") is False)
            )
            cache_key = (model_id, params_key, want_preview, layout)

            cached = self._render_cache.get(cache_key)
            if cached is not None:
                nothing_done = {"cached": True, "build_time_ms": 0.0, "tessellate_time_ms": 0.0}
                payload = {name: value for name, value in cached.items() if name not in ("stages", "reuse")}
                return answer({**payload, **nothing_done})

            self.components.reset_counts()
            self.meshes.reset_counts()
            layout_ms = reference_ms = 0.0
            extra_output = ""
            try:
                if layout:
                    self.find_layout(model_id, layout)  # before building, as an unknown one needs none
                result, parts_ms, export_stem = self._assembled(model_id, params_dict)
                params_obj = self.last_build.get("params_obj")
                if layout:
                    started = time.perf_counter()
                    result, layout_output = self._apply_layout_with_output(model_id, layout, result, params_obj)
                    extra_output += layout_output
                    layout_ms = (time.perf_counter() - started) * 1000.0
                export_stem = self.layout_stem(model_id, export_stem, layout)
            except Exception:
                if is_superseded():
                    return superseded
                raise
            if is_superseded():
                return superseded

            preview_result: Any = None
            preview_warning = ""
            preview_traceback = ""
            reference_pending = False
            if want_preview and meta.get("parametric") is False:
                preview_result, preview_output = self._build_preview_with_output(model_id, params_dict)
                extra_output += preview_output
            elif want_preview:
                expected_ms = self._reference_ms.get(model_id)
                reference_pending = defer_reference and (expected_ms is None or expected_ms > SLOW_REFERENCE_MS)
            if want_preview and preview_result is None and not reference_pending:
                started = time.perf_counter()
                try:
                    preview_result, preview_output = self._build_preview_with_output(
                        model_id, params_dict, params_obj=params_obj
                    )
                    extra_output += preview_output
                except Exception as exc:
                    extra_output += getattr(exc, errors.OUTPUT, "")
                    preview_warning = f"Preview failed: {exc}"
                    preview_traceback = traceback.format_exc()
                reference_ms = (time.perf_counter() - started) * 1000.0
                self._reference_ms[model_id] = reference_ms
                if is_superseded():
                    return superseded

            started = time.perf_counter()
            rendered_preview = preview_result
            try:
                shapes, bbox, reference_part_ids = tessellate.tessellate_result(
                    result,
                    meta["name"],
                    preview_result=preview_result,
                    meshes=self.meshes,
                    remember_shapes=not layout,
                    cancelled=is_superseded,
                )
            except tessellate.Cancelled:
                return superseded
            except Exception as exc:
                if preview_result is None:
                    raise
                if is_superseded():
                    return superseded
                preview_warning = f"Preview tessellation failed: {exc}"
                preview_traceback = traceback.format_exc()
                rendered_preview = None
                try:
                    shapes, bbox, reference_part_ids = tessellate.tessellate_result(
                        result,
                        meta["name"],
                        meshes=self.meshes,
                        remember_shapes=not layout,
                        cancelled=is_superseded,
                    )
                except tessellate.Cancelled:
                    return superseded
            if is_superseded():
                return superseded
            tess_ms = (time.perf_counter() - started) * 1000.0
            _, named_parts = tessellate.named_viewer_parts(result, meta["name"], preview_result=rendered_preview)
            self._rendered_parts = {
                "key": (model_id, params_key, layout),
                "parts": {part_id: (clean_name, shp, is_ref) for part_id, clean_name, shp, _, _, is_ref in named_parts},
            }
            preview_result = None  # drawn; _rendered_parts keeps the single latest render's shapes for /inspect
            rendered_preview = None
            payload: dict[str, Any] = {
                "ok": True,
                "cached": False,
                "model_id": model_id,
                "build_time_ms": round(parts_ms + reference_ms + layout_ms, 1),
                "tessellate_time_ms": round(tess_ms, 1),
                "stages": {
                    "parts_ms": round(parts_ms, 1),
                    "reference_ms": round(reference_ms, 1),
                    "layout_ms": round(layout_ms, 1),
                },
                "reuse": {
                    "components_reused": self.components.reused,
                    "components_built": self.components.built,
                    "meshes_reused": self.meshes.reused,
                    "meshes_built": self.meshes.built,
                },
                "bbox": bbox,
                "shapes": shapes,
                "export_filename": export_stem,
                "parts": [name for name, _ in collect_items(result, meta["name"])],
            }
            parts_output = self.last_build.get("output", "") if self.last_build.get("model_id") == model_id else ""
            if output := self._import_output.get(model_id, "") + parts_output + extra_output:
                payload["output"] = output
            has_preview = (
                bool(meta.get("has_preview"))
                or bool(self._script_ref_captures.get(model_id))
                or bool(reference_part_ids)
            )
            if has_preview:
                payload["has_preview"] = True
            if reference_part_ids:
                payload["reference_part_ids"] = reference_part_ids
            if preview_warning:
                payload["preview_warning"] = preview_warning
                payload["preview_traceback"] = preview_traceback
            if reference_pending:
                payload["reference_pending"] = True
            elif not preview_warning:
                self._render_cache.put(cache_key, payload)
            return answer(payload)

    def inspect_selection(
        self,
        model_id: str,
        params_dict: dict[str, Any],
        *,
        part_id: str,
        kind: str,
        index: int,
        layout: str = "",
        include_preview: bool = True,
    ) -> dict[str, Any]:
        """Inspect exact B-Rep geometry of a selected face or edge on a rendered part."""
        _validate_model_id(model_id)
        if not isinstance(part_id, str) or not part_id.strip():
            raise errors.HttpError(400, "part_id must be a non-empty string")
        if kind not in ("face", "edge"):
            raise errors.HttpError(400, f"Invalid selection kind: {kind!r} (expected 'face' or 'edge')")
        if isinstance(index, bool) or not isinstance(index, int) or index < 0:
            raise errors.HttpError(400, "index must be a non-negative integer")

        layout = "" if layout == ASSEMBLED else layout
        params_key = json.dumps(params_dict, sort_keys=True)
        cache_key = (model_id, params_key, layout)

        def lookup_part(parts_map: dict[str, tuple[str, Any, bool]]) -> tuple[str, str, Any, bool] | None:
            if (direct := parts_map.get(part_id)) is not None:
                if include_preview or not direct[2]:
                    return part_id, direct[0], direct[1], direct[2]
                return None
            matches = [
                (pid, cname, shp, is_ref)
                for pid, (cname, shp, is_ref) in parts_map.items()
                if cname == part_id and (include_preview or not is_ref)
            ]
            return matches[0] if len(matches) == 1 else None

        with self.lock:
            self._notice_changed_source()
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if meta.get("role") == "spec":
                raise errors.HttpError(400, "A spec holds values only and has no 3D geometry.")

            found: tuple[str, str, Any, bool] | None = None
            if self._rendered_parts.get("key") == cache_key:
                found = lookup_part(self._rendered_parts.get("parts") or {})

            if found is None:
                if layout:
                    self.find_layout(model_id, layout)
                result, _, _ = self._assembled(model_id, params_dict)
                params_obj = self.last_build.get("params_obj")
                if layout:
                    result = self.apply_layout(model_id, layout, result, params_obj)
                _, named = tessellate.named_viewer_parts(result, meta["name"])
                parts_map = {pid: (cname, shp, is_ref) for pid, cname, shp, _, _, is_ref in named}
                found = lookup_part(parts_map)

                want_preview = (
                    found is None
                    and bool(include_preview)
                    and not layout
                    and (bool(meta.get("has_preview")) or meta.get("parametric") is False)
                )
                if want_preview:
                    preview_result, _ = self._build_preview_with_output(model_id, params_dict, params_obj=params_obj)
                    if preview_result is not None:
                        _, named = tessellate.named_viewer_parts(result, meta["name"], preview_result=preview_result)
                        parts_map = {pid: (cname, shp, is_ref) for pid, cname, shp, _, _, is_ref in named}
                        found = lookup_part(parts_map)

                self._rendered_parts = {"key": cache_key, "parts": parts_map}

            if found is None:
                raise errors.HttpError(404, f"Unknown part: {part_id}")

            found_part_id, clean_name, shape, is_ref = found
            element = inspect_topo.inspect_element(
                shape,
                part=clean_name,
                part_id=found_part_id,
                kind=kind,
                index=index,
                reference=is_ref,
            )
            return {"ok": True, "element": element}

    def _note_shown(self, model_id: str, params_key: str, payload: dict[str, Any]) -> None:
        key = (model_id, params_key)
        self._shown.pop(key, None)
        measures = _measures(payload["shapes"], payload.get("reference_part_ids", ()))
        if measures is not None:
            self._shown[key] = self._edits, measures
            while len(self._shown) > MAX_SHOWN:
                self._shown.popitem(last=False)

    def _is_shown_outdated(self, meta: dict[str, Any], params_dict: dict[str, Any], result: Any) -> bool:
        """Whether the app was shown something else for these values than `result`, which was built from scratch.

        When no edit explains that, the model's components are not reused from here on, as they may not be safe to.
        """
        model_id = meta["id"]
        key = (model_id, json.dumps(params_dict, sort_keys=True))
        if key not in self._shown:
            return False
        edits, shown = self._shown[key]
        try:
            shapes, _, _ = tessellate.tessellate_result(result, meta["name"], meshes=self.meshes)
            built = _measures(shapes, ())
        except Exception:  # the export says what is wrong with it, if anything is
            return False
        if built is None or tessellate.same_measures(shown, built):
            return False
        del self._shown[key]  # said once
        if edits == self._edits and model_id in self._reusing:
            sys.stderr.write(f"[worker] {model_id} was shown outdated; its components are not reused from here on\n")
            self._distrusted.add(model_id)
            self._reusing.discard(model_id)
        return True

    def _build_for_export(self, model_id: str, params_dict: dict[str, Any]) -> tuple[Any, str, bool]:
        """What to write to a file: (result, export_stem, whether the app was shown something else).

        Built from scratch, whatever was kept. What someone prints must be right even where a build was wrongly
        taken to be the same as one before. A command, which reuses nothing, only builds again for other values.
        """
        if not self.components.enabled:
            result, _, stem = self._assembled(model_id, params_dict)
            return result, stem, False
        with self.components.refreshing():
            meta, result, _, stem = self.build_shape(model_id, params_dict)
        return result, stem, self._is_shown_outdated(meta, params_dict, result)

    def export(
        self,
        model_id: str,
        params_dict: dict[str, Any],
        fmt: str,
        output_path: str = "",
        quality: str = "standard",
        linear_deflection: Any = None,
        angular_deflection: Any = None,
        *,
        layout: str = "",
        parts: list[str] | None = None,
        separate_files: bool = False,
        output_dir: str = "",
        replace_existing: bool = False,
        stem_override: str = "",
    ) -> tuple[dict[str, Any] | None, bytes | None]:
        """Export the model as `fmt`: its assembled parts, or the export layout called `layout`.

        `parts` limits it to the parts with those names. With `output_path`, writes there and returns
        (info, None); otherwise returns (None, file bytes) for Go to stream.

        With `separate_files`, each part gets a file of its own, named after the export and the part. They go
        in `output_dir`, or without one are returned as the bytes of a zip. Files that are already in
        `output_dir` are only replaced with `replace_existing`; without it nothing is written and the 409
        names them as `existing`. `stem_override` replaces the name of the export in theirs.

        The info says `view_outdated`, and comes with the bytes too, when the app was shown other geometry
        for these values than what was exported.
        """
        fmt_lower = str(fmt or "").strip().lower().lstrip(".")
        if fmt_lower not in export.ALLOWED_EXPORT_FORMATS:
            raise errors.HttpError(400, f"Unsupported export format: {fmt}")
        lin_defl, ang_defl = export.resolve_export_deflection(quality, linear_deflection, angular_deflection)
        if separate_files and output_path:
            raise errors.HttpError(400, "One file per part goes in a folder: give output_dir, not output_path")
        if output_dir and not separate_files:
            raise errors.HttpError(400, "output_dir is for one file per part: give output_path for a single file")

        def write(shape: Any, path: Path) -> Path:
            export.export_shape_to_file(shape, fmt_lower, path, linear_deflection=lin_defl, angular_deflection=ang_defl)
            return path

        with self.lock:
            edited = self._source_changed()
            if edited or self.components.enabled:
                self.reload_project(keep_meshes=True, edited=edited)
            meta = self.get_model_meta(model_id)
            if meta.get("parse_error"):
                raise errors.HttpError(422, meta["parse_error"])
            if layout:
                self.find_layout(model_id, layout)  # before building, as an unknown one needs none
            assembled, base_stem, outdated = self._build_for_export(model_id, params_dict)
            noted = {"view_outdated": True} if outdated else {}
            result = self.apply_layout(model_id, layout, assembled, self.last_build.get("params_obj"))
            stem = export.sanitize_filename_stem(
                stem_override or self.layout_stem(model_id, base_stem, layout), "model"
            )

            if separate_files:
                items = collect_items(result, meta["name"])
                filenames = export.part_filenames(stem, items, fmt_lower)
                selected = export.select_items(items, parts)
                if not selected:
                    raise ValueError("No geometry to export.")
                if output_dir:
                    folder = Path(output_dir).expanduser().resolve()
                    existing = [filenames[name] for name, _ in selected if (folder / filenames[name]).exists()]
                    if existing and not replace_existing:
                        raise errors.HttpError(
                            409, f"Already in {folder}: {', '.join(existing)}", extra={"existing": existing}
                        )
                    folder.mkdir(parents=True, exist_ok=True)
                    files = []
                    for name, shape in selected:
                        path = write(shape, folder / filenames[name])
                        files.append({"part": name, "path": str(path), "size": path.stat().st_size})
                    return {"ok": True, "output_dir": str(folder), "files": files, **noted}, None
                with tempfile.TemporaryDirectory() as tmpdir:
                    paths = [write(shape, Path(tmpdir) / filenames[name]) for name, shape in selected]
                    return noted or None, export.zip_files(paths)

            if parts is not None:
                selected = export.select_items(collect_items(result, meta["name"]), parts)
                # One part is exported as it is, which for a Compound keeps it whole.
                result = dict(selected) if len(selected) > 1 else selected[0][1]
            if output_path:
                out = Path(output_path).expanduser().resolve()
                out.parent.mkdir(parents=True, exist_ok=True)
                write(result, out)
                return {"ok": True, "path": str(out), "size": out.stat().st_size, **noted}, None
            with tempfile.TemporaryDirectory() as tmpdir:
                return noted or None, write(result, Path(tmpdir) / f"{stem}.{fmt_lower}").read_bytes()
