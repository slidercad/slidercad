"""Reusing the shapes of components whose inputs did not change between builds.

Most of a build is often spent on parts an edit does not touch: the extrusion a plate mounts on, the lug
of a hook. A model calls ordinary functions for those, so after a model is imported the module-level
functions of its library are replaced by stand-ins, in every module that refers to one. While a model
builds, a stand-in answers a call it has seen before with a copy of the shape it returned then.

It does so only when that cannot change the result:

- The function's code shows that nothing but its arguments and plain constants decides what it returns
  (see purity), and the arguments are plain values, compared by what they hold.
- It is called outside any builder or `Locations`, which would otherwise take in what it makes.
- What it returned is one or more solids or compounds that a copy reproduces in full.

Any other call goes straight through. A copy shares nothing with the shape that is kept, so a model may
move, relabel or cut what it gets. A copy does lack build123d's record of how the shape was made, which
`Select.NEW` and `Select.LAST` need: `WorkerState` builds a model again without reuse when a build that
reused something fails.
"""

from __future__ import annotations

import copy
import functools
import sys
import time
import types
from collections import OrderedDict
from collections.abc import Callable, Iterable, Iterator
from contextlib import contextmanager
from dataclasses import dataclass, field
from typing import Any

from slidercad._shapes import is_namedtuple

from . import meshes, purity

# Quicker functions are not worth a copy.
MIN_BUILD_MS = 15.0
MAX_ENTRIES = 256
MAX_BYTES = 96 * 1024 * 1024
# How much larger a shape is in memory than written out, roughly.
_MEMORY_FACTOR = 5
# After this many calls that were too quick, or returned no shape, a function is only timed.
_PATIENCE = 3


@dataclass
class _Component:
    """A library function that has a stand-in."""

    function: Callable[..., Any]
    # What it depends on, by the classes among its arguments; None when that cannot be told.
    reads: dict[frozenset[type], purity.Reads | None] = field(default_factory=dict)
    not_worthwhile: int = 0
    refused: bool = False


@dataclass
class _Entry:
    result: Any
    size: int


class ComponentCache:
    """The shapes that library functions returned, least recently used out first, and the stand-ins that use them."""

    def __init__(self, enabled: bool = True) -> None:
        self.enabled = enabled
        self.bytes = 0
        # Of the build under way, or the last one: components answered from here, and built.
        self.reused = 0
        self.built = 0
        self._entries: OrderedDict[Any, _Entry] = OrderedDict()
        self._building = False

    def __len__(self) -> int:
        return len(self._entries)

    def clear(self) -> None:
        self._entries.clear()
        self.bytes = 0

    @contextmanager
    def building(self) -> Iterator[None]:
        """Reuse shapes while this is open."""
        before = self._building
        self._building = self.enabled
        try:
            yield
        finally:
            self._building = before

    def reset_counts(self) -> None:
        self.reused = self.built = 0

    def install(self, modules: Iterable[types.ModuleType], leave: Iterable[Any] = ()) -> None:
        """Put stand-ins for the functions that `modules` define wherever `modules` refer to them.

        That includes a function imported under another name. Functions in `leave` are not replaced: a
        model's own entrypoints, whose results are kept whole.
        """
        modules = list(modules)
        names = {module.__name__ for module in modules}
        left = {id(function) for function in leave}
        stand_ins: dict[int, Any] = {}
        for module in modules:
            for name, value in list(vars(module).items()):
                if (
                    isinstance(value, types.FunctionType)
                    and value.__module__ in names
                    and id(value) not in left
                    and not hasattr(value, purity.STAND_IN)
                    and not hasattr(value, "__slidercad_layout__")
                ):
                    if id(value) not in stand_ins:
                        stand_ins[id(value)] = self._stand_in(value)
                    setattr(module, name, stand_ins[id(value)])

    def _stand_in(self, function: types.FunctionType) -> Any:
        component = _Component(function)

        @functools.wraps(function)
        def reusing(*args: Any, **kwargs: Any) -> Any:
            if not self._building or component.refused or _in_builder():
                return function(*args, **kwargs)
            return self._call(component, args, kwargs)

        setattr(reusing, purity.STAND_IN, function)
        return reusing

    def _call(self, component: _Component, args: tuple[Any, ...], kwargs: dict[str, Any]) -> Any:
        if component.not_worthwhile >= _PATIENCE:
            started = time.perf_counter()
            result = component.function(*args, **kwargs)
            if (time.perf_counter() - started) * 1000.0 >= MIN_BUILD_MS and _is_reusable(result):
                component.not_worthwhile = 0
            return result

        key = self._key(component, args, kwargs)
        entry = self._entries.get(key) if key is not None else None
        if entry is not None:
            self._entries.move_to_end(key)
            self.reused += 1
            return copy.deepcopy(entry.result)

        started = time.perf_counter()
        result = component.function(*args, **kwargs)
        if (time.perf_counter() - started) * 1000.0 < MIN_BUILD_MS or not _is_reusable(result):
            component.not_worthwhile += 1
            return result
        component.not_worthwhile = 0
        self.built += 1
        if key is None:
            return result
        if self._key(component, args, kwargs) != key:
            component.refused = True  # it changed its arguments, or something it reads
            return result
        kept = copy.deepcopy(result)
        if not _looks_like(kept, result):
            component.refused = True
            return result
        self._keep(key, kept)
        # A copy here too, so that a component is the same down to the last byte whether or not it was reused.
        return copy.deepcopy(kept)

    def _key(self, component: _Component, args: tuple[Any, ...], kwargs: dict[str, Any]) -> Any:
        """What a call's result is kept under, or None when it cannot be reused."""
        try:
            given = purity.fingerprint((args, kwargs))
            classes = frozenset(purity.classes_in((args, kwargs)))
            reads = component.reads.get(classes)
            if classes not in component.reads or (reads is not None and not reads.unchanged()):
                reads = component.reads[classes] = purity.reads_of(component.function, *classes)
            if reads is None:
                return None
            return component.function, given, reads.fingerprint()
        except purity.Unknown:
            return None

    def _keep(self, key: Any, result: Any) -> None:
        size = sum(_size(shape) for shape in _shapes(result))
        if size > MAX_BYTES:
            return
        self._entries[key] = _Entry(result, size)
        self.bytes += size
        while len(self._entries) > MAX_ENTRIES or self.bytes > MAX_BYTES:
            _, evicted = self._entries.popitem(last=False)
            self.bytes -= evicted.size


