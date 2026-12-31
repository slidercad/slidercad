"""Model libraries: their manifests and import roots, and keeping each one's imports apart.

Read the Libraries class first; the functions above it are the mechanics it uses.
"""

from __future__ import annotations

import importlib.util
import os
import re
import sys
import types
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any

# The bundled SDK sits beside this package, and standalone runs use the same modules, so the
# rules for finding a library and resolving its own imports exist exactly once.
from slidercad import _library_imports
from slidercad._manifest import libraries_meeting, namespace_id, read_manifest

from . import discovery, errors


def slugify_library_id(raw: Any) -> str:
    """Turn a library name or folder into a canonical lowercase hyphenated library ID."""
    return re.sub(r"[^a-z0-9]+", "-", str(raw).strip().lower()).strip("-") or "library"


def _resolved(place: str) -> Path:
    return Path(place).resolve()


def _folder_resolver() -> Callable[[str], Path]:
    """`_resolved` for many files in few folders, which looks at each folder on the disk only once."""
    folders: dict[str, Path] = {}

    def resolve(place: str) -> Path:
        folder, name = os.path.split(place)
        if name in ("", ".", "..") or os.path.islink(place):
            return _resolved(place)
        if folder not in folders:
            folders[folder] = _resolved(folder)
        return folders[folder] / name

    return resolve


def module_belongs_to_roots(mod: Any, roots: list[Path], resolve: Callable[[str], Path] = _resolved) -> bool:
    """Detect whether a loaded module or namespace package originates under any of `roots`."""
    return bool(roots) and any(path_is_within(location, roots) for location in _module_locations(mod, resolve))


def _module_locations(mod: Any, resolve: Callable[[str], Path]) -> Iterator[Path]:
    """The file a module was loaded from and, for a package, the folders it holds.

    A PEP 420 namespace package (a folder without __init__.py) has only the folders. Reading them
    fails once its parent package is gone, so each place is read on its own.
    """
    spec = getattr(mod, "__spec__", None)
    for places in (
        [getattr(mod, "__file__", None)],
        getattr(mod, "__path__", None),
        getattr(spec, "submodule_search_locations", None),
    ):
        try:
            yield from [resolve(str(place)) for place in places or () if place]
        except Exception:
            continue


def path_is_within(candidate: Path, roots: list[Path]) -> bool:
    # Text, as Path.is_relative_to is too slow to ask of every module there is.
    place = os.path.normcase(candidate)
    return any(place == root or place.startswith(os.path.join(root, "")) for root in map(os.path.normcase, roots))


_PYTHON_MODULE_SUFFIXES = (".py", ".pyi", ".so", ".pyd")


def dir_has_python_code(directory: Path) -> bool:
    """Return True if `directory` contains at least one importable Python source or extension file."""
    if not directory.is_dir():
        return False
    for _dirpath, dirnames, filenames in os.walk(directory):
        dirnames[:] = [d for d in dirnames if d not in discovery.ALWAYS_SKIP_DIRS and not d.startswith(".")]
        for fname in filenames:
            if fname.lower().endswith(_PYTHON_MODULE_SUFFIXES):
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
            or (base.is_dir() and dir_has_python_code(base))
        ):
            return True
    return False


# Model files are imported under this prefix (see model_loader.module_name). They are not
# library code: WorkerState caches them per model, and they are never part of a library's
# module snapshot.
MODEL_MODULE_PREFIX = "slidercad_model_"


def remove_from_sys_path(roots: list[Path]) -> None:
    root_strs = {str(r) for r in roots}
    sys.path[:] = [p for p in sys.path if p not in root_strs]


def append_to_sys_path(root: Path) -> None:
    """Put a library's root last on sys.path, moving it there if it is already on it.

    Appending rather than prepending is deliberate. A library root is a folder the user
    organises freely, so it may hold a package whose name collides with a standard library
    or site-packages module -- a `platform/` or `socket/` part with an `__init__.py`, say.
    Ahead of sys.path such a package shadows the real module for the whole worker process,
    including imports build123d makes later. Behind it, the real module always wins and the
    collision costs only that one name, which discovery reports. Only the active library's
    root is ever on sys.path (see Libraries.activate), so nothing is gained by placing it
    first: the library's own helpers are reachable either way.
    """
    if str(root) in sys.path:
        sys.path.remove(str(root))
    sys.path.append(str(root))


def _is_library_module(mod: Any, roots: list[Path], resolve: Callable[[str], Path]) -> bool:
    """A module imported from one of `roots`, or a namespace module standing in for a library."""
    is_namespace = bool(getattr(mod, _library_imports.NAMESPACE_MARKER, False))
    return is_namespace or module_belongs_to_roots(mod, roots, resolve)


