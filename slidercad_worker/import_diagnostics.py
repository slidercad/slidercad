"""Explain ImportErrors from model code in terms a model author can act on."""

from __future__ import annotations

import ast
import importlib
import os
from pathlib import Path
import sys
from typing import Any

from . import discovery, library_isolation


_PYTHON_MODULE_SUFFIXES = (".py", ".pyi", ".so", ".pyd")


def _dir_has_python_code(directory: Path) -> bool:
    """Return True if `directory` contains at least one importable Python source or extension file."""
    if not directory.is_dir():
        return False
    for _dirpath, dirnames, filenames in os.walk(directory):
        dirnames[:] = [
            d for d in dirnames if d not in discovery.ALWAYS_SKIP_DIRS and not d.startswith(".")
        ]
        for fname in filenames:
            if fname.lower().endswith(_PYTHON_MODULE_SUFFIXES):
                return True
    return False


def _dir_has_pycache(directory: Path) -> bool:
    """Return True if `directory` or any subdirectory contains a `__pycache__` folder."""
    if not directory.is_dir():
        return False
    for _dirpath, dirnames, _filenames in os.walk(directory):
        if "__pycache__" in dirnames:
            return True
    return False


def module_resolves_under_roots(dotted: str, roots: list[Path]) -> bool:
    """Return True if a dotted module name resolves to a module or package under any root."""
    parts = [p for p in dotted.split(".") if p]
    if not parts:
        return False
    for root in roots:
        base = root.joinpath(*parts)
        if (
            base.with_suffix(".py").is_file()
            or (base / "__init__.py").is_file()
            or (base.is_dir() and _dir_has_python_code(base))
        ):
            return True
    return False


def _find_module_candidates(dotted: str, roots: list[Path], limit: int = 3) -> list[str]:
    """Find importable dotted paths under the roots whose final segment matches `dotted`'s.

    Used to say where a module went after the user reorganised files, so a broken import names
    its own fix instead of only its failure.
    """
    parts = [p for p in dotted.split(".") if p]
    if not parts:
        return []
    target = parts[-1]

    found: set[str] = set()
    for root in roots:
        if not root.is_dir():
            continue
        for dirpath, dirnames, filenames in os.walk(root):
            dirnames[:] = sorted(
                d for d in dirnames if d not in discovery.ALWAYS_SKIP_DIRS and not d.startswith(".")
            )
            rel_parts = Path(dirpath).relative_to(root).parts
            if any(not part.isidentifier() for part in rel_parts):
                # Not reachable by any import statement, so not worth suggesting.
                continue
            for name in dirnames:
                if name == target and name.isidentifier() and _dir_has_python_code(Path(dirpath) / name):
                    found.add(".".join([*rel_parts, name]))
            for fname in filenames:
                if not fname.endswith(".py") or fname.startswith("_"):
                    continue
                stem = fname[:-3]
                if stem == target and stem.isidentifier():
                    found.add(".".join([*rel_parts, stem]))

    found.discard(dotted)
    return sorted(found, key=lambda c: (c.count("."), c))[:limit]


def _missing_module_hint(missing: str, roots: list[Path]) -> str:
    """Describe where a missing library module can now be found, or return an empty string."""
    missing = (missing or "").strip()
    if not missing or module_resolves_under_roots(missing, roots):
        return ""
    candidates = _find_module_candidates(missing, roots)
    if not candidates:
        return ""
    leaf = missing.split(".")[-1]
    if len(candidates) == 1:
        return f"{missing!r} is now at {candidates[0]!r}; update the import."
    joined = ", ".join(repr(c) for c in candidates)
    return (
        f"{missing!r} was not found; modules named {leaf!r} exist at {joined}; "
        "update the import to the right one."
    )


def _module_level_import_names(tree: ast.AST) -> list[str]:
    """Collect absolute module names imported when this module is imported.

    Relative imports are left out: they resolve against the package, not the library root.
    """
    names: list[str] = []
    for node in discovery.module_level_statements(tree):
        if isinstance(node, ast.Import):
            names.extend(alias.name for alias in node.names)
        elif isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
            names.append(node.module)
    return names


def _moved_import_hint(py_path: Path, missing: str, roots: list[Path]) -> str:
    """Explain a missing-module failure by reading the file's own imports.

    Python reports only the deepest package it could not find, so a failed
    `from components.clip import ...` raises for `components` alone when that folder is gone.
    The file's import statements still hold the full path, which is what can be located.
    """
    try:
        tree = ast.parse(py_path.read_text(encoding="utf-8-sig"), filename=str(py_path))
    except (OSError, SyntaxError, ValueError):
        return ""

    top = (missing or "").split(".")[0]
    hints: list[str] = []
    for name in _module_level_import_names(tree):
        if top and name.split(".")[0] != top:
            continue
        hint = _missing_module_hint(name, roots)
        if hint and hint not in hints:
            hints.append(hint)
    return " ".join(hints[:2])


