"""`slidercad-cli doc`: what the installed build123d or slidercad says about one of its names."""

from __future__ import annotations

import difflib
import enum
import functools
import importlib.metadata
import inspect
import json
import re
import sys
import textwrap
import typing
from collections.abc import Callable, Iterable, Sequence
from types import ModuleType
from typing import Any, NamedTuple

import slidercad
from slidercad._typing import safe_signature

from . import workspace

_PACKAGES = ("slidercad", "build123d")
_TEXT_MEMBER_LIMIT = 40
_TEXT_WIDTH = 100
# What Python puts before the names in an evaluated annotation: `build123d.topology.one_d.Edge`.
_QUALIFIER = re.compile(r"\b(?:build123d|slidercad|collections|typing)(?:\.[a-z_]\w*)*\.(?=\w)")
# How a name imported only for type checkers prints: `ForwardRef('Part', owner=<function split at 0x7f...>)`.
_FORWARD_REF = re.compile(r"""ForwardRef\((['"])(?P<name>.*?)\1(?:, \w+=.*?)?\)(?=[\s,|\]]|$)""")


class _Symbol(NamedTuple):
    """A name that was found, with what holds it (None for a package itself)."""

    path: str
    value: Any
    container: Any


class _Source:
    """Stands in for a value in a signature, so that it prints as the given text."""

    def __init__(self, text: str) -> None:
        self._text = text

    def __repr__(self) -> str:
        return self._text


def _is_package_module(value: Any) -> bool:
    return inspect.ismodule(value) and value.__name__.partition(".")[0] in _PACKAGES


def _is_from_stdlib(value: Any) -> bool:
    module = getattr(value, "__module__", None)
    return isinstance(module, str) and module.partition(".")[0] in sys.stdlib_module_names


def _parse(symbol: str) -> list[str]:
    segments = symbol.split(".")
    if not all(segment.isidentifier() for segment in segments):
        raise workspace.SetupError(f"{symbol!r} is not a name to look up; give one such as Box, Part.split or param")
    if any(segment.startswith("_") for segment in segments):
        raise workspace.SetupError(f"{symbol!r} is private; only public names can be looked up")
    return segments


def _import_build123d() -> ModuleType | None:
    """build123d, or None when it is not installed."""
    try:
        import build123d
    except ImportError as exc:
        if isinstance(exc, ModuleNotFoundError) and exc.name in (None, "build123d"):
            return None
        raise workspace.SetupError(f"build123d is installed but cannot be imported: {exc}") from exc
    return build123d


def _lookup(container: Any, name: str) -> Any:
    """The attribute as it is stored, without running a property, a descriptor or `__getattr__`."""
    if inspect.isclass(container) and issubclass(container, enum.Enum) and name in container.__members__:
        return container.__members__[name]
    value = inspect.getattr_static(container, name)
    if inspect.ismodule(value) and not _is_package_module(value):
        raise AttributeError(name)
    return value


def _class_member_names(cls: type) -> list[str]:
    """Public names, the class's own first, then each base's.

    The metaclass comes last: it holds constants such as `Plane.XY`, which `dir()` leaves out.
    """
    holders = [*cls.__mro__, *(meta for meta in type(cls).__mro__ if not _is_from_stdlib(meta))]
    names = (name for holder in holders for name in vars(holder) if not name.startswith("_"))
    return list(dict.fromkeys(names))


def _public_names(container: Any) -> list[str]:
    if inspect.isclass(container):
        if issubclass(container, enum.Enum):
            return list(container.__members__)
        return _class_member_names(container)
    if not inspect.ismodule(container):
        return _class_member_names(type(container))
    exported = vars(container).get("__all__")
    if exported is not None:
        return [name for name in exported if not name.startswith("_")]
    return [
        name
        for name, value in vars(container).items()
        if not name.startswith("_")
        and not _is_from_stdlib(value)
        and (not inspect.ismodule(value) or _is_package_module(value))
    ]


def _did_you_mean(name: str, candidates: Iterable[str], prefix: str = "") -> str:
    matches = difflib.get_close_matches(name, list(candidates))
    return f". Did you mean {', '.join(prefix + match for match in matches)}?" if matches else ""


