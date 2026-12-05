"""Rewrite a model's MODEL_NAME and locate its preset sidecar file."""

from __future__ import annotations

import ast
import codecs
import io
import json
from pathlib import Path
import re

from . import discovery, errors


VALID_MODEL_STEM_RE = re.compile(r"^[a-zA-Z_][a-zA-Z0-9_]*$")


def _line_col_to_offset(lines: list[str], lineno: int, col: int) -> int:
    """Convert an ``ast`` position (``col`` counts UTF-8 bytes) to a character index."""
    line_head = lines[lineno - 1].encode("utf-8")[:col].decode("utf-8")
    return sum(len(lines[i]) for i in range(lineno - 1)) + len(line_head)


def _update_model_name_in_source(source: str, display_name: str, target_stem: str) -> str:
    """Set or insert top-level ``MODEL_NAME`` in a model script."""
    tree = ast.parse(source)
    # Split only where ``ast`` does; str.splitlines() also breaks on form feeds and U+2028.
    lines = io.StringIO(source, newline="").readlines()
    nl = "\r\n" if "\r\n" in source else "\n"
    literal = json.dumps(display_name)

    for node in tree.body:
        target_name = ""
        val_node: ast.AST | None = None
        if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
            target_name = node.targets[0].id
            val_node = node.value
        elif isinstance(node, ast.AnnAssign) and isinstance(node.target, ast.Name):
            target_name = node.target.id
            val_node = node.value
        if target_name == "MODEL_NAME" and val_node is not None and val_node.end_lineno is not None and val_node.end_col_offset is not None:
            start = _line_col_to_offset(lines, val_node.lineno, val_node.col_offset)
            end = _line_col_to_offset(lines, val_node.end_lineno, val_node.end_col_offset)
            return source[:start] + literal + source[end:]

    if display_name == discovery.humanize_name(target_stem):
        return source

    stmt = f"MODEL_NAME: str = {literal}{nl}"

    # Insert right before EXPORT_STL if present, otherwise after imports / module docstring.
    for node in tree.body:
        name = ""
        if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
            name = node.targets[0].id
        elif isinstance(node, ast.AnnAssign) and isinstance(node.target, ast.Name):
            name = node.target.id
        if name == "EXPORT_STL":
            offset = _line_col_to_offset(lines, node.lineno, 0)
            return source[:offset] + stmt + source[offset:]

    insert_after_line = 0
    for idx, node in enumerate(tree.body):
        if idx == 0 and isinstance(node, ast.Expr) and isinstance(node.value, ast.Constant) and isinstance(node.value.value, str):
            insert_after_line = max(insert_after_line, node.end_lineno or node.lineno)
        elif isinstance(node, (ast.Import, ast.ImportFrom)):
            insert_after_line = max(insert_after_line, node.end_lineno or node.lineno)
        elif isinstance(node, ast.Try) and insert_after_line >= 0:
            # Handle standard `try: from utils.params ... except ImportError: ...` header block
            has_import = any(isinstance(sub, (ast.Import, ast.ImportFrom)) for sub in node.body)
            if has_import:
                insert_after_line = max(insert_after_line, node.end_lineno or node.lineno)
            else:
                break
        else:
            break

    if insert_after_line <= 0:
        return stmt + nl + source

    offset = sum(len(lines[i]) for i in range(insert_after_line))
    prefix = source[:offset]
    suffix = source[offset:]
    if prefix and not prefix.endswith(("\n", "\r\n")):
        prefix += nl
    return prefix + nl + stmt + suffix


def plan_model_name_update(py_file: Path, display_name: str, target_stem: str) -> bytes | None:
    """Return new file bytes carrying ``display_name``, or None if nothing changes."""
    raw = py_file.read_bytes()
    bom = codecs.BOM_UTF8 if raw.startswith(codecs.BOM_UTF8) else b""
    try:
        source = raw[len(bom) :].decode("utf-8")
        updated = _update_model_name_in_source(source, display_name, target_stem)
        if updated == source:
            return None
        ast.parse(updated, filename=str(py_file))
    except (SyntaxError, ValueError) as exc:
        raise errors.HttpError(422, f"Cannot set the model name in {py_file.name}: {exc}") from exc
    return bom + updated.encode("utf-8")


def preset_sidecar(model_dir: Path, stem: str) -> Path:
    """Project preset file for a model (docs/MODEL_CONTRACT.md, file scoping)."""
    return model_dir / ("presets.json" if model_dir.name == stem else f"{stem}.presets.json")
