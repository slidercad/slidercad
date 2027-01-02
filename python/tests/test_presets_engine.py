"""The preset engine on schema-shaped data, as SliderCAD's worker calls it."""

from __future__ import annotations

import sys
from pathlib import Path
from typing import Any

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

import pytest
from slidercad.presets import (
    bind_values,
    component_links,
    component_picks,
    normalize_component_presets,
    resolve_component_preset,
    resolve_preset,
    save_baseline,
    strip_bound,
    validate_presets,
)


def _field(path: str, **extra: Any) -> dict[str, Any]:
    return {"name": path.rsplit(".", 1)[-1], "path": path, "type": "value", **extra}


def _group(path: str, children: list[dict[str, Any]], **extra: Any) -> dict[str, Any]:
    return _field(path, type="group", children=children, **extra)


PULL_TAB_FIELDS = [_field("length"), _field("width"), _field("hanging_hole")]
GRIDFINITY_FIELDS = [_field("magnets"), _field("magnet_diameter")]

BIN_FIELDS = [
    _group("core", [_field("core.rim_diameter")]),
    _group(
        "pull_tab",
        [_field("pull_tab.length"), _field("pull_tab.width"), _field("pull_tab.hanging_hole")],
        component_id="lib/pull_tab",
        group_defaults={"length": 6.0, "width": 16.0, "hanging_hole": False},
    ),
    _group(
        "gridfinity",
        [_field("gridfinity.magnets"), _field("gridfinity.magnet_diameter")],
        component_id="lib/gridfinity_base",
        group_defaults={"magnets": True, "magnet_diameter": 6.1},
    ),
]
BIN_DEFAULTS = {
    "core": {"rim_diameter": 54.0},
    "pull_tab": {"length": 6.0, "width": 16.0, "hanging_hole": False},
    "gridfinity": None,
}
BIN_COMPONENTS = {
    "lib/pull_tab": {
        "defaults": {"length": 6.0, "width": 16.0, "hanging_hole": False},
        "fields": PULL_TAB_FIELDS,
        "presets": [{"key": "base", "params": {}}, {"key": "heavy_duty", "params": {"length": 8.0, "width": 20.0}}],
    },
    "lib/gridfinity_base": {
        "defaults": {"magnets": True, "magnet_diameter": 6.1},
        "fields": GRIDFINITY_FIELDS,
        "presets": [{"key": "base", "params": {}}, {"key": "no_magnets", "params": {"magnets": False}}],
    },
}


def test_a_preset_layers_component_presets_then_its_own_values() -> None:
    preset = {
        "component_presets": {"pull_tab": "heavy_duty", "gridfinity": "no_magnets"},
        "params": {"core": {"rim_diameter": 75.0}, "pull_tab": {"hanging_hole": True}},
    }
    resolved = resolve_preset(BIN_DEFAULTS, BIN_FIELDS, preset, BIN_COMPONENTS)
    assert resolved == {
        "core": {"rim_diameter": 75.0},
        "pull_tab": {"length": 8.0, "width": 20.0, "hanging_hole": True},
        "gridfinity": {"magnets": False, "magnet_diameter": 6.1},
    }
    assert BIN_DEFAULTS["gridfinity"] is None, "resolving must not change its inputs"


def test_a_preset_can_disable_a_group_and_ignores_a_missing_component_preset() -> None:
    off = resolve_preset(BIN_DEFAULTS, BIN_FIELDS, {"params": {"pull_tab": None}}, BIN_COMPONENTS)
    assert off["pull_tab"] is None
    missing = resolve_preset(BIN_DEFAULTS, BIN_FIELDS, {"component_presets": {"pull_tab": "gone"}}, BIN_COMPONENTS)
    assert missing["pull_tab"] == {"length": 6.0, "width": 16.0, "hanging_hole": False}
    assert resolve_preset(BIN_DEFAULTS, BIN_FIELDS, None, BIN_COMPONENTS) == BIN_DEFAULTS


def test_a_complete_preset_resolves_onto_empty_defaults() -> None:
    fields = [_field("diameter"), _field("thickness")]
    assert resolve_preset({}, fields, {"params": {"diameter": 6, "thickness": 2}}, {}) == {
        "diameter": 6,
        "thickness": 2,
    }


