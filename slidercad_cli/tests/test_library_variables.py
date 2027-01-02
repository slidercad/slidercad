"""A library's own variables in slidercad-cli: what `check` says of its links, and what replaces its numbers."""

from __future__ import annotations

import json
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, geometry, measure, preview, show, workspace
from slidercad_cli.__main__ import main as cli_main

from .conftest import TAB, Library, on_screen, preset_entry

PICKS = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}


@pytest.fixture
def linked(lib: Library) -> Library:
    """The box links its width in Base, its lid in `big`, and the tab it builds in links its size in Base."""
    lib.set_variables(box_width=40.0, lip=2.0, tab_size=5.0)
    lib.set_presets(
        "box",
        base={"label": "Standard", "links": {"width": "box_width"}, "verification": {"status": "verified"}},
        presets={"big": {"label": "Big", "links": {"lid.lip": "lip"}}},
    )
    lib.set_presets("components/tab", base={"label": "Small", "links": {"size": "tab_size"}}, presets={})
    return lib


def _problems(target: Path, **options: Any) -> list[dict[str, Any]]:
    _, report = check.run_check([target], no_build=True, **options)
    return [item for file in report["files"] for item in file["checks"] if item["severity"] != "ok"]


def _found(target: Path, **options: Any) -> list[tuple[str, str, str | None, str | None]]:
    return [
        (item["severity"], item["code"], item.get("key"), item.get("path")) for item in _problems(target, **options)
    ]


def _fields(payload: dict[str, Any]) -> dict[str, dict[str, Any]]:
    return {field["path"]: field for field in payload["evaluated"]["fields"]}


def _override(path: str, variable: str, value: float, library_value: float) -> dict[str, Any]:
    return {"path": path, "variable": variable, "value": value, "library_value": library_value}


# What `check` says


def test_check_passes_links_that_agree_with_the_code(linked: Library) -> None:
    linked.set_user_variables({"libraries": {"lib": {"box_width": {"value": -1}}}})
    code, report = check.run_check([linked.root], strict=True, no_build=True)
    assert code == 0, check.format_human_report(report)
    assert "-1" not in check.format_human_report(report), "the user's variables do not count"


@pytest.mark.parametrize(
    ("block", "code", "path", "says"),
    [
        ({"links": {"width": "nope"}}, "unknown-variable", "width", "links to unknown variable 'nope'"),
        ({"links": {"count": "half"}}, "non-integer-variable", "count", "non-integer variable 'half' (0.5)"),
        ({"links": {"holes": "half"}}, "invalid-link", "holes", "list fields are not scalar"),
        ({"links": {"tab.screw.d": "half"}}, "invalid-link", "tab.screw.d", "spec fields cannot be linked"),
        ({"links": {"gone": "half"}}, "invalid-link", "gone", "unknown parameter"),
        ({"links": {"width": " "}}, "invalid-link", "width", "must name a variable"),
        ({"links": {"width": "parts/half"}}, "invalid-link", "width", "the preset's own library"),
        ({"links": {"width": "half"}, "params": {"width": 2}}, "invalid-link", "width", "both a value in 'params'"),
    ],
)
@pytest.mark.parametrize("key", ["base", "big"])
def test_check_fails_links_that_cannot_be_used(
    lib: Library, key: str, block: dict[str, Any], code: str, path: str, says: str
) -> None:
    box = lib.root / "box" / "box.py"
    box.write_text(box.read_text().replace("    width:", "    count: int = param(2)\n    width:"), encoding="utf-8")
    lib.set_variables(half=0.5)
    lib.set_user_variables({"global": {"nope": {"value": 1}, "half": {"value": 2}}})
    block = {"label": "A preset", **block}
    named = {"wide": preset_entry(width=3), **({"big": block} if key == "big" else {})}
    lib.set_presets("box", base=block if key == "base" else {"label": "Standard"}, presets=named)

    for target in (lib.root, box):
        [problem] = [p for p in _problems(target) if p["severity"] == "error"]
        assert (problem["code"], problem["key"], problem["path"]) == (code, key, path)
        assert problem["message"].startswith(f"Preset '{key}': ") and says in problem["message"]

    # Base's links are under every preset. Those of another preset are not in the way of this one.
    _, report = check.run_check([box], preset="wide")
    assert report["ok"] is False
    assert any(item["code"] == "build" for item in report["files"][0]["checks"]) is (key == "big")


