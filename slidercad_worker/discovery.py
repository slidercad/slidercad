"""Find models in a library folder by reading their source, without importing them.

Discovery must stay cheap and safe: it parses each file's AST and never executes user code.
"""

from __future__ import annotations

import ast
import os
import re
import sys
from collections.abc import Iterator
from pathlib import Path
from typing import Any

from . import presets

ALWAYS_SKIP_DIRS = {
    ".git",
    ".venv",
    "venv",
    "__pycache__",
    "node_modules",
    ".mypy_cache",
    ".pytest_cache",
    ".ruff_cache",
    "build",
    "dist",
}

ROOT_ONLY_SKIP_DIRS = {
    "exports",
    "tests",
    "test",
}


def _warn(message: str) -> None:
    """Write a non-fatal discovery warning to stderr, keeping stdout clean."""
    sys.stderr.write(f"[worker] {message}\n")
    sys.stderr.flush()


def humanize_name(name: str) -> str:
    spaced = re.sub(r"(?<=[a-z0-9])(?=[A-Z])|(?<=[A-Z])(?=[A-Z][a-z])", " ", name)
    return re.sub(r"[_-]+", " ", spaced).strip().title()


def humanize_class_name(name: str) -> str:
    spaced = re.sub(r"(?<=[a-z0-9])(?=[A-Z])|(?<=[A-Z])(?=[A-Z][a-z])", " ", name).strip()
    if spaced.endswith(" Params") and len(spaced) > len(" Params"):
        spaced = spaced[: -len(" Params")].strip()
    return spaced or "Item"


_CAD_MODULES = ("ocp_vscode", "ocp_viewer")


def _is_main_guard(node: ast.stmt) -> bool:
    """Return True for `if __name__ == "__main__":` (or `"__main__" == __name__`)."""
    if not isinstance(node, ast.If) or not isinstance(node.test, ast.Compare):
        return False
    if len(node.test.ops) != 1 or not isinstance(node.test.ops[0], ast.Eq) or len(node.test.comparators) != 1:
        return False
    left, right = node.test.left, node.test.comparators[0]
    left_is_name = isinstance(left, ast.Name) and left.id == "__name__"
    right_is_name = isinstance(right, ast.Name) and right.id == "__name__"
    left_is_main = isinstance(left, ast.Constant) and left.value == "__main__"
    right_is_main = isinstance(right, ast.Constant) and right.value == "__main__"
    return (left_is_name and right_is_main) or (left_is_main and right_is_name)


def module_level_statements(tree: ast.AST) -> Iterator[ast.stmt]:
    """Yield statements that run when the module is imported.

    Descends into module-level `if`, `try`, `with` and loops, since those execute, but never
    into a `def`, `class`, or `if __name__ == "__main__":` body, which do not.
    """
    stack: list[ast.stmt] = list(getattr(tree, "body", []))
    while stack:
        node = stack.pop()
        yield node
        if isinstance(node, (ast.FunctionDef, ast.AsyncFunctionDef, ast.ClassDef)):
            continue
        if _is_main_guard(node):
            stack.extend(getattr(node, "orelse", []) or [])
            continue
        for field in ("body", "orelse", "finalbody"):
            stack.extend(getattr(node, field, []) or [])
        for handler in getattr(node, "handlers", []) or []:
            stack.extend(getattr(handler, "body", []) or [])


def _tree_uses_build123d(tree: ast.AST) -> bool:
    """Return True if importing this module would run build123d or a viewer `show()`.

    Only module-level usage counts. A Tier 1 script builds its geometry on import -- that is
    how the worker executes one and captures its `show()` calls -- so a file whose build123d
    imports and `show()` calls all sit inside function bodies cannot be one. That is exactly
    the shape of a helper module such as `utils/runner.py`, which imports build123d lazily
    inside its export functions, and it is why no directory has to be named `utils` to be
    excluded from discovery.
    """
    for node in module_level_statements(tree):
        if isinstance(node, ast.Import):
            for alias in node.names:
                name = alias.name
                if name == "build123d" or name.startswith("build123d.") or name in _CAD_MODULES:
                    return True
        elif isinstance(node, ast.ImportFrom):
            mod = node.module or ""
            if mod == "build123d" or mod.startswith("build123d.") or mod in _CAD_MODULES:
                return True
        elif isinstance(node, ast.Expr) and isinstance(node.value, ast.Call):
            func = node.value.func
            if isinstance(func, ast.Name) and func.id in ("show", "show_object", "show_reference"):
                return True
            if isinstance(func, ast.Attribute) and func.attr == "show_reference":
                return True
    return False


