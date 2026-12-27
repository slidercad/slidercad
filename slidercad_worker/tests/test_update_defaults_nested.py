"""update-defaults on component groups: specs inside them, bind=, and sections that start off."""

from __future__ import annotations

import json
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker.state import WorkerState

HEADER = "from __future__ import annotations\nfrom dataclasses import dataclass\nfrom slidercad import group, param\n"

SCREW = """__role__ = "spec"
@dataclass
class ScrewParams:
    diameter: float = param(unit="mm")
    head: float = param(unit="mm")
"""

LATCH = """__role__ = "component"
from specs.screw import ScrewParams
@dataclass
class LatchParams:
    width: float = param(20.0)
    screw: ScrewParams = group(ScrewParams, preset="m3")
    spare_screw: ScrewParams | None = group(ScrewParams, preset="m3", enabled=False)
    lock_screw: ScrewParams | None = group(ScrewParams, preset="m3")
def create_latch(params: LatchParams):
    return params
"""

ARM = """__role__ = "component"
from components.latch import LatchParams
@dataclass
class ArmParams:
    reach: float = param(50.0)
    latch: LatchParams = group(LatchParams, bind={"width": "reach"})
def create_arm(params: ArmParams):
    return params
"""

CLIP = """__role__ = "component"
@dataclass
class ClipParams:
    length: float = param(10.0)
    width: float = param(4.0)
def create_clip(params: ClipParams):
    return params
"""

M3, M5 = {"diameter": 3.0, "head": 5.5}, {"diameter": 5.0, "head": 8.5}

FILES = {
    "specs/screw.py": HEADER + SCREW,
    "specs/screw.presets.json": json.dumps(
        {
            "preferred": "m3",
            "presets": {
                "m3": {"label": "M3", "params": M3},
                "m3_twin": {"label": "M3 twin", "params": M3},
                "m5": {"label": "M5", "params": M5},
            },
        }
    ),
    "components/latch.py": HEADER + LATCH,
    "components/latch.presets.json": json.dumps(
        {"presets": {"big": {"label": "Big", "params": {"width": 30.0}, "component_presets": {"screw": "m5"}}}}
    ),
    "components/arm.py": HEADER + ARM,
    "components/clip.py": HEADER + CLIP,
    "components/clip.presets.json": json.dumps(
        {"presets": {"heavy": {"label": "Heavy", "params": {"length": 18.0, "width": 6.0}}}}
    ),
}

IMPORTS = (
    "from specs.screw import ScrewParams\n"
    "from components.latch import LatchParams\n"
    "from components.arm import ArmParams\n"
    "from components.clip import ClipParams\n"
)


class Model:
    """A model file with the given Params fields, in a library with the parts above."""

    def __init__(self, root: Path, fields: str, before: str = "") -> None:
        for name, text in FILES.items():
            (root / name).parent.mkdir(parents=True, exist_ok=True)
            (root / name).write_text(text, encoding="utf-8")
        self.path = root / "models" / "box.py"
        self.path.parent.mkdir(exist_ok=True)
        self.path.write_text(
            f"{HEADER}{IMPORTS}{before}@dataclass\nclass BoxParams:\n{fields}"
            "def create_box(params: BoxParams):\n    return params\n",
            encoding="utf-8",
        )
        self.state = WorkerState([{"id": "lib", "name": "Lib", "path": str(root)}])

    @property
    def source(self) -> str:
        return self.path.read_text(encoding="utf-8")

    def schema(self) -> dict[str, Any]:
        return self.state.get_schema("lib/models/box")

    def field(self, name: str) -> dict[str, Any]:
        return next(f for f in self.schema()["fields"] if f["name"] == name)

    def update(self, changes: dict[str, Any], picks: dict[str, str] | None = None) -> dict[str, Any]:
        """Apply `changes`, dotted paths over the model's defaults, as the app's Update Source File does."""
        params = json.loads(json.dumps(self.schema()["defaults"]))
        for path, value in changes.items():
            *parents, name = path.split(".")
            level = params
            for parent in parents:
                level = level[parent]
            level[name] = value
        preview = self.state.update_defaults("lib/models/box", params, component_presets=picks)
        applied = self.state.update_defaults(
            "lib/models/box", params, dry_run=False, expected_sha256=preview["sha256"], component_presets=picks
        )
        if applied["ok"]:
            self.schema()  # what was written must still load
        return applied


