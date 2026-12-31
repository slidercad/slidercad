"""The library files that a model's code comes from, read from its import statements.

An import inside a function counts too, whether or not it has run yet.
"""

from __future__ import annotations

import dis
import importlib.util
import opcode
import sys
import types
from collections.abc import Callable, Iterator
from dataclasses import dataclass

from slidercad._library_imports import NAMESPACE_MARKER

# Packages that hold no model code.
_NOT_MODEL_CODE = frozenset(sys.stdlib_module_names) | {"build123d", "numpy", "OCP", "slidercad"}

# What a copied shape cannot answer for: how the original was made.
_HISTORY = frozenset({"Select", "ShapeHistory", "_history"})

_IMPORT_NAME = opcode.opmap["IMPORT_NAME"]


class CannotTell(Exception):
    """Some code that a model may use is not known."""


@dataclass(frozen=True)
class ImportedModules:
    """Library modules reached from a model, and whether any of them names operation history."""

    modules: list[types.ModuleType]
    uses_history: bool


def inspect_modules(module: types.ModuleType, is_library_code: Callable[[types.ModuleType], bool]) -> ImportedModules:
    """`module` and every library module that it imports, plus whether any names operation history.

    Raises CannotTell when it uses code that is not loaded, or is in another installed package.
    """
    found = {module.__name__: module}
    waiting = [module]
    uses_history = False
    while waiting:
        importer = waiting.pop()
        for code in _code_objects(importer):
            if not uses_history and not _HISTORY.isdisjoint(code.co_names):
                uses_history = True
            for imported in _imports(code, importer):
                if imported.__name__ not in found:
                    if not is_library_code(imported):
                        raise CannotTell(imported.__name__)
                    found[imported.__name__] = imported
                    waiting.append(imported)
    return ImportedModules(list(found.values()), uses_history)


def modules_of(module: types.ModuleType, is_library_code: Callable[[types.ModuleType], bool]) -> list[types.ModuleType]:
    """`module` and every library module that it imports, directly or through another.

    Raises CannotTell when it uses code that is not loaded, or is in another installed package.
    """
    return inspect_modules(module, is_library_code).modules


def names_history(module: types.ModuleType) -> bool:
    """Whether the code of `module` may ask a shape which of its edges or faces are new."""
    return any(not _HISTORY.isdisjoint(code.co_names) for code in _code_objects(module))


def _code_objects(module: types.ModuleType) -> Iterator[types.CodeType]:
    """The code of a module, and of all that is defined in it. A folder without `__init__.py` has none."""
    spec = getattr(module, "__spec__", None)
    get_code = getattr(spec and spec.loader, "get_code", None)
    if get_code is None and hasattr(module, "__path__"):
        return
    code = get_code(module.__name__) if get_code else None
    if code is None:
        raise CannotTell(module.__name__)
    waiting = [code]
    while waiting:
        code = waiting.pop()
        yield code
        waiting.extend(constant for constant in code.co_consts if isinstance(constant, types.CodeType))


def _imports(code: types.CodeType, importer: types.ModuleType) -> Iterator[types.ModuleType]:
    if "import_module" in code.co_names or "__import__" in code.co_names:
        raise CannotTell("an import by a name made up as the code runs")
    if _IMPORT_NAME not in code.co_code[0::2]:
        return
    steps = [step for step in dis.get_instructions(code) if step.opname != "EXTENDED_ARG"]
    for index, step in enumerate(steps):
        if step.opname != "IMPORT_NAME":
            continue
        if index < 2:
            raise CannotTell(step.argval)
        level, names = steps[index - 2].argval, steps[index - 1].argval
        if not isinstance(level, int):
            raise CannotTell(step.argval)
        if level:
            package = getattr(importer, "__package__", None)
            if not package:
                raise CannotTell(step.argval)
            name = importlib.util.resolve_name("." * level + step.argval, package)
        else:
            name = step.argval
        if name.partition(".")[0] in _NOT_MODEL_CODE:
            continue
        name = _loaded_name(name, importer)
        parts = name.split(".")
        for end in range(1, len(parts) + 1):
            loaded = sys.modules.get(".".join(parts[:end]))
            if loaded is None:
                raise CannotTell(".".join(parts[:end]))
            yield loaded
        submodules = (sys.modules.get(f"{name}.{each}") for each in names or ())
        yield from (submodule for submodule in submodules if submodule is not None)


def _loaded_name(name: str, importer: types.ModuleType) -> str:
    """The name that an imported module is loaded under, which is inside the namespace of another library's."""
    top = importer.__name__.partition(".")[0]
    names = [f"{top}.{name}", name] if getattr(sys.modules.get(top), NAMESPACE_MARKER, False) else [name]
    for each in names:
        if each in sys.modules:
            return each
    raise CannotTell(name)
