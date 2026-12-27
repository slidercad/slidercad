"""`doc` looks names up in slidercad and build123d, and nowhere else, without running any of them."""

from __future__ import annotations

import enum
import functools
import json
import math
import sys
from types import ModuleType
from typing import Any, overload

import pytest
import slidercad

from slidercad_cli import doc
from slidercad_cli.__main__ import main as cli_main

_REQUIRED_KEYS = {
    "version",
    "symbol",
    "package",
    "package_version",
    "kind",
    "signature",
    "docstring",
    "module",
}


class _WrappingMeta(type):
    """Hides every `__init__` behind `(*args, **kwargs)`, as build123d's own metaclass does."""

    def __call__(cls, *args: Any, **kwargs: Any) -> Any:
        return super().__call__(*args, **kwargs)

    @property
    def UNIT(cls) -> Any:
        """The unit box."""
        raise AssertionError("doc ran a property")


class _Mode(enum.Enum):
    ADD = 1
    SUBTRACT = 2


class _Box(metaclass=_WrappingMeta):
    def __init__(self, length: float, *, mode: _Mode = _Mode.ADD, marker: object = object()) -> None:
        """Make a box."""
        raise AssertionError("doc made an instance")

    @property
    def volume(self) -> float:
        """How much it holds."""
        raise AssertionError("doc ran a property")

    @functools.cached_property
    def area(self) -> float:
        """How much covers it."""
        raise AssertionError("doc ran a property")

    @classmethod
    def cube(cls, size: float) -> _Box:
        """A box with equal sides."""
        raise AssertionError("doc called a method")

    def split(self, keep: str = "top") -> _Box:
        """Cut it in two."""
        raise AssertionError("doc called a method")


class _Vector:
    @overload
    def __init__(self, x: float, y: float) -> None: ...
    @overload
    def __init__(self, other: _Vector) -> None: ...
    def __init__(self, *args: Any, **kwargs: Any) -> None:
        raise AssertionError("doc made an instance")


class _Points(list):  # type: ignore[type-arg]
    pass


@pytest.fixture
def fake_build123d(monkeypatch: pytest.MonkeyPatch) -> ModuleType:
    module = ModuleType("build123d")
    topology = ModuleType("build123d.topology")
    contents = {"Box": _Box, "Vector": _Vector, "Mode": _Mode, "Points": _Points, "MM": 1}
    for name, value in {**contents, "topology": topology, "sys": sys, "math": math}.items():
        setattr(module, name, value)
    module.__all__ = list(contents)  # type: ignore[attr-defined]
    topology.Box = _Box  # type: ignore[attr-defined]
    monkeypatch.setitem(sys.modules, "build123d", module)
    return module