def test_pins_on_hidden_fields_survive_a_component_preset() -> None:
    fastener = [_field("fastener.head_style", hidden=True), _field("fastener.elongation")]
    fields = [
        _group(
            "fastener",
            fastener,
            component_id="lib/fastener",
            group_defaults={"head_style": "counterbore", "elongation": 0.0},
            pinned_params={"head_style": "through"},
        )
    ]
    components = {
        "lib/fastener": {
            "defaults": {"head_style": "counterbore", "elongation": 0.0},
            "fields": [_field("head_style"), _field("elongation")],
            "presets": [{"key": "heavy", "params": {"head_style": "countersunk", "elongation": 6.0}}],
        }
    }
    defaults = {"fastener": {"head_style": "through", "elongation": 0.0}}
    expected = {"fastener": {"head_style": "through", "elongation": 6.0}}
    assert resolve_preset(defaults, fields, {"component_presets": {"fastener": "heavy"}}, components) == expected
    assert save_baseline(defaults, fields, {"fastener": "heavy"}, components) == expected


def test_component_presets_nest_and_stop_at_a_cycle() -> None:
    components = {
        "lib/lug": {
            "defaults": {"head": 3.0, "profile": {"width": 15.0}},
            "fields": [_field("head"), _group("profile", [_field("profile.width")], component_id="lib/profile")],
            "presets": [{"key": "big", "component_presets": {"profile": "p40"}, "params": {"head": 5.0}}],
        },
        "lib/profile": {
            "defaults": {"width": 15.0},
            "fields": [_field("width")],
            "presets": [{"key": "p40", "params": {"width": 40.0}}],
        },
    }
    assert resolve_component_preset("lib/lug", "big", components) == {"head": 5.0, "profile": {"width": 40.0}}
    assert resolve_component_preset("lib/lug", "base", components) == {"head": 3.0, "profile": {"width": 15.0}}

    looping = {"lib/a": {"defaults": {"x": 1, "a": {"x": 1}}, "fields": [], "presets": []}}
    looping["lib/a"]["fields"] = [_field("x"), _group("a", [_field("a.x")], component_id="lib/a")]
    looping["lib/a"]["presets"] = [{"key": "k", "component_presets": {"a": "k"}, "params": {"x": 2}}]
    # The second visit stops at the component's defaults instead of looping.
    assert resolve_component_preset("lib/a", "k", looping) == {"x": 2, "a": {"x": 1, "a": {"x": 1}}}


def test_bindings_apply_outer_levels_first_and_skip_a_disabled_group() -> None:
    fields = [
        _field("size"),
        _group(
            "mid",
            [_field("mid.size"), _group("mid.leaf", [_field("mid.leaf.size")], bind={"size": "size"})],
            bind={"size": "size"},
        ),
        _group("off", [_field("off.size")], bind={"size": "size"}),
    ]
    values = {"size": 9.0, "mid": {"size": 2.0, "leaf": {"size": 1.0}}, "off": None}
    assert bind_values(values, fields) == {"size": 9.0, "mid": {"size": 9.0, "leaf": {"size": 9.0}}, "off": None}

    preset = {"params": {"size": 4.0, "mid": {"size": 1.0}}}
    assert resolve_preset(values, fields, preset, {})["mid"] == {"size": 4.0, "leaf": {"size": 4.0}}
    assert strip_bound({"size": 4.0, "mid": {"size": 4.0, "leaf": {"size": 4.0}}}, fields) == {"size": 4.0}


def test_save_keeps_only_component_presets_that_say_something() -> None:
    chosen = {"pull_tab": "base", "gridfinity": "base", "unknown": "foo"}
    current = {**BIN_DEFAULTS, "gridfinity": {"magnets": True, "magnet_diameter": 6.1}}
    # Base is implied for pull_tab, which is on by default; gridfinity is off by default, so "base" turns it on.
    assert normalize_component_presets(chosen, current, BIN_DEFAULTS, BIN_FIELDS, BIN_COMPONENTS) == {
        "gridfinity": "base"
    }

    declared = [BIN_FIELDS[0], {**BIN_FIELDS[1], "component_preset": "heavy_duty"}]
    assert (
        normalize_component_presets({"pull_tab": "heavy_duty"}, current, BIN_DEFAULTS, declared, BIN_COMPONENTS) == {}
    )
    assert normalize_component_presets({"pull_tab": "base"}, current, BIN_DEFAULTS, declared, BIN_COMPONENTS) == {
        "pull_tab": "base"
    }
    assert (
        normalize_component_presets({"pull_tab": "heavy_duty"}, {"pull_tab": None}, BIN_DEFAULTS, BIN_FIELDS, {}) == {}
    )

    baseline = save_baseline(BIN_DEFAULTS, BIN_FIELDS, {"pull_tab": "heavy_duty"}, BIN_COMPONENTS)
    assert baseline["pull_tab"] == {"length": 8.0, "width": 20.0, "hanging_hole": False}


