"""Discovery finds a model by fixed names and signatures only, and says so when one is off."""

from __future__ import annotations

import importlib.util
import sys
from pathlib import Path
from types import SimpleNamespace
from typing import Any

import pytest

from slidercad_worker import discovery, model_loader
from slidercad_worker.state import WorkerState

CAD_IMPORT = "from build123d import *\n"
DATACLASS_IMPORT = "from dataclasses import dataclass\n"
HOOK_PARAMS = f"{DATACLASS_IMPORT}@dataclass\nclass HookParams:\n    w: float = 1.0\n"


def classify(tmp_path: Path, source: str, stem: str = "hook") -> dict[str, Any] | None:
    py_file = tmp_path / f"{stem}.py"
    py_file.write_text(source, encoding="utf-8")
    return discovery.inspect_script_ast(py_file)


def found(tmp_path: Path, source: str, stem: str = "hook") -> dict[str, Any]:
    info = classify(tmp_path, source, stem)
    assert info is not None
    return info


def codes(info: dict[str, Any]) -> list[str]:
    return [d["code"] for d in info["diagnostics"]]


# ---------- What `create` SliderCAD can call ----------


@pytest.mark.parametrize(
    "signature",
    [
        "params: AnyParams",
        "params: 'AnyParams'",
        "params: AnyParams, /",
        "p: AnyParams = AnyParams()",
        "params: AnyParams, scale: float = 1.0",
        "params: AnyParams, *, scale: float = 1.0",
        "params: AnyParams, *args, **kwargs",
    ],
)
@pytest.mark.parametrize("stem", ["hook", "cable-clip", "1U Shelf"])
def test_create_takes_any_dataclass_of_its_file(tmp_path: Path, signature: str, stem: str) -> None:
    source = (
        f"{DATACLASS_IMPORT}@dataclass\nclass AnyParams:\n    w: float = 1.0\ndef create({signature}): return None\n"
    )
    info = found(tmp_path, source, stem)
    assert (info["parametric"], info["entrypoint"], info["params_class"]) == (True, "create", "AnyParams")
    assert info["diagnostics"] == []


def test_the_dataclass_needs_no_params_suffix_and_may_be_made_by_a_call(tmp_path: Path) -> None:
    source = "import dataclasses\nclass Hook:\n    w: float = 1.0\nHook = dataclasses.dataclass(Hook)\n"
    assert found(tmp_path, f"{source}def create(params: Hook): return None\n")["params_class"] == "Hook"


@pytest.mark.parametrize(
    "signature",
    ["", "width: float = 10.0", "width=10.0, *, depth: int = 2", "width: float = 10.0, *args, **kwargs"],
)
def test_create_may_take_its_values_as_arguments(tmp_path: Path, signature: str) -> None:
    info = found(tmp_path, f"def create({signature}): return None\n")
    assert (info["parametric"], info["entrypoint"], info["params_class"]) == (True, "create", "")
    assert info["diagnostics"] == []


@pytest.mark.parametrize(
    ("signature", "suggested", "why"),
    [
        ("params", "def create(params: HookParams):", "no annotation"),
        ("p", "def create(p: HookParams):", "no annotation"),
        ("params, /", "def create(params: HookParams):", "no annotation"),
        ("width: float", "def create(width: float = 10.0):", "there is none for `width`"),
        ("width: float = 2.0, /", "def create(width: float = 2.0):", "cannot have a `/`"),
        ("params: HookParams, extra: int", "def create(params: HookParams):", "move `extra` into that class"),
        ("params: HookParams, *, extra", "def create(params: HookParams):", "move `extra` into that class"),
        ("*, count: int", "def create(*, count: int = 1):", "there is none for `count`"),
        ("*, params: HookParams", "def create(params: HookParams):", "cannot come after a `*`"),
        ("params: Plain", "def create(params: Plain):", "add `@dataclass` above it"),
        ("params: ImportedParams", "def create(params: HookParams):", "not a `@dataclass` defined in this file"),
        ("params: lib.ImportedParams", "def create(params: HookParams):", "not a `@dataclass` defined in this file"),
    ],
)
def test_a_create_that_cannot_be_called_gets_the_signature_to_write(
    tmp_path: Path, signature: str, suggested: str, why: str
) -> None:
    source = f"{HOOK_PARAMS}class Plain: pass\ndef create({signature}): return None\n"
    info = found(tmp_path, source)
    assert (info["parametric"], info["entrypoint"], info["params_class"]) == (False, "", "")
    [diagnostic] = info["diagnostics"]
    assert (diagnostic["code"], diagnostic["symbol"]) == ("entrypoint-uncallable", "create")
    assert diagnostic["suggested"] == suggested
    assert f"`{suggested}`" in diagnostic["message"] and why in diagnostic["message"]