@pytest.fixture
def no_build123d(monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setitem(sys.modules, "build123d", None)  # makes the import raise ModuleNotFoundError


def _doc_json(capsys: pytest.CaptureFixture[str], symbol: str) -> dict[str, Any]:
    assert cli_main(["doc", symbol, "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    assert payload.keys() >= _REQUIRED_KEYS
    assert payload["version"] == 1
    return payload


def _doc_text(capsys: pytest.CaptureFixture[str], symbol: str) -> str:
    assert cli_main(["doc", symbol]) == 0
    return capsys.readouterr().out


def _doc_error(capsys: pytest.CaptureFixture[str], symbol: str) -> str:
    assert cli_main(["doc", symbol]) == 2
    captured = capsys.readouterr()
    assert captured.out == ""
    assert captured.err.startswith("error: ")
    return captured.err


@pytest.mark.parametrize(
    ("symbol", "qualified", "kind", "module"),
    [
        ("param", "slidercad.param", "function", "slidercad.params"),
        ("group", "slidercad.group", "function", "slidercad.params"),
        ("slidercad.param", "slidercad.param", "function", "slidercad.params"),
        ("slidercad.params.param", "slidercad.params.param", "function", "slidercad.params"),
        ("slidercad", "slidercad", "module", "slidercad"),
        ("ExportFormat", "slidercad.ExportFormat", "value", "slidercad"),
    ],
)
def test_slidercad_names_need_no_build123d(
    no_build123d: None, capsys: pytest.CaptureFixture[str], symbol: str, qualified: str, kind: str, module: str
) -> None:
    payload = _doc_json(capsys, symbol)
    assert (payload["symbol"], payload["kind"], payload["module"]) == (qualified, kind, module)
    assert (payload["package"], payload["package_version"]) == ("slidercad", slidercad.__version__)
    assert (payload["signature"] is not None) == (kind == "function")

    text = _doc_text(capsys, symbol)
    assert text.startswith(f"{qualified} (slidercad {slidercad.__version__})\n{kind}")
    assert payload["docstring"] in text


def test_a_signature_reads_as_source(capsys: pytest.CaptureFixture[str]) -> None:
    signature = _doc_json(capsys, "param")["signature"]
    assert signature.startswith("(default: Any = ..., *, label: str | None = None")
    assert " at 0x" not in signature
    assert "param(default: Any" in _doc_text(capsys, "param")


def test_a_package_lists_its_public_names(capsys: pytest.CaptureFixture[str]) -> None:
    members = _doc_json(capsys, "slidercad")["members"]
    assert "param" in members
    assert "__version__" not in members
    assert "Members: " in _doc_text(capsys, "slidercad")


def test_a_value_shows_what_it_is_and_not_the_docstring_of_its_type(
    fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str]
) -> None:
    payload = _doc_json(capsys, "MM")
    assert (payload["value"], payload["docstring"], payload["module"]) == ("1", "", "build123d")
    assert "Literal['stl'" in _doc_json(capsys, "ExportFormat")["value"]


def test_a_class_shows_its_real_init(fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str]) -> None:
    payload = _doc_json(capsys, "Box")
    assert payload["symbol"] == "build123d.Box"
    assert payload["kind"] == "class"
    assert payload["signature"] == "(length: float, *, mode: _Mode = _Mode.ADD, marker: object = ...)"
    assert payload["docstring"] == "Make a box."
    assert payload["members"] == ["volume", "area", "cube", "split", "UNIT"]
    assert "overloads" not in payload


@pytest.mark.parametrize(
    ("symbol", "kind", "signature", "docstring"),
    [
        ("Box.volume", "property", None, "How much it holds."),
        ("Box.area", "property", None, "How much covers it."),
        ("Box.UNIT", "property", None, "The unit box."),
        ("Box.split", "method", "(self, keep: str = 'top') -> _Box", "Cut it in two."),
        ("Box.cube", "method", "(size: float) -> _Box", "A box with equal sides."),
        ("build123d.topology.Box.split", "method", "(self, keep: str = 'top') -> _Box", "Cut it in two."),
    ],
)
def test_attributes_of_a_class(
    fake_build123d: ModuleType,
    capsys: pytest.CaptureFixture[str],
    symbol: str,
    kind: str,
    signature: str | None,
    docstring: str,
) -> None:
    payload = _doc_json(capsys, symbol)
    assert payload["symbol"] == f"build123d.{symbol.removeprefix('build123d.')}"
    assert (payload["kind"], payload["signature"], payload["docstring"]) == (kind, signature, docstring)
    assert payload["module"] == __name__


def test_overloads_are_shown(fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str]) -> None:
    payload = _doc_json(capsys, "Vector")
    assert payload["signature"] == "(*args: Any, **kwargs: Any)"
    assert payload["overloads"] == ["(x: float, y: float)", "(other: _Vector)"]
    assert "\n  Vector(x: float, y: float)\n" in _doc_text(capsys, "Vector")


def test_an_enum_shows_its_members(fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str]) -> None:
    payload = _doc_json(capsys, "Mode")
    assert (payload["kind"], payload["signature"], payload["docstring"]) == ("enum", None, "")
    assert payload["members"] == ["ADD", "SUBTRACT"]
    assert "Members: ADD, SUBTRACT" in _doc_text(capsys, "Mode")
    assert _doc_json(capsys, "Mode.ADD")["value"] == "_Mode.ADD"


def test_a_class_without_a_docstring_does_not_show_pythons(
    fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str]
) -> None:
    assert _doc_json(capsys, "Points")["docstring"] == ""


def test_long_member_lists_are_cut_in_text_only(
    fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str], monkeypatch: pytest.MonkeyPatch
) -> None:
    names = [f"name_{i}" for i in range(100)]
    monkeypatch.setattr(fake_build123d, "__all__", names)
    assert _doc_json(capsys, "build123d")["members"] == names
    text = _doc_text(capsys, "build123d")
    assert "name_39" in text and "name_40" not in text
    assert "60 more" in text


@pytest.mark.parametrize(
    "symbol",
    [
        "",
        "  ",
        ".Box",
        "Box.",
        "Box..split",
        "Box()",
        "Box split",
        "Box;split",
        "__import__('os')",
        "_private",
        "param.__globals__",
        "slidercad.__builtins__",
        "Box.__subclasses__",
        "os",
        "sys.path",
        "slidercad.os",
        "slidercad.runner.sys",
        "slidercad.runner.os.path",
        "build123d.sys",
        "build123d.math.sqrt",
        "math",
    ],
)
def test_nothing_outside_the_two_packages_can_be_reached(
    fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str], symbol: str
) -> None:
    _doc_error(capsys, symbol)


