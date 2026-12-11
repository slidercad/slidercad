"""Discovery matches a file's entrypoint and Params class by name only, and says so when a name is off."""

from __future__ import annotations

import importlib.util
import sys
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker import discovery, model_loader, rename
from slidercad_worker.state import WorkerState

CAD_IMPORT = "from build123d import *\n"
DATACLASS_IMPORT = "from dataclasses import dataclass\n"


def classify(tmp_path: Path, stem: str, source: str) -> dict[str, Any] | None:
    py_file = tmp_path / f"{stem}.py"
    py_file.write_text(source, encoding="utf-8")
    return discovery.inspect_script_ast(py_file)


def codes(info: dict[str, Any] | None) -> list[str]:
    assert info is not None
    return [d["code"] for d in info["diagnostics"]]


@pytest.mark.parametrize(
    ("stem", "params_class"),
    [
        ("my_bracket", "MyBracketParams"),
        ("my_bracket", "MYBRACKETParams"),
        ("tslot_profile", "TslotProfileParams"),
        ("tslot_profile", "TSlotProfileParams"),
        ("usbc_mount", "USBCMountParams"),
        ("cnc_clamp", "CNCClampParams"),
    ],
)
def test_params_class_matches_case_insensitively(tmp_path: Path, stem: str, params_class: str) -> None:
    source = (
        f"{DATACLASS_IMPORT}@dataclass\nclass {params_class}:\n    w: float = 1.0\n"
        f"def create_{stem}(params: {params_class}):\n    return None\n"
    )
    info = classify(tmp_path, stem, source)
    assert info is not None
    assert info["params_class"] == params_class
    assert info["entrypoint"] == f"create_{stem}"
    assert info["diagnostics"] == []


@pytest.mark.parametrize("role", ["model", "component"])
def test_exact_entrypoint_is_required(tmp_path: Path, role: str) -> None:
    source = f'__role__ = "{role}"\n{CAD_IMPORT}def create_other(): return None\n'
    info = classify(tmp_path, "my_part", source)
    assert info is not None
    assert info["parametric"] is False
    assert info["entrypoint"] == ""
    assert info["diagnostics"] == []


def test_last_create_function_is_not_a_fallback(tmp_path: Path) -> None:
    info = classify(tmp_path, "my_part", "def create_a(): pass\ndef create_b(): pass\n")
    assert info is None


@pytest.mark.parametrize("name", ["build", "generate", "create"])
def test_generic_entrypoint_names_are_not_fallbacks_and_are_flagged(tmp_path: Path, name: str) -> None:
    info = classify(tmp_path, "my_bracket", f"{CAD_IMPORT}def {name}(width: float = 1.0): return None\n")
    assert info is not None
    assert info["parametric"] is False
    assert info["entrypoint"] == ""
    [diagnostic] = info["diagnostics"]
    assert diagnostic["code"] == "entrypoint-misnamed"
    assert diagnostic["symbol"] == name
    assert diagnostic["suggested"] == "create_my_bracket"
    assert diagnostic["message"] == f"Rename `{name}` to `create_my_bracket` to enable sliders."


def test_misnamed_entrypoint_keeps_the_file_listed_without_module_level_cad(tmp_path: Path) -> None:
    source = "def build():\n    from build123d import Box\n    return Box(1, 1, 1)\n"
    info = classify(tmp_path, "my_bracket", source)
    assert codes(info) == ["entrypoint-misnamed"]


def test_params_class_without_entrypoint_is_flagged(tmp_path: Path) -> None:
    source = f"{CAD_IMPORT}{DATACLASS_IMPORT}@dataclass\nclass MyBracketParams:\n    w: float = 1.0\n"
    info = classify(tmp_path, "my_bracket", source)
    assert info is not None
    assert info["parametric"] is False
    assert info["params_class"] == ""
    [diagnostic] = info["diagnostics"]
    assert diagnostic["code"] == "entrypoint-missing"
    assert diagnostic["suggested"] == "create_my_bracket"


def test_no_second_diagnostic_when_a_misnamed_entrypoint_is_already_reported(tmp_path: Path) -> None:
    source = (
        f"{CAD_IMPORT}{DATACLASS_IMPORT}@dataclass\nclass MyBracketParams:\n    w: int = 1\ndef build(params): pass\n"
    )
    assert codes(classify(tmp_path, "my_bracket", source)) == ["entrypoint-misnamed"]


