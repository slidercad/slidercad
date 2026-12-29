"""One model or helper as files on disk: what renames, moves and goes to the trash together."""

from __future__ import annotations

import hashlib
from collections.abc import Iterable
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from . import errors, folder_imports, folders, library_isolation, presets

# How many of an item's files its description names; the rest are only counted.
MAX_LISTED_FILES = 200


@dataclass(frozen=True)
class Item:
    kind: str
    # Its discovery metadata (discovery.build_model_info or build_helper_info).
    meta: dict[str, Any]
    lib: dict[str, Any]
    py_file: Path
    # The <name>/ of <name>/<name>.py when no other model or helper is in it, so that it goes along.
    folder: Path | None

    @property
    def sidecar(self) -> Path | None:
        """The presets file beside the .py file, if there is one."""
        path = presets.sidecar_path(self.py_file.parent, self.py_file.stem)
        return path if self.kind == "model" and path.is_file() else None

    @property
    def paths(self) -> list[Path]:
        """What to move to take all of it: its folder, or its files."""
        if self.folder is not None:
            return [self.folder]
        return [path for path in (self.py_file, self.sidecar) if path is not None]


def find(
    libraries: library_isolation.Libraries,
    models: Iterable[dict[str, Any]],
    helpers: Iterable[dict[str, Any]],
    library_id: str,
    kind: str,
    target: str,
) -> Item:
    """The model with the ID `target`, or the helper at the path `target` of the library."""
    if kind not in ("model", "helper"):
        raise errors.refused(400, "invalid_request", f"Unknown kind of item: {kind}")
    lib = libraries.get(library_id)
    if lib is None:
        raise errors.refused(404, "library_not_found", f"Unknown library: {library_id}")
    models, helpers = list(models), list(helpers)
    candidates, key = (models, "id") if kind == "model" else (helpers, "rel_path")
    meta = next((m for m in candidates if m["library_id"] == library_id and m[key] == target), None)
    if meta is None:
        raise errors.refused(404, f"{kind}_not_found", f"Unknown {kind}: {target}")

    py_file = Path(meta["path"])
    if not py_file.resolve().is_relative_to(lib["root"]):
        raise errors.refused(403, "forbidden_path", "The file is outside its configured library")
    folder = py_file.parent
    is_own = folder.name == py_file.stem and folder != lib["root"]
    others = (Path(m["path"]) for m in (*models, *helpers))
    if not is_own or any(path != py_file and path.is_relative_to(folder) for path in others):
        return Item(kind, meta, lib, py_file, None)
    return Item(kind, meta, lib, py_file, folder)


def read_entries(folder: Path) -> list[folders.Entry]:
    try:
        return list(folders.entries(str(folder)))
    except OSError as exc:
        raise errors.refused(422, "folder_unreadable", f"Could not read everything in this folder: {exc}") from exc


def fingerprint(paths: Iterable[Path]) -> str:
    """Changes whenever something worth keeping in these files and folders does."""
    digest = hashlib.sha256()
    for path in paths:
        if path.is_dir() and not path.is_symlink():
            state = folders.fingerprint(read_entries(path))
        else:
            state = hashlib.sha256(path.read_bytes()).hexdigest()
        digest.update(f"{path}\0{state}\0".encode("utf-8", "surrogateescape"))
    return digest.hexdigest()


def describe_delete(libraries: library_isolation.Libraries, item: Item) -> dict[str, Any]:
    """What deleting `item` would take with it, and which files elsewhere import from it."""
    root: Path = item.lib["root"]
    has_repository = False
    if item.folder is None:
        files = item.paths
    else:
        contents = read_entries(item.folder)
        has_repository = any(entry.kind == "repository" for entry in contents)
        files = [item.folder / e.path for e in contents if e.kind in ("file", "link") and not e.generated]
    names = sorted(path.relative_to(root).as_posix() for path in files)
    target = item.folder or item.py_file
    imported_by, imports_checked = folder_imports.importers(libraries, target)
    return {
        "ok": True,
        "kind": item.kind,
        "name": item.meta["name"],
        "path": target.relative_to(root).as_posix(),
        "is_folder": item.folder is not None,
        "files": names[:MAX_LISTED_FILES],
        "file_count": len(names),
        "repository": has_repository,
        "imported_by": imported_by,
        "imports_checked": imports_checked,
        "fingerprint": fingerprint(item.paths),
        "trash_paths": [str(path) for path in item.paths],
    }
