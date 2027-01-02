"""`slidercad-cli defaults update`, and the checks it shares with `preset save`."""

from __future__ import annotations

import json
from collections.abc import Callable
from pathlib import Path
from typing import Any

import pytest

from .conftest import Cli, Library, on_screen, preset_entry

PICKS = {"tab": "base", "tab.screw": "m3", "spare": "base", "spare.screw": "m3"}

LIMITS = '''
"""A model whose limits follow its values."""
from dataclasses import dataclass
from enum import Enum
from slidercad import group, param
from specs.screw.screw import ScrewParams

class Side(Enum):
    LEFT = "left"
    RIGHT = "right"

@dataclass
class SlotParams:
    width: float = param(40.0, min=10, max=100)
    depth: float = param(5.0, max=lambda p: p.width / 4)
    gap: float = param(3.0, min=lambda p: p.count, max=8)
    count: int = param(2, min=1)
    ratio: float = param(1.0, max=lambda p: 5)
    side: Side = param(Side.LEFT)
    hidden: float = param(1.0, max=2, when={"count": 99})
    screw: ScrewParams = group(ScrewParams, preset="m3", compatible=lambda s, p: s.d < p.count + 2 or "too thick")

    def __post_init__(self):
        if self.count == 13:
            raise ValueError("thirteen is unlucky")

def create(p: SlotParams):
    return p
'''


@pytest.fixture
def slot(lib: Library) -> Path:
    lib.add("slot", LIMITS, {"base": {"label": "Standard"}, "presets": {"deep": preset_entry(depth=9.0)}})
    return lib.root / "slot" / "slot.py"


def test_values_become_the_defaults_in_the_code(lib: Library, cli: Cli) -> None:
    answer = cli.ok("defaults", "update", "lib/box", "--with", "width=55", "--with", "tab=wide", "--with", "lid={}")

    code = (lib.root / "box" / "box.py").read_text(encoding="utf-8")
    assert 'width: float = param(55.0, unit="mm")' in code
    assert 'tab: TabParams = group(TabParams, preset="wide")' in code
    assert "group(LidParams, enabled=True)" in code
    assert {change["path"] for change in answer["changes"]} == {"width", "tab (preset)", "tab.size", "lid"}
    assert answer["updated"] == len(answer["changes"])
    assert (answer["id"], answer["file"], answer["path"]) == (
        "lib/box",
        "box/box.py",
        str(lib.root / "box" / "box.py"),
    )
    assert (answer["dry_run"], answer["unsupported"], answer["verification_reset"]) == (False, [], False)

    again = cli.ok("defaults", "update", str(lib.root / "box"), "--with", "width=55")
    assert (again["updated"], again["changes"], again["sha256"]) == (0, [], answer["sha256"])
    code, out, _ = cli.run("defaults", "update", "lib/box", "--with", "width=55")
    assert code == 0 and out.startswith("Nothing to change")


def test_dry_run_writes_nothing(lib: Library, cli: Cli) -> None:
    path = lib.root / "box" / "box.py"
    before = path.read_bytes()

    answer = cli.ok("defaults", "update", "lib/box", "--from", "big", "--with", "style=ribbed", "--dry-run")

    assert [(c["path"], c["old_value"], c["new_value"]) for c in answer["changes"]] == [
        ("width", 40.0, 80.0),
        ("style", "plain", "ribbed"),
    ]
    assert (answer["dry_run"], answer["updated"]) == (True, 0)
    assert "width: 40.0 -> 80.0" in cli.run("defaults", "update", "lib/box", "--from", "big", "--dry-run")[1]
    assert path.read_bytes() == before


def test_from_a_preset_takes_the_users_changes_to_it(lib: Library, cli: Cli) -> None:
    lib.save("box", base={"params": {"width": 44}})

    # Without --from, it is the model's defaults that are changed, and not what the user sees as Base.
    assert [c["path"] for c in cli.ok("defaults", "update", "lib/box", "--with", "style=ribbed")["changes"]] == [
        "style"
    ]
    assert [c["new_value"] for c in cli.ok("defaults", "update", "lib/box", "--from", "base")["changes"]] == [44.0]


def test_current_takes_what_is_on_screen(lib: Library, cli: Cli, open_in_app: Callable[..., None]) -> None:
    open_in_app(model="lib/box", preset="big", params=on_screen(style="ribbed"), component_presets=PICKS)

    answer = cli.ok("defaults", "update", "--current", "--with", "tab=wide")

    assert {c["path"]: c["new_value"] for c in answer["changes"]} == {
        "width": 80,
        "style": "ribbed",
        "tab (preset)": "wide",
        "tab.size": 9.0,
    }