def test_params_class_is_not_taken_from_whatever_is_last(tmp_path: Path) -> None:
    source = (
        f"{DATACLASS_IMPORT}@dataclass\nclass SomethingElseParams:\n    w: float = 1.0\n"
        "def create_my_bracket(params): return None\n"
    )
    info = classify(tmp_path, "my_bracket", source)
    assert info is not None
    assert info["entrypoint"] == "create_my_bracket"
    assert info["params_class"] == ""
    assert info["diagnostics"] == []


@pytest.mark.parametrize("annotation", ["SomethingElseParams", "'SomethingElseParams'"])
def test_class_annotated_on_the_entrypoint_is_flagged_with_the_rename(tmp_path: Path, annotation: str) -> None:
    source = (
        f"{DATACLASS_IMPORT}@dataclass\nclass SomethingElseParams:\n    w: float = 1.0\n"
        f"def create_my_bracket(params: {annotation}): return None\n"
    )
    info = classify(tmp_path, "my_bracket", source)
    assert info is not None
    [diagnostic] = info["diagnostics"]
    assert diagnostic["code"] == "params-misnamed"
    assert diagnostic["symbol"] == "SomethingElseParams"
    assert diagnostic["suggested"] == "MyBracketParams"
    assert info["params_class"] == ""


@pytest.mark.parametrize(
    "wrong",
    ["MyBracketParam", "MyBracketsParams", "MyBraketParams", "My_BracketParams", "MyBracketParameters"],
)
def test_near_miss_params_class_is_flagged_with_the_rename(tmp_path: Path, wrong: str) -> None:
    source = f"{DATACLASS_IMPORT}@dataclass\nclass {wrong}:\n    w: float = 1.0\ndef create_my_bracket(params): pass\n"
    info = classify(tmp_path, "my_bracket", source)
    assert info is not None
    [diagnostic] = info["diagnostics"]
    assert diagnostic["code"] == "params-misnamed"
    assert diagnostic["symbol"] == wrong
    assert diagnostic["suggested"] == "MyBracketParams"
    assert "MyBracketParams" in diagnostic["message"]
    assert info["params_class"] == ""


def test_unrelated_params_classes_are_not_flagged(tmp_path: Path) -> None:
    source = (
        f"{DATACLASS_IMPORT}@dataclass\nclass FastenerParams:\n    d: float = 3.0\n"
        "@dataclass\nclass MyBracketParams:\n    w: float = 1.0\n"
        "@dataclass\nclass MyBracketsParams:\n    w: float = 1.0\n"
        "def create_my_bracket(params): pass\n"
    )
    info = classify(tmp_path, "my_bracket", source)
    assert info is not None
    assert info["diagnostics"] == []


def test_extra_create_helpers_are_never_flagged(tmp_path: Path) -> None:
    source = (
        f"{CAD_IMPORT}def create_my_bracket(): pass\n"
        "def create_fastener_cutout(): pass\ndef build(): pass\ndef generate(): pass\n"
    )
    info = classify(tmp_path, "my_bracket", source)
    assert info is not None
    assert info["entrypoint"] == "create_my_bracket"
    assert info["diagnostics"] == []

    script = classify(tmp_path, "my_script", f"{CAD_IMPORT}def create_fastener_cutout(): pass\nshow(Box(1, 1, 1))\n")
    assert script is not None
    assert script["parametric"] is False
    assert script["diagnostics"] == []


def test_non_cad_files_are_not_nagged_or_listed(tmp_path: Path) -> None:
    source = f"{DATACLASS_IMPORT}@dataclass\nclass MyHelperParams:\n    w: int = 1\ndef build(): pass\n"
    assert classify(tmp_path, "my_helper", source) is None


def test_helper_role_is_never_flagged(tmp_path: Path) -> None:
    assert classify(tmp_path, "my_bracket", f'__role__ = "helper"\n{CAD_IMPORT}def build(): pass\n') is None


def test_spec_is_never_flagged_and_matches_params_by_name(tmp_path: Path) -> None:
    source = (
        f'__role__ = "spec"\n{DATACLASS_IMPORT}@dataclass\nclass USBCSpecParams:\n    d: float = 1.0\n'
        "@dataclass\nclass OtherParams:\n    x: int = 1\ndef build(): pass\ndef create_x(): pass\n"
    )
    info = classify(tmp_path, "usbc_spec", source)
    assert info is not None
    assert info["role"] == "spec"
    assert info["params_class"] == "USBCSpecParams"
    assert info["entrypoint"] == ""
    assert info["parse_error"] == ""
    assert info["diagnostics"] == []


