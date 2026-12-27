"""What an optional group that starts off holds once it is switched on: its preset=, then its params=."""

from __future__ import annotations

import importlib
import json
import sys
from collections.abc import Iterator
from pathlib import Path
from types import ModuleType
from typing import Any

import pytest
from slidercad import load_preset
from slidercad.class_presets import _fields
from slidercad.presets import component_picks, normalize_component_presets, resolve_preset, save_baseline

from slidercad_worker import schema

TAB = """from __future__ import annotations
__role__ = "component"
from dataclasses import dataclass
from slidercad import param
@dataclass
class OffTabParams:
    length: float = param(10.0)
    ribs: int = param(1)
"""

HOLDER = """from __future__ import annotations
from dataclasses import dataclass
from slidercad import group, param
from off_parts.off_tab import OffTabParams

@dataclass
class ExtraParams:
    width: float = param(10.0)
    height: float = param(20.0)

@dataclass
class OffHolderParams:
    extra: ExtraParams | None = group(ExtraParams, enabled=False, params={"width": 50.0})
    extra_on: ExtraParams | None = group(ExtraParams, enabled=True, params={"width": 50.0})
    plain: OffTabParams | None = group(OffTabParams, enabled=False, params={"length": 25.0})
    heavy: OffTabParams | None = group(OffTabParams, enabled=False, preset="heavy", params={"length": 25.0})
    heavy_on: OffTabParams | None = group(OffTabParams, preset="heavy", params={"length": 25.0})
"""

STARTS = {
    "extra": {"width": 50.0, "height": 20.0},
    "extra_on": {"width": 50.0, "height": 20.0},
    "plain": {"length": 25.0, "ribs": 1},
    "heavy": {"length": 25.0, "ribs": 4},
    "heavy_on": {"length": 25.0, "ribs": 4},
}


@pytest.fixture
def holder(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[ModuleType]:
    folder = tmp_path / "off_parts"
    folder.mkdir()
    (folder / "off_tab.py").write_text(TAB, encoding="utf-8")
    (folder / "off_tab.presets.json").write_text(
        json.dumps({"presets": {"heavy": {"params": {"length": 18.0, "ribs": 4}}}}), encoding="utf-8"
    )
    (folder / "off_holder.py").write_text(HOLDER, encoding="utf-8")
    (folder / "off_holder.presets.json").write_text(
        json.dumps(
            {
                "presets": {
                    "tall": {"params": {"extra": {"height": 30.0}, "heavy": {"ribs": 5}}},
                    "picked": {"component_presets": {"heavy": "heavy"}},
                }
            }
        ),
        encoding="utf-8",
    )
    monkeypatch.syspath_prepend(str(tmp_path))
    yield importlib.import_module("off_parts.off_holder")
    for name in [n for n in sys.modules if n.split(".")[0] == "off_parts"]:
        del sys.modules[name]


def _introspect(holder: ModuleType) -> tuple[list[dict[str, Any]], dict[str, Any], dict[str, Any]]:
    """The model's fields and defaults, and its components' bundles, as the app gets them."""
    tab_cls, tab_file = holder.OffTabParams, Path(sys.modules["off_parts.off_tab"].__file__ or "").resolve()
    index = {tab_file: {"id": "lib/tab", "name": "Tab", "params_class": "OffTabParams", "role": "component"}}
    fields, defaults = schema.introspect_dataclass(holder.OffHolderParams, component_index=index)
    tab_fields, tab_defaults = schema.introspect_dataclass(tab_cls)
    heavy = {"key": "heavy", "params": {"length": 18.0, "ribs": 4}}
    return fields, defaults, {"lib/tab": {"defaults": tab_defaults, "fields": tab_fields, "presets": [heavy]}}


def test_schema_and_scripts_agree_on_what_a_group_starts_with(holder: ModuleType) -> None:
    fields, defaults, _ = _introspect(holder)
    assert {f["name"]: f["group_defaults"] for f in fields} == STARTS
    assert {name for name, value in defaults.items() if value is None} == {"extra", "plain", "heavy"}
    in_script = _fields(holder.OffHolderParams, "", set(), {})
    assert {f["name"]: f["group_defaults"] for f in in_script} == STARTS
    for listed in (fields, in_script):
        assert {f["name"]: f.get("component_preset") for f in listed if "component_preset" in f} == {
            "heavy": "heavy",
            "heavy_on": "heavy",
        }


def test_a_preset_that_switches_a_group_on_keeps_its_params(holder: ModuleType) -> None:
    tall = load_preset(holder.OffHolderParams, "tall")
    assert (tall.extra.width, tall.extra.height) == (50.0, 30.0)
    assert (tall.heavy.length, tall.heavy.ribs) == (25.0, 5)
    # Naming the component preset asks for that preset's own values, as it does for a group that is on.
    picked = load_preset(holder.OffHolderParams, "picked")
    assert (picked.heavy.length, picked.heavy.ribs) == (18.0, 4)


def test_a_group_switched_on_opens_again_as_it_was_saved(holder: ModuleType) -> None:
    fields, defaults, bundles = _introspect(holder)
    picks = component_picks(fields, bundles)
    assert picks == {"plain": "base", "heavy": "heavy", "heavy_on": "heavy"}
    now = {**defaults, "heavy": STARTS["heavy"], "plain": STARTS["plain"]}
    kept = normalize_component_presets(picks, now, defaults, fields, bundles)
    assert kept == {"plain": "base", "heavy": "heavy"}
    baseline = save_baseline(defaults, fields, kept, bundles)
    params = {name: {k: v for k, v in now[name].items() if v != baseline[name][k]} for name in kept}
    assert params == {"plain": {"length": 25.0}, "heavy": {"length": 25.0}}
    assert resolve_preset(defaults, fields, {"component_presets": kept, "params": params}, bundles) == now
