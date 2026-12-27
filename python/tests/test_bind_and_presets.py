"""group(bind=...) and load_preset, on a small library written to disk."""

from __future__ import annotations

import copy
import enum
import importlib
import json
import pickle
import sys
from dataclasses import InitVar, asdict, dataclass, fields, make_dataclass, replace
from pathlib import Path
from types import ModuleType
from typing import Any

import pytest

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

from slidercad import group, load_preset, param, param_list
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


@dataclass
class Mount:
    style: str = param("flush")
    offset: float = param(1.0)


@dataclass
class Plate:
    style: str = param("flush")
    size: float | None = param(None)


@dataclass
class Sources:
    """Bindings from a sibling group's field, from a group that can be off, and from a nullable field."""

    mount: Mount = group(Mount)
    opt_mid: Mid | None = group(Mid, enabled=False)
    extra: float | None = param(None)
    reach: float = param(1.0)
    plate: Plate = group(Plate, bind={"style": "mount.style", "size": "opt_mid.size"})
    child: Child = group(Child, bind={"maybe": "extra"})


@dataclass
class Forward:
    size: float = param(3.0)
    first: Leaf = group(Leaf, bind={"size": "size"})
    second: Leaf = group(Leaf, bind={"size": "first.size"})
    third: Leaf = group(Leaf, bind={"size": "second.size"})


@dataclass
class Reverse:
    third: Leaf = group(Leaf, bind={"size": "second.size"})
    second: Leaf = group(Leaf, bind={"size": "first.size"})
    first: Leaf = group(Leaf, bind={"size": "size"})
    size: float = param(3.0)


@dataclass(slots=True)
class Slotted:
    mid: Mid = group(Mid, bind={"size": "size"})
    size: float = param(6.0)


def test_assigning_a_source_binds_again_at_every_level() -> None:
    root = Root(off=Mid())
    root.size = 5.0
    assert (root.mid.size, root.mid.leaf.size) == (5.0, 5.0)
    assert (root.off.size, root.off.leaf.size) == (5.0, 5.0)

    sources = Sources()
    sources.mount = Mount(style="proud")
    assert sources.plate.style == "proud"


def test_assigning_a_bound_group_binds_it() -> None:
    root = Root()
    root.mid = Mid(size=1.0)
    assert (root.mid.size, root.mid.leaf.size) == (9.0, 9.0)
    root.off = Mid()
    assert (root.off.size, root.off.leaf.size) == (9.0, 9.0)
    root.off = None
    root.size = 4.0
    assert root.off is None and root.mid.size == 4.0

    mine = Mid(size=1.0)
    root.mid = mine
    assert mine.size == 1.0, "the caller's own instance keeps its value"


def test_a_source_that_can_be_none_follows_both_ways() -> None:
    sources = Sources()
    assert sources.child.maybe is None and sources.plate.size is None
    sources.extra = 2.0
    sources.opt_mid = Mid(size=8.0)
    assert (sources.child.maybe, sources.plate.size) == (2.0, 8.0)
    sources.extra = None
    sources.opt_mid = None
    assert sources.child.maybe is None and sources.plate.size is None


def test_changing_a_source_group_in_place_waits_for_the_next_assignment() -> None:
    sources = Sources()
    sources.mount.style = "proud"
    assert sources.plate.style == "flush"
    sources.mount = sources.mount
    assert sources.plate.style == "proud"


@pytest.mark.parametrize("cls", [Forward, Reverse])
def test_a_group_can_bind_to_a_bound_sibling_in_any_order(cls: type) -> None:
    params = cls()
    assert (params.first.size, params.second.size, params.third.size) == (3.0, 3.0, 3.0)
    params.size = 8.0
    assert (params.first.size, params.second.size, params.third.size) == (8.0, 8.0, 8.0)
    params.first = Leaf(1.0)
    params.third = Leaf(1.0)
    assert (params.first.size, params.second.size, params.third.size) == (8.0, 8.0, 8.0)
    params = replace(params, size=2.0)
    assert (params.first.size, params.second.size, params.third.size) == (2.0, 2.0, 2.0)


def test_circular_bindings_end() -> None:
    @dataclass
    class Circular:
        a: Leaf = group(Leaf, bind={"size": "b.size"})
        b: Leaf = group(Leaf, bind={"size": "a.size"})

    params = Circular()
    assert params.a.size == params.b.size == 1.0
    params.a = Leaf(size=5.0)
    assert params.a.size == params.b.size


def test_only_an_assignment_a_binding_needs_rebuilds_a_group() -> None:
    built: list[float] = []

    @dataclass
    class Counted:
        size: float = param(1.0)

        def __post_init__(self) -> None:
            built.append(self.size)

    @dataclass
    class Owner:
        size: float = param(2.0)
        other: float = param(0.0)
        child: Counted = group(Counted, bind={"size": "size"})

    Owner()
    built.clear()
    owner = Owner()
    assert built == [1.0, 2.0], "the default, then bound once"
    child = owner.child
    built.clear()
    owner.other = 5.0
    owner.size = owner.size
    owner.note = "not a field"  # type: ignore[attr-defined]
    assert built == [] and owner.child is child
    owner.size = 3.0
    assert built == [3.0]