def _tree_uses_show_reference(tree: ast.AST) -> bool:
    """Return True if a Tier 1 script calls show_reference() or run_model(..., preview=...) at module level."""
    for node in module_level_statements(tree):
        if isinstance(node, (ast.Expr, ast.Assign)) and isinstance(node.value, ast.Call):
            call = node.value
            func = call.func
            if isinstance(func, ast.Name) and func.id == "show_reference":
                return True
            if isinstance(func, ast.Attribute) and func.attr == "show_reference":
                return True
            is_run_model = (isinstance(func, ast.Name) and func.id == "run_model") or (
                isinstance(func, ast.Attribute) and func.attr == "run_model"
            )
            if is_run_model:
                for kw in call.keywords:
                    if kw.arg == "preview" and not (isinstance(kw.value, ast.Constant) and kw.value.value is None):
                        return True
    return False


MODULE_STRING_DECLARATIONS = frozenset({"MODEL_NAME", "__role__"})


# "helper" is not a kind of model: it declares that a file is support code and must never be
# discovered, whatever folder it sits in. It is how a helper opts out without a reserved
# directory name, since a module that merely imports build123d or calls show() otherwise looks
# like a Tier 1 script (utils/runner.py does both).
MODEL_ROLES = ("model", "component", "spec", "helper")
HELPER_ROLE = "helper"
SPEC_ROLE = "spec"


def _has_dataclass_decorator(node: ast.ClassDef) -> bool:
    """Return True if ClassDef carries a @dataclass / @dataclasses.dataclass decorator."""
    for dec in node.decorator_list:
        target = dec.func if isinstance(dec, ast.Call) else dec
        if isinstance(target, ast.Name) and target.id == "dataclass":
            return True
        if isinstance(target, ast.Attribute) and target.attr == "dataclass":
            return True
    return False


def _module_string_declaration(node: ast.Assign | ast.AnnAssign) -> tuple[str, str] | tuple[None, None]:
    """Return (name, value) for a recognised module-level `NAME = "literal"` assignment."""
    targets = [node.target] if isinstance(node, ast.AnnAssign) else list(node.targets)
    if len(targets) != 1 or not isinstance(targets[0], ast.Name):
        return None, None
    name = targets[0].id
    if name not in MODULE_STRING_DECLARATIONS:
        return None, None
    if not isinstance(node.value, ast.Constant) or not isinstance(node.value.value, str):
        return None, None
    return name, node.value.value.strip()


def _unparsed_ast_info(parse_error: str) -> dict[str, Any]:
    """Metadata for a file we could not parse: no interface, only the error.

    `parametric` is None rather than False because nothing has been observed
    about the file yet. `discover_models` overlays this onto the last metadata
    that did parse, so an established model keeps its interface while broken.
    """
    return {
        "parametric": None,
        "parse_error": parse_error,
        "description": "",
        "model_name": "",
        "params_class": "",
        "entrypoint": "",
        "role": "model",
        "has_preview": False,
    }


def _tree_imports_build123d(tree: ast.AST) -> bool:
    """Return True if the file imports build123d anywhere, even inside a function."""
    for node in ast.walk(tree):
        if isinstance(node, ast.Import) and any(a.name.split(".")[0] == "build123d" for a in node.names):
            return True
        if isinstance(node, ast.ImportFrom) and (node.module or "").split(".")[0] == "build123d":
            return True
    return False


def _classify_spec(
    tree: ast.AST,
    stem: str,
    description: str,
    model_name: str,
    dataclass_params_classes: list[str],
    create_funcs: list[str],
    preview_funcs: list[str],
) -> dict[str, Any]:
    """Classify a `__role__ = "spec"` file: values only, so no geometry may be defined in it."""
    problem = ""
    if not dataclass_params_classes:
        problem = '__role__ = "spec" requires a @dataclass *Params class'
    elif _tree_imports_build123d(tree) or f"create_{stem}" in create_funcs or f"preview_{stem}" in preview_funcs:
        problem = (
            f"A spec holds values and never defines geometry, so it must not import build123d or define "
            f"create_{stem} or preview_{stem}: move the geometry into a component that takes the spec as a group"
        )
    expected_cls = "".join(part.capitalize() for part in stem.split("_")) + "Params"
    params_class = ""
    if dataclass_params_classes:
        params_class = expected_cls if expected_cls in dataclass_params_classes else dataclass_params_classes[-1]
    return {
        "parametric": True,
        "parse_error": problem,
        "description": description,
        "model_name": model_name,
        "params_class": "" if problem else params_class,
        "entrypoint": "",
        "role": SPEC_ROLE,
        "has_preview": False,
    }


