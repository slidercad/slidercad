"""Helpers for rewriting Python source in place: literal formatting and AST byte spans."""

from __future__ import annotations

import ast
import json
import math
import os
from pathlib import Path
import tempfile
import time
from typing import Any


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
            f"{json.dumps(str(k), ensure_ascii=False)}: {format_python_literal(v)}"
            for k, v in val.items()
        )
        return "{" + items + "}"
    raise ValueError(f"unsupported literal type: {type(val).__name__}")


def is_group_call(node: ast.AST | None) -> bool:
    if not isinstance(node, ast.Call):
        return False
    if isinstance(node.func, ast.Name):
        return node.func.id == "group"
    if isinstance(node.func, ast.Attribute):
        return node.func.attr == "group"
    return False


def ast_byte_span(
    node: ast.AST,
    bom_len: int,
    line_starts: list[int],
    raw_len: int,
) -> tuple[int, int] | None:
    lineno = getattr(node, "lineno", None)
    col_offset = getattr(node, "col_offset", None)
    end_lineno = getattr(node, "end_lineno", None)
    end_col_offset = getattr(node, "end_col_offset", None)
    if lineno is None or col_offset is None or end_lineno is None or end_col_offset is None:
        return None
    start_b = bom_len + line_starts[lineno - 1] + col_offset
    end_b = bom_len + line_starts[end_lineno - 1] + end_col_offset
    if start_b < bom_len or end_b <= start_b or end_b > raw_len:
        return None
    return start_b, end_b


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


def _replace_with_retry(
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
        _replace_with_retry(tmp_path, path)
    finally:
        try:
            tmp_path.unlink(missing_ok=True)
        except OSError:
            pass
