"""Links to variables in the preset engine: whose they are, what replaces them, and what a save stores.

A box of the library ``shop`` holds a clip of the library ``parts``, directly or inside an arm of ``parts``.
"""

from __future__ import annotations

import copy
from typing import Any

import pytest
from preset_data import changed, field, group
from slidercad.presets import (
    LinkError,
    PreparedSave,
    Resolved,
    Resolver,
    Variables,
    base_links,
    linkable_field_types,
    prepare_save,
)

Data = dict[str, Any]

# The same name in two libraries, and a library value that the user has changed.
LIBRARY = {"shop": {"play": 1.0, "wall": 2.0}, "parts": {"play": 5.0, "holes": 3.0, "part": 0.5}}
USER = {**LIBRARY, "parts": {**LIBRARY["parts"], "play": 6.0}}


def see(effective: Data = LIBRARY, library: Data = LIBRARY) -> Variables:
    return Variables("shop", effective=effective, library=library)


def clip_fields(prefix: str = "", **extra: Data) -> list[Data]:
    """The fields of a clip, each with what ``extra`` adds to it."""
    kinds = {"length": "float", "width": "float", "count": "int"}
    return [field(prefix + name, type=kind, **extra.get(name, {})) for name, kind in kinds.items()]


CLIP = {"length": 4.0, "width": 10.0, "count": 2}
ARM = {"reach": 50.0, "clip": CLIP}


def clip_group(path: str, **extra: Any) -> Data:
    return group(path, clip_fields(f"{path}."), **{"component_id": "parts/clip", "group_defaults": CLIP, **extra})


COMPONENTS: Data = {
    "parts/clip": {
        "library_id": "parts",
        "defaults": CLIP,
        "fields": clip_fields(),
        "presets": [
            {"key": "base", "links": {"length": "play"}},
            {"key": "wide", "params": {"width": 20.0}, "links": {"count": "holes"}},
            {"key": "long", "params": {"length": 30.0}},
        ],
    },
    "parts/arm": {
        "library_id": "parts",
        "defaults": ARM,
        "fields": [field("reach", type="float"), clip_group("clip", component_preset="wide")],
        "presets": [
            {"key": "base", "links": {"reach": "play"}},
            {"key": "plain", "component_presets": {"clip": "base"}},
        ],
    },
}


class Box:
    """A model with a ``size`` and the given groups, which its library's Base may link."""

    def __init__(self, *groups: Data, base: Data | None = None, **defaults: Any) -> None:
        self.fields = [field("size", type="float"), *groups]
        self.defaults = {"size": 40.0, **defaults}
        self.base = base or {}

    def resolve(self, preset: Data | None = None, variables: Variables | None = None) -> Resolved:
        resolver = Resolver(COMPONENTS, variables or see())
        return resolver.resolve(resolver.model(self.defaults, self.fields, self.base), preset)

    def save(self, current: Data, links: Data, variables: Variables | None = None, **options: Any) -> PreparedSave:
        picks = options.pop("picks", {})
        seen = variables or see()
        return prepare_save(
            self.defaults, self.fields, COMPONENTS, current, picks, links, base=self.base, variables=seen, **options
        )


def clip_box(base: Data | None = None, clip: Data = CLIP, **extra: Any) -> Box:
    return Box(clip_group("clip", **extra), base=base, clip=clip)


def stored(saved: PreparedSave) -> Data:
    """The preset that Go writes for a prepared save, with the number of a field only where it has no link."""
    params = changed(saved.params, saved.baseline, saved.keep)
    for path in saved.links:
        parent, _, leaf = path.rpartition(".")
        inside = params.get(parent, {}) if parent else params
        inside.pop(leaf, None)
        if parent and not inside:
            params.pop(parent, None)
    return {"component_presets": saved.component_presets, "params": params, "links": saved.links}


# --- A preset's own links ---------------------------------------------------------------------------------------------

