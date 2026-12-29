"""Find models in a library folder by reading their source, without importing them.

Discovery must stay cheap and safe: it parses each file's AST and never executes user code.
"""

from __future__ import annotations

import ast
import os
import re
from collections.abc import Collection, Container, Iterator, Mapping, Sequence
from pathlib import Path, PurePath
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

# The two functions SliderCAD calls, named the same in every file.
ENTRYPOINT = "create"
REFERENCE = "reference"


def read_declared_role(py_file: Path) -> str:
    """Return the module-level `__role__` string literal from `py_file`, or "" if absent/unreadable."""
    try:
        source = py_file.read_text(encoding="utf-8-sig")
        tree = ast.parse(source, filename=str(py_file))
    except (OSError, UnicodeDecodeError, SyntaxError):
        return ""
    for node in tree.body:
        if isinstance(node, (ast.Assign, ast.AnnAssign)):
            name, value = _module_string_declaration(node)
            if name == "__role__" and value is not None:
                return value
    return ""


def _is_dataclass_function(node: ast.expr) -> bool:
    """Whether an expression names `dataclass` or `dataclasses.dataclass`."""
    return (isinstance(node, ast.Name) and node.id == "dataclass") or (
        isinstance(node, ast.Attribute) and node.attr == "dataclass"
    )


