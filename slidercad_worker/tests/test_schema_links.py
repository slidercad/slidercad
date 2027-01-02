"""What the schema says so that presets can link a group's fields: whose component it is, and what the model sets."""

from __future__ import annotations

import json
from collections.abc import Iterator
from pathlib import Path
from typing import Any

import pytest
from slidercad import load_preset
from slidercad.presets import Resolver, Variables, base_links

from slidercad_worker.schema import serialize_default
from slidercad_worker.state import WorkerState

HEADER = "from __future__ import annotations\nfrom dataclasses import dataclass\nfrom slidercad import group, param\n"

FILES: dict[str, str] = {
    "bolt.py": f"""{HEADER}
__role__ = "spec"
@dataclass
class BoltParams:
    d: float = param(unit="mm")
""",
    "bolt.presets.json": json.dumps({"preferred": "m3", "presets": {"m3": {"params": {"d": 3.0}}}}),
    "clip.py": f"""{HEADER}
__role__ = "component"
from bolt import BoltParams
@dataclass
class PadParams:
    width: float = param(3.0)
    height: float = param(1.0)
@dataclass
class ClipParams:
    length: float = param(4.0)
    count: int = 2
    pad: PadParams | None = group(PadParams)
    bolt: BoltParams | None = group(BoltParams, preset="m3")
def create(params: ClipParams):
    return params
""",
    "clip.presets.json": json.dumps(
        {
            "base": {"label": "Plain", "links": {"length": "play", "pad.width": "play"}},
            "presets": {"many": {"label": "Many", "params": {"length": 9.0}, "links": {"count": "holes"}}},
        }
    ),
    "box.py": f"""{HEADER}
from bolt import BoltParams
from clip import ClipParams
@dataclass
class LidParams:
    lip: float = param(1.0)
@dataclass
class BoxParams:
    size: float = param(40.0)
    lid: LidParams = group(LidParams, params={{"lip": 1.0}})
    bolt: BoltParams = group(BoltParams, preset="m3")
    plain: ClipParams = group(ClipParams)
    many: ClipParams = group(ClipParams, preset="many")
    own: ClipParams = group(ClipParams, hide=["count"], params={{"length": 5.0, "count": 3, "pad": {{"height": 2.0}}}})
    bare: ClipParams = group(ClipParams, params={{"pad": None, "bolt": None}})
def create(params: BoxParams):
    return params
""",
    "box.presets.json": json.dumps(
        {
            "base": {"label": "Plain", "links": {"size": "play"}},
            "presets": {
                "one": {"label": "One", "component_presets": {"plain": "many"}, "params": {"bare": {"pad": {}}}}
            },
        }
    ),
    "variables.json": json.dumps({"variables": {"play": {"value": 5}, "holes": {"value": 7}}}),
}


@pytest.fixture
def state(tmp_path: Path, cad_warmup_done: None) -> Iterator[WorkerState]:
    for name, text in FILES.items():
        (tmp_path / name).write_text(text, encoding="utf-8")
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    yield state
    state._evict_project_modules()


def _groups(state: WorkerState) -> dict[str, dict[str, Any]]:
    return {field["name"]: field for field in state.get_schema("lib/box")["fields"]}


def test_the_schema_names_the_fields_that_params_sets_in_a_component(state: WorkerState) -> None:
    groups = _groups(state)
    assert groups["own"]["set_params"] == ["length", "count", "pad.height"], "whether or not they are shown"
    assert groups["own"]["pinned_params"] == {"count": 3}
    for name in ("size", "lid", "bolt", "plain", "many", "bare"):  # a group switched off is no number of its own
        assert "set_params" not in groups[name], name


def _presets(model: str) -> list[dict[str, Any]]:
    """The presets of a model as the app sends them."""
    doc = json.loads(FILES[f"{model}.presets.json"])
    return [{"key": "base", **doc.get("base", {})}, *({"key": key, **entry} for key, entry in doc["presets"].items())]


@pytest.mark.parametrize("key", ["base", "one"])
def test_the_app_and_load_preset_give_the_same_values(state: WorkerState, key: str) -> None:
    components = {}
    for model in ("bolt", "clip"):
        schema = state.get_schema(f"lib/{model}")
        role = "spec" if model == "bolt" else "component"
        components[f"lib/{model}"] = {
            "library_id": "lib",
            "role": role,
            "defaults": schema["defaults"],
            "fields": schema["fields"],
            "presets": _presets(model),
        }
    numbers = {"lib": {"play": 5, "holes": 7}}
    resolver = Resolver(components, Variables("lib", effective=numbers, library=numbers))
    schema, presets = state.get_schema("lib/box"), _presets("box")
    model = resolver.model(schema["defaults"], schema["fields"], base_links(presets))
    resolved = resolver.resolve(model, next(preset for preset in presets if preset["key"] == key))

    assert resolved.problems == []
    assert {path for path in resolved.links if path.startswith("own.")} == {"own.pad.width"}
    box = state.loaded_modules["lib/box"]
    loaded = load_preset(box.BoxParams, key)
    assert resolved.values == serialize_default(loaded)
