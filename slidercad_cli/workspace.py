"""Library resolution, config loading, and target discovery for slidercad_cli."""

from __future__ import annotations

import json
import os
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad.libraries import _slidercad_config_path
from slidercad.presets import resolve_preset

from slidercad_worker import discovery, library_isolation, schema
from slidercad_worker import errors as worker_errors
from slidercad_worker.state import WorkerState


class SetupError(Exception):
    """Configuration, invocation, or environment error mapped to CLI exit code 2."""


def _unique_library_id(base_slug: str, used_ids: set[str]) -> str:
    candidate = base_slug
    suffix = 2
    while candidate in used_ids:
        candidate = f"{base_slug}-{suffix}"
        suffix += 1
    used_ids.add(candidate)
    return candidate


def _normalize_library_entry(raw: Mapping[str, Any]) -> dict[str, Any] | None:
    raw_path = str(raw.get("path") or "").strip()
    if not raw_path:
        return None
    try:
        resolved = Path(raw_path).expanduser().resolve()
    except OSError:
        resolved = Path(raw_path).expanduser()
    lib_id = str(raw.get("id") or "").strip() or library_isolation.slugify_library_id(
        str(raw.get("name") or "").strip() or resolved.name
    )
    lib_name = str(raw.get("name") or "").strip() or resolved.name or lib_id
    return {
        "id": lib_id,
        "name": lib_name,
        "path": str(resolved),
        "read_only": bool(raw.get("read_only", False)),
    }


def load_configured_libraries(config_path: Path | None = None) -> list[dict[str, Any]]:
    """Read SliderCAD's configured libraries matching Go's `librarySpecs(cfg)`."""
    if config_path is None:
        env_libs = os.environ.get("SLIDERCAD_LIBRARIES_JSON", "").strip()
        if env_libs:
            try:
                parsed = json.loads(env_libs)
            except ValueError as exc:
                raise SetupError(f"Invalid SLIDERCAD_LIBRARIES_JSON: {exc}") from exc
            if not isinstance(parsed, list):
                raise SetupError("SLIDERCAD_LIBRARIES_JSON must be a JSON array")
            out: list[dict[str, Any]] = []
            for item in parsed:
                if isinstance(item, Mapping):
                    norm = _normalize_library_entry(item)
                    if norm is not None:
                        out.append(norm)
            return out

    cfg_file = config_path
    if cfg_file is None:
        env_cfg = os.environ.get("SLIDERCAD_CONFIG_PATH", "").strip()
        cfg_file = Path(env_cfg).expanduser() if env_cfg else _slidercad_config_path()

    try:
        raw_cfg = json.loads(cfg_file.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError):
        return []
    if not isinstance(raw_cfg, dict):
        return []

    out = []
    for item in raw_cfg.get("libraries") or []:
        if isinstance(item, Mapping):
            norm = _normalize_library_entry(item)
            if norm is not None:
                out.append(norm)
    return out


# Library roots this run took to be a file's own folder because nothing better was known. A
# CLI run builds one workspace, so build_workspace resets this and import_error_message reads it.
_guessed_roots: set[Path] = set()


def import_error_message(exc: BaseException, lib_root: Path) -> str:
    """One line for a model that failed to import, naming --library when its root was a guess.

    A guessed root is the file's own folder, so `from components...` style imports of folders
    beside it fail; the worker's own hint cannot know the root was guessed.
    """
    message = f"{type(exc).__name__}: {exc}"
    if isinstance(exc, ModuleNotFoundError) and lib_root in _guessed_roots:
        message += (
            f" (no library SliderCAD knows holds this file and no library.json was found above it, so"
            f" {lib_root.name or lib_root} was taken as the library root; pass --library DIR to name the"
            f" library folder)"
        )
    return message


def find_ad_hoc_library_root(target: Path) -> Path:
    """Root for a target outside every configured library: nearest ancestor with library.json, else target/parent."""
    start = target if target.is_dir() else target.parent
    for candidate in (start, *start.parents):
        if (candidate / "library.json").is_file():
            return candidate
    return start


