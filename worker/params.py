# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Structured parameter helpers for build123d dataclass models.

Produces standard ``dataclasses.Field.metadata`` consumed by SliderCAD
(``label``, ``description``, ``unit``, ``min``, ``max``, ``step``, ``when``,
``component_preset``) and optional root-class ``__default_preset__`` metadata
with zero external dependencies.
"""

from __future__ import annotations

from dataclasses import field, fields, is_dataclass, replace
import importlib.machinery
import importlib.util
import inspect
import json
import keyword
import os
from pathlib import Path
import re
import sys
import types
from typing import Any, Callable, Literal, TypeVar, Union, cast, get_args, get_origin, get_type_hints, overload

T = TypeVar("T")


def default_preset(
    label: str,
    *,
    desc: str | None = None,
) -> Callable[[type[T]], type[T]]:
    """Attach a friendly preset label and description to a root Params dataclass."""

    def _decorator(cls: type[T]) -> type[T]:
        meta: dict[str, str] = {"label": label.strip()}
        if desc is not None and desc.strip():
            meta["description"] = desc.strip()
        setattr(cls, "__default_preset__", meta)
        return cls

    return _decorator


def param(
    default: T,
    *,
    label: str | None = None,
    desc: str | None = None,
    item_label: str | None = None,
    unit: str | None = None,
    min: int | float | None = None,
    max: int | float | None = None,
    step: int | float | None = None,
    when: dict[str, Any] | None = None,
) -> T:
    """Define a parametric dataclass field with structured UI metadata."""
    meta: dict[str, Any] = {}
    if label is not None:
        meta["label"] = label
    if desc is not None:
        meta["description"] = desc
    if item_label is not None:
        meta["item_label"] = item_label
    if unit is not None:
        meta["unit"] = unit
    if min is not None:
        meta["min"] = min
    if max is not None:
        meta["max"] = max
    if step is not None:
        meta["step"] = step
    if when is not None:
        meta["when"] = when
    return cast(T, field(default=default, metadata=meta))


def param_list(
    factory: Callable[[], list[T]],
    *,
    label: str | None = None,
    desc: str | None = None,
    item_label: str | None = None,
    unit: str | None = None,
    min: int | float | None = None,
    max: int | float | None = None,
    step: int | float | None = None,
    when: dict[str, Any] | None = None,
) -> list[T]:
    """Define a list-of-items parameter field with structured UI metadata."""
    meta: dict[str, Any] = {}
    if label is not None:
        meta["label"] = label
    if desc is not None:
        meta["description"] = desc
    if item_label is not None:
        meta["item_label"] = item_label
    if unit is not None:
        meta["unit"] = unit
    if min is not None:
        meta["min"] = min
    if max is not None:
        meta["max"] = max
    if step is not None:
        meta["step"] = step
    if when is not None:
        meta["when"] = when
    return cast(list[T], field(default_factory=factory, metadata=meta))


def _load_component_preset_params(factory: Callable[[], Any], preset_key: str) -> dict[str, Any]:
    """Load sparse ``params`` for ``preset_key`` from the component's presets.json, or {}."""
    try:
        src = inspect.getsourcefile(factory)
    except Exception:
        src = None
    if not src:
        return {}
    src_path = Path(src).resolve()
    parent = src_path.parent
    presets_path = (
        parent / "presets.json"
        if parent.name == src_path.stem
        else parent / f"{src_path.stem}.presets.json"
    )
    if not presets_path.is_file():
        return {}
    try:
        data = json.loads(presets_path.read_text(encoding="utf-8-sig"))
    except Exception:
        return {}
    if not isinstance(data, dict):
        return {}
    presets = data.get("presets")
    if not isinstance(presets, dict):
        return {}
    entry = presets.get(preset_key)
    if not isinstance(entry, dict):
        return {}
    raw_params = entry.get("params")
    return dict(raw_params) if isinstance(raw_params, dict) else {}


def _unwrap_optional_type(tp: Any) -> Any:
    origin = get_origin(tp)
    if origin is Union or origin is types.UnionType:
        non_none = [a for a in get_args(tp) if a is not type(None)]
        if len(non_none) == 1:
            return non_none[0]
    return tp


