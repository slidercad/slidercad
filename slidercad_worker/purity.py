"""Whether a model's function gives the same answer for the same arguments, judged from its code.

A function may be reused only when nothing but its arguments and some plain values decides what it
returns. `reads_of` follows the function through every library function, class and value that its code
names. It answers with the values to compare on each call, or None as soon as it meets something it
does not know to be harmless: a file, the clock, a random number, a global that is assigned to.
Anything unfamiliar counts as unsafe, which costs time and never a wrong shape.

`fingerprint` turns plain values into something that can be compared and used as a dict key.
"""

from __future__ import annotations

import builtins
import dataclasses
import dis
import enum
import functools
import inspect
import types
from collections.abc import Iterator, Mapping
from typing import Any

# Packages whose functions depend on their arguments alone, apart from the names below.
_PURE_PACKAGES = frozenset(
    {
        "__future__", "_collections_abc", "_functools", "_operator", "abc", "bisect", "build123d", "cmath",
        "collections", "contextlib", "copy", "dataclasses", "enum", "fractions", "functools", "heapq",
        "itertools", "math", "numbers", "numpy", "OCP", "operator", "re", "slidercad", "statistics", "string",
        "textwrap", "types", "typing", "typing_extensions",
    }
)  # fmt: skip

# Names in those packages that read or write something outside the program, or are different each time.
_IMPURE_NAMES = frozenset(
    {
        "Mesher", "RWStl", "StlAPI", "STEPControl_Reader", "BRepTools", "BinTools",
        "fromfile", "genfromtxt", "get_exports_dir", "load", "loadtxt", "main", "memmap", "rand", "randint",
        "randn", "random", "register_libraries", "run_model", "savetxt", "show_in_viewer", "show_reference",
    }
)  # fmt: skip
# The packages that have none of those names.
_WHOLLY_PURE = _PURE_PACKAGES - {"build123d", "numpy", "OCP", "slidercad"}
_IMPURE_PREFIXES = ("import_", "export_", "Import", "Export")

# print is among them so that what a component prints is there after every build.
_IMPURE_BUILTINS = frozenset(
    {"__import__", "breakpoint", "compile", "eval", "exec", "globals", "id", "input", "locals", "open", "print"}
)

# Builtins that use an attribute by a name that is made up as the code runs.
_NAMING_BUILTINS = frozenset({"delattr", "getattr", "setattr", "vars"})

_IGNORED_CLASS_ATTRIBUTES = frozenset(
    {
        "__abstractmethods__", "__annotate__", "__annotate_func__", "__annotations__", "__annotations_cache__",
        "__classdictcell__", "__dataclass_fields__", "__dataclass_params__", "__dict__", "__doc__",
        "__firstlineno__", "__hash__", "__match_args__", "__module__", "__parameters__", "__orig_bases__",
        "__qualname__", "__slots__", "__static_attributes__", "__type_params__", "__weakref__", "_abc_impl",
    }
)  # fmt: skip

# On the stand-in that reuse puts in a function's place: the function itself.
STAND_IN = "__slidercad_component__"

_HARMLESS_DESCRIPTORS = (types.MemberDescriptorType, types.GetSetDescriptorType)

# How much code one function may lead to before it is taken for unsafe.
_MAX_VISITED = 3000
_MAX_DEPTH = 40


class Unknown(Exception):
    """A value or a piece of code that cannot be judged."""


# Where a value is looked up: a namespace and a name in it. Kept rather than the value, which may change.
Read = tuple[Mapping[str, Any], str]


@dataclasses.dataclass(frozen=True)
class Reads:
    """What a function depends on besides its arguments."""

    # Plain values, compared by what they hold.
    values: tuple[Read, ...]
    # Functions, classes and modules, compared by identity: the ones the function was judged with.
    objects: tuple[tuple[Mapping[str, Any], str, Any], ...]

    def unchanged(self) -> bool:
        return all(namespace.get(name) is known for namespace, name, known in self.objects)

    def fingerprint(self) -> tuple[Any, ...]:
        return tuple(fingerprint(namespace.get(name)) for namespace, name in self.values)