def test_a_user_layer_sits_on_its_preset_so_library_fixes_still_reach_it() -> None:
    library = {"component_presets": {"pull_tab": "heavy_duty"}, "params": {"core": {"rim_diameter": 75.0}}}
    layered = {**library, "user_layer": {"params": {"pull_tab": {"hanging_hole": True}}}}
    assert resolve_preset(BIN_DEFAULTS, BIN_FIELDS, layered, BIN_COMPONENTS)["pull_tab"] == {
        "length": 8.0,
        "width": 20.0,
        "hanging_hole": True,
    }
    # The library changes a value the user never touched: the user's preset follows it.
    fixed = {**layered, "params": {"core": {"rim_diameter": 80.0}}}
    assert resolve_preset(BIN_DEFAULTS, BIN_FIELDS, fixed, BIN_COMPONENTS)["core"] == {"rim_diameter": 80.0}


def test_a_user_layer_keeps_only_what_differs_from_the_preset_below() -> None:
    below = {"component_presets": {"pull_tab": "heavy_duty"}, "params": {"core": {"rim_diameter": 75.0}}}
    current = {
        "core": {"rim_diameter": 75.0},
        "pull_tab": {"length": 7.0, "width": 16.0, "hanging_hole": False},
        "gridfinity": None,
    }
    # The same pick as the preset below says nothing; going back to the group's own preset does.
    unchanged = normalize_component_presets(
        {"pull_tab": "heavy_duty"}, current, BIN_DEFAULTS, BIN_FIELDS, BIN_COMPONENTS, below
    )
    assert unchanged == {}
    picks = normalize_component_presets({}, current, BIN_DEFAULTS, BIN_FIELDS, BIN_COMPONENTS, below)
    assert picks == {"pull_tab": "base"}

    baseline = save_baseline(BIN_DEFAULTS, BIN_FIELDS, picks, BIN_COMPONENTS, below)
    assert baseline["core"] == {"rim_diameter": 75.0}
    assert baseline["pull_tab"] == {"length": 6.0, "width": 16.0, "hanging_hole": False}
    # Stored as that difference, the layer gives back exactly what the user saved.
    layer = {"component_presets": picks, "params": {"pull_tab": {"length": 7.0}}}
    assert resolve_preset(BIN_DEFAULTS, BIN_FIELDS, {**below, "user_layer": layer}, BIN_COMPONENTS) == current


def test_save_handles_nullable_and_nested_groups() -> None:
    nested_fields = [
        _group(
            "outer",
            [_group("outer.inner", [_field("outer.inner.x")], component_id="lib/inner", component_preset="alt")],
        ),
        _group("tab", [_field("tab.length")], component_id="lib/pull_tab", nullable=True),
        _group("spec", [_field("spec.d")], component_id="lib/spec", component_preset="s10", nullable=True),
    ]
    defaults = {"outer": None, "tab": {"length": 6.0}, "spec": None}
    # Disabled ancestor skips nested component link; off-by-default group with no chosen key records own preset.
    assert (
        normalize_component_presets({"outer.inner": "other", "spec": ""}, defaults, defaults, nested_fields, {}) == {}
    )
    enabled_current = {"outer": {"inner": {"x": 1}}, "tab": {"length": 6.0}, "spec": {"d": 10.0}}
    assert normalize_component_presets({}, enabled_current, defaults, nested_fields, {}) == {
        "outer.inner": "alt",
        "spec": "s10",
    }

    # Turning a group OFF emits no component_presets entry in the user layer, even if below had one.
    below = {"component_presets": {"tab": "heavy_duty"}}
    disabled_current = {"outer": None, "tab": None, "spec": None}
    assert normalize_component_presets({}, disabled_current, defaults, nested_fields, {}, below) == {}

    # Turning an off-in-below group ON preserves its picked preset even when picked == own.
    assert normalize_component_presets(
        {"outer.inner": "alt", "spec": "s10"}, enabled_current, defaults, nested_fields, {}, below
    ) == {"outer.inner": "alt", "spec": "s10", "tab": "base"}


