"""Rewrite a file's imports when the modules it names go by other names.

What a module is called afterwards comes from a `Renames`; everything here is about writing that into
the source and touching nothing else. An import that cannot be rewritten without guessing is refused
with EditRejected.
"""

from __future__ import annotations

import ast
import re
from typing import NamedTuple, Protocol

from .source_edit import EditRejected, SourceFile, Span

# `from` and the whitespace (or backslash continuation) before the module name.
_FROM_KEYWORD = re.compile(rb"from(?:\s|\\\r?\n)+")


class ModuleName(NamedTuple):
    """A module as an import writes it: how many dots it starts with, and the names after them."""

    level: int
    parts: tuple[str, ...]

    def __str__(self) -> str:
        return "." * self.level + ".".join(self.parts)


class Renames(Protocol):
    """What the modules that one file imports are called afterwards. Each may raise EditRejected."""

    def package(self, name: ModuleName) -> ModuleName:
        """What the `name` of a `from <name> import` becomes, for the things defined in it."""

    def module(self, package: ModuleName, name: str) -> tuple[ModuleName, str] | None:
        """The package and name that the module `name` of `package` goes by, or None if it is no known module."""

    def defines(self, package: ModuleName, name: str) -> bool:
        """Whether `package` itself defines `name`, so that `from <package> import <name>` is not the module."""


def plan(src: SourceFile, renames: Renames) -> list[Span]:
    """The edits that bring the file's imports, and its uses of what they bind, in line with `renames`."""
    rewriter = _Rewriter(src, renames)
    for node in ast.walk(src.tree):
        if isinstance(node, ast.ImportFrom):
            rewriter.from_import(node)
        elif isinstance(node, ast.Import):
            rewriter.plain_import(node)
    rewriter.dotted_uses()
    return rewriter.spans


def _bound_names(node: ast.AST) -> list[str]:
    """The names a node binds other than by importing."""
    if isinstance(node, ast.Name) and not isinstance(node.ctx, ast.Load):
        return [node.id]
    if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
        return [node.name]
    if isinstance(node, ast.arg):
        return [node.arg]
    if isinstance(node, (ast.ExceptHandler, ast.MatchAs, ast.MatchStar)) and node.name:
        return [node.name]
    if isinstance(node, ast.MatchMapping) and node.rest:
        return [node.rest]
    return []


