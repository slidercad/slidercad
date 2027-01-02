# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Keep a library's own imports inside that library when another library imports it.

Files in a library import each other by top-level name: a file anywhere in the library may
write ``from parts.clip import ClipParams``, whatever the library calls its folders. That
works because the library being worked on has its root on ``sys.path``. Another library
reaches the same file through a namespace instead (``from shop.parts.widget import ...``),
with only its own root on ``sys.path``, so the file's ``from parts.clip import ...`` would be
looked up in the wrong library. It fails, or, if the importing library happens to have a
``parts`` of its own, it quietly loads that one and builds with the wrong values.

``install()`` resolves every absolute import made by code that was loaded through a library
namespace inside that same namespace first: ``parts.clip`` imported from
``shop.parts.widget.widget`` loads ``shop.parts.clip``. No top-level name is special; the
rule is the same for any folder or module a library has. The standard library and installed
packages still win a name clash, as they do for the library being worked on, whose root is
appended to ``sys.path`` rather than prepended.

``importlib.import_module()`` bypasses ``__import__`` and is not redirected.
"""

from __future__ import annotations

import builtins
import importlib.machinery
import importlib.util
import os
import sys
from collections.abc import Callable, Iterable
from pathlib import Path
from types import ModuleType
from typing import Any

# Set on the synthetic package that stands in for a library under its namespace.
NAMESPACE_MARKER = "__slidercad_library_namespace__"

_original_import: Callable[..., Any] = builtins.__import__
_library_roots: frozenset[str] = frozenset()
_provides_cache: dict[tuple[str, str], bool] = {}


def install(library_roots: Iterable[str | Path], *, merge: bool = False) -> None:
    """Route library-relative imports as described above.

    ``library_roots`` are the import roots of every library in play. They are left out when
    deciding whether a name belongs to an installed package instead, since a top-level name
    found in another library is exactly the clash this module exists to prevent. Pass
    ``merge=True`` when adding roots from standalone ``register_libraries`` calls so an
    earlier library's roots stay protected.
    """
    global _original_import, _library_roots
    new_roots = frozenset(_norm(r) for r in library_roots)
    _library_roots = (_library_roots | new_roots) if merge else new_roots
    _provides_cache.clear()
    if builtins.__import__ is not _import:
        _original_import = builtins.__import__
        builtins.__import__ = _import


def is_library_root(folder: Path) -> bool:
    """Whether ``folder`` is the root of one of the libraries in play."""
    return _norm(folder) in _library_roots


def uninstall() -> None:
    """Restore the import function that install() replaced."""
    if builtins.__import__ is _import:
        builtins.__import__ = _original_import
    _provides_cache.clear()


def clear_cache() -> None:
    """Forget which top-level names each library provides, after its files may have changed."""
    _provides_cache.clear()


def namespace_package(name: str, folders: Iterable[str | Path]) -> ModuleType:
    """A package that stands in for a library under its namespace ``name``, holding what ``folders`` hold."""
    locations = [str(folder) for folder in folders]
    spec = importlib.machinery.ModuleSpec(name, loader=None, is_package=True)
    spec.submodule_search_locations = locations
    package = importlib.util.module_from_spec(spec)
    package.__path__ = list(locations)
    setattr(package, NAMESPACE_MARKER, True)
    return package


def _norm(path: str | Path) -> str:
    return os.path.normcase(os.path.realpath(str(path) or os.getcwd()))


def _library_namespace(importer: str) -> ModuleType | None:
    """The library namespace package `importer` was loaded through, if any."""
    namespace = sys.modules.get(importer.partition(".")[0])
    return namespace if getattr(namespace, NAMESPACE_MARKER, False) else None


def _provides(namespace: ModuleType, top: str) -> bool:
    key = (namespace.__name__, top)
    found = _provides_cache.get(key)
    if found is None:
        found = _provides_cache[key] = _lookup(namespace, top)
    return found


def _lookup(namespace: ModuleType, top: str) -> bool:
    """Whether `top` is a module or package of `namespace`'s library that nothing installed shadows."""
    return library_provides([str(p) for p in namespace.__path__], top, namespace.__name__)


def library_provides(library_paths: Iterable[str | Path], top: str, namespace: str = "") -> bool:
    """Whether the top-level name `top` is a module or package of the library at `library_paths`
    that nothing installed shadows: the test for "a plain import of this stays in the library".

    `namespace` is the library's own namespace, which is never one of its top-level names.
    """
    if top == namespace or top in sys.builtin_module_names:
        return False
    if top in getattr(sys, "stdlib_module_names", ()):
        return False
    finder = importlib.machinery.PathFinder
    if finder.find_spec(top, [str(p) for p in library_paths]) is None:
        return False
    installed = [p for p in sys.path if isinstance(p, str) and _norm(p) not in _library_roots]
    return finder.find_spec(top, installed) is None


def _import(
    name: str,
    globals: dict[str, Any] | None = None,
    locals: dict[str, Any] | None = None,
    fromlist: Any = (),
    level: int = 0,
) -> Any:
    if level == 0 and name and globals is not None:
        importer = globals.get("__name__")
        if isinstance(importer, str) and "." in importer:
            namespace = _library_namespace(importer)
            top = name.partition(".")[0]
            if namespace is not None and _provides(namespace, top):
                module = _original_import(f"{namespace.__name__}.{name}", globals, locals, fromlist, 0)
                # `import parts.clip` binds the name `parts`, so it gets the package, not `shop`.
                return module if fromlist else sys.modules[f"{namespace.__name__}.{top}"]
    return _original_import(name, globals, locals, fromlist, level)
