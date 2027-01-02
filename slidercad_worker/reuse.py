"""Reusing the shapes of components whose inputs did not change between builds.

Most of a build is often spent on parts an edit does not touch: the extrusion a plate mounts on, the lug
of a hook. A file that says `__role__ = "component"` promises that its `create` makes a part from its
arguments. So once a model is imported, that `create` is replaced by a stand-in, under whatever name a
module of the library has it. While a model builds, a stand-in answers a call it has seen before with a
copy of the shape it returned then. No other function is replaced.

That is an optimization only, and any doubt means that `create` simply runs:

- All that decides the result has to be known and the same as before (see purity).
- It is called outside any builder or `Locations`, which would otherwise take in what it makes.
- What it returned is one or more solids or compounds that a copy reproduces in full.
- No code of the model names `Select`. A copy lacks build123d's record of how the shape was made, which
  `Select.NEW` and `Select.LAST` need.

A call that runs `create` gets the very shape it returned, and only the copy is kept. A model never runs
twice for one build.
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
from dataclasses import dataclass
from typing import Any

from slidercad._shapes import is_namedtuple

from . import discovery, meshes, purity

# Quicker components are not worth a copy.
MIN_BUILD_MS = 15.0
MAX_ENTRIES = 256
MAX_BYTES = 96 * 1024 * 1024
# How much larger a shape is in memory than written out, roughly.
_MEMORY_FACTOR = 5
# After this many calls that were too quick, or returned no shape, a component is only timed.
_PATIENCE = 3


@dataclass
class _Component:
    """The `create` of a component that has a stand-in."""

    create: Callable[..., Any]
    not_worthwhile: int = 0
    refused: bool = False


@dataclass
class _Entry:
    result: Any
    size: int


class ComponentCache:
    """The shapes that components returned, least recently used out first, and the stand-ins that use them."""

    def __init__(self, enabled: bool = True, meshes_cache: meshes.MeshCache | None = None) -> None:
        self.enabled = enabled
        self.bytes = 0
        # Of the build under way, or the last one: components answered from here, and built.
        self.reused = 0
        self.built = 0
        self._entries: OrderedDict[Any, _Entry] = OrderedDict()
        self._building = False
        self._answers = True
        self._meshes = meshes_cache

    def __len__(self) -> int:
        return len(self._entries)

    def clear(self) -> None:
        purity.forget_code()
        self._entries.clear()
        self.bytes = 0

    @contextmanager
    def building(self, allowed: bool) -> Iterator[None]:
        """Reuse shapes while this is open, if `allowed`."""
        before = self._building
        self._building = self.enabled and allowed
        try:
            yield
        finally:
            self._building = before

    @contextmanager
    def refreshing(self, active: bool = True) -> Iterator[None]:
        """Build every component anew while this is open, if `active`. What they return is kept as always."""
        before = self._answers
        self._answers = not active
        try:
            yield
        finally:
            self._answers = before

    def reset_counts(self) -> None:
        self.reused = self.built = 0

    def install(
        self,
        components: Iterable[types.ModuleType],
        into: Iterable[types.ModuleType] | None = None,
    ) -> None:
        """Put a stand-in for the `create` of each component among `components` wherever `into` refer to it."""
        components = list(components)
        targets = list(components if into is None else into)
        stand_ins: dict[int, Any] = {}
        for module in components:
            if vars(module).get("__role__") != "component":
                continue
            func = vars(module).get(discovery.ENTRYPOINT)
            if not isinstance(func, types.FunctionType):
                continue
            original = getattr(func, purity.STAND_IN, None)
            if original is not None:
                if isinstance(original, types.FunctionType) and original.__module__ == module.__name__:
                    stand_ins[id(original)] = func
            elif func.__module__ == module.__name__:
                stand_ins[id(func)] = self._stand_in(func)
        if not stand_ins:
            return
        for module in targets:
            for name, value in list(vars(module).items()):
                if id(value) in stand_ins:
                    setattr(module, name, stand_ins[id(value)])

    def _stand_in(self, create: types.FunctionType) -> Any:
        component = _Component(create)

        @functools.wraps(create)
        def reusing(*args: Any, **kwargs: Any) -> Any:
            if not self._building or component.refused or _in_builder():
                return create(*args, **kwargs)
            return self._call(component, args, kwargs)

        setattr(reusing, purity.STAND_IN, create)
        return reusing

    def _call(self, component: _Component, args: tuple[Any, ...], kwargs: dict[str, Any]) -> Any:
        """The component's result. Runs it at most once, and lets nothing fail that it would not fail itself."""
        worthwhile = component.not_worthwhile < _PATIENCE
        key = _key(component, args, kwargs) if worthwhile else None
        kept = self._copy_of(key) if key is not None and self._answers else None
        if kept is not None:
            self.reused += 1
            return kept

        started = time.perf_counter()
        result = component.create(*args, **kwargs)
        if (time.perf_counter() - started) * 1000.0 < MIN_BUILD_MS or not _is_reusable(result):
            component.not_worthwhile += 1
            return result
        component.not_worthwhile = 0
        self.built += 1
        if key is not None:
            if _key(component, args, kwargs) == key:
                self._keep(key, result)
            else:
                component.refused = True  # it changed its arguments, or something it reads
        return result

    def _copy_of(self, key: Any) -> Any:
        entry = self._entries.get(key)
        if entry is None:
            return None
        self._entries.move_to_end(key)
        return _copied(entry.result)

    def _keep(self, key: Any, result: Any) -> None:
        kept = _copied(result)
        if kept is None:
            return
        try:
            kept_shapes = _shapes(kept)
            size = sum(shape_size(shape) for shape in kept_shapes) + _key_size(key)
            if size > MAX_BYTES:
                return
            if self._meshes is not None:
                for orig_leaf, kept_leaf in zip(_leaf_shapes(result), _leaf_shapes(kept), strict=True):
                    if (
                        getattr(orig_leaf, "wrapped", None) is not None
                        and getattr(kept_leaf, "wrapped", None) is not None
                    ):
                        orig_key = meshes.shape_key(meshes.unplaced(orig_leaf.wrapped))
                        kept_key = meshes.shape_key(meshes.unplaced(kept_leaf.wrapped))
                        self._meshes.alias_key(orig_key, kept_key)
        except Exception:
            return
        if key in self._entries:
            self.bytes -= self._entries.pop(key).size
        self._entries[key] = _Entry(kept, size)
        self.bytes += size
        while len(self._entries) > MAX_ENTRIES or self.bytes > MAX_BYTES:
            _, evicted = self._entries.popitem(last=False)
            self.bytes -= evicted.size


