"""The user's presets in the CLI, and the model open in the app: what an agent reads is what the app shows."""

from __future__ import annotations

import json
import re
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, presets, show, workspace
from slidercad_cli.__main__ import main as cli_main

REPO_ROOT = Path(__file__).resolve().parents[2]
SHARED_CASES = json.loads((REPO_ROOT / "internal/presets/testdata/listing.json").read_text(encoding="utf-8"))


@pytest.mark.parametrize("case", SHARED_CASES["files"], ids=lambda case: case["model"])
def test_user_file_is_the_one_the_app_writes(case: dict[str, str]) -> None:
    assert presets.user_file(Path("presets"), case["model"]) == Path("presets") / case["file"]


@pytest.mark.parametrize("case", SHARED_CASES["listings"], ids=lambda case: case["name"])
def test_listing_is_the_one_the_app_shows(case: dict[str, Any], tmp_path: Path) -> None:
    def read(name: str) -> dict[str, Any]:
        path = tmp_path / name
        if name in case:
            path.write_text(json.dumps(case[name]), encoding="utf-8-sig" if case.get("bom") else "utf-8")
        return presets.load(path)

    library, user = read("library"), read("user")
    assert presets.listing(library, user, is_spec=case.get("spec", False)) == case["presets"]
    assert presets.preferred_key(library, user) == case["preferred"]


@pytest.mark.parametrize("case", SHARED_CASES["refused"], ids=lambda case: case["wrong"])
def test_what_the_app_refuses_to_read_is_refused_here_too(case: dict[str, Any], tmp_path: Path) -> None:
    path = tmp_path / "presets.json"
    path.write_text(json.dumps(case["file"]), encoding="utf-8")
    with pytest.raises(ValueError, match=f"'{re.escape(case['wrong'])}' must be "):
        presets.load(path)


SCREW = '''
"""Screw sizes."""
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class ScrewParams:
    d: float = param(unit="mm")
'''

TAB = '''
"""A pull tab."""
__role__ = "component"
from dataclasses import dataclass
from slidercad import group, param
from specs.screw.screw import ScrewParams

@dataclass
class TabParams:
    size: float = param(5.0)
    screw: ScrewParams = group(ScrewParams, preset="m3")

def create_tab(p: TabParams):
    return p
'''

BOX = '''
"""A box."""
from dataclasses import dataclass
from typing import Literal
from slidercad import group, param, param_list
from components.tab.tab import TabParams

@dataclass
class LidParams:
    lip: float = param(1.0)

@dataclass
class BoxParams:
    width: float = param(40.0, unit="mm")
    style: Literal["plain", "ribbed"] = param("plain")
    holes: list[float] = param_list(lambda: [1.0, 2.0])
    lid: LidParams | None = group(LidParams, enabled=False)
    tab: TabParams = group(TabParams)
    spare: TabParams | None = group(TabParams, enabled=False)

class Shape:
    is_valid = True
    volume = 1.0
    def __init__(self, p):
        if p.width < 0:
            raise ValueError("width is negative")
        self.p = p
    def solids(self):
        return [self]
    def bounding_box(self):
        from types import SimpleNamespace as N
        return N(min=N(X=0, Y=0, Z=0), max=N(X=self.p.width, Y=1, Z=1))

def create_box(p: BoxParams):
    return Shape(p)
'''


class Library:
    """A library in SliderCAD with a model, a component and a spec, and somewhere for the user's presets."""

    def __init__(self, root: Path) -> None:
        self.root = root / "lib"
        self.config = root / "config" / "config.json"
        self.config.parent.mkdir()
        self.configure()
        self.root.mkdir()
        (self.root / "library.json").write_text('{"id": "lib"}', encoding="utf-8")
        self.add("specs/screw", SCREW, {"preferred": "m3", "presets": {"m3": _entry(d=3.0), "m4": _entry(d=4.0)}})
        self.add("components/tab", TAB, {"base": {"label": "Small"}, "presets": {"wide": _entry(size=9.0)}})
        self.add("box", BOX, {"base": {"label": "Standard"}, "presets": {"big": _entry(width=80.0)}})

    def configure(self, **settings: Any) -> None:
        library = {"id": "lib", "path": str(self.root), "read_only": settings.pop("read_only", False)}
        self.config.write_text(json.dumps({"libraries": [library], **settings}), encoding="utf-8")

    def add(self, folder: str, source: str, library_presets: dict[str, Any]) -> None:
        path = self.root / folder
        path.mkdir(parents=True)
        (path / f"{path.name}.py").write_text(source, encoding="utf-8")
        (path / "presets.json").write_text(json.dumps(library_presets), encoding="utf-8")

    def user_file(self, model: str) -> Path:
        return presets.user_file(self.config.parent / "presets", f"lib/{model}")

    def save(self, model: str, **doc: Any) -> None:
        path = self.user_file(model)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_text(json.dumps({"model": f"lib/{model}", **doc}), encoding="utf-8")