OWN_FIELDS = [
    field("width", type="float"),
    field("count", type="int"),
    field("label", type="str"),
    field("items", type="list"),
    field("secret", type="float", hidden=True),
    group(
        "lid",
        [field("lid.lip", type="float"), field("lid.width", type="float")],
        nullable=True,
        group_defaults={"lip": 1.0, "width": 40.0},
        bind={"width": "width"},
    ),
    group("screw", [field("screw.d", type="float")], component_id="shop/screw", component_role="spec"),
]
OWN_DEFAULTS = {
    "width": 40.0,
    "count": 2,
    "label": "box",
    "items": [1.0],
    "secret": 5.0,
    "lid": {"lip": 1.0, "width": 40.0},
    "screw": {"d": 3.0},
}


def resolve_own(preset: Data, numbers: Data, defaults: Data = OWN_DEFAULTS) -> Resolved:
    resolver = Resolver({}, Variables("shop", effective={"shop": numbers}))
    return resolver.resolve(resolver.model(defaults, OWN_FIELDS), preset)


def test_links_come_before_bind_and_an_int_field_takes_a_whole_number() -> None:
    assert linkable_field_types(OWN_FIELDS) == {"width": "float", "count": "int", "lid.lip": "float"}

    links = {"width": "my_width", "count": "my_count", "lid.lip": "gap"}
    resolved = resolve_own({"links": links}, {"my_width": 55.5, "my_count": 4.0, "gap": 0.15})
    assert resolved.values["width"] == 55.5
    assert resolved.values["count"] == 4 and isinstance(resolved.values["count"], int)
    assert resolved.values["lid"] == {"lip": 0.15, "width": 55.5}, "the bound width follows the linked one"
    assert resolved.links == links
    assert resolved.problems == []


def test_a_number_or_a_group_that_is_off_replaces_the_links_below() -> None:
    preset = {
        "links": {"width": "my_width", "lid.lip": "gap"},
        "user_layer": {"params": {"width": 70.0, "lid": None}},
    }
    resolved = resolve_own(preset, {"my_width": 55.5})  # what is replaced may well be broken
    assert resolved.values["width"] == 70.0 and resolved.values["lid"] is None
    assert resolved.links == {} and resolved.problems == []


@pytest.mark.parametrize(
    ("numbers", "reason"),
    [
        ({"n": 2.5}, "Integer field 'count' cannot link to non-integer variable 'n' (2.5)"),
        ({}, "Field 'count' links to unknown variable 'n'"),
        ({"n": float("nan")}, "Variable 'n' linked to 'count' must be a finite number"),
    ],
)
def test_a_link_that_cannot_be_used_keeps_the_value_below_and_says_why(numbers: Data, reason: str) -> None:
    resolved = resolve_own({"links": {"count": "n"}}, numbers)
    assert resolved.values["count"] == 2
    assert resolved.links == {"count": "n"}
    assert resolved.problems == [reason]


def test_a_broken_link_falls_back_to_the_link_below_it() -> None:
    preset = {"links": {"width": "good"}, "user_layer": {"links": {"width": "gone"}}}
    assert resolve_own(preset, {"good": 55.5}).values["width"] == 55.5


def test_links_that_a_preset_cannot_have_are_reported() -> None:
    wrong = {
        "width": "w",
        "label": "w",
        "items": "w",
        "secret": "w",
        "lid.width": "w",
        "screw.d": "w",
        "ghost": "w",
        "count": "parts/holes",
        "lid.lip": 3,
    }
    resolved = resolve_own({"params": {"width": 10.0}, "links": wrong}, {"w": 55.5})
    problems = "\n".join(resolved.problems)
    for reason in (
        "Field 'width' cannot have both a value in 'params' and a variable link in the same layer",
        "Field 'label' cannot be linked: type 'str' is not numeric",
        "Field 'items' cannot be linked: list fields",
        "Field 'secret' cannot be linked: hidden parameter",
        "Field 'lid.width' cannot be linked: driven by bind=",
        "Field 'screw.d' cannot be linked: spec fields",
        "Field 'ghost' cannot be linked: unknown parameter",
        "Link for 'count' must name a variable of the preset's own library, not 'parts/holes'",
        "Link for 'lid.lip' must name a variable",
    ):
        assert reason in problems
    assert resolved.values == {**OWN_DEFAULTS, "width": 55.5, "lid": {"lip": 1.0, "width": 55.5}}


