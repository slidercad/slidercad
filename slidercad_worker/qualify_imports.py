"""Point a model's plain imports at the library it came from, so it keeps working in another library.

Inside a library, files import each other by top-level name: `from components.clip import ClipParams`.
That resolves because the library's own root is on `sys.path`. Once a model is copied to a different
library those names no longer reach the original files, but the original library is still importable
by its namespace, so the same import written `from slidercad_models.components.clip import ClipParams`
does. This rewrites the imports of a copied model that way and touches nothing else (comments,
formatting and line endings stay as the author left them; see source_edit).

Left alone: relative imports; imports of anything the library does not provide (the standard library,
installed packages, other libraries' namespaces, and the library's own namespace already); and an
import of a file that is moving along with the model, since that file lands at the same relative path
in the new library and the plain name finds it there.
"""

from __future__ import annotations

from pathlib import Path

from slidercad import _library_imports

from . import errors, import_rewrite, source_edit
from .import_rewrite import ModuleName


class _Qualified:
    """The names of `root`'s own modules once they are reached through `namespace` (an import_rewrite.Renames)."""

    def __init__(self, root: Path, namespace: str, moving: set[Path]) -> None:
        self.root = root
        self.namespace = namespace
        self.moving = moving

    def package(self, name: ModuleName) -> ModuleName:
        if name.level or not _library_imports.library_provides([self.root], name.parts[0], self.namespace):
            return name
        return name if self.is_moving(name.parts) else ModuleName(0, (self.namespace, *name.parts))

    def module(self, package: ModuleName, name: str) -> tuple[ModuleName, str] | None:
        parts = (*package.parts, name)
        path = self.root.joinpath(*parts)
        if package.level or not (path.is_dir() or path.with_name(f"{name}.py").is_file()):
            return None
        renamed = self.package(ModuleName(0, parts))
        return ModuleName(0, renamed.parts[:-1]), name

    def defines(self, package: ModuleName, name: str) -> bool:
        return False

    def is_moving(self, parts: tuple[str, ...]) -> bool:
        module = self.root.joinpath(*parts)
        return any(
            path.is_file() and path.resolve() in self.moving
            for path in (module.with_name(f"{module.name}.py"), module / "__init__.py")
        )


def plan(py_file: Path, root: Path, namespace: str, moving: set[Path]) -> bytes | None:
    """The file's new bytes with its imports of `root`'s own modules qualified, or None if none change.

    `moving` holds the resolved paths of library files that move together with this one.
    """
    try:
        src = source_edit.SourceFile.read(py_file)
        spans = import_rewrite.plan(src, _Qualified(root, namespace, moving))
        if not spans:
            return None
        return source_edit.apply_spans(src, spans, str(py_file))
    except (SyntaxError, ValueError, source_edit.EditRejected) as exc:
        raise errors.HttpError(422, f"Cannot update {py_file.name}'s imports for the move: {exc}") from exc


def apply(py_file: Path, root: Path, namespace: str, moving: set[Path]) -> bool:
    """Rewrite `py_file` in place. Returns whether anything changed."""
    new_bytes = plan(py_file, root, namespace, moving)
    if new_bytes is None:
        return False
    source_edit.atomic_write_bytes(py_file, new_bytes)
    return True
