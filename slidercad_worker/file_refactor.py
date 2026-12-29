"""Rename or move a model, a helper or a folder, and rewrite every import that names what moved.

plan() works out everything in memory and touches nothing: where each file goes, and the new bytes of
each file that imports one of them, in any library. apply() then does all of it or none of it.
Start reading at plan().
"""

from __future__ import annotations

import ast
import errno
import hashlib
import json
import keyword
import os
import re
import shutil
import sys
import traceback
from collections.abc import Iterable
from dataclasses import dataclass, field
from pathlib import Path
from typing import Any

from . import (
    discovery,
    errors,
    folder_imports,
    import_rewrite,
    library_isolation,
    library_items,
    presets,
    rename,
    source_edit,
)
from .import_rewrite import ModuleName

_NOT_IN_FOLDER_NAMES = re.compile(r'[\x00-\x1f\x7f/\\:*?"<>|]')


@dataclass(frozen=True)
class Request:
    """What to rename or move, and to what. None leaves that as it is."""

    kind: str  # "model", "helper" or "folder"
    library_id: str
    # A model's ID, or a helper's or folder's path from the library root.
    target: str
    # A model's display name.
    name: str | None = None
    # The file name without .py, or the folder's own name.
    new_name: str | None = None
    target_library_id: str | None = None
    # The folder to put it in, from the root of the target library ("").
    target_folder: str | None = None


@dataclass(frozen=True)
class Edit:
    """A file's contents before and after. `path` is where it is before the move."""

    path: Path
    old: bytes
    new: bytes


@dataclass
class Plan:
    source_lib: dict[str, Any]
    target_lib: dict[str, Any]
    source: Path
    target: Path
    # The model or helper file, None for a folder.
    py_file: Path | None
    # Renames on disk, in order: each path is as the ones before leave it.
    moves: list[tuple[Path, Path]] = field(default_factory=list)
    edits: list[Edit] = field(default_factory=list)
    moved_models: list[dict[str, str]] = field(default_factory=list)
    companion_files: list[str] = field(default_factory=list)
    rewrites: list[dict[str, Any]] = field(default_factory=list)
    read_only_importers: list[dict[str, str]] = field(default_factory=list)
    unrewritable: list[dict[str, str]] = field(default_factory=list)
    imports_checked: bool = True
    fingerprint: str = ""

    @property
    def changed(self) -> bool:
        return bool(self.moves or self.edits)

    def relocate(self, path: Path) -> Path:
        """Where `path` is after the moves."""
        for old, new in self.moves:
            if path == old:
                path = new
            elif path.is_relative_to(old):
                path = new / path.relative_to(old)
        return path

    def library_after(self, lib: dict[str, Any], path: Path) -> dict[str, Any]:
        """The library that `path`, a file of `lib`, is in after the moves."""
        new = self.relocate(path)
        if new == path or (lib is not self.source_lib and new.is_relative_to(lib["root"])):
            return lib
        return self.target_lib

    def preview(self) -> dict[str, Any]:
        return {
            "ok": True,
            "can_apply": not self.unrewritable,
            "changed": self.changed,
            "source_path": self.source.relative_to(self.source_lib["root"]).as_posix(),
            "target_path": self.target.relative_to(self.target_lib["root"]).as_posix(),
            "target_library_id": self.target_lib["id"],
            "target_library_name": self.target_lib["name"],
            "moved_models": self.moved_models,
            "companion_files": self.companion_files,
            "rewrites": self.rewrites,
            "read_only_importers": self.read_only_importers,
            "unrewritable": self.unrewritable,
            "imports_checked": self.imports_checked,
            "fingerprint": self.fingerprint,
        }


