"""Functions for min=, max=, when= and compatible=: checked at declaration, and only stored."""

from __future__ import annotations

import importlib.util
import json
import sys
from dataclasses import dataclass, field
from pathlib import Path

import pytest
from slidercad import group, param, param_list
from slidercad.dynamic import check_function, is_dynamic


@dataclass
class Inner:
    size: float = 1.0


def test_param_stores_functions_as_given_under_the_same_keys() -> None:
    def limit(p: object) -> float:
        return 5.0

    def shown(p: object) -> bool:
        return True

    f = param(2.0, min=lambda p: 1, max=limit, when=shown)
    assert f.metadata["max"] is limit
    assert f.metadata["when"] is shown
    assert callable(f.metadata["min"])


def test_static_declarations_are_unchanged() -> None:
    f = param(2.0, min=1, max=5.5, when={"mode": "a"})
    assert f.metadata == {"min": 1, "max": 5.5, "when": {"mode": "a"}}
    assert not is_dynamic(5) and not is_dynamic({"a": 1}) and not is_dynamic(Inner)
    assert is_dynamic(lambda p: p)


def test_building_the_dataclass_never_calls_the_functions() -> None:
    def explode(p: object) -> float:
        raise AssertionError("called")

    @dataclass
    class Params:
        w: float = param(1.0, max=explode, when=explode)

    assert Params().w == 1.0


@pytest.mark.parametrize("keyword", ["min", "max", "when"])
def test_a_function_must_take_exactly_the_params(keyword: str) -> None:
    with pytest.raises(TypeError, match=rf"{keyword}= must be a function of the params, such as lambda p: p.width / 2"):
        param(1.0, **{keyword: lambda: 1})
    with pytest.raises(TypeError, match="wrong number of arguments"):
        param(1.0, **{keyword: lambda a, b: 1})


def test_a_non_function_limit_is_not_checked_as_one() -> None:
    with pytest.raises(TypeError, match="must be a function of the params"):
        check_function("wide", "max", 1)
    assert check_function(len, "max", 1) is len  # a builtin whose signature may not be readable


def test_param_list_allows_a_function_for_when_only() -> None:
    f = param_list(list, when=lambda p: p.enabled)
    assert callable(f.metadata["when"])
    for keyword in ("min", "max"):
        with pytest.raises(TypeError, match=rf"param_list {keyword}= bounds each item.*not supported there yet"):
            param_list(list, **{keyword: lambda p: 3})
    assert param_list(list, min=1, max=4).metadata == {"min": 1, "max": 4}


def test_group_accepts_a_function_for_when() -> None:
    f = group(Inner, when=lambda p: p.on)
    assert callable(f.metadata["when"])
    with pytest.raises(TypeError, match="when= must be a function"):
        group(Inner, when=lambda: True)


def _spec(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> type:
    """A spec class in a module that declares `__role__ = "spec"`, with a presets.json beside it."""
    source = tmp_path / "screw.py"
    source.write_text(
        '__role__ = "spec"\nfrom dataclasses import dataclass\n@dataclass\nclass ScrewParams:\n    head: float\n',
        encoding="utf-8",
    )
    (tmp_path / "screw.presets.json").write_text(json.dumps({"presets": {"m3": {"params": {"head": 5.5}}}}))
    loader_spec = importlib.util.spec_from_file_location("dyn_screw_spec", source)
    assert loader_spec is not None and loader_spec.loader is not None
    module = importlib.util.module_from_spec(loader_spec)
    monkeypatch.setitem(sys.modules, "dyn_screw_spec", module)
    loader_spec.loader.exec_module(module)
    return module.ScrewParams


def test_compatible_is_for_a_spec_and_takes_the_preset_and_the_params(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    def fits(s: object, p: object) -> bool:
        return True

    screw = _spec(tmp_path, monkeypatch)
    f = group(screw, preset="m3", compatible=fits)
    assert f.metadata["compatible"] is fits

    with pytest.raises(TypeError, match=r"compatible= must be a function of the preset and the params"):
        group(screw, preset="m3", compatible=lambda p: True)
    with pytest.raises(TypeError, match="wrong number of arguments"):
        group(screw, preset="m3", compatible=lambda s, p, q: True)


def test_compatible_on_anything_but_a_spec_is_refused() -> None:
    with pytest.raises(ValueError, match=r"group\(Inner\) cannot use compatible=: it applies only to a spec"):
        group(Inner, compatible=lambda s, p: True)


def test_dataclass_field_helpers_still_compose(tmp_path: Path) -> None:
    @dataclass
    class Params:
        inner: Inner = group(Inner, when=lambda p: True)
        items: list[int] = param_list(list)
        plain: int = field(default=1)

    assert Params().plain == 1


def test_a_function_preset_means_auto_and_needs_an_optional_spec(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    def pick(p: object) -> str:
        return "m3"

    screw = _spec(tmp_path, monkeypatch)
    f = group(screw, preset=pick, enabled=False)
    assert f.metadata["auto_preset"] is pick
    assert "component_preset" not in f.metadata
    assert f.default is None

    for kwargs in ({}, {"enabled": True}):
        with pytest.raises(ValueError, match=r"preset=<function>\) means Auto and needs an optional spec"):
            group(screw, preset=pick, **kwargs)
    with pytest.raises(ValueError, match="means Auto"):
        group(Inner, preset=pick, enabled=False)
    with pytest.raises(TypeError, match="preset= must be a function of the params"):
        group(screw, preset=lambda: "m3", enabled=False)
    with pytest.raises(TypeError, match="wrong number of arguments"):
        group(screw, preset=lambda p, q: "m3", enabled=False)


@pytest.mark.skipif(sys.version_info < (3, 14), reason="older versions evaluate annotations at definition")
def test_a_function_annotated_for_type_checkers_only_is_accepted() -> None:
    namespace: dict[str, object] = {}
    source = "def limit(p: BoxParams) -> Part: return 1.0"
    exec(compile(source, "<limit>", "exec", dont_inherit=True), namespace)  # noqa: S102 -- without this file's `annotations`
    assert check_function(namespace["limit"], "max", 1) is namespace["limit"]