def _entry(**params: Any) -> dict[str, Any]:
    return {"label": "A preset", "params": params}


@pytest.fixture
def lib(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None) -> Library:
    library = Library(tmp_path)
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(library.config))
    return library


def _values(payload: dict[str, Any]) -> dict[str, Any]:
    return {f["path"]: f.get("value", f.get("preset")) for f in payload["evaluated"]["fields"]}


def test_show_has_the_users_presets_and_says_where_new_ones_go(lib: Library) -> None:
    text = show.format_text(show.run_show("lib/box"))
    assert f"User presets: {lib.user_file('box')} (none yet)\nNew presets:  go in the user presets file" in text

    lib.save(
        "box",
        preferred="mine",
        presets={"mine": {"label": "Mine", "params": {"width": 33}}, "big": {"params": {"lid": {"lip": 2.0}}}},
    )
    payload = show.run_show("lib/box")
    assert [(p["key"], p["source"], p["preferred"]) for p in payload["presets"]] == [
        ("base", "base", False),
        ("big", "library", False),
        ("mine", "user", True),
    ]
    text = show.format_text(payload)
    assert "  big (with user changes)  A preset\n      width = 80.0\n      User changes: lid.lip = 2.0" in text
    assert "  mine (opens first, user preset)  Mine" in text
    assert "(none yet)" not in text


def test_new_presets_go_where_the_app_would_save_them(lib: Library, tmp_path: Path) -> None:
    def new_file(**settings: Any) -> str:
        lib.configure(**settings)
        return show.run_show("lib/box")["new_presets_file"]

    in_library = str(lib.root / "box" / "presets.json")
    assert new_file() == new_file(preset_save_scope="user") == str(lib.user_file("box"))
    assert new_file(preset_save_scope="library") == in_library
    assert new_file(preset_save_scope="library", read_only=True) == str(lib.user_file("box"))

    # A library that is not in SliderCAD has no user presets: nothing says which ID it would get there.
    lib.save("box", presets={"mine": _entry(width=1)})
    lib.config.write_text("{}", encoding="utf-8")
    payload = show.run_show(str(lib.root / "box" / "box.py"))
    assert (payload["user_presets_file"], payload["new_presets_file"]) == ("", in_library)
    assert [p["key"] for p in payload["presets"]] == ["base", "big"]


def test_presets_give_the_values_the_app_opens_them_with(lib: Library) -> None:
    lib.save(
        "box",
        base={"params": {"width": 45.0}},
        presets={"big": {"component_presets": {"tab": "wide"}}, "mine": {"component_presets": {"tab": "own"}}},
    )
    # A component's preset too can be the user's, or have their changes.
    lib.save("components/tab", presets={"own": _entry(size=1.0), "wide": {"component_presets": {"screw": "m4"}}})

    def values(preset: str) -> dict[str, Any]:
        return _values(show.run_show("lib/box", preset=preset))

    assert values("base")["width"] == 45.0
    big = values("big")
    assert (big["width"], big["tab.size"], big["tab.screw"]) == (80.0, 9.0, "m4")
    assert values("mine")["tab.size"] == 1.0
    with pytest.raises(workspace.SetupError, match="available: base, big, mine"):
        values("nope")