def plan(
    libraries: library_isolation.Libraries,
    models: Iterable[dict[str, Any]],
    helpers: Iterable[dict[str, Any]],
    request: Request,
) -> Plan:
    """Everything `request` would do. Raises HttpError when it cannot be done at all; imports that cannot
    be rewritten are listed as `unrewritable` instead, and then nothing may be applied."""
    models = list(models)
    source_lib = _editable_library(libraries, request.library_id)
    target_lib = _editable_library(libraries, request.target_library_id or request.library_id)

    if request.kind == "folder":
        if request.name is not None:
            raise errors.refused(400, "invalid_request", "Only a model has a display name")
        folder = _existing_folder(source_lib, request.target)
        if folder == source_lib["root"]:
            raise errors.refused(400, "invalid_folder", "A library's own folder cannot be renamed or moved here")
        parent = _target_parent(source_lib, target_lib, folder, request.target_folder)
        name = folder.name if request.new_name is None else _folder_name(request.new_name)
        planned = Plan(source_lib, target_lib, folder, parent / name, None)
        if planned.target != folder:
            planned.moves.append((folder, planned.target))
            planned.moves += _renamed_sidecars(folder, planned.target, models)
        name_edit = None
    else:
        item = library_items.find(libraries, models, helpers, request.library_id, request.kind, request.target)
        planned = _plan_item(item, target_lib, request)
        name_edit = _display_name(item, request, planned)

    if planned.moves:
        _check_moves(libraries, planned)
    planned.companion_files = _companions(planned, models)
    planned.moved_models = _moved_models(libraries, planned, models, name_edit)
    _plan_edits(libraries, planned, name_edit)
    planned.fingerprint = _fingerprint(planned)
    return planned


# --- What moves where ---


def _editable_library(libraries: library_isolation.Libraries, library_id: str) -> dict[str, Any]:
    lib = libraries.get(library_id)
    if lib is None:
        raise errors.refused(404, "library_not_found", f"Unknown library: {library_id}")
    if lib["read_only"]:
        raise errors.refused(403, "library_read_only", f'"{lib["name"]}" is read-only')
    return lib


def _existing_folder(lib: dict[str, Any], rel: str) -> Path:
    """The folder at `rel`, a slash path from the library's root ("" for the root), that discovery looks in."""
    segments = rel.split("/") if rel else []
    if any(
        segment in ("", ".", "..") or "\\" in segment or discovery.is_skipped_dir(segment, at_root=index == 0)
        for index, segment in enumerate(segments)
    ):
        raise errors.refused(400, "invalid_folder", f"Folder '{rel}' is not one SliderCAD lists")
    root: Path = lib["root"]
    folder = root.joinpath(*segments)
    if not folder.is_dir() or not folder.resolve().is_relative_to(root):
        raise errors.refused(400, "invalid_folder", f"Folder '{rel}' was not found in the library")
    return folder


def _target_parent(source_lib: dict[str, Any], target_lib: dict[str, Any], moving: Path, target: str | None) -> Path:
    """The folder that `moving` goes in: the one asked for, or the same one as now."""
    if target is None:
        target = "" if moving.parent == source_lib["root"] else moving.parent.relative_to(source_lib["root"]).as_posix()
    return _existing_folder(target_lib, target)


def _folder_name(raw: str) -> str:
    name = raw.strip()
    if not name or len(name) > 64 or _NOT_IN_FOLDER_NAMES.search(name) or name[0] == "." or name[-1] == ".":
        raise errors.refused(400, "invalid_name", f"'{name}' cannot be a folder's name")
    return name


def _file_stem(raw: str) -> str:
    stem = raw.strip()
    if stem.lower().endswith(".py"):
        stem = stem[:-3].strip()
    if not stem:
        raise errors.refused(400, "invalid_name", "File name cannot be empty")
    if not rename.VALID_MODEL_STEM_RE.match(stem) or stem in ("__init__", "params"):
        raise errors.refused(
            400,
            "invalid_name",
            "File name must be a valid Python identifier (letters, digits, underscores; cannot start with a digit)",
        )
    return stem


def _plan_item(item: library_items.Item, target_lib: dict[str, Any], request: Request) -> Plan:
    """The moves for a model or helper: its own folder and the file in it, or its files."""
    source = item.folder or item.py_file
    old_stem = item.py_file.stem
    stem = old_stem if request.new_name is None else _file_stem(request.new_name)
    if stem != old_stem and (stem.startswith("_") or stem == "setup"):
        raise errors.refused(
            400, "invalid_name", f"'{stem}' is reserved; SliderCAD would not list a {item.kind} with that name"
        )
    parent = _target_parent(item.lib, target_lib, source, request.target_folder)
    if item.folder is not None:
        planned = Plan(item.lib, target_lib, source, parent / stem, item.py_file)
        if planned.target != source:
            planned.moves.append((source, planned.target))
        if stem != old_stem:
            planned.moves.append((planned.target / item.py_file.name, planned.target / f"{stem}.py"))
        return planned
    planned = Plan(item.lib, target_lib, source, parent / f"{stem}.py", item.py_file)
    if planned.target != source:
        planned.moves.append((source, planned.target))
        if item.sidecar is not None:
            planned.moves.append((item.sidecar, presets.sidecar_path(parent, stem)))
    return planned


