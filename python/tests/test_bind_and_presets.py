"""group(bind=...) and load_preset, on a small library written to disk."""

from __future__ import annotations

import importlib
import json
import sys
from dataclasses import dataclass, fields, replace
from pathlib import Path
from types import ModuleType

import pytest

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

from slidercad import group, load_preset, param
from slidercad.bindings import validate_bindings

PROFILE = """\
from __future__ import annotations
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class ProfileSpecParams:
    width: float = param(unit="mm")
    slot: float = param(unit="mm")
"""

LUG = """\
from __future__ import annotations
__role__ = "component"
from dataclasses import dataclass
from slidercad import group, param
from profile_spec.profile_spec import ProfileSpecParams

@dataclass
class LugParams:
    profile: ProfileSpecParams = group(ProfileSpecParams, preset="p15")
    clearance: float = param(0.2, unit="mm")
    head: float = param(3.0, unit="mm")
"""

HOOK = """\
from __future__ import annotations
from dataclasses import dataclass
from slidercad import group, param
from profile_spec.profile_spec import ProfileSpecParams
from lug.lug import LugParams

@dataclass
class HookParams:
    profile: ProfileSpecParams = group(ProfileSpecParams, preset="p15")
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
    # Building one reports the same problem, so a script sees what the app would.
    with pytest.raises(ValueError, match="Missing has no field 'sise'"):
        Missing()


def test_building_a_class_binds_outer_levels_first() -> None:
    root = Root()
    assert (root.mid.size, root.mid.leaf.size) == (9.0, 9.0)
    assert root.off is None

    root = Root(size=4.0)
    assert (root.mid.size, root.mid.leaf.size) == (4.0, 4.0)
    # A value passed for a bound field loses to its source, as in the app.
    assert Root(size=4.0, mid=Mid(size=1.0)).mid.size == 4.0

    root = replace(root, size=7.0)
    assert (root.mid.size, root.mid.leaf.size) == (7.0, 7.0)
    assert Root(off=Mid()).off.leaf.size == 9.0
    assert Mid().leaf.size == 2.0, "a class with no parent binds from its own fields"


def test_binding_keeps_the_authors_post_init_and_frozen_classes() -> None:
    @dataclass
    class Base:
        size: float = param(3.0)

        def __post_init__(self) -> None:
            self.base_ran = True

    @dataclass
    class Own(Base):
        leaf: Leaf = group(Leaf, bind={"size": "size"})

        def __post_init__(self) -> None:
            self.seen = self.leaf.size  # runs after binding

    @dataclass
    class Inherits(Base):
        leaf: Leaf = group(Leaf, bind={"size": "size"})

    @dataclass(frozen=True)
    class Frozen:
        size: float = param(5.0)
        leaf: Leaf = group(Leaf, bind={"size": "size"})

    assert Own().seen == 3.0
    inherits = Inherits()
    assert inherits.base_ran and inherits.leaf.size == 3.0
    assert Frozen().leaf.size == 5.0


def test_load_preset_layers_presets_like_the_app(library: ModuleType) -> None:
    hook = load_preset(library.HookParams, "big")
    assert hook.reach == 50.0 and isinstance(hook.reach, float)
    assert (hook.profile.width, hook.profile.slot) == (20.0, 6.0)
    # The lug's own "tight" preset, then the hook preset's value, then the bound profile.
    assert (hook.lug.clearance, hook.lug.head) == (0.4, 4)
    assert hook.lug.profile == hook.profile

    small = load_preset(library.HookParams, "small")
    assert small.reach == 20.0 and small.lug.profile == small.profile
    assert load_preset(library.HookParams, "base") == library.HookParams()

    p20 = load_preset(library.ProfileSpecParams, "p20")
    hook = library.HookParams(profile=p20)
    assert hook.lug.profile == p20


def test_load_preset_names_the_presets_a_class_has(library: ModuleType) -> None:
    with pytest.raises(ValueError, match=r"HookParams has no preset 'huge' \(its presets: big, small\)"):
        load_preset(library.HookParams, "huge")
    with pytest.raises(ValueError, match="no preset 'base'"):
        load_preset(library.ProfileSpecParams, "base")


def test_bind_metadata_reaches_the_class(library: ModuleType) -> None:
    lug_field = next(f for f in fields(library.HookParams) if f.name == "lug")
    assert lug_field.metadata["bind"] == {"profile": "profile"}
    assert set(lug_field.metadata["hidden_fields"]) == {"head", "profile"}