def test_a_presets_link_inside_a_group_that_is_off_turns_it_on() -> None:
    off = {**OWN_DEFAULTS, "lid": None}
    resolved = resolve_own({"links": {"lid.lip": "gap"}}, {"gap": 0.15}, off)
    assert resolved.values["lid"] == {"lip": 0.15, "width": 40.0}
    assert resolved.links == {"lid.lip": "gap"}


# --- Links of Base and of components ----------------------------------------------------------------------------------


def test_each_link_means_the_variable_of_the_library_that_made_it() -> None:
    resolved = clip_box(base={"size": "play"}).resolve()
    assert resolved.values == {"size": 1.0, "clip": {**CLIP, "length": 5.0}}
    assert resolved.links == {"size": "play", "clip.length": "parts/play"}


def test_base_links_are_under_every_preset_until_a_number_replaces_them() -> None:
    box = clip_box(base={"size": "play"})
    assert box.resolve({"key": "base", "links": {"size": "play"}}) == box.resolve()

    named = box.resolve({"key": "other", "params": {"clip": {"width": 12.0}}})
    assert named.values == {"size": 1.0, "clip": {"length": 5.0, "width": 12.0, "count": 2}}
    assert named.links == {"size": "play", "clip.length": "parts/play"}

    numbers = box.resolve({"key": "other", "params": {"size": 1.0, "clip": {"length": 5.0}}})
    assert numbers.values == box.resolve().values
    assert numbers.links == {}


def test_a_component_picked_by_a_preset_brings_its_links() -> None:
    box = clip_box(base={"clip.width": "wall"})
    assert box.resolve().links == {"clip.length": "parts/play", "clip.width": "wall"}

    wide = box.resolve({"component_presets": {"clip": "wide"}})
    assert wide.values["clip"] == {"length": 5.0, "width": 20.0, "count": 3}
    assert wide.links == {"clip.length": "parts/play", "clip.count": "parts/holes"}, "the pick replaces Base's link"

    assert box.resolve({"component_presets": {"clip": "long"}}).links == {}
    under_user = {"component_presets": {"clip": "long"}, "user_layer": {"component_presets": {"clip": "wide"}}}
    assert box.resolve(under_user) == wide


def test_the_declared_component_preset_gives_its_links() -> None:
    box = clip_box(clip={**CLIP, "width": 20.0, "count": 3}, component_preset="wide")
    assert box.resolve().links == {"clip.length": "parts/play", "clip.count": "parts/holes"}


@pytest.mark.parametrize(
    ("length", "is_linked"),
    [
        (4.0, True),  # the component's literal, though the variable has moved on
        (5.0, True),  # what the library's variable gives
        (6.0, False),  # a number of the model's own, though the user's variable happens to be the same
        (9.0, False),
    ],
)
def test_a_number_of_the_models_own_is_not_linked(length: float, is_linked: bool) -> None:
    resolved = clip_box(clip={**CLIP, "length": length}).resolve(variables=see(USER))
    assert resolved.links == ({"clip.length": "parts/play"} if is_linked else {})
    assert resolved.values["clip"]["length"] == (6.0 if is_linked else length)


@pytest.mark.parametrize("length", [4.0, 5.0])
def test_a_field_set_by_group_params_is_not_linked_even_when_equal(length: float) -> None:
    box = clip_box(clip={**CLIP, "length": length}, set_params=["length"])
    assert box.resolve().links == {}
    assert box.resolve().values["clip"]["length"] == length
    # Only a pick, which replaces what params= says of a visible field, brings the component's link.
    assert box.resolve({"component_presets": {"clip": "base"}}).links == {"clip.length": "parts/play"}


def arm_group(**extra: Any) -> Data:
    children = [field("arm.reach", type="float"), clip_group("arm.clip", component_preset="wide")]
    return group("arm", children, component_id="parts/arm", group_defaults=ARM, **extra)


