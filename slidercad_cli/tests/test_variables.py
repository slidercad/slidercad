"""User variables and preset links in slidercad-cli (`show`, `--current`, `export`, and `check` isolation)."""

from __future__ import annotations

import json
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, show, variables
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker.state import WorkerState

from .conftest import Library, on_screen


def _write_variables(lib: Library, doc: dict[str, Any] | str) -> Path:
    path = lib.config.parent / "variables.json"
    text = doc if isinstance(doc, str) else json.dumps(doc)
    path.write_text(text, encoding="utf-8")
    return path


def test_parse_user_variables_valid_and_fail_closed() -> None:
    parsed = variables.parse_user_variables(
        "\ufeff"
        + json.dumps(
            {
                "extra": 1,
                "global": {
                    "magnet_clearance": {"value": 0.1, "unit": " mm ", "description": " Gap "},
                    "count": {"value": 4},
                },
                "libraries": {"lib": {"magnet_clearance": {"value": 0.2}}},
            }
        )
    )
    assert parsed["global"]["magnet_clearance"] == {"value": 0.1, "unit": "mm", "description": "Gap"}
    assert parsed["global"]["count"] == {"value": 4}
    assert parsed["libraries"]["lib"]["magnet_clearance"] == {"value": 0.2}

    for bad in [
        "",
        "{",
        "[]",
        '{"global": null}',
        '{"libraries": []}',
        '{"global": {"bad-name": {"value": 1}}}',
        '{"global": {"x": {"value": true}}}',
        '{"global": {"x": {"value": "1"}}}',
        '{"global": {"x": {"unit": "mm"}}}',
        '{"global": {"x": {"value": 1, "unit": 5}}}',
        '{"global": {"x": {"value": 1, "description": null}}}',
    ]:
        with pytest.raises(ValueError):
            variables.parse_user_variables(bad)


def test_show_and_show_preset_with_user_variables(lib: Library) -> None:
    _write_variables(
        lib,
        {
            "global": {
                "box_width": {"value": 64.5, "unit": "mm"},
                "tab_size": {"value": 8.0, "unit": "mm"},
            }
        },
    )
    lib.save(
        "box",
        base={"links": {"tab.size": "tab_size"}},
        presets={
            "big": {"links": {"width": "box_width"}},
            "linked_own": {"label": "Linked Own", "links": {"width": "box_width"}},
        },
    )

    payload = show.run_show("lib/box")
    by_key = {p["key"]: p for p in payload["presets"]}
    assert by_key["linked_own"]["links"] == {"width": "box_width"}
    assert by_key["big"]["user_layer"] == {"links": {"width": "box_width"}}
    assert by_key["base"]["user_layer"] == {"links": {"tab.size": "tab_size"}}

    text = show.format_text(payload)
    assert "width = =box_width" in text
    assert "User changes: width = =box_width" in text

    evaluated = show.run_show("lib/box", preset="big")
    fields = {f["path"]: f for f in evaluated["evaluated"]["fields"]}
    assert fields["width"]["value"] == 64.5
    assert fields["width"]["linked_variable"] == "box_width"
    eval_text = show.format_text(evaluated)
    assert "width = 64.5 mm  [=box_width]" in eval_text

    # Overriding a linked field with --with removes its linked_variable marker.
    overridden = show.run_show("lib/box", preset="big", settings=["width=90"])
    ov_fields = {f["path"]: f for f in overridden["evaluated"]["fields"]}
    assert ov_fields["width"]["value"] == 90
    assert "linked_variable" not in ov_fields["width"]


