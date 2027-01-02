# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Cross-library namespace resolution for standalone SliderCAD model execution."""

from __future__ import annotations

import importlib.util
import json
import os
import sys
from pathlib import Path
from types import FrameType
from typing import Any

from . import _library_imports
from ._manifest import libraries_meeting, namespace_id, read_manifest


def _slidercad_config_path() -> Path:
    if sys.platform == "win32":
        base = os.environ.get("APPDATA") or str(Path.home() / "AppData" / "Roaming")
        return Path(base) / "slidercad" / "config.json"
    if sys.platform == "darwin":
        return Path.home() / "Library" / "Application Support" / "slidercad" / "config.json"
    base = os.environ.get("XDG_CONFIG_HOME") or str(Path.home() / ".config")
    return Path(base) / "slidercad" / "config.json"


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


def caller_frame() -> FrameType | None:
    """The frame that called the function this is used in, for finding out whose library that is."""
    # Taken from 1, not currentframe(): a frame held in its own local is a reference cycle.
    return sys._getframe(1).f_back


def _find_current_library_root(caller_file: str | Path) -> Path | None:
    """The library that holds ``caller_file``, or None for code that is in no file."""
    if not caller_file:
        return None
    raw_str = str(caller_file)
    if raw_str.startswith("<") and raw_str.endswith(">"):
        return None
    start = Path(raw_str).expanduser().resolve()
    if start.is_file():
        start = start.parent
    # A library registered in SliderCAD is the same library here as in the app: the innermost
    # one holding the file, if libraries nest. SliderCAD's worker says which libraries it has, as
    # they may come from another config.json than the user's.
    registered = {root for root, _ in _configured_libraries()}
    for candidate in (start, *start.parents):
        if candidate in registered or _library_imports.is_library_root(candidate):
            return candidate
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
    sys.modules[alias] = _library_imports.namespace_package(alias, [root])
    return True


def _other_libraries(current_root: Path | None) -> list[dict[str, Any]]:
    """What a script could import from: the libraries registered in SliderCAD, then the folders beside its own.

    A folder that is no library is kept with ``is_library`` False: only a ``requires`` entry can mean it.
    """
    places = [(root, library_id, True) for root, library_id in _configured_libraries()]
    if current_root is not None:
        places.extend((folder, "", False) for folder in _visible_entries(current_root.parent))
    found: dict[Path, dict[str, Any]] = {}
    for place, library_id, configured in places:
        try:
            root = place.resolve()
            if root == current_root or root in found or not root.is_dir():
                continue
            manifest, _ = read_manifest(root)
            found[root] = {
                "root": root,
                "id": library_id,
                "manifest_id": manifest["id"],
                "source": manifest["source"],
                "default_namespace": manifest["id"] or namespace_id(library_id) or namespace_id(root.name),
                "is_library": configured or _looks_like_library(root),
                "configured": configured,
            }
        except OSError:
            continue  # It cannot be read, so nothing can be imported from it.
    return list(found.values())


def _visible_entries(folder: Path) -> list[Path]:
    try:
        return sorted(entry for entry in folder.iterdir() if not entry.name.startswith("."))
    except OSError:
        return []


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
    caller = caller_frame()
    caller_name = caller.f_globals.get("__name__", "") if caller is not None else ""
    if isinstance(caller_name, str) and _library_imports._library_namespace(caller_name) is not None:
        return {}
    if caller_file is None:
        caller_file = caller.f_code.co_filename if caller is not None else ""
    current_root = _find_current_library_root(caller_file)
    if current_root is not None and current_root.is_dir():
        _ensure_on_sys_path(current_root)

    candidates = _other_libraries(current_root)
    resolved: dict[str, Path] = {}

    def bind(alias: str, root: Path) -> bool:
        if not root.is_dir() or not _install_namespace_pkg(alias, root, active_root=current_root):
            return False
        resolved[alias] = root
        return True

    for raw_alias, path in (aliases or {}).items():
        bind(namespace_id(raw_alias), Path(path).expanduser().resolve())

    requires = read_manifest(current_root)[0]["requires"] if current_root is not None else []
    for requirement in requires:
        alias = requirement["alias"]
        if alias in resolved:
            continue
        env_path = _library_from_env(alias) or _library_from_env(requirement["id"])
        if env_path and bind(alias, Path(env_path).expanduser().resolve()):
            continue
        matches = _prefer_configured(libraries_meeting(requirement, candidates))
        if len(matches) == 1:
            bind(alias, matches[0]["root"])

    by_namespace: dict[str, list[dict[str, Any]]] = {}
    for candidate in candidates:
        if candidate["is_library"]:
            by_namespace.setdefault(candidate["default_namespace"], []).append(candidate)
    for namespace, sharing in by_namespace.items():
        sharing = _prefer_configured(sharing)
        if namespace not in resolved and len(sharing) == 1:
            bind(namespace, sharing[0]["root"])

    # A library imported by namespace keeps resolving its own imports inside itself.
    roots = [*resolved.values(), *([current_root] if current_root is not None else [])]
    _library_imports.install(roots, merge=True)
    return resolved


def _library_from_env(name: str) -> str:
    return os.environ.get(f"SLIDERCAD_LIB_{name.upper()}", "") if name else ""