# A latch whose screw is a spec: `plain` keeps the latch's own m3 screw, `wide` uses m5 and `bare` has none.
SCREW = {"component_id": "lib/screw", "component_role": "spec", "component_preset": "m3", "nullable": True}
LATCH_FIELDS = [
    _group(
        "latch",
        [_field("latch.width"), _group("latch.screw", [_field("latch.screw.d")], **SCREW)],
        component_id="lib/latch",
    )
]
LATCH_DEFAULTS = {"latch": {"width": 10.0, "screw": {"d": 3.0}}}
LATCH_COMPONENTS = {
    "lib/latch": {
        "defaults": LATCH_DEFAULTS["latch"],
        "fields": [_field("width"), _group("screw", [_field("screw.d")], **SCREW)],
        "presets": [
            {"key": "plain", "params": {"width": 15.0}},
            {"key": "wide", "params": {"width": 20.0}, "component_presets": {"screw": "m5"}},
            {"key": "bare", "params": {"screw": None}},
        ],
    },
    "lib/screw": {
        "role": "spec",
        "defaults": {},
        "fields": [_field("d")],
        "presets": [{"key": f"m{d}", "params": {"d": float(d)}} for d in (3, 4, 5)],
    },
}


def _changed(current: dict[str, Any], baseline: dict[str, Any]) -> dict[str, Any]:
    """The sparse params a save stores, as Go diffs them (``sparseDiffWithShape``).

    It goes by the baseline's keys, so a value the baseline has no key for is lost, and a group
    with nothing to store is left out.
    """
    out: dict[str, Any] = {}
    for key, below in baseline.items():
        value = current.get(key, below)
        if isinstance(value, dict) and isinstance(below, dict):
            if inside := _changed(value, below):
                out[key] = inside
        elif value != below:
            out[key] = value
    return out


def test_component_picks_follow_the_component_around_them() -> None:
    def picks(preset: dict[str, Any] | None) -> dict[str, str]:
        return component_picks(LATCH_FIELDS, LATCH_COMPONENTS, preset)

    assert picks(None) == {"latch": "base", "latch.screw": "m3"}
    assert picks({"component_presets": {"latch": "wide"}}) == {"latch": "wide", "latch.screw": "m5"}
    assert picks({"component_presets": {"latch.screw": "m4", "latch": "wide"}})["latch.screw"] == "m4"
    # Picking the latch again in the user's changes drops the screw picked below it.
    below = {"component_presets": {"latch": "wide", "latch.screw": "m4"}}
    assert picks({**below, "user_layer": {"component_presets": {"latch": "plain"}}})["latch.screw"] == "m3"


@pytest.mark.parametrize("below", [None, {"latch": "wide"}, {"latch": "plain", "latch.screw": "m4"}, {"latch": "bare"}])
@pytest.mark.parametrize("latch", ["base", "plain", "wide", "bare"])
@pytest.mark.parametrize("screw", ["m3", "m4", "m5", None])
def test_a_saved_pick_inside_a_component_preset_opens_as_it_was(
    below: dict[str, str] | None, latch: str, screw: str | None
) -> None:
    under = {"component_presets": below} if below else None
    values = resolve_component_preset("lib/latch", latch, LATCH_COMPONENTS)
    current = {"latch": {**values, "screw": {"d": float(screw[1:])} if screw else None}}
    chosen = {"latch": latch, "latch.screw": screw or "m3"}

    kept = normalize_component_presets(chosen, current, LATCH_DEFAULTS, LATCH_FIELDS, LATCH_COMPONENTS, under)
    baseline = save_baseline(LATCH_DEFAULTS, LATCH_FIELDS, kept, LATCH_COMPONENTS, under)
    saved = {"component_presets": kept, "params": _changed(current, baseline)}
    preset = {**under, "user_layer": saved} if under else saved

    assert resolve_preset(LATCH_DEFAULTS, LATCH_FIELDS, preset, LATCH_COMPONENTS) == current
    if screw:
        assert "screw" not in saved["params"].get("latch", {}), "a spec's values are never stored in a preset"
        assert component_picks(LATCH_FIELDS, LATCH_COMPONENTS, preset) == chosen


# An optional group of the model's own, off by default, that holds a spec: a case's magnets.
CASE_FIELDS = [
    _field("height"),
    _group(
        "magnets",
        [
            _group(
                "magnets.screw", [_field("magnets.screw.d")], **{**SCREW, "nullable": False}, group_defaults={"d": 3.0}
            ),
            _field("magnets.clearance"),
            _field("magnets.count"),
        ],
        nullable=True,
        group_defaults={"screw": {"d": 3.0}, "clearance": 0.2, "count": None},
    ),
]
CASE_DEFAULTS = {"height": 45.0, "magnets": None}


