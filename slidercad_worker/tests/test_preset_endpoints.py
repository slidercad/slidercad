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


# A hook of the library "shop" that holds the lug of "lib". The user has changed lib's "play" from 5 to 6.
LINKED: dict[str, Any] = {
    "library_id": "shop",
    "defaults": DEFAULTS,
    "fields": FIELDS,
    "components": {
        "lib/lug": {
            **COMPONENTS["lib/lug"],
            "library_id": "lib",
            "presets": [
                {"key": "base", "links": {"head": "play"}},
                {"key": "big", "params": {"head": 7.0, "style": "domed"}},
            ],
        }
    },
    "variables": {"shop": {"play": 1.0, "mine": 9.0}, "lib": {"play": 6.0}},
    "library_variables": {"shop": {"play": 1.0}, "lib": {"play": 5.0}},
}


def test_resolve_says_what_each_field_is_linked_to() -> None:
    presets = [
        {"key": "base", "links": {"size": "play"}},
        {"key": "big", "component_presets": {"lug": "big"}, "params": {"size": 40.0}},
        {"key": "broken", "links": {"size": "gone"}},
    ]
    with running_worker_server() as (_, token, port):
        status, payload = _post(port, token, "/presets/resolve", {**LINKED, "presets": presets})
        assert status == 200
        flat = _post(port, token, "/presets/resolve", {**LINKED, "presets": presets, "variables": {"play": 1.0}})
    assert payload == {
        "ok": True,
        "presets": {
            "base": {"size": 1.0, "lug": {"size": 1.0, "head": 6.0, "style": "flat"}},
            "big": {"size": 40.0, "lug": {"size": 40.0, "head": 7.0, "style": "flat"}},
            "broken": {"size": 1.0, "lug": {"size": 1.0, "head": 6.0, "style": "flat"}},
        },
        "preset_links": {
            "base": {"size": "play", "lug.head": "lib/play"},
            "big": {},
            "broken": {"size": "gone", "lug.head": "lib/play"},
        },
        "below": {},
        "group_starts": {},
        "preset_hidden_links": {"base": {}, "big": {}, "broken": {}},
        "variable_overrides": {"base": {"lug.head": "lib/play"}, "big": {}, "broken": {"lug.head": "lib/play"}},
        "preset_errors": {"broken": "Field 'size' links to unknown variable 'gone'"},
        "components": {
            "lib/lug": {
                "base": {"size": 10.0, "head": 6.0, "style": "round"},
                "big": {"size": 10.0, "head": 7.0, "style": "domed"},
            }
        },
        "component_links": {"lib/lug": {"base": {"head": "lib/play"}, "big": {}}},
        "component_overrides": {"lib/lug": {"base": {"head": "lib/play"}, "big": {}}},
    }
    assert flat == (400, {"ok": False, "error": "variables.play must be an object"})


def test_resolve_keeps_hidden_component_links_out_of_editable_links() -> None:
    lug = {**FIELDS[1], "children": [{**child, "hidden": True} for child in FIELDS[1]["children"]]}
    body = {**LINKED, "fields": [FIELDS[0], lug], "presets": [{"key": "base"}]}
    with running_worker_server() as (_, token, port):
        status, payload = _post(port, token, "/presets/resolve", body)
    assert status == 200
    assert payload["preset_links"]["base"] == {}
    assert payload["preset_hidden_links"]["base"] == {"lug.head": "lib/play"}
    assert payload["variable_overrides"]["base"] == {"lug.head": "lib/play"}


def test_prepare_save_for_the_user_and_for_the_library() -> None:
    body = {
        **LINKED,
        "base_links": {"size": "play"},
        "params": {"size": 9.0, "lug": {"size": 9.0, "head": 6.0, "style": "flat"}},
        "links": {"size": "mine", "lug.head": "lib/play"},
    }
    with running_worker_server() as (_, token, port):
        status, payload = _post(port, token, "/presets/prepare-save", {**body, "scope": "user"})
        assert status == 200
        assert payload == {
            "ok": True,
            "component_presets": {},
            "baseline": {"size": 1.0, "lug": {"size": 15.0, "head": 6.0, "style": "flat"}},
            "params": {"size": 9.0, "lug": {"head": 6.0, "style": "flat"}},
            "links": {"size": "mine"},
            "user_links": {},
            "keep": [],
        }

        status, payload = _post(port, token, "/presets/prepare-save", {**body, "scope": "library"})
        assert status == 200
        assert payload["baseline"]["lug"]["head"] == payload["params"]["lug"]["head"] == 5.0
        assert (payload["links"], payload["user_links"]) == ({}, {"size": "mine"})
        assert payload["params"]["size"] == 9.0
        assert payload["keep"] == ["size"], "the library has this number in place of its Base link"

        unlinked = {**body, "scope": "library", "links": {}}
        status, payload = _post(port, token, "/presets/prepare-save", unlinked)
        assert (status, payload["keep"]) == (200, ["lug.head", "size"])


def test_prepare_save_refuses_links_that_cannot_be() -> None:
    body = {**LINKED, "params": DEFAULTS}
    with running_worker_server() as (_, token, port):

        def refusal(**changed: Any) -> tuple[int, str]:
            status, payload = _post(port, token, "/presets/prepare-save", {**body, **changed})
            return status, payload["error"]

        assert refusal(links={"size": "gone"}) == (422, "Field 'size' links to unknown variable 'gone'")
        assert refusal(links={"lug.size": "play"}) == (422, "Field 'lug.size' cannot be linked: hidden parameter")
        assert refusal(is_spec=True, links={"size": "play"}) == (422, "A spec's fields cannot be linked to variables")
        assert refusal(scope="shelf") == (400, "scope must be 'user' or 'library'")


def test_resolve_shows_inherited_links_hidden_by_a_user_layer() -> None:
    presets = [
        {"key": "base", "links": {"size": "play"}},
        {"key": "mine", "user_layer": {"params": {"size": 2, "lug": {"head": 3}}}},
    ]
    with running_worker_server() as (_, token, port):
        status, payload = _post(port, token, "/presets/resolve", {**LINKED, "presets": presets})
    assert status == 200
    assert payload["preset_links"]["mine"] == {}
    assert payload["below"] == {
        "mine": {"links": payload["preset_links"]["base"], "params": payload["presets"]["base"]}
    }


def test_optional_start_inherits_the_library_link_even_when_the_user_changed_the_component_preset() -> None:
    lug = {**FIELDS[1], "nullable": True, "component_preset": "small", "group_defaults": DEFAULTS["lug"]}
    component = LINKED["components"]["lib/lug"]
    small = {"key": "small", "links": {"head": "play"}, "user_layer": {"params": {"head": 8.0}}}
    body = {
        **LINKED,
        "defaults": {"size": 15.0, "lug": None},
        "fields": [FIELDS[0], lug],
        "presets": [{"key": "base"}],
        "components": {"lib/lug": {**component, "presets": [small]}},
    }
    with running_worker_server() as (_, token, port):
        status, payload = _post(port, token, "/presets/resolve", body)
        assert status == 200
        assert payload["preset_links"]["base"] == {}
        assert payload["component_links"]["lib/lug"]["small"] == {}
        start = payload["group_starts"]["lug"]
        assert start["links"] == {"lug.head": "lib/play"}
        assert start["params"]["head"] == 6.0
        lug["set_params"] = ["head"]
        status, payload = _post(port, token, "/presets/resolve", body)
        assert status == 200
        assert payload["group_starts"] == {}