def _library_module_names(roots: list[Path]) -> list[str]:
    """The loaded library modules under `roots`, leaving out model modules.

    All are found before any is removed: a namespace package such as `specs.pin` finds its
    folders through its parent's, so once `specs` is gone nothing says where it came from.
    """
    resolve = _folder_resolver()
    return [
        name
        for name, mod in list(sys.modules.items())
        if not name.startswith(MODEL_MODULE_PREFIX) and _is_library_module(mod, roots, resolve)
    ]


class Libraries:
    """The configured model libraries, and the import isolation between them.

    Every library is a folder of plain Python, and two libraries may each have their own
    `utils` or `components` package. Only one library's code is importable at a time:
    activate() puts that library's roots on sys.path and swaps in the modules it imported the
    last time it was active, after setting the outgoing library's modules aside.

    A library can also import another one by namespace (`import slidercad_models.components`),
    either through a `requires` entry in its library.json or through the other library's own
    default namespace. Those aliases are synthetic namespace modules installed in sys.modules,
    and code loaded through one resolves its own plain imports inside that library (see
    slidercad._library_imports), so a file behaves the same whichever library imports it.
    """

    def __init__(self) -> None:
        self.entries: list[dict[str, Any]] = []
        self.by_id: dict[str, dict[str, Any]] = {}
        self._active_id: str | None = None
        # Modules each library had imported when it was last deactivated, by library id.
        self._snapshots: dict[str, dict[str, Any]] = {}

    def __iter__(self) -> Iterator[dict[str, Any]]:
        return iter(self.entries)

    def __len__(self) -> int:
        return len(self.entries)

    def get(self, library_id: str) -> dict[str, Any] | None:
        return self.by_id.get(library_id)

    def configure(self, raw_libraries: list[dict[str, Any]]) -> None:
        """Replace the configured libraries with `raw_libraries` (id, name, path, read_only from Go)."""
        next_libs: list[dict[str, Any]] = []
        next_by_id: dict[str, dict[str, Any]] = {}
        for raw in raw_libraries or []:
            if not isinstance(raw, dict):
                continue
            raw_path = str(raw.get("path") or "").strip()
            if not raw_path:
                continue
            root = Path(raw_path).expanduser().resolve()
            explicit_id = str(raw.get("id") or "").strip()
            if explicit_id:
                if not re.fullmatch(r"[A-Za-z0-9._-]+", explicit_id) or explicit_id in (".", ".."):
                    raise errors.HttpError(400, f"Invalid library id: {explicit_id}")
                lib_id = explicit_id
            else:
                lib_id = slugify_library_id(root.name)
            lib_name = str(raw.get("name") or "").strip() or root.name or lib_id
            if lib_id in next_by_id:
                continue
            # The folder the user added is the library: no folder name inside or around it
            # changes what is importable.
            entry = {
                "id": lib_id,
                "name": lib_name,
                "path": str(root),
                "root": root,
                "read_only": bool(raw.get("read_only")),
            }
            next_libs.append(entry)
            next_by_id[lib_id] = entry

        self.entries = next_libs
        self.by_id = next_by_id
        self.refresh_manifests()
        _library_imports.install(self.roots())

    def refresh_manifests(self) -> None:
        """Re-read each library's library.json (namespace id, source, requires)."""
        for lib in self.entries:
            manifest, err = read_manifest(lib["root"])
            lib["manifest_id"] = manifest["id"]
            lib["default_namespace"] = manifest["id"] or namespace_id(lib["id"])
            lib["source"] = manifest["source"]
            lib["requires"] = manifest["requires"]
            lib["manifest_error"] = err

    def roots(self) -> list[Path]:
        """Every library's folder, which is what goes on sys.path to import from it."""
        return list(dict.fromkeys(lib["root"] for lib in self.entries))

    def remove_roots_except(self, keep: list[Path]) -> None:
        """Take every library root but `keep` off sys.path."""
        remove_from_sys_path([root for root in self.roots() if root not in keep])

    def resolve_namespaces(
        self, library_id: str
    ) -> tuple[dict[str, dict[str, Any]], dict[str, dict[str, Any]], dict[str, list[str]]]:
        """Resolve cross-library namespace aliases for `library_id`.

        Returns (resolved_by_alias, missing_requires, ambiguous_aliases).
        """
        lib = self.by_id.get(library_id)
        if lib is None:
            return {}, {}, {}

        others = [other for other in self.entries if other["id"] != library_id]
        resolved: dict[str, dict[str, Any]] = {}
        missing_requires: dict[str, dict[str, Any]] = {}
        ambiguous: dict[str, list[str]] = {}

        # 1. Explicit `requires` entries in library.json (consumer-scoped aliases)
        for requirement in lib["requires"]:
            alias = requirement["alias"]
            matches = libraries_meeting(requirement, others)
            if len(matches) == 1:
                resolved[alias] = matches[0]
            elif not matches:
                missing_requires[alias] = requirement
            else:
                ambiguous[alias] = [match["name"] for match in matches]

        # 2. Default namespaces for all other registered libraries
        by_ns: dict[str, list[dict[str, Any]]] = {}
        for other in others:
            if other["default_namespace"]:
                by_ns.setdefault(other["default_namespace"], []).append(other)

        for ns, group in by_ns.items():
            if ns in resolved or ns in missing_requires or ns in ambiguous:
                continue
            if ns in sys.stdlib_module_names:
                continue
            if len(group) == 1:
                resolved[ns] = group[0]
            else:
                ambiguous[ns] = [m["name"] for m in group]

        return resolved, missing_requires, ambiguous

    def _install_namespaces(self, lib: dict[str, Any]) -> None:
        """Put a namespace module in sys.modules for each alias `lib` can import, unless the name is taken."""
        resolved, _missing, _ambiguous = self.resolve_namespaces(lib["id"])
        own_root = [lib["root"]]
        for alias, target in resolved.items():
            # Never shadow a top-level module or package of the library's own (utils/, components/).
            if alias in sys.stdlib_module_names or module_resolves_under_roots(alias, own_root):
                continue
            existing = sys.modules.get(alias)
            if existing is None:
                taken = self.is_installed_package(alias)
            elif getattr(existing, _library_imports.NAMESPACE_MARKER, False):
                taken = module_belongs_to_roots(existing, [target["root"]])  # by this very library
            else:
                # What another library imported under this name makes way. A module of the
                # active library, the standard library or an installed package does not.
                taken = module_belongs_to_roots(existing, own_root) or not module_belongs_to_roots(
                    existing, self.roots()
                )
            if not taken:
                sys.modules[alias] = _library_imports.namespace_package(alias, [target["root"]])

    def is_installed_package(self, name: str) -> bool:
        """Whether `import name` finds something outside every library."""
        saved_path = list(sys.path)
        try:
            remove_from_sys_path(self.roots())
            return importlib.util.find_spec(name) is not None
        except Exception:
            return False
        finally:
            sys.path[:] = saved_path

    def activate(self, library_id: str) -> None:
        """Isolate sys.path and library-local modules (utils/, components/) for `library_id`."""
        lib = self.by_id.get(library_id)
        if lib is None:
            return

        # A library's files may have changed since the last load, adding or removing the
        # top-level names its own imports resolve to.
        _library_imports.clear_cache()

        if self._active_id == library_id:
            # Keep the root present without moving it ahead of the standard library; see
            # append_to_sys_path for why order matters.
            append_to_sys_path(lib["root"])
            self._install_namespaces(lib)
            return

        # Set aside the outgoing library's modules, including any it imported from other libraries.
        # Before the first activation there are only stray ones of other libraries to drop.
        if self._active_id is not None:
            outgoing_roots = self.roots()
            snapshot = self._snapshots.setdefault(self._active_id, {})
        else:
            outgoing_roots = [other["root"] for other in self.by_id.values() if other is not lib]
            snapshot = {}
        for mod_name in _library_module_names(outgoing_roots):
            snapshot[mod_name] = sys.modules.pop(mod_name)
        remove_from_sys_path(outgoing_roots)

        # Bring back the incoming library's.
        append_to_sys_path(lib["root"])
        sys.modules.update(self._snapshots.get(library_id, {}))
        self._install_namespaces(lib)
        importlib.invalidate_caches()
        self._active_id = library_id

    def loaded_modules(self) -> list[types.ModuleType]:
        """The modules that the active library has imported, from its own files or another library's."""
        return [sys.modules[name] for name in _library_module_names(self.roots())]

    def unload_all(self) -> None:
        """Drop every model and library module from sys.modules and every root from sys.path."""
        roots = self.roots()
        models = [name for name in list(sys.modules) if name.startswith(MODEL_MODULE_PREFIX)]
        for mod_name in [*models, *_library_module_names(roots)]:
            sys.modules.pop(mod_name, None)
        remove_from_sys_path(roots)
        self._snapshots.clear()
        self._active_id = None
        _library_imports.clear_cache()