@pytest.fixture
def model(tmp_path: Path, cad_warmup_done: None) -> Iterator[Callable[..., Model]]:
    made: list[Model] = []

    def make(fields: str, before: str = "") -> Model:
        made.append(Model(tmp_path / "lib", fields, before))
        return made[-1]

    yield make
    for each in made:
        each.state._evict_project_modules()


def _refused(result: dict[str, Any]) -> dict[str, str]:
    return {item["path"]: item["reason_code"] for item in result["unsupported"]}


def _changed(result: dict[str, Any]) -> list[str]:
    return [change["path"] for change in result["changes"]]


@pytest.mark.parametrize(
    ("changes", "picks", "refused"),
    [
        ({"latch.screw": M5}, {"latch.screw": "m5"}, "latch.screw"),
        ({"latch.screw": M5}, {}, "latch.screw"),
        ({"latch.screw": {"diameter": "not-a-number"}}, {}, "latch.screw"),
        ({}, {"latch.screw": "m3_twin"}, "latch.screw"),  # another preset that holds the same values
        ({"latch.spare_screw": M3}, {"latch.spare_screw": "m3"}, "latch.spare_screw"),
        ({"arm.latch.screw": M5}, {"arm.latch.screw": "m5"}, "arm.latch.screw"),
    ],
)
def test_a_spec_preset_picked_inside_a_component_is_refused(
    model: Callable[..., Model], changes: dict[str, Any], picks: dict[str, str], refused: str
) -> None:
    box = model("    latch: LatchParams = group(LatchParams)\n    arm: ArmParams = group(ArmParams)\n")
    before = box.source
    result = box.update(changes, picks)
    assert not result["ok"]
    assert _refused(result) == {refused: "nested_spec_preset"}
    reason = result["unsupported"][0]["reason"]
    # bind= reaches only a group's own fields.
    assert "component preset" in reason and ("bind=" in reason) == (refused.count(".") == 1)
    assert box.source == before


def test_the_rest_is_applied_when_a_nested_spec_is_refused(model: Callable[..., Model]) -> None:
    box = model("    wall: float = param(2.0)\n    latch: LatchParams = group(LatchParams)\n")
    result = box.update({"wall": 3.0, "latch.width": 25.0, "latch.screw": M5}, {"latch.screw": "m5"})
    assert result["ok"]
    assert _changed(result) == ["wall", "latch.width"]
    assert _refused(result) == {"latch.screw": "nested_spec_preset"}
    assert 'params={"width": 25.0}' in box.source
    assert box.schema()["defaults"]["latch"] == {
        "width": 25.0,
        "screw": M3,
        "spare_screw": None,
        "lock_screw": M3,
    }


def test_a_component_preset_brings_its_own_spec_preset(model: Callable[..., Model]) -> None:
    box = model("    latch: LatchParams = group(LatchParams)\n")
    result = box.update({"latch.width": 30.0, "latch.screw": M5}, {"latch": "big", "latch.screw": "m5"})
    assert result["ok"] and result["unsupported"] == []
    assert 'latch: LatchParams = group(LatchParams, preset="big")' in box.source


def test_an_optional_spec_inside_a_component_can_be_switched_off_and_back(model: Callable[..., Model]) -> None:
    box = model("    latch: LatchParams = group(LatchParams)\n")
    result = box.update({"latch.lock_screw": None}, {"latch.lock_screw": "m3"})
    assert result["ok"] and result["unsupported"] == []
    assert 'params={"lock_screw": None}' in box.source

    # On again with another preset: refused, and the source goes on saying what it said.
    result = box.update({"latch.lock_screw": M5, "latch.width": 25.0}, {"latch.lock_screw": "m5"})
    assert result["ok"] and _refused(result) == {"latch.lock_screw": "nested_spec_preset"}
    assert box.schema()["defaults"]["latch"]["lock_screw"] is None

    result = box.update({"latch.lock_screw": M3, "latch.width": 20.0}, {"latch.lock_screw": "m3"})
    assert result["ok"] and result["unsupported"] == []
    assert "latch: LatchParams = group(\n        LatchParams,\n    )" in box.source


def test_specs_on_the_model_and_in_its_own_groups_still_take_a_preset(model: Callable[..., Model]) -> None:
    core = '@dataclass\nclass CoreParams:\n    screw: ScrewParams = group(ScrewParams, preset="m3")\n'
    box = model(
        '    screw: ScrewParams = group(ScrewParams, preset="m3")\n    core: CoreParams = group(CoreParams)\n', core
    )
    result = box.update({"screw": M5, "core.screw": M5}, {"screw": "m5", "core.screw": "m5"})
    assert result["ok"] and result["unsupported"] == []
    assert box.source.count('group(ScrewParams, preset="m5")') == 2


