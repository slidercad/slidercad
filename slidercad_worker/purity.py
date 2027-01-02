"""Everything that decides what a component's `create` returns, or that this cannot be told.

`depends_on` gives one value for a call: its arguments, and each global, default and class attribute that
the code it leads to names, compared by what they hold. Two calls with the same value return the same shape.

It knows a short list of things that depend on their arguments alone, and refuses everything else by raising
Unknown: an import inside a function, a file, a random number, a decorated function, an object it cannot
compare. That costs time and never gives a wrong shape. The list is worth extending only for what real
components need, and never by trusting a whole package.
"""

from __future__ import annotations

import abc
import builtins
import collections
import dataclasses
import dis
import enum
import functools
import inspect
import itertools
import math
import operator
import sys
import types
import typing
from collections.abc import Mapping
from typing import Any

from slidercad import load_preset

# On the stand-in that reuse puts in the place of a function: the function itself.
STAND_IN = "__slidercad_component__"

_BUILTINS = frozenset(
    {
        "abs", "all", "any", "bool", "bytes", "dict", "divmod", "enumerate", "filter", "float", "frozenset", "getattr",
        "hasattr", "int", "isinstance", "issubclass", "len", "list", "map", "max", "min", "next", "object", "pow",
        "property", "range", "reversed", "round", "set", "slice", "sorted", "str", "sum", "super", "tuple", "zip",
    }
)  # fmt: skip

_FUNCTIONS = frozenset(
    {
        *(value for module in (math, itertools, operator) for value in vars(module).values() if callable(value)),
        *(getattr(builtins, name) for name in _BUILTINS),
        *(value for value in vars(builtins).values() if isinstance(value, type) and issubclass(value, Exception)),
        dataclasses.asdict, dataclasses.astuple, dataclasses.fields, dataclasses.is_dataclass, dataclasses.replace,
        functools.reduce, load_preset, typing.cast,
    }
)  # fmt: skip

# The parts of build123d that make and select geometry, which leaves out those that read and write files.
_BUILD123D = (
    "build123d.build_", "build123d.geometry", "build123d.joints", "build123d.objects_", "build123d.operations_",
    "build123d.topology",
)  # fmt: skip

# Where a build123d value keeps the geometry that _geometry() reads, which cannot be compared as it is.
_KERNEL_ATTRIBUTES = frozenset({"_wrapped", "local_coord_system", "wrapped"})

# The one file that those modules read is a font given by its path, to Text and make_text.
_FONT_ARGUMENT = "font_path"
_FONT_FILES = (".otf", ".pfa", ".pfb", ".ttc", ".ttf")

_CLASS_BOOKKEEPING = frozenset(
    {
        "__abstractmethods__", "__annotate__", "__annotate_func__", "__annotations__", "__annotations_cache__",
        "__classdictcell__", "__dataclass_fields__", "__dataclass_params__", "__dict__", "__doc__",
        "__firstlineno__", "__match_args__", "__module__", "__orig_bases__", "__parameters__",
        "__qualname__", "__slots__", "__static_attributes__", "__type_params__", "__weakref__", "_abc_impl",
    }
)  # fmt: skip
_DATACLASS_METHODS = frozenset(
    {
        "__delattr__", "__eq__", "__ge__", "__getstate__", "__gt__", "__hash__", "__init__", "__le__", "__lt__", "__replace__",
        "__repr__", "__setattr__", "__setstate__",
    }
)  # fmt: skip
# What collections.namedtuple makes for each field.
_NamedTupleField = type(vars(collections.namedtuple("_One", "field"))["field"])
# What the enum module of Python 3.11 to 3.14 keeps in an enum. It refuses these names in a class body.
_ENUM_BOOKKEEPING = frozenset(
    {
        "_all_bits_", "_boundary_", "_flag_mask_", "_hashable_values_", "_inverted_", "_member_map_",
        "_member_names_", "_member_type_", "_new_member_", "_singles_mask_", "_unhashable_values_",
        "_unhashable_values_map_", "_use_args_", "_value2member_map_", "_value_repr_",
    }
)  # fmt: skip
# What it keeps in a member. The name and the value are compared by themselves.
_MEMBER_BOOKKEEPING = frozenset({"__objclass__", "_inverted_", "_name_", "_sort_order_", "_value_"})

# The attribute of a dataclass field that holds anything at all, and that a class is not judged by.
_FIELD_METADATA = "metadata"

_REFUSED_STEPS = frozenset({"DELETE_GLOBAL", "IMPORT_NAME", "LOAD_BUILD_CLASS", "LOAD_NAME", "STORE_GLOBAL"})

# How much code one component may lead to.
_MAX_VISITED = 1000
_MAX_DEPTH = 40


class Unknown(Exception):
    """A value or a piece of code that cannot be judged."""