def _walk(package: ModuleType, segments: Sequence[str]) -> _Symbol:
    found = _Symbol(package.__name__, package, None)
    for name in segments:
        try:
            value = _lookup(found.value, name)
        except AttributeError:
            hint = _did_you_mean(name, _public_names(found.value), f"{found.path}.")
            raise workspace.SetupError(f"{found.path} has no {name!r}{hint}") from None
        found = _Symbol(f"{found.path}.{name}", value, found.value)
    return found


def _resolve(symbol: str) -> tuple[ModuleType, _Symbol]:
    segments = _parse(symbol)
    head, rest = segments[0], segments[1:]
    if head == "slidercad":
        return slidercad, _walk(slidercad, rest)
    slidercad_names = _public_names(slidercad)
    if head in slidercad_names:
        return slidercad, _walk(slidercad, segments)

    build123d = _import_build123d()
    if head == "build123d":
        if build123d is None:
            raise workspace.SetupError(f"cannot look up {symbol!r}: build123d is not installed in {sys.executable}")
        return build123d, _walk(build123d, rest)
    if build123d is None:
        raise workspace.SetupError(
            f"{head!r} is not in slidercad, and build123d is not installed in {sys.executable}"
            f"{_did_you_mean(head, slidercad_names)}"
        )
    try:
        _lookup(build123d, head)
    except AttributeError:
        hint = _did_you_mean(head, [*slidercad_names, *_public_names(build123d)])
        raise workspace.SetupError(f"{head!r} is not in slidercad or build123d{hint}") from None
    return build123d, _walk(build123d, segments)


def _package_version(package: ModuleType) -> str:
    if package is slidercad:
        return slidercad.__version__
    try:
        return importlib.metadata.version(package.__name__)
    except importlib.metadata.PackageNotFoundError:
        return str(getattr(package, "__version__", ""))


def _kind(symbol: _Symbol) -> str:
    value = symbol.value
    if inspect.ismodule(value):
        return "module"
    if inspect.isclass(value):
        return "enum" if issubclass(value, enum.Enum) else "class"
    if isinstance(value, functools.cached_property) or inspect.isdatadescriptor(value):
        return "property"
    if inspect.isroutine(value) or isinstance(value, (classmethod, staticmethod)):
        return "function" if inspect.ismodule(symbol.container) else "method"
    return "value"


def _annotation_source(annotation: Any) -> str:
    """An annotation as its author wrote it: `Edge | None`, without quotes or module names."""
    text = annotation if isinstance(annotation, str) else inspect.formatannotation(annotation)
    return _QUALIFIER.sub("", _FORWARD_REF.sub(r"\g<name>", text))


def _default_source(value: Any) -> str:
    """A default as code: `Mode.ADD`, where build123d's own repr is `<Mode.ADD>`."""
    if isinstance(value, enum.Enum):
        return f"{type(value).__name__}.{value.name}"
    if type(value) is tuple:
        items = ", ".join(map(_default_source, value))
        return f"({items},)" if len(value) == 1 else f"({items})"
    text = repr(value)
    # An object with no repr of its own, such as a marker for "not given", would print its address.
    return "..." if " at 0x" in text else text


def _signature(function: Callable[..., Any], *, drop_first: bool = False, returns: bool = True) -> str | None:
    """The signature as source code, or None when Python cannot tell it."""
    try:
        signature = safe_signature(function)
    except (TypeError, ValueError):
        return None
    parameters = list(signature.parameters.values())
    if drop_first and parameters and parameters[0].kind is not inspect.Parameter.VAR_POSITIONAL:
        del parameters[0]
    shown = []
    for parameter in parameters:
        if parameter.annotation is not inspect.Parameter.empty:
            parameter = parameter.replace(annotation=_Source(_annotation_source(parameter.annotation)))
        if parameter.default is not inspect.Parameter.empty:
            parameter = parameter.replace(default=_Source(_default_source(parameter.default)))
        shown.append(parameter)
    result = signature.return_annotation if returns else inspect.Signature.empty
    if result is not inspect.Signature.empty:
        result = _Source(_annotation_source(result))
    return str(signature.replace(parameters=shown, return_annotation=result))