def _in_builder() -> bool:
    """Whether a build123d builder or `Locations` is open, or that cannot be told."""
    common = sys.modules.get("build123d.build_common")
    if common is None:
        return True
    scope = getattr(common, "_build_scope", None)
    if scope is not None:
        return scope.get() is not None
    # Before build123d 0.14, each kind of context had a variable of its own.
    kinds = [getattr(common, name, None) for name in ("Builder", "LocationList", "WorkplaneList")]
    variables = [getattr(kind, "_current", None) for kind in kinds]
    return any(variable is None or variable.get(None) is not None for variable in variables)


def _shapes(result: Any) -> list[Any]:
    if isinstance(result, dict):
        return [shape for item in result.values() for shape in _shapes(item)]
    if isinstance(result, (list, tuple)):
        return [shape for item in result for shape in _shapes(item)]
    return [result]


def _is_reusable(result: Any) -> bool:
    """Whether `result` is one or more separate solids or compounds, alone or in plain containers."""
    if not _is_plain_container(result):
        return False
    shapes = _shapes(result)
    if not shapes or not all(map(_is_free_shape, shapes)):
        return False
    return len(shapes) == 1 or not _share_faces(shapes)


def _is_plain_container(value: Any) -> bool:
    if isinstance(value, dict):
        return type(value) is dict and all(map(_is_plain_container, value.values()))
    if isinstance(value, (list, tuple)):
        return (type(value) in (list, tuple) or is_namedtuple(value)) and all(map(_is_plain_container, value))
    return True


def _is_free_shape(value: Any) -> bool:
    """A build123d solid or compound that belongs to no assembly and is joined to nothing."""
    import build123d as b3d

    return (
        isinstance(value, (b3d.Compound, b3d.Solid))
        and type(value).__module__.partition(".")[0] == "build123d"
        and value.wrapped is not None
        and getattr(value, "parent", None) is None
        and getattr(value, "topo_parent", None) is None
        and all(joint.connected_to is None for joint in getattr(value, "joints", {}).values())
    )


def _share_faces(shapes: list[Any]) -> bool:
    """Whether two of `shapes` have a face in common, which copies of them would not."""
    from OCP.TopLoc import TopLoc_Location

    seen: dict[int, list[tuple[int, Any]]] = {}
    for index, shape in enumerate(shapes):
        for face in shape.faces():
            bare = face.wrapped.Located(TopLoc_Location())
            known = seen.setdefault(hash(bare), [])
            if any(owner != index and bare.IsPartner(other) for owner, other in known):
                return True
            known.append((index, bare))
    return False


def _looks_like(copied: Any, original: Any) -> bool:
    """Whether a copy has the names, colours, children and joints of the original, which older build123d may drop."""
    pairs = list(zip(_shapes(copied), _shapes(original), strict=True))
    while pairs:
        one, other = pairs.pop()
        if type(one) is not type(other) or one.label != other.label or set(vars(one)) != set(vars(other)):
            return False
        if (one.color is None) != (other.color is None) or (one.color and tuple(one.color) != tuple(other.color)):
            return False
        if set(getattr(one, "joints", ())) != set(getattr(other, "joints", ())):
            return False
        if len(one.children) != len(other.children):
            return False
        pairs.extend(zip(one.children, other.children, strict=True))
    return True


def _size(shape: Any) -> int:
    return len(meshes.written_out(shape.wrapped)) * _MEMORY_FACTOR