def _dataclass_defined_by(node: ast.stmt) -> str:
    """The name of the dataclass that a statement makes: `@dataclass class X` or `X = dataclass(X)`, else ""."""
    if isinstance(node, ast.ClassDef):
        decorators = (dec.func if isinstance(dec, ast.Call) else dec for dec in node.decorator_list)
        return node.name if any(map(_is_dataclass_function, decorators)) else ""
    if isinstance(node, ast.Assign) and isinstance(node.value, ast.Call) and _is_dataclass_function(node.value.func):
        names = [n.id for n in (*node.targets, *node.value.args) if isinstance(n, ast.Name)]
        return names[0] if len(names) == 2 and names[0] == names[1] else ""
    return ""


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
    """Metadata for a file we could not make sense of: no interface, only the error.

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


# Names a model's author may well have meant `create` or `reference` by, besides a typo of either.
_ENTRYPOINT_SYNONYMS = ("build", "generate")
_REFERENCE_SYNONYMS = ("preview", "previw")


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


def _legacy_name(prefix: str, stem: str) -> str:
    """What `create` or `reference` was called up to 0.15: `create_<stem>` or `preview_<stem>`.

    Only for telling an old file what to rename. Goes away in the beta.
    """
    return f"{prefix}_{re.sub(r'[^0-9A-Za-z_]', '_', stem)}"


def _misnamed(functions: Mapping[str, ast.FunctionDef], wanted: str, legacy: str, synonyms: tuple[str, ...]) -> str:
    """The function that was probably meant to be `wanted`, or "": its old name, a synonym or a typo."""
    if legacy in functions:
        return legacy
    for name in functions:
        # A leading underscore is a deliberate "not this one".
        if name in synonyms or (not name.startswith("_") and _edit_distance_at_most_one(name, wanted)):
            return name
    return ""


def _diagnostic(code: str, symbol: str, suggested: str, message: str) -> dict[str, str]:
    return {"code": code, "message": message, "symbol": symbol, "suggested": suggested}


def _annotation_name(annotation: ast.expr | None) -> str:
    """The annotation when it is one plain name, quoted or not, else ""."""
    if isinstance(annotation, ast.Name):
        return annotation.id
    if isinstance(annotation, ast.Constant) and isinstance(annotation.value, str):
        return annotation.value.strip()
    return ""


def _required_arguments(args: ast.arguments) -> list[ast.arg]:
    """The arguments a caller must give: those without a default."""
    positional = [*args.posonlyargs, *args.args]
    keyword_only = zip(args.kwonlyargs, args.kw_defaults, strict=True)
    return [
        *positional[: len(positional) - len(args.defaults)],
        *(arg for arg, default in keyword_only if default is None),
    ]


def _entrypoint_params_class(create: ast.FunctionDef, dataclass_names: Sequence[str]) -> str:
    """The `@dataclass` of this file that the first positional parameter is annotated with, or ""."""
    first = next(iter([*create.args.posonlyargs, *create.args.args]), None)
    name = _annotation_name(first.annotation) if first else ""
    return name if name in dataclass_names else ""


def _is_callable_entrypoint(create: ast.FunctionDef, params_class: str) -> bool:
    """Whether SliderCAD can call `create`: with one `params_class`, or by keyword when there is none."""
    required = _required_arguments(create.args)
    if params_class:
        first = [*create.args.posonlyargs, *create.args.args][0]
        return all(arg is first for arg in required)
    return not required and not create.args.posonlyargs


def _likely_params_class(dataclass_names: Sequence[str]) -> str:
    """The dataclass that most likely holds the model's parameters, or "".

    The last one, since a group's class is defined before the class that holds the group.
    """
    named = [name for name in dataclass_names if name.endswith("Params")]
    return next(reversed(named or list(dataclass_names)), "")


_EXAMPLE_DEFAULTS = {"float": "10.0", "int": "1", "bool": "False", "str": '""'}


def _signature_with_defaults(args: ast.arguments) -> str:
    """`def create(...):` with every argument given by name and by default, as a Tier 2 model needs."""

    def source(arg: ast.arg, default: ast.expr | None) -> str:
        annotation = ast.unparse(arg.annotation) if arg.annotation else ""
        if default is not None:
            value = ast.unparse(default)
        elif not annotation:
            annotation, value = "float", _EXAMPLE_DEFAULTS["float"]
        else:
            value = _EXAMPLE_DEFAULTS.get(annotation, "...")
        return f"{arg.arg}: {annotation} = {value}" if annotation else f"{arg.arg}={value}"

    positional = [*args.posonlyargs, *args.args]
    defaults: list[ast.expr | None] = [None] * (len(positional) - len(args.defaults))
    parts = [source(arg, default) for arg, default in zip(positional, [*defaults, *args.defaults], strict=True)]
    if args.vararg:
        parts.append(f"*{args.vararg.arg}")
    elif args.kwonlyargs:
        parts.append("*")
    parts.extend(source(arg, default) for arg, default in zip(args.kwonlyargs, args.kw_defaults, strict=True))
    if args.kwarg:
        parts.append(f"**{args.kwarg.arg}")
    return f"def {ENTRYPOINT}({', '.join(parts)}):"


def _uncallable_diagnostic(
    create: ast.FunctionDef, params_class: str, class_names: Sequence[str], dataclass_names: Sequence[str]
) -> dict[str, str]:
    """Why SliderCAD cannot call this file's `create`, and the signature to write instead."""
    required = _required_arguments(create.args)
    names = ", ".join(f"`{arg.arg}`" for arg in required)
    positional = [*create.args.posonlyargs, *create.args.args]
    first = positional[0] if positional else None
    annotation = first.annotation if first else None
    annotated = ast.unparse(annotation).strip("'\"") if annotation else ""
    likely = _likely_params_class(dataclass_names)
    first_name = first.arg if first and len(positional) == 1 else "params"

    def with_params(name: str) -> str:
        return f"def {ENTRYPOINT}({first_name}: {name}):"

    if params_class:
        extra = ", ".join(f"`{arg.arg}`" for arg in required if arg is not first)
        suggested = f"def {ENTRYPOINT}({first.arg if first else 'params'}: {params_class}):"
        why = f"it is called with only a `{params_class}`, so move {extra} into that class or give a default"
    elif not positional and (
        by_keyword := next((a for a in required if likely and _annotation_name(a.annotation) == likely), None)
    ):
        suggested = f"def {ENTRYPOINT}({by_keyword.arg}: {likely}):"
        why = f"`{by_keyword.arg}` is passed by position, so it cannot come after a `*`"
    elif annotated in class_names:
        suggested = with_params(annotated)
        why = f"`{annotated}` is not a `@dataclass`, so add `@dataclass` above it"
    elif first in required and annotation is None and likely:
        suggested = with_params(likely)
        why = f"`{first_name}` has no annotation saying that it is a `{likely}`"
    elif first in required and re.fullmatch(r"[\w.]*\b[A-Z]\w*", annotated):
        suggested = with_params(likely or "Params")
        where = f"use `{likely}`" if likely else "define one here, such as `Params`"
        why = f"`{annotated}` is not a `@dataclass` defined in this file, so {where}"
    elif required:
        suggested = _signature_with_defaults(create.args)
        why = f"every argument needs a default to become a slider, and there is none for {names}"
    else:
        suggested = _signature_with_defaults(create.args)
        why = "each argument is passed by name, so it cannot have a `/`"
    message = (
        f"SliderCAD cannot call `{ENTRYPOINT}`: {why}. Write `{suggested}`, "
        f"or give the function another name if it is only a helper."
    )
    return _diagnostic("entrypoint-uncallable", ENTRYPOINT, suggested, message)