def test_show_current_reports_links_and_uses_variables_for_diff(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    _write_variables(lib, {"global": {"box_width": {"value": 64.5, "unit": "mm"}}})
    lib.save("box", presets={"big": {"links": {"width": "box_width"}}})

    picks = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}
    open_in_app(
        model="lib/box",
        preset="big",
        params=on_screen(width=64.5),
        component_presets=picks,
        links={"width": "box_width"},
    )
    assert cli_main(["show", "--current"]) == 0
    text = capsys.readouterr().out
    assert "Changed values: none" in text
    assert "Linked fields:  width = box_width (64.5 mm)" in text
    assert "width = 64.5 mm  [=box_width]" in text

    assert cli_main(["show", "--current", "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    assert payload["current"]["changed"] == []
    assert payload["current"]["links"] == {"width": "box_width"}
    fields = {f["path"]: f for f in payload["evaluated"]["fields"]}
    assert fields["width"]["linked_variable"] == "box_width"


def test_invalid_and_non_integer_variable_links_fail_cleanly(lib: Library) -> None:
    # Add an int field to box.py so we can verify integer validation.
    box_file = lib.root / "box" / "box.py"
    code = box_file.read_text(encoding="utf-8")
    box_file.write_text(
        code.replace("    width: float = param(40.0", "    count: int = param(2)\n    width: float = param(40.0"),
        encoding="utf-8",
    )
    _write_variables(lib, {"global": {"frac": {"value": 1.5}}})
    lib.save("box", presets={"bad_int": {"label": "Bad Int", "links": {"count": "frac"}}})

    shown_int = show.run_show("lib/box", preset="bad_int")
    assert "Integer field 'count'" in shown_int["error"]
    assert "frac" in shown_int["error"]

    lib.save("box", presets={"missing_var": {"label": "Missing", "links": {"width": "nope"}}})
    shown_missing = show.run_show("lib/box", preset="missing_var")
    assert "unknown variable 'nope'" in shown_missing["error"]


def test_export_resolves_user_variables_and_prints_note(
    lib: Library, monkeypatch: pytest.MonkeyPatch, tmp_path: Path, capsys: pytest.CaptureFixture[str]
) -> None:
    _write_variables(lib, {"global": {"box_width": {"value": 72.0, "unit": "mm"}}})
    lib.save("box", presets={"linked": {"label": "Linked", "links": {"width": "box_width"}}})

    exported_params: list[dict[str, Any]] = []

    def fake_export(
        self: WorkerState,
        model_id: str,
        params: dict[str, Any],
        fmt: str,
        output_path: str = "",
        **_kwargs: Any,
    ) -> tuple[dict[str, Any], None]:
        exported_params.append(dict(params))
        Path(output_path).parent.mkdir(parents=True, exist_ok=True)
        Path(output_path).write_bytes(b"stl")
        return {"ok": True, "path": output_path, "size": 3}, None

    monkeypatch.setattr(WorkerState, "export", fake_export)
    out_dir = tmp_path / "exports"
    assert cli_main(["export", "lib/box", "--preset", "linked", "--out", str(out_dir)]) == 0
    captured = capsys.readouterr()
    assert exported_params and exported_params[0]["width"] == 72.0
    assert "note: linked is exported with linked user variables (box_width)" in captured.err


def test_check_ignores_user_variables(lib: Library) -> None:
    # Even a corrupt variables.json or a user preset linked to a negative variable must not fail library check.
    _write_variables(lib, "{corrupt json")
    lib.save("box", presets={"linked": {"label": "Linked", "links": {"width": "missing_var"}}})

    code, report = check.run_check([lib.root / "box"], strict=True)
    assert code == 0
    assert report["ok"] is True


def test_with_component_preset_resolves_variable_links_in_show_export_and_current(
    lib: Library,
    open_in_app: Callable[..., None],
    monkeypatch: pytest.MonkeyPatch,
    tmp_path: Path,
    capsys: pytest.CaptureFixture[str],
) -> None:
    _write_variables(lib, {"global": {"tab_size": {"value": 14.5, "unit": "mm"}}})
    lib.save("components/tab", presets={"linked_tab": {"label": "Linked Tab", "links": {"size": "tab_size"}}})

    # show --with comp=linked_tab (both already-on group and switched-on nullable group)
    shown = show.run_show("lib/box", settings=["tab=linked_tab", "spare=linked_tab"])
    fields = {f["path"]: f for f in shown["evaluated"]["fields"]}
    assert fields["tab.size"]["value"] == 14.5
    assert fields["spare.size"]["value"] == 14.5

    # export --with comp=linked_tab resolves the variable link inside the component preset
    exported_params: list[dict[str, Any]] = []

    def fake_export(
        self: WorkerState,
        model_id: str,
        params: dict[str, Any],
        fmt: str,
        output_path: str = "",
        **_kwargs: Any,
    ) -> tuple[dict[str, Any], None]:
        exported_params.append(dict(params))
        Path(output_path).parent.mkdir(parents=True, exist_ok=True)
        Path(output_path).write_bytes(b"stl")
        return {"ok": True, "path": output_path, "size": 3}, None

    monkeypatch.setattr(WorkerState, "export", fake_export)
    out_dir = tmp_path / "exports"
    assert cli_main(["export", "lib/box", "--with", "tab=linked_tab", "--out", str(out_dir)]) == 0
    capsys.readouterr()
    assert exported_params and exported_params[0]["tab"]["size"] == 14.5

    # show --current recognizes linked_tab's variable-resolved value without reporting tab.size as a manual edit
    open_in_app(
        model="lib/box",
        preset="base",
        params=on_screen(width=40.0, tab={"size": 14.5, "screw": {"d": 3.0}}),
        component_presets={"tab": "linked_tab", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"},
    )
    assert cli_main(["show", "--current", "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    assert payload["current"]["changed"] == ["tab=linked_tab"]
    cur_fields = {f["path"]: f for f in payload["evaluated"]["fields"]}
    assert cur_fields["tab.size"]["value"] == 14.5


def test_with_overrides_drop_nested_and_current_linked_markers(
    lib: Library,
    open_in_app: Callable[..., None],
    capsys: pytest.CaptureFixture[str],
) -> None:
    _write_variables(
        lib,
        {
            "global": {
                "box_width": {"value": 64.5, "unit": "mm"},
                "tab_size": {"value": 8.0, "unit": "mm"},
            }
        },
    )
    lib.save(
        "box",
        base={"links": {"tab.size": "tab_size"}},
        presets={"big": {"links": {"width": "box_width"}}},
    )

    # --with tab=wide replaces the tab group, dropping the nested tab.size link marker.
    overridden_group = show.run_show("lib/box", preset="base", settings=["tab=wide"])
    group_fields = {f["path"]: f for f in overridden_group["evaluated"]["fields"]}
    assert group_fields["tab.size"]["value"] == 9.0
    assert "linked_variable" not in group_fields["tab.size"]
    assert "[=tab_size]" not in show.format_text(overridden_group)

    # --current --with width=90 omits width from Linked fields and from evaluated.fields[].linked_variable.
    picks = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}
    open_in_app(
        model="lib/box",
        preset="big",
        params=on_screen(width=64.5),
        component_presets=picks,
        links={"width": "box_width"},
    )
    assert cli_main(["show", "--current", "--with", "width=90"]) == 0
    text = capsys.readouterr().out
    assert "Linked fields:" not in text
    assert "[=box_width]" not in text

    assert cli_main(["show", "--current", "--with", "width=90", "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    cur_fields = {f["path"]: f for f in payload["evaluated"]["fields"]}
    assert cur_fields["width"]["value"] == 90
    assert "linked_variable" not in cur_fields["width"]
