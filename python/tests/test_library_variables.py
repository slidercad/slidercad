"""load_preset() and group() with links to library variables, on two small libraries written to disk."""

from __future__ import annotations

import importlib
import json
import sys
from collections.abc import Callable, Iterator
from pathlib import Path
from types import ModuleType
from typing import Any

import pytest
from slidercad import load_preset
from slidercad.class_presets import preset_links

HEADER = "from __future__ import annotations\nfrom dataclasses import dataclass\nfrom slidercad import group, param\n"

# The component library's "play" is 5 and the model library's 1; neither is the 4 in the source.
CLIP = f"""{HEADER}
@dataclass
class ClipParams:
    length: float = param(4.0)
    width: float = param(10.0)
    count: int = 2

@dataclass
class OtherParams:
    length: float = param(4.0)
"""

BOX = f"""{HEADER}
from parts_clip import ClipParams

@dataclass
class BoxParams:
    size: float = param(40.0)
    plain: ClipParams = group(ClipParams)
    wide: ClipParams = group(ClipParams, preset="wide")
    own: ClipParams = group(ClipParams, params={{"length": 5.0}})
    spare: ClipParams | None = group(ClipParams, preset="wide", enabled=False)
"""

CLIP_PRESETS: dict[str, Any] = {
    "base": {"label": "Plain", "links": {"length": "play"}},
    "presets": {
        "wide": {"params": {"width": 20.0}, "links": {"count": "holes"}},
        "fixed": {"params": {"length": 5.0}},
    },
}
BOX_PRESETS: dict[str, Any] = {
    "base": {"links": {"size": "play"}},
    "presets": {"big": {"params": {"size": 90.0}, "component_presets": {"plain": "fixed"}}, "same": {}},
}


def variables(**numbers: float) -> dict[str, Any]:
    return {"variables": {name: {"value": value} for name, value in numbers.items()}}


Load = Callable[..., ModuleType]


@pytest.fixture
def load(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[Load]:
    """Write both libraries, with other contents for the files that are given, and import the box."""
    monkeypatch.setenv("XDG_CONFIG_HOME", str(tmp_path / "config"))  # the user's own libraries and variables
    files: dict[str, Any] = {
        "parts/library.json": {},
        "parts/variables.json": variables(play=5, holes=3),
        "parts/parts_clip.py": CLIP,
        "parts/parts_clip.presets.json": CLIP_PRESETS,
        "shop/library.json": {},
        "shop/variables.json": variables(play=1),
        "shop/shop_box.py": BOX,
        "shop/shop_box.presets.json": BOX_PRESETS,
    }
    names = ("parts_clip", "shop_box")

    def make(**changed: Any) -> ModuleType:
        for name, content in {**files, **changed}.items():
            path = tmp_path / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(content if isinstance(content, str) else json.dumps(content), encoding="utf-8")
        return importlib.import_module("shop_box")

    monkeypatch.setattr(sys, "dont_write_bytecode", True)
    for library in ("parts", "shop"):
        monkeypatch.syspath_prepend(str(tmp_path / library))
    yield make
    for name in names:
        sys.modules.pop(name, None)


def test_each_class_reads_the_variables_of_the_library_it_is_in(load: Load) -> None:
    box = load()
    base = load_preset(box.BoxParams, "base")
    assert base.size == 1.0
    assert base.plain == box.ClipParams(length=5.0)
    assert base.wide == box.ClipParams(length=5.0, width=20.0, count=3)
    assert isinstance(base.wide.count, int)


def test_base_links_are_under_a_named_preset(load: Load) -> None:
    box = load()
    assert load_preset(box.BoxParams, "same") == load_preset(box.BoxParams, "base")
    assert load_preset(box.BoxParams, "big").size == 90.0
    clip = load_preset(box.ClipParams, "wide")
    assert clip == box.ClipParams(length=5.0, width=20.0, count=3)


def test_group_takes_the_numbers_of_its_presets_variables(load: Load) -> None:
    made = load().BoxParams()
    assert made.wide.length == 5.0 and made.wide.count == 3
    assert made.size == 40.0 and made.plain.length == 4.0, "what the source says stays what plain Python gives"


def test_which_fields_follow_a_variable(load: Load) -> None:
    box = load()
    wide = {"wide.length", "wide.count"}
    assert preset_links(box.BoxParams, "base") == {"size", "plain.length", *wide}, "own.length is set by params="
    assert preset_links(box.BoxParams, "big") == wide


def test_a_group_switched_on_takes_its_links(load: Load) -> None:
    box = load(**{"shop/shop_box.presets.json": {"presets": {"on": {"params": {"spare": {"width": 21.0}}}}}})
    assert load_preset(box.BoxParams, "on").spare == box.ClipParams(length=5.0, width=21.0, count=3)


def test_base_links_are_of_the_class_that_create_takes(load: Load) -> None:
    create = "def create(params: ClipParams):\n    return params\n"
    box = load(**{"parts/parts_clip.py": CLIP + create})
    clip = sys.modules["parts_clip"]
    assert load_preset(box.ClipParams, "base").length == 5.0
    assert load_preset(clip.OtherParams, "base").length == 4.0


def test_the_users_own_variables_are_not_read(load: Load, tmp_path: Path) -> None:
    mine = tmp_path / "config" / "slidercad" / "variables.json"
    mine.parent.mkdir(parents=True)
    mine.write_text(json.dumps({"global": {"play": {"value": 77}}}), encoding="utf-8")
    assert load_preset(load().BoxParams, "base").size == 1.0


@pytest.mark.parametrize(
    ("content", "message"),
    [
        (variables(play=5), "ClipParams preset 'wide': Field 'count' links to unknown variable 'holes'"),
        (
            variables(play=5, holes=2.5),
            "ClipParams preset 'wide': Integer field 'count' cannot link to non-integer variable 'holes' (2.5)",
        ),
    ],
)
def test_a_variable_that_cannot_be_used_is_an_error(load: Load, content: Any, message: str) -> None:
    box = load(**{"parts/variables.json": content})
    with pytest.raises(ValueError) as raised:
        load_preset(box.ClipParams, "wide")
    assert str(raised.value) == message
    with pytest.raises(ValueError, match="preset 'wide'.*'count'.*'holes'"):
        box.BoxParams()
    assert load_preset(box.ClipParams, "fixed").length == 5.0, "a preset without the link is not concerned"


def test_a_base_link_that_cannot_be_used_is_an_error_for_base_too(load: Load) -> None:
    box = load(**{"shop/variables.json": variables()})
    for key in ("base", "same"):
        with pytest.raises(
            ValueError, match=f"BoxParams preset '{key}': Field 'size' links to unknown variable 'play'"
        ):
            load_preset(box.BoxParams, key)
    assert load_preset(box.BoxParams, "big").size == 90.0


def test_an_unreadable_variables_file_is_an_error(load: Load) -> None:
    box = load(**{"parts/variables.json": '{"variables": '})
    with pytest.raises(ValueError, match="variables.json"):
        load_preset(box.ClipParams, "base")
    assert load_preset(box.ClipParams, "fixed").length == 5.0, "nothing is read where there is no link in force"