def _entry_for_dir(root: Path, used_ids: set[str]) -> dict[str, Any]:
    manifest, _ = library_isolation.parse_library_manifest(root)
    base_slug = library_isolation.slugify_library_id(manifest.get("id") or root.name)
    lib_id = _unique_library_id(base_slug, used_ids)
    return {
        "id": lib_id,
        "name": root.name or lib_id,
        "path": str(root),
        "read_only": False,
    }


def build_workspace(
    targets: Sequence[str | Path],
    extra_libraries: Sequence[str | Path] = (),
    *,
    config_path: Path | None = None,
) -> tuple[WorkerState, list[Path]]:
    """Build a configured `WorkerState` and resolved target paths for CLI commands."""
    _guessed_roots.clear()
    resolved_extras: list[Path] = []
    for raw_lib in extra_libraries:
        p = Path(raw_lib).expanduser()
        if not p.exists() or not p.is_dir():
            raise SetupError(f"Library folder not found: {raw_lib}")
        resolved_extras.append(p.resolve())

    resolved_targets: list[Path] = []
    for raw_target in targets:
        p = Path(raw_target).expanduser()
        if not p.exists():
            raise SetupError(f"Path not found: {raw_target}")
        resolved_targets.append(p.resolve())

    libraries: list[dict[str, Any]] = []
    seen_roots: set[Path] = set()
    used_ids: set[str] = set()

    for entry in load_configured_libraries(config_path):
        root = Path(entry["path"])
        if root in seen_roots:
            continue
        seen_roots.add(root)
        lib_id = _unique_library_id(entry["id"], used_ids)
        libraries.append({**entry, "id": lib_id})

    for extra_root in resolved_extras:
        if extra_root in seen_roots:
            continue
        seen_roots.add(extra_root)
        libraries.append(_entry_for_dir(extra_root, used_ids))

    known_roots = [Path(lib["path"]) for lib in libraries]
    for target in resolved_targets:
        if library_isolation.path_is_within(target, known_roots):
            continue
        ad_hoc_root = find_ad_hoc_library_root(target)
        if target.is_file() and not (ad_hoc_root / "library.json").is_file():
            _guessed_roots.add(ad_hoc_root)
        if ad_hoc_root not in seen_roots:
            seen_roots.add(ad_hoc_root)
            known_roots.append(ad_hoc_root)
            libraries.append(_entry_for_dir(ad_hoc_root, used_ids))

    state = WorkerState(libraries)
    return state, resolved_targets


def _iter_helper_files(target_dir: Path, lib_root: Path) -> list[Path]:
    """Find `__role__ = "helper"` Python files under `target_dir`, matching discovery's skip rules."""
    return [
        p
        for p in discovery.iter_model_files(target_dir, library_root=lib_root)
        if discovery.read_declared_role(p) == discovery.HELPER_ROLE
    ]


def find_owning_library(state: WorkerState, path: Path) -> dict[str, Any] | None:
    best: dict[str, Any] | None = None
    best_depth = -1
    for lib in state.libraries:
        root = Path(lib["root"])
        if library_isolation.path_is_within(path, [root]) and len(root.parts) > best_depth:
            best = lib
            best_depth = len(root.parts)
    return best


def _non_model_entry(
    kind: str,
    path: Path,
    lib_root: Path,
    lib_id: str,
) -> dict[str, Any]:
    rel = path.relative_to(lib_root).as_posix() if library_isolation.path_is_within(path, [lib_root]) else path.name
    return {
        "kind": kind,
        "path": path,
        "rel_path": rel,
        "library_id": lib_id,
        "lib_root": lib_root,
    }