def inspect_script_ast(py_file: Path) -> dict[str, Any] | None:
    """Statically classify a .py file, or return None if it is not a CAD model."""
    try:
        source = py_file.read_text(encoding="utf-8-sig")
    except OSError:
        return None
    except UnicodeDecodeError as exc:
        return _unparsed_ast_info(f"Encoding error: {exc}")

    try:
        tree = ast.parse(source, filename=str(py_file))
    except SyntaxError as exc:
        return _unparsed_ast_info(f"SyntaxError (line {exc.lineno or '?'}): {exc.msg}")

    params_classes: list[str] = []
    dataclass_params_classes: list[str] = []
    create_funcs: list[str] = []
    preview_funcs: list[str] = []
    fallback_funcs: list[str] = []
    model_name = ""
    declared_role = ""

    for node in tree.body:
        if isinstance(node, ast.ClassDef):
            if node.name.endswith("Params"):
                params_classes.append(node.name)
                if _has_dataclass_decorator(node):
                    dataclass_params_classes.append(node.name)
        elif isinstance(node, ast.FunctionDef):
            if node.name.startswith("create_"):
                create_funcs.append(node.name)
            elif node.name.startswith("preview_"):
                preview_funcs.append(node.name)
            elif node.name in ("build", "generate", "create"):
                fallback_funcs.append(node.name)
        elif isinstance(node, (ast.Assign, ast.AnnAssign)):
            declared_name, declared_value = _module_string_declaration(node)
            if declared_name == "MODEL_NAME":
                model_name = declared_value
            elif declared_name == "__role__":
                declared_role = declared_value

    # Skip actual Python test suites named test_*.py (imports pytest/unittest or defines def test_*/class Test*),
    # while still discovering maker CAD models like test_bracket.py or test_parametric_model.py.
    if py_file.name.startswith("test_"):
        is_unit_test = False
        for node in tree.body:
            if isinstance(node, ast.FunctionDef) and node.name.startswith("test_"):
                is_unit_test = True
                break
            if isinstance(node, ast.ClassDef) and node.name.startswith("Test") and not node.name.endswith("Params"):
                is_unit_test = True
                break
            if isinstance(node, ast.Import) and any(
                a.name in ("pytest", "unittest") or a.name.startswith(("pytest.", "unittest.")) for a in node.names
            ):
                is_unit_test = True
                break
            if (
                isinstance(node, ast.ImportFrom)
                and node.module
                and (node.module in ("pytest", "unittest") or node.module.startswith(("pytest.", "unittest.")))
            ):
                is_unit_test = True
                break
        if is_unit_test:
            return None

    docstring = ast.get_docstring(tree) or ""
    first_line = docstring.splitlines()[0].strip() if docstring else ""
    stem = py_file.stem

    role = "model"
    if declared_role:
        if declared_role == HELPER_ROLE:
            return None
        if declared_role in MODEL_ROLES:
            role = declared_role
        else:
            # A typo must not cost the maker their model; warn and fall back.
            _warn(
                f"{py_file}: unknown __role__ {declared_role!r} "
                f'(expected one of {", ".join(MODEL_ROLES)}); treating as "model"'
            )

    if role == SPEC_ROLE:
        return _classify_spec(tree, stem, first_line, model_name, dataclass_params_classes, create_funcs, preview_funcs)

    if create_funcs or fallback_funcs:
        expected_fn = f"create_{stem}"
        if expected_fn in create_funcs:
            entrypoint = expected_fn
        elif create_funcs:
            entrypoint = create_funcs[-1]
        else:
            entrypoint = fallback_funcs[0]

        expected_cls = "".join(part.capitalize() for part in stem.split("_")) + "Params"
        if expected_cls in params_classes:
            params_class = expected_cls
        elif params_classes:
            params_class = params_classes[-1]
        else:
            params_class = ""

        return {
            "parametric": True,
            "parse_error": "",
            "description": first_line,
            "model_name": model_name,
            "params_class": params_class,
            "entrypoint": entrypoint,
            "role": role,
            "has_preview": f"preview_{stem}" in preview_funcs,
        }

    if _tree_uses_build123d(tree):
        return {
            "parametric": False,
            "parse_error": "",
            "description": first_line,
            "model_name": model_name,
            "params_class": "",
            "entrypoint": "",
            "role": role,
            "has_preview": _tree_uses_show_reference(tree),
        }

    return None


