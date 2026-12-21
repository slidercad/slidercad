"""Auto spec presets: `group(Spec, preset=<function>, enabled=False)` on an optional spec."""

from __future__ import annotations

import json
from collections.abc import Callable, Iterator
from pathlib import Path

import pytest

from slidercad_worker import errors
from slidercad_worker.state import WorkerState

SPEC = """__role__ = "spec"
from dataclasses import dataclass
from slidercad import param
@dataclass
class BoltParams:
    head: float = param(unit="mm")
"""
PRESETS = {"presets": {"small": {"params": {"head": 5.5}}, "wide": {"params": {"head": 8.5}}}}

MODEL = """from __future__ import annotations
from dataclasses import dataclass
from slidercad import group, param
from autospecs.bolt import BoltParams

@dataclass
class PlugParams:
    depth: float = param(20.0)
    bolt: {annotation} = group(
        BoltParams, preset=lambda p: {pick}, enabled=False
    )

def create_plug(params: PlugParams):
    return params
"""


def _library(tmp_path: Path, annotation: str = "BoltParams | None", pick: str = '"wide" if p.depth > 10 else "small"'):
    root = tmp_path / "lib"
    for name, text in (("bolt.py", SPEC), ("bolt.presets.json", json.dumps(PRESETS))):
        (root / "autospecs").mkdir(parents=True, exist_ok=True)
        (root / "autospecs" / name).write_text(text, encoding="utf-8")
    (root / "models").mkdir(exist_ok=True)
    (root / "models" / "plug.py").write_text(MODEL.format(annotation=annotation, pick=pick), encoding="utf-8")
    return [{"id": "lib", "name": "Lib", "path": str(root)}]


@pytest.fixture
def make_state(cad_warmup_done: None) -> Iterator[Callable[..., WorkerState]]:
    made: list[WorkerState] = []

    def make(tmp_path: Path, **kwargs: str) -> WorkerState:
        made.append(WorkerState(_library(tmp_path, **kwargs)))
        return made[-1]

    yield make
    for worker in made:
        worker._evict_project_modules()


CANDIDATES = {"bolt": {"small": {"head": 5.5}, "wide": {"head": 8.5}}}


def test_schema_marks_the_group_auto_not_preset_toggled(tmp_path: Path, make_state: Callable[..., WorkerState]) -> None:
    schema = make_state(tmp_path).get_schema("lib/models/plug")
    bolt = next(f for f in schema["fields"] if f["name"] == "bolt")
    assert bolt["dynamic"] == ["preset"]
    assert bolt["nullable"] is True
    assert "component_preset" not in bolt
    assert schema["defaults"]["bolt"] is None


def test_an_auto_group_must_be_optional(tmp_path: Path, make_state: Callable[..., WorkerState]) -> None:
    with pytest.raises(errors.HttpError) as exc_info:
        make_state(tmp_path, annotation="BoltParams").get_schema("lib/models/plug")
    assert exc_info.value.status == 422
    assert "PlugParams.bolt: preset=<function> means Auto and needs an optional spec" in str(exc_info.value)


def test_evaluation_names_the_preset(tmp_path: Path, make_state: Callable[..., WorkerState]) -> None:
    state = make_state(tmp_path)
    assert state.evaluate_dynamic("lib/models/plug", {}, CANDIDATES)["fields"] == {"bolt": {"preset": "wide"}}
    shallow = state.evaluate_dynamic("lib/models/plug", {"depth": 5}, {})["fields"]
    assert shallow == {"bolt": {"preset": "small"}}  # no candidates sent: the key is not checked


def test_a_bad_answer_is_an_error_for_the_field(tmp_path: Path, make_state: Callable[..., WorkerState]) -> None:
    not_text = make_state(tmp_path, pick="5").evaluate_dynamic("lib/models/plug", {}, CANDIDATES)
    assert not_text["fields"] == {"bolt": {"errors": {"preset": "returned 5, not a preset key"}}}


def test_a_key_outside_the_candidates_is_an_error(tmp_path: Path, make_state: Callable[..., WorkerState]) -> None:
    state = make_state(tmp_path, pick='"m9"')
    answer = state.evaluate_dynamic("lib/models/plug", {}, CANDIDATES)
    assert answer["fields"]["bolt"]["errors"] == {"preset": "returned 'm9', which is not a preset of BoltParams"}
    assert "preset" not in answer["fields"]["bolt"]


def test_load_preset_leaves_an_auto_group_none(tmp_path: Path, make_state: Callable[..., WorkerState]) -> None:
    from slidercad import load_preset

    state = make_state(tmp_path)
    _, module = state.load_model_module("lib/models/plug")
    assert load_preset(module.PlugParams, "base").bolt is None


def test_update_defaults_refuses_a_change_to_an_auto_group(
    tmp_path: Path, make_state: Callable[..., WorkerState]
) -> None:
    state = make_state(tmp_path)
    source = tmp_path / "lib" / "models" / "plug.py"
    before = source.read_text(encoding="utf-8")
    answer = state.update_defaults(
        "lib/models/plug", {"depth": 20.0, "bolt": {"head": 8.5}}, dry_run=True, component_presets={"bolt": "wide"}
    )
    assert answer["ok"] is True
    assert answer["changes"] == []
    assert [(u["path"], u["reason_code"]) for u in answer["unsupported"]] == [("bolt", "auto_preset_group")]
    assert source.read_text(encoding="utf-8") == before
    unchanged = state.update_defaults("lib/models/plug", {"depth": 20.0, "bolt": None}, dry_run=True)
    assert unchanged["changes"] == []