def _renamed_sidecars(old: Path, new: Path, models: list[dict[str, Any]]) -> list[tuple[Path, Path]]:
    """The presets files in a folder that go by another name once it does: <name>/<name>.py keeps its own in
    presets.json, and any other file in <file>.presets.json."""
    moves = []
    for path in (Path(meta["path"]) for meta in models):
        if path.parent == old and presets.sidecar_path(old, path.stem).is_file():
            before, after = (presets.sidecar_path(folder, path.stem).name for folder in (old, new))
            if before != after:
                moves.append((new / before, new / after))
    # The one that gives up presets.json goes before one that takes it.
    return sorted(moves, key=lambda move: move[0].name != "presets.json")


def _exists_besides(path: Path, own: Path) -> bool:
    """Whether something is at `path` that is not `own`, which it is when only the case of its name changes."""
    return os.path.lexists(path) and not (os.path.lexists(own) and os.path.samestat(path.lstat(), own.lstat()))


def _check_moves(libraries: library_isolation.Libraries, planned: Plan) -> None:
    """Refuse a move onto something that is there, or to where SliderCAD or Python would not find it."""
    source, target, target_root = planned.source, planned.target, planned.target_lib["root"]
    is_folder = source.is_dir()
    if is_folder and target != source and target.parent.is_relative_to(source):
        raise errors.refused(400, "invalid_folder", "A folder cannot be moved into itself")
    if is_folder and discovery.is_skipped_dir(target.name, at_root=target.parent == target_root):
        raise errors.refused(
            400, "invalid_name", f"'{target.name}' is reserved; SliderCAD does not list a folder like that"
        )

    for lib in libraries:
        if is_folder and lib["root"].is_relative_to(source):
            raise errors.refused(409, "folder_holds_library", f'This folder holds the library "{lib["name"]}"')
        if lib["read_only"] and any(path.is_relative_to(lib["root"]) for path in (source, target)):
            raise errors.refused(403, "library_read_only", f'"{lib["name"]}" is read-only')

    # A later move is of a file that the first one brings along, so look for its name where that is now.
    first_old, first_new = planned.moves[0]
    vacated: set[Path] = set()
    for old, new in planned.moves:
        inside = is_folder and new != first_new and new.is_relative_to(first_new)
        now, own = (
            (first_old / new.relative_to(first_new), first_old / old.relative_to(first_new)) if inside else (new, old)
        )
        if now not in vacated and _exists_besides(now, own):
            raise errors.refused(409, "already_exists", f"'{new.name}' already exists there")
        vacated.add(own)

    # Python takes a.py and a/ for the same module, and SliderCAD gives a.py and a/a.py the same ID.
    own_file = planned.py_file or source
    beside = target.parent / f"{target.name}.py" if is_folder else target.with_suffix("")
    clashes = [beside] if is_folder or library_isolation.dir_has_python_code(beside) else []
    if not is_folder and target.parent.name == target.stem and target.parent != target_root:
        clashes.append(target.parent.parent / target.name)
    for clash in clashes:
        if clash not in (source, own_file) and clash.exists():
            raise errors.refused(409, "already_exists", f"'{clash.name}' already exists there, and the two would clash")

    name = target.name if is_folder else target.stem
    namespace = folder_imports.namespaces(libraries, planned.target_lib).get(name, planned.target_lib)
    if target.parent == target_root and namespace is not planned.target_lib:
        raise errors.refused(409, "already_exists", f"'{name}' is what files here import another library by")