def test_spec_without_a_matching_params_class_is_an_error_not_a_guess(tmp_path: Path) -> None:
    source = f'__role__ = "spec"\n{DATACLASS_IMPORT}@dataclass\nclass OtherParams:\n    x: int = 1\n'
    info = classify(tmp_path, "my_spec", source)
    assert info is not None
    assert info["params_class"] == ""
    assert "MySpecParams" in info["parse_error"]
    assert info["diagnostics"] == []


def test_spec_with_a_create_function_is_a_parse_error(tmp_path: Path) -> None:
    source = (
        f'__role__ = "spec"\n{DATACLASS_IMPORT}@dataclass\nclass MySpecParams:\n    x: int = 1\n'
        "def create_my_spec(params): return None\n"
    )
    info = classify(tmp_path, "my_spec", source)
    assert info is not None
    assert info["entrypoint"] == ""
    assert "never defines geometry" in info["parse_error"]
    assert info["diagnostics"] == []


def test_spec_params_class_matches_case_insensitively(tmp_path: Path) -> None:
    source = f'__role__ = "spec"\n{DATACLASS_IMPORT}@dataclass\nclass TSlotProfileParams:\n    x: int = 1\n'
    info = classify(tmp_path, "tslot_profile", source)
    assert info is not None
    assert info["parse_error"] == ""
    assert info["params_class"] == "TSlotProfileParams"


def test_resolve_entrypoints_does_not_scan_the_module_for_params(tmp_path: Path) -> None:
    py_file = tmp_path / "my_part.py"
    py_file.write_text(
        f"{DATACLASS_IMPORT}@dataclass\nclass OtherParams:\n    w: int = 1\n"
        "def create_my_part(params: OtherParams): return None\n",
        encoding="utf-8",
    )
    spec = importlib.util.spec_from_file_location("strict_naming_my_part", py_file)
    assert spec is not None and spec.loader is not None
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    try:
        spec.loader.exec_module(module)
        meta = {"path": str(py_file), "entrypoint": "create_my_part", "params_class": "", "role": "model"}
        params_cls, func = model_loader.resolve_entrypoints(meta, module)
    finally:
        del sys.modules[spec.name]
    assert params_cls is None
    assert func is module.create_my_part


def test_diagnostics_reach_the_models_listing(tmp_path: Path) -> None:
    (tmp_path / "my_bracket.py").write_text(f"{CAD_IMPORT}def build(): pass\n", encoding="utf-8")
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    [model] = state.discover_models()[0]
    assert model["parametric"] is False
    assert [d["code"] for d in model["diagnostics"]] == ["entrypoint-misnamed"]


def test_renaming_a_model_file_renames_its_entrypoint_names(tmp_path: Path) -> None:
    source = (
        f"{DATACLASS_IMPORT}@dataclass\nclass TSlotProfileParams:\n    w: float = 1.0\n"
        "def create_tslot_profile(params: TSlotProfileParams):\n    return params.w\n"
        "def preview_tslot_profile(params: TSlotProfileParams):\n    return create_tslot_profile(params)\n"
        "def create_tslot_profile_cap(): pass\n"
    )
    py_file = tmp_path / "tslot_profile.py"
    py_file.write_text(source, encoding="utf-8")
    new_file = rename.apply(py_file, tmp_path, "Tslot Profile", None, "t_slot")
    assert new_file is not None
    info = discovery.inspect_script_ast(new_file)
    assert info is not None
    assert info["entrypoint"] == "create_t_slot"
    assert info["params_class"] == "TSlotParams"
    assert info["has_preview"] is True
    text = new_file.read_text(encoding="utf-8")
    assert "create_tslot_profile_cap" in text
    assert "TSlotProfileParams" not in text


@pytest.mark.parametrize(
    ("stem", "entrypoint", "params_class"),
    [
        ("cable-clip", "create_cable_clip", "CableClipParams"),
        ("1U Shelf", "create_1U_Shelf", "Model1UShelfParams"),
        ("TestParametricTemplate", "create_TestParametricTemplate", "TestParametricTemplateParams"),
    ],
)
def test_stems_that_are_not_identifiers_map_to_python_names(
    tmp_path: Path, stem: str, entrypoint: str, params_class: str
) -> None:
    source = f"{DATACLASS_IMPORT}@dataclass\nclass {params_class}:\n    w: int = 1\ndef {entrypoint}(params): pass\n"
    info = classify(tmp_path, stem, source)
    assert info is not None
    assert info["entrypoint"] == entrypoint
    assert info["params_class"] == params_class
