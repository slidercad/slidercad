"""Edit a model's Python source in place, touching only the bytes that change.

Edits are planned as byte spans against the file exactly as read (SourceFile), spliced
together by apply_spans, and written with atomic_write_bytes. Working in bytes rather than
re-generating the file keeps everything around an edit -- comments, formatting, a BOM, CRLF
line endings -- as the author left it.
"""

from __future__ import annotations

import ast
import bisect
import codecs
import hashlib
import itertools
import json
import math
import os
import tempfile
import time
from pathlib import Path
from typing import Any


class SourceFile:
    """A Python file's bytes and syntax tree, with tree positions mapped to byte offsets.

    `ast` reports a position as (1-based line, column in UTF-8 bytes from the start of that
    line). Adding the byte offset where the line starts gives an offset into `raw`, which is
    the file exactly as read, BOM included. Lines split where `ast` splits them: on \n, \r\n
    and \r, which is what bytes.splitlines() does (str.splitlines() also splits on form feeds
    and U+2028, which `ast` does not).
    """

    def __init__(self, raw: bytes, filename: str = "<source>") -> None:
        self.raw = raw
        self.bom_len = len(codecs.BOM_UTF8) if raw.startswith(codecs.BOM_UTF8) else 0
        body = raw[self.bom_len :]
        self.tree = ast.parse(body.decode("utf-8"), filename=filename)
        self.newline = "\r\n" if b"\r\n" in body else "\n"
        # self._line_starts[i] is where line i+1 starts; the last entry is the end of the file.
        self._line_starts = [self.bom_len]
        for line in body.splitlines(keepends=True):
            self._line_starts.append(self._line_starts[-1] + len(line))

    @classmethod
    def read(cls, path: Path) -> SourceFile:
        return cls(path.read_bytes(), filename=str(path))

    @property
    def sha256(self) -> str:
        return hashlib.sha256(self.raw).hexdigest()

    def line_start(self, lineno: int) -> int:
        """Byte offset where line `lineno` starts; the end of the file past the last line."""
        if lineno - 1 < len(self._line_starts):
            return self._line_starts[lineno - 1]
        return len(self.raw)

    def line_at(self, offset: int) -> int:
        """The number of the line that the byte at `offset` is on."""
        return bisect.bisect_right(self._line_starts, offset)

    def offset(self, lineno: int, col: int) -> int:
        return self.line_start(lineno) + col

    def span(self, node: ast.AST) -> tuple[int, int] | None:
        """The (start, end) byte offsets of `node`, or None if it carries no usable position."""
        lineno = getattr(node, "lineno", None)
        col_offset = getattr(node, "col_offset", None)
        end_lineno = getattr(node, "end_lineno", None)
        end_col_offset = getattr(node, "end_col_offset", None)
        if lineno is None or col_offset is None or end_lineno is None or end_col_offset is None:
            return None
        start = self.offset(lineno, col_offset)
        end = self.offset(end_lineno, end_col_offset)
        if start < self.bom_len or end <= start or end > len(self.raw):
            return None
        return start, end

    def text(self, start: int, end: int) -> str:
        return self.raw[start:end].decode("utf-8")

    def segment(self, node: ast.AST) -> str | None:
        """The source text of `node`, or None if it has no usable position."""
        span = self.span(node)
        return None if span is None else self.text(*span)

    def indent_of(self, lineno: int) -> str:
        """The leading spaces and tabs of line `lineno`."""
        line = self.raw[self.line_start(lineno) : self.line_start(lineno + 1)].decode("utf-8", errors="replace")
        return line[: len(line) - len(line.lstrip(" \t"))]

    def top_level_classes(self) -> dict[str, list[ast.ClassDef]]:
        """Module-level class definitions by name (a list, since a name can be defined twice)."""
        classes: dict[str, list[ast.ClassDef]] = {}
        for node in self.tree.body:
            if isinstance(node, ast.ClassDef):
                classes.setdefault(node.name, []).append(node)
        return classes


# A planned edit: replace raw[start:end] with the new bytes. start == end inserts.
Span = tuple[int, int, bytes]


class EditRejected(Exception):
    """apply_spans refused the edits; the file was not touched."""


def apply_spans(src: SourceFile, spans: list[Span], filename: str) -> bytes:
    """Splice `spans` into the file and return the new bytes.

    Spans are applied from the end of the file backwards, so each one's offsets are still
    those of the original file when it is applied. Overlapping spans, and a result that no
    longer parses, are refused with EditRejected rather than written.
    """
    ordered = sorted(spans, key=lambda s: (s[0], s[1]), reverse=True)
    for later, earlier in itertools.pairwise(ordered):
        if later[0] < earlier[1]:
            raise EditRejected("Overlapping source spans detected; aborted without modifying file.")

    patched = bytearray(src.raw)
    for start, end, replacement in ordered:
        patched[start:end] = replacement
    new_bytes = bytes(patched)

    try:
        ast.parse(new_bytes.decode("utf-8-sig"), filename=filename)
    except Exception as exc:
        raise EditRejected(
            f"Generated Python failed syntax validation ({exc}); aborted without modifying file."
        ) from exc
    return new_bytes