def _companions(planned: Plan, models: list[dict[str, Any]]) -> list[str]:
    """The files that go along with what moves, other than the model or helper itself."""
    if not planned.moves:
        return []
    if not planned.source.is_dir():
        return [old.name for old, _ in planned.moves[1:]]
    known = {planned.py_file} if planned.py_file else {Path(meta["path"]) for meta in models}
    return sorted(
        entry.path
        for entry in library_items.read_entries(planned.source)
        if entry.kind in ("file", "link") and not entry.generated and planned.source / entry.path not in known
    )


# --- Names and IDs ---


@dataclass(frozen=True)
class _DisplayName:
    model_id: str
    # What the model is called afterwards.
    shown: str
    # What to write as its MODEL_NAME, or None to leave the source alone.
    write: str | None


def _display_name(item: library_items.Item, request: Request, planned: Plan) -> _DisplayName | None:
    """What a model is called after the change, or None for a helper."""
    if item.kind != "model":
        if request.name is not None:
            raise errors.refused(400, "invalid_request", "Only a model has a display name")
        return None
    current = item.meta["name"]
    stem = planned.relocate(item.py_file).stem
    if request.name is not None:
        name = request.name.strip()
        if not name:
            raise errors.refused(400, "invalid_name", "Model name cannot be empty")
        if len(name) > 120:
            raise errors.refused(400, "invalid_name", "Model name must be 120 characters or fewer")
        if name != current:
            return _DisplayName(item.meta["id"], name, name)
    # Without a MODEL_NAME a model is called after its file.
    declared = discovery.inspect_script_ast(item.py_file) or {}
    follows_file = stem != item.py_file.stem and not declared.get("model_name")
    return _DisplayName(item.meta["id"], discovery.humanize_name(stem) if follows_file else current, None)


def _moved_models(
    libraries: library_isolation.Libraries, planned: Plan, models: list[dict[str, Any]], name: _DisplayName | None
) -> list[dict[str, str]]:
    """Every model whose ID changes, and the one renamed."""
    moved: list[dict[str, str]] = []
    moving = {meta["id"] for meta in models if planned.relocate(Path(meta["path"])) != Path(meta["path"])}
    taken = {meta["id"] for meta in models} - moving
    for meta in models:
        new_id = meta["id"]
        if meta["id"] in moving:
            path = Path(meta["path"])
            lib = planned.library_after(libraries.by_id[meta["library_id"]], path)
            base = f"{lib['id']}/{discovery.local_id(planned.relocate(path).relative_to(lib['root']))}"
            new_id = discovery.unique_id(base, taken)
            taken.add(new_id)
        is_target = name is not None and name.model_id == meta["id"]
        shown = name.shown if name is not None and is_target else meta["name"]
        if new_id != meta["id"] or shown != meta["name"]:
            moved.append({"old_id": meta["id"], "new_id": new_id, "name": shown})
    return moved


# --- Imports ---