def test_slots_copies_and_dataclass_helpers_are_unaffected() -> None:
    params = Slotted()
    params.size = 3.0
    assert (params.mid.size, params.mid.leaf.size) == (3.0, 3.0)
    assert not hasattr(params, "__dict__")

    for original in (params, Root(size=3.0)):
        for made in (copy.copy(original), copy.deepcopy(original), pickle.loads(pickle.dumps(original))):
            assert made == original and repr(made) == repr(original)
            made.size = 7.0
            assert made.mid.leaf.size == 7.0 and original.mid.leaf.size == 3.0
        assert copy.copy(original).mid is original.mid
    assert asdict(params) == {"mid": {"size": 3.0, "leaf": {"size": 3.0}}, "size": 3.0}
    assert replace(params, size=1.0).mid.size == 1.0
    assert vars(Root()).keys() == {"size", "mid", "off"}


def test_frozen_classes_bind_when_built_and_still_refuse_assignment() -> None:
    @dataclass(frozen=True, slots=True)
    class Frozen:
        size: float = param(5.0)
        leaf: Leaf = group(Leaf, bind={"size": "size"})

    for frozen in (Frozen(), Frozen()):
        assert frozen.leaf.size == 5.0
        with pytest.raises(AttributeError):
            frozen.size = 1.0  # type: ignore[misc]
    assert replace(frozen, size=2.0).leaf.size == 2.0


@pytest.mark.parametrize("parent_first", [True, False])
def test_subclasses_bind_whichever_class_is_built_first(parent_first: bool) -> None:
    @dataclass
    class Base:
        size: float = param(3.0)
        leaf: Leaf = group(Leaf, bind={"size": "size"})

    @dataclass
    class Plain(Base):
        extra: float = param(1.0)

    @dataclass
    class Adds(Base):
        width: float = param(4.0)
        wide: Leaf = group(Leaf, bind={"size": "width"})

    if parent_first:
        Base()
    plain, adds = Plain(size=2.0), Adds(size=2.0)
    base = Base()
    assert (plain.leaf.size, adds.leaf.size, adds.wide.size) == (2.0, 2.0, 4.0)
    plain.size = adds.size = base.size = 6.0
    adds.width = 7.0
    assert (plain.leaf.size, adds.leaf.size, adds.wide.size, base.leaf.size) == (6.0, 6.0, 7.0, 6.0)
    assert Adds(size=1.0).leaf.size == 1.0


def test_the_authors_own_hooks_run_and_their_assignments_bind() -> None:
    assigned: list[str] = []

    @dataclass
    class Authored:
        size: float = param(3.0)
        leaf: Leaf = group(Leaf, bind={"size": "size"})
        scale: InitVar[float] = 1.0

        def __post_init__(self, scale: float) -> None:
            self.size = self.size * scale

        def __setattr__(self, name: str, value: Any) -> None:
            assigned.append(name)
            super().__setattr__(name, value)

    for _ in range(2):  # the first instance is built before the class has its hooks
        params = Authored(scale=2.0)
        assert (params.size, params.leaf.size) == (6.0, 6.0)
    assigned.clear()
    params.size = 1.0
    assert params.leaf.size == 1.0
    assert assigned == ["size"]


def test_a_failed_build_leaves_no_trace() -> None:
    @dataclass
    class Picky:
        size: float = param(3.0)
        leaf: Leaf = group(Leaf, bind={"size": "size"})

        def __post_init__(self) -> None:
            if self.size < 0:
                raise ValueError("negative")

    Picky()
    for _ in range(3):
        with pytest.raises(ValueError, match="negative"):
            Picky(size=-1.0)
        with pytest.raises(TypeError):
            Picky(nope=1)  # type: ignore[call-arg]
        params = Picky()  # may reuse the failed instance's id
        params.size = 4.0
        assert params.leaf.size == 4.0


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


def test_load_preset_overrides_bind_and_keep_what_they_leave_out(library: ModuleType) -> None:
    hook = load_preset(library.HookParams, "big", reach=12, lug={"clearance": 1})
    assert (hook.reach, hook.lug.clearance, hook.lug.head) == (12.0, 1.0, 4)
    assert isinstance(hook.reach, float) and isinstance(hook.lug.clearance, float)
    assert hook.profile.width == 20.0

    p15 = load_preset(library.ProfileSpecParams, "p15")
    hook = load_preset(library.HookParams, "big", profile=p15)
    assert hook.profile == hook.lug.profile == p15
    hook = load_preset(library.HookParams, "big", profile={"slot": 7})
    assert (hook.lug.profile.width, hook.lug.profile.slot) == (20.0, 7.0)
    # A value for a bound field loses to its source, as it does when a class is built.
    assert load_preset(library.HookParams, "big", lug={"profile": p15}).lug.profile.width == 20.0

    assert load_preset(library.ProfileSpecParams, "p15", slot=4.0) == library.ProfileSpecParams(15.0, 4.0)


