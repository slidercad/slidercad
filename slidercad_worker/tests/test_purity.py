"""Which component functions may be reused, judged from their code and values. Needs no build123d."""

from __future__ import annotations

import importlib
import sys
import types
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker import imported_code, purity


@pytest.fixture
def library(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Any:
    """Imports source as a module of a library."""
    monkeypatch.setattr(sys, "path", [*sys.path, str(tmp_path)])
    monkeypatch.setattr(sys, "dont_write_bytecode", True)
    added: list[str] = []

    def load(source: str, name: str = "library_part") -> types.ModuleType:
        (tmp_path / f"{name}.py").write_text(source, encoding="utf-8")
        added.append(name)
        importlib.invalidate_caches()
        return importlib.import_module(name)

    yield load
    for name in added:
        sys.modules.pop(name, None)


SAFE = {
    "arguments": "def make(a, b=2.0): return a * b",
    "a constant": "SIZE = 3.0\ndef make(): return SIZE",
    "a table": "SIZES = {'m3': (3.0, [1, 2])}\ndef make(key): return SIZES[key]",
    "a helper": "def twice(a): return a * 2\ndef make(a): return twice(a)",
    "a comprehension": "def make(n): return [abs(i) for i in range(n)]",
    "a closure over a number": "def outer():\n    n = 3\n    return lambda: n\nmake = outer()",
    "maths": "import math\ndef make(a): return math.sin(getattr(a, 'x', 0))",
    "a class of its own": "from dataclasses import dataclass, field\n@dataclass\nclass Size:\n    w: float = 1\n"
    "    all: list = field(default_factory=list)\n    @property\n    def half(self): return self.w / 2\n"
    "def make(): return Size().half",
    "a call of itself": "def make(n): return 1 if n < 1 else make(n - 1)",
    "bytes": "MARK = b'x'\ndef make(a): return bytes(MARK)",
    "a list in a closure": "def outer():\n    seen = [1, 2]\n    return lambda: len(seen)\nmake = outer()",
}

UNSAFE = {
    "the clock": "import time\ndef make(): return time.time()",
    "datetime now": "from datetime import datetime\nnow = datetime.now\ndef make(): return now()",
    "a random number": "import random\ndef make(): return random.random()",
    "random randint": "import random\ndef make(): return random.randint(1, 5)",
    "random uniform": "import random\ndef make(): return random.uniform(1.0, 5.0)",
    "random getrandbits": "import random\ndef make(): return random.getrandbits(8)",
    "numpy's random numbers": "import numpy as np\ndef make(): return np.random.rand()",
    "numpy default_rng": "from numpy.random import default_rng\ndef make(): return default_rng()",
    "a file": "def make(path): return open(path).read()",
    "a path": "from pathlib import Path\ndef make(path): return Path(path).read_text()",
    "an import inside": "def make():\n    import os\n    return os.environ",
    "a local build123d import": "def make(path):\n    import build123d as b\n    return b.import_step(path)",
    "a counter": "COUNT = 0\ndef make():\n    global COUNT\n    COUNT += 1\n    return COUNT",
    "a counter in a closure": "def outer():\n    n = 0\n    def make():\n        nonlocal n\n        n += 1\n"
    "        return n\n    return make\nmake = outer()",
    "a counter on a function": "def make():\n    make.count = getattr(make, 'count', 0) + 1\n    return make.count",
    "a decorated function": "from functools import lru_cache\n@lru_cache\ndef once(a): return a\n"
    "def make(a): return once(a)",
    "a partial": "from functools import partial\ndef add(a, b): return a + b\n"
    "add_one = partial(add, 1)\ndef make(x): return add_one(x)",
    "a bound method": "class Counter:\n    def value(self): return 1\n"
    "bound = Counter().value\ndef make(): return bound()",
    "an iterator": "import itertools\nIDS = itertools.count()\ndef make(): return next(IDS)",
    "an unknown object": "class Box: pass\nBOX = Box()\ndef make(): return BOX.size",
    "printing": "def make(a):\n    print(a)\n    return a",
    "a file through a helper": "def read(path): return open(path).read()\ndef make(path): return read(path)",
    "a file through a method": "class Reader:\n    def read(self): return open('x').read()\n"
    "def make(): return Reader().read()",
    "a missing name": "def make(): return nothing_called_this",
    "a hash that reads a file": "class Key:\n    def __hash__(self): return int(open('x').read())\n"
    "def make(): return list({Key(), Key()})",
    "a class with a metaclass": "class Meta(type):\n    @property\n    def size(cls): return open('x').read()\n"
    "class Sized(metaclass=Meta): pass\ndef make(): return Sized.size",
    "made up code": "def make(a): return eval(a)",
    "an imported shape": "from build123d import import_step\ndef make(path): return import_step(path)",
}


@pytest.mark.parametrize("source", SAFE.values(), ids=SAFE.keys())
def test_what_may_be_reused(source: str, library: Any) -> None:
    key = purity.depends_on(library(source).make, (1,), {})
    assert hash(key) is not None


@pytest.mark.parametrize("source", UNSAFE.values(), ids=UNSAFE.keys())
def test_what_may_not(source: str, library: Any) -> None:
    for package in ("numpy", "build123d"):
        if package in source:
            pytest.importorskip(package)
    with pytest.raises(purity.Unknown):
        purity.depends_on(library(source).make, (1,), {})


def test_a_changed_constant_or_helper_is_noticed(library: Any) -> None:
    module = library("SIZES = [1, 2]\ndef twice(a): return a * 2\ndef make(): return twice(SIZES[0])")
    before = purity.depends_on(module.make, (), {})

    module.SIZES.append(3)
    after_list = purity.depends_on(module.make, (), {})
    assert after_list != before

    module.twice = lambda a: a
    after_helper = purity.depends_on(module.make, (), {})
    assert after_helper != after_list


def test_mutable_defaults_closures_tuples_and_class_attrs_change_the_key(library: Any) -> None:
    module = library(
        "from dataclasses import dataclass\n"
        "@dataclass\nclass Settings:\n    width: float = 5.0\n"
        "config = Settings()\n"
        "TUPLE_HOLDER = ([1],)\n"
        "class Spec:\n    scale = 2.0\n"
        "def from_default(settings=config): return settings.width\n"
        "def make_closure():\n    held = Settings(width=3.0)\n    return held, (lambda: held.width)\n"
        "closed_obj, from_closure = make_closure()\n"
        "def from_tuple(): return TUPLE_HOLDER[0][0]\n"
        "def from_class(): return Spec.scale\n"
    )

    k_default = purity.depends_on(module.from_default, (), {})
    module.config.width = 9.0
    assert purity.depends_on(module.from_default, (), {}) != k_default

    k_closure = purity.depends_on(module.from_closure, (), {})
    module.closed_obj.width = 7.0
    assert purity.depends_on(module.from_closure, (), {}) != k_closure

    k_tuple = purity.depends_on(module.from_tuple, (), {})
    module.TUPLE_HOLDER[0].append(2)
    assert purity.depends_on(module.from_tuple, (), {}) != k_tuple

    k_class = purity.depends_on(module.from_class, (), {})
    module.Spec.scale = 4.0
    assert purity.depends_on(module.from_class, (), {}) != k_class


@pytest.mark.parametrize(
    "holder",
    [
        "class Size(enum.Enum):\n    M3 = 1\nHELD = Size.M3",
        "class Pair(NamedTuple):\n    a: int = 1\nclass Named(Pair): pass\nHELD = Named()",
        "class Base:\n    __slots__ = ('width',)\n@dataclass\nclass Slotted(Base):\n    __slots__ = ()\nHELD = Slotted()",
        "@dataclass\nclass Plain:\n    a: int = 1\nHELD = Plain()",
    ],
    ids=["an enum member", "a named tuple", "a slot", "a dataclass"],
)
def test_what_a_value_holds_besides_its_fields_changes_the_key(holder: str, library: Any) -> None:
    module = library(
        f"import enum\nfrom dataclasses import dataclass\nfrom typing import NamedTuple\n{holder}\nHELD.width = 5.0\n"
        "def from_global(): return HELD.width\ndef from_argument(held): return held.width\n"
    )
    calls = [(module.from_global, ()), (module.from_argument, (module.HELD,))]
    before = [purity.depends_on(function, args, {}) for function, args in calls]
    module.HELD.width = 9.0
    after = [purity.depends_on(function, args, {}) for function, args in calls]
    assert all(one != other for one, other in zip(before, after, strict=True))


def test_what_the_members_of_an_enum_hold_changes_the_key(library: Any) -> None:
    module = library(
        "import enum\nclass Size(enum.Enum):\n    M3 = 3\n    M4 = 4\n    def __init__(self, across): self.across = across\n"
        "def from_class(): return Size.M4.across\n"
    )
    before = purity.depends_on(module.from_class, (), {})
    assert purity.depends_on(module.from_class, (), {}) == before
    module.Size.M4.across = 9
    after = purity.depends_on(module.from_class, (), {})
    assert after != before
    module.Size.M4._across_ = 9
    assert purity.depends_on(module.from_class, (), {}) != after


ENUM_CODE = {
    "a private method": "class Size(enum.Enum):\n    M3 = 3.0\n    def _bore(self): return self.value + read()\n"
    "def make(size=Size.M3): return size._bore()",
    "a method of a flag": "class Size(enum.Flag):\n    M3 = 1\n    def __str__(self): return str(read())\n"
    "def make(size=Size.M3): return str(size)",
    "__init__": "class Size(enum.Enum):\n    M3 = 3.0\n    def __init__(self, across): self.across = across + read()\n"
    "def make(): return Size.M3.across",
    "_missing_": "class Size(enum.Enum):\n    M3 = 3.0\n    @classmethod\n    def _missing_(cls, value):\n"
    "        read()\n        return cls.M3\ndef make(): return Size(4)",
    "__new__": "class Size(enum.Enum):\n    def __new__(cls, value):\n        member = object.__new__(cls)\n"
    "        member._value_ = value + read()\n        return member\n    M3 = 3.0\ndef make(): return Size.M3.value",
    "the value of a member": "@dataclass(frozen=True)\nclass Screw:\n    across: float\n"
    "    def bore(self): return self.across + read()\nclass Size(enum.Enum):\n    M3 = Screw(3.0)\n"
    "def make(): return Size.M3.value.bore()",
}
ENUM_SOURCE = "import enum\nfrom dataclasses import dataclass\n"


# Not __new__, which has to call another __new__ and so is refused whatever it reads.
@pytest.mark.parametrize("name", [name for name in ENUM_CODE if name != "__new__"])
def test_a_global_that_the_code_of_an_enum_reads_changes_the_key(name: str, library: Any) -> None:
    module = library(f"{ENUM_SOURCE}GAP = 0.0\ndef read(): return GAP\n{ENUM_CODE[name]}")
    before = purity.depends_on(module.make, (), {})
    assert purity.depends_on(module.make, (), {}) == before
    module.GAP = 1.0
    assert purity.depends_on(module.make, (), {}) != before


@pytest.mark.parametrize("source", ENUM_CODE.values(), ids=ENUM_CODE.keys())
def test_code_of_an_enum_that_reads_a_file_is_refused(source: str, library: Any, tmp_path: Path) -> None:
    (tmp_path / "gap").write_text("1", encoding="utf-8")
    path = str(tmp_path / "gap")
    module = library(f"{ENUM_SOURCE}def read(): return float(open({path!r}).read())\n{source}")
    with pytest.raises(purity.Unknown):
        purity.depends_on(module.make, (), {})


def test_a_member_passed_in_is_judged_by_the_class_of_its_value(library: Any) -> None:
    module = library(
        f"{ENUM_SOURCE}GAP = 0.0\ndef read(): return GAP\n{ENUM_CODE['the value of a member']}\n"
        "def bore(size): return size.value.bore()\n"
    )
    before = purity.depends_on(module.bore, (module.Size.M3,), {})
    module.GAP = 1.0
    assert purity.depends_on(module.bore, (module.Size.M3,), {}) != before


@pytest.mark.parametrize(
    "size",
    [
        "class Size(enum.Enum):\n    A = 1\n    B = 2",
        "class Size(enum.IntEnum):\n    A = 1\n    B = 2",
        "class Size(enum.StrEnum):\n    A = enum.auto()\n    B = 'b'",
        "class Size(enum.Flag):\n    A = enum.auto()\n    B = enum.auto()",
        "class Size(enum.IntFlag):\n    A = 1\n    B = 2",
        "class Size(float, enum.Enum):\n    A = 1.5\n    B = 2.5",
        "class Size(enum.Enum):\n    A = [1]\n    B = [2]\n    def _first(self): return self.value[0]",
        "@dataclass(frozen=True)\nclass Screw:\n    across: float\nclass Size(Screw, enum.Enum):\n    A = 1.5\n    B = 2.5",
    ],
    ids=["Enum", "IntEnum", "StrEnum", "Flag", "IntFlag", "of floats", "with a method", "of dataclasses"],
)
def test_plain_enums_may_be_reused(size: str, library: Any) -> None:
    module = library(f"{ENUM_SOURCE}{size}\ndef make(size): return size is Size.A or size in Size\n")
    before = purity.depends_on(module.make, (module.Size.A,), {})
    if issubclass(module.Size, module.enum.Flag):
        assert ~module.Size.A is module.Size.B  # which a flag remembers
    assert purity.depends_on(module.make, (module.Size.A,), {}) == before
    assert purity.depends_on(module.make, (module.Size.B,), {}) != before


def test_a_helper_module_is_followed_by_the_names_used(library: Any) -> None:
    helper = library("import time\nWALL = 2.0\ndef now(): return time.time()", "library_helper")
    user = library(
        "import library_helper\ndef good(): return library_helper.WALL\ndef bad(): return library_helper.now()"
    )
    before = purity.depends_on(user.good, (), {})
    helper.WALL = 3.0
    assert purity.depends_on(user.good, (), {}) != before
    with pytest.raises(purity.Unknown):
        purity.depends_on(user.bad, (), {})


def test_a_stand_in_is_judged_by_the_function_behind_it(library: Any) -> None:
    module = library("import time\ndef now(): return time.time()\ndef size(): return 1\n")
    for name, safe in (("size", True), ("now", False)):

        def stand_in() -> Any:
            return time_of_the_worker()  # noqa: F821  what the stand-in itself does does not count

        setattr(stand_in, purity.STAND_IN, getattr(module, name))
        if safe:
            assert purity.depends_on(stand_in, (), {}) is not None
        else:
            with pytest.raises(purity.Unknown):
                purity.depends_on(stand_in, (), {})


def test_module_with_none_file_and_none_module_attr_are_handled() -> None:
    mod = types.ModuleType("ephemeral_mod")
    mod.__file__ = None

    def make(x: int) -> int:
        return x + 1

    make.__module__ = None  # type: ignore[assignment]
    assert purity.depends_on(make, (2,), {}) is not None
    with pytest.raises(imported_code.CannotTell):
        imported_code.inspect_modules(mod, lambda _: True)


def test_inspect_modules_finds_local_imports_and_history_references(library: Any) -> None:
    helper = library("VALUE = 3\n", "local_dep")
    caller = library(
        "def build():\n    import local_dep\n    return local_dep.VALUE\n",
        "local_caller",
    )
    inspected = imported_code.inspect_modules(caller, lambda m: m in (caller, helper))
    assert inspected.modules == [caller, helper]
    assert inspected.uses_history is False

    with_history = library(
        "def build(p):\n    return p.edges(Select.NEW)\n",
        "history_caller",
    )
    assert imported_code.inspect_modules(with_history, lambda m: m is with_history).uses_history is True


def test_fingerprints_differ_with_the_value_and_its_type(library: Any) -> None:
    module = library(
        "from dataclasses import dataclass\nfrom enum import Enum\n"
        "class Side(Enum):\n    A = 1\n    B = 1.0\n    C = 2\n"
        "@dataclass\nclass Size:\n    w: float\n"
        "@dataclass\nclass Other:\n    w: float\n"
    )
    values = [1, 1.0, True, "1", None, 0.0, -0.0, (1,), [1], {1}, {"a": 1}, {"a": 1.0}, module.Side.A, module.Side.C]
    values += [module.Size(1.0), module.Size(2.0), module.Other(1.0)]
    assert len({purity.fingerprint(value) for value in values}) == len(values)
    assert purity.fingerprint(float("nan")) == purity.fingerprint(float("nan"))

    size = module.Size(1.0)
    before = purity.fingerprint(size)
    size.extra = 3
    assert purity.fingerprint(size) != before


def test_one_object_given_twice_is_not_two_equal_ones(library: Any) -> None:
    module = library("SIZES = [1, 2]\ndef same(a, b): return a is b\ndef is_table(a): return a is SIZES")
    one, equal = [3.0], [3.0]
    twice, apart = (purity.depends_on(module.same, (one, other), {}) for other in (one, equal))
    assert twice != apart
    assert twice == purity.depends_on(module.same, (equal, equal), {})
    table, copied = (purity.depends_on(module.is_table, (sizes,), {}) for sizes in (module.SIZES, [1, 2]))
    assert table != copied
    one, equal = float("3.5"), float("3.5")
    twice, apart = (purity.depends_on(module.same, (one, other), {}) for other in (one, equal))
    assert twice != apart


def test_an_attribute_or_default_under_another_name_changes_the_key(library: Any) -> None:
    module = library(
        "class Settings:\n    width = 5\n"
        "def read(): return getattr(Settings, 'width', 10)\n"
        "def take(*, a=1, b=2): return a\n"
    )
    before = [purity.depends_on(function, (), {}) for function in (module.read, module.take)]
    del module.Settings.width
    module.Settings.height = 5
    module.take.__kwdefaults__ = {"b": 1, "a": 2}
    after = [purity.depends_on(function, (), {}) for function in (module.read, module.take)]
    assert all(one != other for one, other in zip(before, after, strict=True))


@pytest.mark.cad
def test_text_may_be_reused_but_not_with_a_font_from_a_file(library: Any) -> None:
    pytest.importorskip("build123d")
    module = library(
        "from build123d import Compound, Text\nFONT = 'fonts/Own.TTF'\n"
        "def named(text, font='Arial'): return Text(text, 5, font)\n"
        "def by_keyword(path): return Compound.make_text('a', 5, font_path=path)\n"
        "def by_position(): return Text('a', 5, 'Own', 'fonts/own.otf')\n"
        "def from_global(): return Text('a', 5, 'Own', FONT)\n"
        "def from_options(options): return Text('a', 5, **options)\n"
    )
    purity.depends_on(module.named, ("a",), {})
    refused = [(module.by_keyword, (None,)), (module.by_position, ()), (module.from_global, ())]
    refused += [(module.from_options, ({"font_path": "own"},)), (module.named, ("a", "own.ttf"))]
    for function, args in refused:
        with pytest.raises(purity.Unknown, match="a font file"):
            purity.depends_on(function, args, {})


_PAIR = "from typing import NamedTuple\nclass Pair(NamedTuple):\n    w: float = 1\nclass Own(Pair):\n"
_READS_SIZES = {
    "a field that a subclass of a named tuple makes up": _PAIR
    + "    @property\n    def w(self): return SIZES['w']\ndef make(): return Own().w",
    "a method that it replaces": _PAIR
    + "    def _asdict(self): return dict(SIZES)\ndef make(): return Own()._asdict()['w']",
    "how it is made": _PAIR
    + "    def __new__(cls): return tuple.__new__(cls, (SIZES['w'],))\ndef make(): return Own()[0]",
    "a class that says it is another module's": "class Own:\n    __module__ = 'build123d.objects_part'\n"
    "    def size(self): return SIZES['w']\ndef make(): return Own().size()",
    "a function that says it is another module's": "def size(): return SIZES['w']\n"
    "size.__module__ = 'build123d.operations_generic'\ndef make(): return size()",
    "the metadata of a field": "from dataclasses import dataclass, field, fields\n@dataclass\nclass Size:\n"
    "    w: float = field(default=1, metadata=SIZES)\ndef make(): return fields(Size)[0].metadata['w']",
}


@pytest.mark.parametrize("source", _READS_SIZES.values(), ids=_READS_SIZES.keys())
def test_code_that_may_be_overlooked_is_noticed_or_refused(source: str, library: Any) -> None:
    module = library(f"SIZES = {{'w': 1}}\n{source}")
    assert module.make() == 1

    def key() -> Any:
        try:
            return purity.depends_on(module.make, (), {})
        except purity.Unknown:
            return object()  # like no other

    before = key()
    module.SIZES["w"] = 2
    assert module.make() == 2
    assert key() != before


def test_a_changed_default_of_a_dataclass_is_noticed(library: Any) -> None:
    module = library(
        "from dataclasses import dataclass, field\n@dataclass(slots=True)\nclass Size:\n    w: float = 1\n"
        "    all: list = field(default_factory=list)\ndef make(): return Size().w"
    )
    before = purity.depends_on(module.make, (), {})
    module.Size.__init__.__defaults__ = (2, *module.Size.__init__.__defaults__[1:])
    assert module.make() == 2
    assert purity.depends_on(module.make, (), {}) != before


@pytest.mark.cad
def test_a_wrapper_of_a_build123d_function_is_not_taken_for_it(library: Any) -> None:
    pytest.importorskip("build123d")
    module = library(
        "import functools\nfrom build123d import fillet\nSIZES = {'w': 1}\n"
        "@functools.wraps(fillet)\ndef softened(*edges): return fillet(*edges, SIZES['w'])\n"
        "def plain(edges): return fillet(edges, 1)\ndef wrapped(edges): return softened(edges)\n"
    )
    purity.depends_on(module.plain, (1,), {})
    with pytest.raises(purity.Unknown, match="decorated"):
        purity.depends_on(module.wrapped, (1,), {})


@pytest.mark.cad
def test_what_a_build123d_value_has_besides_its_geometry_changes_the_key() -> None:
    b3d = pytest.importorskip("build123d")
    for make, name in (
        (lambda: b3d.Vector(1, 2, 3), "vector_index"),
        (lambda: b3d.Location((1, 2, 3)), "location_index"),
        (lambda: b3d.Plane((1, 2, 3)), "label"),
        (lambda: b3d.Axis((0, 0, 1), (1, 0, 0)), "label"),
        (lambda: b3d.Color(1, 0, 0), "label"),
    ):
        plain, same, other = make(), make(), make()
        setattr(other, name, 7)
        assert purity.fingerprint(plain) == purity.fingerprint(same) != purity.fingerprint(other)


def test_looking_at_a_value_runs_none_of_its_code(library: Any) -> None:
    module = library(
        "from dataclasses import dataclass\nfrom typing import NamedTuple\nASKED = []\n"
        "@dataclass\nclass Asked:\n    width: float\n"
        "Asked.width = property(lambda self: ASKED.append(1), lambda self, value: None)\n"
        "@dataclass\nclass Watched:\n    width: float\n"
        "    def __getattribute__(self, name):\n        ASKED.append(name)\n"
        "        return object.__getattribute__(self, name)\n"
        "class Pair(NamedTuple):\n    a: int = 1\n"
        "class Followed(Pair):\n    def __iter__(self):\n        ASKED.append(1)\n        return iter(())\n"
    )
    for value in (module.Asked(1.0), module.Watched(1.0), module.Followed(1)):
        module.ASKED.clear()
        purity.fingerprint(value)
        assert module.ASKED == []


def test_code_that_was_looked_at_is_let_go(library: Any) -> None:
    purity.depends_on(library("def make(a): return a").make, (1,), {})
    assert purity._names_in.cache_info().currsize > 0
    purity.forget_code()
    assert purity._names_in.cache_info().currsize == 0


def test_what_has_no_fingerprint() -> None:
    endless: list[Any] = []
    endless.append(endless)
    for value in (object(), lambda: 1, [object()], endless):
        with pytest.raises(purity.Unknown):
            purity.fingerprint(value)


@pytest.mark.cad
def test_fingerprints_of_places_and_colours() -> None:
    b3d = pytest.importorskip("build123d")
    values = [
        b3d.Pos(1, 2, 3), b3d.Pos(1, 2, 4), b3d.Rot(0, 0, 30), b3d.Plane.XY, b3d.Plane.XZ, b3d.Axis.X, b3d.Axis.Y,
        b3d.Vector(1, 2, 3), b3d.Color(1, 0, 0), b3d.Color(1, 0, 0, 0.5), b3d.Align.MIN, b3d.Align.MAX,
    ]  # fmt: skip
    assert len({purity.fingerprint(value) for value in values}) == len(values)
    assert purity.fingerprint(b3d.Pos(1, 2, 3)) == purity.fingerprint(b3d.Pos(1, 2, 3))
    with pytest.raises(purity.Unknown):
        purity.fingerprint(b3d.Box(1, 1, 1))


def test_depends_on_distinguishes_callable_class_and_arity_changes(library: Any) -> None:
    module = library(
        """
op = min
def f1(): return 1
def f2(): return 2
class A:
    val = 1
class B:
    val = 2
def choose(fn, *rest):
    return fn(1, 2) + f1() + f2() + A.val + B.val + len(rest)
def use_global():
    return op(1, 2)
"""
    )
    assert purity.depends_on(module.choose, (min,), {}) != purity.depends_on(module.choose, (max,), {})
    assert purity.depends_on(module.choose, (module.f1,), {}) != purity.depends_on(module.choose, (module.f2,), {})
    assert purity.depends_on(module.choose, (module.A,), {}) != purity.depends_on(module.choose, (module.B,), {})
    assert purity.depends_on(module.choose, (min,), {}) != purity.depends_on(module.choose, (min, min), {})

    before = purity.depends_on(module.use_global, (), {})
    module.op = max
    assert purity.depends_on(module.use_global, (), {}) != before
