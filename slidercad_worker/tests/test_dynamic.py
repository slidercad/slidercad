"""Dynamic min/max/when/compatible: the schema lists them and the worker evaluates them."""

from __future__ import annotations

import json
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any

import pytest
from conftest import http_request, running_worker_server

from slidercad_worker import errors
from slidercad_worker.state import WorkerState

SPEC = """__role__ = "spec"
from dataclasses import dataclass
from slidercad import param
@dataclass
class ScrewParams:
    head: float = param(unit="mm")
"""
SPEC_PRESETS = {"presets": {"m3": {"params": {"head": 5.5}}, "m5": {"params": {"head": 8.5}}}}

# A component whose functions read its own params, wherever it is used.
COMPONENT = """__role__ = "component"
from dataclasses import dataclass
from slidercad import param
@dataclass
class EarParams:
    size: float = param(10.0, max=lambda p: p.limit)
    limit: float = param(6.0)
def create_ear(params: EarParams):
    return params
"""

MODEL = """from __future__ import annotations
from dataclasses import dataclass
from typing import Literal
from slidercad import group, param
from dyncomps.ear import EarParams
from dynspecs.screw import ScrewParams

@dataclass
class CutParams:
    width: float = param(10.0, min=2, max=lambda p: p.length / 2)
    count: int = param(3, when=lambda p: p.cut.width > 5)
    scale: float = param(1.0, max=lambda p: 1 / p.zero)

@dataclass
class BoxParams:
    length: float = param(40.0, max=100.0)
    zero: float = param(0.0)
    cut: CutParams = group(CutParams)
    extra: CutParams | None = group(CutParams, enabled=False)
    ear: EarParams = group(EarParams)
    screw: ScrewParams = group(
        ScrewParams,
        preset="m3",
        compatible=lambda s, p: s.head <= p.length / 5 or f"head {s.head} too wide",
    )
    bad: float = param(1.0, max=lambda p: True, min=lambda p: float("nan"))
    broken: float = param(1.0, when=lambda p: p.nothing)

def create_box(params: BoxParams):
    return params
"""


def _write(path: Path, text: str) -> None:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(text, encoding="utf-8")


def _library(tmp_path: Path, model: str = MODEL) -> list[dict[str, Any]]:
    root = tmp_path / "lib"
    _write(root / "dynspecs" / "screw.py", SPEC)
    _write(root / "dynspecs" / "screw.presets.json", json.dumps(SPEC_PRESETS))
    _write(root / "dyncomps" / "ear.py", COMPONENT)
    _write(root / "models" / "box.py", model)
    return [{"id": "lib", "name": "Lib", "path": str(root)}]


def _by_path(fields: list[dict[str, Any]], prefix: str = "") -> dict[str, dict[str, Any]]:
    found: dict[str, dict[str, Any]] = {}
    for f in fields:
        found[f["path"]] = f
        found.update(_by_path(f.get("children") or ()))
    return found


SCREWS = {"screw": {"m3": {"head": 5.5}, "m5": {"head": 8.5}}}


@pytest.fixture
def make_state(cad_warmup_done: None) -> Iterator[Callable[[list[dict[str, Any]]], WorkerState]]:
    """Build WorkerStates, and unload their libraries afterwards: every test's library reuses the module names."""
    made: list[WorkerState] = []

    def make(libraries: list[dict[str, Any]]) -> WorkerState:
        made.append(WorkerState(libraries))
        return made[-1]

    yield make
    for worker in made:
        worker._evict_project_modules()


@pytest.fixture
def state(tmp_path: Path, make_state: Callable[[list[dict[str, Any]]], WorkerState]) -> WorkerState:
    return make_state(_library(tmp_path))


def test_schema_lists_dynamic_keywords_and_drops_their_static_keys(state: WorkerState) -> None:
    fields = _by_path(state.get_schema("lib/models/box")["fields"])
    assert fields["cut.width"]["dynamic"] == ["max"]
    assert fields["cut.width"]["min"] == 2
    assert "max" not in fields["cut.width"]
    assert fields["cut.count"]["dynamic"] == ["when"]
    assert "when" not in fields["cut.count"]
    assert fields["screw"]["dynamic"] == ["compatible"]
    assert fields["bad"]["dynamic"] == ["min", "max"]
    assert "dynamic" not in fields["length"]
    assert fields["length"]["max"] == 100.0


