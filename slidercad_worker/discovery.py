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
        "diagnostics": [],
    }


def identifier_stem(stem: str) -> str:
    """The file stem as it appears in Python names: characters a name cannot hold become underscores.

    A stem that is already an identifier is unchanged, so `my_bracket.py` takes `create_my_bracket`;
    `cable-clip.py` takes `create_cable_clip`.
    """
    return re.sub(r"\W", "_", stem, flags=re.ASCII)


def entrypoint_name(stem: str) -> str:
    """The function discovery treats as the model: `create_<stem>`."""
    return f"create_{identifier_stem(stem)}"


def preview_name(stem: str) -> str:
    """The optional context-geometry function: `preview_<stem>`."""
    return f"preview_{identifier_stem(stem)}"


def _stem_key(stem: str) -> str:
    """The stem with underscores dropped and case folded: what a Params class name is compared against."""
    return identifier_stem(stem).replace("_", "").lower()


def canonical_params_name(stem: str) -> str:
    """The Params class name SliderCAD suggests for a file stem: `tslot_profile` -> `TslotProfileParams`.

    A class name cannot start with a digit, so a stem that does gets a `Model` prefix.
    """
    name = "".join(part.capitalize() for part in identifier_stem(stem).split("_")) + "Params"
    return f"Model{name}" if name[0].isdigit() else name


def is_params_name(name: str, stem: str) -> bool:
    """True for `<Stem>Params` in any capitalisation, so acronyms (`TSlotProfileParams`) need no special case."""
    return name.lower() in (f"{_stem_key(stem)}params", canonical_params_name(stem).lower())


_PARAMS_SUFFIX = re.compile(r"(parameters|parameter|params|param)$")
_FALLBACK_ENTRYPOINTS = ("build", "generate", "create")


def _edit_distance_at_most_one(a: str, b: str) -> bool:
    """True when `a` and `b` differ by at most one inserted, deleted or substituted character."""
    if abs(len(a) - len(b)) > 1:
        return False
    if len(a) > len(b):
        a, b = b, a
    i = 0
    while i < len(a) and a[i] == b[i]:
        i += 1
    if i == len(a):
        return True
    if len(a) == len(b):
        return a[i + 1 :] == b[i + 1 :]
    return a[i:] == b[i + 1 :]


def _is_near_miss_params_name(name: str, stem: str) -> bool:
    """True for a `*Param`/`*Params`/`*Parameters` class that is probably a mistyped `<Stem>Params`.

    Deliberately conservative: a model file may hold several unrelated Params classes for nested
    groups, so only a name whose body matches the stem up to underscores, a plural or one typo counts.
    """
    key = name.lower().replace("_", "")
    suffix = _PARAMS_SUFFIX.search(key)
    if suffix is None:
        return False
    body, want = key[: suffix.start()], _stem_key(stem)
    if body in (want, want + "s") or body + "s" == want:
        return True
    return len(want) >= 5 and _edit_distance_at_most_one(body, want)


def _diagnostic(code: str, symbol: str, suggested: str, message: str) -> dict[str, str]:
    return {"code": code, "message": message, "symbol": symbol, "suggested": suggested}


def _entrypoint_arg_class(tree: ast.Module, entrypoint: str, class_names: list[str]) -> str:
    """The class defined in this file that the entrypoint's first argument is annotated with, if any."""
    for node in tree.body:
        if isinstance(node, ast.FunctionDef) and node.name == entrypoint and node.args.args:
            annotation = node.args.args[0].annotation
            if isinstance(annotation, ast.Name) and annotation.id in class_names:
                return annotation.id
            if isinstance(annotation, ast.Constant) and annotation.value in class_names:
                return str(annotation.value)
    return ""


