"""Model libraries: their manifests and import roots, and keeping each one's imports apart.

Read the Libraries class first; the functions above it are the mechanics it uses.
"""

from __future__ import annotations

import importlib.machinery
import importlib.util
import json
import keyword
import os
import re
import sys
import types
from collections.abc import Iterator
from pathlib import Path
from typing import Any

# The bundled SDK sits beside this package, and standalone runs use the same module, so the
# rule for resolving a library's own imports exists exactly once.
from slidercad import _library_imports

from . import discovery, errors


def slugify_library_id(raw: Any) -> str:
    """Turn a library name or folder into a canonical lowercase hyphenated library ID."""
    return re.sub(r"[^a-z0-9]+", "-", str(raw).strip().lower()).strip("-") or "library"


def normalize_namespace_id(raw: Any) -> str:
    """Normalize a string into a valid lowercase Python identifier, or empty string."""
    if not isinstance(raw, str):
        return ""
    s = re.sub(r"[^a-z0-9_]+", "_", raw.strip().lower()).strip("_")
    if not s or not s.isidentifier() or keyword.iskeyword(s):
        return ""
    return s


def _normalize_source(raw: Any) -> str:
    """Normalize a repository source URL/slug for matching (e.g. github.com/owner/repo)."""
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


def _repo_name_from_source(source: str) -> str:
    if not source:
        return ""
    return normalize_namespace_id(source.rsplit("/", 1)[-1])


def parse_library_manifest(root: Path) -> tuple[dict[str, Any], str]:
    """Read optional `library.json` at `root`, returning (manifest_dict, error_message)."""
    empty: dict[str, Any] = {"id": "", "source": "", "requires": []}
    manifest_path = root / "library.json"
    if not manifest_path.is_file():
        return empty, ""
    try:
        raw = json.loads(manifest_path.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError) as exc:
        return empty, f"Invalid library.json: {exc}"
    if not isinstance(raw, dict):
        return empty, "Invalid library.json: root must be a JSON object"

    manifest_id = normalize_namespace_id(raw.get("id"))
    source = _normalize_source(raw.get("source"))
    requires: list[dict[str, str]] = []
    raw_reqs = raw.get("requires")
    if isinstance(raw_reqs, list):
        for item in raw_reqs:
            if not isinstance(item, dict):
                continue
            req_id = normalize_namespace_id(item.get("id"))
            req_source = _normalize_source(item.get("source"))
            alias = normalize_namespace_id(item.get("as")) or req_id or _repo_name_from_source(req_source)
            if not alias or (not req_id and not req_source):
                continue
            requires.append({"id": req_id, "source": req_source, "alias": alias})

    return {"id": manifest_id, "source": source, "requires": requires}, ""


def make_library_namespace_module(alias: str, import_roots: list[Path]) -> types.ModuleType:
    """Create a synthetic PEP 420 namespace package mapping `alias` to `import_roots`."""
    locs = [str(r) for r in import_roots]
    spec = importlib.machinery.ModuleSpec(alias, loader=None, is_package=True)
    spec.submodule_search_locations = locs
    mod = importlib.util.module_from_spec(spec)
    mod.__path__ = list(locs)
    setattr(mod, _library_imports.NAMESPACE_MARKER, True)
    return mod


def module_belongs_to_roots(mod: Any, roots: list[Path]) -> bool:
    """Detect whether a loaded module or namespace package originates under any of `roots`."""
    if not roots:
        return False
    mod_file = getattr(mod, "__file__", None)
    if mod_file:
        try:
            if path_is_within(Path(mod_file).resolve(), roots):
                return True
        except Exception:
            pass

    # Handle PEP 420 namespace packages (e.g. utils/ or components/ without __init__.py)
    mod_path = getattr(mod, "__path__", None)
    if mod_path is not None:
        try:
            for entry in list(mod_path):
                if path_is_within(Path(str(entry)).resolve(), roots):
                    return True
        except Exception:
            pass

    spec = getattr(mod, "__spec__", None)
    locs = getattr(spec, "submodule_search_locations", None) if spec is not None else None
    if locs is not None:
        try:
            for entry in list(locs):
                if path_is_within(Path(str(entry)).resolve(), roots):
                    return True
        except Exception:
            pass

    return False