class _Relocated:
    """What one file's imports become after the moves (an import_rewrite.Renames)."""

    def __init__(
        self,
        libraries: library_isolation.Libraries,
        planned: Plan,
        lib: dict[str, Any],
        py_file: Path,
        resolvers: dict[str, folder_imports.Resolver],
    ) -> None:
        self.libraries = libraries
        self.planned = planned
        self.lib = lib
        self.lib_after = planned.library_after(lib, py_file)
        self.py_file = py_file
        self.package_after = planned.relocate(py_file).parent
        self.before = resolvers[lib["id"]]
        self.after = resolvers[self.lib_after["id"]]

    def package(self, name: ModuleName) -> ModuleName:
        path = self.before.resolve(self.py_file, *name)
        return name if path is None else self.name_after(name, path)

    def module(self, package: ModuleName, name: str) -> tuple[ModuleName, str] | None:
        old = ModuleName(package.level, (*package.parts, name))
        path = self.before.resolve(self.py_file, *old)
        if path is None:
            return None
        new = self.name_after(old, path, in_package=True)
        return ModuleName(new.level, new.parts[:-1]), new.parts[-1]

    def defines(self, package: ModuleName, name: str) -> bool:
        path = self.before.resolve(self.py_file, *package)
        init = path / "__init__.py" if path is not None else None
        # What a file imports into itself says nothing about where it imports it from.
        return init is not None and init != self.py_file and self._binds(init, name, set())

    def _binds(self, py_file: Path, name: str, seen: set[Path]) -> bool:
        """Whether running `py_file` as a module leaves it with a `name` of its own."""
        if py_file in seen or not py_file.is_file():
            return False
        seen.add(py_file)
        try:
            tree = source_edit.SourceFile.read(py_file).tree
        except (OSError, SyntaxError, ValueError):
            return False
        for node in discovery.module_level_statements(tree):
            if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)) and node.name == name:
                return True
            if isinstance(node, (ast.Assign, ast.AnnAssign)):
                targets = node.targets if isinstance(node, ast.Assign) else [node.target]
                if any(isinstance(n, ast.Name) and n.id == name for target in targets for n in ast.walk(target)):
                    return True
            if isinstance(node, (ast.Import, ast.ImportFrom)) and any(
                (alias.asname or alias.name.partition(".")[0]) == name for alias in node.names
            ):
                return True
            if isinstance(node, ast.ImportFrom) and node.names[0].name == "*":
                parts = node.module.split(".") if node.module else []
                source = self.before.resolve(py_file, node.level, parts)
                if source is not None and source.is_dir():
                    source = source / "__init__.py"
                if source is not None and self._binds(source, name, seen):
                    return True
        return False

    def name_after(self, old: ModuleName, path: Path, in_package: bool = False) -> ModuleName:
        """What to call the module or package at `path`, which the file calls `old`, after the moves.

        `in_package` asks for a name with something before it to import the last part from.
        """
        new_path = self.planned.relocate(path)
        if new_path == path and self.package_after == self.py_file.parent:
            return old
        new = self._relative(old, path, new_path, in_package) if old.level else None
        new = new or self._absolute(old, path, new_path)
        if new == old:
            return old
        for part in new.parts:
            if not part.isidentifier() or keyword.iskeyword(part):
                raise source_edit.EditRejected(
                    f"It imports `{old}`, which would be in '{part}', and Python cannot import from a name like that"
                )
        return new

    def _relative(self, old: ModuleName, path: Path, new_path: Path, in_package: bool) -> ModuleName | None:
        """The name relative to the file, or None when the two no longer share a package."""
        root: Path = self.lib_after["root"]
        module = new_path.with_suffix("") if path.is_file() else new_path
        anchor = self.package_after
        for _ in range(old.level - 1):
            anchor = anchor.parent
        if anchor.is_relative_to(root) and anchor.joinpath(*old.parts) == module:
            return old
        holder = new_path.parent if in_package or path.is_file() else new_path
        anchor, level = self.package_after, 1
        while not holder.is_relative_to(anchor):
            anchor, level = anchor.parent, level + 1
        # The library's root is no package, so nothing is relative to it.
        if anchor == root or not anchor.is_relative_to(root):
            return None
        return ModuleName(level, module.relative_to(anchor).parts)

    def _absolute(self, old: ModuleName, path: Path, new_path: Path) -> ModuleName:
        module = new_path.with_suffix("") if path.is_file() else new_path
        used = old.parts[0] if old.level == 0 else ""
        used_lib = self.before.namespace(used)
        root: Path = self.lib_after["root"]
        if new_path.is_relative_to(root):
            parts = module.relative_to(root).parts
            if not parts:
                raise source_edit.EditRejected(f"It imports `{old}`, which has no name outside its folder")
            top = parts[0]
            is_new = top != used or used_lib is not None
            if is_new and (
                top in sys.stdlib_module_names
                or top in sys.builtin_module_names
                or self.libraries.is_installed_package(top)
            ):
                raise source_edit.EditRejected(
                    f"It imports `{old}`, which would become `{'.'.join(parts)}`, "
                    f"but Python has another module called `{top}`"
                )
            return ModuleName(0, parts)

        lib = self.planned.target_lib if new_path != path else used_lib or self.lib
        names = [name for name, other in self.after.namespaces.items() if other is lib and self.after.namespace(name)]
        if not names:
            raise source_edit.EditRejected(
                f'It imports `{old}`, which would be in "{lib["name"]}", '
                f'but "{self.lib_after["name"]}" has no name to import that library by'
            )
        # Those that library.json gives come first.
        namespace = used if used in names else names[0]
        return ModuleName(0, (namespace, *module.relative_to(lib["root"]).parts))