def fingerprint(value: Any, depth: int = 0) -> Any:
    """`value` as nested tuples that are equal only for equal values of the same types.

    Raises Unknown for anything but plain data, dataclasses of it and build123d's own small value types.
    """
    if depth > _MAX_DEPTH:
        raise Unknown("nested too deeply")
    kind = type(value)
    if value is None or kind in (bool, int, str, bytes):
        return kind, value
    if kind is float:
        return kind, value.hex()  # tells -0.0 from 0.0, and a NaN is equal to itself
    if kind in (tuple, list):
        return kind, tuple([fingerprint(item, depth + 1) for item in value])
    if kind is dict:
        return kind, tuple([(fingerprint(k, depth + 1), fingerprint(v, depth + 1)) for k, v in value.items()])
    if kind in (set, frozenset):
        # As a list, because a function may go through it in order.
        return kind, tuple([fingerprint(item, depth + 1) for item in value])
    if isinstance(value, enum.Enum):
        return kind, value.name
    if dataclasses.is_dataclass(value):
        return kind, tuple([(name, fingerprint(item, depth + 1)) for name, item in _attributes(value)])
    if isinstance(value, tuple) and hasattr(kind, "_fields"):
        return kind, tuple([fingerprint(item, depth + 1) for item in value])
    if kind.__module__ == "build123d.geometry":
        return kind, _geometry(value)
    raise Unknown(f"a {kind.__name__}")


def _attributes(instance: Any) -> Iterator[tuple[str, Any]]:
    """Everything a dataclass instance holds, without the results it has cached itself."""
    kind = type(instance)
    if not hasattr(instance, "__dict__"):
        for field in dataclasses.fields(instance):
            yield field.name, getattr(instance, field.name, None)
        return
    for name, item in vars(instance).items():
        if not isinstance(getattr(kind, name, None), functools.cached_property):
            yield name, item


def _geometry(value: Any) -> tuple[Any, ...]:
    """The numbers in a build123d Vector, Location, Plane, Axis or Color."""
    import build123d as b3d

    def numbers(vector: Any) -> tuple[str, ...]:
        return tuple(float(n).hex() for n in vector)

    if isinstance(value, b3d.Location):
        matrix = value.wrapped.Transformation()
        return tuple(float(matrix.Value(row, column)).hex() for row in range(1, 4) for column in range(1, 5))
    if isinstance(value, b3d.Plane):
        return numbers(value.origin), numbers(value.x_dir), numbers(value.y_dir), numbers(value.z_dir)
    if isinstance(value, b3d.Axis):
        return numbers(value.position), numbers(value.direction)
    if isinstance(value, (b3d.Vector, b3d.Color)):
        return numbers(value)
    raise Unknown(f"a {type(value).__name__}")


def classes_in(value: Any) -> set[type]:
    """The library's own classes among a function's arguments, whose methods it may call."""
    found: set[type] = set()

    def visit(item: Any) -> None:
        if isinstance(item, (tuple, list, set, frozenset)):
            if type(item) not in (tuple, list, set, frozenset):
                found.add(type(item))
            for child in item:
                visit(child)
        elif isinstance(item, dict):
            for key, child in item.items():
                visit(key)
                visit(child)
        elif isinstance(item, enum.Enum):
            found.add(type(item))
        elif dataclasses.is_dataclass(item):
            found.add(type(item))
            for _, child in _attributes(item):
                visit(child)

    visit(value)
    return found


def reads_of(*subjects: Any) -> Reads | None:
    """What `subjects`, functions and classes, depend on besides their arguments; None when that is not known."""
    search = _Search()
    try:
        for subject in subjects:
            search.follow(subject)
    except (Unknown, RecursionError):
        return None
    return Reads(tuple(search.values.values()), tuple(search.objects.values()))


def _package(thing: Any) -> str:
    return str(getattr(thing, "__module__", None) or "").partition(".")[0]


def _package_of_code(function: types.FunctionType) -> str:
    """The package whose code a function runs: for a wrapped one, the decorator's."""
    return str(function.__globals__.get("__name__", "")).partition(".")[0]


def _package_name(module: types.ModuleType) -> str:
    return module.__name__.partition(".")[0]