def test_what_cannot_be_updated_is_refused_or_reported(lib: Library, cli: Cli) -> None:
    path = lib.root / "box" / "box.py"
    path.write_text(path.read_text(encoding="utf-8").replace("param(40.0", "param(20.0 * 2"), encoding="utf-8")
    before = path.read_bytes()

    for dry_run in ([], ["--dry-run"]):
        refusal = cli.refused("defaults", "update", "lib/box", "--with", "width=41", *dry_run)
        assert [field["path"] for field in refusal["unsupported"]] == ["width"]
        assert refusal["changes"] == []
    assert path.read_bytes() == before

    answer = cli.ok("defaults", "update", "lib/box", "--with", "width=41", "--with", "style=ribbed")
    assert [field["path"] for field in answer["unsupported"]] == ["width"]
    assert answer["updated"] == 1


@pytest.mark.parametrize(
    ("settings", "violations"),
    [
        (["width=101"], {"width": ("past-limit", "its set max of 100")}),
        (["width=9", "depth=1"], {"width": ("past-limit", "below its set min of 10")}),
        (["depth=11"], {"depth": ("past-limit", "its set max of 10.0")}),
        (["width=16"], {"depth": ("past-limit", "max of 4.0")}),
        (["width=101", "depth=30"], {"width": ("past-limit", "100"), "depth": ("past-limit", "max of 25.25")}),
        (["screw=m4"], {"screw": ("incompatible-spec-preset", "too thick")}),
        (["hidden=3"], {"hidden": ("past-limit", "max of 2")}),
        (["count=9"], {"gap": ("inverted-limits", "min is above its max")}),
    ],
)
def test_values_that_do_not_suit_the_model_are_refused(
    slot: Path, cli: Cli, settings: list[str], violations: dict[str, tuple[str, str]]
) -> None:
    before = slot.read_bytes()

    refusal = cli.refused("defaults", "update", "lib/slot", *(part for s in settings for part in ("--with", s)))

    found = {violation["path"]: violation for violation in refusal["violations"]}
    assert set(found) == set(violations)
    for path, (code, text) in violations.items():
        assert found[path]["code"] == code
        assert text in found[path]["message"]
        assert found[path]["message"] in refusal["error"]
    assert slot.read_bytes() == before


def test_a_function_that_fails_leaves_its_value_unchecked(slot: Path, cli: Cli) -> None:
    slot.write_text(slot.read_text(encoding="utf-8").replace("lambda p: 5", "lambda p: p.nope"), encoding="utf-8")

    [violation] = cli.refused("defaults", "update", "lib/slot", "--with", "count=3")["violations"]

    assert (violation["path"], violation["code"], violation["keyword"]) == ("ratio", "dynamic-error", "max")


def test_values_the_params_class_refuses(slot: Path, cli: Cli) -> None:
    assert "thirteen is unlucky" in cli.refused("defaults", "update", "lib/slot", "--with", "count=13")["error"]
    # A class without functions for its limits is asked too.
    source = slot.read_text(encoding="utf-8")
    slot.write_text(
        source.replace("lambda p: p.width / 4", "50")
        .replace("lambda p: p.count", "0")
        .replace("lambda p: 5", "5")
        .replace(', compatible=lambda s, p: s.d < p.count + 2 or "too thick"', ""),
        encoding="utf-8",
    )
    assert "lambda" not in slot.read_text(encoding="utf-8")
    assert "thirteen is unlucky" in cli.refused("defaults", "update", "lib/slot", "--with", "count=13")["error"]


@pytest.mark.parametrize(
    ("arguments", "message"),
    [
        (["lib/box", "--with", "depth=1"], "--with depth: no such parameter"),
        (["lib/box", "--with", "width=wide"], "expected a number"),
        (["lib/box", "--with", "width=NaN"], "expected a number"),
        (["lib/box", "--with", "width=null"], "expected a number"),
        (["lib/box", "--with", "style=round"], "not one of plain, ribbed"),
        (["lib/box", "--with", "tab=huge"], "not one of base, wide"),
        (["lib/box", "--with", "tab=null"], "not one of base, wide"),
        (["lib/box", "--with", "tab.screw.d=1"], "a spec's values are edited in the spec"),
        (["lib/box", "--from", "huge"], "Unknown preset 'huge' (available: base, big)"),
        (["lib/nope", "--with", "width=1"], "Not the ID or file of anything"),
        (["lib/box"], "defaults update needs new values"),
        (["--with", "width=1"], "defaults update takes an ID"),
        (["lib/box", "--current"], "defaults update takes an ID"),
        (["--current", "--from", "big"], "--current already has the preset"),
        (["--current"], "can tell which model is open"),
    ],
)
def test_invalid_arguments_exit_2(
    lib: Library, cli: Cli, monkeypatch: pytest.MonkeyPatch, arguments: list[str], message: str
) -> None:
    monkeypatch.delenv("SLIDERCAD_OPEN_MODEL_FILE", raising=False)
    assert message in cli.misused("defaults", "update", *arguments)