def test_show_gives_the_defaults_the_model_sets_not_those_of_its_groups_class(lib: Library) -> None:
    source = BOX.replace(
        "LidParams | None = group(LidParams, enabled=False)", "LidParams = group(LidParams, params={'lip': 3.0})"
    )
    (lib.root / "box" / "box.py").write_text(source, encoding="utf-8")
    payload = show.run_show("lib/box", preset="base")
    assert {p["path"]: p["default"] for p in payload["parameters"]}["lid.lip"] == 3.0
    assert "PARAMETERS AND THEIR DEFAULTS\n  width = 40.0 mm" in show.format_text(payload)


def _checks(lib: Library, **options: Any) -> tuple[int, list[tuple[str, str]]]:
    code, report = check.run_check([lib.root / "box"], **options)
    return code, [(c["severity"], c["message"]) for f in report["files"] for c in f["checks"] if c.get("scope")]


def test_check_warns_about_user_presets_and_never_fails_the_library(lib: Library) -> None:
    assert _checks(lib, strict=True) == (0, [])

    lib.save("box", presets={"old": _entry(depth=3, style="wavy"), "broken": _entry(width=-1.0), "fine": _entry()})
    code, checks = _checks(lib, strict=True)
    assert code == 0
    assert ("warning", "user presets: Preset 'old' sets unknown parameter 'depth'") in checks
    assert (
        "warning",
        "user presets: Preset 'old' sets 'style' to 'wavy', which is not one of: plain, ribbed",
    ) in checks
    assert any(sev == "warning" and "[broken]" in msg and "width is negative" in msg for sev, msg in checks)
    assert ("ok", "user presets: [fine] 40.0 x 1.0 x 1.0 mm, 0.0 cm³, 1 solid, built in 0.0 s") in checks

    # Asked for by name, a preset is what is being checked.
    assert _checks(lib, preset="fine", strict=True)[0] == 0
    assert _checks(lib, preset="broken")[0] == 1
    assert _checks(lib, preset="old", no_build=True)[0] == 1
    assert _checks(lib, preset="nope")[0] == 1

    lib.user_file("box").write_text("{", encoding="utf-8")
    code, checks = _checks(lib, strict=True)
    assert code == 0 and "user presets: Invalid JSON" in checks[0][1]


def test_check_holds_a_library_to_what_it_ships(lib: Library) -> None:
    """A library preset cannot rest on a component preset that only this user has."""
    lib.save("components/tab", presets={"own": _entry(size=1.0)})
    presets_file = lib.root / "box" / "presets.json"
    doc = json.loads(presets_file.read_text(encoding="utf-8"))
    doc["presets"]["big"]["component_presets"] = {"tab": "own"}
    presets_file.write_text(json.dumps(doc), encoding="utf-8")
    code, report = check.run_check([lib.root / "box"])
    assert code == 1
    assert any("has no preset 'own'" in c["message"] for c in report["files"][0]["checks"])


def test_check_wants_a_users_spec_preset_complete(lib: Library) -> None:
    lib.save("specs/screw", presets={"m5": _entry(), "m3": {"params": {"d": 3.1}}})
    _, report = check.run_check([lib.root / "specs"])
    messages = [c["message"] for c in report["files"][0]["checks"] if c.get("scope")]
    assert "user presets: Preset 'm5' is missing required field 'd'" in messages
    assert not any("'m3'" in message for message in messages)


