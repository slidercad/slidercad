"""What `show` says about how items use each other, and what each preset changes."""

from __future__ import annotations

import json
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import listing, show
from slidercad_cli.__main__ import main as cli_main

HEADER = "from dataclasses import dataclass\nfrom slidercad import group, param\n"


def _write(path: Path, source: str = "") -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(source, encoding="utf-8")
    return path


def _model(imports: str, stem: str) -> str:
    """A model that imports something and cannot be run, so only reading it can find the import."""
    cls = f"{stem.title()}Params"
    return (
        f"{HEADER}{imports}\nraise RuntimeError('must not execute')\n"
        f"@dataclass\nclass {cls}:\n    w: float = 1.0\ndef create(p: {cls}):\n    return p\n"
    )


PEG = f'''"""A peg."""
__role__ = "component"
{HEADER}
@dataclass
class Tip:
    size: float = 1.0
    angle: float = 45.0

@dataclass
class PegParams:
    enabled: bool = False
    d: float = param(4.0, min=1.0)
    length: float = 10.0
    tip: Tip = group(Tip)

def create(p: PegParams):
    return p
'''

CLIP = f'''"""A clip."""
__role__ = "component"
{HEADER}
@dataclass
class ClipParams:
    gap: float = 2.0

def create(p: ClipParams):
    return p
'''

DISC = f'"""Discs."""\n__role__ = "spec"\n{HEADER}@dataclass\nclass DiscParams:\n    d: float = param()\n'


@pytest.fixture
def libs(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_warmup_done: None) -> tuple[Path, Path]:
    """A library of shared parts, and another beside it that is there to import from it."""
    shared, other = tmp_path / "shared_lib", tmp_path / "other_lib"
    _write(shared / "library.json", json.dumps({"id": "shared", "source": "github.com/x/shared"}))
    _write(
        other / "library.json",
        json.dumps({"id": "other", "requires": [{"id": "shared", "as": "parts", "source": "github.com/x/shared"}]}),
    )
    _write(shared / "components" / "peg" / "peg.py", PEG)
    _write(shared / "components" / "clip" / "clip.py", CLIP)
    _write(shared / "specs" / "disc" / "disc.py", DISC)
    discs = {f"d{n}": {"label": f"{n} mm", "params": {"d": n}} for n in range(1, 11)}
    _write(shared / "specs" / "disc" / "presets.json", json.dumps({"preferred": "d1", "presets": discs}))
    _write(shared / "helpers" / "threads.py", '"""Threads."""\ndef cut(d): ...\n')
    _write(shared / "helpers" / "maths.py", "def half(x): ...\n")
    monkeypatch.setenv(
        "SLIDERCAD_LIBRARIES_JSON",
        json.dumps(
            [
                {"id": "shared-lib", "name": "Shared", "path": str(shared)},
                {"id": "other-lib", "name": "Other", "path": str(other)},
            ]
        ),
    )
    return shared, other


def _used_by(item_id: str) -> list[str]:
    return show.run_show(item_id)["used_by"]


@pytest.mark.parametrize(
    "imports",
    [
        "from components.peg import PegParams",
        "from components import peg",
        "from components.peg.peg import PegParams",
        "import components.peg.peg",
    ],
)
def test_used_by_finds_a_component_by_its_folder_or_file(libs: tuple[Path, Path], imports: str) -> None:
    shared, _ = libs
    _write(shared / "components" / "peg" / "__init__.py", "from .peg import *\n")
    _write(shared / "tray" / "tray.py", _model(imports, "tray"))
    assert _used_by("shared-lib/components/peg") == ["shared-lib/tray"]
    assert _used_by("shared-lib/components/clip") == []


@pytest.mark.parametrize(
    "imports", ["import helpers.threads", "from helpers import threads", "from helpers.threads import cut"]
)
def test_used_by_tells_a_flat_file_from_those_beside_it(libs: tuple[Path, Path], imports: str) -> None:
    shared, _ = libs
    _write(shared / "tray" / "tray.py", _model(imports, "tray"))
    _write(shared / "helpers" / "fits.py", "from . import threads\n")
    _write(shared / "helpers" / "gears" / "gears.py", "from helpers import maths\n")
    assert _used_by("shared-lib/helpers/threads") == ["shared-lib/helpers/fits", "shared-lib/tray"]
    assert _used_by("shared-lib/helpers/maths") == ["shared-lib/helpers/gears"]
    assert _used_by("shared-lib/helpers/fits") == []