def test_only_models_with_defaults_are_taken(lib: Library, cli: Cli) -> None:
    (lib.root / "plain.py").write_text("from build123d import *\n\nshow(Box(1, 1, 1))\n", encoding="utf-8")
    (lib.root / "tools.py").write_text('__role__ = "helper"\n\ndef f():\n    return 1\n', encoding="utf-8")
    (lib.root / "broken.py").write_text("def create(:\n", encoding="utf-8")

    for target, message in {
        "lib/specs/screw": "is a spec, which has no defaults",
        "lib/plain": "is a script, which has no parameters",
        str(lib.root / "tools.py"): "is a helper, which has no parameters",
        str(lib.root / "broken.py"): "syntax",
    }.items():
        assert message in cli.refused("defaults", "update", target, "--with", "d=1")["error"].lower()


def test_a_read_only_library_is_refused(lib: Library, cli: Cli) -> None:
    lib.configure(read_only=True)
    assert "read-only" in cli.refused("defaults", "update", "lib/box", "--with", "width=1")["error"]
    # Naming it with --library does not change that.
    refusal = cli.refused("defaults", "update", "lib/box", "--with", "width=1", "--library", str(lib.root))
    assert "read-only" in refusal["error"]


def test_files_outside_the_users_libraries_are_refused(lib: Library, tmp_path: Path, cli: Cli) -> None:
    source = "from dataclasses import dataclass\nfrom slidercad import param\n\n@dataclass\nclass P:\n"
    source += "    width: float = param(1.0)\n\ndef create(p: P):\n    return p\n"
    outside = tmp_path / "elsewhere" / "cube.py"
    outside.parent.mkdir()
    outside.write_text(source, encoding="utf-8")
    change = ("--with", "width=2")

    assert "--library DIR" in cli.misused("defaults", "update", str(outside), *change)
    link = lib.root / "cube.py"
    try:
        link.symlink_to(outside)
    except OSError:
        pytest.skip("cannot make symbolic links here")
    for target in ("lib/cube", str(link)):
        assert "--library DIR" in cli.misused("defaults", "update", target, *change)
    assert outside.read_text(encoding="utf-8") == source
    link.unlink()

    cli.ok("defaults", "update", str(outside), *change, "--library", str(outside.parent))
    assert "param(2.0)" in outside.read_text(encoding="utf-8")


def test_library_subfolder_does_not_bypass_read_only(lib: Library, cli: Cli) -> None:
    lib.configure(read_only=True)
    box = lib.root / "box" / "box.py"
    before = box.read_bytes()

    refusal = cli.refused("defaults", "update", str(box), "--with", "width=55", "--library", str(box.parent))
    assert "read-only" in refusal["error"]
    assert box.read_bytes() == before


def _verify_base(lib: Library, status: str) -> Path:
    path = lib.root / "box" / "presets.json"
    doc: dict[str, Any] = {"base": {"label": "Standard", "verification": {"status": status, "note": "PLA"}}}
    path.write_text(json.dumps(doc), encoding="utf-8")
    return path


def test_go_is_asked_to_reset_the_verification_of_base(
    lib: Library, cli: Cli, store_requests: list[dict[str, Any]]
) -> None:
    _verify_base(lib, "unverified")
    assert not cli.ok("defaults", "update", "lib/box", "--with", "width=41")["verification_reset"]
    _verify_base(lib, "verified")
    assert not cli.ok("defaults", "update", "lib/box", "--with", "width=41")["verification_reset"]  # the same
    assert not cli.ok("defaults", "update", "lib/box", "--with", "width=42", "--dry-run")["verification_reset"]
    assert store_requests == []

    assert cli.ok("defaults", "update", "lib/box", "--with", "width=42")["verification_reset"]
    model = str((lib.root / "box" / "box.py").resolve())
    assert store_requests == [{"op": "downgrade_base_verification", "py_path": model}]


def test_the_verification_of_base_is_reset(lib: Library, cli: Cli, real_store: None) -> None:
    path = _verify_base(lib, "verified")

    assert "Base is unverified again" in cli.run("defaults", "update", "lib/box", "--with", "width=41")[1]

    base = json.loads(path.read_text(encoding="utf-8"))["base"]
    assert base == {"label": "Standard", "verification": {"status": "unverified", "note": "PLA"}}


@pytest.mark.parametrize("problem", ["corrupt", "no store"])
def test_the_update_stands_when_the_verification_cannot_be_reset(
    lib: Library, cli: Cli, monkeypatch: pytest.MonkeyPatch, problem: str
) -> None:
    path = _verify_base(lib, "verified")
    if problem == "corrupt":
        path.write_text("{broken", encoding="utf-8")
    monkeypatch.setenv("SLIDERCAD_CLI_BIN", str(lib.root / "no-such-command"))
    before = path.read_bytes()

    code, out, err = cli.run("defaults", "update", "lib/box", "--with", "width=41")

    assert (code, out.splitlines()[0][:7]) == (0, "Updated")
    assert "warning: the defaults were updated, but not the verification" in err
    assert path.read_bytes() == before
