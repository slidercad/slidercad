"""`slidercad-cli preset save`. Go's own tests cover how `internal/presets` writes what it is asked to."""

from __future__ import annotations

import json
import sys
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import preset_store, workspace

from .conftest import Cli, Library, on_screen, preset_entry

Requests = list[dict[str, Any]]


def _read(path: Path) -> dict[str, Any]:
    return json.loads(path.read_text(encoding="utf-8"))


def _library_presets(lib: Library, model: str = "box") -> Path:
    return lib.root / model / "presets.json"


# What the CLI works out, without Go.


def test_what_go_is_asked_to_write(lib: Library, cli: Cli, store_requests: Requests) -> None:
    cli.ok("preset", "save", "lib/box", "my-big_desk", "--with", "width=55", "--with", "tab=wide")

    [request] = store_requests
    values = request.pop("values")
    assert request == {
        "op": "save",
        "model_id": "lib/box",
        "model_dir": str(lib.root / "box"),
        "user_root": str(lib.config.parent / "presets"),
        "library_only": False,
        "key": "my-big_desk",
        "scope": "user",
        "label": "My Big Desk",
        "description": None,
    }
    assert values["full_snapshot"] is False
    assert values["component_presets"] == {"tab": "wide"}
    assert (values["params"]["width"], values["baseline"]["width"]) == (55, 40.0)
    # The values of the component's preset are what the preset starts from, and so are not stored.
    assert values["params"]["tab"]["size"] == values["baseline"]["tab"]["size"] == 9.0
    # An optional group that is off still has its fields in the shape.
    assert values["baseline"]["lid"] is None
    assert values["schema_shape"]["lid"] == {"lip": 1.0}

    # Options may appear between the model and the preset key as well.
    cli.ok("preset", "save", "lib/box", "--with", "width=55", "after_flag")
    assert store_requests[-1]["key"] == "after_flag"
    assert store_requests[-1]["values"]["params"]["width"] == 55


def test_the_values_a_save_starts_from(lib: Library, cli: Cli, store_requests: Requests) -> None:
    lib.save("box", base={"params": {"width": 44}}, presets={"big": {"params": {"style": "ribbed"}}})

    def start(*args: str) -> tuple[float, str]:
        cli.ok("preset", "save", "lib/box", *args)
        params = store_requests[-1]["values"]["params"]
        return params["width"], params["style"]

    assert start("new") == (40.0, "plain")  # the model's defaults
    assert start("new", "--from", "base") == (44, "plain")  # Base as the user has it
    assert start("new", "--from", "big") == (80.0, "ribbed")
    assert start("big") == (80.0, "ribbed")  # itself
    assert start("big", "--from", "base") == (44, "plain")
    assert start("big", "--with", "width=81") == (81, "ribbed")


def test_changes_to_a_library_preset_are_measured_against_it(lib: Library, cli: Cli, store_requests: Requests) -> None:
    lib.save("box", presets={"big": {"params": {"style": "ribbed"}}})

    cli.ok("preset", "save", "lib/box", "big", "--with", "width=81")
    values, label = store_requests[-1]["values"], store_requests[-1]["label"]
    assert (values["baseline"]["width"], values["baseline"]["style"], label) == (80.0, "plain", None)

    cli.ok("preset", "save", "lib/box", "big", "--scope", "library")
    assert store_requests[-1]["values"]["baseline"]["width"] == 40.0


@pytest.mark.parametrize(
    ("settings", "key", "asked", "scope"),
    [
        ({}, "new", None, "user"),
        ({"preset_save_scope": "library"}, "new", None, "library"),
        ({"preset_save_scope": "library"}, "mine", None, "user"),
        ({"preset_save_scope": "library"}, "base", None, "user"),
        ({"preset_save_scope": "library"}, "big", None, "library"),
        ({"preset_save_scope": "library"}, "new", "user", "user"),
        ({}, "big", None, "user"),
        ({}, "big", "library", "library"),
        ({"read_only": True, "preset_save_scope": "library"}, "new", None, "user"),
        ({"read_only": True}, "big", "user", "user"),
    ],
)
def test_where_a_preset_goes(
    lib: Library,
    cli: Cli,
    store_requests: Requests,
    settings: dict[str, Any],
    key: str,
    asked: str | None,
    scope: str,
) -> None:
    lib.configure(**settings)
    lib.save("box", presets={"mine": preset_entry(width=60)})
    cli.ok("preset", "save", "lib/box", key, *(["--scope", asked] if asked else []))
    assert store_requests[-1]["scope"] == scope


