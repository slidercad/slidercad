from __future__ import annotations

import sys
import types
from dataclasses import dataclass, field
from pathlib import Path
from typing import Optional, get_args

import pytest
from slidercad import group, param, param_list
from slidercad.presets import resolve_preset

from slidercad_worker import coercion, model_loader, schema


def test_unwrap_optional_supports_pep604_types_union_type() -> None:
    pep604_float = float | None
    assert isinstance(pep604_float, types.UnionType)
    assert schema.unwrap_optional(pep604_float) == (float, True)

    pep604_bool = bool | None
    assert isinstance(pep604_bool, types.UnionType)
    assert schema.unwrap_optional(pep604_bool) == (bool, True)

    pep604_multi = int | str
    assert isinstance(pep604_multi, types.UnionType)
    assert schema.unwrap_optional(pep604_multi) == (pep604_multi, False)

    assert schema.unwrap_optional(Optional[str]) == (str, True)


def test_bare_list_tuple_and_optional_bool_coercion() -> None:
    # Bare list
    assert coercion.coerce_value("[1, 2, 3]", list, []) == [1, 2, 3]
    assert coercion.coerce_value("a, b, c", list, []) == ["a", "b", "c"]
    assert coercion.coerce_value([4, 5], list, []) == [4, 5]
    assert coercion.coerce_value("", list, ["x"]) == ["x"]
    assert coercion.coerce_value("", Optional[list], ["x"]) is None

    # Bare tuple
    assert coercion.coerce_value("[10, 20]", tuple, ()) == (10, 20)
    assert coercion.coerce_value("", tuple | None, (1,)) is None

    # Optional[bool] & bool | None empty strings
    assert coercion.coerce_value("", Optional[bool], True) is None
    assert coercion.coerce_value("   ", bool | None, False) is None
    assert coercion.coerce_value("", bool, True) is True
    assert coercion.coerce_value("true", bool | None, None) is True
    assert coercion.coerce_value("0", bool | None, None) is False
    assert coercion.coerce_value("yes", bool, False) is True


@dataclass
class _WidgetParams:
    override_diameter: float | None = param(
        None,
        label="Diameter Override",
        unit="mm",
    )
    enabled: bool | None = param(None)
    tags: list = param_list(lambda: ["a", "b"])
    plain_list: list = field(default_factory=list)


def test_introspect_dataclass_with_pep604() -> None:
    fields, defaults = schema.introspect_dataclass(_WidgetParams)
    by_name = {f["name"]: f for f in fields}

    assert by_name["override_diameter"]["type"] == "float"
    assert by_name["override_diameter"]["nullable"] is True
    assert by_name["override_diameter"]["unit"] == "mm"
    assert by_name["enabled"]["type"] == "bool"
    assert by_name["enabled"]["nullable"] is True
    assert by_name["tags"]["type"] == "list"
    assert by_name["tags"]["item"]["type"] == "str"
    assert defaults["tags"] == ["a", "b"]

    inst = coercion.instantiate_dataclass(
        _WidgetParams,
        {
            "override_diameter": "12.5",
            "enabled": "",
            "plain_list": '["x", "y"]',
        },
    )
    assert inst.override_diameter == 12.5
    assert inst.enabled is None
    assert inst.plain_list == ["x", "y"]