def test_numbers_when_and_compatible_are_evaluated(state: WorkerState) -> None:
    answer = state.evaluate_dynamic("lib/models/box", {"length": 30, "cut": {"width": 8}}, SCREWS)
    fields = answer["fields"]
    assert answer["ok"] is True
    assert fields["cut.width"] == {"max": 15.0}
    assert fields["cut.count"] == {"when": True}
    assert fields["screw"] == {"compatible": {"m5": "head 8.5 too wide"}}


def test_when_reads_raw_values_and_is_false_when_the_condition_fails(state: WorkerState) -> None:
    fields = state.evaluate_dynamic("lib/models/box", {"cut": {"width": 4}}, {})["fields"]
    assert fields["cut.count"] == {"when": False}
    assert "screw" not in fields  # no candidates sent, nothing to say


def test_every_preset_fitting_is_an_empty_object_and_false_or_empty_string_has_no_reason(
    tmp_path: Path, make_state: Callable[[list[dict[str, Any]]], WorkerState]
) -> None:
    model = MODEL.replace('s.head <= p.length / 5 or f"head {s.head} too wide"', "s.head < 6 if s.head < 8 else ''")
    state = make_state(_library(tmp_path, model))
    fields = state.evaluate_dynamic("lib/models/box", {}, SCREWS)["fields"]
    assert fields["screw"] == {"compatible": {"m5": ""}}
    fits = state.evaluate_dynamic("lib/models/box", {}, {"screw": {"m3": {"head": 5.5}}})["fields"]
    assert fits["screw"] == {"compatible": {}}


@pytest.mark.parametrize(
    ("limits", "expected"),
    [
        ("min=2, max=lambda p: p.length / 20", {"max": "returned 1.5, below the minimum of 2"}),
        ("min=lambda p: p.length / 2, max=10", {"min": "returned 15, above the maximum of 10"}),
        ("min=lambda p: p.length / 2, max=lambda p: p.length / 4", {"max": "returned 7.5, below the minimum of 15"}),
    ],
)
def test_a_limit_that_crosses_the_other_is_the_models_error(
    tmp_path: Path,
    make_state: Callable[[list[dict[str, Any]]], WorkerState],
    limits: str,
    expected: dict[str, str],
) -> None:
    state = make_state(_library(tmp_path, MODEL.replace("min=2, max=lambda p: p.length / 2", limits)))
    width = state.evaluate_dynamic("lib/models/box", {"length": 30}, {})["fields"]["cut.width"]
    assert width["errors"] == expected
    assert not set(expected) & set(width)  # the crossed limit is not sent


def test_a_helper_returning_a_problem_or_none_can_be_compatible_as_it_is(
    tmp_path: Path, make_state: Callable[[list[dict[str, Any]]], WorkerState]
) -> None:
    model = MODEL.replace(
        's.head <= p.length / 5 or f"head {s.head} too wide"', '(f"head {s.head} too wide" if s.head > 8 else None)'
    )
    state = make_state(_library(tmp_path, model))
    fields = state.evaluate_dynamic("lib/models/box", {}, SCREWS)["fields"]
    assert fields["screw"] == {"compatible": {"m5": "head 8.5 too wide"}}


def test_a_failing_function_is_reported_for_its_field_only(
    state: WorkerState, capsys: pytest.CaptureFixture[str]
) -> None:
    fields = state.evaluate_dynamic("lib/models/box", {}, SCREWS)["fields"]
    assert fields["cut.width"] == {"max": 20.0}
    assert fields["cut.scale"].keys() == {"errors"}
    # Only the exception's name is fixed: newer Pythons drop "float" from the message.
    assert fields["cut.scale"]["errors"]["max"].startswith("ZeroDivisionError: ")
    assert fields["bad"]["errors"] == {
        "min": "returned nan, not a number",
        "max": "returned True, not a number",
    }
    assert fields["broken"] == {"errors": {"when": "AttributeError: 'BoxParams' object has no attribute 'nothing'"}}
    assert "[worker] dynamic lib/models/box cut.scale max: ZeroDivisionError" in capsys.readouterr().err


