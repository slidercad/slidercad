"""Edits models at random, with reuse and from scratch, and expects the same geometry each time.

It looks for what nobody thought of: a model that reuse gets wrong. CI walks through the demo library. Before a
release, walk through others, and for longer (docs/RELEASING.md):

    SLIDERCAD_WALK_LIBRARIES=../slidercad-models SLIDERCAD_WALK_EDITS=25 pytest -n auto \
        slidercad_worker/tests/test_reuse_walk.py
"""

from __future__ import annotations

import copy
import os
import random
from collections.abc import Iterator
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker import cad_warmup, reuse, tessellate
from slidercad_worker.state import WorkerState

pytestmark = pytest.mark.cad

DEMO = Path(__file__).resolve().parents[2] / "examples" / "demo_library"
# All open at once, as one may import from another.
LIBRARIES = [
    Path(path).resolve() for path in filter(None, os.environ.get("SLIDERCAD_WALK_LIBRARIES", "").split(os.pathsep))
] or [DEMO]
EDITS = int(os.environ.get("SLIDERCAD_WALK_EDITS", "4"))


def _state(*, reuse: bool) -> WorkerState:
    return WorkerState([{"id": root.name, "name": root.name, "path": str(root)} for root in LIBRARIES], reuse=reuse)


def _models() -> list[str]:
    state = _state(reuse=False)
    try:
        return [
            model_id
            for model_id, meta in state.models.items()
            if meta.get("parametric") is not False and meta.get("role") != "spec" and not meta.get("parse_error")
        ]
    finally:
        state.configure([])


def _sliders(fields: list[dict[str, Any]]) -> Iterator[dict[str, Any]]:
    for field in fields:
        if field.get("children"):
            yield from _sliders(field["children"])
        elif field["type"] in ("float", "int", "bool", "enum"):
            yield field


def _moved(field: dict[str, Any], value: Any, rng: random.Random) -> Any:
    """Another value for a slider, not far from the one it has, as most others make no model at all."""
    if field["type"] == "bool":
        return not value
    if field["type"] == "enum":
        return rng.choice(field["choices"])
    low, high = max(field.get("min", value * 0.8), value * 0.8), min(field.get("max", value * 1.2 + 1), value * 1.2 + 1)
    moved = rng.uniform(low, max(low, high))
    return round(moved) if field["type"] == "int" else round(moved, 2)


def _walk(state: WorkerState, model_id: str) -> Iterator[dict[str, Any]]:
    """The model's own values, and then a slider or two moved at a time, sometimes back to where they were."""
    schema = state.get_schema(model_id)
    sliders, rng = list(_sliders(schema["fields"])), random.Random(model_id)
    values = schema["defaults"]
    past = [values]
    yield values
    for _ in range(EDITS):
        values = copy.deepcopy(rng.choice(past) if rng.random() < 0.25 else values)
        for field in rng.sample(sliders, min(len(sliders), rng.choice((1, 1, 2)))):
            *groups, name = field["path"].split(".")
            inside: Any = values
            for group in groups:
                inside = inside.get(group) if isinstance(inside, dict) else None
            if isinstance(inside, dict) and inside.get(name) is not None:
                inside[name] = _moved(field, inside[name], rng)
        past.append(values)
        yield values


def _builds(model_id: str, *, reuse: bool) -> tuple[list[Any], int]:
    """What each edit gives, and how many components came from a build before."""
    state, reused = _state(reuse=reuse), 0
    try:
        given: list[Any] = []
        for values in _walk(state, model_id):
            state._render_cache.clear()  # which would hide what a component gives for values it had before
            state.last_build = {}
            try:
                payload = state.render(model_id, values)
            except Exception as exc:  # values that make no model make none either way
                given.append((values, type(exc).__name__, str(exc), []))
                continue
            reused += payload["reuse"]["components_reused"]
            looks = [(part["name"], part["color"], part["alpha"]) for part in payload["shapes"]["parts"]]
            [(_, measures)] = list(state._shown.values())[-1:]
            given.append((values, looks, payload.get("preview_warning"), measures))
        return given, reused
    finally:
        state.configure([])


@pytest.mark.parametrize("model_id", _models())
def test_random_edits_give_what_a_build_from_scratch_does(model_id: str, monkeypatch: pytest.MonkeyPatch) -> None:
    pytest.importorskip("build123d")
    pytest.importorskip("ocp_tessellate")
    cad_warmup.wait()
    monkeypatch.setattr("sys.dont_write_bytecode", True)
    monkeypatch.setattr(reuse, "MIN_BUILD_MS", 0.0)
    with_reuse, reused = _builds(model_id, reuse=True)
    from_scratch, _ = _builds(model_id, reuse=False)
    for (values, *looks, measures), (_, *expected_looks, expected) in zip(with_reuse, from_scratch, strict=True):
        assert looks == expected_looks, values
        assert tessellate.same_measures(measures, expected), values
    if model_id == f"{DEMO.name}/gridfinity_bin":
        assert reused, "the walk no longer reuses anything, so it checks nothing"