def test_an_uncallable_create_without_a_dataclass(tmp_path: Path) -> None:
    [helper] = found(tmp_path, f"{CAD_IMPORT}def create(w, h): return Box(w, h, 1)\nshow(create(1, 2))\n")[
        "diagnostics"
    ]
    assert helper["suggested"] == "def create(w: float = 10.0, h: float = 10.0):"
    assert "another name if it is only a helper" in helper["message"]
    [imported] = found(tmp_path, f"{CAD_IMPORT}def create(params: ImportedParams): pass\n")["diagnostics"]
    assert "define one here" in imported["message"]


def test_the_params_class_suggested_is_the_one_that_holds_the_groups(tmp_path: Path) -> None:
    classes = "".join(f"@dataclass\nclass {name}:\n    w: int = 1\n" for name in ("LipParams", "BoxParams", "Extra"))
    [diagnostic] = found(tmp_path, f"{DATACLASS_IMPORT}{classes}def create(params): pass\n")["diagnostics"]
    assert diagnostic["suggested"] == "def create(params: BoxParams):"


# ---------- Names that are off ----------


@pytest.mark.parametrize("name", ["create_hook", "crate", "creat", "build", "generate"])
def test_a_misnamed_create_is_flagged(tmp_path: Path, name: str) -> None:
    info = found(tmp_path, f"{CAD_IMPORT}{HOOK_PARAMS}def {name}(params: HookParams): return None\n")
    assert (info["parametric"], info["entrypoint"], info["params_class"]) == (False, "", "")
    [diagnostic] = info["diagnostics"]
    assert diagnostic == {
        "code": "entrypoint-misnamed",
        "symbol": name,
        "suggested": "create",
        "message": f"Rename `{name}` to `create` to enable sliders.",
    }


@pytest.mark.parametrize("name", ["preview_hook", "preview", "previw", "refernce", "references"])
def test_a_misnamed_reference_is_flagged_on_a_working_model(tmp_path: Path, name: str) -> None:
    info = found(tmp_path, f"def create(): return None\ndef {name}(): return None\n")
    assert info["parametric"] is True
    assert info["has_preview"] is False
    [diagnostic] = info["diagnostics"]
    assert (diagnostic["code"], diagnostic["symbol"], diagnostic["suggested"]) == (
        "reference-misnamed",
        name,
        "reference",
    )
    assert diagnostic["message"].startswith(f"Rename `{name}` to `reference`")


def test_an_old_file_is_told_both_renames(tmp_path: Path) -> None:
    source = "def create_cable_clip(): return None\ndef preview_cable_clip(): return None\n"
    info = found(tmp_path, source, "cable-clip")
    assert [(d["code"], d["symbol"]) for d in info["diagnostics"]] == [
        ("entrypoint-misnamed", "create_cable_clip"),
        ("reference-misnamed", "preview_cable_clip"),
    ]


def test_helpers_are_never_flagged(tmp_path: Path) -> None:
    helpers = "def create_fastener_cutout(d): pass\ndef preview_wall(d): pass\ndef _create(d): pass\n"
    working = found(
        tmp_path, f"{helpers}def create(): pass\ndef build(): pass\ndef reference(): pass\ndef preview(): pass\n"
    )
    assert working["diagnostics"] == []
    assert working["has_preview"] is True

    script = found(tmp_path, f"{CAD_IMPORT}{helpers}show(Box(1, 1, 1))\n")
    assert script["parametric"] is False
    assert script["diagnostics"] == []