def build_model_info(
    py_file: Path,
    library_id: str,
    library_name: str,
    library_root: Path,
    ast_info: dict[str, Any],
) -> dict[str, Any]:
    """Assemble a model's discovery metadata from its path and static analysis.

    No directory name carries meaning. `local_id` is the file's path below the
    library root with `.py` dropped, so a model's identity never depends on
    which folder it happens to sit in. Role is declared via `__role__`.
    """
    rel = py_file.relative_to(library_root)
    stem = py_file.stem
    parent_dirs = list(rel.parts[:-1])
    # Collapse the canonical <name>/<name>.py directory wrapper at any depth.
    if parent_dirs and parent_dirs[-1] == stem:
        folders = parent_dirs[:-1]
    else:
        folders = parent_dirs

    local_id = "/".join([*folders, stem])
    model_id = f"{library_id}/{local_id}"
    presets_path = presets.sidecar_path(py_file.parent, stem)

    info = {
        "id": model_id,
        "local_id": local_id,
        "library_id": library_id,
        "library_name": library_name,
        "role": ast_info.get("role") or "model",
        "folders": folders,
        "folder_labels": [humanize_name(seg) for seg in folders],
        "name": ast_info.get("model_name") or humanize_name(stem),
        "path": str(py_file),
        "rel_path": rel.as_posix(),
        "presets_path": str(presets_path),
        "description": ast_info["description"],
        "params_class": ast_info["params_class"],
        "entrypoint": ast_info["entrypoint"],
        "parse_error": ast_info["parse_error"],
        "dir": str(py_file.parent),
    }
    if ast_info.get("has_preview"):
        info["has_preview"] = True
    # Omitted entirely until the file has parsed at least once: we have not
    # observed whether it exposes parameters, and guessing would make the row
    # change identity the moment it first parses.
    if ast_info["parametric"] is not None:
        info["parametric"] = ast_info["parametric"]
    return info


def iter_model_files(root: Path) -> Iterator[Path]:
    """Every file under a library root that could be a model, in a stable order.

    That is each .py file not starting with an underscore (and not setup.py), outside hidden,
    tool and cache folders, and outside exports/ and tests/ at the library root.
    """
    for dirpath, dirnames, filenames in os.walk(root):
        is_root = Path(dirpath) == root
        skip = (ALWAYS_SKIP_DIRS | ROOT_ONLY_SKIP_DIRS) if is_root else ALWAYS_SKIP_DIRS
        dirnames[:] = sorted(d for d in dirnames if d not in skip and not d.startswith("."))
        for fname in sorted(filenames):
            if not fname.endswith(".py"):
                continue
            if fname.startswith("_") or fname == "setup.py":
                continue
            yield Path(dirpath) / fname


def read_model_file(
    py_file: Path,
    ast_cache: dict[str, tuple[int, int, dict[str, Any] | None]],
    last_good: dict[str, dict[str, Any]],
) -> dict[str, Any] | None:
    """inspect_script_ast(py_file), reused from `ast_cache` while the file's mtime and size hold.

    A file being edited fails to parse for most of the time someone is typing in it. When it
    does, the metadata from its last clean parse (kept in `last_good`) is returned with only the
    new error swapped in, so its Explorer row stays put instead of being reclassified on every
    stray keystroke. A file that has never parsed has nothing to keep and leaves `parametric`
    unset. Returns None for a file that is gone or is not a model.
    """
    cache_key = str(py_file)
    try:
        st = py_file.stat()
    except OSError:
        return None

    cached = ast_cache.get(cache_key)
    if cached is not None and cached[0] == st.st_mtime_ns and cached[1] == st.st_size:
        return cached[2]

    ast_info = inspect_script_ast(py_file)
    if ast_info is not None:
        if ast_info["parse_error"]:
            previous = last_good.get(cache_key)
            if previous is not None:
                ast_info = {**previous, "parse_error": ast_info["parse_error"]}
        else:
            last_good[cache_key] = ast_info
    ast_cache[cache_key] = (st.st_mtime_ns, st.st_size, ast_info)
    return ast_info


_ROLE_SORT_RANK = {"model": 0, "component": 1, "spec": 2}


def explorer_sort_key(meta: dict[str, Any]) -> tuple[list[str], int, str]:
    """Explorer order within a library: by folder, models -> components -> specs, then by name."""
    return (
        [f.lower() for f in meta["folders"]],
        _ROLE_SORT_RANK.get(str(meta.get("role") or "model"), 0),
        meta["name"].lower(),
    )