def depends_on(function: Any, args: tuple[Any, ...], kwargs: Mapping[str, Any]) -> tuple[Any, ...]:
    """What decides the result of `function(*args, **kwargs)`, as something to compare and use as a dict key.

    Raises Unknown when that cannot be told. Works out everything again each time, as any of it may change.
    """
    walk = _Walk()
    walk.function(function)
    for argument in (*args, *kwargs.values()):
        walk.value(argument)
    return len(args), tuple(kwargs), tuple(walk.found)


# What stands for the default of a dataclass field that has a default_factory, which is judged by itself.
_MADE_BY_FACTORY = dataclasses._HAS_DEFAULT_FACTORY  # type: ignore[attr-defined]


# What fingerprint() came across: each value by its id, with its number, which is None until all of it was read.
# Holding the value keeps its id from going to another.
_Seen = dict[int, tuple[int | None, Any]]


def fingerprint(value: Any, seen: _Seen | None = None, depth: int = 0) -> Any:
    """`value` as nested tuples that are equal only for equal values of the same types.

    What is in `seen` already is given by its number, as code may ask whether two values are one object,
    numbers and text included.
    Runs no code of the value's class. Raises Unknown for anything but plain data, dataclasses of it and
    build123d's own small value types.
    """
    if depth > _MAX_DEPTH:
        raise Unknown("nested too deeply")
    kind = type(value)
    if value is None or value is _MISSING or kind is bool:
        return kind, value
    seen = {} if seen is None else seen
    if id(value) in seen:
        number, _ = seen[id(value)]
        if number is None:
            raise Unknown("a value that contains itself")
        return "seen", number
    number = len(seen)
    seen[id(value)] = None, value
    contents = _contents(value, seen, depth)
    seen[id(value)] = number, value
    return contents


def _contents(value: Any, seen: _Seen, depth: int) -> tuple[Any, ...]:
    def each(items: Any) -> tuple[Any, ...]:
        return tuple([fingerprint(item, seen, depth + 1) for item in items])

    kind = type(value)
    if kind is float:
        return kind, value.hex()  # tells -0.0 from 0.0, and a NaN is equal to itself
    if kind in (int, str, bytes):
        if _names_font_file(value):
            raise Unknown("a font file")
        return kind, value
    if kind in (tuple, list, set, frozenset):  # a set in its order, which a function may follow
        return kind, each(value)
    if kind is dict:
        return kind, each(value), each(value.values())
    held = _stored(value)
    if issubclass(kind, enum.Enum):
        others = {name: other for name, other in held.items() if name not in _MEMBER_BOOKKEEPING}
        return kind, held["_name_"], *each([held["_value_"]]), tuple(others), each(others.values())
    if issubclass(kind, tuple) and hasattr(kind, "_fields"):
        return kind, each(tuple.__iter__(value)), tuple(held), each(held.values())
    if dataclasses.is_dataclass(kind) and not issubclass(kind, _HOLDING_MORE):
        return kind, tuple(held), each(held.values())
    if kind.__module__ == "build123d.geometry" and _is_build123d(kind):
        others = {name: other for name, other in held.items() if name not in _KERNEL_ATTRIBUTES}
        return kind, _geometry(value), tuple(others), each(others.values())
    raise Unknown(f"a {kind.__name__}")


def _is_build123d(thing: Any) -> bool:
    """Whether a function or class is the one that build123d defines, and not one that took over its name.

    functools.wraps gives a function the `__module__` of what it wraps, whatever else it does.
    """
    module = sys.modules.get(thing.__module__ or "")
    if module is None or not module.__name__.startswith(_BUILD123D):
        return False
    if isinstance(thing, types.FunctionType):
        return thing.__globals__ is vars(module)
    return vars(module).get(thing.__qualname__) is thing


_MISSING = object()
# Classes whose instances hold something besides their attributes.
_HOLDING_MORE = (dict, float, frozenset, int, list, set, str, tuple)


def _stored(instance: Any) -> dict[str, Any]:
    """Everything an instance holds by name, which may be more than the fields its class declares.

    Read from where it is stored, as a property may do anything when it is asked, such as take the next
    value of an iterator. What its class has for all instances is judged with the class.
    """
    held: dict[str, Any] = {}
    for kind in reversed(type(instance).__mro__):
        for name, slot in vars(kind).items():
            if isinstance(slot, types.MemberDescriptorType):
                try:
                    held[name] = slot.__get__(instance)
                except AttributeError:
                    held[name] = _MISSING
    try:
        return held | object.__getattribute__(instance, "__dict__")
    except AttributeError:
        return held


