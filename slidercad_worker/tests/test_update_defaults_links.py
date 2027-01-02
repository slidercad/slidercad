"""update-defaults where presets and variables give values that the source does not say."""

from __future__ import annotations

import ast
import json
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker.state import WorkerState

HEADER = "from __future__ import annotations\nfrom dataclasses import dataclass\nfrom slidercad import group, param\n"

# The variable has moved on from the 4.0 in the source, as when another program changed it.
CLIP = f"""{HEADER}__role__ = "component"
@dataclass
class ClipParams:
    length: float = param(4.0)
    width: float = param(10.0)
def create(params: ClipParams):
    return params
"""

BOX = f"""{HEADER}from components.clip import ClipParams
@dataclass
class LidParams:
    lip: float = param(1.0, unit="mm")
    height: float = 3.0
@dataclass
class BoxParams:
    size: float = param(40.0, min=10.0)  # the outside
    count: int = 2
    lid: LidParams = group(LidParams)
    clip: ClipParams = GROUP
def create(params: BoxParams):
    return params
"""


class Box:
    """The box model with the given ``clip`` group."""

    def __init__(self, root: Path, clip: str) -> None:
        files = {
            "components/clip.py": CLIP,
            "components/clip.presets.json": json.dumps(
                {
                    "base": {"label": "Plain", "links": {"length": "play"}},
                    "presets": {"wide": {"params": {"width": 20.0}}},
                }
            ),
            "variables.json": json.dumps({"variables": {"play": {"value": 5.0}}}),
            "box.py": BOX.replace("GROUP", clip),
        }
        for name, text in files.items():
            (root / name).parent.mkdir(parents=True, exist_ok=True)
            (root / name).write_text(text, encoding="utf-8")
        self.path = root / "box.py"
        self.state = WorkerState([{"id": "lib", "name": "Lib", "path": str(root)}])

    @property
    def source(self) -> str:
        return self.path.read_text(encoding="utf-8")

    @property
    def clip(self) -> str:
        """The source of the ``clip`` group on one line."""
        found = next(
            n
            for n in ast.walk(ast.parse(self.source))
            if isinstance(n, ast.AnnAssign) and "clip" in ast.unparse(n.target)
        )
        assert found.value is not None
        return ast.unparse(found.value)

    def update(
        self, params: dict[str, Any], *, keep: list[str] | None = None, **picks: str
    ) -> dict[str, tuple[Any, Any]]:
        """Write ``params``, and give what changed by path."""
        seen = self.state.update_defaults("lib/box", params, component_presets=picks, keep=keep)
        assert seen["unsupported"] == []
        done = self.state.update_defaults(
            "lib/box", params, dry_run=False, expected_sha256=seen["sha256"], component_presets=picks, keep=keep
        )
        assert done["ok"], done
        assert done["updated"] == len(seen["changes"])
        return {change["path"]: (change["old_value"], change["new_value"]) for change in seen["changes"]}


@pytest.fixture
def box(tmp_path: Path, cad_warmup_done: None) -> Iterator[Callable[..., Box]]:
    made: list[Box] = []

    def make(clip: str = "group(ClipParams)") -> Box:
        made.append(Box(tmp_path / "lib", clip))
        return made[-1]

    yield make
    for each in made:
        each.state._evict_project_modules()


def test_only_the_literal_of_a_linked_field_is_rewritten(box: Callable[..., Box]) -> None:
    model = box()
    before = model.source
    assert model.update({"size": 42.5, "lid": {"lip": 1.25}}) == {"size": (40.0, 42.5), "lid.lip": (1.0, 1.25)}
    assert model.source == before.replace("param(40.0,", "param(42.5,").replace("param(1.0,", "param(1.25,")


def test_a_whole_number_in_an_int_field_is_written_as_one(box: Callable[..., Box]) -> None:
    model = box()
    assert model.update({"count": 3.0}) == {"count": (2, 3)}
    assert "count: int = 3\n" in model.source


def test_a_literal_that_has_the_value_already_is_left_alone(box: Callable[..., Box]) -> None:
    model = box()
    before = model.source
    assert model.update({"size": 40.0, "count": 2, "lid": {"lip": 1, "height": 3.0}}) == {}
    assert model.source == before


def test_a_field_in_a_component_group_leaves_what_else_the_group_sets(box: Callable[..., Box]) -> None:
    model = box('group(ClipParams, preset="wide", params={"length": 9.0, "width": 12.0})')
    assert model.update({"clip": {"length": 7.0}}) == {"clip.length": (9.0, 7.0)}
    assert model.clip == "group(ClipParams, preset='wide', params={'length': 7.0, 'width': 12.0})"


def test_a_components_own_variable_is_no_change_of_the_model(box: Callable[..., Box]) -> None:
    """The page shows the variable's value, which the class it is for does not have in its source."""
    model = box()
    before = model.source
    assert model.update({"clip": {"length": 5.0, "width": 10.0}}) == {}
    assert model.source == before


def test_the_number_in_the_components_source_is_a_change_from_its_variable(box: Callable[..., Box]) -> None:
    model = box()
    assert model.update({"clip": {"length": 4.0, "width": 10.0}}) == {"clip.length": (5.0, 4.0)}
    assert model.clip == "group(ClipParams, params={'length': 4.0})"
    assert model.update({"clip": {"length": 4.0, "width": 10.0}}) == {}


def test_params_that_hold_a_field_off_its_variable_stay(box: Callable[..., Box]) -> None:
    model = box('group(ClipParams, params={"length": 5.0})')
    assert model.update({"clip": {"length": 5.0, "width": 12.0}}) == {"clip.width": (10.0, 12.0)}
    assert model.clip == "group(ClipParams, params={'length': 5.0, 'width': 12.0})"


def test_another_component_preset_brings_its_own_values_and_variables(box: Callable[..., Box]) -> None:
    model = box('group(ClipParams, params={"length": 5.0})')
    changes = model.update({"clip": {"length": 5.0, "width": 20.0}}, clip="wide")
    assert changes == {"clip (preset)": ("base", "wide"), "clip.width": (10.0, 20.0)}
    assert model.clip == "group(ClipParams, preset='wide')"


def test_unlinking_inherited_component_variable_at_same_value_writes_params(box: Callable[..., Box]) -> None:
    model = box()
    assert model.update({"clip": {"length": 5.0, "width": 10.0}}, keep=["clip.length"]) == {"clip.length": (5.0, 5.0)}
    assert model.clip == "group(ClipParams, params={'length': 5.0})"
    assert model.update({"clip": {"length": 5.0, "width": 10.0}}, keep=["clip.length"]) == {}


def test_unlinking_inherited_component_variable_alongside_value_edit(box: Callable[..., Box]) -> None:
    model = box()
    assert model.update({"clip": {"length": 5.0, "width": 12.0}}, keep=["clip.length"]) == {
        "clip.width": (10.0, 12.0),
        "clip.length": (5.0, 5.0),
    }
    assert model.clip == "group(ClipParams, params={'length': 5.0, 'width': 12.0})"