def test_a_preset_that_cannot_be_judged_stays_selectable(state: WorkerState) -> None:
    candidates = {"screw": {"m3": {"head": 5.5}, "odd": {"nonsense": 1}, "m5": {"head": 8.5}}}
    field = state.evaluate_dynamic("lib/models/box", {}, candidates)["fields"]["screw"]
    assert field["compatible"] == {"m5": "head 8.5 too wide"}
    assert field["errors"]["compatible"].startswith("odd: TypeError")


def test_fields_inside_a_disabled_group_are_skipped(state: WorkerState) -> None:
    fields = state.evaluate_dynamic("lib/models/box", {}, {})["fields"]
    assert not [path for path in fields if path.startswith("extra.")]
    enabled = state.evaluate_dynamic("lib/models/box", {"extra": {"width": 3}}, {})["fields"]
    assert enabled["extra.width"] == {"max": 20.0}


def test_a_linked_component_reads_its_own_params(state: WorkerState) -> None:
    fields = state.evaluate_dynamic("lib/models/box", {"length": 30, "ear": {"limit": 7}}, {})["fields"]
    assert fields["ear.size"] == {"max": 7}  # the ear's own `limit`, not the model's
    alone = state.evaluate_dynamic("lib/dyncomps/ear", {"limit": 9}, {})["fields"]
    assert alone["size"] == {"max": 9}


def test_unconvertible_values_fail_the_whole_answer_not_the_request(state: WorkerState) -> None:
    answer = state.evaluate_dynamic("lib/models/box", {"length": "wide"}, {})
    assert answer["ok"] is True
    assert answer["fields"] == {}
    assert answer["error"]


def test_models_without_functions_answer_empty(
    tmp_path: Path, make_state: Callable[[list[dict[str, Any]]], WorkerState]
) -> None:
    model = (
        "from dataclasses import dataclass\nfrom slidercad import param\n"
        "@dataclass\nclass PlainParams:\n    w: float = param(1.0, max=5)\n"
        "def create_plain(params: PlainParams):\n    return params\n"
    )
    root = tmp_path / "lib"
    _write(root / "plain.py", model)
    _write(root / "script.py", "from build123d import Box\nraise SystemExit\n")
    state = make_state([{"id": "lib", "name": "Lib", "path": str(root)}])
    assert state.evaluate_dynamic("lib/plain", {}, {}) == {"ok": True, "fields": {}}
    assert state.evaluate_dynamic("lib/script", {}, {}) == {"ok": True, "fields": {}}


def test_the_plan_is_dropped_with_the_module(state: WorkerState) -> None:
    state.get_schema("lib/models/box")
    assert "lib/models/box" in state._dynamic_plans
    state.evict_model("lib/models/box")
    assert "lib/models/box" not in state._dynamic_plans


def test_unknown_model_is_404(state: WorkerState) -> None:
    with pytest.raises(errors.HttpError) as exc_info:
        state.evaluate_dynamic("lib/models/nope", {}, {})
    assert exc_info.value.status == 404


def test_a_function_inside_a_list_item_fails_the_model_with_422(
    tmp_path: Path, make_state: Callable[[list[dict[str, Any]]], WorkerState]
) -> None:
    model = (
        "from dataclasses import dataclass\nfrom slidercad import param, param_list\n"
        "@dataclass\nclass HoleParams:\n    d: float = param(2.0, max=lambda p: 5)\n"
        "@dataclass\nclass PlateParams:\n    holes: list[HoleParams] = param_list(list)\n"
        "def create_plate(params: PlateParams):\n    return params\n"
    )
    root = tmp_path / "lib"
    _write(root / "plate.py", model)
    state = make_state([{"id": "lib", "name": "Lib", "path": str(root)}])
    with pytest.raises(errors.HttpError) as exc_info:
        state.get_schema("lib/plate")
    assert exc_info.value.status == 422
    assert str(exc_info.value) == (
        "HoleParams.d: max= is a function, and functions are not supported inside list items yet: use a fixed value"
    )


