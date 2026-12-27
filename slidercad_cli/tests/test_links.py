"""The preset that `show` gives each component and spec a model uses."""

from __future__ import annotations

import json
from collections.abc import Sequence
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import current, listing, show

HEADER = "from __future__ import annotations\nfrom dataclasses import dataclass\nfrom slidercad import group, param, param_list\n"

SCREW = """__role__ = "spec"
@dataclass
class ScrewParams:
    d: float = param(unit="mm")
"""

MOUNT = """__role__ = "component"
from specs.screw import ScrewParams
@dataclass
class MountParams:
    screw: ScrewParams = group(ScrewParams, preset="m3")
    width: float = param(20.0)
def create_mount(p: MountParams):
    return p
"""

# Its tip takes the lug's own screw, which a model can bind in turn.
LUG = """__role__ = "component"
from specs.screw import ScrewParams
from components.mount import MountParams
@dataclass
class TipParams:
    screw: ScrewParams | None = group(ScrewParams, preset="m3", compatible=lambda s, p: True)
@dataclass
class LugParams:
    screw: ScrewParams | None = group(ScrewParams, preset="m3")
    tip: TipParams = group(TipParams, bind={"screw": "screw"})
    mount: MountParams = group(MountParams)
def create_lug(p: LugParams):
    return p
"""

BOX = """from specs.screw import ScrewParams
from components.mount import MountParams
from components.lug import LugParams
@dataclass
class CoreParams:
    screw: ScrewParams = group(ScrewParams, preset="m5")
@dataclass
class BoxParams:
    core: CoreParams = group(CoreParams)
    auto: ScrewParams | None = group(ScrewParams, preset=lambda p: "m5", enabled=False)
    mount: MountParams = group(MountParams, preset="m5_mount")
    quiet: MountParams = group(MountParams, preset="m5_mount", hide=("screw",))
    lug: LugParams = group(LugParams, bind={"screw": "core.screw", "mount": "mount"})
    auto_lug: LugParams = group(LugParams, bind={"screw": "auto"})
    off: MountParams | None = group(MountParams, preset="m5_mount", enabled=False, params={"width": 33.0})
    shelf: list[MountParams] = param_list(lambda: [MountParams()])
def create_box(p: BoxParams):
    return p
"""


@pytest.fixture
def lib(tmp_path: Path, cad_warmup_done: None) -> Path:
    root = tmp_path / "lib"
    files = {
        "library.json": json.dumps({"id": "lib"}),
        "specs/screw.py": HEADER + SCREW,
        # m5_steel holds the values of m5, so only the pick tells them apart.
        "specs/screw.presets.json": json.dumps(
            {
                "preferred": "m3",
                "presets": {
                    "m3": {"label": "M3", "params": {"d": 3.0}},
                    "m5_steel": {"label": "M5 steel", "params": {"d": 5.0}},
                    "m5": {"label": "M5", "params": {"d": 5.0}},
                },
            }
        ),
        "components/mount.py": HEADER + MOUNT,
        "components/mount.presets.json": json.dumps(
            {"presets": {"m5_mount": {"label": "M5", "component_presets": {"screw": "m5"}, "params": {"width": 25.0}}}}
        ),
        "components/lug.py": HEADER + LUG,
        "box.py": HEADER + BOX,
        "box.presets.json": json.dumps(
            {"presets": {"thin": {"label": "Thin", "component_presets": {"core.screw": "m3", "mount": "base"}}}}
        ),
    }
    for name, text in files.items():
        (root / name).parent.mkdir(parents=True, exist_ok=True)
        (root / name).write_text(text, encoding="utf-8")
    return root


def _show(lib: Path, preset: str | None = None, settings: Sequence[str] = ()) -> dict[str, Any]:
    payload = show.run_show("lib/box", preset=preset, settings=settings, extra_libraries=[lib])
    assert payload["error"] == ""
    return payload


def test_uses_names_the_preset_each_group_is_on(lib: Path) -> None:
    payload = _show(lib)
    links = {link["group"]: link for link in payload["links"]}
    assert {group: link["preset"] for group, link in links.items()} == {
        "core.screw": "m5",
        "auto": "",
        "mount": "m5_mount",
        "mount.screw": "m5",  # what m5_mount picks, not the m3 that MountParams declares
        "quiet": "m5_mount",
        "quiet.screw": "m5",  # hidden, but still in use
        "lug": "",
        "lug.screw": "m5",
        "lug.tip.screw": "m5",  # through the lug's own screw
        "lug.mount": "m5_mount",
        "lug.mount.screw": "m5",
        "auto_lug": "",
        "auto_lug.screw": "",
        "auto_lug.tip.screw": "",
        "auto_lug.mount": "",
        "auto_lug.mount.screw": "m3",
        "off": "m5_mount",
        "off.screw": "m5",
        "shelf": "",
        "screw": "m3",  # in each item of the shelf, whose paths start afresh
    }
    assert {group: link["bound_to"] for group, link in links.items() if link["bound_to"]} == {
        "lug.screw": "core.screw",
        "lug.tip.screw": "core.screw",
        "lug.mount": "mount",
        "lug.mount.screw": "mount.screw",
        "auto_lug.screw": "auto",
        "auto_lug.tip.screw": "auto",
    }
    assert links["auto_lug.screw"]["dynamic"] == ["preset"]
    # `compatible` is the group's own: its source filters by itself, if at all.
    assert links["lug.tip.screw"]["dynamic"] == ["compatible"]
    assert links["auto_lug.tip.screw"]["dynamic"] == ["compatible", "preset"]

    text = show.format_text(payload)
    assert "  mount.screw: spec lib/specs/screw, preset m5\n" in text
    assert "  lug.screw: spec lib/specs/screw, preset m5 (bound to core.screw)  [optional]\n" in text
    assert "  auto_lug.screw: spec lib/specs/screw (bound to auto, Auto: preset chosen by the model)\n" in text
    # They describe the model, whichever preset is evaluated.
    assert _show(lib, "thin")["links"] == payload["links"]


