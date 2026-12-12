"""group(bind=...), apply_bindings and params_for, on a small library written to disk."""

from __future__ import annotations

import importlib
import json
import sys
from dataclasses import dataclass, fields
from pathlib import Path
from types import ModuleType

import pytest

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

from slidercad import group, param, params_for
from slidercad.resolve import apply_bindings, validate_bindings

PROFILE = """\
from __future__ import annotations
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class ProfileParams:
    width: float = param(unit="mm")
    slot: float = param(unit="mm")
"""

LUG = """\
from __future__ import annotations
__role__ = "component"
from dataclasses import dataclass
from slidercad import group, param
from profile_spec.profile_spec import ProfileParams

@dataclass
class LugParams:
    profile: ProfileParams = group(ProfileParams, preset="p15")
    clearance: float = param(0.2, unit="mm")
    head: float = param(3.0, unit="mm")
"""

HOOK = """\
from __future__ import annotations
from dataclasses import dataclass
from slidercad import group, param
from profile_spec.profile_spec import ProfileParams
from lug.lug import LugParams

@dataclass
class HookParams:
    profile: ProfileParams = group(ProfileParams, preset="p15")
    lug: LugParams = group(LugParams, bind={"profile": "profile"}, hide=("head",))
    reach: float = param(30.0, unit="mm")
"""


def _write(root: Path, stem: str, source: str, presets: dict[str, object]) -> None:
    folder = root / stem
    folder.mkdir(parents=True)
    (folder / f"{stem}.py").write_text(source, encoding="utf-8")
    (folder / "presets.json").write_text(json.dumps({"presets": presets}), encoding="utf-8")


@pytest.fixture
def library(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> ModuleType:
    """The hook model module, with its profile spec and lug component importable by plain name."""
    _write(
        tmp_path,
        "profile_spec",
        PROFILE,
        {"p15": {"params": {"width": 15, "slot": 3.3}}, "p20": {"params": {"width": 20, "slot": 6}}},
    )
    _write(
        tmp_path,
        "lug",
        LUG,
        {"tight": {"params": {"clearance": 0.1, "head": 4}}},
    )
    _write(
        tmp_path,
        "hook",
        HOOK,
        {
            "big": {
                "component_presets": {"profile": "p20", "lug": "tight"},
                "params": {"reach": 50, "lug": {"clearance": 0.4}},
            },
            "small": {"params": {"reach": 20}},
        },
    )
    monkeypatch.syspath_prepend(str(tmp_path))
    names = ("profile_spec", "lug", "hook")
    yield importlib.import_module("hook.hook")
    for name in list(sys.modules):
        if name.split(".")[0] in names:
            sys.modules.pop(name, None)


def test_bind_hides_its_targets_and_rejects_mistakes_at_definition() -> None:
    @dataclass
    class Child:
        a: float = param(1.0)
        b: float = param(2.0)

    meta = dict(group(Child, bind={"a": "x"}, hide=("b",)).metadata)
    assert meta["bind"] == {"a": "x"}
    assert meta["hidden_fields"] == ("a", "b")
    assert dict(group(Child, bind={"a": "x"}).metadata)["hidden_fields"] == ("a",)

    with pytest.raises(ValueError, match=r"Unknown field\(s\) in group\(Child, bind=...\): c \(valid fields: a, b\)"):
        group(Child, bind={"c": "x"})
    with pytest.raises(ValueError, match="must be a dotted field path"):
        group(Child, bind={"a": "x..y"})
    with pytest.raises(ValueError, match="cannot be both bound and pinned"):
        group(Child, bind={"a": "x"}, params={"a": 3.0})
    with pytest.raises(ValueError, match="always hidden; drop them from show="):
        group(Child, bind={"a": "x"}, show=("a",))
    with pytest.raises(TypeError, match="must be a dict"):
        group(Child, bind=["a"])  # type: ignore[arg-type]


@dataclass
class Child:
    size: float = param(1.0)
    maybe: float | None = param(None)


@dataclass
class Missing:
    child: Child = group(Child, bind={"size": "sise"})
    size: float = param(2.0)


@dataclass
class WrongType:
    child: Child = group(Child, bind={"size": "label"})
    label: str = param("x")


@dataclass
class Nullable:
    child: Child = group(Child, bind={"size": "extra"})
    extra: float | None = param(None)


@dataclass
class NullableToNullable:
    child: Child = group(Child, bind={"maybe": "extra"})
    extra: float | None = param(None)


@dataclass
class Leaf:
    size: float = param(1.0)


@dataclass
class Mid:
    size: float = param(2.0)
    leaf: Leaf = group(Leaf, bind={"size": "size"})


@dataclass
class Root:
    size: float = param(9.0)
    mid: Mid = group(Mid, bind={"size": "size"})
    off: Mid | None = group(Mid, enabled=False, bind={"size": "size"})


def test_validate_bindings_names_a_bad_source() -> None:
    with pytest.raises(ValueError, match=r"Missing\.child: bind 'size' to 'sise': Missing has no field 'sise'"):
        validate_bindings(Missing)
    with pytest.raises(ValueError, match="the source is str, the target float"):
        validate_bindings(WrongType)
    with pytest.raises(ValueError, match="the source can be None but Child.size cannot"):
        validate_bindings(Nullable)
    validate_bindings(NullableToNullable)


def test_apply_bindings_runs_outer_levels_first() -> None:
    validate_bindings(Root)
    plain = Root()
    assert (plain.mid.size, plain.mid.leaf.size) == (2.0, 1.0)

    bound = apply_bindings(plain)
    assert (bound.mid.size, bound.mid.leaf.size) == (9.0, 9.0)
    assert bound.off is None
    assert plain.mid.leaf.size == 1.0, "apply_bindings must not change the instance it is given"


def test_params_for_layers_presets_like_the_app_then_binds(library: ModuleType) -> None:
    hook = params_for(library.HookParams, preset="big")
    assert hook.reach == 50.0 and isinstance(hook.reach, float)
    assert (hook.profile.width, hook.profile.slot) == (20.0, 6.0)
    # The lug's own "tight" preset, then the hook preset's value, then the bound profile.
    assert (hook.lug.clearance, hook.lug.head) == (0.4, 4)
    assert hook.lug.profile == hook.profile

    plain = library.HookParams()
    assert plain.lug.profile.width == 15.0 and plain.profile.width == 15.0

    small = params_for(library.HookParams, preset="small")
    assert small.reach == 20.0 and small.lug.profile == small.profile


def test_params_for_overrides_and_errors(library: ModuleType) -> None:
    p20 = params_for(library.ProfileParams, preset="p20")
    hook = params_for(library.HookParams, profile=p20, lug={"clearance": 0.3}, reach=40)
    assert hook.lug.profile == p20 and hook.lug.clearance == 0.3 and hook.reach == 40.0
    assert isinstance(hook.reach, float)

    with pytest.raises(ValueError, match=r"HookParams has no preset 'huge' \(its presets: big, small\)"):
        params_for(library.HookParams, preset="huge")
    with pytest.raises(TypeError, match="unknown field"):
        params_for(library.HookParams, reech=1)
    with pytest.raises(ValueError, match="needs preset=<key>"):
        params_for(library.ProfileParams)


def test_bind_metadata_reaches_the_class(library: ModuleType) -> None:
    lug_field = next(f for f in fields(library.HookParams) if f.name == "lug")
    assert lug_field.metadata["bind"] == {"profile": "profile"}
    assert set(lug_field.metadata["hidden_fields"]) == {"head", "profile"}