def _geometry(value: Any) -> tuple[Any, ...]:
    """The numbers in a build123d Vector, Location, Plane, Axis, Color or Matrix."""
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
    if isinstance(value, b3d.Matrix):
        return tuple(float(value.wrapped.Value(row, column)).hex() for row in range(1, 4) for column in range(1, 5))
    raise Unknown(f"a {type(value).__name__}")


@dataclasses.dataclass(frozen=True)
class _Names:
    """The names that a piece of code uses from outside it, each with the attributes that follow it."""

    paths: tuple[tuple[str, ...], ...]
    refused: str = ""


def _names_font_file(constant: Any) -> bool:
    """Whether a value, or one of the constants in a tuple, is the path of a font or names the argument for one."""
    if isinstance(constant, tuple):
        return any(map(_names_font_file, constant))
    return isinstance(constant, str) and (constant == _FONT_ARGUMENT or constant.lower().endswith(_FONT_FILES))


def _refused_name(code: types.CodeType) -> str:
    """What the names and constants of a piece of code say that it uses, if that cannot be judged."""
    if _FONT_ARGUMENT in code.co_names or _names_font_file(code.co_consts):
        return "a font file"
    return "the metadata of a field" if _FIELD_METADATA in (*code.co_names, *code.co_consts) else ""


@functools.lru_cache(maxsize=2048)
def _names_in(code: types.CodeType) -> _Names:
    paths: set[tuple[str, ...]] = set()
    path: tuple[str, ...] = ()
    refused = _refused_name(code)
    freevars = frozenset(code.co_freevars)
    for step in dis.get_instructions(code):
        name = step.argval
        is_attribute = step.opname in ("LOAD_ATTR", "LOAD_METHOD")
        if step.opname in _REFUSED_STEPS:
            refused = f"{step.opname} {name}"
        elif step.opname in ("STORE_DEREF", "DELETE_DEREF") and name in freevars:
            refused = f"{step.opname} {name}"
        elif step.opname in ("STORE_ATTR", "DELETE_ATTR") and path:
            refused = f"{step.opname} {'.'.join((*path, name))}"
        elif is_attribute and name.startswith("__") and name.endswith("__"):
            refused = f"the attribute {name}"
        if is_attribute and path:
            path = (*path, name)
            continue
        if path:
            paths.add(path)
        path = (name,) if step.opname in ("LOAD_GLOBAL", "LOAD_FROM_DICT_OR_GLOBALS") else ()
    if path:
        paths.add(path)
    return _Names(tuple(sorted(paths)), refused)


def forget_code() -> None:
    """Let go of code that was looked at, for when its library changes."""
    _names_in.cache_clear()