def test_links_come_through_two_levels_of_components() -> None:
    box = Box(arm_group(), arm=ARM)
    resolved = box.resolve()
    assert resolved.values["arm"] == {"reach": 5.0, "clip": {"length": 5.0, "width": 10.0, "count": 3}}
    wide = {"arm.clip.length": "parts/play", "arm.clip.count": "parts/holes"}
    assert resolved.links == {"arm.reach": "parts/play", **wide}

    plain = box.resolve({"component_presets": {"arm": "plain"}})
    assert plain.links == {"arm.reach": "parts/play", "arm.clip.length": "parts/play"}

    own = Box(arm_group(set_params=["clip.length"]), arm=ARM).resolve()
    assert own.links == {"arm.reach": "parts/play", "arm.clip.count": "parts/holes"}


def test_base_links_wait_in_a_group_that_is_off() -> None:
    box = Box(clip_group("clip", nullable=True), base={"clip.width": "wall"}, clip=None)
    assert box.resolve().values["clip"] is None and box.resolve().links == {}

    on = box.resolve({"params": {"clip": {}}})
    assert on.values["clip"] == {"length": 5.0, "width": 2.0, "count": 2}
    assert on.links == {"clip.length": "parts/play", "clip.width": "wall"}

    off_in_arm = {**ARM, "clip": None}
    arm = Box(arm_group(), arm=off_in_arm)
    assert arm.resolve().links == {"arm.reach": "parts/play"}
    again = arm.resolve({"params": {"arm": {"clip": {}}}})
    assert again.links["arm.clip.length"] == "parts/play"


def test_a_hidden_field_follows_its_variable_without_showing_a_link() -> None:
    hidden = group(
        "clip", clip_fields("clip.", length={"hidden": True}), component_id="parts/clip", group_defaults=CLIP
    )
    resolved = Box(hidden, clip=CLIP).resolve(variables=see(USER))
    assert resolved.values["clip"]["length"] == 6.0
    assert resolved.links == {}
    assert resolved.hidden_links == resolved.overridden == {"clip.length": "parts/play"}


def test_bind_replaces_a_components_link() -> None:
    bound = group(
        "clip",
        clip_fields("clip.", length={"hidden": True}),
        component_id="parts/clip",
        group_defaults=CLIP,
        bind={"length": "size"},
    )
    resolved = Box(bound, clip=CLIP).resolve(variables=see(USER))
    assert resolved.values["clip"]["length"] == 40.0
    assert resolved.links == resolved.hidden_links == resolved.overridden == {}


def test_a_component_that_reaches_itself_ends() -> None:
    components = copy.deepcopy(COMPONENTS)
    components["parts/clip"]["fields"].append(group("clip", clip_fields("clip."), component_id="parts/clip"))
    components["parts/clip"]["defaults"] = {**CLIP, "clip": {**CLIP, "clip": None}}
    resolver = Resolver(components, see())
    resolved = resolver.resolve_component("parts/clip", "base")
    assert resolved.links == {"length": "parts/play"}


def test_a_component_alone_is_seen_from_the_models_library() -> None:
    resolver = Resolver(COMPONENTS, see())
    assert resolver.resolve_component("parts/clip", "wide").links == {"length": "parts/play", "count": "parts/holes"}
    own = Resolver(COMPONENTS, Variables("parts", effective=LIBRARY, library=LIBRARY))
    assert own.resolve_component("parts/clip", "wide").links == {"length": "play", "count": "holes"}


def test_only_a_librarys_own_links_count_as_overridden() -> None:
    box = clip_box(base={"size": "play"})
    mine = see({"shop": {**LIBRARY["shop"], "wall": 9.0, "mine": 7.0}, "parts": USER["parts"]})
    preset = {
        "links": {"clip.width": "wall"},
        "user_layer": {"links": {"size": "wall"}},
    }
    resolved = box.resolve(preset, mine)
    assert resolved.values == {"size": 9.0, "clip": {"length": 6.0, "width": 9.0, "count": 2}}
    assert resolved.overridden == {"clip.width": "wall", "clip.length": "parts/play"}, "size is the user's own link"

    assert box.resolve({**preset, "source": "user"}, mine).overridden == {"clip.length": "parts/play"}
    # The same value is no change, and neither is a variable the library does not have.
    assert box.resolve({"links": {"size": "mine"}}, mine).overridden == {"clip.length": "parts/play"}
    assert box.resolve(preset).overridden == {}