def test_check_finds_a_base_link_in_a_group_that_is_off(linked: Library) -> None:
    linked.set_presets("box", base={"label": "Standard", "links": {"lid.lip": "nope"}})
    assert _found(linked.root / "box") == [("error", "unknown-variable", "base", "lid.lip")]


def test_check_fails_links_of_a_spec(linked: Library) -> None:
    m3 = {**preset_entry(d=3.0), "links": {"d": "lip"}}
    linked.set_presets("specs/screw", preferred="m3", presets={"m3": m3})
    assert _found(linked.root / "specs" / "screw") == [("error", "invalid-link", "m3", "d")]


@pytest.mark.parametrize("text", ["{", '{"variables": {"lip": {"value": "2"}}}'])
def test_check_fails_an_invalid_variables_file(linked: Library, text: str) -> None:
    path = linked.root / "variables.json"
    path.write_text(text, encoding="utf-8")
    for target in ("box", "components/tab", "specs/screw"):
        [problem] = _problems(linked.root / target)
        assert (problem["severity"], problem["code"]) == ("error", "invalid-variables")
        assert str(path) in problem["message"]


def test_check_warns_where_the_code_has_another_number_than_base_links_to(linked: Library) -> None:
    linked.set_variables(box_width=42.5, lip=2.0, tab_size=5.0)
    base = {"label": "Standard", "links": {"width": "box_width", "lid.lip": "lip", "tab.size": "lip"}}
    linked.set_presets("box", base=base)
    source = (linked.root / "box" / "box.py").read_text(encoding="utf-8").splitlines()

    def line(text: str) -> int:
        return next(number for number, code in enumerate(source, 1) if text in code)

    problems = {problem["path"]: problem for problem in _problems(linked.root / "box")}
    assert {(p["severity"], p["code"], p["key"]) for p in problems.values()} == {
        ("warning", "default-mismatch", "base")
    }
    assert problems["width"]["message"] == (
        f"width is 40.0 in the code (box/box.py:{line('width:')}), but Base links it to box_width, which is 42.5: "
        "write 42.5 in the code, or change box_width in variables.json"
    )
    assert f"lid.lip is 1.0 in the code (box/box.py:{line('lip:')})" in problems["lid.lip"]["message"]
    assert f"tab.size is 5.0 in the code (box/box.py:{line(' tab:')})" in problems["tab.size"]["message"]
    assert check.run_check([linked.root / "box"], no_build=True)[0] == 0
    assert check.run_check([linked.root / "box"], no_build=True, strict=True)[0] == 1


def test_check_builds_with_the_values_of_the_library(linked: Library) -> None:
    """A width that the box refuses, from a variable."""
    linked.set_variables(box_width=-1.0, lip=2.0, tab_size=5.0)
    linked.set_user_variables({"global": {"box_width": {"value": 50}}})
    _, report = check.run_check([linked.root / "box"])
    failed = [item["key"] for item in report["files"][0]["checks"] if item["code"] == "build-error"]
    assert failed == ["base", "big"]
    _, report = check.run_check([linked.root / "box"], settings=["width=3"])
    assert report["ok"] is True, "a number in place of the link"


def test_check_warns_only_about_what_the_user_linked(linked: Library) -> None:
    linked.save(
        "box", presets={"mine": {"label": "Mine", "links": {"width": "nope"}}, "big": {"links": {"width": "w"}}}
    )
    linked.set_user_variables({"libraries": {"lib": {"w": {"value": 50}}}})
    code, report = check.run_check([linked.root / "box"], strict=True)
    warnings = [item for item in report["files"][0]["checks"] if item["severity"] != "ok"]
    assert code == 0
    assert [(w["code"], w["key"], w["scope"]) for w in warnings] == [("unknown-variable", "mine", "user")]
    assert check.run_check([linked.root / "box"], preset="mine")[0] == 1

    linked.set_user_variables("{")
    code, report = check.run_check([linked.root / "box"], strict=True)
    warnings = [item for item in report["files"][0]["checks"] if item["severity"] != "ok"]
    assert code == 0
    assert [(w["code"], w["scope"]) for w in warnings] == [("invalid-variables", "user")]


def test_sliders_try_component_presets_with_the_values_of_the_library(linked: Library) -> None:
    """One whose link is broken is left to the component's own check."""
    lipped, broken = ({"label": "A preset", "links": {"size": name}} for name in ("lip", "nope"))
    linked.set_presets("components/tab", base={"label": "Small"}, presets={"lipped": lipped, "broken": broken})
    linked.set_user_variables({"global": {"lip": {"value": 5.0}}})  # as Base, which would leave nothing to try
    _, report = check.run_check([linked.root / "box"], with_sliders=True, only_paths=["tab"])
    [idle] = [item for item in report["files"][0]["checks"] if item.get("path") == "tab"]
    assert idle["with"] == ["tab=lipped"]