def _key(component: _Component, args: tuple[Any, ...], kwargs: dict[str, Any]) -> Any:
    """What a call's result is kept under, or None when it cannot be reused."""
    try:
        key = component.create, purity.depends_on(component.create, args, kwargs)
        hash(key)
        return key
    except Exception:  # not only Unknown: whatever a model holds must never fail its build here
        return None


def _copied(result: Any) -> Any:
    """A copy that shares nothing with `result`, or None when it cannot be copied in full."""
    try:
        copied = copy.deepcopy(result)
        return copied if _looks_like(copied, result) else None
    except Exception:
        return None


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


def _leaf_shapes(result: Any) -> list[Any]:
    """Leaf solids/compounds as tessellation meshes them (recursing into labeled children)."""
    leaves: list[Any] = []
    for shape in _shapes(result):
        children = getattr(shape, "children", None)
        if children:
            leaves.extend(_leaf_shapes(list(children)))
        else:
            leaves.append(shape)
    return leaves


def _is_reusable(result: Any) -> bool:
    """Whether `result` is one or more separate solids or compounds, alone or in plain containers."""
    try:
        if not _is_plain_container(result):
            return False
        shapes = _shapes(result)
        if not shapes or not all(map(_is_free_shape, shapes)):
            return False
        return len(shapes) == 1 or not _share_faces(shapes)
    except Exception:
        return False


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


def shape_size(shape: Any) -> int:
    """Roughly how many bytes a build123d or kernel shape takes in memory."""
    return len(meshes.written_out(getattr(shape, "wrapped", shape))) * _MEMORY_FACTOR


def _key_size(key: Any) -> int:
    """Roughly how many bytes a key takes, which is a lot for a long list. The code in it is there anyway."""
    if isinstance(key, tuple):
        return sys.getsizeof(key) + sum(map(_key_size, key))
    return sys.getsizeof(key) if isinstance(key, (bytes, float, int, str)) else 0