def test_the_users_changes_to_a_components_preset_are_not_in_the_models_defaults() -> None:
    components = copy.deepcopy(COMPONENTS)
    components["parts/clip"]["presets"][1]["user_layer"] = {"links": {"width": "holes"}}
    box = clip_box(clip={**CLIP, "width": 20.0, "count": 3}, component_preset="wide")
    resolver = Resolver(components, see())
    model = resolver.model(box.defaults, box.fields)
    assert "clip.width" not in resolver.resolve(model, None).links
    assert resolver.resolve(model, {"component_presets": {"clip": "wide"}}).links["clip.width"] == "parts/holes"


def test_base_links_reads_only_a_base_entry() -> None:
    assert base_links([{"key": "a", "links": {"x": "v"}}]) == {}
    assert base_links([{"key": "base", "links": {"x": "v"}}]) == {"x": "v"}
    assert base_links([{"key": "base", "links": ["x"]}]) == base_links(None) == {}


# --- Saving -----------------------------------------------------------------------------------------------------------


def test_a_link_that_is_there_already_is_not_stored_again() -> None:
    box = clip_box(base={"size": "play"})
    shown = box.resolve()
    saved = box.save({**shown.values, "clip": {**shown.values["clip"], "width": 12.0}}, shown.links)
    assert stored(saved) == {"component_presets": {}, "params": {"clip": {"width": 12.0}}, "links": {}}
    assert saved.keep == []


@pytest.mark.parametrize("scope", ["user", "library"])
def test_unlinking_keeps_the_number_even_when_it_is_the_same(scope: str) -> None:
    box = clip_box(base={"size": "play"})
    shown = box.resolve()
    saved = box.save(shown.values, {"size": "play"}, to_library=scope == "library")
    assert saved.keep == ["clip.length"]
    assert stored(saved)["params"] == {"clip": {"length": 5.0}}
    again = box.resolve(stored(saved))
    assert again.values == shown.values and again.links == {"size": "play"}


def test_nothing_of_the_users_gets_into_a_library_save() -> None:
    box = clip_box(base={"size": "play"})
    mine = see({"shop": {"play": 11.0, "wall": 22.0}, "parts": USER["parts"]})
    shown = box.resolve({"links": {"clip.width": "wall"}}, mine)
    assert shown.values == {"size": 11.0, "clip": {"length": 6.0, "width": 22.0, "count": 2}}

    saved = box.save(shown.values, shown.links, mine, to_library=True)
    assert saved.links == {"clip.width": "wall"}
    assert saved.params == {"size": 1.0, "clip": {"length": 5.0, "width": 2.0, "count": 2}}
    assert changed(saved.params, saved.baseline) == {"clip": {"width": 2.0}}, "of the library's value alone"
    # For the user, what is on screen stays as it is.
    assert box.save(shown.values, shown.links, mine).params == shown.values


def test_a_hidden_fields_override_does_not_get_into_a_library_save() -> None:
    hidden = group(
        "clip", clip_fields("clip.", length={"hidden": True}), component_id="parts/clip", group_defaults=CLIP
    )
    box = Box(hidden, clip=CLIP)
    shown = box.resolve(variables=see(USER))
    saved = box.save(shown.values, shown.links, see(USER), to_library=True)
    assert stored(saved) == {"component_presets": {}, "params": {}, "links": {}}


def test_a_library_gets_the_number_of_a_link_that_only_the_user_has() -> None:
    box = clip_box()
    mine = see({**LIBRARY, "shop": {**LIBRARY["shop"], "mine": 7.0}})
    links = {"size": "mine", "clip.width": "wall", "clip.length": "parts/play"}
    current = {"size": 7.0, "clip": {"length": 5.0, "width": 2.0, "count": 2}}

    saved = box.save(current, links, mine, to_library=True)
    assert saved.links == {"clip.width": "wall"}
    assert saved.user_links == {"size": "mine"}
    assert stored(saved)["params"] == {"size": 7.0}

    for_user = box.save(current, links, mine)
    assert for_user.links == {"size": "mine", "clip.width": "wall"}
    assert for_user.user_links == {}