def test_a_params_class_without_create_is_flagged(tmp_path: Path) -> None:
    info = found(tmp_path, f"{CAD_IMPORT}{HOOK_PARAMS}")
    assert (info["parametric"], info["params_class"]) == (False, "")
    [diagnostic] = info["diagnostics"]
    assert (diagnostic["code"], diagnostic["symbol"]) == ("entrypoint-missing", "HookParams")
    assert diagnostic["suggested"] == "def create(params: HookParams):"


@pytest.mark.parametrize(
    ("statement", "suggested"),
    [
        (
            "from components.pull_tab import PullTabParams, create",
            "from components.pull_tab import create as create_pull_tab",
        ),
        ("from .tab import create", "from .tab import create as create_tab"),
        ("from . import create", "from . import create as create_part"),
    ],
)
@pytest.mark.parametrize("before", [True, False])
def test_importing_another_create_under_its_own_name_is_flagged(
    tmp_path: Path, statement: str, suggested: str, before: bool
) -> None:
    lines = [f"{statement}\n", "def create(): return None\n"]
    [diagnostic] = found(tmp_path, "".join(lines if before else reversed(lines)))["diagnostics"]
    assert (diagnostic["code"], diagnostic["suggested"]) == ("create-shadowed", suggested)
    assert f"`{suggested}`" in diagnostic["message"]


def test_shadowed_imports_are_told_apart_and_aliased_ones_pass(tmp_path: Path) -> None:
    source = "from a.lid import create\nfrom a.lid import create\nfrom a.tab import create\ndef create(): return None\n"
    # The app's list of hints is keyed by code and symbol, so no two may share both.
    assert [d["symbol"] for d in found(tmp_path, source)["diagnostics"]] == ["a.lid", "a.tab"]
    aliased = "from a.lid import LidParams, create as create_lid\ndef create(): return create_lid(LidParams())\n"
    assert found(tmp_path, aliased)["diagnostics"] == []


def test_a_model_that_builds_through_its_components_stays_listed(tmp_path: Path) -> None:
    """Without a build123d import the file has only its own names to say that it is a model."""
    assert codes(found(tmp_path, "def create_hook(): return None\n")) == ["entrypoint-misnamed"]
    assert codes(found(tmp_path, f"{HOOK_PARAMS}def create(params): return None\n")) == ["entrypoint-uncallable"]


@pytest.mark.parametrize(
    "source",
    [
        f"{HOOK_PARAMS}def build(): pass\n",
        "def create(path, name): pass\n",
        "def create_a(): pass\ndef create_b(): pass\n",
        "def preview(part):\n    from build123d import Box\n    return Box(1, 1, 1)\n",
        f'__role__ = "helper"\n{CAD_IMPORT}def build(): pass\n',
    ],
)
def test_other_python_code_is_not_nagged_or_listed(tmp_path: Path, source: str) -> None:
    assert classify(tmp_path, source) is None


def test_misnamed_create_keeps_the_file_listed_without_module_level_cad(tmp_path: Path) -> None:
    source = "def build():\n    from build123d import Box\n    return Box(1, 1, 1)\n"
    assert codes(found(tmp_path, source)) == ["entrypoint-misnamed"]


# ---------- Roles and specs ----------


@pytest.mark.parametrize("role", ["compnent", "Component", ""])
def test_an_unknown_role_is_an_error(tmp_path: Path, role: str) -> None:
    info = found(tmp_path, f'__role__ = "{role}"\ndef create(): return None\n')
    assert info["parse_error"] == f'Unknown __role__ "{role}": use one of "model", "component", "spec", "helper"'
    assert (info["entrypoint"], info["diagnostics"]) == ("", [])


SPEC = f'__role__ = "spec"\n{DATACLASS_IMPORT}'
SCREW = "@dataclass\nclass ScrewParams:\n    d: float\n"


def test_a_spec_has_one_params_class_beside_its_groups(tmp_path: Path) -> None:
    source = f"{SPEC}@dataclass\nclass ScrewHead:\n    d: float\n{SCREW}def build(): pass\ndef create_x(): pass\n"
    info = found(tmp_path, source, "m3-hardware")
    assert (info["role"], info["params_class"], info["entrypoint"]) == ("spec", "ScrewParams", "")
    assert (info["parse_error"], info["diagnostics"]) == ("", [])