class _Walk:
    """One walk through a function's code and all that it leads to."""

    def __init__(self) -> None:
        # The functions, classes and values on the way, always in the same order.
        self.found: list[Any] = []
        self._visited: set[int] = set()
        self._seen: _Seen = {}

    def _is_new(self, thing: Any) -> bool:
        if id(thing) in self._visited:
            return False
        self._visited.add(id(thing))
        if len(self._visited) > _MAX_VISITED:
            raise Unknown("too much code")
        return True

    def value(self, value: Any) -> None:
        """Take in a value that the code can reach: something to call, or something to compare."""
        kind = type(value)
        if kind is types.FunctionType:
            self.function(value)
        elif issubclass(kind, type):
            self.kind(value)
        elif kind in (types.BuiltinFunctionType, operator.attrgetter, operator.itemgetter):
            if value not in _FUNCTIONS:
                raise Unknown(repr(value))
            self.found.append(value)
        else:
            known = len(self._seen)
            self.found.append(fingerprint(value, self._seen))
            # A function may call the methods of whatever the value holds.
            new = itertools.islice(self._seen.values(), known, None)
            for held_kind in dict.fromkeys(type(held) for _, held in new):
                self.kind(held_kind)

    def function(self, function: types.FunctionType) -> None:
        function = getattr(function, STAND_IN, function)
        self.found.append(function)
        if not self._is_new(function) or function in _FUNCTIONS:
            return
        if _is_build123d(function):
            return
        if vars(function):
            raise Unknown("a decorated function, or one that keeps something in its attributes")
        self._defaults(function)
        for cell in function.__closure__ or ():
            try:
                held = cell.cell_contents
            except ValueError:
                raise Unknown("an unset closure variable") from None
            self.value(held)
        self._code(function.__code__, function.__globals__)

    def _defaults(self, function: types.FunctionType) -> None:
        defaults, named_defaults = function.__defaults__ or (), function.__kwdefaults__ or {}
        self.found.append((len(defaults), tuple(named_defaults)))
        for held in (*defaults, *named_defaults.values()):
            if held is not _MADE_BY_FACTORY:
                self.value(held)

    def _code(self, code: types.CodeType, namespace: Mapping[str, Any]) -> None:
        names = _names_in(code)
        if names.refused:
            raise Unknown(names.refused)
        for path in names.paths:
            self._path(path, namespace)
        for constant in code.co_consts:
            if isinstance(constant, types.CodeType):
                self._code(constant, namespace)

    def _path(self, path: tuple[str, ...], namespace: Mapping[str, Any]) -> None:
        """What `math.sin` or `sizes.WALL` is: the attributes of modules are followed, any other are not."""
        self.found.append(path)
        name, *attributes = path
        if name not in namespace:
            if name not in _BUILTINS and getattr(builtins, name, None) not in _FUNCTIONS:
                raise Unknown(name)
            return
        value = namespace[name]
        while isinstance(value, types.ModuleType):
            if not attributes or attributes[0] not in vars(value):
                raise Unknown(f"the module {value.__name__}")
            value = vars(value)[attributes.pop(0)]
        if isinstance(value, types.FunctionType) and attributes:
            raise Unknown(f"attribute {attributes[0]} of {value.__name__}")
        self.value(value)

    def kind(self, kind: type) -> None:
        """Take in a class: the code it has, and the values that its instances share."""
        self.found.append(kind)
        if not self._is_new(kind) or kind in _FUNCTIONS or _is_build123d(kind):
            return
        if kind.__module__ in ("builtins", "enum", "typing"):
            if kind in (enum.Enum, enum.IntEnum, enum.StrEnum, enum.Flag, enum.IntFlag, typing.Generic):
                return
            raise Unknown(repr(kind))
        if type(kind) not in (type, abc.ABCMeta, enum.EnumType):
            raise Unknown("a class with a metaclass of its own")
        for base in kind.__bases__:
            self.kind(base)
        is_enum = issubclass(kind, enum.Enum)
        if is_enum:
            for member in kind.__members__.values():
                self.value(member)
        for name, value in vars(kind).items():
            if name in _CLASS_BOOKKEEPING or isinstance(
                value, (types.MemberDescriptorType, types.GetSetDescriptorType)
            ):
                continue
            if is_enum and (name in kind.__members__ or _is_from_enum(kind, name)):
                continue
            if name in _DATACLASS_METHODS and _is_generated(value):
                if name == "__init__":
                    self._defaults(value)
                continue
            if name == "__post_init__" and hasattr(value, "_after_binding"):
                if value._after_binding is not None:
                    self.value(value._after_binding)
                continue
            if name == "__setattr__" and getattr(value, "__module__", None) == "slidercad.bindings":
                continue
            if hasattr(kind, "_fields") and _is_from_named_tuple(value):
                continue
            self.found.append(name)
            self._class_attribute(value)
        if dataclasses.is_dataclass(kind):
            for field in dataclasses.fields(kind):
                if field.default_factory is not dataclasses.MISSING:
                    self.found.append(field.name)
                    self._factory(field.default_factory)

    def _class_attribute(self, value: Any) -> None:
        if isinstance(value, property):
            for accessor in filter(None, (value.fget, value.fset, value.fdel)):
                self.value(accessor)
        elif isinstance(value, (staticmethod, classmethod)):
            self.value(value.__func__)
        else:
            self.value(value)

    def _factory(self, factory: Any) -> None:
        """What makes a field's default. That of a group() or param_list() reads presets.json and
        variables.json, which WorkerState watches, and holds the class or the values that it uses."""
        if getattr(factory, "__module__", None) != "slidercad.params":
            self.value(factory)
            return
        for cell in factory.__closure__ or ():
            try:
                held = cell.cell_contents
            except ValueError:
                raise Unknown("an unset closure variable") from None
            self.value(held)


def _is_from_enum(kind: type[enum.Enum], name: str) -> bool:
    """Whether the enum module put this attribute there: its bookkeeping, or a method of its own classes."""
    if name in _ENUM_BOOKKEEPING:
        return True
    held = getattr(kind, name, None)
    return any(held is getattr(base, name, _MISSING) for base in kind.__mro__ if base.__module__ == "enum")


def _is_from_named_tuple(value: Any) -> bool:
    """Whether collections.namedtuple made this attribute: one for a field, or a method of its own."""
    if isinstance(value, _NamedTupleField):
        return True
    function = value.__func__ if isinstance(value, (classmethod, staticmethod)) else value
    if not isinstance(function, types.FunctionType):
        return False
    defined_in = function.__globals__.get("__name__") or ""
    return function.__globals__ is vars(collections) or defined_in.startswith("namedtuple_")


def _is_generated(method: Any) -> bool:
    """Whether @dataclass wrote this method, of a name that it writes."""
    if not isinstance(method, types.FunctionType):
        return False
    method = inspect.unwrap(method)  # __repr__ is wrapped, to print something that contains itself
    return method.__globals__.get("__name__") == "dataclasses" or method.__code__.co_filename == "<string>"