# What the other commands say


def test_show_lists_the_links_of_base_and_of_the_library_s_presets(linked: Library) -> None:
    payload = show.run_show("lib/box", preset="big")
    by_key = {preset["key"]: preset for preset in payload["presets"]}
    assert by_key["base"]["links"] == {"width": "box_width"}
    assert by_key["big"]["links"] == {"lid.lip": "lip"}
    assert not any("variable_overrides" in preset for preset in by_key.values())
    assert by_key["base"]["verification"] == "verified"

    fields = _fields(payload)
    assert {path: (f["value"], f["linked_variable"]) for path, f in fields.items() if "linked_variable" in f} == {
        "width": (40.0, "box_width"),
        "lid.lip": (2.0, "lip"),
        "tab.size": (5.0, "tab_size"),
    }
    assert not any("library_value" in field for field in fields.values())


def test_the_user_s_variable_for_the_library_wins_over_their_global_one(linked: Library) -> None:
    linked.set_user_variables(
        {
            "global": {"box_width": {"value": 50.0}, "lip": {"value": 3.0}, "tab_size": {"value": 5.0}},
            "libraries": {"lib": {"box_width": {"value": 60.0}}, "other": {"lip": {"value": 9.0}}},
        }
    )
    payload = show.run_show("lib/box", preset="big")
    fields = _fields(payload)
    assert (fields["width"]["value"], fields["width"]["library_value"]) == (60.0, 40.0)
    assert (fields["lid.lip"]["value"], fields["lid.lip"]["library_value"]) == (3.0, 2.0)
    assert "library_value" not in fields["tab.size"], "the same number replaces nothing"

    by_key = {preset["key"]: preset for preset in payload["presets"]}
    width = _override("width", "box_width", 60.0, 40.0)
    assert by_key["base"]["variable_overrides"] == [width]
    assert by_key["big"]["variable_overrides"] == [_override("lid.lip", "lip", 3.0, 2.0), width]
    assert by_key["base"]["verification"] == "", "the library's is about its own values"

    text = show.format_text(payload)
    assert "  base (opens first, with user changes)  Standard\n      width = =box_width\n" in text
    assert "      User variables: box_width = 60.0 instead of the library's 40.0 (width)\n" in text
    assert "  width = 60.0 mm  [=box_width, 40.0 in the library]" in text

    linked.save("box", base={"verification": {"status": "usable"}})
    [base, _] = show.run_show("lib/box")["presets"]
    assert base["verification"] == "usable", "what the user says of it with their own value"


def test_a_library_that_is_not_in_slidercad_has_only_global_user_variables(linked: Library) -> None:
    linked.config.write_text('{"libraries": []}', encoding="utf-8")
    linked.set_user_variables({"global": {"lip": {"value": 3.0}}, "libraries": {"lib": {"box_width": {"value": 60.0}}}})
    fields = _fields(show.run_show(str(linked.root / "box"), preset="big"))
    assert (fields["width"]["value"], fields["lid.lip"]["value"]) == (40.0, 3.0)


def test_with_follows_what_a_group_that_is_switched_on_links(linked: Library) -> None:
    linked.set_variables(box_width=40.0, lip=2.0, tab_size=6.0)
    linked.set_user_variables({"global": {"tab_size": {"value": 8.0}}})
    linked.set_presets(
        "components/tab",
        base={"label": "Small", "links": {"size": "tab_size"}},
        presets={"wide": preset_entry(size=9.0), "lipped": {"label": "Lipped", "links": {"size": "lip"}}},
    )

    def size(*settings: str) -> tuple[Any, ...]:
        field = _fields(show.run_show("lib/box", settings=settings))["spare.size"]
        return field["value"], field.get("linked_variable"), field.get("library_value")

    linked_to_base = (8.0, "tab_size", 6.0)
    assert size("spare=base") == size("spare.screw=m4") == size("spare=wide", "spare=base") == linked_to_base
    assert size("spare=lipped") == (2.0, "lip", None)
    assert size("spare=wide") == (9.0, None, None)
    assert size("spare=base", "spare.size=8") == (8, None, None)
    # Off and on again is as it was switched on.
    assert size("spare.size=1", "spare=null", "spare=base") == linked_to_base