@pytest.mark.parametrize("below", [None, {"component_presets": {"magnets.screw": "m4"}, "params": {"magnets": {}}}])
@pytest.mark.parametrize("screw", ["m3", "m5"])
@pytest.mark.parametrize("own", [{"clearance": 0.0, "count": 8}, {"clearance": 0.2, "count": None}])
def test_saving_a_pick_inside_an_optional_group_keeps_the_rest_of_the_group(
    below: dict[str, Any] | None, screw: str, own: dict[str, Any]
) -> None:
    current = {"height": 24.0, "magnets": {"screw": {"d": float(screw[1:])}, **own}}
    chosen = {"magnets.screw": screw}

    kept = normalize_component_presets(chosen, current, CASE_DEFAULTS, CASE_FIELDS, LATCH_COMPONENTS, below)
    baseline = save_baseline(CASE_DEFAULTS, CASE_FIELDS, kept, LATCH_COMPONENTS, below)
    saved = {"component_presets": kept, "params": _changed(current, baseline)}
    preset = {**below, "user_layer": saved} if below else saved

    assert resolve_preset(CASE_DEFAULTS, CASE_FIELDS, preset, LATCH_COMPONENTS) == current
    assert "screw" not in saved["params"].get("magnets", {}), "a spec's values are never stored in a preset"


def test_a_preset_can_turn_off_an_optional_group_it_has_a_pick_inside() -> None:
    preset = {"component_presets": {"magnets.screw": "m5"}, "params": {"magnets": None}}
    assert resolve_preset(CASE_DEFAULTS, CASE_FIELDS, preset, LATCH_COMPONENTS)["magnets"] is None


def test_a_pick_the_component_preset_already_makes_is_not_saved() -> None:
    current = {"latch": {"width": 20.0, "screw": {"d": 5.0}}}
    chosen = {"latch": "wide", "latch.screw": "m5"}
    kept = normalize_component_presets(chosen, current, LATCH_DEFAULTS, LATCH_FIELDS, LATCH_COMPONENTS)
    assert kept == {"latch": "wide"}


def test_hidden_links_are_skipped_and_shared_specs_resolve_independently() -> None:
    spec_defaults = {"slot_width": 6.0, "profile_width": 20.0}
    fields = [
        _group("rail_a", [], component_id="lib/extrusion", component_preset="s15", group_defaults=spec_defaults),
        _group("rail_b", [], component_id="lib/extrusion", component_preset="s10", group_defaults=spec_defaults),
        _group("lug", [_group("lug.profile", [], hidden=True, component_id="lib/extrusion")], component_id="lib/lug"),
    ]
    assert sorted(component_links(fields)) == ["lug", "rail_a", "rail_b"]
    components = {
        "lib/extrusion": {
            "defaults": spec_defaults,
            "fields": [_field("slot_width"), _field("profile_width")],
            "presets": [
                {"key": "s10", "params": {"slot_width": 6.5, "profile_width": 25.4}},
                {"key": "s15", "params": {"slot_width": 8.1, "profile_width": 38.1}},
            ],
        }
    }
    defaults = {
        "rail_a": {"slot_width": 8.1, "profile_width": 38.1},
        "rail_b": {"slot_width": 6.5, "profile_width": 25.4},
        "lug": {"profile": dict(spec_defaults)},
    }
    chosen = normalize_component_presets(
        {"rail_a": "s10", "rail_b": "s15", "lug.profile": "s15"}, defaults, defaults, fields, components
    )
    assert chosen == {"rail_a": "s10", "rail_b": "s15"}
    baseline = save_baseline(defaults, fields, chosen, components)
    assert (baseline["rail_a"]["profile_width"], baseline["rail_b"]["profile_width"]) == (25.4, 38.1)


def test_validate_presets_reports_stale_fields_dangling_components_and_labels() -> None:
    doc = {
        "preferred": "heavy",
        "presets": {
            "heavy": {
                "label": "Heavy",
                "component_presets": {"pull_tab": "heavy_duty", "gridfinity": "base"},
                "params": {"core": {"rim_diameter": 80.0}, "pull_tab": {"hanging_hole": True}},
            },
            "bad": {
                "label": "   ",
                "component_presets": {
                    "pull_tab": "missing_key",
                    "core": "heavy_duty",
                    "ghost": "x",
                },
                "params": {
                    "stale_root": 1,
                    "core": {"old_field": 2},
                    "pull_tab": None,
                },
            },
            "non_nullable_core": {
                "label": "Bad Core",
                "params": {"core": None},
            },
        },
    }
    fields = [
        _group("core", [_field("core.rim_diameter")]),
        _group(
            "pull_tab",
            [_field("pull_tab.length"), _field("pull_tab.width"), _field("pull_tab.hanging_hole")],
            component_id="lib/pull_tab",
            nullable=True,
        ),
        _group("gridfinity", [_field("gridfinity.magnets")], component_id="lib/gridfinity_base", nullable=True),
    ]
    diags = validate_presets(fields, doc, BIN_COMPONENTS)
    by_code = {(d["code"], d.get("key"), d.get("path")): d for d in diags}

    assert ("missing-label", "bad", None) in by_code
    assert ("unknown-component-preset", "bad", "pull_tab") in by_code
    assert ("unknown-component-group", "bad", "core") in by_code
    assert ("unknown-component-group", "bad", "ghost") in by_code
    assert ("unknown-param", "bad", "stale_root") in by_code
    assert ("unknown-param", "bad", "core.old_field") in by_code
    assert ("invalid-group-value", "non_nullable_core", "core") in by_code
    # Valid preset "heavy" including nullable pull_tab: None on "bad" produces no errors for "heavy".
    assert not any(d.get("key") == "heavy" for d in diags)
    assert ("invalid-group-value", "bad", "pull_tab") not in by_code