def _cross_library_namespace_hint(
    missing: str,
    resolved_namespaces: dict[str, dict[str, Any]] | None,
) -> str:
    """Suggest a namespaced import when a missing bare module exists in another library."""
    if not missing or not resolved_namespaces:
        return ""
    suggestions: list[str] = []
    for alias, target_lib in sorted(resolved_namespaces.items()):
        roots = target_lib.get("import_roots") or []
        if module_resolves_under_roots(missing, roots):
            suggestions.append(f"'{alias}.{missing}'")
            if len(suggestions) >= 3:
                break
    if not suggestions:
        return ""
    if len(suggestions) == 1:
        return (
            f"'{missing}' exists in another registered library; "
            f"import it via its namespace ({suggestions[0]})."
        )
    joined = ", ".join(suggestions)
    return (
        f"'{missing}' exists in other registered libraries; "
        f"import it via a library namespace (e.g. {joined})."
    )


def enrich_missing_module(
    exc: ModuleNotFoundError,
    roots: list[Path],
    py_path: Path | None = None,
    *,
    missing_requires: dict[str, dict[str, Any]] | None = None,
    ambiguous_aliases: dict[str, list[str]] | None = None,
    resolved_namespaces: dict[str, dict[str, Any]] | None = None,
    library_name: str = "",
) -> ModuleNotFoundError:
    """Append a dependency, ambiguity, relocation, or cross-library namespace hint."""
    name = getattr(exc, "name", "") or ""
    top = name.split(".")[0] if name else ""

    if top and missing_requires and top in missing_requires:
        req = missing_requires[top]
        req_parts: list[str] = []
        if req.get("id"):
            req_parts.append(f"id={req['id']!r}")
        if req.get("source"):
            req_parts.append(f"source={req['source']!r}")
        req_desc = " ".join(req_parts) or repr(top)
        lib_label = f"Library {library_name!r}" if library_name else "This library"
        hint = (
            f"{lib_label} requires library {req_desc} (alias {top!r}), "
            "which is not registered in SliderCAD. Add it in Manage Libraries."
        )
        return ModuleNotFoundError(f"{exc}. {hint}", name=name)

    if top and ambiguous_aliases and top in ambiguous_aliases:
        names = ", ".join(repr(n) for n in ambiguous_aliases[top])
        hint = (
            f"Multiple registered libraries share namespace {top!r} ({names}). "
            "Set a distinct \"id\" in library.json or an \"as\" alias in \"requires\"."
        )
        return ModuleNotFoundError(f"{exc}. {hint}", name=name)

    hint = _missing_module_hint(name, roots)
    if not hint and py_path is not None:
        hint = _moved_import_hint(py_path, name, roots)
    if not hint and resolved_namespaces:
        hint = _cross_library_namespace_hint(name, resolved_namespaces)
    if not hint:
        return exc
    return ModuleNotFoundError(f"{exc}. {hint}", name=name)


def _namespace_package_dirs(mod: Any) -> list[Path]:
    """Return resolved existing directories for a PEP 420 namespace package, or empty list."""
    if mod is None or getattr(mod, "__file__", None) is not None:
        return []
    raw_locs = getattr(mod, "__path__", None)
    if raw_locs is None:
        spec = getattr(mod, "__spec__", None)
        raw_locs = getattr(spec, "submodule_search_locations", None) if spec is not None else None
    if raw_locs is None:
        return []
    dirs: list[Path] = []
    for entry in list(raw_locs):
        try:
            resolved = Path(str(entry)).resolve()
        except OSError:
            continue
        if resolved.is_dir() and resolved not in dirs:
            dirs.append(resolved)
    return dirs


def _stale_namespace_dirs(mod: Any, roots: list[Path]) -> list[Path]:
    """Return namespace-package directories under `roots` when none contain Python code."""
    if getattr(mod, "__slidercad_library_namespace__", False):
        return []
    dirs = _namespace_package_dirs(mod)
    if not dirs or any(_dir_has_python_code(d) for d in dirs):
        return []
    return [d for d in dirs if library_isolation.path_is_within(d, roots)]


def enrich_import_error(
    exc: ImportError,
    roots: list[Path],
    py_path: Path | None = None,
) -> ImportError:
    """Explain ImportErrors caused by leftover __pycache__-only or empty namespace-package dirs."""
    name = getattr(exc, "name", "") or ""
    if not name:
        return exc
    stale_dirs = _stale_namespace_dirs(sys.modules.get(name), roots)
    if not stale_dirs:
        return exc
    paths_str = ", ".join(f"'{d}'" for d in stale_dirs)
    if any(_dir_has_pycache(d) for d in stale_dirs):
        detail = (
            f"Directory {paths_str} contains only leftover '__pycache__' files "
            "(no Python source), so Python imported it as an empty namespace package. "
            "Remove that stale directory if the package was moved or deleted."
        )
    else:
        detail = (
            f"Directory {paths_str} contains no Python source files, so Python imported "
            "it as an empty namespace package. Remove that stale directory if the "
            "package was moved or deleted."
        )
    reloc = _missing_module_hint(name, roots)
    if not reloc and py_path is not None:
        reloc = _moved_import_hint(py_path, name, roots)
    if reloc:
        detail = f"{detail} {reloc}"
    return ImportError(f"{exc}. {detail}", name=name, path=getattr(exc, "path", None))


def evict_stale_namespace_modules(before_modules: set[str], roots: list[Path]) -> None:
    """Evict newly imported empty namespace packages under `roots` so fixes work without restart."""
    to_evict = [
        m_name
        for m_name in list(sys.modules.keys())
        if m_name not in before_modules
        and _stale_namespace_dirs(sys.modules.get(m_name), roots)
    ]
    for m_name in to_evict:
        sys.modules.pop(m_name, None)
    if to_evict:
        importlib.invalidate_caches()