@pytest.mark.parametrize(
    ("body", "problem"),
    [
        ("@dataclass\nclass ScrewHead:\n    d: float\n", "requires a @dataclass whose name ends in Params"),
        ("class ScrewParams:\n    d: float\n", "requires a @dataclass whose name ends in Params"),
        (f"{SCREW}@dataclass\nclass HeadParams:\n    d: float\n", "ScrewParams, HeadParams"),
        (f"{SCREW}def create(params): return None\n", "define create or reference"),
        (f"{SCREW}def reference(params): return None\n", "define create or reference"),
        (f"{SCREW}def create_screw(params): return None\n", "define create or reference"),
        (f"{SCREW}def preview_screw(params): return None\n", "define create or reference"),
        (f"{SCREW}def f():\n    import build123d\n", "must not import build123d"),
    ],
)
def test_a_spec_that_breaks_the_rules_is_an_error(tmp_path: Path, body: str, problem: str) -> None:
    info = found(tmp_path, f"{SPEC}{body}", "screw")
    assert info["role"] == "spec"
    assert info["params_class"] == ""
    assert problem in info["parse_error"]
    assert info["diagnostics"] == []


# ---------- Beyond discovery ----------


def test_entrypoints_are_the_ones_discovery_found(tmp_path: Path) -> None:
    source = f"{HOOK_PARAMS}def create(params: HookParams): return None\ndef reference(params): return None\n"
    info = found(tmp_path, source)
    spec = importlib.util.spec_from_file_location("hook_under_test", tmp_path / "hook.py")
    assert spec is not None and spec.loader is not None
    module = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = module
    try:
        spec.loader.exec_module(module)
        meta = {**info, "path": str(tmp_path / "hook.py")}
        assert model_loader.resolve_entrypoints(meta, module) == (module.HookParams, module.create)
        assert model_loader.resolve_preview_entrypoint(meta, module) is module.reference
    finally:
        del sys.modules[spec.name]


def test_an_imported_reference_is_not_the_models_own(tmp_path: Path) -> None:
    source = f"{HOOK_PARAMS}from components.peg import reference\ndef create(params: HookParams): return None\n"
    info = found(tmp_path, source)
    module = SimpleNamespace(reference=lambda params: params.peg_height)
    assert info["has_preview"] is False
    assert model_loader.resolve_preview_entrypoint(info, module) is None


def test_diagnostics_reach_the_models_listing(tmp_path: Path) -> None:
    (tmp_path / "my_bracket.py").write_text(f"{CAD_IMPORT}def build(): pass\n", encoding="utf-8")
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    [model] = state.discover_models()[0]
    assert model["parametric"] is False
    assert codes(model) == ["entrypoint-misnamed"]


def test_renaming_a_model_file_leaves_its_code_alone(tmp_path: Path) -> None:
    source = (
        f'MODEL_NAME = "Old"\n{HOOK_PARAMS}'
        "def create(params: HookParams):\n    return params.w\n"
        "def reference(params: HookParams):\n    return create(params)\n"
    )
    folder = tmp_path / "hook"
    folder.mkdir()
    (folder / "hook.py").write_text(source, encoding="utf-8")
    (folder / "presets.json").write_text("{}", encoding="utf-8")

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    moved = Path(state.rename_model("lib/hook", file_stem="clip")["path"])
    assert moved == tmp_path / "clip" / "clip.py"
    assert moved.read_text(encoding="utf-8") == source
    assert (tmp_path / "clip" / "presets.json").is_file() and not folder.exists()

    flat = tmp_path / "peg.py"
    flat.write_text(source, encoding="utf-8")
    (tmp_path / "peg.presets.json").write_text("{}", encoding="utf-8")
    moved = Path(state.rename_model("lib/peg", name="New", file_stem="pin")["path"])
    assert moved == tmp_path / "pin.py"
    assert moved.read_text(encoding="utf-8") == source.replace('"Old"', '"New"')
    assert (tmp_path / "pin.presets.json").is_file()
    info = discovery.inspect_script_ast(moved)
    assert info is not None
    assert (info["entrypoint"], info["params_class"], info["has_preview"]) == ("create", "HookParams", True)