def _shadowed_diagnostics(tree: ast.Module) -> Iterator[dict[str, str]]:
    """A hint for each module that `create` is imported from under its own name, in a file that defines one."""
    seen: set[str] = set()
    for node in ast.walk(tree):
        if not isinstance(node, ast.ImportFrom):
            continue
        if not any(alias.name == ENTRYPOINT and alias.asname is None for alias in node.names):
            continue
        module = "." * node.level + (node.module or "")
        if module in seen:
            continue
        seen.add(module)
        alias = f"{ENTRYPOINT}_{(node.module or 'part').rpartition('.')[2]}"
        suggested = f"from {module} import {ENTRYPOINT} as {alias}"
        yield _diagnostic(
            "create-shadowed",
            module,
            suggested,
            f"This file defines its own `{ENTRYPOINT}`, so importing another under the same name makes one replace "
            f"the other. Write `{suggested}` and call `{alias}`.",
        )


def _model_diagnostics(
    tree: ast.Module,
    stem: str,
    functions: Mapping[str, ast.FunctionDef],
    class_names: Sequence[str],
    dataclass_names: Sequence[str],
    params_class: str,
    is_callable: bool,
) -> list[dict[str, str]]:
    """Hints for a model or component file whose names or signatures SliderCAD would silently pass over.

    An extra `create_*` helper is never one of them.
    """
    diagnostics: list[dict[str, str]] = []
    if create := functions.get(ENTRYPOINT):
        if not is_callable:
            diagnostics.append(_uncallable_diagnostic(create, params_class, class_names, dataclass_names))
        diagnostics.extend(_shadowed_diagnostics(tree))
    elif wrong := _misnamed(functions, ENTRYPOINT, _legacy_name("create", stem), _ENTRYPOINT_SYNONYMS):
        message = f"Rename `{wrong}` to `{ENTRYPOINT}` to enable sliders."
        diagnostics.append(_diagnostic("entrypoint-misnamed", wrong, ENTRYPOINT, message))
    elif (likely := _likely_params_class(dataclass_names)).endswith("Params"):
        suggested = f"def {ENTRYPOINT}(params: {likely}):"
        message = f"The file defines `{likely}` but no `{ENTRYPOINT}` function: add `{suggested}` to enable sliders."
        diagnostics.append(_diagnostic("entrypoint-missing", likely, suggested, message))

    if REFERENCE not in functions:
        wrong = _misnamed(functions, REFERENCE, _legacy_name("preview", stem), _REFERENCE_SYNONYMS)
        if wrong:
            message = f"Rename `{wrong}` to `{REFERENCE}` to show what it returns as reference geometry."
            diagnostics.append(_diagnostic("reference-misnamed", wrong, REFERENCE, message))
    return diagnostics


def _imports_build123d(tree: ast.AST) -> bool:
    """True if the file imports build123d anywhere, including inside a function."""
    for node in ast.walk(tree):
        if isinstance(node, ast.Import) and any(a.name.split(".")[0] == "build123d" for a in node.names):
            return True
        if isinstance(node, ast.ImportFrom) and (node.module or "").split(".")[0] == "build123d":
            return True
    return False


def _is_meant_as_model(
    tree: ast.Module,
    stem: str,
    functions: Mapping[str, ast.FunctionDef],
    class_names: Sequence[str],
    dataclass_names: Sequence[str],
    diagnostics: Sequence[Mapping[str, str]],
) -> bool:
    """Whether a file that builds nothing on import is still a model, only one SliderCAD cannot use yet.

    It then stays in the Explorer, where its banner can say why. Other Python code is left alone.
    """
    if all(d["code"] == "reference-misnamed" for d in diagnostics):
        return False
    has_params = bool(dataclass_names) or any(name.endswith("Params") for name in class_names)
    return (
        _imports_build123d(tree)
        or _legacy_name("create", stem) in functions
        or (ENTRYPOINT in functions and has_params)
    )


