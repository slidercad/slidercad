"""The cases in testdata/preset_rules.json, which Vitest runs too (frontend/src/lib/presetRules.test.ts)."""

from __future__ import annotations

import copy
import json
import sys
from pathlib import Path

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

import pytest
from slidercad.presets import Resolver, Variables, bind_values, component_picks, resolve_component_preset

CASES = json.loads((Path(__file__).parent / "testdata" / "preset_rules.json").read_text(encoding="utf-8"))


def cases(rule: str):
    return pytest.mark.parametrize("case", CASES[rule], ids=[case["name"] for case in CASES[rule]])


@cases("bind")
def test_bind(case):
    assert bind_values(copy.deepcopy(case["values"]), case["fields"]) == case["want"]


@cases("picks")
def test_picks(case):
    assert component_picks(case["fields"], case["components"], case["preset"]) == case["want"]


@cases("group_values")
def test_group_values(case):
    field, components = case["field"], case["components"]
    # The page is given these, so the cases must give it what the engine would.
    for component_id, bundle in components.items():
        for preset in bundle["presets"]:
            if "resolved_params" in preset:
                resolved = resolve_component_preset(component_id, preset["key"], components)
                assert preset["resolved_params"] == resolved, preset["key"]

    values = resolve_component_preset(
        field["component_id"],
        case["key"],
        components,
        fallback=field.get("group_defaults"),
        pinned=field.get("pinned_params"),
    )
    assert bind_values({field["name"]: values}, [field])[field["name"]] == case["want"]


@cases("group_links")
def test_group_links(case):
    group, components = case["field"], case["components"]
    resolver = Resolver(components, Variables(case["library_id"], case["variables"], case["variables"]))
    for component_id, bundle in components.items():
        for preset in bundle["presets"]:
            assert resolver.resolve_component(component_id, preset["key"]).links == preset["resolved_links"]

    model = resolver.model({group["name"]: {}}, [group])
    picked = resolver.resolve(model, {"component_presets": {group["path"]: case["key"]}})
    assert picked.links == case["want"]
    assert picked.problems == []
