"""What a model is called: a valid file name, and the edit that sets MODEL_NAME in its source.

file_refactor uses both to rename a model, its file and its folder.
"""

from __future__ import annotations

import ast
import json
import re

from . import discovery, source_edit

VALID_MODEL_STEM_RE = re.compile(r"^[a-zA-Z_][a-zA-Z0-9_]*$")


def _top_level_name(node: ast.stmt) -> str:
    """The name a top-level `NAME = ...` or `NAME: type = ...` assigns, or ""."""
    if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
        return node.targets[0].id
    if isinstance(node, ast.AnnAssign) and isinstance(node.target, ast.Name):
        return node.target.id
    return ""


def model_name_edit(src: source_edit.SourceFile, display_name: str, target_stem: str) -> source_edit.Span | None:
    """The edit that sets top-level MODEL_NAME to `display_name`, or None if none is needed.

    An existing MODEL_NAME has its value replaced. Otherwise one is added -- unless the name
    is what discovery would show for the file anyway -- after the module docstring and imports.
    """
    literal = json.dumps(display_name)
    for node in src.tree.body:
        value = getattr(node, "value", None)
        if _top_level_name(node) == "MODEL_NAME" and value is not None:
            span = src.span(value)
            if span is not None:
                return span[0], span[1], literal.encode("utf-8")

    if display_name == discovery.humanize_name(target_stem):
        return None

    nl = src.newline
    stmt = f"MODEL_NAME: str = {literal}{nl}"

    insert_after_line = 0
    for idx, node in enumerate(src.tree.body):
        if (
            idx == 0
            and isinstance(node, ast.Expr)
            and isinstance(node.value, ast.Constant)
            and isinstance(node.value.value, str)
        ):
            insert_after_line = max(insert_after_line, node.end_lineno or node.lineno)
        elif isinstance(node, (ast.Import, ast.ImportFrom)):
            insert_after_line = max(insert_after_line, node.end_lineno or node.lineno)
        elif isinstance(node, ast.Try) and any(isinstance(sub, (ast.Import, ast.ImportFrom)) for sub in node.body):
            # The `try: from utils.params import ... except ImportError: ...` header block.
            insert_after_line = max(insert_after_line, node.end_lineno or node.lineno)
        else:
            break

    if insert_after_line <= 0:
        return src.bom_len, src.bom_len, (stmt + nl).encode("utf-8")

    offset = src.line_start(insert_after_line + 1)
    # The last import may end the file without a newline.
    lead = nl if src.raw[src.bom_len : offset] and not src.raw[:offset].endswith(b"\n") else ""
    return offset, offset, (lead + nl + stmt).encode("utf-8")
