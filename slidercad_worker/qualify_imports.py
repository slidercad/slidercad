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

import ast
import re
from pathlib import Path

from slidercad import _library_imports

from . import errors, source_edit

# `from` and the whitespace (or backslash continuation) before the module name.
_FROM_KEYWORD = re.compile(rb"from(?:\s|\\\r?\n)+")


class _Rewriter:
    """Plans the edits that qualify one file's imports of `root`'s own modules with `namespace`."""

    def __init__(self, src: source_edit.SourceFile, root: Path, namespace: str, moving: set[Path]) -> None:
        self.src = src
        self.root = root
        self.namespace = namespace
        self.moving = moving
        self.spans: list[source_edit.Span] = []
        # Names bound by a dotted `import a.b` that gets rewritten: their uses must become `ns.a`.
        self.dotted_bindings: set[str] = set()
        self.rewritten_imports: set[int] = set()

    def provided(self, dotted: str) -> bool:
        """Whether a plain import of `dotted` reaches the library's own file."""
        return _library_imports.library_provides([self.root], dotted.partition(".")[0], self.namespace)

    def is_moving(self, dotted: str) -> bool:
        parts = dotted.split(".")
        candidates = (
            self.root.joinpath(*parts[:-1], parts[-1] + ".py"),
            self.root.joinpath(*parts, "__init__.py"),
        )
        return any(path.is_file() and path.resolve() in self.moving for path in candidates)

    def insert(self, offset: int, text: str) -> None:
        self.spans.append((offset, offset, text.encode("utf-8")))

    def expect_at(self, offset: int, text: str, what: str) -> None:
        """Refuse an import whose name is not written as one plain token (`a . b`, a line break)."""
        if self.src.raw[offset : offset + len(text.encode("utf-8"))] != text.encode("utf-8"):
            raise source_edit.EditRejected(f"Cannot rewrite {what}: it is not written on one line")

    def plan(self) -> list[source_edit.Span]:
        for node in ast.walk(self.src.tree):
            if isinstance(node, ast.ImportFrom) and node.level == 0 and node.module:
                self.from_import(node)
            elif isinstance(node, ast.Import):
                self.plain_import(node)
        if self.dotted_bindings:
            self.qualify_dotted_uses()
        return self.spans

    def from_import(self, node: ast.ImportFrom) -> None:
        module = node.module or ""
        if not self.provided(module):
            return
        if self.is_moving(module):
            return
        # `from a import b, c` where b and c are files that are moving: they stay plain.
        moved = [alias.name for alias in node.names if alias.name != "*" and self.is_moving(f"{module}.{alias.name}")]
        if moved and len(moved) == len(node.names):
            return
        if moved:
            raise source_edit.EditRejected(
                f"Cannot rewrite `from {module} import ...`: it imports both files that are moving ({', '.join(moved)}) "
                "and others that are not"
            )
        keyword = _FROM_KEYWORD.match(self.src.raw, self.src.offset(node.lineno, node.col_offset))
        if keyword is None:
            raise source_edit.EditRejected(f"Cannot rewrite `from {module} import ...`")
        self.expect_at(keyword.end(), module, f"`from {module} import ...`")
        self.insert(keyword.end(), f"{self.namespace}.")

    def plain_import(self, node: ast.Import) -> None:
        for alias in node.names:
            top = alias.name.partition(".")[0]
            if not self.provided(alias.name) or self.is_moving(alias.name):
                continue
            start = self.src.offset(alias.lineno, alias.col_offset)
            self.expect_at(start, alias.name, f"`import {alias.name}`")
            self.insert(start, f"{self.namespace}.")
            if alias.asname is None:
                if "." in alias.name:
                    # `import a.b` binds `a`, which must now mean `ns.a`.
                    self.dotted_bindings.add(top)
                else:
                    self.insert(start + len(alias.name.encode("utf-8")), f" as {alias.name}")
            self.rewritten_imports.add(id(alias))

    def qualify_dotted_uses(self) -> None:
        """Turn each use of a name bound by a rewritten `import a.b` into `ns.a`.

        Refused when the name (or the namespace) is bound some other way in the file, since a use
        could not then be told from the import's.
        """
        taken = {self.namespace} | self.dotted_bindings
        for node in ast.walk(self.src.tree):
            for name in self.other_bindings(node):
                if name in taken:
                    raise source_edit.EditRejected(
                        f"Cannot rewrite `import {name}...`: `{name}` is also used for something else in this file"
                    )
        for node in ast.walk(self.src.tree):
            if isinstance(node, ast.Name) and isinstance(node.ctx, ast.Load) and node.id in self.dotted_bindings:
                span = self.src.span(node)
                if span is not None:
                    self.insert(span[0], f"{self.namespace}.")

    def other_bindings(self, node: ast.AST) -> list[str]:
        """Names `node` binds, other than through the imports being rewritten."""
        if isinstance(node, ast.Name) and not isinstance(node.ctx, ast.Load):
            return [node.id]
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            return [node.name]
        if isinstance(node, ast.arg):
            return [node.arg]
        if isinstance(node, ast.ExceptHandler) and node.name:
            return [node.name]
        if isinstance(node, ast.alias) and id(node) not in self.rewritten_imports:
            return [node.asname or node.name.partition(".")[0]]
        return []


def plan(py_file: Path, root: Path, namespace: str, moving: set[Path]) -> bytes | None:
    """The file's new bytes with its imports of `root`'s own modules qualified, or None if none change.

    `moving` holds the resolved paths of library files that move together with this one.
    """
    try:
        src = source_edit.SourceFile.read(py_file)
        spans = _Rewriter(src, root, namespace, moving).plan()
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