class _Rewriter:
    def __init__(self, src: SourceFile, renames: Renames) -> None:
        self.src = src
        self.renames = renames
        self.spans: list[Span] = []
        # Top-level names bound by the file's `import a.b` statements: those that were rewritten, as they
        # were, and all of them as they are afterwards.
        self.renamed_tops: set[str] = set()
        self.new_tops: set[str] = set()

    def replace(self, start: int, old: str, new: str, what: str) -> None:
        """Replace a name, refusing one that is not written as one plain token (`a . b`, a line break)."""
        end = start + len(old.encode("utf-8"))
        if self.src.raw[start:end] != old.encode("utf-8"):
            raise EditRejected(f"Cannot rewrite {what}: it is not written on one line")
        self.spans.append((start, end, new.encode("utf-8")))

    def from_import(self, node: ast.ImportFrom) -> None:
        old = ModuleName(node.level, tuple(node.module.split(".")) if node.module else ())
        # Where each name comes from afterwards, and what it is called there.
        targets: list[tuple[ModuleName, str]] = []
        for alias in node.names:
            is_own = alias.name == "*" or self.renames.defines(old, alias.name)
            target = None if is_own else self.renames.module(old, alias.name)
            targets.append(target or (self.renames.package(old), alias.name))
        if all(target == (old, alias.name) for target, alias in zip(targets, node.names, strict=True)):
            return

        what = f"`from {old} import ...`"
        packages = list(dict.fromkeys(package for package, _ in targets))
        if len(packages) > 1 or packages[0] == ModuleName(0, ()):
            self.split(node, packages, targets, what)
            return
        if packages[0] != old:
            keyword = _FROM_KEYWORD.match(self.src.raw, self.src.offset(node.lineno, node.col_offset))
            if keyword is None:
                raise EditRejected(f"Cannot rewrite {what}")
            self.replace(keyword.end(), str(old), str(packages[0]), what)
        for alias, (_, name) in zip(node.names, targets, strict=True):
            if name != alias.name:
                span = self.src.span(alias)
                if span is None:
                    raise EditRejected(f"Cannot rewrite {what}")
                self.spans.append((*span, _named(name, alias).encode("utf-8")))

    def split(
        self,
        node: ast.ImportFrom,
        packages: list[ModuleName],
        targets: list[tuple[ModuleName, str]],
        what: str,
    ) -> None:
        """Write one statement per package, in place of one whose names are no longer in the same one."""
        span = self.src.span(node)
        line_start, line_end = self.src.line_start(node.lineno), self.src.line_start(node.lineno + 1)
        if (
            span is None
            or node.end_lineno != node.lineno
            or self.src.raw[line_start : span[0]].strip(b" \t")
            or self.src.raw[span[1] : line_end].strip()
        ):
            raise EditRejected(
                f"Cannot rewrite {what}: its names would come from different places, "
                "and it is not on a line of its own without a comment"
            )
        statements = []
        for package in packages:
            names = [
                _named(name, alias)
                for alias, (where, name) in zip(node.names, targets, strict=True)
                if where == package
            ]
            start = f"from {package} import " if package != ModuleName(0, ()) else "import "
            statements.append(start + ", ".join(names))
        separator = self.src.newline + self.src.indent_of(node.lineno)
        self.spans.append((*span, separator.join(statements).encode("utf-8")))

    def renamed(self, parts: tuple[str, ...]) -> tuple[str, ...] | None:
        """What the module `a.b` is called afterwards, or None if it is no known module."""
        target = self.renames.module(ModuleName(0, parts[:-1]), parts[-1])
        return None if target is None else (*target[0].parts, target[1])

    def plain_import(self, node: ast.Import) -> None:
        for alias in node.names:
            old = tuple(alias.name.split("."))
            new = self.renamed(old) or old
            is_dotted_binding = alias.asname is None and len(old) > 1
            if is_dotted_binding:
                self.new_tops.add(new[0])
            if new == old:
                continue
            start = self.src.offset(alias.lineno, alias.col_offset)
            # `import a` binds `a`, whatever the module is called; `import a.b` binds the package it starts with.
            keeps_name = "" if alias.asname or is_dotted_binding else f" as {alias.name}"
            self.replace(start, alias.name, ".".join(new) + keeps_name, f"`import {alias.name}`")
            if is_dotted_binding:
                self.renamed_tops.add(old[0])

    def dotted_uses(self) -> None:
        """Bring each `a.b.x` that relies on a rewritten `import a.b` in line with it.

        Refused when one of the names is bound some other way in the file, since a use could not then be
        told from the import's.
        """
        if not self.renamed_tops:
            return
        for node in ast.walk(self.src.tree):
            bound = _bound_names(node)
            if isinstance(node, (ast.Import, ast.ImportFrom)):
                bound = [
                    alias.asname or alias.name
                    for alias in node.names
                    if alias.asname or isinstance(node, ast.ImportFrom)
                ]
            for name in bound:
                if name in self.renamed_tops | self.new_tops:
                    raise EditRejected(
                        f"Cannot rewrite `import {name}...`: `{name}` is also used for something else in this file"
                    )
        self.visit_uses(self.src.tree)

    def visit_uses(self, node: ast.AST) -> None:
        chain = _dotted_chain(node)
        if chain is None:
            for child in ast.iter_child_nodes(node):
                self.visit_uses(child)
            return
        names = tuple(name for _, name in chain)
        if names[0] not in self.renamed_tops:
            return
        # The longest start of `a.b.x` that is a module is what the import made reachable.
        old, new = names[:1], names[:1]
        for length in range(1, len(names) + 1):
            renamed = self.renamed(names[:length])
            if renamed is not None:
                old, new = names[:length], renamed
        if new[0] not in self.new_tops:
            raise EditRejected(f"Cannot rewrite the use of `{'.'.join(old)}`: nothing would import it any more")
        if new != old:
            span = self.src.span(chain[len(old) - 1][0])
            if span is None:
                raise EditRejected(f"Cannot rewrite the use of `{'.'.join(old)}`")
            self.replace(span[0], ".".join(old), ".".join(new), f"the use of `{'.'.join(old)}`")


def _named(name: str, alias: ast.alias) -> str:
    """`name` as an import lists it, binding what `alias` did."""
    bound = alias.asname or alias.name
    return name if name == bound else f"{name} as {bound}"


def _dotted_chain(node: ast.AST) -> list[tuple[ast.AST, str]] | None:
    """The nodes and names of an `a.b.c` read from a name, innermost first, or None for anything else."""
    chain: list[tuple[ast.AST, str]] = []
    while isinstance(node, ast.Attribute):
        chain.append((node, node.attr))
        node = node.value
    if not isinstance(node, ast.Name):
        return None
    chain.append((node, node.id))
    return chain[::-1]