def test_validate_presets_warns_on_bound_fields_and_checks_specs_and_preferred() -> None:
    spec_fields = [_field("diameter"), _field("thickness")]
    spec_components = {
        "lib/magnet": {
            "defaults": {},
            "fields": spec_fields,
            "presets": [{"key": "d6x2", "params": {"diameter": 6, "thickness": 2}}],
            "role": "spec",
        }
    }
    model_fields = [
        _group(
            "magnet",
            [_field("magnet.diameter"), _field("magnet.thickness")],
            component_id="lib/magnet",
            component_role="spec",
        ),
        _group(
            "holder",
            [
                _group(
                    "holder.magnet",
                    [_field("holder.magnet.diameter")],
                    component_id="lib/magnet",
                    component_role="spec",
                )
            ],
            component_id="lib/holder",
            bind={"magnet": "magnet"},
        ),
    ]
    model_doc = {
        "preferred": "base",
        "presets": {
            "base": {"label": "Shadow Base"},
            "p1": {
                "label": "P1",
                "component_presets": {"magnet": "base", "holder.magnet": "d6x2"},
                "params": {"holder": {"magnet": {"diameter": 8}}},
            },
        },
    }
    diags = validate_presets(model_fields, model_doc, spec_components)
    codes = [(d["code"], d["severity"], d.get("key"), d.get("path")) for d in diags]
    assert ("invalid-preferred", "error", "base", None) in codes
    assert ("reserved-preset-key", "error", "base", None) in codes
    assert ("spec-base-preset", "error", "p1", "magnet") in codes
    assert ("bound-param", "warning", "p1", "holder.magnet") in codes
    assert ("spec-param-override", "error", "p1", "holder.magnet") in codes

    # Spec field overrides are rejected in both validation (via role on field OR bundle) and resolution.
    bundle_only_fields = [
        _group(
            "magnet", [_field("magnet.diameter"), _field("magnet.thickness")], component_id="lib/magnet", nullable=True
        ),
    ]
    override_doc = {"presets": {"bad_override": {"label": "Bad", "params": {"magnet": {"diameter": 9}}}}}
    override_diags = validate_presets(bundle_only_fields, override_doc, spec_components)
    assert any(d["code"] == "spec-param-override" and d.get("path") == "magnet" for d in override_diags)
    # Disabling a nullable spec group with null stays valid.
    null_doc = {"presets": {"off": {"label": "Off", "params": {"magnet": None}}}}
    assert not any(d["severity"] == "error" for d in validate_presets(bundle_only_fields, null_doc, spec_components))
    # Resolution ignores spec field overrides in params, while still honoring component_presets and null.
    spec_defaults = {"magnet": {"diameter": 6, "thickness": 2}}
    resolved = resolve_preset(
        spec_defaults,
        bundle_only_fields,
        {"component_presets": {"magnet": "d6x2"}, "params": {"magnet": {"diameter": 99}}},
        spec_components,
    )
    assert resolved["magnet"] == {"diameter": 6, "thickness": 2}
    assert resolve_preset(spec_defaults, bundle_only_fields, {"params": {"magnet": {"diameter": 99}}}, spec_components)[
        "magnet"
    ] == {"diameter": 6, "thickness": 2}
    assert (
        resolve_preset(spec_defaults, bundle_only_fields, {"params": {"magnet": None}}, spec_components)["magnet"]
        is None
    )

    # Spec rules: no base block, must have presets, preferred must name an existing preset.
    bad_spec_doc = {"base": {"label": "Nope"}, "preferred": "missing", "presets": {}}
    spec_diags = validate_presets(spec_fields, bad_spec_doc, {}, is_spec=True)
    spec_codes = {d["code"] for d in spec_diags}
    assert {"spec-base-block", "spec-no-presets", "unknown-preferred"} <= spec_codes

    missing_pref_diags = validate_presets(spec_fields, {"presets": {"a": {"label": "A"}}}, {}, is_spec=True)
    assert [(d["code"], d.get("path")) for d in missing_pref_diags] == [
        ("missing-preferred", None),
        ("spec-missing-field", "diameter"),
        ("spec-missing-field", "thickness"),
    ]