def _is_generated(kind: type, method: Any) -> bool:
    """Whether @dataclass or NamedTuple wrote this method of `kind`."""
    if not isinstance(method, types.FunctionType) or not (dataclasses.is_dataclass(kind) or hasattr(kind, "_fields")):
        return False
    # __repr__ is wrapped, to print something that contains itself.
    written = inspect.unwrap(method) if method.__name__ == "__repr__" else method
    return written.__code__.co_filename.startswith("<")


def _is_impure_name(name: str) -> bool:
    return name in _IMPURE_NAMES or name.startswith(_IMPURE_PREFIXES)


def _check_pure(thing: Any, name: str) -> None:
    """Refuse something from a trusted package that is known not to be pure, such as all of numpy.random."""
    if _is_impure_name(name) or not _IMPURE_NAMES.isdisjoint(str(getattr(thing, "__module__", None)).split(".")):
        raise Unknown(name)


@dataclasses.dataclass(frozen=True)
class _Names:
    """The names that a piece of code uses, and why it cannot be judged, or ""."""

    names: frozenset[str]
    attributes: frozenset[str]
    unsafe: str = ""


@functools.lru_cache(maxsize=4096)
def _names_in(code: types.CodeType) -> _Names:
    names: set[str] = set()
    attributes: set[str] = set()
    unsafe = ""
    previous = ""
    for step in dis.get_instructions(code):
        name = step.argval
        if (
            step.opname in ("STORE_GLOBAL", "DELETE_GLOBAL")
            or (step.opname == "STORE_DEREF" and name in code.co_freevars)
            or (step.opname == "STORE_ATTR" and previous == "LOAD_GLOBAL")
        ):
            unsafe = f"assigns to {name}"
        elif step.opname == "IMPORT_NAME" and str(name).partition(".")[0] not in _PURE_PACKAGES:
            unsafe = f"imports {name}"
        elif step.opname == "IMPORT_FROM" and _is_impure_name(name):
            unsafe = f"imports {name}"
        elif step.opname in ("LOAD_GLOBAL", "LOAD_NAME", "LOAD_FROM_DICT_OR_GLOBALS"):
            names.add(name)
        elif step.opname in ("LOAD_ATTR", "LOAD_METHOD"):
            attributes.add(name)
        previous = step.opname
    return _Names(frozenset(names), frozenset(attributes), unsafe)