def _apply_group_overrides(instance: T, overrides: dict[str, Any]) -> T:
    """Return a copy of ``instance`` with sparse ``overrides`` applied recursively."""
    if not is_dataclass(instance) or not isinstance(overrides, dict) or not overrides:
        return instance
    try:
        hints = get_type_hints(type(instance))
    except Exception:
        hints = {}

    updates: dict[str, Any] = {}
    for f in fields(instance):
        if f.name not in overrides:
            continue
        val = overrides[f.name]
        cur = getattr(instance, f.name)
        if is_dataclass(cur):
            if val is None:
                updates[f.name] = None
            elif isinstance(val, dict):
                updates[f.name] = _apply_group_overrides(cur, val)
        elif cur is None and isinstance(val, dict):
            unwrapped = _unwrap_optional_type(hints.get(f.name, f.type))
            if is_dataclass(unwrapped) and isinstance(unwrapped, type):
                updates[f.name] = _apply_group_overrides(unwrapped(), val)
        elif isinstance(cur, tuple) and isinstance(val, list):
            updates[f.name] = tuple(val)
        elif isinstance(cur, float) and isinstance(val, int) and not isinstance(val, bool):
            updates[f.name] = float(val)
        else:
            updates[f.name] = val

    return replace(instance, **updates) if updates else instance


def _build_group_instance(
    factory: Callable[[], T],
    preset_key: str,
    overrides: dict[str, Any] | None,
) -> T:
    """Instantiate ``factory()`` layered with optional ``preset_key`` and ``overrides``."""
    instance = factory()
    if preset_key:
        preset_params = _load_component_preset_params(factory, preset_key)
        if preset_params:
            instance = _apply_group_overrides(instance, preset_params)
    if overrides:
        instance = _apply_group_overrides(instance, overrides)
    return instance


@overload
def group(
    factory: Callable[[], T],
    *,
    enabled: Literal[True] = True,
    preset: str | None = None,
    params: dict[str, Any] | None = None,
    label: str | None = None,
    desc: str | None = None,
    when: dict[str, Any] | None = None,
) -> T: ...


@overload
def group(
    factory: Callable[[], T],
    *,
    enabled: Literal[False],
    preset: str | None = None,
    params: dict[str, Any] | None = None,
    label: str | None = None,
    desc: str | None = None,
    when: dict[str, Any] | None = None,
) -> T | None: ...


def group(
    factory: Callable[[], T],
    *,
    enabled: bool = True,
    preset: str | None = None,
    params: dict[str, Any] | None = None,
    label: str | None = None,
    desc: str | None = None,
    when: dict[str, Any] | None = None,
) -> Any:
    """Define a nested parameter-group dataclass field with optional UI metadata.

    Pass ``enabled=False`` on a nullable group (``T | None``) to make the section
    optional and disabled by default (``None``). Optionally pass ``preset`` (a
    component preset key from the component's ``presets.json``) and/or ``params``
    (sparse per-model overrides) to customize a shared component's defaults.
    """
    meta: dict[str, Any] = {}
    if label is not None:
        meta["label"] = label
    if desc is not None:
        meta["description"] = desc
    if when is not None:
        meta["when"] = when
    clean_preset = preset.strip() if isinstance(preset, str) else ""
    if clean_preset == "default":
        clean_preset = ""
    if clean_preset:
        meta["component_preset"] = clean_preset
    if not enabled:
        return field(default=None, metadata=meta)
    if not clean_preset and not params:
        return field(default_factory=factory, metadata=meta)
    overrides = dict(params) if params else None
    return field(
        default_factory=lambda: _build_group_instance(factory, clean_preset, overrides),
        metadata=meta,
    )


def _norm_ns_id(raw: Any) -> str:
    if not isinstance(raw, str):
        return ""
    s = re.sub(r"[^a-z0-9_]+", "_", raw.strip().lower()).strip("_")
    if not s or not s.isidentifier() or keyword.iskeyword(s):
        return ""
    return s


def _norm_lib_source(raw: Any) -> str:
    if not isinstance(raw, str):
        return ""
    s = raw.strip()
    if not s:
        return ""
    for prefix in ("https://", "http://", "ssh://", "git://"):
        if s.lower().startswith(prefix):
            s = s[len(prefix):]
            break
    if s.startswith("git@") and ":" in s:
        host, rest = s[4:].split(":", 1)
        s = f"{host}/{rest}"
    s = s.rstrip("/")
    if s.lower().endswith(".git"):
        s = s[:-4]
    return s.rstrip("/").lower()