@pytest.mark.parametrize(
    ("symbol", "suggestion"),
    [
        ("parma", "param"),
        ("Bax", "Box"),
        ("slidercad.parma", "slidercad.param"),
        ("Box.splitt", "build123d.Box.split"),
        ("Box.UNITS", "build123d.Box.UNIT"),
        ("Mode.SUBTRACTS", "build123d.Mode.SUBTRACT"),
    ],
)
def test_a_misspelt_name_gets_a_suggestion(
    fake_build123d: ModuleType, capsys: pytest.CaptureFixture[str], symbol: str, suggestion: str
) -> None:
    hint = _doc_error(capsys, symbol).partition("Did you mean ")[2]
    assert suggestion in hint.strip().rstrip("?").split(", ")


def test_without_build123d_only_slidercad_is_known(no_build123d: None, capsys: pytest.CaptureFixture[str]) -> None:
    unqualified = _doc_error(capsys, "Box")
    assert "'Box' is not in slidercad" in unqualified
    assert "build123d is not installed" in unqualified
    assert "build123d is not installed" in _doc_error(capsys, "build123d.Box")
    assert "Did you mean param?" in _doc_error(capsys, "parma")
    assert cli_main(["doc", "param"]) == 0


def test_a_build123d_that_cannot_be_imported_says_why(
    capsys: pytest.CaptureFixture[str], monkeypatch: pytest.MonkeyPatch, tmp_path: Any
) -> None:
    (tmp_path / "build123d.py").write_text("import a_missing_dependency\n", encoding="utf-8")
    monkeypatch.delitem(sys.modules, "build123d", raising=False)
    monkeypatch.syspath_prepend(tmp_path)
    err = _doc_error(capsys, "Box")
    assert "cannot be imported" in err and "a_missing_dependency" in err


@pytest.mark.cad
@pytest.mark.parametrize("symbol", ["Box", "build123d.Box"])
def test_real_box(capsys: pytest.CaptureFixture[str], symbol: str) -> None:
    payload = _doc_json(capsys, symbol)
    assert (payload["symbol"], payload["package"], payload["kind"]) == ("build123d.Box", "build123d", "class")
    assert payload["package_version"]
    assert payload["module"] == "build123d.objects_part"
    assert payload["docstring"]
    assert payload["signature"].startswith("(length: float, width: float, height: float, ")
    assert "mode: Mode = Mode.ADD" in payload["signature"]
    assert "*args" not in payload["signature"]

    text = _doc_text(capsys, symbol)
    assert text.startswith(f"build123d.Box (build123d {payload['package_version']})\n")
    assert "Box(length: float, width: float, height: float, " in text


@pytest.mark.cad
@pytest.mark.parametrize(
    ("symbol", "kind", "in_signature"),
    [
        ("Part.split", "method", "keep: Keep"),
        ("fillet", "function", "radius: float"),
        ("BuildPart", "class", "mode: Mode = Mode.ADD"),
        ("Vector.add", "method", "vec: VectorLike"),
    ],
)
def test_real_signatures(capsys: pytest.CaptureFixture[str], symbol: str, kind: str, in_signature: str) -> None:
    payload = _doc_json(capsys, symbol)
    assert (payload["symbol"], payload["kind"]) == (f"build123d.{symbol}", kind)
    assert in_signature in payload["signature"]
    assert "build123d." not in payload["signature"]
    assert payload["docstring"]


@pytest.mark.cad
def test_real_overloads_enums_and_metaclass_constants(capsys: pytest.CaptureFixture[str]) -> None:
    assert "(X: float, Y: float, Z: float)" in _doc_json(capsys, "Vector")["overloads"]

    mode = _doc_json(capsys, "Mode")
    assert (mode["kind"], mode["signature"]) == ("enum", None)
    assert {"ADD", "SUBTRACT", "INTERSECT", "REPLACE", "PRIVATE"} <= set(mode["members"])

    assert _doc_json(capsys, "Plane.XY")["kind"] == "property"


@pytest.mark.cad
def test_real_misspelt_attribute(capsys: pytest.CaptureFixture[str]) -> None:
    assert "build123d.Part.split" in _doc_error(capsys, "Part.splitt")
    _doc_error(capsys, "build123d.sys")


@pytest.mark.skipif(sys.version_info < (3, 14), reason="older versions evaluate annotations at definition")
def test_hints_for_type_checkers_only_read_as_source() -> None:
    signature = "(a: Part, b: list[Part] = 1, c: dict[str, Edge | None] = 2) -> Part"
    namespace: dict[str, Any] = {}
    exec(compile(f"def split{signature}: ...", "<doc>", "exec", dont_inherit=True), namespace)  # noqa: S102
    assert doc._signature(namespace["split"]) == signature
