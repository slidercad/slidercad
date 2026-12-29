"""Which Python files import something from a folder, so deleting it can say what would break.

A best effort that reads source without running it. It follows the two ways one file reaches
another: a plain or relative import inside a library, and an import through a library's namespace
from anywhere (see library_isolation.Libraries). It does not see `importlib` calls.
"""

from __future__ import annotations

import ast
import os
import sys
from collections.abc import Callable, Iterator, Sequence
from pathlib import Path
from typing import Any

from . import discovery, library_isolation


def namespaces(libraries: library_isolation.Libraries, lib: dict[str, Any]) -> dict[str, dict[str, Any]]:
    """The library each namespace means in a file of `lib`, which may also go by its own."""
    resolved, _missing, _ambiguous = libraries.resolve_namespaces(lib["id"])
    if lib["default_namespace"]:
        resolved.setdefault(lib["default_namespace"], lib)
    return resolved


class Resolver:
    """Finds the file or folder an import in one library's files loads."""

    def __init__(self, libraries: library_isolation.Libraries, lib: dict[str, Any]) -> None:
        self.root: Path = lib["root"]
        self.namespaces = namespaces(libraries, lib)

    def namespace(self, top: str) -> dict[str, Any] | None:
        """The library that a top-level name stands for, if it does. A library's own modules win over one."""
        found = self.namespaces.get(top)
        return None if found and library_isolation.module_resolves_under_roots(top, [self.root]) else found

    def resolve(self, py_file: Path, level: int, parts: Sequence[str]) -> Path | None:
        """The module file or package folder that `py_file` names with `level` dots and `parts`, if there is one."""
        if level:
            package = py_file.parent
            for _ in range(level - 1):
                package = package.parent
            return _module_path(package, parts) if package.is_relative_to(self.root) else None
        if not parts or parts[0] in sys.stdlib_module_names or parts[0] in sys.builtin_module_names:
            return None
        other = self.namespace(parts[0])
        if other is None:
            return _module_path(self.root, parts)
        return _module_path(other["root"], parts[1:]) if len(parts) > 1 else None


def _module_path(root: Path, parts: Sequence[str]) -> Path | None:
    """The file or package folder that importing `parts` from the folder `root` loads, if there is one."""
    found = root
    for part in parts:
        base = found / part
        module = base.parent / f"{part}.py"
        if (base / "__init__.py").is_file() or (base.is_dir() and not module.is_file()):
            found = base
        elif found.is_dir() and module.is_file():
            found = module
        else:
            return None
    return found


def _imported_paths(tree: ast.AST, py_file: Path, resolver: Resolver) -> Iterator[Path]:
    """Every library file or folder that `py_file` imports."""
    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            level, names = 0, [alias.name.split(".") for alias in node.names]
        elif isinstance(node, ast.ImportFrom):
            level, module = node.level, node.module.split(".") if node.module else []
            # Each name may be a submodule, as in `from parts import clips`.
            names = [module, *([*module, alias.name] for alias in node.names if alias.name != "*")]
        else:
            continue
        for parts in names:
            path = resolver.resolve(py_file, level, parts) if parts else None
            if path is not None:
                yield path


def python_files(root: Path, on_error: Callable[[OSError], None]) -> Iterator[Path]:
    """Every .py file of the library at `root` that could import something, tests and private ones included."""
    for dirpath, dirnames, filenames in os.walk(root, onerror=on_error):
        dirnames[:] = sorted(d for d in dirnames if d not in discovery.ALWAYS_SKIP_DIRS and not d.startswith("."))
        for name in sorted(filenames):
            py_file = Path(dirpath) / name
            if name.endswith(".py") and py_file.is_file():
                yield py_file


def file_ref(lib: dict[str, Any], path: Path) -> dict[str, str]:
    """A file of a library as the app names it."""
    return {"library_id": lib["id"], "library_name": lib["name"], "path": path.relative_to(lib["root"]).as_posix()}


def importers(libraries: library_isolation.Libraries, target: Path) -> tuple[list[dict[str, str]], bool]:
    """The Python files outside `target`, in any library, that import it or something in it: a folder or one file.

    The flag is False when something could not be read or parsed, so there may be more.
    """
    found: list[dict[str, str]] = []
    seen: set[Path] = set()
    complete = True

    def unreadable(_error: OSError) -> None:
        nonlocal complete
        complete = False

    for lib in libraries:
        if not lib["root"].is_dir():
            complete = False
            continue
        resolver = Resolver(libraries, lib)
        for py_file in python_files(lib["root"], unreadable):
            # One already found may be in two libraries, one inside the other.
            if py_file in seen or py_file.is_relative_to(target):
                continue
            try:
                tree = ast.parse(py_file.read_text(encoding="utf-8-sig"), filename=str(py_file))
            except (OSError, SyntaxError, ValueError):
                complete = False
                continue
            if any(path.is_relative_to(target) for path in _imported_paths(tree, py_file, resolver)):
                seen.add(py_file)
                found.append(file_ref(lib, py_file))
    return found, complete