def is_safe_literal_expr(node: ast.AST) -> bool:
    """Allow only simple literals (constants, signed numbers, flat literal lists/tuples)."""
    if isinstance(node, ast.Constant):
        return node.value is None or isinstance(node.value, (bool, int, float, str))
    if isinstance(node, ast.UnaryOp) and isinstance(node.op, (ast.UAdd, ast.USub)):
        return (
            isinstance(node.operand, ast.Constant)
            and isinstance(node.operand.value, (int, float))
            and not isinstance(node.operand.value, bool)
        )
    if isinstance(node, (ast.List, ast.Tuple)):
        return all(is_safe_literal_expr(el) for el in node.elts)
    return False


def format_python_literal(val: Any) -> str:
    """Write `val` as Python source, for a default in a model file. Raises ValueError for
    anything that has no plain literal form (a non-finite float, an arbitrary object).
    """
    if val is None:
        return "None"
    if isinstance(val, bool):
        return "True" if val else "False"
    if isinstance(val, int):
        return str(val)
    if isinstance(val, float):
        if not math.isfinite(val):
            raise ValueError(f"non-finite float cannot be written as literal: {val}")
        rounded = round(val, 10)
        if rounded == 0.0:
            rounded = 0.0
        return repr(float(rounded))
    if isinstance(val, str):
        return json.dumps(val, ensure_ascii=False)
    if isinstance(val, tuple):
        if len(val) == 1:
            return f"({format_python_literal(val[0])},)"
        return "(" + ", ".join(format_python_literal(v) for v in val) + ")"
    if isinstance(val, list):
        return "[" + ", ".join(format_python_literal(v) for v in val) + "]"
    if isinstance(val, dict):
        items = ", ".join(
            f"{json.dumps(str(k), ensure_ascii=False)}: {format_python_literal(v)}" for k, v in val.items()
        )
        return "{" + items + "}"
    raise ValueError(f"unsupported literal type: {type(val).__name__}")


def is_group_call(node: ast.AST | None) -> bool:
    """True for a `group(...)` or `slidercad.group(...)` call."""
    if not isinstance(node, ast.Call):
        return False
    if isinstance(node.func, ast.Name):
        return node.func.id == "group"
    if isinstance(node.func, ast.Attribute):
        return node.func.attr == "group"
    return False


def format_params_dict_literal(params_dict: dict[str, Any], indent: str) -> str:
    """Format a sparse component params dict as a clean single- or multi-line Python dict literal."""
    if not params_dict:
        return "{}"
    if len(params_dict) == 1:
        k, v = next(iter(params_dict.items()))
        if not isinstance(v, dict):
            return "{" + f"{json.dumps(str(k), ensure_ascii=False)}: {format_python_literal(v)}" + "}"
    inner_indent = indent + "    "
    lines = ["{"]
    for k, v in params_dict.items():
        if isinstance(v, dict):
            val_str = format_params_dict_literal(v, inner_indent)
        else:
            val_str = format_python_literal(v)
        lines.append(f"{inner_indent}{json.dumps(str(k), ensure_ascii=False)}: {val_str},")
    lines.append(f"{indent}}}")
    return "\n".join(lines)


def replace_with_retry(
    src: Path,
    dst: Path,
    attempts: int = 8,
    initial_delay: float = 0.05,
) -> None:
    """Atomically replace dst with src, retrying transient Windows AV/editor locks."""
    delay = initial_delay
    for attempt in range(attempts):
        try:
            os.replace(src, dst)
            return
        except PermissionError:
            if attempt >= attempts - 1:
                raise
            time.sleep(delay)
            delay *= 1.5
        except OSError as exc:
            if getattr(exc, "winerror", None) in (5, 32) and attempt < attempts - 1:
                time.sleep(delay)
                delay *= 1.5
                continue
            raise


def atomic_write_bytes(path: Path, data: bytes) -> None:
    """Atomically replace an existing file's contents, preserving its mode."""
    st_mode = path.stat().st_mode
    fd, tmp_name = tempfile.mkstemp(dir=str(path.parent), prefix=f".{path.name}.", suffix=".tmp")
    tmp_path = Path(tmp_name)
    try:
        with os.fdopen(fd, "wb") as handle:
            handle.write(data)
        os.chmod(tmp_path, st_mode)
        replace_with_retry(tmp_path, path)
    finally:
        try:
            tmp_path.unlink(missing_ok=True)
        except OSError:
            pass