def _plan_edits(libraries: library_isolation.Libraries, planned: Plan, name: _DisplayName | None) -> None:
    """Plan the new contents of every file that imports something that moves, and of the renamed model."""
    sources: dict[Path, source_edit.SourceFile] = {}
    spans: dict[Path, list[source_edit.Span]] = {}
    refs: dict[Path, dict[str, str]] = {}
    refused: dict[Path, str] = {}

    def incomplete(_error: OSError) -> None:
        planned.imports_checked = False

    available = [lib for lib in libraries if lib["root"].is_dir()] if planned.moves else []
    if planned.moves and len(available) < len(libraries):
        planned.imports_checked = False
    resolvers = {lib["id"]: folder_imports.Resolver(libraries, lib) for lib in available}
    for lib in available:
        for py_file in folder_imports.python_files(lib["root"], incomplete):
            try:
                if py_file not in sources:
                    sources[py_file] = source_edit.SourceFile.read(py_file)
            except (OSError, SyntaxError, ValueError):
                planned.imports_checked = False
                continue
            try:
                found = import_rewrite.plan(sources[py_file], _Relocated(libraries, planned, lib, py_file, resolvers))
            except source_edit.EditRejected as exc:
                refused[py_file] = str(exc)
                refs.setdefault(py_file, folder_imports.file_ref(lib, py_file))
                continue
            if not found:
                continue
            # A file is in two libraries when one is inside the other.
            if spans.setdefault(py_file, found) != found:
                refused[py_file] = "It is in two libraries, which would import what moves by different names"
            refs.setdefault(py_file, folder_imports.file_ref(lib, py_file))

    locked = [lib["root"] for lib in libraries if lib["read_only"]]
    for py_file, ref in refs.items():
        if any(py_file.is_relative_to(root) for root in locked):
            planned.read_only_importers.append(ref)
            spans.pop(py_file, None)
            continue
        if py_file.is_symlink():
            refused.setdefault(py_file, "It is a link to another file")
        else:
            try:
                source_edit.apply_spans(sources[py_file], spans.get(py_file, []), str(py_file))
            except source_edit.EditRejected as exc:
                refused.setdefault(py_file, str(exc))
        if py_file in refused:
            planned.unrewritable.append({**ref, "reason": refused[py_file]})
            spans.pop(py_file, None)
            continue
        planned.rewrites.append({**ref, "changes": _line_changes(sources[py_file], spans[py_file])})

    if name is not None and name.write is not None and planned.py_file is not None:
        py_file = planned.py_file
        try:
            src = sources.get(py_file) or source_edit.SourceFile.read(py_file)
        except (SyntaxError, ValueError) as exc:
            raise errors.refused(422, "invalid_source", f"Cannot update {py_file.name} for the rename: {exc}") from exc
        if py_file.is_symlink():
            raise errors.refused(422, "invalid_source", f"Cannot update {py_file.name} for the rename: it is a link")
        sources[py_file] = src
        edit = rename.model_name_edit(src, name.write, planned.relocate(py_file).stem)
        if edit is not None:
            spans.setdefault(py_file, []).append(edit)

    for py_file, planned_spans in spans.items():
        src = sources[py_file]
        try:
            new = source_edit.apply_spans(src, planned_spans, str(py_file))
        except source_edit.EditRejected as exc:
            raise errors.refused(422, "invalid_source", f"Cannot update {py_file.name}: {exc}") from exc
        if new != src.raw:
            planned.edits.append(Edit(py_file, src.raw, new))


def _line_changes(src: source_edit.SourceFile, spans: list[source_edit.Span]) -> list[dict[str, Any]]:
    """The lines that import edits change, as they are and as they will be."""
    by_line: dict[int, list[source_edit.Span]] = {}
    for span in spans:
        by_line.setdefault(src.line_at(span[0]), []).append(span)
    changes = []
    for line, edits in sorted(by_line.items()):
        start, end = src.line_start(line), src.line_start(line + 1)
        new = bytearray(src.raw[start:end])
        for left, right, text in sorted(edits, reverse=True):
            new[left - start : right - start] = text
        changes.append(
            {"line": line, "old_text": src.text(start, end).strip(), "new_text": new.decode("utf-8").strip()}
        )
    return changes