def test_a_library_named_on_the_command_line_has_no_user_presets(
    lib: Library, cli: Cli, store_requests: Requests
) -> None:
    lib.config.write_text("{}", encoding="utf-8")
    there = ("--library", str(lib.root))

    cli.ok("preset", "save", "lib/box", "new", *there)
    assert (store_requests[-1]["scope"], store_requests[-1]["library_only"]) == ("library", True)
    assert store_requests[-1]["user_root"] == ""

    assert "--scope library" in cli.refused("preset", "save", "lib/box", "new", "--scope", "user", *there)["error"]
    assert "defaults update" in cli.refused("preset", "save", "lib/box", "base", *there)["error"]
    assert "--library DIR" in cli.misused("preset", "save", str(lib.root / "box"), "new")
    assert len(store_requests) == 1


def test_refusals_ask_go_for_nothing(lib: Library, cli: Cli, store_requests: Requests) -> None:
    lib.save("box", presets={"mine": preset_entry(width=60)})
    box = lib.root / "box" / "box.py"
    box.write_text(box.read_text(encoding="utf-8").replace('param(40.0, unit="mm")', "param(40.0, max=90)"), "utf-8")

    past = cli.refused("preset", "save", "lib/box", "new", "--with", "width=91")
    assert [(v["path"], v["value"], v["max"]) for v in past["violations"]] == [("width", 91, 90)]
    for args, message in {
        ("lib/box", "base", "--scope", "library"): "defaults update",
        ("lib/box", "mine", "--scope", "library"): "one of your own presets",
        ("lib/specs/screw", "m5"): "Fill in required field(s) before saving",
    }.items():
        assert message in cli.refused("preset", "save", *args)["error"]

    lib.configure(read_only=True)
    assert "--scope user" in cli.refused("preset", "save", "lib/box", "new", "--scope", "library")["error"]
    assert (
        "read-only"
        in cli.refused("preset", "save", str(lib.root / "box" / "box.py"), "new", "--library", str(lib.root / "box"))[
            "error"
        ]
    )
    _library_presets(lib).write_text('{"presets": []}', encoding="utf-8")
    assert "'presets' must be an object" in cli.refused("preset", "save", "lib/box", "new")["error"]
    assert store_requests == []


def test_component_pick_checks_skip_disabled_groups_and_refuse_spec_base(
    lib: Library, cli: Cli, store_requests: Requests
) -> None:
    _library_presets(lib).write_text(
        json.dumps(
            {
                "presets": {
                    "stale": {"label": "Stale", "component_presets": {"spare": "removed"}},
                    "bad_spec": {"label": "Bad Spec", "component_presets": {"tab.screw": "base"}},
                }
            }
        ),
        encoding="utf-8",
    )

    # Disabling a group with a deleted component preset repairs the preset instead of refusing it.
    cli.ok("preset", "save", "lib/box", "stale", "--with", "spare=null")
    assert "spare" not in store_requests[-1]["values"]["component_presets"]

    # An active spec group cannot stay on "base".
    assert "does not have" in cli.refused("preset", "save", "lib/box", "bad_spec")["error"]


@pytest.mark.parametrize(
    ("arguments", "message"),
    [
        ([], "takes ID_OR_FILE KEY"),
        (["--current"], "takes ID_OR_FILE KEY"),
        (["", "a"], "takes ID_OR_FILE KEY"),
        (["   ", "a"], "takes ID_OR_FILE KEY"),
        (["lib/box"], "takes ID_OR_FILE KEY"),
        (["lib/box", "a", "b"], "unrecognized arguments"),
        (["--current", "lib/box", "a"], "takes ID_OR_FILE KEY"),
        (["--current", "a", "--from", "big"], "--current already has the preset"),
        (["--current", "a"], "SliderCAD is not running"),
        (["lib/box", "my box"], "cannot be empty or hold spaces"),
        (["lib/box", ""], "cannot be empty or hold spaces"),
        (["lib/box", "a", "--from", "huge"], "Unknown preset 'huge'"),
        (["lib/box", "a", "--with", "nope=1"], "no such parameter"),
        (["lib/specs/screw", "base"], "A spec has no base preset"),
        (["lib/specs/screw", "a", "--from", "base"], "Unknown preset 'base'"),
        (["lib/box", "a", "--scope", "mine"], "invalid choice"),
    ],
)
def test_invalid_arguments_exit_2(
    lib: Library,
    cli: Cli,
    store_requests: Requests,
    monkeypatch: pytest.MonkeyPatch,
    arguments: list[str],
    message: str,
) -> None:
    monkeypatch.setenv("SLIDERCAD_OPEN_MODEL_FILE", "")
    assert message in cli.misused("preset", "save", *arguments)
    assert store_requests == []