def test_multitype_nullable_unions_schema_and_coercion() -> None:
    str_float_opt = str | float | None
    unwrapped, is_nullable = schema.unwrap_optional(str_float_opt)
    assert is_nullable is True
    assert set(get_args(unwrapped)) == {str, float}

    int_float_opt = int | float | None
    unwrapped_num, is_nullable_num = schema.unwrap_optional(int_float_opt)
    assert is_nullable_num is True
    assert set(get_args(unwrapped_num)) == {int, float}

    # Coercion preserves matching member types and converts "" -> None when str not in union
    assert coercion.coerce_value(None, str_float_opt, None) is None
    assert coercion.coerce_value(12.5, str_float_opt, None) == 12.5
    assert isinstance(coercion.coerce_value(12.5, str_float_opt, None), float)
    assert coercion.coerce_value(12, str_float_opt, None) == 12.0
    assert coercion.coerce_value("auto", str_float_opt, None) == "auto"
    assert coercion.coerce_value("", str_float_opt, None) == ""

    assert coercion.coerce_value("", int_float_opt, None) is None
    assert coercion.coerce_value("   ", int_float_opt, None) is None
    assert coercion.coerce_value(None, int_float_opt, None) is None
    assert coercion.coerce_value(5, int_float_opt, None) == 5
    assert isinstance(coercion.coerce_value(5, int_float_opt, None), int)
    assert coercion.coerce_value("7", int_float_opt, None) == 7
    assert isinstance(coercion.coerce_value("7", int_float_opt, None), int)
    assert coercion.coerce_value("7.5", int_float_opt, None) == 7.5
    assert coercion.coerce_value("", int | float, 2.0) == 2.0


@dataclass
class _MultiUnionParams:
    multi_str_float: str | float | None = None
    multi_int_float: int | float | None = None
    typed_default_float: str | float | None = 12.5


def test_introspect_multitype_nullable_unions() -> None:
    fields, defaults = schema.introspect_dataclass(_MultiUnionParams)
    by_name = {f["name"]: f for f in fields}

    assert by_name["multi_str_float"]["type"] == "str"
    assert by_name["multi_str_float"]["nullable"] is True
    assert by_name["multi_str_float"]["default"] is None
    assert defaults["multi_str_float"] is None

    assert by_name["multi_int_float"]["type"] == "float"
    assert by_name["multi_int_float"]["nullable"] is True
    assert by_name["multi_int_float"]["default"] is None
    assert defaults["multi_int_float"] is None

    assert by_name["typed_default_float"]["type"] == "float"
    assert by_name["typed_default_float"]["nullable"] is True
    assert by_name["typed_default_float"]["default"] == 12.5

    inst = coercion.instantiate_dataclass(
        _MultiUnionParams,
        {"multi_str_float": 9.25, "multi_int_float": ""},
    )
    assert inst.multi_str_float == 9.25
    assert inst.multi_int_float is None


@dataclass
class _TypeCheckingBaseParams:
    inherited_opt: float | None = None


@dataclass
class _TypeCheckingSiblingParams(_TypeCheckingBaseParams):
    x: int | None = None
    tc: "OnlyTypeCheckingSymbol | None" = None  # type: ignore[name-defined]


def test_safe_get_type_hints_preserves_siblings_with_type_checking_field() -> None:
    fields, defaults = schema.introspect_dataclass(_TypeCheckingSiblingParams)
    by_name = {f["name"]: f for f in fields}

    assert by_name["x"]["type"] == "int"
    assert by_name["x"]["nullable"] is True
    assert by_name["x"]["default"] is None
    assert by_name["inherited_opt"]["type"] == "float"
    assert by_name["inherited_opt"]["nullable"] is True
    assert defaults["x"] is None

    inst = coercion.instantiate_dataclass(_TypeCheckingSiblingParams, {"x": "42", "inherited_opt": ""})
    assert inst.x == 42
    assert inst.inherited_opt is None

    def _fn(a: int | None = None, tc: "OnlyTypeCheckingSymbol | None" = None) -> None:  # type: ignore[name-defined]
        return None

    fn_fields, _ = schema.introspect_function_signature(_fn)
    fn_by_name = {f["name"]: f for f in fn_fields}
    assert fn_by_name["a"]["type"] == "int"
    assert fn_by_name["a"]["nullable"] is True
    assert fn_by_name["a"]["default"] is None


@dataclass
class _OptSubGroup:
    length: float = 10.0
    ribs: bool = True


@dataclass
class _NullableGroupParent:
    enabled_by_default: _OptSubGroup | None = group(_OptSubGroup)
    disabled_by_default: _OptSubGroup | None = group(_OptSubGroup, enabled=False)


