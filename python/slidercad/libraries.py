# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Cross-library namespace resolution for standalone SliderCAD model execution."""

from __future__ import annotations

import importlib.machinery
import importlib.util
import inspect
import json
import keyword
import os
import re
import sys
from pathlib import Path
from typing import Any

from . import _library_imports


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
            s = s[len(prefix) :]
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


def _configured_libraries() -> list[tuple[Path, str]]:
    """Libraries registered in SliderCAD's config.json, as (resolved root, configured id)."""
    try:
        cfg = json.loads(_slidercad_config_path().read_text(encoding="utf-8-sig"))
    except (OSError, ValueError):
        return []
    if not isinstance(cfg, dict):
        return []
    found: list[tuple[Path, str]] = []
    for entry in cfg.get("libraries") or []:
        if not isinstance(entry, dict) or not entry.get("path"):
            continue
        try:
            found.append((Path(str(entry["path"])).expanduser().resolve(), str(entry.get("id") or "")))
        except OSError:
            continue
    return found


def _looks_like_library(directory: Path) -> bool:
    """Whether a sibling folder is a model library: it declares one, or holds Python near its top.

    Folder names are never consulted, since a library may organise its files however it likes.
    """
    if (directory / "library.json").is_file():
        return True
    try:
        for child in directory.iterdir():
            if child.name.startswith((".", "_")):
                continue
            if child.is_file() and child.suffix == ".py":
                return True
            if child.is_dir() and any(f.suffix == ".py" and f.is_file() for f in child.iterdir()):
                return True
    except OSError:
        return False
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
    raw_str = str(caller_file)
    if raw_str.startswith("<") and raw_str.endswith(">"):
        return None
    start = Path(raw_str).expanduser().resolve()
    if start.is_file():
        start = start.parent
    # A library registered in SliderCAD is the same library here as in the app: the innermost
    # one holding the file, if libraries nest.
    registered = [root for root, _ in _configured_libraries() if root == start or root in start.parents]
    if registered:
        return max(registered, key=lambda root: len(root.parts))
    # Otherwise the nearest folder that declares a library, then the repository holding the file.
    # Folder names inside a library never decide where it starts.
    for marker in ("library.json", ".git"):
        for candidate in (start, *start.parents):
            if (candidate / marker).exists():
                return candidate
    return start


def _ensure_on_sys_path(root: Path) -> None:
    root_str = str(root)
    norm_root = os.path.normcase(os.path.normpath(root_str))
    for existing in sys.path:
        if existing and os.path.normcase(os.path.normpath(existing)) == norm_root:
            return
    sys.path.append(root_str)


def _install_namespace_pkg(alias: str, root: Path, *, active_root: Path | None = None) -> bool:
    stdlib_names = getattr(sys, "stdlib_module_names", frozenset())
    if not alias or alias in stdlib_names:
        return False
    if _has_local_module(active_root, alias):
        return False
    existing = sys.modules.get(alias)
    if existing is not None:
        if not getattr(existing, _library_imports.NAMESPACE_MARKER, False):
            return False
    elif importlib.util.find_spec(alias) is not None:
        return False
    loc = str(root)
    spec = importlib.machinery.ModuleSpec(alias, loader=None, is_package=True)
    spec.submodule_search_locations = [loc]
    mod = importlib.util.module_from_spec(spec)
    mod.__path__ = [loc]
    setattr(mod, _library_imports.NAMESPACE_MARKER, True)
    sys.modules[alias] = mod
    return True


def _prefer_configured(candidates: list[dict[str, Any]]) -> list[dict[str, Any]]:
    """Narrow several copies of one library to those registered in SliderCAD.

    A machine can hold the copy SliderCAD downloaded and a checkout of the same library beside
    the one being worked on. The app uses the registered copy, so a standalone run does too.
    """
    configured = [c for c in candidates if c["configured"]]
    return configured or candidates


def register_libraries(
    caller_file: str | Path | None = None,
    *,
    aliases: dict[str, str | Path] | None = None,
) -> dict[str, Path]:
    """Register the current library root and sibling/configured SliderCAD libraries.

    Appends the active library root to ``sys.path`` (so a library's files can import each other
    by plain name, ``from parts.clip import ...``, during standalone ``python model.py`` runs).
    The root is the library registered in SliderCAD that holds the calling file, else the
    nearest folder with a ``library.json``, else the git repository holding it. It then
    resolves dependencies declared in ``library.json`` via explicit ``aliases``,
    ``SLIDERCAD_LIB_<ALIAS>`` environment variables, SliderCAD's ``config.json``,
    and sibling folders, then binds each namespace in ``sys.modules``. Code loaded through a
    namespace resolves its own plain imports inside its own library, exactly as SliderCAD
    does, so another library's files work here the same way they do in the app.

    Inside SliderCAD's worker process (which manages library roots and per-consumer
    namespaces directly), this function is a safe no-op returning ``{}``.
    """
    if getattr(sys, "_slidercad_worker", False):
        return {}
    frame = inspect.currentframe()
    try:
        caller = frame.f_back if frame is not None else None
        caller_name = caller.f_globals.get("__name__", "") if caller is not None else ""
        if isinstance(caller_name, str) and _library_imports._library_namespace(caller_name) is not None:
            return {}
        if caller_file is None:
            caller_file = caller.f_code.co_filename if caller is not None else ""
    finally:
        del frame
    current_root = _find_current_library_root(caller_file)
    if current_root is not None and current_root.is_dir():
        _ensure_on_sys_path(current_root)

    candidates: list[dict[str, Any]] = []
    seen_roots: set[Path] = set()

    def _add_candidate(path: Path, cfg_id: str = "", *, is_library: bool = True, configured: bool = False) -> None:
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
                "configured": configured,
            }
        )

    for root, cfg_id in _configured_libraries():
        _add_candidate(root, cfg_id, is_library=True, configured=True)

    if current_root is not None:
        try:
            if current_root.parent.is_dir():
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
            matches = _prefer_configured(source_matches or id_matches)
            if len(matches) == 1 and _install_namespace_pkg(alias, matches[0]["root"], active_root=current_root):
                resolved_aliases[alias] = matches[0]["root"]

    by_ns: dict[str, list[dict[str, Any]]] = {}
    for cand in candidates:
        if not cand["is_library"]:
            continue
        ns = cand["default_ns"]
        if ns:
            by_ns.setdefault(ns, []).append(cand)
    for ns, group in by_ns.items():
        group = _prefer_configured(group)
        if ns in resolved_aliases or len(group) != 1:
            continue
        if _install_namespace_pkg(ns, group[0]["root"], active_root=current_root):
            resolved_aliases[ns] = group[0]["root"]

    # A library imported by namespace keeps resolving its own imports inside itself.
    roots = [*resolved_aliases.values(), *([current_root] if current_root is not None else [])]
    _library_imports.install(roots, merge=True)
    return resolved_aliases