def resolve_targets(state: WorkerState, targets: Sequence[Path]) -> list[dict[str, Any]]:
    """Expand CLI target paths into ordered model/helper entries (each with `kind`, `path`, `meta?`)."""
    models_by_path: dict[Path, dict[str, Any]] = {}
    ordered_models: list[dict[str, Any]] = []
    for meta in state.models.values():
        resolved = Path(meta["path"]).resolve()
        models_by_path.setdefault(resolved, meta)
        ordered_models.append(meta)

    entries: list[dict[str, Any]] = []
    seen_paths: set[Path] = set()

    for target in targets:
        if target.is_dir():
            lib = find_owning_library(state, target)
            lib_root = Path(lib["root"]) if lib is not None else target
            lib_id = str(lib["id"]) if lib is not None else ""
            for meta in ordered_models:
                p = Path(meta["path"]).resolve()
                if p not in seen_paths and library_isolation.path_is_within(p, [target]):
                    seen_paths.add(p)
                    entries.append({"kind": "model", "path": p, "meta": meta, "lib_root": lib_root})
            for helper_path in _iter_helper_files(target, lib_root):
                resolved_helper = helper_path.resolve()
                if resolved_helper not in seen_paths and resolved_helper not in models_by_path:
                    seen_paths.add(resolved_helper)
                    entries.append(_non_model_entry("helper", resolved_helper, lib_root, lib_id))
            continue

        if target in seen_paths:
            continue
        seen_paths.add(target)
        lib = find_owning_library(state, target)
        lib_root = Path(lib["root"]) if lib is not None else target.parent
        lib_id = str(lib["id"]) if lib is not None else ""
        meta = models_by_path.get(target)
        if meta is not None:
            entries.append({"kind": "model", "path": target, "meta": meta, "lib_root": lib_root})
        elif target.suffix == ".py" and discovery.read_declared_role(target) == discovery.HELPER_ROLE:
            entries.append(_non_model_entry("helper", target, lib_root, lib_id))
        else:
            entries.append(_non_model_entry("unknown", target, lib_root, lib_id))

    return entries


def read_presets_file(presets_path: Path) -> tuple[dict[str, Any] | None, str]:
    """Read a presets.json file, returning ({}, '') when absent or (None, error) when invalid."""
    if not presets_path.is_file():
        return {}, ""
    try:
        raw = json.loads(presets_path.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError) as exc:
        return None, f"Invalid JSON in {presets_path.name}: {exc}"
    if not isinstance(raw, dict):
        return None, f"{presets_path.name} must hold a JSON object"
    return raw, ""


def collect_component_bundles(
    state: WorkerState,
    fields: Sequence[Mapping[str, Any]],
    components: dict[str, dict[str, Any]] | None = None,
) -> dict[str, dict[str, Any]]:
    """Build the `components` bundle mapping expected by `slidercad.presets` for every linked group."""
    bundles = components if components is not None else {}
    for _, node in schema.iter_component_links(fields):
        comp_id = str(node["component_id"])
        if comp_id in bundles:
            continue
        # Reserve slot first to break any recursive self-reference.
        bundle: dict[str, Any] = {"defaults": {}, "fields": [], "presets": [], "role": ""}
        bundles[comp_id] = bundle
        comp_schema = state.get_schema(comp_id)
        comp_meta = comp_schema.get("model") or {}
        presets_path = Path(str(comp_meta["presets_path"]))
        presets_doc, err = read_presets_file(presets_path)
        if err or presets_doc is None:
            raise ValueError(f"{comp_id}: {err}")
        raw_presets = presets_doc.get("presets") or {}
        if not isinstance(raw_presets, Mapping):
            raise TypeError(f"{comp_id}: 'presets' in {presets_path.name} must be an object")
        bundle["defaults"] = comp_schema.get("defaults") or {}
        bundle["fields"] = comp_schema.get("fields") or []
        bundle["role"] = str(comp_meta.get("role") or "")
        bundle["presets"] = [
            {**entry, "key": str(key)} for key, entry in raw_presets.items() if isinstance(entry, Mapping)
        ]
        collect_component_bundles(state, bundle["fields"], bundles)
    return bundles


def spec_candidates(
    fields: Sequence[Mapping[str, Any]], bundles: Mapping[str, Mapping[str, Any]]
) -> dict[str, dict[str, dict[str, Any]]]:
    """Every preset of each spec group that filters them or has an Auto, as the app offers them."""
    return {
        group_path: {str(p["key"]): dict(p.get("params") or {}) for p in bundles[node["component_id"]]["presets"]}
        for group_path, node in schema.iter_component_links(fields)
        if node.get("component_role") == "spec" and {"compatible", "preset"} & set(node.get("dynamic") or ())
    }