@pytest.fixture
def open_in_app(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Callable[..., None]:
    def report(**state: Any) -> None:
        path = tmp_path / "app-1.json"
        path.write_text(json.dumps(state), encoding="utf-8")
        monkeypatch.setenv("SLIDERCAD_OPEN_MODEL_FILE", str(path))

    return report


def _on_screen(**changes: Any) -> dict[str, Any]:
    """The values of the box's `big` preset, as the page reports them, with `changes`."""
    tab = {"size": 5.0, "screw": {"d": 3.0}}
    return {"width": 80, "style": "plain", "holes": [1, 2], "lid": None, "tab": tab, "spare": None, **changes}


def test_show_current_is_the_open_model_with_what_is_on_screen(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    picks = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}
    open_in_app(model="lib/box", preset="big", params=_on_screen(), component_presets=picks)
    assert cli_main(["show", "--current"]) == 0
    text = capsys.readouterr().out
    assert text.startswith(
        "Current model in SliderCAD: Box\n"
        f"File:           {lib.root / 'box' / 'box.py'}\n"
        'Preset:         big, "A preset"\n'
        "Changed values: none\n"
        "\nA box.\n\nType: "
    )
    # What is on screen comes before the parameters, whose values are the model's defaults.
    assert text.index("WITH PRESET big\n  width = 80.0 mm") < text.index(
        "PARAMETERS AND THEIR DEFAULTS\n  width = 40.0"
    )

    changed = _on_screen(
        width=81.5,
        style="ribbed",
        holes=[1, 3],
        lid={"lip": 1.0},
        tab={"size": 9.0, "screw": {"d": 4.0}},
        spare={"size": 6.0, "screw": {"d": 3.0}},
        dropped=1,  # a parameter the agent has just removed from the code
    )
    picks |= {"tab": "wide", "tab.screw": "m4"}
    open_in_app(model="lib/box", preset="big", params=changed, component_presets=picks)
    assert cli_main(["show", "--current", "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    settings = ["width=81.5", "style=ribbed", "holes=[1, 3]", "lid={}"]
    settings += ["tab=wide", "tab.screw=m4", "spare=base", "spare.size=6.0"]
    assert payload["current"] == {"preset": "big", "changed": settings}
    values = _values(payload)
    assert (values["width"], values["tab.size"], values["tab.screw"], values["spare.size"]) == (81.5, 9.0, "m4", 6.0)

    # The code and presets may have moved on before the app has reloaded: `lid` was a number, `gone` a preset.
    stale = _on_screen(lid=3, tab={"size": 9.0, "screw": {"d": 4.0}})
    open_in_app(model="lib/box", preset="big", params=stale, component_presets=picks | {"tab": "gone"})
    assert cli_main(["show", "--current"]) == 1
    text = capsys.readouterr().out
    assert "Changed values: tab=gone" in text and "'gone' is not one of base, wide" in text

    # More changes go on top, to see what they would do.
    open_in_app(model="lib/box", preset="big", params=changed, component_presets=picks)
    assert cli_main(["show", "--current", "--with", "width=10"]) == 0
    assert "  width = 10 mm" in capsys.readouterr().out


@pytest.mark.parametrize(
    ("setting", "shown"),
    [
        *((plain, plain) for plain in ("width=40", "tab=gone", "d=4.2", "ear={}", "lip=null", "a=x=y")),
        ("label=hello, world", 'label="hello, world"'),
        ("label=two\nlines", 'label="two\\nlines"'),
        ("label=a,b", 'label="a,b"'),
        ("note=", 'note=""'),
        ('label=say "hi"', 'label="say \\"hi\\""'),
        # A list is held together by its brackets, and stays apart from text.
        ("sizes=[1, 2]", "sizes=[1, 2]"),
        ('names=["a, b"]', 'names=["a, b"]'),
        ("label=[1, 2", 'label="[1, 2"'),
    ],
)
def test_changed_values_are_quoted_where_they_would_run_together(setting: str, shown: str) -> None:
    assert show._changed_text(setting) == shown


def test_show_current_quotes_text_but_not_in_json(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    source = lib.root / "box" / "box.py"
    code = source.read_text(encoding="utf-8")
    field = "    width: float = param(40.0"
    assert field in code
    source.write_text(code.replace(field, f'    label: str = param("Box")\n{field}'), encoding="utf-8")
    picks = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}
    params = _on_screen(label="hello, world", holes=[1, 3])
    open_in_app(model="lib/box", preset="big", params=params, component_presets=picks)
    assert cli_main(["show", "--current"]) == 0
    assert 'Changed values: label="hello, world", holes=[1, 3]\n' in capsys.readouterr().out
    assert cli_main(["show", "--current", "--json"]) == 0
    payload = json.loads(capsys.readouterr().out)
    assert payload["current"]["changed"] == ["label=hello, world", "holes=[1, 3]"]
    assert _values(payload)["label"] == "hello, world"


def test_show_current_for_a_spec_and_a_model_that_does_not_load(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    open_in_app(model="lib/specs/screw", preset="m4", params={"d": 4.2})
    assert cli_main(["show", "--current"]) == 0
    assert 'Preset:         m4, "A preset"\nChanged values: d=4.2\n' in capsys.readouterr().out

    (lib.root / "box" / "box.py").write_text("class BoxParams(:\n", encoding="utf-8")
    open_in_app(model="lib/box")
    assert cli_main(["show", "--current"]) == 1
    text = capsys.readouterr().out
    assert text.startswith("Current model in SliderCAD: Box\nFile: ") and "Error: " in text
    assert "Preset: " not in text


def test_show_current_says_what_failed_on_screen_and_where(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    source = lib.root / "box" / "box.py"
    traceback = (
        "Traceback (most recent call last):\n"
        f'  File "{source}", line 12, in create_box\n'
        "    fillet(edges, radius=6)\n"
        "    ^^^^^^^^^^^^^^^^^^^^^^^\n"
        f'  File "{lib.root / ".venv" / "site-packages" / "operations.py"}", line 5, in fillet\n'
        '    raise ValueError("no fillet")\n'
        "ValueError: no fillet\n"
    )
    error = {"stage": "build", "message": "no fillet", "summary": "Too big.", "traceback": traceback}
    picks = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}
    open_in_app(model="lib/box", preset="big", params=_on_screen(), component_presets=picks, error=error)
    assert cli_main(["show", "--current"]) == 0
    assert (
        "Changed values: none\n"
        "Error on screen: Too big. (ValueError: no fillet)\n"
        "                 at box/box.py:12 in create_box: fillet(edges, radius=6)\n"
    ) in capsys.readouterr().out
    assert cli_main(["show", "--current", "--json"]) == 0
    shown = json.loads(capsys.readouterr().out)["current"]["error"]
    assert shown["traceback"] == traceback
    code = "fillet(edges, radius=6)"
    assert shown["trace"] == [{"file": str(source), "line": 12, "function": "create_box", "code": code}]

    # Reference geometry is a warning, and a model that does not import still says what is open.
    open_in_app(model="lib/box", error={"stage": "reference", "message": "Preview failed: no wall"})
    assert cli_main(["show", "--current"]) == 0
    assert "Warning on screen: The part built, but its reference" in capsys.readouterr().out
    source.write_text(f"import nothing_here\n{source.read_text(encoding='utf-8')}", encoding="utf-8")
    open_in_app(model="lib/box", error={"stage": "load", "message": "No module named 'nothing_here'"})
    assert cli_main(["show", "--current"]) == 1
    text = capsys.readouterr().out
    assert text.startswith("Current model in SliderCAD: ") and f"File:           {source}\n" in text
    assert "Error on screen: No module named 'nothing_here'\n" in text


def test_show_current_says_why_there_is_nothing_to_show(
    lib: Library, open_in_app: Callable[..., None], monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    def error(*args: str) -> str:
        assert cli_main(["show", *args]) == 2
        return capsys.readouterr().err

    monkeypatch.delenv("SLIDERCAD_OPEN_MODEL_FILE", raising=False)
    assert "comes with this version of SliderCAD" in error("--current")
    monkeypatch.setenv("SLIDERCAD_OPEN_MODEL_FILE", "")
    assert error("--current") == "SliderCAD is not running.\n"
    open_in_app(model="")
    assert error("--current") == "No model is open in SliderCAD.\n"
    assert "--current" in error()
    assert "--current" in error("lib/box", "--current")
    assert "--with" in error("--current", "--preset", "big")


def test_show_current_reports_a_component_preset_file_it_cannot_read(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    lib.save("components/tab")
    lib.user_file("components/tab").write_text("{", encoding="utf-8")
    open_in_app(model="lib/box", preset="big", params=_on_screen(), component_presets={})
    assert cli_main(["show", "--current"]) == 1
    assert "lib/components/tab: Invalid JSON" in capsys.readouterr().out


def test_show_current_blames_a_bad_setting_on_the_command_line(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    picks = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}
    open_in_app(model="lib/box", preset="big", params=_on_screen(width=81.5), component_presets=picks)
    assert cli_main(["show", "--current", "--with", "widht=10"]) == 2
    assert "--with widht: no such parameter" in capsys.readouterr().err


def test_show_current_takes_no_settings_until_the_app_has_the_values(
    lib: Library, open_in_app: Callable[..., None], capsys: pytest.CaptureFixture[str]
) -> None:
    open_in_app(model="lib/box")
    assert cli_main(["show", "--current"]) == 0
    capsys.readouterr()
    assert cli_main(["show", "--current", "--with", "width=10"]) == 1
    text = capsys.readouterr().out
    assert "has not loaded this model's values" in text and "WITH PRESET" not in text


def test_user_changes_show_both_the_picks_and_the_values(lib: Library) -> None:
    lib.save(
        "box",
        presets={"big": {"component_presets": {"tab": "wide"}, "params": {"tab": {"size": 7.0}, "lid": {}}}},
    )
    assert "User changes: tab = wide, tab.size = 7.0, lid = {}" in show.format_text(show.run_show("lib/box"))


@pytest.mark.parametrize("tags", [5, "desk"])
def test_show_says_why_the_app_does_not_read_a_preset_file(lib: Library, tags: Any) -> None:
    lib.save("box", tags=tags)
    shown = show.run_show("lib/box")
    assert "'tags' must be a list" in shown["error"]
    assert shown["parameters"]


def _user_checks(lib: Library, folder: str, **options: Any) -> tuple[int, list[dict[str, Any]]]:
    code, report = check.run_check([lib.root / folder], **options)
    return code, [c for f in report["files"] for c in f["checks"] if c.get("scope")]


def test_check_names_what_the_app_ignores_in_a_users_file(lib: Library) -> None:
    lib.save("box", presets={"base": _entry(width=1.0)})
    code, checks = _user_checks(lib, "box", strict=True)
    assert code == 0
    assert [(c["code"], c["severity"]) for c in checks] == [("reserved-preset-key", "warning")]

    lib.save("specs/screw", base={"params": {"d": 9.0}})
    code, checks = _user_checks(lib, "specs", strict=True)
    assert code == 0
    assert [(c["code"], c["severity"]) for c in checks] == [("spec-base-block", "warning")]


def test_check_reports_every_spec_preset_that_fails(lib: Library) -> None:
    source = (
        SCREW + "\n    def __post_init__(self):\n        if self.d < 0:\n            raise ValueError('negative')\n"
    )
    (lib.root / "specs" / "screw" / "screw.py").write_text(source, encoding="utf-8")
    lib.save("specs/screw", presets={"a": _entry(d=-1.0), "b": _entry(d=-2.0)})
    _, checks = _user_checks(lib, "specs")
    assert [c["key"] for c in checks if c["code"] == "spec-preset-error"] == ["a", "b"]


@pytest.mark.parametrize("folder", ["box", "specs"])
def test_check_of_one_preset_does_not_call_it_unknown_when_its_file_is_unreadable(lib: Library, folder: str) -> None:
    model = "box" if folder == "box" else "specs/screw"
    lib.save(model)
    lib.user_file(model).write_text("{", encoding="utf-8")
    code, report = check.run_check([lib.root / folder], preset="mine")
    codes = [c["code"] for c in report["files"][0]["checks"] if c["severity"] == "error"]
    assert (code, codes) == (1, ["invalid-user-presets"])


def test_check_names_each_value_of_the_wrong_type(lib: Library) -> None:
    doc = {"tags": "desk", "presets": {"big": {"label": "Big", "description": 5}, "low": {"label": "Low"}}}
    (lib.root / "box" / "presets.json").write_text(json.dumps(doc), encoding="utf-8")
    code, report = check.run_check([lib.root / "box"], no_build=True)
    wrong = [(c["code"], c.get("key")) for c in report["files"][0]["checks"] if c["severity"] == "error"]
    assert (code, wrong) == (1, [("invalid-type", None), ("invalid-type", "big")])


def test_a_strict_check_marks_the_files_it_fails(lib: Library) -> None:
    (lib.root / "box" / "presets.json").write_text('{"presets": {"big": {"label": "Big"}}}', encoding="utf-8")
    code, report = check.run_check([lib.root / "box"], strict=True, no_build=True)
    assert (code, report["ok"], [f["ok"] for f in report["files"]]) == (1, False, [False])
