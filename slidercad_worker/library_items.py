"""One model or helper as files on disk: what renames, moves and goes to the trash together."""

from __future__ import annotations

import ast
import hashlib
import shutil
from collections.abc import Iterable
from dataclasses import dataclass
from pathlib import Path
from typing import Any

from . import errors, folder_imports, folders, library_isolation, presets, rename, source_edit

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


def _rewrite_init_relative_import(init_path: Path, old_stem: str, new_stem: str) -> None:
    """Update `from .<old_stem> import ...` inside a copied model folder's __init__.py."""
    try:
        src = source_edit.SourceFile.read(init_path)
    except (OSError, SyntaxError, ValueError):
        return
    spans: list[source_edit.Span] = []
    old_bytes = old_stem.encode("utf-8")
    new_bytes = new_stem.encode("utf-8")
    for node in src.tree.body:
        if not isinstance(node, ast.ImportFrom) or node.level != 1:
            continue
        span = src.span(node)
        if span is None:
            continue
        start, end = span
        snippet = src.raw[start:end]
        if node.module == old_stem:
            target = b"." + old_bytes
            pos = snippet.find(target)
            if pos >= 0:
                spans.append((start + pos + 1, start + pos + len(target), new_bytes))
    if spans:
        init_path.write_bytes(source_edit.apply_spans(src, spans, str(init_path)))


def _update_copied_model_name(py_path: Path, display_name: str, new_stem: str) -> None:
    """Set or update MODEL_NAME in a copied model file so its display label matches."""
    try:
        src = source_edit.SourceFile.read(py_path)
    except (OSError, SyntaxError, ValueError):
        return
    edit = rename.model_name_edit(src, display_name, new_stem)
    if edit is not None:
        py_path.write_bytes(source_edit.apply_spans(src, [edit], str(py_path)))


def copy_item(
    libraries: library_isolation.Libraries,
    models: Iterable[dict[str, Any]],
    helpers: Iterable[dict[str, Any]],
    library_id: str,
    kind: str,
    target: str,
    new_name: str,
    display_name: str | None = None,
) -> Path:
    """Copy a model (its folder or file + sidecar) or helper beside the original with a new stem."""
    stem = new_name.strip()
    if not stem or not rename.VALID_MODEL_STEM_RE.match(stem) or stem in ("__init__", "params"):
        raise errors.refused(
            400, "invalid_name", "File name must be a valid Python identifier (not __init__ or params)"
        )
    item = find(libraries, models, helpers, library_id, kind, target)
    if item.lib.get("read_only"):
        raise errors.refused(403, "library_read_only", "Cannot copy into a read-only library")
    old_stem = item.py_file.stem
    if stem == old_stem:
        raise errors.refused(409, "already_exists", "Choose a different file name for the copy")

    label = (display_name or "").strip()
    if item.folder is not None:
        dest_dir = item.folder.parent / stem
        if dest_dir.exists() or dest_dir.is_symlink():
            raise errors.refused(409, "already_exists", f"'{stem}' already exists in this folder")
        entries = read_entries(item.folder)
        if any(e.kind == "link" for e in entries):
            raise errors.refused(403, "symlink_not_allowed", "Refusing to copy a folder containing symbolic links")
        try:
            dest_dir.mkdir(parents=False, exist_ok=False)
            for entry in entries:
                if entry.generated or entry.kind == "repository" or entry.kind != "file":
                    continue
                src_file = item.folder / entry.path
                rel_dest = Path(f"{stem}.py") if entry.path == f"{old_stem}.py" else Path(entry.path)
                dst_file = dest_dir / rel_dest
                dst_file.parent.mkdir(parents=True, exist_ok=True)
                shutil.copy2(src_file, dst_file)
            dest_py = dest_dir / f"{stem}.py"
            if kind == "model" and label:
                _update_copied_model_name(dest_py, label, stem)
            init_py = dest_dir / "__init__.py"
            if init_py.is_file():
                _rewrite_init_relative_import(init_py, old_stem, stem)
            return dest_py
        except BaseException:
            shutil.rmtree(dest_dir, ignore_errors=True)
            raise

    dest_py = item.py_file.parent / f"{stem}.py"
    if dest_py.exists() or dest_py.is_symlink():
        raise errors.refused(409, "already_exists", f"'{stem}.py' already exists in this folder")
    dest_sidecar = presets.sidecar_path(item.py_file.parent, stem) if item.sidecar is not None else None
    if dest_sidecar is not None and (dest_sidecar.exists() or dest_sidecar.is_symlink()):
        raise errors.refused(409, "already_exists", f"'{dest_sidecar.name}' already exists in this folder")
    created: list[Path] = []
    try:
        shutil.copy2(item.py_file, dest_py)
        created.append(dest_py)
        if kind == "model" and label:
            _update_copied_model_name(dest_py, label, stem)
        if item.sidecar is not None and dest_sidecar is not None:
            shutil.copy2(item.sidecar, dest_sidecar)
            created.append(dest_sidecar)
        return dest_py
    except BaseException:
        for path in created:
            path.unlink(missing_ok=True)
        raise
