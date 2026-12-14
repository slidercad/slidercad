"""when= validation as the worker sees it: valid rules pass into schema, broken ones fail 422."""

from __future__ import annotations

import json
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


def test_when_supports_enum_members_multi_unions_and_type_checking_siblings(tmp_path: Path) -> None:
    schema = _schema(
        tmp_path,
        "import enum\n"
        "from typing import TYPE_CHECKING\n"
        "from slidercad import group\n\n"
        "if TYPE_CHECKING:\n"
        "    from missing_mod import PreviewOnly\n\n"
        "class Mode(enum.Enum):\n"
        "    SLOT = 'slot'\n"
        "    HOLE = 'hole'\n\n"
        "@dataclass\n"
        "class CoreParams:\n"
        "    shape: Literal['round', 'square'] = param('round')\n\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    _ghost: PreviewOnly | None = None\n"
        "    mode: Mode = param(Mode.SLOT)\n"
        "    override: int | float | None = param(None)\n"
        "    core: CoreParams = group(CoreParams)\n"
        "    slot_len: float = param(10.0, when={'mode': Mode.SLOT})\n"
        "    custom_only: float = param(5.0, when={'override': None})\n"
        "    corner: float = param(2.0, when={'core.shape': 'square'})\n",
    )
    payload = json.dumps(schema)
    assert '"slot"' in payload
    slot_len = next(f for f in schema["fields"] if f["name"] == "slot_len")
    assert slot_len["when"] == {"mode": "slot"}
    custom_only = next(f for f in schema["fields"] if f["name"] == "custom_only")
    assert custom_only["when"] == {"override": None}
    corner = next(f for f in schema["fields"] if f["name"] == "corner")
    assert corner["when"] == {"core.shape": "square"}