def test_load_preset_overrides_reject_what_they_cannot_use(library: ModuleType) -> None:
    where = r"load_preset\(HookParams, \.\.\.\)"
    with pytest.raises(ValueError, match=rf"Unknown field\(s\) in {where}: rech \(valid fields: lug, profile, reach\)"):
        load_preset(library.HookParams, "big", rech=1.0)
    with pytest.raises(ValueError, match=rf"in {where}: lug\.heda \(valid fields: clearance, head, profile\)"):
        load_preset(library.HookParams, "big", lug={"heda": 1.0})
    with pytest.raises(ValueError, match=r"in load_preset\(ProfileSpecParams, \.\.\.\): slots"):
        load_preset(library.ProfileSpecParams, "p15", slots=1.0)
    with pytest.raises(TypeError, match=r"'lug' is a group.*not str.*load_preset\(LugParams, <key>\)"):
        load_preset(library.HookParams, "big", lug="tight")
    with pytest.raises(TypeError, match=r"'lug\.profile' is a group.*not int"):
        load_preset(library.HookParams, "big", lug={"profile": 5})
    with pytest.raises(TypeError, match=r"'lug' is not optional, so it cannot be None"):
        load_preset(library.HookParams, "big", lug=None)


class Finish(enum.Enum):
    MATTE = "matte"
    GLOSS = "gloss"


@dataclass
class Hole:
    x: float = param(0.0)
    d: float = param(3.0)


@dataclass
class NeedsSize:
    size: float
    depth: float = 1.0


@dataclass
class Everything:
    finish: Finish = param(Finish.MATTE)
    grid: tuple[int, int] = param((1, 1))
    count: int = param(1)
    solid: bool = param(True)
    holes: list[Hole] = param_list(lambda: [Hole()])
    size: float = param(9.0)
    mid: Mid | None = group(Mid, enabled=False, bind={"size": "size"})
    needs: NeedsSize | None = None
    cls: str = param("a")
    key: str = param("b")
    overrides: str = param("c")
    self: str = param("d")


def test_load_preset_overrides_take_json_like_values() -> None:
    made = load_preset(Everything, "base", finish="gloss", grid=[2, 3], count=4, holes=[{"x": 5}, Hole(d=1.0)])
    assert (made.finish, made.grid, made.count) == (Finish.GLOSS, (2, 3), 4)
    assert made.holes == [Hole(x=5.0), Hole(d=1.0)] and isinstance(made.holes[0].x, float)
    assert load_preset(Everything, "base", finish=Finish.GLOSS, solid=False).solid is False
    with pytest.raises(ValueError, match=r"holes\[0\]\.y \(valid fields: d, x\)"):
        load_preset(Everything, "base", holes=[{"y": 1}])
    with pytest.raises(TypeError, match=r"'holes\[0\]' is not optional, so it cannot be None"):
        load_preset(Everything, "base", holes=[None])


def test_load_preset_overrides_can_be_named_like_its_own_parameters() -> None:
    made = load_preset(Everything, "base", cls="1", key="2", overrides="3", self="4")
    assert (made.cls, made.key, made.overrides, made.self) == ("1", "2", "3", "4")


def test_load_preset_overrides_switch_an_optional_group_on_and_off(library: ModuleType) -> None:
    for mid in ({}, {"size": 1.0}, {"leaf": {"size": 1.0}}, Mid()):
        made = load_preset(Everything, "base", mid=mid)
        assert (made.mid.size, made.mid.leaf.size) == (9.0, 9.0)
    assert load_preset(Everything, "base", mid=Mid(), size=4).mid.size == 4.0
    assert load_preset(Everything, "base", mid=None).mid is None

    assert load_preset(Everything, "base", needs={"size": 2}).needs == NeedsSize(2.0, 1.0)
    with pytest.raises(ValueError, match="'needs' has no value yet, so its NeedsSize needs size"):
        load_preset(Everything, "base", needs={"depth": 2.0})

    lug, spec = library.LugParams, library.ProfileSpecParams
    off = make_dataclass(
        "off",
        [
            ("lug", lug | None, group(lug, enabled=False, preset="tight", params={"head": 7.0})),
            ("spec", spec | None, group(spec, enabled=False, preset="p20")),
        ],
    )
    made = load_preset(off, "base", lug={"profile": {"slot": 1}}, spec={"slot": 5})
    assert (made.lug.clearance, made.lug.head, made.lug.profile.width) == (0.1, 7.0, 15.0)
    assert (made.spec.width, made.spec.slot) == (20.0, 5.0)