def path_is_within(candidate: Path, roots: list[Path]) -> bool:
    for root in roots:
        try:
            candidate.relative_to(root)
            return True
        except ValueError:
            continue
    return False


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


def append_to_sys_path(roots: list[Path]) -> None:
    """Append a library's import roots to sys.path, in order, without duplicates.

    Appending rather than prepending is deliberate. A library root is a folder the user
    organises freely, so it may hold a package whose name collides with a standard library
    or site-packages module -- a `platform/` or `socket/` part with an `__init__.py`, say.
    Ahead of sys.path such a package shadows the real module for the whole worker process,
    including imports build123d makes later. Behind it, the real module always wins and the
    collision costs only that one name, which discovery reports. Only the active library's
    roots are ever on sys.path (see Libraries.activate), so nothing is gained by placing them
    first: the library's own helpers are reachable either way.
    """
    for r in roots:
        r_str = str(r)
        if r_str in sys.path:
            sys.path.remove(r_str)
        sys.path.append(r_str)


def _is_library_module(mod: Any, roots: list[Path]) -> bool:
    """A module imported from one of `roots`, or a namespace module standing in for a library."""
    return bool(getattr(mod, _library_imports.NAMESPACE_MARKER, False)) or module_belongs_to_roots(mod, roots)


def _library_module_names(roots: list[Path]) -> list[str]:
    """The loaded library modules under `roots`, leaving out model modules.

    All are found before any is removed: a namespace package such as `specs.pin` finds its
    folders through its parent's, so once `specs` is gone nothing says where it came from.
    """
    return [
        name
        for name, mod in list(sys.modules.items())
        if not name.startswith(MODEL_MODULE_PREFIX) and _is_library_module(mod, roots)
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
        """Replace the configured libraries with `raw_libraries` (id, name, path from Go)."""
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
            entry = {
                "id": lib_id,
                "name": lib_name,
                "path": str(root),
                "root": root,
                # The folder the user added is the library: no folder name inside or around it
                # changes what is importable.
                "import_roots": [root],
            }
            next_libs.append(entry)
            next_by_id[lib_id] = entry

        self.entries = next_libs
        self.by_id = next_by_id
        self.refresh_manifests()
        _library_imports.install(self.all_import_roots())

    def refresh_manifests(self) -> None:
        """Re-read each library's library.json (namespace id, source, requires)."""
        for lib in self.entries:
            manifest, err = parse_library_manifest(lib["root"])
            manifest_id = manifest["id"]
            lib["manifest_id"] = manifest_id
            lib["default_namespace"] = manifest_id or normalize_namespace_id(lib["id"])
            lib["source"] = manifest["source"]
            lib["requires"] = manifest["requires"]
            lib["manifest_error"] = err

    def all_import_roots(self) -> list[Path]:
        roots: list[Path] = []
        seen: set[Path] = set()
        for lib in self.entries:
            for r in lib["import_roots"]:
                if r not in seen:
                    seen.add(r)
                    roots.append(r)
        return roots

    def remove_roots_except(self, keep: list[Path]) -> None:
        """Take every library root but `keep` off sys.path."""
        other_roots = [r for r in self.all_import_roots() if r not in keep]
        if other_roots:
            remove_from_sys_path(other_roots)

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
        for req in lib.get("requires") or []:
            alias = req["alias"]
            req_source = req.get("source", "")
            req_id = req.get("id", "")
            source_matches: list[dict[str, Any]] = []
            id_matches: list[dict[str, Any]] = []
            for other in others:
                other_source = other.get("source", "")
                if req_source and other_source:
                    if req_source == other_source:
                        source_matches.append(other)
                    continue
                if req_id and req_id in {
                    other.get("manifest_id", ""),
                    other.get("default_namespace", ""),
                    normalize_namespace_id(other.get("id", "")),
                }:
                    id_matches.append(other)
            matches = source_matches if source_matches else id_matches
            if len(matches) == 1:
                resolved[alias] = matches[0]
            elif len(matches) == 0:
                missing_requires[alias] = req
            else:
                ambiguous[alias] = [m["name"] for m in matches]

        # 2. Default namespaces for all other registered libraries
        by_ns: dict[str, list[dict[str, Any]]] = {}
        for other in others:
            ns = other.get("default_namespace", "")
            if not ns:
                continue
            by_ns.setdefault(ns, []).append(other)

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

    def _install_namespaces(self, library_id: str) -> None:
        """Put a namespace module in sys.modules for each alias `library_id` can import."""
        lib = self.by_id.get(library_id)
        active_roots: list[Path] = list(lib["import_roots"]) if lib else []
        resolved, _missing, _ambiguous = self.resolve_namespaces(library_id)
        all_roots = self.all_import_roots()
        other_roots = [r for r in all_roots if r not in active_roots]
        for alias, target_lib in resolved.items():
            if alias in sys.stdlib_module_names:
                continue
            # Never shadow a top-level module or package defined in the active library
            # (e.g., utils/, components/, or a local domain package).
            if module_resolves_under_roots(alias, active_roots):
                continue
            existing = sys.modules.get(alias)
            if existing is not None:
                if getattr(existing, _library_imports.NAMESPACE_MARKER, False):
                    if module_belongs_to_roots(existing, target_lib["import_roots"]):
                        continue
                    sys.modules.pop(alias, None)
                elif module_belongs_to_roots(existing, active_roots):
                    # Preserve an already-imported local module/package of the active library
                    continue
                elif module_belongs_to_roots(existing, other_roots):
                    sys.modules.pop(alias, None)
                else:
                    # Do not shadow an already-imported stdlib or third-party package
                    continue
            else:
                saved_path = list(sys.path)
                try:
                    remove_from_sys_path(all_roots)
                    if importlib.util.find_spec(alias) is not None:
                        continue
                except Exception:
                    pass
                finally:
                    sys.path[:] = saved_path
            sys.modules[alias] = make_library_namespace_module(alias, target_lib["import_roots"])

    def activate(self, library_id: str) -> None:
        """Isolate sys.path and library-local modules (utils/, components/) for `library_id`."""
        lib = self.by_id.get(library_id)
        if lib is None:
            return

        # A library's files may have changed since the last load, adding or removing the
        # top-level names its own imports resolve to.
        _library_imports.clear_cache()

        if self._active_id == library_id:
            # Keep the roots present and in library order without moving them ahead of
            # the standard library; see append_to_sys_path for why order matters.
            append_to_sys_path(lib["import_roots"])
            self._install_namespaces(library_id)
            return

        all_roots = self.all_import_roots()

        # 1. Snapshot and pop outgoing library-scoped modules (including any
        #    cross-library modules imported while the outgoing library was active)
        if self._active_id is not None:
            snapshot = self._snapshots.setdefault(self._active_id, {})
            for mod_name in _library_module_names(all_roots):
                snapshot[mod_name] = sys.modules.pop(mod_name)
            remove_from_sys_path(all_roots)
        else:
            # Clear any stray local modules belonging to other libraries before first activation
            other_roots: list[Path] = []
            for other_id, other_lib in self.by_id.items():
                if other_id != library_id:
                    other_roots.extend(other_lib["import_roots"])
            if other_roots:
                for mod_name in _library_module_names(other_roots):
                    sys.modules.pop(mod_name, None)
                remove_from_sys_path(other_roots)

        # 2. Install incoming library roots on sys.path & restore its module snapshot
        append_to_sys_path(lib["import_roots"])

        cached_local = self._snapshots.get(library_id)
        if cached_local:
            for mod_name, mod in cached_local.items():
                sys.modules[mod_name] = mod

        self._install_namespaces(library_id)
        importlib.invalidate_caches()
        self._active_id = library_id

    def unload_all(self) -> None:
        """Drop every model and library module from sys.modules and every root from sys.path."""
        roots = self.all_import_roots()

        to_delete: list[str] = []
        for mod_name, mod in list(sys.modules.items()):
            if mod_name.startswith(MODEL_MODULE_PREFIX):
                to_delete.append(mod_name)
                continue
            if _is_library_module(mod, roots):
                to_delete.append(mod_name)

        for mod_name in to_delete:
            sys.modules.pop(mod_name, None)

        remove_from_sys_path(roots)
        self._snapshots.clear()
        self._active_id = None
        _library_imports.clear_cache()