@pytest.mark.usefixtures("cad_warmup_done")
def test_dynamic_route_validates_and_answers(tmp_path: Path) -> None:
    with running_worker_server(_library(tmp_path)) as (worker, token, port):

        def post(body: dict[str, Any], model: str = "lib/models/box") -> tuple[int, dict[str, Any]]:
            status, _, raw = http_request(
                port, "POST", f"/models/{model}/dynamic", headers={"Authorization": f"Bearer {token}"}, body=body
            )
            return status, json.loads(raw)

        status, answer = post({"params": {"length": 30}, "spec_presets": SCREWS})
        assert status == 200
        assert answer["fields"]["cut.width"] == {"max": 15.0}
        assert answer["fields"]["screw"] == {"compatible": {"m5": "head 8.5 too wide"}}
        assert post({})[0] == 200
        assert post({"spec_presets": []})[0] == 400
        assert post({"spec_presets": {"screw": {"m3": 5}}})[0] == 400
        assert post({"params": []})[0] == 400
        assert post({}, "lib/models/nope")[0] == 404
        worker._evict_project_modules()


def test_spec_with_variant_groups_works_with_compatible_and_schema(
    tmp_path: Path, make_state: Callable[[list[dict[str, Any]]], WorkerState]
) -> None:
    variant_spec = """__role__ = "spec"
from dataclasses import dataclass
from slidercad import group, param

@dataclass
class ScrewHead:
    diameter: float = param(unit="mm")
    height: float = param(unit="mm")

@dataclass
class ScrewParams:
    major_diameter: float = param(unit="mm")
    pitch: float | None = param(None, unit="mm")
    socket: ScrewHead | None = group(ScrewHead, enabled=False)
    flat: ScrewHead | None = group(ScrewHead, enabled=False)
"""
    variant_presets = {
        "preferred": "m3",
        "presets": {
            "m3": {"label": "M3", "params": {"major_diameter": 3.0, "socket": {"diameter": 5.5, "height": 3.0}}},
            "m4": {
                "label": "M4",
                "params": {
                    "major_diameter": 4.0,
                    "pitch": 0.7,
                    "socket": {"diameter": 7.0, "height": 4.0},
                    "flat": {"diameter": 8.4, "height": 2.7},
                },
            },
        },
    }
    model = """from __future__ import annotations
from dataclasses import dataclass
from typing import Literal
from slidercad import group, param
from dynspecs.screw import ScrewParams

@dataclass
class LatchParams:
    head: Literal["socket", "flat"] = param("flat")
    screw: ScrewParams = group(
        ScrewParams,
        preset="m4",
        compatible=lambda s, p: getattr(s, p.head) is not None or f"No {p.head} head listed",
    )

def create_latch(params: LatchParams):
    return params
"""
    root = tmp_path / "lib"
    _write(root / "dynspecs" / "screw.py", variant_spec)
    _write(root / "dynspecs" / "screw.presets.json", json.dumps(variant_presets))
    _write(root / "models" / "latch.py", model)
    state = make_state([{"id": "lib", "name": "Lib", "path": str(root)}])

    spec_schema = state.get_schema("lib/dynspecs/screw")
    assert spec_schema["defaults"] == {"pitch": None, "socket": None, "flat": None}
    spec_fields = _by_path(spec_schema["fields"])
    assert "default" not in spec_fields["major_diameter"]
    assert spec_fields["pitch"]["nullable"] is True
    assert spec_fields["pitch"]["default"] is None
    assert spec_fields["flat"]["nullable"] is True
    assert "default" not in spec_fields["flat.diameter"]

    model_schema = state.get_schema("lib/models/latch")
    assert model_schema["defaults"]["screw"]["flat"] == {"diameter": 8.4, "height": 2.7}

    candidates = {"screw": {k: v["params"] for k, v in variant_presets["presets"].items()}}
    flat_eval = state.evaluate_dynamic("lib/models/latch", {"head": "flat"}, candidates)
    assert flat_eval["fields"]["screw"] == {"compatible": {"m3": "No flat head listed"}}
    socket_eval = state.evaluate_dynamic("lib/models/latch", {"head": "socket"}, candidates)
    assert socket_eval["fields"]["screw"] == {"compatible": {}}
