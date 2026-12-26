"""Which Python files import something from a folder, so deleting it can say what would break.

A best effort that reads source without running it. It follows the two ways one file reaches
another: a plain or relative import inside a library, and an import through a library's namespace
from anywhere (see library_isolation.Libraries). It does not see `importlib` calls.
"""

from __future__ import annotations

import ast
import os
import sys
from collections.abc import Iterator
from pathlib import Path

from . import discovery, library_isolation


def _module_path(root: Path, parts: list[str]) -> Path | None:
    """The file or package folder that importing `parts` from `root` loads, if there is one."""
    base = root.joinpath(*parts)
    if (base / "__init__.py").is_file():
        return base
    module = base.parent / f"{base.name}.py"
    if module.is_file():
        return module
    return base if base.is_dir() else None


def _imported_paths(tree: ast.AST, py_file: Path, root: Path, namespaces: dict[str, Path]) -> Iterator[Path]:
    """Every library file or folder `py_file`, a file of the library at `root`, imports."""

    def absolute(dotted: str) -> Path | None:
        parts = dotted.split(".")
        top = parts[0]
        if top in sys.stdlib_module_names or top in sys.builtin_module_names:
            return None
        other = namespaces.get(top)
        # A library's own modules win over another library's namespace.
        if other is None or library_isolation.module_resolves_under_roots(top, [root]):
            return _module_path(root, parts)
        return _module_path(other, parts[1:]) if len(parts) > 1 else None

    for node in ast.walk(tree):
        if isinstance(node, ast.Import):
            found = [absolute(alias.name) for alias in node.names]
        elif isinstance(node, ast.ImportFrom):
            module = node.module.split(".") if node.module else []
            # Each name may be a submodule, as in `from parts import clips`.
            names = [module, *([*module, alias.name] for alias in node.names if alias.name != "*")]
            if node.level == 0:
                found = [absolute(".".join(parts)) for parts in names]
            else:
                package = py_file.parent
                for _ in range(node.level - 1):
                    package = package.parent
                found = [_module_path(package, parts) for parts in names if parts]
        else:
            continue
        yield from (path for path in found if path is not None)


def importers(libraries: library_isolation.Libraries, folder: Path) -> tuple[list[dict[str, str]], bool]:
    """The Python files outside `folder`, in any library, that import from inside it.

    The flag is False when something could not be read or parsed, so there may be more.
    """
    found: list[dict[str, str]] = []
    seen: set[Path] = set()
    complete = True

    def unreadable(_error: OSError) -> None:
        nonlocal complete
        complete = False

    for lib in libraries:
        root: Path = lib["root"]
        if not root.is_dir():
            complete = False
            continue
        resolved, _missing, _ambiguous = libraries.resolve_namespaces(lib["id"])
        namespaces = {alias: other["root"] for alias, other in resolved.items()}
        if lib["default_namespace"]:
            namespaces.setdefault(lib["default_namespace"], root)

        for dirpath, dirnames, filenames in os.walk(root, onerror=unreadable):
            dirnames[:] = sorted(d for d in dirnames if d not in discovery.ALWAYS_SKIP_DIRS and not d.startswith("."))
            for name in sorted(filenames):
                py_file = Path(dirpath) / name
                # One already found may be in two libraries, one inside the other.
                if not name.endswith(".py") or py_file in seen or py_file.is_relative_to(folder):
                    continue
                if not py_file.is_file():
                    continue
                try:
                    tree = ast.parse(py_file.read_text(encoding="utf-8-sig"), filename=str(py_file))
                except (OSError, SyntaxError, ValueError):
                    complete = False
                    continue
                if any(path.is_relative_to(folder) for path in _imported_paths(tree, py_file, root, namespaces)):
                    seen.add(py_file)
                    found.append(
                        {
                            "library_id": lib["id"],
                            "library_name": lib["name"],
                            "path": py_file.relative_to(root).as_posix(),
                        }
                    )
    return found, complete