def _near_miss_diagnostics(
    tree: ast.Module, stem: str, class_names: list[str], has_params: bool, has_entrypoint: bool
) -> list[dict[str, str]]:
    """Naming hints for a model or component file, empty when its names are right.

    Only names that SliderCAD would otherwise silently ignore are reported; an extra
    `create_*` helper is never one of them.
    """
    diagnostics: list[dict[str, str]] = []
    entrypoint = entrypoint_name(stem)
    if not has_entrypoint:
        fallback = next(
            (
                node.name
                for node in tree.body
                if isinstance(node, ast.FunctionDef) and node.name in _FALLBACK_ENTRYPOINTS
            ),
            "",
        )
        if fallback:
            diagnostics.append(
                _diagnostic(
                    "entrypoint-misnamed",
                    fallback,
                    entrypoint,
                    f"Rename `{fallback}` to `{entrypoint}` to enable sliders.",
                )
            )
        elif has_params:
            diagnostics.append(
                _diagnostic(
                    "entrypoint-missing",
                    canonical_params_name(stem),
                    entrypoint,
                    f"Add `{entrypoint}(params)` to enable sliders: the file defines "
                    f"`{canonical_params_name(stem)}` but no function with that name.",
                )
            )
    if not has_params:
        # The class the entrypoint's argument is annotated with is the author's Params class
        # under another name; without this hint the file builds as a plain function and fails.
        near = _entrypoint_arg_class(tree, entrypoint, class_names) if has_entrypoint else ""
        near = near or next((name for name in class_names if _is_near_miss_params_name(name, stem)), "")
        if near:
            expected = canonical_params_name(stem)
            diagnostics.append(
                _diagnostic(
                    "params-misnamed",
                    near,
                    expected,
                    f"Rename `{near}` to `{expected}` so its fields become sliders.",
                )
            )
    return diagnostics


def _imports_build123d(tree: ast.AST) -> bool:
    """True if the file imports build123d anywhere, including inside a function."""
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
    dataclass_class_names: list[str],
    create_funcs: list[str],
    preview_funcs: list[str],
) -> dict[str, Any]:
    """Classify a `__role__ = "spec"` file: values only, so no geometry may be defined in it."""
    params_class = next((name for name in dataclass_class_names if is_params_name(name, stem)), "")
    problem = ""
    if not params_class:
        problem = f'__role__ = "spec" requires a @dataclass named {canonical_params_name(stem)}'
    elif _imports_build123d(tree) or entrypoint_name(stem) in create_funcs or preview_name(stem) in preview_funcs:
        problem = (
            f"A spec holds values and never defines geometry, so it must not import build123d or define "
            f"{entrypoint_name(stem)} or {preview_name(stem)}: move the geometry into a component that takes "
            f"the spec as a group"
        )
    return {
        "parametric": True,
        "parse_error": problem,
        "description": description,
        "model_name": model_name,
        "params_class": "" if problem else params_class,
        "entrypoint": "",
        "role": SPEC_ROLE,
        "has_preview": False,
        "diagnostics": [],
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

    class_names: list[str] = []
    dataclass_class_names: list[str] = []
    create_funcs: list[str] = []
    preview_funcs: list[str] = []
    model_name = ""
    declared_role = ""

    for node in tree.body:
        if isinstance(node, ast.ClassDef):
            class_names.append(node.name)
            if _has_dataclass_decorator(node):
                dataclass_class_names.append(node.name)
        elif isinstance(node, ast.FunctionDef):
            if node.name.startswith("create_"):
                create_funcs.append(node.name)
            elif node.name.startswith("preview_"):
                preview_funcs.append(node.name)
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

    expected_fn = entrypoint_name(stem)
    entrypoint = expected_fn if expected_fn in create_funcs else ""
    has_preview = bool(entrypoint) and (preview_name(stem) in preview_funcs)
    params_class = next((name for name in class_names if is_params_name(name, stem)), "")

    if role == SPEC_ROLE:
        return _classify_spec(tree, stem, first_line, model_name, dataclass_class_names, create_funcs, preview_funcs)

    diagnostics = _near_miss_diagnostics(tree, stem, class_names, bool(params_class), bool(entrypoint))

    if entrypoint:
        return {
            "parametric": True,
            "parse_error": "",
            "description": first_line,
            "model_name": model_name,
            "params_class": params_class,
            "entrypoint": entrypoint,
            "role": role,
            "has_preview": has_preview,
            "diagnostics": diagnostics,
        }

    # Without its entrypoint the file is a script. One that only misnames its entrypoint may build
    # nothing at import time, so a near miss keeps it in the Explorer where its banner can say why.
    if _tree_uses_build123d(tree) or (diagnostics and _imports_build123d(tree)):
        return {
            "parametric": False,
            "parse_error": "",
            "description": first_line,
            "model_name": model_name,
            "params_class": "",
            "entrypoint": "",
            "role": role,
            "has_preview": _tree_uses_show_reference(tree),
            "diagnostics": diagnostics,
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
        "diagnostics": ast_info["diagnostics"],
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