def test_current_saves_what_is_on_screen(
    lib: Library, cli: Cli, store_requests: Requests, open_in_app: Callable[..., None]
) -> None:
    picks = {"tab": "wide", "tab.screw": "m3"}
    params = on_screen(width=81, tab={"size": 9.0, "screw": {"d": 3.0}})
    open_in_app(model="lib/box", preset="big", params=params, component_presets=picks)
    cli.ok("preset", "save", "--current", "desk", "--with", "holes=[3]")
    values = store_requests[-1]["values"]
    assert (values["params"]["width"], values["params"]["holes"], values["component_presets"]) == (
        81,
        [3],
        {"tab": "wide"},
    )

    open_in_app(model="lib/specs/screw", preset="m3", params={"d": 3.2}, component_presets={})
    cli.ok("preset", "save", "--current", "m3_loose")
    values = store_requests[-1]["values"]
    assert (values["params"], values["full_snapshot"]) == ({"d": 3.2}, True)


# How the store is started.


def test_the_store_is_the_launcher_or_go_in_a_checkout(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(preset_store, "_REPO_ROOT", tmp_path)
    monkeypatch.setattr(preset_store.shutil, "which", lambda name: f"/bin/{name}")
    with pytest.raises(workspace.SetupError, match="needs the slidercad-cli command"):
        preset_store.save({})

    main = tmp_path / "cmd" / "slidercad-cli" / "main.go"
    main.parent.mkdir(parents=True)
    main.touch()
    flag = "--internal-preset-store"
    assert preset_store._command() == (["/bin/go", "run", "./cmd/slidercad-cli", flag], tmp_path)
    monkeypatch.setenv("SLIDERCAD_CLI_BIN", "/opt/slidercad-cli")
    assert preset_store._command() == (["/opt/slidercad-cli", flag], None)

    monkeypatch.delenv("SLIDERCAD_CLI_BIN")
    monkeypatch.setattr(preset_store.shutil, "which", lambda name: None)
    with pytest.raises(workspace.SetupError, match="needs the slidercad-cli command"):
        preset_store.save({})


def test_an_answer_that_is_none_is_a_setup_error(monkeypatch: pytest.MonkeyPatch) -> None:
    def answering(code: str) -> None:
        monkeypatch.setattr(preset_store, "_command", lambda: ([sys.executable, "-c", code], None))

    answering("import sys; sys.exit('no Go here')")
    with pytest.raises(workspace.SetupError, match="no Go here"):
        preset_store.save({})
    answering('import json, sys; json.load(sys.stdin); print(\'{"ok": false, "error": "taken"}\'); sys.exit(1)')
    with pytest.raises(preset_store.StoreError, match="taken"):
        preset_store.save({"label": "é"})
    monkeypatch.setattr(preset_store, "_command", lambda: (["/no/such/command"], None))
    with pytest.raises(workspace.SetupError, match="Could not run"):
        preset_store.save({})


def test_without_a_store_it_exits_2(lib: Library, cli: Cli, monkeypatch: pytest.MonkeyPatch) -> None:
    monkeypatch.setattr(preset_store, "_REPO_ROOT", lib.root)
    assert "needs the slidercad-cli command" in cli.misused("preset", "save", "lib/box", "new")


# With the real store.


def test_a_preset_is_created_and_changed(lib: Library, cli: Cli, real_store: None) -> None:
    saved = cli.ok("preset", "save", "lib/box", "desk", "--with", "width=55", "--with", "tab=wide")
    assert saved == {
        "version": 1,
        "ok": True,
        "id": "lib/box",
        "action": "created",
        "key": "desk",
        "scope": "user",
        "path": str(lib.user_file("box")),
        "label": "Desk",
        "description": "",
        "component_presets": {"tab": "wide"},
        "params": {"width": 55},
        "verification_reset": False,
    }

    cli.ok("preset", "save", "lib/box", "desk", "--label", "My Desk", "--description", "At home")
    cli.ok("preset", "save", "lib/box", "desk", "--with", "style=ribbed")
    assert _read(lib.user_file("box")) == {
        "model": "lib/box",
        "presets": {
            "desk": {
                "label": "My Desk",
                "description": "At home",
                "component_presets": {"tab": "wide"},
                "params": {"style": "ribbed", "width": 55},
            }
        },
    }
    assert cli.ok("preset", "save", "lib/box", "desk")["action"] == "unchanged"
    assert cli.ok("preset", "save", "lib/box", "desk", "--from", "base")["params"] == {}


def test_a_library_preset_is_changed_in_the_library(lib: Library, cli: Cli, real_store: None) -> None:
    path = _library_presets(lib)
    verified = {"verification": {"status": "verified", "note": "PLA"}, "future": 2}
    path.write_text(json.dumps({"future": 1, "presets": {"big": {**preset_entry(width=80), **verified}}}), "utf-8")
    lib.save("box", presets={"big": {"params": {"style": "ribbed"}}})

    saved = cli.ok("preset", "save", "lib/box", "big", "--scope", "library", "--with", "width=81")

    assert (saved["action"], saved["verification_reset"]) == ("updated", True)
    assert _read(path) == {
        "future": 1,
        "presets": {
            "big": {
                "label": "A preset",
                "params": {"style": "ribbed", "width": 81},
                "verification": {"status": "unverified", "note": "PLA"},
                "future": 2,
            }
        },
    }
    assert not lib.user_file("box").exists()  # its only changes are in the library now


def test_the_users_changes_sit_on_library_presets_and_base(lib: Library, cli: Cli, real_store: None) -> None:
    before = _library_presets(lib).read_bytes()
    lib.configure(read_only=True)

    code, out, _ = cli.run("preset", "save", "lib/box", "big", "--with", "style=ribbed")
    assert code == 0 and out.startswith("Saved your changes to preset big")
    cli.ok("preset", "save", "lib/box", "base", "--with", "width=44")
    assert _read(lib.user_file("box")) == {
        "model": "lib/box",
        "base": {"params": {"width": 44}},
        "presets": {"big": {"params": {"style": "ribbed"}}},
    }

    assert cli.ok("preset", "save", "lib/box", "big", "--with", "style=plain")["action"] == "cleared"
    assert cli.ok("preset", "save", "lib/box", "base", "--with", "width=40")["action"] == "cleared"
    assert not lib.user_file("box").exists()
    assert _library_presets(lib).read_bytes() == before


def test_a_spec_preset_holds_every_value(lib: Library, cli: Cli, real_store: None) -> None:
    path = lib.root / "specs" / "screw" / "screw.py"
    path.write_text(path.read_text(encoding="utf-8") + '    head: float = param(unit="mm")\n', encoding="utf-8")
    _library_presets(lib, "specs/screw").write_text(
        json.dumps({"preferred": "m3", "presets": {"m3": preset_entry(d=3.0, head=5.5)}}), encoding="utf-8"
    )
    assert "Head" in cli.refused("preset", "save", "lib/specs/screw", "m4", "--with", "d=4")["error"]
    created = cli.ok("preset", "save", "lib/specs/screw", "m4", "--with", "d=4", "--with", "head=7")
    assert created["params"] == {"d": 4, "head": 7}
    assert cli.ok("preset", "save", "lib/specs/screw", "m4", "--with", "head=7.5")["params"] == {"d": 4, "head": 7.5}
    # The user's changes to one of the library's hold only what differs.
    assert cli.ok("preset", "save", "lib/specs/screw", "m3", "--with", "head=6")["params"] == {"head": 6}


def test_what_the_store_refuses(lib: Library, cli: Cli, real_store: None) -> None:
    assert "already exists" in cli.refused("preset", "save", "lib/box", "big2", "--label", "A Preset")["error"]
    assert "base preset's name" in cli.refused("preset", "save", "lib/box", "base", "--label", "Mine")["error"]
    assert not lib.user_file("box").exists()

    path = lib.user_file("box")
    path.parent.mkdir(parents=True)
    path.write_text("{broken", encoding="utf-8")
    assert "Invalid JSON" in cli.refused("preset", "save", "lib/box", "new")["error"]
    assert path.read_text(encoding="utf-8") == "{broken"
