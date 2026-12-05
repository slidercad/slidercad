"""Rename a model: its display name (MODEL_NAME in the source), its file, or both.

A model in its own folder (<name>/<name>.py) has the folder renamed with the file; a model
sharing a folder has its <name>.presets.json moved along with it. Everything is validated
before anything on disk changes, so a refused rename leaves the library as it was.
"""

from __future__ import annotations

import ast
import codecs
import io
import json
import os
from pathlib import Path
import re

from . import discovery, errors, presets, source_edit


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



def apply(
    py_file: Path,
    lib_root: Path | None,
    current_name: str,
    name: str | None,
    file_stem: str | None,
) -> Path | None:
    """Validate and carry out a rename. Returns the model file's new path, or None when
    neither the name nor the file changes. Raises HttpError when the rename is refused."""
    if lib_root is not None:
        try:
            py_file.relative_to(lib_root)
        except ValueError as exc:
            raise errors.HttpError(403, "Model path is outside its configured library root") from exc

    clean_name: str | None = None
    if name is not None:
        clean_name = name.strip()
        if not clean_name:
            raise errors.HttpError(400, "Model name cannot be empty")
        if len(clean_name) > 120:
            raise errors.HttpError(400, "Model name must be 120 characters or fewer")

    clean_stem: str | None = None
    if file_stem is not None:
        raw_stem = file_stem.strip()
        if raw_stem.lower().endswith(".py"):
            raw_stem = raw_stem[:-3].strip()
        if not raw_stem:
            raise errors.HttpError(400, "File name cannot be empty")
        if not VALID_MODEL_STEM_RE.match(raw_stem) or raw_stem in ("__init__", "params"):
            raise errors.HttpError(
                400,
                "File name must be a valid Python identifier (letters, digits, underscores; cannot start with a digit)",
            )
        clean_stem = raw_stem

    old_stem = py_file.stem
    target_stem = clean_stem or old_stem
    name_changed = clean_name is not None and clean_name != current_name
    stem_changed = target_stem != old_stem

    if not name_changed and not stem_changed:
        return None

    # Plan and validate everything before touching disk, so a refusal changes nothing.
    moves_folder = stem_changed and py_file.parent.name == old_stem and py_file.parent != lib_root
    target_dir = py_file.parent.parent / target_stem if moves_folder else py_file.parent
    if stem_changed:
        skipped_dirs = set(discovery.ALWAYS_SKIP_DIRS)
        if target_dir.parent == lib_root:
            skipped_dirs |= discovery.ROOT_ONLY_SKIP_DIRS
        if target_stem.startswith("_") or target_stem == "setup" or (moves_folder and target_stem in skipped_dirs):
            raise errors.HttpError(400, f"'{target_stem}' is reserved; SliderCAD would not list a model with that name")
        if moves_folder and target_dir.exists() and not target_dir.samefile(py_file.parent):
            raise errors.HttpError(409, f"A model folder named '{target_stem}' already exists")
        collision = py_file.parent / f"{target_stem}.py"
        if collision.exists() and not collision.samefile(py_file):
            raise errors.HttpError(409, f"A file named '{target_stem}.py' already exists")

    new_source: bytes | None = None
    if clean_name is not None and (name_changed or not stem_changed):
        new_source = plan_model_name_update(py_file, clean_name, target_stem)

    new_py_file = py_file
    if stem_changed:
        new_py_file = py_file.parent / f"{target_stem}.py"
        os.replace(py_file, new_py_file)
        if moves_folder:
            os.replace(py_file.parent, target_dir)
            new_py_file = target_dir / f"{target_stem}.py"
        else:
            old_sidecar = presets.sidecar_path(py_file.parent, old_stem)
            new_sidecar = presets.sidecar_path(py_file.parent, target_stem)
            if old_sidecar.exists() and not new_sidecar.exists():
                os.replace(old_sidecar, new_sidecar)

    if new_source is not None:
        source_edit.atomic_write_bytes(new_py_file, new_source)
    return new_py_file
