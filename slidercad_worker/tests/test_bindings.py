"""group(bind=...) as the worker sees it: hidden in the schema, applied to the UI's values."""

from __future__ import annotations

import inspect
from pathlib import Path
from typing import Any

import pytest

from slidercad_worker import coercion, errors, schema
from slidercad_worker.state import WorkerState


def _model(bind_source: str) -> str:
    return (
        "from __future__ import annotations\n"
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n\n"
        "@dataclass\n"
        "class InnerParams:\n"
        "    size: float = param(1.0)\n"
        "    depth: float = param(2.0)\n\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    size: float = param(5.0)\n"
        f"    inner: InnerParams = group(InnerParams, bind={{'size': '{bind_source}'}})\n\n"
        "def create_box(params: BoxParams):\n"
        "    return params\n"
    )


def _schema(tmp_path: Path, bind_source: str) -> tuple[WorkerState, dict[str, Any]]:
    (tmp_path / "box.py").write_text(_model(bind_source), encoding="utf-8")
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    [model] = state.discover_models()[0]
    return state, state.get_schema(model["id"])


def test_a_bound_field_is_hidden_and_takes_its_source_value(tmp_path: Path) -> None:
    state, schema = _schema(tmp_path, "size")
    inner = next(f for f in schema["fields"] if f["name"] == "inner")
    hidden = {child["name"]: child.get("hidden", False) for child in inner["children"]}
    assert hidden == {"size": True, "depth": False}
    assert inner["bind"] == {"size": "size"}

    [model] = state.discover_models()[0]
    module = state.load_model_module(model["id"])[1]
    # The UI sends the bound field's unbound default; the model sees the source's value.
    params = coercion.instantiate_dataclass(module.BoxParams, {"size": 7, "inner": {"size": 1, "depth": 3}})
    assert (params.size, params.inner.size, params.inner.depth) == (7.0, 7.0, 3.0)


def test_assigning_in_a_model_binds_and_leaves_the_schema_alone(tmp_path: Path) -> None:
    state, before = _schema(tmp_path, "size")
    [model] = state.discover_models()[0]
    module = state.load_model_module(model["id"])[1]
    for _ in range(2):  # the class gets its hooks with its first instance
        params = coercion.instantiate_dataclass(module.BoxParams, {"size": 7, "inner": {"depth": 3}})
        params.size = 8.0
        assert (params.inner.size, params.inner.depth) == (8.0, 3.0)
        params.inner = module.InnerParams()
        assert (params.inner.size, params.inner.depth) == (8.0, 2.0)
    assert schema.introspect_dataclass(module.BoxParams)[1] == before["defaults"]
    assert inspect.signature(module.BoxParams).parameters.keys() == {"size", "inner"}


def test_a_broken_binding_fails_the_model_with_the_reason(tmp_path: Path) -> None:
    with pytest.raises(errors.HttpError) as exc_info:
        _schema(tmp_path, "sise")
    assert exc_info.value.status == 422
    assert "BoxParams.inner: bind 'size' to 'sise': BoxParams has no field 'sise'" in str(exc_info.value)