def test_validate_presets_checks_nested_spec_completeness() -> None:
    from slidercad.presets import missing_spec_fields

    fields = [
        {
            "name": "major_diameter",
            "path": "major_diameter",
            "label": "Major Diameter",
            "type": "float",
        },
        {
            "name": "pitch",
            "path": "pitch",
            "label": "Pitch",
            "type": "float",
            "default": None,
            "nullable": True,
        },
        {
            "name": "flat",
            "path": "flat",
            "label": "Flat",
            "type": "group",
            "default": None,
            "nullable": True,
            "children": [
                {"name": "diameter", "path": "flat.diameter", "label": "Diameter", "type": "float"},
                {"name": "height", "path": "flat.height", "label": "Height", "type": "float"},
            ],
        },
    ]

    assert missing_spec_fields(fields, {"major_diameter": 3.0}) == []
    assert missing_spec_fields(fields, {"major_diameter": 3.0, "pitch": None, "flat": None}) == []
    assert missing_spec_fields(fields, {"major_diameter": 3.0, "flat": {"diameter": 6.0}}) == ["flat.height"]
    assert missing_spec_fields(fields, {"major_diameter": 3.0, "flat": {"diameter": 6.0}}, use_labels=True) == [
        "Flat · Height"
    ]
    assert missing_spec_fields(fields, {"major_diameter": None, "flat": {"diameter": 6.0, "height": None}}) == [
        "major_diameter",
        "flat.height",
    ]

    doc = {
        "preferred": "partial",
        "presets": {
            "partial": {"label": "Partial", "params": {"major_diameter": 4.0, "flat": {"diameter": 8.0}}},
            "empty": {"label": "Empty"},
        },
    }
    diags = validate_presets(fields, doc, {}, is_spec=True)
    missing = [(d["code"], d.get("key"), d.get("path")) for d in diags if d["code"] == "spec-missing-field"]
    assert missing == [
        ("spec-missing-field", "partial", "flat.height"),
        ("spec-missing-field", "empty", "major_diameter"),
    ]


def test_validate_presets_checks_base_label() -> None:
    fields = [_field("width")]
    assert validate_presets(fields, {}, {}) == []
    assert validate_presets(fields, {"tags": ["Bracket"], "presets": {}}, {}) == []

    missing_base = validate_presets(fields, {"presets": {"wide": {"label": "Wide"}}}, {})
    assert [(d["code"], d["severity"], d.get("key")) for d in missing_base] == [
        ("missing-base-label", "warning", "base"),
    ]

    generic_base = validate_presets(
        fields,
        {"base": {"label": "Base"}, "presets": {"wide": {"label": "Wide"}}},
        {},
    )
    assert [d["code"] for d in generic_base] == ["missing-base-label"]

    invalid_base = validate_presets(fields, {"base": "oops", "presets": {}}, {})
    assert [(d["code"], d["severity"], d.get("key")) for d in invalid_base] == [("invalid-base", "error", "base")]

    complete_base = validate_presets(
        fields,
        {"base": {"label": "Standard Bin"}, "presets": {"wide": {"label": "Wide"}}},
        {},
    )
    assert complete_base == []


def test_a_blank_pick_does_not_turn_on_the_optional_group_around_it() -> None:
    fields = [_group("lid", [_group("lid.screw", [], component_id="lib/screw")])]
    preset = {"component_presets": {"lid.screw": "  "}}
    assert resolve_preset({"lid": None}, fields, preset, {}) == {"lid": None}