def _slidercad_config_path() -> Path:
    if sys.platform == "win32":
        base = os.environ.get("APPDATA") or str(Path.home() / "AppData" / "Roaming")
        return Path(base) / "slidercad" / "config.json"
    if sys.platform == "darwin":
        return Path.home() / "Library" / "Application Support" / "slidercad" / "config.json"
    base = os.environ.get("XDG_CONFIG_HOME") or str(Path.home() / ".config")
    return Path(base) / "slidercad" / "config.json"


def _read_lib_manifest(root: Path) -> dict[str, Any]:
    manifest_path = root / "library.json"
    if not manifest_path.is_file():
        return {"id": "", "source": "", "requires": []}
    try:
        raw = json.loads(manifest_path.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError):
        return {"id": "", "source": "", "requires": []}
    if not isinstance(raw, dict):
        return {"id": "", "source": "", "requires": []}
    manifest_id = _norm_ns_id(raw.get("id"))
    source = _norm_lib_source(raw.get("source"))
    requires: list[dict[str, str]] = []
    for item in raw.get("requires") or []:
        if not isinstance(item, dict):
            continue
        req_id = _norm_ns_id(item.get("id"))
        req_source = _norm_lib_source(item.get("source"))
        repo_alias = _norm_ns_id(req_source.rsplit("/", 1)[-1]) if req_source else ""
        alias = _norm_ns_id(item.get("as")) or req_id or repo_alias
        if alias and (req_id or req_source):
            requires.append({"id": req_id, "source": req_source, "alias": alias})
    return {"id": manifest_id, "source": source, "requires": requires}


def _dir_has_py(directory: Path) -> bool:
    if not directory.is_dir():
        return False
    for _dirpath, dirnames, filenames in os.walk(directory):
        dirnames[:] = [d for d in dirnames if not d.startswith(".") and d != "__pycache__"]
        if any(f.lower().endswith((".py", ".pyi", ".so", ".pyd")) for f in filenames):
            return True
    return False


def _has_local_module(root: Path | None, alias: str) -> bool:
    if root is None or not alias:
        return False
    base = root / alias
    return base.with_suffix(".py").is_file() or (base / "__init__.py").is_file() or _dir_has_py(base)


def _looks_like_library(directory: Path) -> bool:
    if (directory / "library.json").is_file():
        return True
    if (directory / "utils" / "params.py").is_file():
        return True
    if (directory / "components").is_dir() or (directory / "models").is_dir():
        return True
    try:
        return any(
            child.is_file() and child.suffix == ".py" and not child.name.startswith("_")
            for child in directory.iterdir()
        )
    except OSError:
        return False


def _find_current_library_root(caller_file: str | Path | None) -> Path | None:
    if caller_file is None:
        frame = inspect.currentframe()
        try:
            caller = frame.f_back if frame is not None else None
            caller_file = caller.f_code.co_filename if caller is not None else ""
        finally:
            del frame
    if not caller_file:
        return None
    start = Path(caller_file).expanduser().resolve()
    if start.is_file():
        start = start.parent
    for candidate in (start, *start.parents):
        if (candidate / "library.json").is_file() or (candidate / "utils").is_dir() or (candidate / ".git").exists():
            return candidate
    return start


def _install_namespace_pkg(alias: str, root: Path, *, active_root: Path | None = None) -> bool:
    stdlib_names = getattr(sys, "stdlib_module_names", frozenset())
    if not alias or alias in stdlib_names:
        return False
    if _has_local_module(active_root, alias):
        return False
    existing = sys.modules.get(alias)
    if existing is not None:
        if not getattr(existing, "__slidercad_library_namespace__", False):
            return False
    elif importlib.util.find_spec(alias) is not None:
        return False
    loc = str(root)
    spec = importlib.machinery.ModuleSpec(alias, loader=None, is_package=True)
    spec.submodule_search_locations = [loc]
    mod = importlib.util.module_from_spec(spec)
    mod.__path__ = [loc]
    setattr(mod, "__slidercad_library_namespace__", True)
    sys.modules[alias] = mod
    return True


