"""Rename a model: its display name (MODEL_NAME in the source), its file, or both.

A model in its own folder (<name>/<name>.py) has the folder renamed with the file; a model
sharing a folder has its <name>.presets.json moved along with it. Everything is validated
before anything on disk changes, so a refused rename leaves the library as it was.
"""

from __future__ import annotations

import ast
import json
import os
import re
from pathlib import Path

from . import discovery, errors, presets, source_edit

VALID_MODEL_STEM_RE = re.compile(r"^[a-zA-Z_][a-zA-Z0-9_]*$")


def _top_level_name(node: ast.stmt) -> str:
    """The name a top-level `NAME = ...` or `NAME: type = ...` assigns, or ""."""
    if isinstance(node, ast.Assign) and len(node.targets) == 1 and isinstance(node.targets[0], ast.Name):
        return node.targets[0].id
    if isinstance(node, ast.AnnAssign) and isinstance(node.target, ast.Name):
        return node.target.id
    return ""


def _model_name_edit(src: source_edit.SourceFile, display_name: str, target_stem: str) -> source_edit.Span | None:
    """The edit that sets top-level MODEL_NAME to `display_name`, or None if none is needed.

    An existing MODEL_NAME has its value replaced. Otherwise one is added -- unless the name
    is what discovery would show for the file anyway -- before EXPORT_STL if the file has
    one, else after the module docstring and imports.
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

    for node in src.tree.body:
        if _top_level_name(node) == "EXPORT_STL":
            offset = src.line_start(node.lineno)
            return offset, offset, stmt.encode("utf-8")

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


def _entrypoint_rename_spans(src: source_edit.SourceFile, old_stem: str, target_stem: str) -> list[source_edit.Span]:
    """Edits that carry a file's `create_`/`preview_` functions and `<Stem>Params` class to a new stem.

    Discovery matches those names to the file name exactly, so renaming the file alone would turn
    a parametric model into a script. Every reference within the file follows its definition.
    """
    renames: dict[str, str] = {}
    for node in src.tree.body:
        if isinstance(node, ast.FunctionDef):
            for name, target in (
                (discovery.entrypoint_name(old_stem), discovery.entrypoint_name(target_stem)),
                (discovery.preview_name(old_stem), discovery.preview_name(target_stem)),
            ):
                if node.name == name:
                    renames[name] = target
        elif isinstance(node, ast.ClassDef) and discovery.is_params_name(node.name, old_stem):
            renames[node.name] = discovery.canonical_params_name(target_stem)

    definition = re.compile(rb"(?:async\s+)?(?:def|class)\s+")
    spans: list[source_edit.Span] = []
    for node in ast.walk(src.tree):
        if isinstance(node, (ast.FunctionDef, ast.ClassDef)) and node.name in renames:
            start = src.offset(node.lineno, node.col_offset)
            keyword = definition.match(src.raw, start)
            if keyword is not None:
                end = keyword.end() + len(node.name.encode("utf-8"))
                spans.append((keyword.end(), end, renames[node.name].encode("utf-8")))
        elif isinstance(node, ast.Name) and node.id in renames:
            span = src.span(node)
            if span is not None:
                spans.append((span[0], span[1], renames[node.id].encode("utf-8")))
    return spans


def plan_source_update(py_file: Path, display_name: str | None, old_stem: str, target_stem: str) -> bytes | None:
    """Return new file bytes carrying `display_name` (when given) and the entrypoint names for
    `target_stem`, or None if nothing changes."""
    try:
        src = source_edit.SourceFile.read(py_file)
        spans: list[source_edit.Span] = []
        if display_name is not None:
            edit = _model_name_edit(src, display_name, target_stem)
            if edit is not None:
                spans.append(edit)
        if target_stem != old_stem:
            spans.extend(_entrypoint_rename_spans(src, old_stem, target_stem))
        if not spans:
            return None
        new_bytes = source_edit.apply_spans(src, spans, str(py_file))
    except (SyntaxError, ValueError, source_edit.EditRejected) as exc:
        raise errors.HttpError(422, f"Cannot update {py_file.name} for the rename: {exc}") from exc
    return None if new_bytes == src.raw else new_bytes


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

    new_name = clean_name if clean_name is not None and (name_changed or not stem_changed) else None
    new_source = plan_source_update(py_file, new_name, old_stem, target_stem)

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