def test_variable_links_resolve_before_bind_and_validate_types() -> None:
    from slidercad.presets import (
        clean_and_validate_save_links,
        effective_links,
        linkable_field_types,
        validate_preset_links,
    )

    fields = [
        _field("width", type="float"),
        _field("count", type="int"),
        _field("label", type="str"),
        _field("items", type="list"),
        _field("secret", type="float", hidden=True),
        _group(
            "lid",
            [_field("lid.lip", type="float"), _field("lid.width", type="float")],
            nullable=True,
            group_defaults={"lip": 1.0, "width": 40.0},
            bind={"width": "width"},
        ),
        _group(
            "screw",
            [_field("screw.d", type="float")],
            component_id="lib/screw",
            component_role="spec",
        ),
    ]
    defaults = {
        "width": 40.0,
        "count": 2,
        "label": "box",
        "items": [1.0],
        "secret": 5.0,
        "lid": {"lip": 1.0, "width": 40.0},
        "screw": {"d": 3.0},
    }

    assert linkable_field_types(fields) == {"width": "float", "count": "int", "lid.lip": "float"}

    # Whole float resolves to int for int fields; bound lid.width follows linked width.
    preset = {"links": {"width": "my_width", "count": "my_count", "lid.lip": "gap"}}
    variables = {"my_width": 55.5, "my_count": 4.0, "gap": 0.15}
    resolved = resolve_preset(defaults, fields, preset, {}, variables=variables)
    assert resolved["width"] == 55.5
    assert resolved["count"] == 4 and isinstance(resolved["count"], int)
    assert resolved["lid"] == {"lip": 0.15, "width": 55.5}
    assert effective_links(fields, preset, resolved=resolved) == {
        "width": "my_width",
        "count": "my_count",
        "lid.lip": "gap",
    }
    assert validate_preset_links(fields, preset, {}, variables, resolved_values=resolved) == []

    # Upper layer plain param clears lower link; disabling a group drops links inside it.
    layered = {
        "links": {"width": "my_width", "lid.lip": "gap"},
        "user_layer": {"params": {"width": 70.0, "lid": None}},
    }
    resolved_layered = resolve_preset(defaults, fields, layered, {}, variables=variables)
    assert resolved_layered["width"] == 70.0
    assert resolved_layered["lid"] is None
    assert effective_links(fields, layered, resolved=resolved_layered) == {}
    assert validate_preset_links(fields, layered, {}, variables, resolved_values=resolved_layered) == []

    # Non-integer variable on int field does not truncate and fails validation.
    bad_int_vars = {"my_width": 55.5, "my_count": 2.5, "gap": 0.15}
    resolved_bad_int = resolve_preset(defaults, fields, preset, {}, variables=bad_int_vars)
    assert resolved_bad_int["count"] == 2
    errs = validate_preset_links(fields, preset, {}, bad_int_vars, resolved_values=resolved_bad_int)
    assert any("Integer field 'count'" in e and "my_count" in e for e in errs)

    # Validation catches same-layer duplicate, non-linkable targets, unknown variables, non-finite values.
    bad_preset = {
        "params": {"width": 10.0},
        "links": {
            "width": "my_width",
            "label": "my_width",
            "items": "my_width",
            "secret": "my_width",
            "lid.width": "my_width",
            "screw.d": "my_width",
            "ghost": "my_width",
            "count": "missing_var",
            "lid.lip": "nan_var",
        },
    }
    bad_errs = validate_preset_links(
        fields, bad_preset, {}, {"my_width": 55.5, "nan_var": float("nan")}, resolved_values=defaults
    )
    assert any("both a value in 'params' and a variable link" in e for e in bad_errs)
    assert any("'label'" in e and "not numeric" in e for e in bad_errs)
    assert any("'items'" in e and "list" in e for e in bad_errs)
    assert any("'secret'" in e and "hidden" in e for e in bad_errs)
    assert any("'lid.width'" in e and "bind=" in e for e in bad_errs)
    assert any("'screw.d'" in e and "spec" in e for e in bad_errs)
    assert any("'ghost'" in e and "unknown parameter" in e for e in bad_errs)
    assert any("unknown variable 'missing_var'" in e for e in bad_errs)
    assert any("finite number" in e for e in bad_errs)

    # clean_and_validate_save_links drops links inside disabled groups cleanly.
    cleaned, save_errs = clean_and_validate_save_links(
        fields,
        {"width": "my_width", "lid.lip": "missing_in_disabled_group"},
        {**defaults, "lid": None},
        {},
        variables,
    )
    assert save_errs == []
    assert cleaned == {"width": "my_width"}


def test_link_inside_optional_group_turns_group_on() -> None:
    from slidercad.presets import effective_links, validate_preset_links

    fields = [
        _field("height", type="float"),
        _group(
            "magnets",
            [_field("magnets.clearance", type="float")],
            nullable=True,
            group_defaults={"clearance": 0.2},
        ),
    ]
    defaults = {"height": 45.0, "magnets": None}
    preset = {"links": {"magnets.clearance": "gap"}}
    resolved = resolve_preset(defaults, fields, preset, {}, variables={"gap": 0.15})
    assert resolved == {"height": 45.0, "magnets": {"clearance": 0.15}}
    assert effective_links(fields, preset, {}, resolved=resolved) == {"magnets.clearance": "gap"}
    assert validate_preset_links(fields, preset, {}, {"gap": 0.15}, resolved_values=resolved) == []
