from __future__ import annotations

import enum
from dataclasses import dataclass, make_dataclass
from typing import TYPE_CHECKING, Literal

import pytest
from slidercad import group, param, param_list
from slidercad.bindings import validate_bindings
from slidercad.when import check_when_shape, validate_when

if TYPE_CHECKING:
    from nonexistent_cad_mod import GhostType


class Finish(enum.Enum):
    MATTE = "matte"
    GLOSS = "gloss"


class OtherFinish(enum.Enum):
    MATTE = "matte"


class StrMode(str, enum.Enum):  # noqa: UP042 - the classic str mixin, which models still use
    SLOT = "slot"
    HOLE = "hole"


@dataclass
class CoreParams:
    shape: Literal["round", "square"] = param("round")
    enabled: bool = param(True)


@dataclass
class OptionalGroupParams:
    depth: float = param(2.0)


@dataclass
class HoleParams:
    enabled: bool = param(False)
    style: Literal["plain", "countersunk"] = param("plain")
    finish: Finish = param(Finish.MATTE)
    count: int = param(2)
    diameter: float = param(4.0, when={"enabled": True})
    corner_inset: float = param(3.0, when={"core.shape": "square"})
    root_fallback_note: str = param("", when={"global_flag": True})
    fin_note: str = param("", when={"fin_count": None})
    tag_items: list[str] = param_list(list, when={"style": ("plain", "countersunk")})


@dataclass
class ValidModelParams:
    global_flag: bool = param(False)
    fin_count: int | None = param(None)
    mode: Literal["a", "b"] | None = param(None)
    mode_inline_none: Literal["x", None] = param(None)  # noqa: PYI061
    core: CoreParams = group(CoreParams)
    hole: HoleParams = group(HoleParams, when={"mode": ["a", "b"]})
    opt_group: OptionalGroupParams | None = group(OptionalGroupParams, enabled=False)
    flat_only: float = param(1.0, when={"opt_group": None})
    mode_unset: float = param(1.0, when={"mode": None})
    inline_none: float = param(1.0, when={"mode_inline_none": None})
    finish_only: float = param(1.0, when={"hole.finish": "gloss"})
    finish_member: float = param(1.0, when={"hole.finish": Finish.GLOSS})
    finish_members: float = param(1.0, when={"hole.finish": [Finish.MATTE, Finish.GLOSS]})
    str_mode: StrMode = param(StrMode.SLOT)
    str_mode_member: float = param(1.0, when={"str_mode": StrMode.HOLE})
    numeric_override: int | float | None = param(None)
    override_none: float = param(1.0, when={"numeric_override": None})
    override_int: float = param(1.0, when={"numeric_override": 5})
    override_float: float = param(1.0, when={"numeric_override": 2.5})
    count_check: float = param(1.0, when={"hole.count": 2})


def test_check_when_shape_accepts_and_normalizes_tuples() -> None:
    assert check_when_shape({"style": ("a", "b"), "core.enabled": True}) == {
        "style": ["a", "b"],
        "core.enabled": True,
    }


@pytest.mark.parametrize(
    ("bad_when", "exc_type"),
    [
        ("style", TypeError),
        (["style"], TypeError),
        ({}, ValueError),
        ({"": True}, ValueError),
        ({"a.b.": True}, ValueError),
        ({"1bad": True}, ValueError),
        ({"style": []}, ValueError),
        ({"style": ()}, ValueError),
        ({"style": {"a": 1}}, TypeError),
        ({"style": {"a"}}, TypeError),
        ({"style": [["a"]]}, TypeError),
    ],
)
def test_check_when_shape_rejects_invalid_inputs_at_definition_time(
    bad_when: object, exc_type: type[Exception]
) -> None:
    with pytest.raises(exc_type):
        param(1.0, when=bad_when)  # type: ignore[arg-type]
    with pytest.raises(exc_type):
        param_list(list, when=bad_when)  # type: ignore[arg-type]
    with pytest.raises(exc_type):
        group(CoreParams, when=bad_when)  # type: ignore[arg-type]


def test_validate_when_accepts_valid_paths_choices_and_types() -> None:
    validate_when(ValidModelParams)


@dataclass
class _NestedMissing:
    flag: bool = param(False)
    value: float = param(1.0, when={"missing": True})


@dataclass
class _BadNested:
    top: bool = param(True)
    nested: _NestedMissing = group(_NestedMissing)


@dataclass
class _DottedSelfInner:
    x: float = param(1.0, when={"inner.x": 1.0})


@dataclass
class _DottedSelfOuter:
    inner: _DottedSelfInner = group(_DottedSelfInner)


def test_validate_when_rejects_unknown_field_and_lists_valid_fields() -> None:
    @dataclass
    class BadRoot:
        width: float = param(10.0)
        depth: float = param(5.0, when={"widht": 10.0})

    with pytest.raises(ValueError, match=r"BadRoot\.depth: when 'widht': BadRoot has no field 'widht'.*width"):
        validate_when(BadRoot)

    with pytest.raises(
        ValueError, match=r"_BadNested\.nested\.value: when 'missing': _NestedMissing has no field 'missing'"
    ):
        validate_when(_BadNested)


