"""The worker's preset endpoints: the shared engine over HTTP, without the build lock."""

from __future__ import annotations

import json
from typing import Any

from conftest import http_request, running_worker_server

FIELDS: list[dict[str, Any]] = [
    {"name": "size", "path": "size", "type": "float"},
    {
        "name": "lug",
        "path": "lug",
        "type": "group",
        "component_id": "lib/lug",
        "bind": {"size": "size"},
        "pinned_params": {"style": "flat"},
        "children": [
            {"name": "size", "path": "lug.size", "type": "float", "hidden": True},
            {"name": "head", "path": "lug.head", "type": "float"},
            {"name": "style", "path": "lug.style", "type": "str", "hidden": True},
        ],
    },
]
DEFAULTS = {"size": 15.0, "lug": {"size": 15.0, "head": 3.0, "style": "flat"}}
COMPONENTS = {
    "lib/lug": {
        "defaults": {"size": 10.0, "head": 3.0, "style": "round"},
        "fields": [
            {"name": "size", "path": "size", "type": "float"},
            {"name": "head", "path": "head", "type": "float"},
            {"name": "style", "path": "style", "type": "str"},
        ],
        "presets": [{"key": "base", "params": {}}, {"key": "big", "params": {"head": 5.0, "style": "domed"}}],
    }
}


def _post(port: int, token: str, path: str, body: dict[str, Any]) -> tuple[int, dict[str, Any]]:
    status, _, raw = http_request(port, "POST", path, headers={"Authorization": f"Bearer {token}"}, body=body)
    return status, json.loads(raw)


def test_resolve_answers_every_preset_while_a_build_holds_the_lock() -> None:
    with running_worker_server() as (state, token, port):
        body = {
            "defaults": DEFAULTS,
            "fields": FIELDS,
            "components": COMPONENTS,
            "presets": [{"key": "p40", "params": {"size": 40}, "component_presets": {"lug": "big"}}],
        }
        with state.lock:  # a CAD build in progress
            status, payload = _post(port, token, "/presets/resolve", body)
    assert status == 200
    # The lug preset, then the model's pin on its hidden style, then the bound size.
    assert payload["presets"]["p40"] == {"size": 40, "lug": {"size": 40, "head": 5.0, "style": "flat"}}
    # A component preset alone carries no group's pins.
    assert payload["components"]["lib/lug"] == {
        "base": {"size": 10.0, "head": 3.0, "style": "round"},
        "big": {"size": 10.0, "head": 5.0, "style": "domed"},
    }


def test_prepare_save_keeps_what_the_preset_needs_and_drops_bound_fields() -> None:
    with running_worker_server() as (_, token, port):
        body = {
            "defaults": DEFAULTS,
            "fields": FIELDS,
            "components": COMPONENTS,
            "params": {"size": 40, "lug": {"size": 40, "head": 6.0, "style": "flat"}},
            "component_presets": {"lug": "big"},
        }
        status, payload = _post(port, token, "/presets/prepare-save", body)
        assert status == 200
        assert payload["component_presets"] == {"lug": "big"}
        assert payload["baseline"]["lug"] == {"size": 10.0, "head": 5.0, "style": "flat"}
        assert payload["params"] == {"size": 40, "lug": {"head": 6.0, "style": "flat"}}

        status, payload = _post(port, token, "/presets/prepare-save", {"fields": {}})
        assert status == 400 and payload["error"] == "fields must be a list"


def test_prepare_save_measures_a_user_layer_against_the_preset_below() -> None:
    with running_worker_server() as (_, token, port):
        below = {"key": "p40", "params": {"size": 40}, "component_presets": {"lug": "big"}}
        body = {
            "defaults": DEFAULTS,
            "fields": FIELDS,
            "components": COMPONENTS,
            "params": {"size": 40, "lug": {"size": 40, "head": 6.0, "style": "flat"}},
            "component_presets": {"lug": "big"},
            "below": below,
        }
        status, payload = _post(port, token, "/presets/prepare-save", body)
        assert status == 200
        # The lug preset is the one below already picks, so the layer leaves it out.
        assert payload["component_presets"] == {}
        assert payload["baseline"]["size"] == 40
        assert payload["baseline"]["lug"]["head"] == 5.0