def test_nullable_group_introspection_and_coercion() -> None:
    fields, defaults = schema.introspect_dataclass(_NullableGroupParent)
    by_name = {f["name"]: f for f in fields}

    assert defaults["enabled_by_default"] == {"length": 10.0, "ribs": True}
    assert defaults["disabled_by_default"] is None

    assert by_name["enabled_by_default"]["nullable"] is True
    assert by_name["enabled_by_default"]["default"] == {"length": 10.0, "ribs": True}
    assert by_name["enabled_by_default"]["group_defaults"] == {"length": 10.0, "ribs": True}

    assert by_name["disabled_by_default"]["nullable"] is True
    assert by_name["disabled_by_default"]["default"] is None
    assert by_name["disabled_by_default"]["group_defaults"] == {"length": 10.0, "ribs": True}

    inst = coercion.instantiate_dataclass(
        _NullableGroupParent,
        {
            "enabled_by_default": None,
            "disabled_by_default": {"length": "14.5", "ribs": False},
        },
    )
    assert inst.enabled_by_default is None
    assert inst.disabled_by_default == _OptSubGroup(length=14.5, ribs=False)


def test_group_preset_and_params_layering(tmp_path: Path) -> None:
    import json
    import sys

    comp_dir = tmp_path / "comp_lib" / "components" / "widget"
    comp_dir.mkdir(parents=True)
    comp_py = comp_dir / "widget.py"
    comp_py.write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class WidgetParams:\n"
        "    enabled_feature: bool = True\n"
        "    size: float = 10.0\n"
        "    count: int = 2\n",
        encoding="utf-8",
    )
    (comp_dir / "presets.json").write_text(
        json.dumps(
            {
                "presets": {
                    "heavy": {
                        "label": "Heavy",
                        "params": {"size": 25.0, "count": 4},
                    }
                },
            }
        ),
        encoding="utf-8",
    )

    sys.path.insert(0, str(tmp_path / "comp_lib"))
    try:
        from dataclasses import dataclass

        import slidercad as sdk_mod
        from components.widget.widget import WidgetParams  # type: ignore[import-not-found]

        @dataclass
        class ParentWithGroup:
            from_preset: WidgetParams = sdk_mod.group(WidgetParams, preset="heavy")
            layered: WidgetParams = sdk_mod.group(WidgetParams, preset="heavy", params={"count": 8})
            disabled: WidgetParams | None = sdk_mod.group(WidgetParams, enabled=False, preset="heavy")

        with pytest.raises(
            ValueError, match=r"group\(WidgetParams\) has no preset 'nonexistent' \(its presets: heavy\)"
        ):
            sdk_mod.group(WidgetParams, preset="nonexistent")

        p = ParentWithGroup()
        assert p.from_preset == WidgetParams(enabled_feature=True, size=25.0, count=4)
        assert p.layered == WidgetParams(enabled_feature=True, size=25.0, count=8)
        assert p.disabled is None

        fields, _ = schema.introspect_dataclass(ParentWithGroup)
        by_name = {f["name"]: f for f in fields}
        assert by_name["from_preset"]["component_preset"] == "heavy"
        assert by_name["layered"]["component_preset"] == "heavy"
    finally:
        sys.path.remove(str(tmp_path / "comp_lib"))
        sys.modules.pop("components.widget.widget", None)
        sys.modules.pop("components.widget", None)
        sys.modules.pop("components", None)


def test_group_show_hide_schema_marks_hidden_children_and_keeps_defaults() -> None:
    @dataclass
    class SpecGroup:
        width: float = param(38.1, unit="mm")
        opening: float = param(8.13, unit="mm")
        depth: float = param(9.3, unit="mm")

    @dataclass
    class ParentScoped:
        scoped: SpecGroup = group(SpecGroup, show=("width", "opening"))

    fields, defaults = schema.introspect_dataclass(ParentScoped)
    assert defaults["scoped"] == {"width": 38.1, "opening": 8.13, "depth": 9.3}
    children = {c["name"]: c for c in fields[0]["children"]}
    assert "hidden" not in children["width"]
    assert "hidden" not in children["opening"]
    assert children["depth"]["hidden"] is True