def display_path(py_path: Path, lib_root: Path | None = None) -> str:
    """Format a file path cleanly relative to cwd or its library root when possible."""
    resolved = py_path.resolve()
    try:
        return resolved.relative_to(Path.cwd().resolve()).as_posix()
    except ValueError:
        pass
    if lib_root is not None:
        try:
            return resolved.relative_to(lib_root.resolve()).as_posix()
        except ValueError:
            pass
    return resolved.as_posix()


def format_build_error(exc: Exception) -> str:
    """Format a build or export exception, leading with any plain-words OCCT summary."""
    try:
        sentence = worker_errors.describe_build_error(exc)
        if isinstance(sentence, str) and sentence.strip():
            return f"{sentence.strip()} ({type(exc).__name__}: {exc})"
    except Exception:
        pass
    return f"{type(exc).__name__}: {exc}"


def resolve_single_model(state: WorkerState, target: Path) -> tuple[dict[str, Any], Path]:
    """Resolve a single model file target into `(meta, lib_root)`, raising SetupError otherwise."""
    if target.is_dir():
        raise SetupError(f"Expected a model file, got a directory: {target}")
    entries = resolve_targets(state, [target])
    if not entries:
        raise SetupError(f"Model file not found: {target}")
    entry = entries[0]
    if entry.get("kind") != "model" or "meta" not in entry:
        if entry.get("kind") == "helper":
            raise SetupError(f"Helper modules cannot be built or exported: {target}")
        raise SetupError(f"Not a SliderCAD model file: {target}")
    return entry["meta"], entry["lib_root"]


def resolve_model_cases(
    state: WorkerState,
    meta: Mapping[str, Any],
    *,
    preset_key: str | None = None,
    all_presets: bool = False,
) -> list[tuple[str, dict[str, Any]]]:
    """Resolve `(preset_key, params_dict)` pairs for a model, matching SliderCAD's preset engine."""
    if meta.get("parse_error"):
        raise ValueError(str(meta["parse_error"]))
    if meta.get("role") == "spec":
        raise ValueError("A spec holds values only and has no 3D geometry.")
    if meta.get("parametric") is False:
        if preset_key is not None and preset_key != "base":
            raise ValueError("Plain scripts do not have presets.")
        return [("base", {})]

    model_id = str(meta["id"])
    schema_payload = state.get_schema(model_id)
    defaults = schema_payload.get("defaults") or {}
    fields = schema_payload.get("fields") or []

    presets_path = Path(str(meta["presets_path"]))
    presets_doc, err = read_presets_file(presets_path)
    if err or presets_doc is None:
        raise ValueError(err or f"Failed to read {presets_path.name}")
    raw_presets = presets_doc.get("presets") or {}
    if not isinstance(raw_presets, Mapping):
        raise TypeError(f"'presets' in {presets_path.name} must be a JSON object")

    components = collect_component_bundles(state, fields)

    if all_presets:
        cases: list[tuple[str, dict[str, Any]]] = [
            ("base", resolve_preset(defaults, fields, None, components)),
        ]
        for key, entry in raw_presets.items():
            if isinstance(entry, Mapping):
                cases.append((str(key), resolve_preset(defaults, fields, entry, components)))
        return cases

    if preset_key is None or preset_key == "base":
        return [("base", resolve_preset(defaults, fields, None, components))]

    if preset_key not in raw_presets:
        available = ", ".join(["base", *(str(k) for k in raw_presets)])
        raise ValueError(f"Unknown preset {preset_key!r} (available: {available})")
    entry = raw_presets[preset_key]
    if not isinstance(entry, Mapping):
        raise TypeError(f"Preset {preset_key!r} in {presets_path.name} must be a JSON object")
    return [(preset_key, resolve_preset(defaults, fields, entry, components))]


def model_tier(meta: Mapping[str, Any]) -> str:
    """Return 'tier3', 'tier2', 'tier1', or 'unknown' from discovery metadata."""
    parametric = meta.get("parametric")
    if parametric is False:
        return "tier1"
    if parametric is True:
        if meta.get("params_class"):
            return "tier3"
        if meta.get("entrypoint"):
            return "tier2"
    return "unknown"
