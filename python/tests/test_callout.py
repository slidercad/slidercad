"""callout= on param(), param_list() and group(): normalized and checked at declaration, and only stored."""

from __future__ import annotations

import sys
from collections.abc import Callable
from dataclasses import dataclass
from types import ModuleType
from typing import Any

import pytest
from slidercad import group, param, param_list
from slidercad.callout import normalize_callout


@dataclass
class Inner:
    size: float = 1.0


DECLARATIONS = [
    pytest.param(lambda callout: param(1.0, callout=callout), id="param"),
    pytest.param(lambda callout: param_list(list, callout=callout), id="param_list"),
    pytest.param(lambda callout: group(Inner, callout=callout), id="group"),
    pytest.param(lambda callout: group(Inner, enabled=False, callout=callout), id="optional group"),
]
Declare = Callable[[Any], Any]


@pytest.mark.parametrize("declare", DECLARATIONS)
def test_a_callout_is_stored_as_severity_and_text(declare: Declare) -> None:
    assert declare("  Print flat ").metadata["callout"] == ("info", "Print flat")
    for severity in ("info", "warning", "critical"):
        assert declare((severity, " Text\n")).metadata["callout"] == (severity, "Text")


@pytest.mark.parametrize("declare", DECLARATIONS)
@pytest.mark.parametrize("empty", [None, "", "  \n", ("warning", ""), ("critical", "  ")])
def test_a_callout_without_text_is_left_out(declare: Declare, empty: Any) -> None:
    assert "callout" not in declare(empty).metadata


@pytest.mark.parametrize("declare", DECLARATIONS)
def test_a_function_is_stored_as_given_and_must_take_the_params(declare: Declare) -> None:
    def note(p: object) -> str:
        return "x"

    assert declare(note).metadata["callout"] is note
    for wrong in (lambda: "x", lambda a, b: "x"):
        with pytest.raises(TypeError, match=r"callout= must be a function of the params.*wrong number of arguments"):
            declare(wrong)


@pytest.mark.parametrize(
    ("value", "error", "message"),
    [
        (("error", "Hot"), ValueError, "callout= severity must be one of 'info', 'warning', 'critical', got 'error'"),
        (("error", ""), ValueError, "callout= severity must be one of 'info', 'warning', 'critical', got 'error'"),
        (
            ("Hot", "warning"),
            ValueError,
            "callout= tuple order is (severity, text), got ('Hot', 'warning'); did you mean ('warning', 'Hot')?",
        ),
        (("info",), ValueError, "callout= tuple must be (severity, text), got 1 item(s)"),
        (("info", "a", "b"), ValueError, "callout= tuple must be (severity, text), got 3 item(s)"),
        (("info", 5), TypeError, "callout= tuple must be (severity, text) strings, got ('info', 5)"),
        ((None, "a"), TypeError, "callout= tuple must be (severity, text) strings, got (None, 'a')"),
        *(
            (
                value,
                TypeError,
                f"callout= must be a string, (severity, text) tuple, or function of the params, got {value!r}",
            )
            for value in (5, True, False, ["info", "a"], {"info": "a"}, str)
        ),
    ],
)
def test_a_wrong_callout_is_refused_at_declaration(value: Any, error: type[Exception], message: str) -> None:
    for check in (normalize_callout, lambda callout: param(1.0, callout=callout)):
        with pytest.raises(error) as exc_info:
            check(value)
        assert str(exc_info.value) == message


def test_a_spec_group_and_a_group_inside_a_spec_take_a_callout(monkeypatch: pytest.MonkeyPatch) -> None:
    module = ModuleType("callout_spec")
    module.__dict__["__role__"] = "spec"
    monkeypatch.setitem(sys.modules, "callout_spec", module)
    source = (
        "from dataclasses import dataclass\nfrom slidercad import group, param\nfrom slidercad.params import validate_spec_class\n"
        "@dataclass\nclass Head:\n    d: float = param(callout='Measured')\n"
        "@dataclass\nclass ScrewParams:\n    head: Head | None = group(Head, enabled=False, callout='Optional')\n"
        "validate_spec_class(ScrewParams)\n"
    )
    exec(source, module.__dict__)  # noqa: S102 -- a spec is known by its module's __role__

    screw = group(module.ScrewParams, preset=lambda p: "m3", enabled=False, callout=("critical", "Steel only"))
    assert screw.metadata["callout"] == ("critical", "Steel only")


def test_building_the_dataclass_never_calls_the_function() -> None:
    def explode(p: object) -> str:
        raise AssertionError("called")

    @dataclass
    class Params:
        w: float = param(1.0, callout=explode)
        items: list[float] = param_list(list, callout=explode)
        inner: Inner = group(Inner, callout=explode)

    assert Params().w == 1.0