def test_a_spec_has_no_defaults_and_unset_fields_come_from_a_base(monkeypatch: pytest.MonkeyPatch) -> None:
    module = types.ModuleType("magnet")
    module.__role__ = "spec"  # type: ignore[attr-defined]
    monkeypatch.setitem(sys.modules, "magnet", module)

    @dataclass
    class MagnetParams:
        diameter: float = param(unit="mm")
        thickness: float = param(unit="mm")

    MagnetParams.__module__ = "magnet"

    fields_schema, defaults = schema.introspect_dataclass(MagnetParams)
    assert defaults == {}
    assert [f["name"] for f in fields_schema] == ["diameter", "thickness"]
    assert all("default" not in f for f in fields_schema)

    # Given an instance (a model's group), the fields do carry its values.
    _, with_values = schema.introspect_dataclass(MagnetParams, instance=MagnetParams(6.0, 2.0))
    assert with_values == {"diameter": 6.0, "thickness": 2.0}

    base = MagnetParams(6.0, 2.0)
    built = coercion.instantiate_dataclass(MagnetParams, {"thickness": "3"}, base)
    assert (built.diameter, built.thickness) == (6.0, 3.0)
    with pytest.raises(ValueError, match="MagnetParams needs a value for: diameter"):
        coercion.instantiate_dataclass(MagnetParams, {"thickness": 3})
    with pytest.raises(ValueError, match="MagnetParams needs a value for: diameter"):
        coercion.instantiate_dataclass(MagnetParams, {"diameter": None, "thickness": 3})


@pytest.mark.parametrize(("width", "count"), [(0.125, -4), (999.875, 40)])
def test_values_past_static_limits_are_kept_as_they_are(width: float, count: int) -> None:
    @dataclass
    class InnerParams:
        width: float = param(10.0, min=5.0, max=50.0, step=0.5)

    @dataclass
    class BoxParams:
        width: float = param(10.0, min=5.0, max=50.0, step=0.5)
        count: int = param(2, min=1, max=8)
        inner: InnerParams = group(InnerParams)
        widths: list[float] = param_list(lambda: [10.0], min=5.0, max=50.0)

    fields, defaults = schema.introspect_dataclass(BoxParams)
    values = {"width": width, "count": count, "inner": {"width": width}, "widths": [width]}

    assert resolve_preset(defaults, fields, {"params": values}, {}) == values
    assert resolve_preset(values, fields, None, {}) == values
    expected = BoxParams(width, count, InnerParams(width), [width])
    assert coercion.instantiate_dataclass(BoxParams, values) == expected


def test_only_a_spec_may_omit_a_default() -> None:
    @dataclass
    class WidgetParams:
        width: float = param(unit="mm")

    with pytest.raises(ValueError, match="WidgetParams has no default for field 'width'"):
        schema.introspect_dataclass(WidgetParams)


@pytest.mark.skipif(sys.version_info < (3, 14), reason="older versions evaluate annotations at definition")
def test_a_function_with_hints_for_type_checkers_only_has_a_schema_and_runs() -> None:
    source = """
from typing import TYPE_CHECKING
if TYPE_CHECKING:
    from build123d import Color, Part
def create(width: float = 10.0, count: int = 2, color: Color | None = None) -> Part:
    return width, count, color
"""
    namespace: dict[str, object] = {}
    exec(compile(source, "<model>", "exec", dont_inherit=True), namespace)  # noqa: S102 -- without this file's `annotations`
    fields, defaults = schema.introspect_function_signature(namespace["create"])
    assert [(f["name"], f["type"]) for f in fields][:2] == [("width", "float"), ("count", "int")]
    assert defaults == {"width": 10.0, "count": 2, "color": None}
    result, params_obj = model_loader.call_entrypoint(namespace["create"], None, {"width": "12.5", "count": 3})
    assert (result, params_obj) == ((12.5, 3, None), None)