def _signatures(symbol: _Symbol, kind: str) -> tuple[str | None, list[str]]:
    """The signature, and those of any `@overload`s."""
    value = symbol.value
    describe: Callable[[Callable[..., Any]], str | None] = _signature
    if kind == "class":
        if not inspect.isfunction(value.__init__):
            return _signature(value), []
        # Not the class's own signature: build123d's metaclass makes that `(*args, **kwargs)`.
        function = value.__init__
        describe = functools.partial(_signature, drop_first=True, returns=False)
    elif kind in ("function", "method"):
        function = getattr(value, "__func__", value)
        if isinstance(value, classmethod):
            describe = functools.partial(_signature, drop_first=True)
    else:
        return None, []
    try:
        overloads = typing.get_overloads(function)
    except (AttributeError, TypeError):  # a function written in C
        overloads = []
    return describe(function), [text for overload in overloads if (text := describe(overload))]


def _class_docstring(cls: type) -> str:
    """The nearest docstring on the class, its `__init__` or a base, but not what Python says of its own bases."""
    for base in cls.__mro__:
        if _is_from_stdlib(base):
            continue
        own = vars(base)
        doc = own.get("__doc__") or (own["__init__"].__doc__ if "__init__" in own else None)
        if isinstance(doc, str):
            return inspect.cleandoc(doc)
    return ""


def _docstring(symbol: _Symbol, kind: str) -> str:
    if kind in ("class", "enum"):
        return _class_docstring(symbol.value)
    if kind == "value":  # its docstring would be that of its type
        return ""
    return inspect.getdoc(getattr(symbol.value, "__func__", symbol.value)) or ""


def _defining_module(symbol: _Symbol, kind: str) -> str:
    value = symbol.value
    if kind == "module":
        return value.__name__
    if kind == "property":
        value = getattr(value, "fget", None) or getattr(value, "func", None)
    module = None if kind == "value" else getattr(value, "__module__", None)
    if isinstance(module, str):
        return module
    container = symbol.container
    return container.__name__ if inspect.ismodule(container) else getattr(container, "__module__", "")


def describe(symbol: str) -> dict[str, Any]:
    """Look a name up in slidercad and build123d, without calling anything it finds."""
    package, found = _resolve(symbol)
    kind = _kind(found)
    signature, overloads = _signatures(found, kind)
    payload: dict[str, Any] = {
        "version": 1,
        "symbol": found.path,
        "package": package.__name__,
        "package_version": _package_version(package),
        "kind": kind,
        "signature": signature,
        "docstring": _docstring(found, kind),
        "module": _defining_module(found, kind),
    }
    if overloads:
        payload["overloads"] = overloads
    if kind in ("class", "enum", "module"):
        payload["members"] = _public_names(found.value)
    if kind == "value":
        payload["value"] = _QUALIFIER.sub("", _default_source(found.value))
    return payload


def _format_members(payload: dict[str, Any]) -> str:
    members = payload["members"]
    shown = members if payload["kind"] == "enum" else members[:_TEXT_MEMBER_LIMIT]
    text = f"Members: {', '.join(shown)}"
    if len(shown) < len(members):
        text += f", and {len(members) - len(shown)} more (--json lists them all)"
    return textwrap.fill(text, _TEXT_WIDTH, subsequent_indent="  ", break_long_words=False, break_on_hyphens=False)


def format_text(payload: dict[str, Any]) -> str:
    package = f"{payload['package']} {payload['package_version']}".rstrip()
    about = payload["kind"]
    if payload["module"] != payload["symbol"]:
        about += f" in {payload['module']}"
    blocks = [f"{payload['symbol']} ({package})\n{about}"]

    name = payload["symbol"].rpartition(".")[2]
    if payload["signature"] is not None:
        blocks.append(f"{name}{payload['signature']}")
    if overloads := payload.get("overloads"):
        blocks.append("\n".join(["Overloads:", *(f"  {name}{overload}" for overload in overloads)]))
    if "value" in payload:
        blocks.append(f"{name} = {payload['value']}")
    if payload["docstring"]:
        blocks.append(payload["docstring"])
    if payload.get("members"):
        blocks.append(_format_members(payload))
    return "\n\n".join(blocks)


def run(args: Any) -> int:
    """CLI entrypoint for `slidercad-cli doc`."""
    with workspace.model_output_to_stderr():
        payload = describe(args.symbol)
    print(json.dumps(payload, indent=2, ensure_ascii=False) if args.json else format_text(payload))
    return 0