def test_export_says_what_replaces_the_library_s_number(
    linked: Library, exported: list[dict[str, Any]], tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    command = ["export", "lib/box", "--preset", "big", "--out", str(tmp_path / "out")]
    assert cli_main(command) == 0
    assert "note: " not in capsys.readouterr().err
    linked.set_user_variables({"global": {"box_width": {"value": 72.0}}})
    assert cli_main(command) == 0
    assert [params["width"] for params in exported] == [40.0, 72.0]
    note = "note: big is exported with the user's variable box_width = 72.0 instead of the library's 40.0 (width)\n"
    assert capsys.readouterr().err == note


def test_measure_and_preview_say_what_replaces_the_library_s_number(
    linked: Library, monkeypatch: pytest.MonkeyPatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    box = {"min": [0, 0, 0], "max": [1, 1, 1]}
    part = {"name": "Box", "bounds": box, "solids": 1, "volume": 1.0, "area": 6.0, "center_of_mass": None}
    printing: dict[str, Any] = {"judged": True, "limits": {}, "findings": []}
    measured = {"parts": [{**part, "bed_contact_area": 1.0, "on_bed": True}], "pairs": [], "warnings": []}
    monkeypatch.setattr(measure, "measure", lambda *_, **__: {**measured, "printing": printing})
    drawn = preview.Picture(tmp_path / "box.png", 1.0, geometry.Bounds((0, 0, 0), (1, 1, 1)), [], [])
    monkeypatch.setattr(preview, "write_picture", lambda *_, **__: drawn)
    monkeypatch.setattr(preview.render, "require_numpy", lambda: None)

    def printed(command: str) -> tuple[str, dict[str, Any]]:
        assert cli_main([command, "lib/box"]) == 0
        text = capsys.readouterr().out
        assert cli_main([command, "lib/box", "--json"]) == 0
        return text, json.loads(capsys.readouterr().out)

    for command in ("measure", "preview"):
        text, payload = printed(command)
        assert "user variable" not in text and payload["variable_overrides"] == []
    linked.set_user_variables({"global": {"box_width": {"value": 72.0}}})
    for command in ("measure", "preview"):
        text, payload = printed(command)
        assert "user variable: box_width = 72.0 instead of the library's 40.0 (width)" in text.splitlines()
        assert "preset: base, with user changes" in text.splitlines()
        assert payload["variable_overrides"] == [_override("width", "box_width", 72.0, 40.0)]


def test_current_says_what_replaces_the_library_s_number(
    linked: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    linked.set_user_variables({"global": {"box_width": {"value": 72.0}, "lip": {"value": 3.0}}})
    links = {"width": "box_width", "lid.lip": "lip", "tab.size": "tab_size"}
    screen = {"model": "lib/box", "preset": "big", "component_presets": PICKS}
    open_in_app(**screen, params=on_screen(width=72.0, lid={"lip": 3.0}), links=links)
    assert cli_main(["show", "--current"]) == 0
    text = capsys.readouterr().out
    assert 'Preset:         big, "Big", with user changes\nChanged values: none\n' in text
    assert "width = box_width (72.0 mm, 40.0 mm in the library), lid.lip = lip (3.0, 2.0 in the library)" in text

    # A number in place of one link, on screen, and of the other, for this command.
    open_in_app(**screen, params=on_screen(width=72.0, lid={"lip": 3.0}), links={"lid.lip": "lip"})
    assert cli_main(["show", "--current", "--json", "--with", "lid.lip=1"]) == 0
    payload = json.loads(capsys.readouterr().out)
    assert payload["current"]["links"] == {"lid.lip": "lip"}
    assert not any("library_value" in field for field in _fields(payload).values())

    open_in_app(**screen, params=on_screen(width=72.0, lid={"lip": 3.0}), links=links)
    assert cli_main(["check", "--current", "--no-build", "--json"]) == 0
    [item] = [i for i in json.loads(capsys.readouterr().out)["files"][0]["checks"] if i["code"] == "user-variables"]
    assert item["variable_overrides"] == [
        _override("lid.lip", "lip", 3.0, 2.0),
        _override("width", "box_width", 72.0, 40.0),
    ]


# A component of another library


@pytest.fixture
def parts(lib: Library) -> Library:
    """The box builds in a tab of the library `parts`, whose variable has the name of one of the box's own."""
    root = lib.root.parent / "parts"
    parts = object.__new__(Library)
    parts.root, parts.config = root, lib.config
    (root / "components" / "tab").mkdir(parents=True)
    (root / "library.json").write_text('{"id": "parts"}', encoding="utf-8")
    source = TAB.replace("from specs.screw.screw import ScrewParams\n", "").replace(
        '    screw: ScrewParams = group(ScrewParams, preset="m3")\n', ""
    )
    (root / "components" / "tab" / "tab.py").write_text(source, encoding="utf-8")
    parts.set_presets("components/tab", base={"label": "Small", "links": {"size": "gap"}}, presets={})
    parts.set_variables(gap=5.0)

    requires = {"id": "lib", "requires": [{"id": "parts", "as": "parts", "source": "github.com/x/parts"}]}
    (lib.root / "library.json").write_text(json.dumps(requires), encoding="utf-8")
    box = lib.root / "box" / "box.py"
    box.write_text(
        box.read_text().replace("from components.tab.tab", "from parts.components.tab.tab"), encoding="utf-8"
    )
    lib.set_presets("box", base={"label": "Standard", "links": {"width": "gap"}}, presets={})
    lib.set_variables(gap=40.0)
    libraries = [{"id": "lib", "path": str(lib.root)}, {"id": "parts", "path": str(root)}]
    lib.config.write_text(json.dumps({"libraries": libraries}), encoding="utf-8")
    return parts


def test_a_component_of_another_library_keeps_to_its_variables(lib: Library, parts: Library) -> None:
    assert _found(lib.root) == []
    lib.set_user_variables({"libraries": {"parts": {"gap": {"value": 7.0}}}})
    payload = show.run_show("lib/box", preset="base")
    fields = _fields(payload)
    assert (fields["width"]["value"], fields["width"]["linked_variable"]) == (40.0, "gap")
    size = fields["tab.size"]
    assert (size["value"], size["linked_variable"], size["library_value"]) == (7.0, "parts/gap", 5.0)
    [base] = payload["presets"]
    assert base["variable_overrides"] == [_override("tab.size", "parts/gap", 7.0, 5.0)]
    assert "User variables: parts/gap = 7.0 instead of the library's 5.0 (tab.size)" in show.format_text(payload)


def test_current_takes_a_link_to_another_library_from_the_app(
    lib: Library, parts: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    lib.set_user_variables({"libraries": {"parts": {"gap": {"value": 7.0}}}})
    open_in_app(
        model="lib/box",
        preset="base",
        params=on_screen(width=40.0, tab={"size": 7.0}),
        component_presets={"tab": "base", "spare": "base"},
        links={"width": "gap", "tab.size": "parts/gap"},
    )
    assert cli_main(["show", "--current"]) == 0
    text = capsys.readouterr().out
    assert (
        "Changed values: none\nLinked fields:  width = gap (40.0 mm), tab.size = parts/gap (7.0, 5.0 in the library)"
        in text
    )


@pytest.mark.parametrize(
    ("variables", "says"), [("{}", "'tab.size' links to unknown variable 'parts/gap'"), ("{", "Invalid JSON")]
)
def test_check_reports_a_broken_link_of_a_component_with_the_model(
    lib: Library, parts: Library, variables: str, says: str
) -> None:
    (parts.root / "variables.json").write_text(variables, encoding="utf-8")
    [problem] = _problems(lib.root / "box")
    assert (problem["severity"], problem["code"]) == ("error", "component-error")
    assert says in problem["message"]
    assert says.replace("tab.size", "size").replace("parts/", "") in _problems(parts.root)[0]["message"]
    assert says in show.run_show("lib/box", preset="base")["error"]


def test_a_library_s_broken_variables_are_in_the_way_of_nothing_else(lib: Library, parts: Library) -> None:
    (parts.root / "variables.json").write_text("{", encoding="utf-8")
    assert show.run_show("lib/specs/screw")["error"] == ""
    lib.set_presets("box", base={"label": "Standard"}, presets={})
    parts.set_presets("components/tab", base={"label": "Small"}, presets={})
    assert _found(lib.root) == []
    assert show.run_show("lib/box", preset="base")["error"] == ""


def test_plain_scripts_have_no_links(lib: Library) -> None:
    script = lib.root / "peg.py"
    script.write_text("from build123d import Box\nBox(1, 1, 1)\n", encoding="utf-8")
    state, [path] = workspace.build_workspace([script])
    meta, _ = workspace.resolve_single_model(state, path)
    [case] = workspace.resolve_model_cases(state, meta)
    assert (case.params, case.variable_overrides(), case.origin) == ({}, [], "")
