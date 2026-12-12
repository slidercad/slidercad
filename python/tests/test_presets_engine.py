"""The preset engine on schema-shaped data, as SliderCAD's worker calls it."""

from __future__ import annotations

import sys
from pathlib import Path
from typing import Any

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

from slidercad.presets import (
    bind_values,
    component_links,
    normalize_component_presets,
    resolve_component_preset,
    resolve_preset,
    save_baseline,
    strip_bound,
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
    assert normalize_component_presets(chosen, current, BIN_DEFAULTS, BIN_FIELDS) == {"gridfinity": "base"}

    declared = [BIN_FIELDS[0], {**BIN_FIELDS[1], "component_preset": "heavy_duty"}]
    assert normalize_component_presets({"pull_tab": "heavy_duty"}, current, BIN_DEFAULTS, declared) == {}
    assert normalize_component_presets({"pull_tab": "base"}, current, BIN_DEFAULTS, declared) == {"pull_tab": "base"}
    assert normalize_component_presets({"pull_tab": "heavy_duty"}, {"pull_tab": None}, BIN_DEFAULTS, BIN_FIELDS) == {}

    baseline = save_baseline(BIN_DEFAULTS, BIN_FIELDS, {"pull_tab": "heavy_duty"}, BIN_COMPONENTS)
    assert baseline["pull_tab"] == {"length": 8.0, "width": 20.0, "hanging_hole": False}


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
        {"rail_a": "s10", "rail_b": "s15", "lug.profile": "s15"}, defaults, defaults, fields
    )
    assert chosen == {"rail_a": "s10", "rail_b": "s15"}
    baseline = save_baseline(defaults, fields, chosen, components)
    assert (baseline["rail_a"]["profile_width"], baseline["rail_b"]["profile_width"]) == (25.4, 38.1)