def register_libraries(
    caller_file: str | Path | None = None,
    *,
    aliases: dict[str, str | Path] | None = None,
) -> dict[str, Path]:
    """Register sibling or configured SliderCAD libraries for standalone CLI execution.

    Resolves dependencies declared in ``library.json`` via explicit ``aliases``,
    ``SLIDERCAD_LIB_<ALIAS>`` environment variables, SliderCAD's ``config.json``,
    and sibling folders, then binds each namespace in ``sys.modules``.
    """
    if caller_file is None:
        frame = inspect.currentframe()
        try:
            caller = frame.f_back if frame is not None else None
            caller_file = caller.f_code.co_filename if caller is not None else ""
        finally:
            del frame
    current_root = _find_current_library_root(caller_file)
    candidates: list[dict[str, Any]] = []
    seen_roots: set[Path] = set()

    def _add_candidate(path: Path, cfg_id: str = "", *, is_library: bool = True) -> None:
        try:
            resolved = path.expanduser().resolve()
        except OSError:
            return
        if not resolved.is_dir() or resolved == current_root or resolved in seen_roots:
            return
        seen_roots.add(resolved)
        manifest = _read_lib_manifest(resolved)
        ns = manifest["id"] or _norm_ns_id(cfg_id) or _norm_ns_id(resolved.name)
        candidates.append(
            {
                "root": resolved,
                "cfg_id": _norm_ns_id(cfg_id),
                "manifest_id": manifest["id"],
                "source": manifest["source"],
                "default_ns": ns,
                "is_library": is_library,
            }
        )

    cfg_path = _slidercad_config_path()
    if cfg_path.is_file():
        try:
            cfg = json.loads(cfg_path.read_text(encoding="utf-8-sig"))
        except (OSError, ValueError):
            cfg = {}
        if isinstance(cfg, dict):
            for entry in cfg.get("libraries") or []:
                if isinstance(entry, dict) and entry.get("path"):
                    _add_candidate(Path(str(entry["path"])), str(entry.get("id") or ""), is_library=True)

    if current_root is not None and current_root.parent.is_dir():
        try:
            for child in sorted(current_root.parent.iterdir()):
                if child.is_dir() and not child.name.startswith("."):
                    _add_candidate(child, is_library=_looks_like_library(child))
        except OSError:
            pass

    resolved_aliases: dict[str, Path] = {}

    if aliases:
        for raw_alias, raw_path in aliases.items():
            alias = _norm_ns_id(raw_alias)
            if not alias:
                continue
            target = Path(raw_path).expanduser().resolve()
            if target.is_dir() and _install_namespace_pkg(alias, target, active_root=current_root):
                resolved_aliases[alias] = target

    if current_root is not None:
        manifest = _read_lib_manifest(current_root)
        for req in manifest["requires"]:
            alias = req["alias"]
            if alias in resolved_aliases:
                continue
            env_path = os.environ.get(f"SLIDERCAD_LIB_{alias.upper()}") or (
                os.environ.get(f"SLIDERCAD_LIB_{req['id'].upper()}") if req["id"] else ""
            )
            if env_path:
                target = Path(env_path).expanduser().resolve()
                if target.is_dir() and _install_namespace_pkg(alias, target, active_root=current_root):
                    resolved_aliases[alias] = target
                    continue
            req_source = req["source"]
            req_id = req["id"]
            source_matches: list[dict[str, Any]] = []
            id_matches: list[dict[str, Any]] = []
            for c in candidates:
                if req_source and c["source"]:
                    if req_source == c["source"]:
                        source_matches.append(c)
                    continue
                if req_id and req_id in {c["manifest_id"], c["default_ns"], c["cfg_id"]}:
                    id_matches.append(c)
            matches = source_matches if source_matches else id_matches
            if len(matches) == 1 and _install_namespace_pkg(
                alias, matches[0]["root"], active_root=current_root
            ):
                resolved_aliases[alias] = matches[0]["root"]

    by_ns: dict[str, list[dict[str, Any]]] = {}
    for cand in candidates:
        if not cand["is_library"]:
            continue
        ns = cand["default_ns"]
        if ns:
            by_ns.setdefault(ns, []).append(cand)
    for ns, group in by_ns.items():
        if ns in resolved_aliases or len(group) != 1:
            continue
        if _install_namespace_pkg(ns, group[0]["root"], active_root=current_root):
            resolved_aliases[ns] = group[0]["root"]

    return resolved_aliases