@pytest.mark.parametrize(("to_library", "length"), [(False, 6.0), (True, 5.0)])
def test_another_librarys_link_that_the_baseline_lacks_is_stored_as_its_number(to_library: bool, length: float) -> None:
    box = clip_box(clip={**CLIP, "length": 9.0})
    current = {"size": 40.0, "clip": {**CLIP, "length": 6.0}}
    saved = box.save(current, {"clip.length": "parts/play"}, see(USER), to_library=to_library)
    assert saved.links == saved.user_links == {}
    assert stored(saved)["params"] == {"clip": {"length": length}}


def test_a_save_measures_links_against_the_picked_component_preset_and_the_preset_below() -> None:
    box = clip_box()
    wide = box.resolve({"component_presets": {"clip": "wide"}})
    saved = box.save(wide.values, wide.links, picks={"clip": "wide"})
    assert stored(saved) == {"component_presets": {"clip": "wide"}, "params": {}, "links": {}}

    below = {"key": "below", "links": {"size": "wall"}}
    shown = box.resolve(below)
    over = box.save(shown.values, {**shown.links, "size": "play"}, below=below)
    assert stored(over)["links"] == {"size": "play"}
    assert box.resolve({**below, "user_layer": stored(over)}).links["size"] == "play"
    same = box.save(shown.values, shown.links, below=below)
    assert stored(same) == {"component_presets": {}, "params": {}, "links": {}}


def test_links_in_a_group_that_is_off_are_not_saved_or_checked() -> None:
    box = Box(clip_group("clip", nullable=True), clip=CLIP)
    saved = box.save({"size": 40.0, "clip": None}, {"clip.length": "parts/play", "clip.width": "gone"})
    assert saved.links == {} and saved.keep == []
    assert stored(saved)["params"] == {"clip": None}


@pytest.mark.parametrize(
    ("links", "reason"),
    [
        ({"size": "gone"}, "Field 'size' links to unknown variable 'gone'"),
        ({"clip.count": "half"}, "Integer field 'clip.count' cannot link to non-integer variable 'half' (2.5)"),
        ({"clip.ghost": "wall"}, "Field 'clip.ghost' cannot be linked: unknown parameter"),
    ],
)
@pytest.mark.parametrize("to_library", [False, True])
def test_a_link_that_cannot_be_used_is_not_saved(links: Data, reason: str, to_library: bool) -> None:
    shop = {"shop": {**LIBRARY["shop"], "half": 2.5}}
    variables = see({**LIBRARY, **shop}, {**LIBRARY, **shop})
    with pytest.raises(LinkError) as raised:
        clip_box().save({"size": 40.0, "clip": CLIP}, links, variables, to_library=to_library)
    assert str(raised.value) == reason


@pytest.mark.parametrize("to_library", [False, True])
@pytest.mark.parametrize("pick", ["base", "wide", "long"])
@pytest.mark.parametrize("below", [None, {"component_presets": {"clip": "wide"}, "links": {"size": "wall"}}])
@pytest.mark.parametrize("linked", ["size clip.length", "clip.length clip.count", "clip.width", ""])
def test_a_saved_preset_opens_with_the_same_values_and_links(
    to_library: bool, pick: str, below: Data | None, linked: str
) -> None:
    """Whatever is linked on screen, without variables that only the user has."""
    box = clip_box(base={"size": "play"})
    picked = {**(below or {}), "user_layer": {"component_presets": {"clip": pick}}}
    shown = box.resolve(picked)
    links = {path: shown.links.get(path, "wall") for path in linked.split()}
    values = copy.deepcopy(shown.values)
    for path, name in links.items():
        if name == "wall":
            parent, _, leaf = path.rpartition(".")
            (values[parent] if parent else values)[leaf] = LIBRARY["shop"]["wall"]

    saved = stored(box.save(values, links, picks={"clip": pick}, below=below, to_library=to_library))
    again = box.resolve({**below, "user_layer": saved} if below else saved)
    assert again.values == values
    assert again.links == links
    assert again.problems == []
