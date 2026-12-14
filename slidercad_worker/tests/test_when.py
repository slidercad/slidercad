"""when= validation as the worker sees it: valid rules pass into schema, broken ones fail 422."""

from __future__ import annotations

from pathlib import Path
from typing import Any

import pytest

from slidercad_worker import errors
from slidercad_worker.state import WorkerState


def _schema(tmp_path: Path, body: str) -> dict[str, Any]:
    (tmp_path / "box.py").write_text(
        "from __future__ import annotations\n"
        "from dataclasses import dataclass\n"
        "from typing import Literal\n"
        "from slidercad import param\n\n"
        f"{body}\n"
        "def create_box(params: BoxParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(tmp_path)}])
    [model] = state.discover_models()[0]
    return state.get_schema(model["id"])


def test_valid_when_passes_through_to_schema(tmp_path: Path) -> None:
    schema = _schema(
        tmp_path,
        "@dataclass\n"
        "class BoxParams:\n"
        "    style: Literal['flat', 'rounded'] = param('flat')\n"
        "    radius: float = param(2.0, when={'style': 'rounded'})\n",
    )
    radius = next(f for f in schema["fields"] if f["name"] == "radius")
    assert radius["when"] == {"style": "rounded"}


def test_unknown_when_field_fails_model_with_422(tmp_path: Path) -> None:
    with pytest.raises(errors.HttpError) as exc_info:
        _schema(
            tmp_path,
            "@dataclass\n"
            "class BoxParams:\n"
            "    style: Literal['flat', 'rounded'] = param('flat')\n"
            "    radius: float = param(2.0, when={'styl': 'rounded'})\n",
        )
    assert exc_info.value.status == 422
    assert "BoxParams.radius: when 'styl': BoxParams has no field 'styl'" in str(exc_info.value)


def test_invalid_when_literal_choice_fails_model_with_422(tmp_path: Path) -> None:
    with pytest.raises(errors.HttpError) as exc_info:
        _schema(
            tmp_path,
            "@dataclass\n"
            "class BoxParams:\n"
            "    style: Literal['flat', 'rounded'] = param('flat')\n"
            "    radius: float = param(2.0, when={'style': 'beveled'})\n",
        )
    assert exc_info.value.status == 422
    assert "invalid choice 'beveled'" in str(exc_info.value)