def _spec_problem(tree: ast.Module, stem: str, functions: Collection[str], params_classes: Sequence[str]) -> str:
    """What keeps a `__role__ = "spec"` file from being one, or "". It holds the values of one class, no geometry."""
    if not params_classes:
        return '__role__ = "spec" requires a @dataclass whose name ends in Params'
    if len(params_classes) > 1:
        return (
            f"A spec has exactly one @dataclass whose name ends in Params, and this one has {', '.join(params_classes)}: "
            f"drop Params from the names of its groups, or move each spec to its own file"
        )
    geometry = {ENTRYPOINT, REFERENCE, _legacy_name("create", stem), _legacy_name("preview", stem)}
    if _imports_build123d(tree) or not geometry.isdisjoint(functions):
        return (
            f"A spec holds values and never defines geometry, so it must not import build123d or define "
            f"{ENTRYPOINT} or {REFERENCE}: move the geometry into a component that takes the spec as a group"
        )
    return ""


def _docstring_line(tree: ast.Module) -> str:
    """The first line of the module's docstring, or ""."""
    return (ast.get_docstring(tree) or "").partition("\n")[0].strip()


def is_unit_test(filename: str, tree: ast.Module) -> bool:
    """Whether a file is a Python test suite: named test_*.py, and using pytest or unittest or defining tests.

    A maker's model such as test_bracket.py or test_parametric_model.py is not one.
    """

    def is_framework(module: str) -> bool:
        return module.partition(".")[0] in ("pytest", "unittest")

    if not filename.startswith("test_"):
        return False
    for node in tree.body:
        if isinstance(node, ast.FunctionDef) and node.name.startswith("test_"):
            return True
        if isinstance(node, ast.ClassDef) and node.name.startswith("Test") and not node.name.endswith("Params"):
            return True
        if isinstance(node, ast.Import) and any(is_framework(alias.name) for alias in node.names):
            return True
        if isinstance(node, ast.ImportFrom) and node.level == 0 and is_framework(node.module or ""):
            return True
    return False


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
    dataclass_names: list[str] = []
    functions: dict[str, ast.FunctionDef] = {}
    model_name = ""
    role = "model"

    for node in tree.body:
        if dataclass_name := _dataclass_defined_by(node):
            dataclass_names.append(dataclass_name)
        if isinstance(node, ast.ClassDef):
            class_names.append(node.name)
        elif isinstance(node, ast.FunctionDef):
            functions[node.name] = node
        elif isinstance(node, (ast.Assign, ast.AnnAssign)):
            declared_name, declared_value = _module_string_declaration(node)
            if declared_name == "MODEL_NAME":
                model_name = declared_value
            elif declared_name == "__role__":
                role = declared_value

    if is_unit_test(py_file.name, tree):
        return None

    stem = py_file.stem

    if role == HELPER_ROLE:
        return None
    if role not in MODEL_ROLES:
        expected = ", ".join(f'"{name}"' for name in MODEL_ROLES)
        return _unparsed_ast_info(f'Unknown __role__ "{role}": use one of {expected}')

    info: dict[str, Any] = {
        "parametric": True,
        "parse_error": "",
        "description": _docstring_line(tree),
        "model_name": model_name,
        "params_class": "",
        "entrypoint": "",
        "role": role,
        "has_preview": False,
        "diagnostics": [],
    }

    if role == SPEC_ROLE:
        params_classes = [name for name in dataclass_names if name.endswith("Params")]
        problem = _spec_problem(tree, stem, functions, params_classes)
        return {**info, "parse_error": problem, "params_class": "" if problem else params_classes[0]}

    create = functions.get(ENTRYPOINT)
    params_class = _entrypoint_params_class(create, dataclass_names) if create else ""
    is_callable = create is not None and _is_callable_entrypoint(create, params_class)
    info["diagnostics"] = diagnostics = _model_diagnostics(
        tree, stem, functions, class_names, dataclass_names, params_class, is_callable
    )
    if is_callable:
        return {
            **info,
            "params_class": params_class,
            "entrypoint": ENTRYPOINT,
            "has_preview": REFERENCE in functions,
        }
    # Without an entrypoint SliderCAD can call, the file is a script.
    if _tree_uses_build123d(tree) or _is_meant_as_model(
        tree, stem, functions, class_names, dataclass_names, diagnostics
    ):
        return {**info, "parametric": False, "has_preview": _tree_uses_show_reference(tree)}
    return None


def item_folders(rel: PurePath) -> list[str]:
    """The folders the Explorer shows the file at `rel`, a path from the library root, in.

    The <name>/ of a <name>/<name>.py is not one of them, at any depth: it is the item's own folder.
    """
    parents = list(rel.parts[:-1])
    return parents[:-1] if parents and parents[-1] == rel.stem else parents