def test_validate_when_rejects_bad_dotted_path_and_non_group_descent() -> None:
    @dataclass
    class BadSegment:
        core: CoreParams = group(CoreParams)
        x: float = param(1.0, when={"core.shap": "round"})

    with pytest.raises(ValueError, match=r"CoreParams has no field 'shap'.*shape"):
        validate_when(BadSegment)

    @dataclass
    class BadDescent:
        width: float = param(10.0)
        x: float = param(1.0, when={"width.sub": 1.0})

    with pytest.raises(ValueError, match=r"width is not a group"):
        validate_when(BadDescent)


def test_validate_when_rejects_self_reference() -> None:
    @dataclass
    class BareSelf:
        x: float = param(1.0, when={"x": 1.0})

    with pytest.raises(ValueError, match=r"cannot depend on itself"):
        validate_when(BareSelf)

    with pytest.raises(ValueError, match=r"cannot depend on itself"):
        validate_when(_DottedSelfOuter)


def test_validate_when_rejects_invalid_literal_and_enum_choices() -> None:
    @dataclass
    class BadLiteral:
        style: Literal["bowl", "directional"] = param("bowl")
        extra: float = param(1.0, when={"style": "scoop"})

    with pytest.raises(ValueError, match=r"invalid choice 'scoop'.*'bowl'.*'directional'"):
        validate_when(BadLiteral)

    @dataclass
    class BadLiteralList:
        style: Literal["a", "b"] = param("a")
        extra: float = param(1.0, when={"style": ["a", "c"]})

    with pytest.raises(ValueError, match=r"invalid choice 'c'"):
        validate_when(BadLiteralList)

    @dataclass
    class StrictBoolVsInt:
        count: Literal[1, 2] = param(1)
        extra: float = param(1.0, when={"count": True})

    with pytest.raises(ValueError, match=r"invalid choice True"):
        validate_when(StrictBoolVsInt)

    @dataclass
    class BadEnum:
        finish: Finish = param(Finish.MATTE)
        extra: float = param(1.0, when={"finish": "satin"})

    with pytest.raises(ValueError, match=r"invalid choice 'satin'.*'matte'.*'gloss'"):
        validate_when(BadEnum)

    @dataclass
    class WrongEnumType:
        finish: Finish = param(Finish.MATTE)
        extra: float = param(1.0, when={"finish": OtherFinish.MATTE})

    with pytest.raises(ValueError, match=r"invalid choice"):
        validate_when(WrongEnumType)

    @dataclass
    class BadMultiUnion:
        override: int | float | None = param(None)
        bad_str: float = param(1.0, when={"override": "bad"})

    with pytest.raises(ValueError, match=r"does not match"):
        validate_when(BadMultiUnion)

    @dataclass
    class BadMultiUnionBool:
        override: int | float | None = param(None)
        bad_bool: float = param(1.0, when={"override": True})

    with pytest.raises(ValueError, match=r"does not match"):
        validate_when(BadMultiUnionBool)


def test_validate_when_rejects_nullability_and_group_mismatches() -> None:
    @dataclass
    class NonNullableScalar:
        flag: bool = param(True)
        extra: float = param(1.0, when={"flag": None})

    with pytest.raises(ValueError, match=r"not optional"):
        validate_when(NonNullableScalar)

    @dataclass
    class NonNullableGroup:
        core: CoreParams = group(CoreParams)
        extra: float = param(1.0, when={"core": None})

    with pytest.raises(ValueError, match=r"not optional"):
        validate_when(NonNullableGroup)

    @dataclass
    class NullableGroupNonNullableLeaf:
        opt: OptionalGroupParams | None = group(OptionalGroupParams, enabled=False)
        extra: float = param(1.0, when={"opt.depth": None})

    with pytest.raises(ValueError, match=r"not optional"):
        validate_when(NullableGroupNonNullableLeaf)

    @dataclass
    class ScalarAgainstGroup:
        opt: OptionalGroupParams | None = group(OptionalGroupParams, enabled=False)
        extra: float = param(1.0, when={"opt": True})

    with pytest.raises(ValueError, match=r"parameter group and can only be compared against None"):
        validate_when(ScalarAgainstGroup)


@pytest.mark.parametrize(
    ("target_type", "default_val", "bad_val", "msg"),
    [
        (bool, True, "true", "expected bool"),
        (bool, True, 1, "expected bool"),
        (int, 1, True, "expected int"),
        (int, 1, 1.5, "expected int"),
        (float, 1.0, "1.0", "expected float"),
        (float, 1.0, False, "expected float"),
        (str, "a", 123, "expected str"),
    ],
)
def test_validate_when_rejects_scalar_type_mismatches(
    target_type: type, default_val: object, bad_val: object, msg: str
) -> None:
    cls = make_dataclass(
        "C",
        [
            ("target", target_type, param(default_val)),
            ("other", float, param(1.0, when={"target": bad_val})),
        ],
    )
    with pytest.raises(ValueError, match=msg):
        validate_when(cls)


@dataclass
class _TypeCheckingInner:
    shape: Literal["round", "square"] = param("round")
    bound_flag: bool = param(False)


@dataclass
class _WithTypeCheckingSibling:
    _ghost: GhostType | None = None
    ghost_pub: GhostType | None = param(None)
    flag: bool = param(True)
    core: _TypeCheckingInner = group(_TypeCheckingInner, bind={"bound_flag": "flag"})
    corner: float = param(1.0, when={"core.shape": "square"})
    on_ghost: float = param(1.0, when={"ghost_pub": None})


def test_validate_when_and_bindings_tolerate_unresolvable_type_checking_annotations() -> None:
    validate_bindings(_WithTypeCheckingSibling)
    validate_when(_WithTypeCheckingSibling)
