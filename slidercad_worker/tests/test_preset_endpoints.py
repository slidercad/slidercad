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


def test_prepare_save_passes_below_values_for_nullable_component_groups() -> None:
    fields: list[dict[str, Any]] = [
        {
            "name": "tab",
            "path": "tab",
            "type": "group",
            "component_id": "lib/tab",
            "nullable": True,
            "component_preset": "std",
            "group_defaults": {"w": 10.0},
            "children": [{"name": "w", "path": "tab.w", "type": "float"}],
        }
    ]
    defaults = {"tab": None}
    components = {
        "lib/tab": {
            "defaults": {"w": 10.0},
            "fields": [{"name": "w", "path": "w", "type": "float"}],
            "presets": [{"key": "std", "params": {"w": 10.0}}, {"key": "wide", "params": {"w": 20.0}}],
        }
    }
    with running_worker_server() as (_, token, port):
        # Enabling a group that `below` leaves disabled preserves its own preset key.
        status, payload = _post(
            port,
            token,
            "/presets/prepare-save",
            {
                "defaults": defaults,
                "fields": fields,
                "components": components,
                "params": {"tab": {"w": 10.0}},
                "component_presets": {"tab": "std"},
                "below": {"key": "off", "params": {}},
            },
        )
        assert status == 200
        assert payload["component_presets"] == {"tab": "std"}

        # Disabling a group that `below` enables records no component_presets entry.
        status, payload = _post(
            port,
            token,
            "/presets/prepare-save",
            {
                "defaults": defaults,
                "fields": fields,
                "components": components,
                "params": {"tab": None},
                "component_presets": {},
                "below": {"key": "on", "component_presets": {"tab": "wide"}, "params": {}},
            },
        )
        assert status == 200
        assert payload["component_presets"] == {}


def test_prepare_save_rejects_incomplete_spec_presets() -> None:
    fields: list[dict[str, Any]] = [
        {"name": "major_diameter", "path": "major_diameter", "label": "Major Diameter", "type": "float"},
        {"name": "pitch", "path": "pitch", "label": "Pitch", "type": "float", "default": None, "nullable": True},
        {
            "name": "flat",
            "path": "flat",
            "label": "Flat",
            "type": "group",
            "default": None,
            "nullable": True,
            "children": [
                {"name": "diameter", "path": "flat.diameter", "label": "Diameter", "type": "float"},
                {"name": "height", "path": "flat.height", "label": "Height", "type": "float"},
            ],
        },
    ]
    with running_worker_server() as (_, token, port):
        status, payload = _post(
            port,
            token,
            "/presets/prepare-save",
            {
                "is_spec": True,
                "defaults": {"pitch": None, "flat": None},
                "fields": fields,
                "components": {},
                "params": {"major_diameter": 4.0, "flat": {"diameter": 8.4}},
            },
        )
        assert status == 422
        assert payload["error"] == "Fill in required field(s) before saving: Flat · Height"

        status, payload = _post(
            port,
            token,
            "/presets/prepare-save",
            {
                "is_spec": True,
                "defaults": {"pitch": None, "flat": None},
                "fields": fields,
                "components": {},
                "params": {"major_diameter": 4.0, "pitch": None, "flat": None},
            },
        )
        assert status == 200
        assert payload["ok"] is True


def test_resolve_and_prepare_save_with_variable_links() -> None:
    fields: list[dict[str, Any]] = [
        {"name": "size", "path": "size", "type": "float"},
        {"name": "count", "path": "count", "type": "int"},
        {
            "name": "lug",
            "path": "lug",
            "type": "group",
            "nullable": True,
            "bind": {"size": "size"},
            "children": [
                {"name": "size", "path": "lug.size", "type": "float", "hidden": True},
                {"name": "head", "path": "lug.head", "type": "float"},
            ],
        },
    ]
    defaults = {"size": 15.0, "count": 2, "lug": {"size": 15.0, "head": 3.0}}
    variables = {"std_size": 25.0, "hole_count": 4.0, "frac": 1.5}

    with running_worker_server() as (_, token, port):
        status, payload = _post(
            port,
            token,
            "/presets/resolve",
            {
                "defaults": defaults,
                "fields": fields,
                "components": {},
                "variables": variables,
                "presets": [
                    {"key": "good", "links": {"size": "std_size", "count": "hole_count"}},
                    {"key": "bad_int", "links": {"count": "frac"}},
                    {"key": "missing", "links": {"size": "nope"}},
                ],
            },
        )
        assert status == 200
        assert payload["presets"]["good"] == {"size": 25.0, "count": 4, "lug": {"size": 25.0, "head": 3.0}}
        assert payload["preset_links"] == {
            "good": {"size": "std_size", "count": "hole_count"},
            "bad_int": {"count": "frac"},
            "missing": {"size": "nope"},
        }
        assert "good" not in payload["preset_errors"]
        assert "non-integer variable 'frac'" in payload["preset_errors"]["bad_int"]
        assert "unknown variable 'nope'" in payload["preset_errors"]["missing"]

        # prepare-save returns cleaned links (dropping links inside disabled groups) and resolves linked values.
        status, payload = _post(
            port,
            token,
            "/presets/prepare-save",
            {
                "defaults": defaults,
                "fields": fields,
                "components": {},
                "variables": variables,
                "params": {"size": 15.0, "count": 2, "lug": None},
                "links": {"size": "std_size", "count": "hole_count", "lug.head": "nope"},
            },
        )
        assert status == 200
        assert payload["links"] == {"size": "std_size", "count": "hole_count"}
        assert payload["params"]["size"] == 25.0
        assert payload["params"]["count"] == 4

        # prepare-save rejects non-integer variable on int field with 422.
        status, payload = _post(
            port,
            token,
            "/presets/prepare-save",
            {
                "defaults": defaults,
                "fields": fields,
                "components": {},
                "variables": variables,
                "params": {"size": 15.0, "count": 2, "lug": None},
                "links": {"count": "frac"},
            },
        )
        assert status == 422
        assert "non-integer variable 'frac'" in payload["error"]