def local_id(rel: PurePath) -> str:
    """What identifies the file at `rel` in its library: its path without `.py`, and without its own folder."""
    return "/".join([*item_folders(rel), rel.stem])


def unique_id(base: str, taken: Container[str]) -> str:
    """`base`, or with a number after it when a library has two files of the same ID, as foo.py and foo/foo.py."""
    candidate, suffix = base, 2
    while candidate in taken:
        candidate = f"{base}_{suffix}"
        suffix += 1
    return candidate


def _location(py_file: Path, library_id: str, library_name: str, library_root: Path) -> dict[str, Any]:
    """What a model's or helper's path alone says about it."""
    rel = py_file.relative_to(library_root)
    folders = item_folders(rel)
    return {
        "id": f"{library_id}/{local_id(rel)}",
        "local_id": local_id(rel),
        "library_id": library_id,
        "library_name": library_name,
        "folders": folders,
        "folder_labels": [humanize_name(seg) for seg in folders],
        "path": str(py_file),
        "rel_path": rel.as_posix(),
        "dir": str(py_file.parent),
    }


def read_helper_file(py_file: Path, cache: dict[str, tuple[int, int, dict[str, str] | None]]) -> dict[str, str] | None:
    """What a .py file that is no model says about itself, or None for a unit test or an unreadable file.

    Reused from `cache` while the file's mtime and size hold.
    """
    try:
        st = py_file.stat()
        cached = cache.get(str(py_file))
        if cached is not None and cached[:2] == (st.st_mtime_ns, st.st_size):
            return cached[2]
        tree = ast.parse(py_file.read_text(encoding="utf-8-sig"), filename=str(py_file))
    except (OSError, ValueError, SyntaxError):
        return None
    source = None if is_unit_test(py_file.name, tree) else {"description": _docstring_line(tree)}
    cache[str(py_file)] = (st.st_mtime_ns, st.st_size, source)
    return source


def build_helper_info(
    py_file: Path, library_id: str, library_name: str, library_root: Path, source: Mapping[str, str]
) -> dict[str, Any]:
    """A helper's metadata: Python code for a library's other files to import, which is not a model."""
    return {
        **_location(py_file, library_id, library_name, library_root),
        "name": humanize_name(py_file.stem),
        "description": source["description"],
    }


def build_model_info(
    py_file: Path,
    library_id: str,
    library_name: str,
    library_root: Path,
    ast_info: dict[str, Any],
) -> dict[str, Any]:
    """Assemble a model's discovery metadata from its path and static analysis.

    No directory name carries meaning. Role is declared via `__role__`.
    """
    location = _location(py_file, library_id, library_name, library_root)
    presets_path = presets.sidecar_path(py_file.parent, py_file.stem)

    info = {
        **location,
        "role": ast_info.get("role") or "model",
        "name": ast_info.get("model_name") or humanize_name(py_file.stem),
        "presets_path": str(presets_path),
        "description": ast_info["description"],
        "params_class": ast_info["params_class"],
        "entrypoint": ast_info["entrypoint"],
        "parse_error": ast_info["parse_error"],
        "diagnostics": ast_info["diagnostics"],
    }
    if ast_info.get("has_preview"):
        info["has_preview"] = True
    # Omitted entirely until the file has parsed at least once: we have not
    # observed whether it exposes parameters, and guessing would make the row
    # change identity the moment it first parses.
    if ast_info["parametric"] is not None:
        info["parametric"] = ast_info["parametric"]
    return info


def is_skipped_dir(name: str, *, at_root: bool) -> bool:
    """Whether discovery leaves a folder of this name alone, anywhere or (`at_root`) directly in a library root."""
    return name.startswith(".") or name in ALWAYS_SKIP_DIRS or (at_root and name in ROOT_ONLY_SKIP_DIRS)


def iter_model_files(root: Path, *, library_root: Path | None = None) -> Iterator[Path]:
    """Every file under `root` that could be a model, in a stable order.

    That is each .py file not starting with an underscore (and not setup.py), outside hidden,
    tool and cache folders, and outside exports/ and tests/ at the library root (`library_root`,
    or `root` when omitted).
    """
    lib_root = library_root if library_root is not None else root
    for dirpath, dirnames, filenames in os.walk(root):
        is_root = Path(dirpath) == lib_root
        dirnames[:] = sorted(d for d in dirnames if not is_skipped_dir(d, at_root=is_root))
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