def _fingerprint(planned: Plan) -> str:
    """Changes when the plan does, or anything it was made from: what moves, and each file it rewrites."""
    # The later moves of a folder are of files that are in it, and so are in its fingerprint.
    moving = dict.fromkeys([planned.source, *(old for old, _ in planned.moves if os.path.lexists(old))])
    facts = [
        [[str(old), str(new)] for old, new in planned.moves],
        library_items.fingerprint(moving),
        [[str(e.path), hashlib.sha256(e.old).hexdigest(), hashlib.sha256(e.new).hexdigest()] for e in planned.edits],
    ]
    return hashlib.sha256(json.dumps(facts).encode("utf-8", "surrogateescape")).hexdigest()


# --- Doing it ---


def apply(planned: Plan) -> None:
    """Carry out a plan: all of it, or on any failure none of it."""
    if planned.unrewritable:
        listed = "; ".join(f"{item['path']}: {item['reason']}" for item in planned.unrewritable)
        raise errors.refused(422, "imports_not_rewritable", f"Some imports cannot be rewritten. {listed}")

    undo: list[tuple[str, Path, Any]] = []
    # What stays goes first: a file that cannot be written is found out before anything has moved.
    staying = [edit for edit in planned.edits if planned.relocate(edit.path) == edit.path]
    moving = [edit for edit in planned.edits if planned.relocate(edit.path) != edit.path]
    try:
        for edit in staying:
            source_edit.atomic_write_bytes(edit.path, edit.new)
            undo.append(("write", edit.path, edit.old))
        for old, new in planned.moves:
            _move(old, new)
            undo.append(("move", new, old))
        for edit in moving:
            path = planned.relocate(edit.path)
            source_edit.atomic_write_bytes(path, edit.new)
            undo.append(("write", path, edit.old))
    except Exception as exc:
        failed = _roll_back(undo)
        if failed:
            raise errors.refused(
                500, "refactor_failed", f"It failed ({exc}), and could not be undone for: {', '.join(failed)}"
            ) from exc
        if isinstance(exc, errors.HttpError):
            raise
        raise errors.refused(500, "refactor_failed", f"Nothing was changed, because it failed: {exc}") from exc


def _roll_back(undo: list[tuple[str, Path, Any]]) -> list[str]:
    """Undo each step, the last one first. Returns the files that could not be put back."""
    failed = []
    for action, path, before in reversed(undo):
        try:
            if action == "write":
                source_edit.atomic_write_bytes(path, before)
            else:
                _move(path, before)
        except Exception:
            traceback.print_exc()
            failed.append(str(path))
    return failed


def _move(old: Path, new: Path) -> None:
    """Rename a file or folder, which must not replace anything, also to another drive."""
    if _exists_besides(new, old):
        raise errors.refused(409, "already_exists", f"'{new.name}' already exists there")
    try:
        source_edit.replace_with_retry(old, new)
    except OSError as exc:
        if exc.errno != errno.EXDEV and getattr(exc, "winerror", None) != 17:
            raise
        _move_across_drives(old, new)


def _move_across_drives(old: Path, new: Path) -> None:
    """Copy, then swap the copy in and the original out by renaming, so neither is ever there in part."""
    copy = new.with_name(f".{new.name}.slidercad-new")
    aside = old.with_name(f".{old.name}.slidercad-old")
    try:
        if old.is_dir() and not old.is_symlink():
            shutil.copytree(old, copy, symlinks=True)
        else:
            shutil.copy2(old, copy, follow_symlinks=False)
        source_edit.replace_with_retry(old, aside)
        try:
            source_edit.replace_with_retry(copy, new)
        except OSError:
            source_edit.replace_with_retry(aside, old)
            raise
    except OSError:
        _discard(copy)
        raise
    _discard(aside)


def _discard(path: Path) -> None:
    if path.is_dir() and not path.is_symlink():
        shutil.rmtree(path, ignore_errors=True)
    else:
        path.unlink(missing_ok=True)