def test_a_bound_component_field_is_never_written(model: Callable[..., Model]) -> None:
    fields = (
        '    screw: ScrewParams = group(ScrewParams, preset="m5")\n'
        "    wall: float = param(2.0)\n"
        '    latch: LatchParams = group(LatchParams, bind={"screw": "screw", "width": "wall"})\n'
        '    clip: ClipParams = group(ClipParams, bind={"width": "wall"})\n'
    )
    box = model(fields)
    result = box.update({})
    assert (result["changes"], result["unsupported"]) == ([], [])

    result = box.update({"clip.length": 12.0, "latch.lock_screw": None})
    assert result["ok"] and _changed(result) == ["latch.lock_screw", "clip.length"]
    assert 'params={"length": 12.0}' in box.source
    assert 'params={"lock_screw": None}' in box.source
    assert box.schema()["defaults"]["latch"]["screw"] == M5


def test_a_bound_field_inside_a_component_or_a_local_group_is_not_a_change(model: Callable[..., Model]) -> None:
    core = "@dataclass\nclass CoreParams:\n    depth: float = param(1.0)\n"
    box = model(
        "    wall: float = param(2.0)\n"
        '    core: CoreParams = group(CoreParams, bind={"depth": "wall"})\n'
        "    arm: ArmParams = group(ArmParams)\n",
        core,
    )
    assert box.update({})["changes"] == []
    result = box.update({"arm.reach": 60.0, "arm.latch.width": 60.0})
    assert result["ok"] and _changed(result)[0] == "arm.reach"
    assert 'params={"reach": 60.0}' in box.source


@pytest.mark.parametrize("enabled", ["", "enabled=False, ", "enabled=True, "])
def test_switching_a_group_keeps_its_preset_and_params(model: Callable[..., Model], enabled: str) -> None:
    extra = "@dataclass\nclass ExtraParams:\n    width: float = param(10.0)\n"
    box = model(
        f'    clip: ClipParams | None = group(ClipParams, {enabled}preset="heavy", params={{"length": 25.0}})\n'
        f'    extra: ExtraParams | None = group(ExtraParams, {enabled}params={{"width": 50.0}})\n',
        extra,
    )
    clip, extra_values = {"length": 25.0, "width": 6.0}, {"width": 50.0}
    assert box.field("clip")["group_defaults"] == clip
    if enabled != "enabled=False, ":
        result = box.update({"clip": None, "extra": None}, {"clip": "heavy"})
        assert result["ok"] and _changed(result) == ["clip", "extra"]
    assert box.schema()["defaults"] == {"clip": None, "extra": None}
    assert box.field("clip")["group_defaults"] == clip
    assert box.field("extra")["group_defaults"] == extra_values

    result = box.update({"clip": clip, "extra": extra_values}, {"clip": "heavy"})
    assert result["ok"] and _changed(result) == ["clip", "extra"]
    assert box.schema()["defaults"] == {"clip": clip, "extra": extra_values}
    assert 'preset="heavy"' in box.source and "class ExtraParams:\n    width: float = param(10.0)" in box.source


def test_switching_on_a_component_with_another_preset_or_value(model: Callable[..., Model]) -> None:
    box = model(
        '    clip: ClipParams | None = group(ClipParams, enabled=False, preset="heavy", params={"length": 25.0})\n'
    )
    result = box.update({"clip": {"length": 30.0, "width": 6.0}}, {"clip": "heavy"})
    assert _changed(result) == ["clip", "clip.length"]
    assert 'preset="heavy"' in box.source and 'params={"length": 30.0}' in box.source

    result = box.update({"clip": {"length": 10.0, "width": 4.0}}, {"clip": "base"})
    assert result["ok"] and "clip (preset)" in _changed(result)
    assert "preset=" not in box.source and "params=" not in box.source


def test_a_value_that_params_sets_is_not_written_to_the_class(model: Callable[..., Model]) -> None:
    extra = "@dataclass\nclass ExtraParams:\n    width: float = param(10.0)\n    depth: float = param(5.0)\n"
    box = model('    extra: ExtraParams = group(ExtraParams, params={"width": 50.0})\n', extra)
    assert box.update({})["changes"] == []
    result = box.update({"extra.width": 60.0, "extra.depth": 6.0})
    assert result["ok"] and _changed(result) == ["extra.depth"]
    assert _refused(result) == {"extra.width": "set_by_group_params"}
    assert box.schema()["defaults"]["extra"] == {"width": 50.0, "depth": 6.0}