def test_values_name_the_preset_picked_when_two_hold_the_same(lib: Path) -> None:
    def presets(preset: str | None = None, *settings: str) -> dict[str, str]:
        fields = _show(lib, preset, settings)["evaluated"]["fields"]
        return {f["path"]: f["preset"] for f in fields if f["type"] == "spec"}

    base = presets("base")
    assert {path: key for path, key in base.items() if key != "m5"} == {
        "auto_lug.screw": "",  # what an Auto spec leaves to the model
        "auto_lug.tip.screw": "",
        "auto_lug.mount.screw": "m3",
    }
    thin = presets("thin")
    assert (thin["core.screw"], thin["lug.screw"], thin["lug.tip.screw"]) == ("m3", "m3", "m3")
    assert (thin["mount.screw"], thin["lug.mount.screw"], thin["quiet.screw"]) == ("m3", "m3", "m5")

    changed = presets("base", "core.screw=m5_steel", "mount=base")
    assert (changed["lug.screw"], changed["lug.tip.screw"]) == ("m5_steel", "m5_steel")
    assert (changed["mount.screw"], changed["lug.mount.screw"]) == ("m3", "m3")
    assert presets("base", "mount=base", "mount=m5_mount")["mount.screw"] == "m5"


def test_switching_on_a_group_starts_from_its_params(lib: Path) -> None:
    def width(*settings: str) -> object:
        fields = _show(lib, None, settings)["evaluated"]["fields"]
        return next(f["value"] for f in fields if f["path"] == "off.width")

    assert width("off=m5_mount") == 33.0
    assert width("off.width=40") == 40
    assert width("off=base") == 20.0
    # On already, so this picks the preset again and drops what was changed, as in the app.
    assert width("off=m5_mount", "off=m5_mount") == 25.0


def test_what_is_on_screen_is_told_from_what_the_group_starts_with(lib: Path) -> None:
    def changed(off: dict[str, Any], pick: str) -> list[str]:
        screen = {**defaults, "off": off}
        open_model = current.OpenModel("lib/box", "base", screen, {**picks, "off": pick, "off.screw": "m5"}, None)
        payload = show.run_show("lib/box", open_model=open_model, extra_libraries=[lib])
        assert payload["error"] == ""
        assert next(f["value"] for f in payload["evaluated"]["fields"] if f["path"] == "off.width") == off["width"]
        return payload["current"]["changed"]

    picks = {"core.screw": "m5", "mount": "m5_mount", "mount.screw": "m5", "quiet": "m5_mount"}
    picks["auto_lug.mount.screw"] = "m3"
    m5, m3 = {"d": 5.0}, {"d": 3.0}
    defaults = {
        "core": {"screw": m5},
        "auto": None,
        "mount": {"screw": m5, "width": 25.0},
        "quiet": {"screw": m5, "width": 25.0},
        "lug": {"screw": m5, "tip": {"screw": m5}, "mount": {"screw": m5, "width": 25.0}},
        "auto_lug": {"screw": None, "tip": {"screw": None}, "mount": {"screw": m3, "width": 20.0}},
    }
    assert changed({"screw": m5, "width": 33.0}, "m5_mount") == ["off=m5_mount"]
    assert changed({"screw": m5, "width": 25.0}, "m5_mount") == ["off=m5_mount", "off.width=25.0"]


def test_links_survive_a_component_whose_presets_cannot_be_read(lib: Path) -> None:
    (lib / "components" / "mount.presets.json").write_text('{"presets": 3}', encoding="utf-8")
    (lib / "box.py").write_text(
        HEADER + BOX.replace('preset="m5_mount", ', "").replace(', preset="m5_mount"', ""), encoding="utf-8"
    )
    payload = show.run_show("lib/box", extra_libraries=[lib])
    links = {link["group"]: link["preset"] for link in payload["links"]}
    assert (links["core.screw"], links["mount.screw"]) == ("m5", "m3")
    markdown = listing.format_markdown(listing.run_list(extra_libraries=[lib], with_links=True))
    assert "[`mount`](components/mount.py)" in markdown
