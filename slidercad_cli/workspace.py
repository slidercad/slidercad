"""Library resolution, config loading, and target discovery for slidercad_cli."""

from __future__ import annotations

import json
import os
import re
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad.libraries import _slidercad_config_path

from slidercad_worker import discovery, library_isolation
from slidercad_worker import presets as worker_presets
from slidercad_worker.state import WorkerState


class SetupError(Exception):
    """Configuration, invocation, or environment error mapped to CLI exit code 2."""


def _slugify_library_id(raw: str) -> str:
    slug = re.sub(r"[^a-z0-9]+", "-", str(raw).strip().lower()).strip("-")
    return slug or "library"


def _unique_library_id(base_slug: str, used_ids: set[str]) -> str:
    candidate = base_slug
    suffix = 2
    while candidate in used_ids:
        candidate = f"{base_slug}-{suffix}"
        suffix += 1
    used_ids.add(candidate)
    return candidate


def _path_is_within(candidate: Path, root: Path) -> bool:
    try:
        candidate.relative_to(root)
        return True
    except ValueError:
        return False


def _normalize_library_entry(raw: Mapping[str, Any]) -> dict[str, Any] | None:
    raw_path = str(raw.get("path") or "").strip()
    if not raw_path:
        return None
    try:
        resolved = Path(raw_path).expanduser().resolve()
    except OSError:
        resolved = Path(raw_path).expanduser()
    lib_id = str(raw.get("id") or "").strip() or _slugify_library_id(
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


def find_ad_hoc_library_root(target: Path) -> Path:
    """Root for a target outside every configured library: nearest ancestor with library.json, else target/parent."""
    start = target if target.is_dir() else target.parent
    for candidate in (start, *start.parents):
        if (candidate / "library.json").is_file():
            return candidate
    return start


def _entry_for_dir(root: Path, used_ids: set[str]) -> dict[str, Any]:
    manifest, _ = library_isolation.parse_library_manifest(root)
    base_slug = _slugify_library_id(manifest.get("id") or root.name)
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
        if any(_path_is_within(target, root) for root in known_roots):
            continue
        ad_hoc_root = find_ad_hoc_library_root(target)
        if ad_hoc_root not in seen_roots:
            seen_roots.add(ad_hoc_root)
            known_roots.append(ad_hoc_root)
            libraries.append(_entry_for_dir(ad_hoc_root, used_ids))

    state = WorkerState(libraries)
    state.discover_models()
    return state, resolved_targets


def _iter_helper_files(target_dir: Path, lib_root: Path) -> list[Path]:
    """Find `__role__ = "helper"` Python files under `target_dir`, matching discovery's skip rules."""
    helpers: list[Path] = []
    for dirpath, dirnames, filenames in os.walk(target_dir):
        current = Path(dirpath)
        skip = (
            discovery.ALWAYS_SKIP_DIRS | discovery.ROOT_ONLY_SKIP_DIRS
            if current == lib_root
            else discovery.ALWAYS_SKIP_DIRS
        )
        dirnames[:] = sorted(d for d in dirnames if d not in skip and not d.startswith("."))
        for fname in sorted(filenames):
            if not fname.endswith(".py") or fname.startswith("_") or fname == "setup.py":
                continue
            py_file = current / fname
            if discovery.read_declared_role(py_file) == discovery.HELPER_ROLE:
                helpers.append(py_file)
    return helpers


def _find_owning_library(state: WorkerState, path: Path) -> dict[str, Any] | None:
    best: dict[str, Any] | None = None
    best_depth = -1
    for lib in state.libraries:
        root = Path(lib["root"])
        if _path_is_within(path, root) and len(root.parts) > best_depth:
            best = lib
            best_depth = len(root.parts)
    return best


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
            lib = _find_owning_library(state, target)
            lib_root = Path(lib["root"]) if lib is not None else target
            lib_id = str(lib["id"]) if lib is not None else ""
            for meta in ordered_models:
                p = Path(meta["path"]).resolve()
                if p not in seen_paths and _path_is_within(p, target):
                    seen_paths.add(p)
                    entries.append({"kind": "model", "path": p, "meta": meta, "lib_root": lib_root})
            for helper_path in _iter_helper_files(target, lib_root):
                resolved_helper = helper_path.resolve()
                if resolved_helper not in seen_paths and resolved_helper not in models_by_path:
                    seen_paths.add(resolved_helper)
                    rel = resolved_helper.relative_to(lib_root).as_posix()
                    entries.append(
                        {
                            "kind": "helper",
                            "path": resolved_helper,
                            "rel_path": rel,
                            "library_id": lib_id,
                            "lib_root": lib_root,
                        }
                    )
            continue

        if target in seen_paths:
            continue
        seen_paths.add(target)
        lib = _find_owning_library(state, target)
        lib_root = Path(lib["root"]) if lib is not None else target.parent
        lib_id = str(lib["id"]) if lib is not None else ""
        meta = models_by_path.get(target)
        if meta is not None:
            entries.append({"kind": "model", "path": target, "meta": meta, "lib_root": lib_root})
        elif target.suffix == ".py" and discovery.read_declared_role(target) == discovery.HELPER_ROLE:
            rel = target.relative_to(lib_root).as_posix() if _path_is_within(target, lib_root) else target.name
            entries.append(
                {
                    "kind": "helper",
                    "path": target,
                    "rel_path": rel,
                    "library_id": lib_id,
                    "lib_root": lib_root,
                }
            )
        else:
            rel = target.relative_to(lib_root).as_posix() if _path_is_within(target, lib_root) else target.name
            entries.append(
                {
                    "kind": "unknown",
                    "path": target,
                    "rel_path": rel,
                    "library_id": lib_id,
                    "lib_root": lib_root,
                }
            )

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


def _walk_component_ids(fields: Sequence[Mapping[str, Any]]) -> list[str]:
    ids: list[str] = []
    for field in fields:
        ftype = field.get("type")
        if ftype == "group":
            comp_id = field.get("component_id")
            if isinstance(comp_id, str) and comp_id:
                ids.append(comp_id)
            ids.extend(_walk_component_ids(field.get("children") or ()))
        elif ftype == "list":
            item = field.get("item")
            if isinstance(item, Mapping) and item.get("type") == "group":
                comp_id = item.get("component_id")
                if isinstance(comp_id, str) and comp_id:
                    ids.append(comp_id)
                ids.extend(_walk_component_ids(item.get("children") or ()))
    return ids


def collect_component_bundles(
    state: WorkerState,
    fields: Sequence[Mapping[str, Any]],
    components: dict[str, dict[str, Any]] | None = None,
) -> dict[str, dict[str, Any]]:
    """Build the `components` bundle mapping expected by `slidercad.presets` for every linked group."""
    bundles = components if components is not None else {}
    for comp_id in _walk_component_ids(fields):
        if comp_id in bundles:
            continue
        # Reserve slot first to break any recursive self-reference.
        bundle: dict[str, Any] = {"defaults": {}, "fields": [], "presets": [], "role": ""}
        bundles[comp_id] = bundle
        comp_schema = state.get_schema(comp_id)
        comp_meta = comp_schema.get("model") or {}
        presets_path_raw = comp_meta.get("presets_path")
        if not presets_path_raw:
            presets_path = worker_presets.sidecar_path(
                Path(comp_meta["path"]).parent,
                Path(comp_meta["path"]).stem,
            )
        else:
            presets_path = Path(presets_path_raw)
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