class _Search:
    """One walk through a function's code and all that it leads to."""

    def __init__(self) -> None:
        self.values: dict[tuple[int, str], Read] = {}
        self.objects: dict[tuple[int, str], tuple[Mapping[str, Any], str, Any]] = {}
        self._visited: set[int] = set()

    def _is_new(self, thing: Any) -> bool:
        if id(thing) in self._visited:
            return False
        self._visited.add(id(thing))
        if len(self._visited) > _MAX_VISITED:
            raise Unknown("too much code")
        return True

    def _read(self, namespace: Mapping[str, Any], name: str) -> None:
        """Take in the value that `name` has in `namespace`."""
        key = (id(namespace), name)
        if key in self.values or key in self.objects:
            return
        value = namespace[name]
        try:
            fingerprint(value)
        except Unknown:
            self.objects[key] = (namespace, name, value)
            self.follow(value)
        else:
            self.values[key] = (namespace, name)
            for kind in classes_in(value):
                self.follow(kind)

    def follow(self, thing: Any) -> None:
        if not self._is_new(thing):
            return
        if isinstance(thing, types.FunctionType):
            if hasattr(thing, STAND_IN):
                self.follow(getattr(thing, STAND_IN))
            elif _package_of_code(thing) not in _PURE_PACKAGES:
                self._function(thing)
            else:
                _check_pure(thing, thing.__name__)
                # What a decorator of the package wraps, or the class that a group()'s factory makes.
                for cell in thing.__closure__ or ():
                    if isinstance(cell.cell_contents, (type, types.FunctionType)):
                        self.follow(cell.cell_contents)
        elif isinstance(thing, type):
            if _package(thing) not in _PURE_PACKAGES and _package(thing) != "builtins":
                self._class(thing)
            else:
                _check_pure(thing, thing.__name__)
        elif isinstance(thing, types.ModuleType):
            # What is used of a library's module is read by name where the code uses it.
            pass
        elif isinstance(thing, (types.BuiltinFunctionType, types.MethodDescriptorType, types.WrapperDescriptorType)):
            package = _package(thing)
            if package not in _PURE_PACKAGES and package not in ("builtins", ""):
                raise Unknown(repr(thing))
            _check_pure(thing, thing.__name__)
            if package == "builtins" and thing.__name__ in _IMPURE_BUILTINS:
                raise Unknown(thing.__name__)
        elif isinstance(thing, functools.partial):
            self.follow(thing.func)
            for part in (thing.args, thing.keywords):
                fingerprint(part)
        elif isinstance(thing, functools._lru_cache_wrapper):
            self.follow(thing.__wrapped__)
        elif isinstance(thing, (staticmethod, classmethod, types.MethodType)):
            self.follow(thing.__func__)
        elif _package(type(thing)) not in ("dataclasses", "types", "typing", "typing_extensions"):
            raise Unknown(repr(type(thing)))

    def _function(self, function: types.FunctionType) -> None:
        if any(name != "__wrapped__" for name in vars(function)):
            raise Unknown("a function with attributes, which it may keep things in")
        self._code(function.__code__, function.__globals__)
        for value in (*(function.__defaults__ or ()), *(function.__kwdefaults__ or {}).values()):
            self._held(value)
        for cell in function.__closure__ or ():
            try:
                self._held(cell.cell_contents)
            except ValueError as exc:  # not assigned yet
                raise Unknown("an empty closure") from exc

    def _held(self, value: Any) -> None:
        """A value that a function carries with it: a constant, or something to follow.

        A list or dict could be changed between calls with nothing to compare it by, so it is not taken.
        """
        if isinstance(value, (list, dict, set)):
            raise Unknown("a value that can change")
        try:
            fingerprint(value)
        except Unknown:
            self.follow(value)

    def _code(self, code: types.CodeType, namespace: Mapping[str, Any]) -> None:
        if not self._is_new(code):
            return
        used = _names_in(code)
        if used.unsafe:
            raise Unknown(used.unsafe)
        modules: list[types.ModuleType] = []
        for name in used.names:
            if name in namespace:
                self._read(namespace, name)
                if isinstance(namespace[name], types.ModuleType):
                    modules.append(namespace[name])
            elif name in _IMPURE_BUILTINS or not hasattr(builtins, name):
                raise Unknown(name)
        for module in modules:
            if not used.names.isdisjoint(_NAMING_BUILTINS) and _package_name(module) not in _WHOLLY_PURE:
                raise Unknown("may use any name of a module")
            self._module(module, used.attributes)
        for constant in code.co_consts:
            if isinstance(constant, types.CodeType):
                self._code(constant, namespace)

    def _module(self, module: types.ModuleType, attributes: frozenset[str]) -> None:
        """A module used by name, as in `fasteners.hole(...)`: what the code may take from it."""
        if _package_name(module) in _PURE_PACKAGES:
            for name in (*module.__name__.split("."), *attributes):
                if _is_impure_name(name):
                    raise Unknown(name)
            return
        namespace = vars(module)
        library_names = [name for name in attributes if name in namespace]
        if not library_names or "__path__" in namespace or not getattr(module, "__file__", "").endswith(".py"):
            raise Unknown(module.__name__)
        for name in library_names:
            self._read(namespace, name)

    def _class(self, kind: type) -> None:
        for base in kind.__bases__:
            self.follow(base)
        namespace = vars(kind)
        for name, value in namespace.items():
            if name in _IGNORED_CLASS_ATTRIBUTES or isinstance(value, _HARMLESS_DESCRIPTORS):
                continue
            if _is_generated(kind, value):
                continue
            if isinstance(value, property):
                for accessor in (value.fget, value.fset, value.fdel):
                    if accessor is not None:
                        self.follow(accessor)
            elif isinstance(value, functools.cached_property):
                self.follow(value.func)
            elif issubclass(kind, enum.Enum) and (name.startswith("_") or name in kind.__members__):
                continue
            elif type(value).__name__ != "_tuplegetter":
                self._read(namespace, name)
        if dataclasses.is_dataclass(kind):
            for field in dataclasses.fields(kind):
                if field.default_factory is not dataclasses.MISSING:
                    self.follow(field.default_factory)