def test_used_by_of_a_file_named_after_the_library_is_not_the_whole_library(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    lib = tmp_path / "tools"
    _write(lib / "tools.py", "x = 1\n")
    _write(lib / "other.py", "y = 1\n")
    _write(lib / "a.py", "import other\n")
    _write(lib / "b.py", "import tools\n")
    monkeypatch.setenv("SLIDERCAD_LIBRARIES_JSON", json.dumps([{"id": "tools", "name": "T", "path": str(lib)}]))
    assert _used_by("tools/tools") == ["tools/b"]


@pytest.mark.parametrize("namespace", ["shared", "parts"])  # its own, and the alias `requires` gives it
def test_used_by_reaches_other_libraries(libs: tuple[Path, Path], namespace: str) -> None:
    _, other = libs
    imports = (
        f"from {namespace}.components.peg.peg import PegParams\n"
        f"from {namespace}.specs.disc.disc import DiscParams\n"
        f"from {namespace}.helpers import threads"
    )
    _write(other / "rack" / "rack.py", _model(imports, "rack"))
    for item_id in ("components/peg", "specs/disc", "helpers/threads"):
        assert _used_by(f"shared-lib/{item_id}") == ["other-lib/rack"]
    assert _used_by("shared-lib/helpers/maths") == []


def test_used_by_lists_only_items(libs: tuple[Path, Path]) -> None:
    shared, _ = libs
    for file in ("__init__.py", "_private.py", "setup.py", "tests/test_peg.py", "exports/old.py", "sub/__init__.py"):
        _write(shared / file, "from components.peg import peg\n")
    _write(shared / "sub" / "tests" / "kept.py", "from components.peg import peg\nimport components.peg.peg\n")
    assert _used_by("shared-lib/components/peg") == ["shared-lib/sub/tests/kept"]


def test_used_by_in_text_and_json(libs: tuple[Path, Path], capsys: pytest.CaptureFixture[str]) -> None:
    shared, _ = libs
    _write(shared / "tray" / "tray.py", _model("from helpers import threads\nfrom components import peg", "tray"))

    text = show.format_text(show.run_show("shared-lib/helpers/threads"))
    assert text.index("\nDEFINES\n") < text.index("\nUSED BY\n")
    assert text.endswith("\n\nUSED BY\n  shared-lib/tray")

    assert cli_main(["show", "shared-lib/helpers/maths", "--json"]) == 0
    assert json.loads(capsys.readouterr().out)["used_by"] == []
    assert "USED BY" not in show.format_text(show.run_show("shared-lib/helpers/maths"))
    assert "used_by" not in show.run_show("shared-lib/tray")


def test_used_by_is_there_when_the_item_itself_fails(libs: tuple[Path, Path]) -> None:
    shared, _ = libs
    _write(
        shared / "tray" / "tray.py",
        _model("from components import peg\nfrom specs import disc\nfrom helpers import threads", "tray"),
    )
    _write(shared / "components" / "peg" / "peg.py", f"{PEG}\nraise ValueError('no')\n")
    _write(shared / "specs" / "disc" / "disc.py", f"import build123d\n{DISC}")  # which a spec must not do
    _write(shared / "helpers" / "threads.py", '__role__ = "helper"\nimport missing_module\n')
    peg, disc = show.run_show("shared-lib/components/peg"), show.run_show("shared-lib/specs/disc")
    assert "no" in peg["error"] and "must not import build123d" in disc["error"]
    assert peg["used_by"] == disc["used_by"] == _used_by("shared-lib/helpers/threads") == ["shared-lib/tray"]


BOX = f"""{HEADER}
from components.clip.clip import ClipParams
from components.peg.peg import PegParams
from specs.disc.disc import DiscParams

@dataclass
class BoxParams:
    d: float = 3.0
    style: str = "plain"
    clip: ClipParams | None = group(ClipParams)
    spare: ClipParams | None = group(ClipParams, enabled=False)
    peg: PegParams = group(PegParams, bind={{"d": "d"}}, params={{"length": 5.0, "tip": {{"size": 2.0}}}}, hide=["length", "tip"])
    on_peg: PegParams = group(PegParams, params={{"enabled": True}})
    disc: DiscParams = group(DiscParams, preset="d6", when={{"style": ["plain", "round"]}})
    auto: DiscParams | None = group(DiscParams, preset=lambda p: "d2", enabled=False)
    late: DiscParams = group(DiscParams, preset="d1", when=lambda p: p.d > 2, compatible=lambda s, p: True)

def create(p: BoxParams):
    return p
"""


def _links(payload: dict[str, Any]) -> dict[str, dict[str, Any]]:
    return {link["group"]: link for link in payload["links"]}


def _section(text: str, title: str) -> str:
    return text.partition(f"\n\n{title}\n")[2].partition("\n\n")[0]


def test_uses_says_how_the_model_uses_each_link(libs: tuple[Path, Path]) -> None:
    shared, _ = libs
    _write(shared / "box" / "box.py", BOX)
    pegs = {f"p{n}": {"label": f"P{n}", "params": {"d": float(n)}} for n in range(1, 9)}
    _write(shared / "components" / "peg" / "presets.json", json.dumps({"presets": pegs}))
    payload = show.run_show("shared-lib/box")
    assert payload["error"] == ""

    links = _links(payload)
    optional = {"nullable", "enabled", "when", "bind", "pinned_params"}
    assert {group: {k: v for k, v in link.items() if k in optional} for group, link in links.items()} == {
        "clip": {"nullable": True},
        "spare": {"nullable": True, "enabled": False},
        "peg": {"enabled": False, "bind": {"d": "d"}, "pinned_params": {"length": 5.0, "tip": {"size": 2.0}}},
        "on_peg": {},
        "disc": {"when": {"style": ["plain", "round"]}},
        "auto": {"nullable": True},
        "late": {},
    }
    assert links["clip"]["presets"] == []
    assert links["peg"]["presets"] == list(pegs)
    assert links["disc"]["presets"] == [f"d{n}" for n in range(1, 11)]
    json.dumps(payload)

    eight_pegs = "      presets: p1, p2, p3, p4, p5, p6, p7, p8"
    ten_discs = "      presets: d1, d2, d3, d4, d5, d6, d7, d8, +2 more"
    assert _section(show.format_text(payload), "USES").splitlines() == [
        "  clip: component shared-lib/components/clip  [optional]",
        "  spare: component shared-lib/components/clip  [optional, off by default]",
        "  peg: component shared-lib/components/peg  [off by default]",
        "      bind: d=d",
        "      pinned: length = 5.0, tip.size = 2.0",
        eight_pegs,
        "  on_peg: component shared-lib/components/peg",
        eight_pegs,
        "  disc: spec shared-lib/specs/disc, preset d6  [only when style is plain or round]",
        ten_discs,
        "  auto: spec shared-lib/specs/disc (Auto: preset chosen by the model)",
        ten_discs,
        "  late: spec shared-lib/specs/disc, preset d1 (presets filtered by the model)  [shown when the model says so]",
        ten_discs,
    ]


NEST = f"""{HEADER}from dataclasses import field
from components.clip.clip import ClipParams
from components.peg.peg import PegParams

@dataclass
class Inner:
    peg: PegParams = group(PegParams)
    clip: ClipParams | None = group(ClipParams)

@dataclass
class Holder:
    inner: Inner = group(Inner)

@dataclass
class NestParams:
    peg: PegParams = group(PegParams, params={{"enabled": True}})
    plain: Inner = group(Inner)
    changed: Inner = group(Inner, params={{"peg": {{"enabled": True}}, "clip": None}})
    deep: Holder = group(Holder, params={{"inner": {{"peg": {{"enabled": True}}}}}})
    off: Inner | None = group(Inner, enabled=False)
    rows: list[Inner] = field(default_factory=list)

def create(p: NestParams):
    return p
"""


def test_a_link_in_a_group_is_off_when_the_model_says_so_not_the_groups_class(libs: tuple[Path, Path]) -> None:
    shared, _ = libs
    _write(shared / "nest" / "nest.py", NEST)
    payload = show.run_show("shared-lib/nest")
    assert payload["error"] == ""
    assert [(link["group"], link.get("enabled", True)) for link in payload["links"]] == [
        ("peg", True),
        ("plain.peg", False),
        ("plain.clip", True),
        ("changed.peg", True),
        ("changed.clip", False),
        ("deep.inner.peg", True),
        ("deep.inner.clip", True),
        # Inside a section that is off, and in a list item, there is only the class to go by. The item's
        # `peg` is not the model's own, though both have that path.
        ("off.peg", False),
        ("off.clip", True),
        ("peg", False),
        ("clip", True),
    ]
    listed = next(item for item in listing.run_list(with_links=True)["items"] if item["id"] == "shared-lib/nest")
    assert listed["links"] == payload["links"]

    uses = _section(show.format_text(payload), "USES")
    assert "  changed.peg: component shared-lib/components/peg\n" in uses
    assert "  changed.clip: component shared-lib/components/clip  [optional, off by default]\n" in uses


def test_an_unreadable_presets_file_of_a_link_breaks_neither_show_nor_list(libs: tuple[Path, Path]) -> None:
    shared, _ = libs
    _write(shared / "box" / "box.py", BOX)
    _write(shared / "components" / "peg" / "presets.json", "{not json")
    payload = show.run_show("shared-lib/box")
    assert payload["error"] == ""
    assert _links(payload)["peg"]["presets"] == []
    assert "[`peg`](components/peg/)" in listing.format_markdown(listing.run_list(with_links=True))


def test_presets_say_what_they_change(libs: tuple[Path, Path]) -> None:
    shared, _ = libs
    _write(shared / "box" / "box.py", BOX)
    long_text = "x" * 150
    entries = {
        "mixed": {
            "params": {"d": 4.0, "peg": {"tip": {"angle": 30.0}}, "spare": {}},
            "component_presets": {"disc": "d2"},
        },
        "empty": {"params": {}},
        "many": {"params": {f"parameter_{n:02}": n for n in range(20)}},
        "long": {"params": {"style": long_text}},
        "long_first": {"params": {"style": long_text, "d": 4.0, "e": 5.0}},
        "lines": {"params": {"style": "one\ntwo"}},
    }
    presets = {key: {"label": key.title(), **entry} for key, entry in entries.items()}
    _write(shared / "box" / "presets.json", json.dumps({"presets": presets}))
    payload = show.run_show("shared-lib/box")

    lines = _section(show.format_text(payload), "PRESETS").splitlines()
    assert all(len(line.strip()) <= show.MAX_VALUES_WIDTH for line in lines)
    assert lines == [
        "  base (opens first)  Base",
        "  mixed  Mixed",
        "      disc = d2, d = 4.0, peg.tip.angle = 30.0, spare = {}",
        "  empty  Empty",
        "  many  Many",
        "      parameter_00 = 0, parameter_01 = 1, parameter_02 = 2, parameter_03 = 3, parameter_04 = 4, +15 more",
        "  long  Long",
        f"      style = {'x' * 89}...",
        "  long_first  Long_First",
        f"      style = {'x' * 80}..., +2 more",
        "  lines  Lines",
        "      style = one two",
    ]
    assert payload["presets"][3]["params"] == entries["many"]["params"]  # `--json` has them all


@pytest.mark.parametrize(
    ("file", "init", "source", "statement"),
    [
        ("components/peg/peg.py", True, PEG, "from components.peg import PegParams, create as create_peg"),
        ("components/peg/peg.py", False, PEG, "from components.peg.peg import PegParams, create as create_peg"),
        ("components/peg.py", True, PEG, "from components.peg import PegParams, create as create_peg"),
        ("peg.py", False, PEG, "from peg import PegParams, create as create_peg"),
        ("specs/disc/disc.py", True, DISC, "from specs.disc import DiscParams"),
        ("specs/disc/disc.py", False, DISC, "from specs.disc.disc import DiscParams"),
        (
            "parts/rod.py",
            False,
            '__role__ = "component"\ndef create(d: float = 1.0): return d\n',
            "from parts.rod import create as create_rod",
        ),
        ("my-parts/peg.py", False, PEG, None),
        ("parts/2-peg.py", False, PEG, None),
        ("class/peg.py", False, PEG, None),
        ("peg.py", False, PEG.replace("component", "model"), None),
    ],
)
def test_show_gives_the_import_of_a_component_or_spec(
    tmp_path: Path, cad_warmup_done: None, file: str, init: bool, source: str, statement: str | None
) -> None:
    path = _write(tmp_path / "lib" / file, source)
    _write(tmp_path / "lib" / "library.json", json.dumps({"id": "lib"}))
    if init:
        _write(path.parent / "__init__.py", f"from .{path.stem} import *\n")
    payload = show.run_show(str(path))
    assert payload.get("import") == statement
    assert (f"Import:       {statement}" in show.format_text(payload)) is (statement is not None)
