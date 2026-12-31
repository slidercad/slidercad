"""Which functions may be reused, judged from their code alone. Needs no build123d."""

from __future__ import annotations

import importlib
import sys
import types
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker import purity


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
    "a cached helper": "from functools import lru_cache\n@lru_cache\ndef once(a): return a\ndef make(a): return once(a)",
    "a call of itself": "def make(n): return 1 if n < 1 else make(n - 1)",
}

UNSAFE = {
    "the clock": "import time\ndef make(): return time.time()",
    "a random number": "import random\ndef make(): return random.random()",
    "numpy's random numbers": "import numpy as np\ndef make(): return np.random.rand()",
    "a file": "def make(path): return open(path).read()",
    "a path": "from pathlib import Path\ndef make(path): return Path(path).read_text()",
    "an import inside": "def make():\n    import os\n    return os.environ",
    "a counter": "COUNT = 0\ndef make():\n    global COUNT\n    COUNT += 1\n    return COUNT",
    "a counter in a closure": "def outer():\n    n = 0\n    def make():\n        nonlocal n\n        n += 1\n"
    "        return n\n    return make\nmake = outer()",
    "a counter on a function": "def make():\n    make.count = getattr(make, 'count', 0) + 1\n    return make.count",
    "a list in a closure": "def outer():\n    seen = []\n    return lambda: seen.append(1) or len(seen)\nmake = outer()",
    "an iterator": "import itertools\nIDS = itertools.count()\ndef make(): return next(IDS)",
    "an unknown object": "class Box: pass\nBOX = Box()\ndef make(): return BOX.size",
    "printing": "def make(a):\n    print(a)\n    return a",
    "a file through a helper": "def read(path): return open(path).read()\ndef make(path): return read(path)",
    "a file through a method": "class Reader:\n    def read(self): return open('x').read()\ndef make(): return Reader().read()",
    "a missing name": "def make(): return nothing_called_this",
    "made up code": "def make(a): return eval(a)",
    "an imported shape": "from build123d import import_step\ndef make(path): return import_step(path)",
}


@pytest.mark.parametrize("source", SAFE.values(), ids=SAFE.keys())
def test_what_may_be_reused(source: str, library: Any) -> None:
    assert purity.reads_of(library(source).make) is not None


@pytest.mark.parametrize("source", UNSAFE.values(), ids=UNSAFE.keys())
def test_what_may_not(source: str, library: Any) -> None:
    for package in ("numpy", "build123d"):
        if package in source:
            pytest.importorskip(package)
    assert purity.reads_of(library(source).make) is None


def test_a_changed_constant_or_helper_is_noticed(library: Any) -> None:
    module = library("SIZES = [1, 2]\ndef twice(a): return a * 2\ndef make(): return twice(SIZES[0])")
    reads = purity.reads_of(module.make)
    assert reads is not None
    before = reads.fingerprint()

    module.SIZES.append(3)
    assert reads.unchanged() and reads.fingerprint() != before
    module.twice = lambda a: a
    assert not reads.unchanged()


def test_a_helper_module_is_followed_by_the_names_used(library: Any) -> None:
    helper = library("import time\nWALL = 2.0\ndef now(): return time.time()", "library_helper")
    user = library(
        "import library_helper\ndef good(): return library_helper.WALL\ndef bad(): return library_helper.now()"
    )
    reads = purity.reads_of(user.good)
    assert reads is not None
    before = reads.fingerprint()
    helper.WALL = 3.0
    assert reads.fingerprint() != before
    assert purity.reads_of(user.bad) is None


def test_a_stand_in_is_judged_by_the_function_behind_it(library: Any) -> None:
    module = library("import time\ndef now(): return time.time()\ndef size(): return 1\n")
    for name, safe in (("size", True), ("now", False)):

        def stand_in() -> Any:
            return time_of_the_worker()  # noqa: F821  what the stand-in itself does does not count

        setattr(stand_in, purity.STAND_IN, getattr(module, name))
        assert (purity.reads_of(stand_in) is not None) == safe


def test_fingerprints_differ_with_the_value_and_its_type(library: Any) -> None:
    module = library(
        "from dataclasses import dataclass\nfrom enum import Enum\nfrom functools import cached_property\n"
        "class Side(Enum):\n    A = 1\n    B = 1.0\n    C = 2\n"
        "@dataclass\nclass Size:\n    w: float\n    @cached_property\n    def half(self): return self.w / 2\n"
        "@dataclass\nclass Other:\n    w: float\n"
    )
    values = [1, 1.0, True, "1", None, 0.0, -0.0, (1,), [1], {1}, {"a": 1}, {"a": 1.0}, module.Side.A, module.Side.C]
    values += [module.Size(1.0), module.Size(2.0), module.Other(1.0)]
    assert len({purity.fingerprint(value) for value in values}) == len(values)
    assert purity.fingerprint(float("nan")) == purity.fingerprint(float("nan"))

    size = module.Size(1.0)
    before = purity.fingerprint(size)
    assert size.half == 0.5 and purity.fingerprint(size) == before  # what it cached itself is no change
    size.extra = 3
    assert purity.fingerprint(size) != before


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
