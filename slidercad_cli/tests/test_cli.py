from __future__ import annotations

import json
import os
import subprocess
import sys
from dataclasses import dataclass
from pathlib import Path
from typing import Any

import pytest

from slidercad_cli import check, listing, presets, show, workspace
from slidercad_cli.__main__ import main as cli_main
from slidercad_worker import errors as worker_errors

REPO_ROOT = Path(__file__).resolve().parents[2]
DEMO_DIR = REPO_ROOT / "examples" / "demo_library"


@dataclass
class _FakeVec:
    X: float
    Y: float
    Z: float


@dataclass
class _FakeBBox:
    min: _FakeVec
    max: _FakeVec


class _FakeShape:
    def __init__(
        self,
        *,
        size: tuple[float, float, float] = (10.0, 20.0, 30.0),
        solids: int = 1,
        is_valid: bool = True,
        volume: float = 6000.0,
    ) -> None:
        self._size = size
        self._solids = solids
        self.is_valid = is_valid
        self.volume = volume

    def bounding_box(self) -> _FakeBBox:
        return _FakeBBox(_FakeVec(0.0, 0.0, 0.0), _FakeVec(*self._size))

    def solids(self) -> list[object]:
        return [object() for _ in range(self._solids)]


def _write_model(
    directory: Path,
    stem: str,
    source: str,
    presets: dict[str, Any] | None = None,
    *,
    init_reexport: bool = False,
) -> Path:
    model_dir = directory / stem
    model_dir.mkdir(parents=True, exist_ok=True)
    py_path = model_dir / f"{stem}.py"
    py_path.write_text(source, encoding="utf-8")
    if init_reexport:
        (model_dir / "__init__.py").write_text(f"from .{stem} import *\n", encoding="utf-8")
    if presets is not None:
        (model_dir / "presets.json").write_text(json.dumps(presets), encoding="utf-8")
    return py_path


def test_cli_version_and_usage_errors(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    assert cli_main(["--version"]) == 0
    assert capsys.readouterr().out.startswith("slidercad-cli ")

    assert cli_main(["check", str(tmp_path / "missing")]) == 2
    assert "slidercad-cli list" in capsys.readouterr().err

    assert cli_main(["check", str(tmp_path), "--library", str(tmp_path / "no_lib")]) == 2
    assert "Library folder not found" in capsys.readouterr().err

    with pytest.raises(SystemExit) as exc_info:
        cli_main(["list", "--json", "--markdown"])
    assert exc_info.value.code == 2


def test_workspace_reads_config_env_and_ad_hoc_library_roots(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    lib_a = tmp_path / "lib_a"
    lib_a.mkdir()
    (lib_a / "library.json").write_text(json.dumps({"id": "alpha_lib"}), encoding="utf-8")
    _write_model(
        lib_a,
        "box",
        "from dataclasses import dataclass\n@dataclass\nclass BoxParams:\n    w: float = 10.0\ndef create_box(p: BoxParams):\n    return p\n",
    )

    cfg_file = tmp_path / "config.json"
    cfg_file.write_text(
        json.dumps({"libraries": [{"id": "alpha", "name": "Alpha", "path": str(lib_a)}]}), encoding="utf-8"
    )
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(cfg_file))

    libs = workspace.load_configured_libraries()
    assert libs == [{"id": "alpha", "name": "Alpha", "path": str(lib_a.resolve()), "read_only": False}]

    # A file inside an ad-hoc library walks up to library.json.
    ad_hoc = tmp_path / "ad_hoc"
    nested = ad_hoc / "nested"
    nested.mkdir(parents=True)
    (ad_hoc / "library.json").write_text(json.dumps({"id": "adhoc"}), encoding="utf-8")
    model_file = _write_model(
        nested,
        "peg",
        "from dataclasses import dataclass\n@dataclass\nclass PegParams:\n    d: float = 5.0\ndef create_peg(p: PegParams):\n    return p\n",
    )
    assert workspace.find_ad_hoc_library_root(model_file) == ad_hoc

    # Without library.json, ad-hoc root falls back to the target folder/parent.
    plain_dir = tmp_path / "plain"
    plain_file = _write_model(plain_dir, "tab", "x = 1\n")
    assert workspace.find_ad_hoc_library_root(plain_file) == plain_file.parent
    # A file checked there records its root as a guess, which only an import error mentions.
    workspace.build_workspace([plain_file], config_path=cfg_file)
    missing = ModuleNotFoundError("No module named 'components'")
    assert "--library DIR" in workspace.import_error_message(missing, plain_file.parent)
    assert "--library DIR" not in workspace.import_error_message(
        ImportError("cannot import name 'x'"), plain_file.parent
    )
    # Naming the library cannot help with what no library holds.
    for name, is_hinted in {
        "components.clip": True,
        "my_pkg": True,
        "numpy": False,
        "build123d.topology": False,
        "tomllib": False,
        "sys": False,
    }.items():
        not_found = ModuleNotFoundError(f"No module named {name!r}", name=name)
        assert ("--library DIR" in workspace.import_error_message(not_found, plain_file.parent)) is is_hinted, name
    workspace.build_workspace([model_file], config_path=cfg_file)
    assert "--library DIR" not in workspace.import_error_message(missing, ad_hoc)
    assert capsys.readouterr().err == ""

    # SLIDERCAD_LIBRARIES_JSON overrides config.json when present.
    monkeypatch.setenv("SLIDERCAD_LIBRARIES_JSON", json.dumps([{"id": "envlib", "name": "Env", "path": str(ad_hoc)}]))
    env_libs = workspace.load_configured_libraries()
    assert env_libs[0]["id"] == "envlib"


def test_check_no_build_validates_classification_imports_presets_and_specs(
    tmp_path: Path, cad_warmup_done: None
) -> None:
    lib = tmp_path / "lib"
    lib.mkdir()
    (lib / "library.json").write_text(json.dumps({"id": "test_lib"}), encoding="utf-8")

    # Helper (skipped)
    (lib / "helpers.py").write_text('__role__ = "helper"\nimport build123d\n', encoding="utf-8")

    # Parse error
    _write_model(lib, "broken_syntax", "def create_broken_syntax(:\n")

    # Near-miss diagnostics
    _write_model(
        lib,
        "near_miss",
        "import build123d\nfrom dataclasses import dataclass\n@dataclass\nclass NearMisParams:\n    x: float = 1.0\ndef build(p):\n    return p\n",
    )

    # Import stdout side effect
    _write_model(
        lib,
        "noisy",
        "from dataclasses import dataclass\nprint('oops')\n@dataclass\nclass NoisyParams:\n    w: float = 10.0\ndef create_noisy(p: NoisyParams):\n    return p\n",
    )

    # Import file-creation side effect
    _write_model(
        lib,
        "writes_file",
        f"from dataclasses import dataclass\nfrom pathlib import Path\nPath({str(lib / 'junk.txt')!r}).write_text('hi')\n@dataclass\nclass WritesFileParams:\n    w: float = 10.0\ndef create_writes_file(p: WritesFileParams):\n    return p\n",
    )

    # Clean spec + broken spec
    _write_model(
        lib / "specs",
        "bolt",
        "__role__ = 'spec'\nfrom dataclasses import dataclass\nfrom slidercad import param\n@dataclass\nclass BoltParams:\n    d: float = param(unit='mm')\n",
        presets={"preferred": "m3", "presets": {"m3": {"label": "M3", "params": {"d": 3.0}}}},
        init_reexport=True,
    )
    _write_model(
        lib / "specs",
        "bad_spec",
        "__role__ = 'spec'\nfrom dataclasses import dataclass\nfrom slidercad import param\n@dataclass\nclass BadSpecParams:\n    d: float = param(unit='mm')\n",
        presets={"preferred": "missing", "presets": {"m4": {"label": "M4", "params": {"d": 4.0}}}},
    )

    # Component + model with stale preset param, dangling component_presets, and bound warning
    _write_model(
        lib / "components",
        "lug",
        "__role__ = 'component'\nfrom dataclasses import dataclass\nfrom slidercad import group\nfrom specs.bolt import BoltParams\n@dataclass\nclass LugParams:\n    bolt: BoltParams = group(BoltParams, preset='m3')\n    width: float = 10.0\ndef create_lug(p: LugParams):\n    return p\n",
        presets={"presets": {"wide": {"label": "Wide", "params": {"width": 20.0}}}},
        init_reexport=True,
    )
    _write_model(
        lib,
        "bracket",
        "from dataclasses import dataclass\nfrom slidercad import group\nfrom specs.bolt import BoltParams\nfrom components.lug import LugParams\n@dataclass\nclass BracketParams:\n    bolt: BoltParams = group(BoltParams, preset='m3')\n    lug: LugParams = group(LugParams, bind={'bolt': 'bolt'})\n    length: float = 30.0\ndef create_bracket(p: BracketParams):\n    return p\n",
        presets={
            "presets": {
                "stale": {"label": "Stale", "params": {"old_len": 40.0}, "component_presets": {"lug": "gone"}},
                "bound_warn": {"label": "Bound Warn", "component_presets": {"lug.bolt": "m3"}},
            }
        },
    )

    code, report = check.run_check([lib], no_build=True)
    assert code == 1
    assert report["version"] == 1
    by_id = {f["id"]: f for f in report["files"] if f["id"]}

    assert any(f["kind"] == "helper" and f["ok"] for f in report["files"])
    assert by_id["test-lib/broken_syntax"]["checks"][0]["code"] == "parse-error"
    assert {c["code"] for c in by_id["test-lib/near_miss"]["checks"]} >= {"entrypoint-misnamed", "params-misnamed"}
    assert by_id["test-lib/noisy"]["checks"][0]["code"] == "import-side-effect"
    assert by_id["test-lib/writes_file"]["checks"][0]["code"] == "import-side-effect"
    assert by_id["test-lib/specs/bolt"]["ok"] is True
    assert by_id["test-lib/specs/bad_spec"]["checks"][-1]["code"] == "unknown-preferred"

    bracket_codes = {
        (c["code"], c.get("key"), c.get("path"), c["severity"]) for c in by_id["test-lib/bracket"]["checks"]
    }
    assert ("unknown-param", "stale", "old_len", "error") in bracket_codes
    assert ("unknown-component-preset", "stale", "lug", "error") in bracket_codes
    assert ("bound-param", "bound_warn", "lug.bolt", "warning") in bracket_codes


def test_check_strict_fails_on_warnings_and_export_filename(tmp_path: Path, cad_available: None) -> None:
    lib = tmp_path / "lib"
    _write_model(
        lib,
        "hook",
        """
from dataclasses import dataclass
from slidercad import group

@dataclass
class InnerParams:
    size: float = 5.0

@dataclass
class HookParams:
    size: float = 10.0
    inner: InnerParams = group(InnerParams, bind={"size": "size"})

class _Shape:
    is_valid = True
    volume = 100.0
    def bounding_box(self):
        class _BB:
            class _V:
                def __init__(self, x, y, z):
                    self.X, self.Y, self.Z = x, y, z
            min = _V(0.0, 0.0, 0.0)
            max = _V(10.0, 10.0, 10.0)
        return _BB()
    def solids(self):
        return [object()]

def create_hook(p: HookParams):
    return _Shape()

def preview_hook(p: HookParams):
    return _Shape()

def export_filename(p: HookParams) -> str:
    return f"hook_{int(p.size)}mm"
""",
        presets={
            "base": {"label": "Standard Hook", "description": "10 mm hook"},
            "presets": {"big": {"label": "Big", "params": {"size": 20.0, "inner": {"size": 1.0}}}},
        },
    )

    code_normal, report_normal = check.run_check([lib])
    assert code_normal == 0
    assert report_normal["summary"]["warnings"] == 1

    code_strict, report_strict = check.run_check([lib], strict=True)
    assert code_strict == 1
    assert report_strict["ok"] is False

    # Invalid export_filename fails
    (lib / "hook" / "hook.py").write_text(
        (lib / "hook" / "hook.py").read_text(encoding="utf-8").replace('f"hook_{int(p.size)}mm"', '"Hook Bad.stl"'),
        encoding="utf-8",
    )
    code_bad_stem, report_bad_stem = check.run_check([lib])
    assert code_bad_stem == 1
    assert report_bad_stem["files"][0]["checks"][-1]["code"] == "export-filename"


def test_check_build_failures_multi_solids_preview_and_scripts(
    tmp_path: Path, cad_available: None, monkeypatch: pytest.MonkeyPatch
) -> None:
    lib = tmp_path / "lib"
    lib.mkdir()

    # Model with multiple solids (warning) + valid preview
    _write_model(
        lib,
        "multi",
        """
from dataclasses import dataclass
@dataclass
class MultiParams:
    count: int = 2
def create_multi(p: MultiParams):
    return ("multi", p.count)
def preview_multi(p: MultiParams):
    return ("preview", 1)
""",
    )
    # Model producing invalid solid
    _write_model(
        lib,
        "invalid_geom",
        """
from dataclasses import dataclass
@dataclass
class InvalidGeomParams:
    x: float = 1.0
def create_invalid_geom(p: InvalidGeomParams):
    return ("invalid", 1)
""",
    )
    # Model raising a build error handled by optional describe_build_error
    _write_model(
        lib,
        "fillet_fail",
        """
from dataclasses import dataclass
@dataclass
class FilletFailParams:
    r: float = 99.0
def create_fillet_fail(p: FilletFailParams):
    raise ValueError("StdFail_NotDone")
""",
    )
    # Plain script (Tier 1)
    script_path = lib / "plain_box.py"
    script_path.write_text(
        "from ocp_vscode import show\nshow('plain_ok')\n",
        encoding="utf-8",
    )

    from slidercad_worker import model_loader, tessellate

    def fake_collect_named_parts(result: Any, root_name: str, *, is_reference: bool = False):
        if result == ("multi", 2):
            return [("multi", _FakeShape(solids=2), "#55a0e3", 1.0, is_reference)]
        if result == ("preview", 1):
            return [("preview", _FakeShape(size=(5.0, 5.0, 5.0), solids=0), "#8c94a3", 0.25, True)]
        if result == ("invalid", 1):
            return [("invalid", _FakeShape(is_valid=False), "#55a0e3", 1.0, is_reference)]
        if result == "plain_ok":
            return [("plain_ok", _FakeShape(size=(12.0, 12.0, 12.0), solids=1), "#55a0e3", 1.0, is_reference)]
        return []

    monkeypatch.setattr(tessellate, "collect_named_parts", fake_collect_named_parts)
    monkeypatch.setattr(model_loader, "_is_script_shape", lambda v: v == "plain_ok")
    monkeypatch.setattr(
        worker_errors,
        "describe_build_error",
        lambda exc: "A fillet or chamfer failed." if "StdFail_NotDone" in str(exc) else None,
        raising=False,
    )

    code, report = check.run_check([lib])
    assert code == 1
    by_id = {f["id"]: f for f in report["files"]}

    multi_checks = by_id["lib/multi"]["checks"]
    assert by_id["lib/multi"]["ok"] is True
    assert any(c["code"] == "multiple-solids" and c["severity"] == "warning" for c in multi_checks)
    assert any(c["code"] == "preview" and c["severity"] == "ok" for c in multi_checks)

    assert by_id["lib/invalid_geom"]["checks"][-1]["code"] == "geometry-error"
    assert "A fillet or chamfer failed." in by_id["lib/fillet_fail"]["checks"][-1]["message"]

    plain_file = by_id["lib/plain_box"]
    assert plain_file["ok"] is True
    assert plain_file["kind"] == "script"
    assert "script (no sliders)" in plain_file["checks"][-1]["message"]

    # --strict turns multi-solid warning into failure on a single clean model
    code_strict, _ = check.run_check([lib / "multi" / "multi.py"], strict=True)
    assert code_strict == 1


def test_check_no_build_runs_export_filename_in_the_models_own_library(tmp_path: Path, cad_available: None) -> None:
    """Reading a linked component's schema switches to that component's library, so the check has to switch back."""
    shared = tmp_path / "shared"
    _write_model(
        shared / "specs",
        "pin",
        """
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class PinParams:
    d: float = param()
""",
        presets={"presets": {"thin": {"label": "Thin", "params": {"d": 2.0}}}},
    )
    _write_model(
        shared / "components",
        "base",
        """
__role__ = "component"
from dataclasses import dataclass
from slidercad import group
from specs.pin.pin import PinParams

@dataclass
class BaseParams:
    pin: PinParams = group(PinParams, preset="thin")

def create_base(p: BaseParams):
    return p
""",
    )
    (shared / "library.json").write_text(json.dumps({"id": "shared_lib"}), encoding="utf-8")

    lib = tmp_path / "lib"
    _write_model(
        lib,
        "box",
        """
from dataclasses import dataclass
from slidercad import group
from shared_lib.components.base.base import BaseParams

@dataclass
class BoxParams:
    base: BaseParams = group(BaseParams)

def create_box(p: BoxParams):
    return p

def export_filename(p: BoxParams) -> str:
    return f"box_{BaseParams().pin.d:.0f}"
""",
    )
    (lib / "library.json").write_text(
        json.dumps({"id": "box_lib", "requires": [{"id": "shared_lib", "source": "example.com/shared"}]}),
        encoding="utf-8",
    )

    code, report = check.run_check([lib], extra_libraries=[shared], no_build=True)
    assert [c["message"] for c in report["files"][0]["checks"] if c["severity"] == "error"] == []
    assert code == 0


def test_check_warns_on_missing_base_label(tmp_path: Path, cad_available: None) -> None:
    lib = tmp_path / "lib"
    _write_model(
        lib,
        "peg",
        """
from dataclasses import dataclass

@dataclass
class PegParams:
    d: float = 5.0

def create_peg(p: PegParams):
    return p
""",
        presets={"tags": ["Peg"]},
    )

    # Single-preset model with only tags/no named presets has no base-label warning
    code_tags_only, report_tags_only = check.run_check([lib], no_build=True, strict=True)
    assert code_tags_only == 0
    assert report_tags_only["summary"]["warnings"] == 0

    (lib / "peg" / "presets.json").write_text(
        json.dumps({"presets": {"wide": {"label": "Wide", "params": {"d": 8.0}}}}),
        encoding="utf-8",
    )
    code_normal, report_normal = check.run_check([lib], no_build=True)
    assert code_normal == 0
    warn_codes = [c["code"] for c in report_normal["files"][0]["checks"] if c["severity"] == "warning"]
    assert warn_codes == ["missing-base-label"]

    code_strict, _ = check.run_check([lib], no_build=True, strict=True)
    assert code_strict == 1

    (lib / "peg" / "presets.json").write_text(
        json.dumps(
            {
                "base": {"label": "Standard Peg"},
                "presets": {"wide": {"label": "Wide", "params": {"d": 8.0}}},
            }
        ),
        encoding="utf-8",
    )
    code_clean, report_clean = check.run_check([lib], no_build=True, strict=True)
    assert code_clean == 0
    assert report_clean["summary"]["warnings"] == 0


def test_check_warns_on_readme_headings_that_link_to_no_parameter(tmp_path: Path, cad_available: None) -> None:
    lib = tmp_path / "lib"
    py_path = _write_model(
        lib,
        "box",
        """
from dataclasses import dataclass, field

@dataclass
class LidParams:
    depth: float = 2.0

@dataclass
class TrayParams:
    depth: float = 8.0

@dataclass
class BoxParams:
    wall_count: int = 2
    lid: LidParams = field(default_factory=LidParams)
    tray: TrayParams = field(default_factory=TrayParams)

def create_box(p: BoxParams):
    return p
""",
    )
    (py_path.parent / "README.md").write_text(
        "# Box\n\n### Intro\n\n## Parameters\n\n### Wall Count\n\n### `lid.depth`\n\n"
        "```\n### Code\n```\n\n### Depth\n\n### Two Colors\n\n## Printing\n\n### Supports\n",
        encoding="utf-8",
    )

    code, report = check.run_check([lib], no_build=True)
    assert code == 0
    warnings = [c["message"] for c in report["files"][0]["checks"] if c["code"] == "readme-heading"]
    assert warnings == [
        "README heading 'Depth' names 2 parameters; use a path: lid.depth, tray.depth",
        "README heading 'Two Colors' under Parameters names no parameter or group",
    ]


@pytest.fixture
def shared_lib(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Path:
    """A library with one of each kind of file, and the only one configured."""
    lib = tmp_path / "my_lib"
    lib.mkdir()
    (lib / "library.json").write_text(
        json.dumps({"id": "my_lib", "requires": [{"id": "missing_dep", "source": "github.com/x/missing"}]}),
        encoding="utf-8",
    )
    _write_model(
        lib / "specs",
        "disc",
        '"""Disc magnet sizes."""\n__role__ = "spec"\nfrom dataclasses import dataclass\nfrom slidercad import param\n@dataclass\nclass DiscParams:\n    d: float = param(unit="mm")\n',
        presets={
            "preferred": "d6",
            "tags": ["Magnet"],
            "presets": {"d6": {"label": "6 mm", "verification": {"status": "verified"}, "params": {"d": 6.0}}},
        },
        init_reexport=True,
    )
    _write_model(
        lib,
        "tray",
        '"""Parametric tray, 90° corners.\n\nMore about it."""\nfrom dataclasses import dataclass\nfrom slidercad import group, param\nfrom specs.disc import DiscParams\n@dataclass\nclass TrayParams:\n    disc: DiscParams = group(DiscParams, preset="d6")\n    width: float = param(40.0, description="Outside width", unit="mm", min=5.0, max=90.0)\ndef create_tray(p: TrayParams):\n    return p\n',
        presets={"tags": ["Storage"], "presets": {"wide": {"label": "Wide", "tags": ["Desk"]}}},
    )
    (lib / "helpers").mkdir()
    (lib / "helpers" / "threads.py").write_text(
        '"""Printed threads."""\n__role__ = "helper"\nimport build123d\ndef cut(d: float, *, pitch: float = 1.0) -> int:\n    """Cut a thread."""\ndef _private(): ...\n',
        encoding="utf-8",
    )
    # No role: it does not look like a model, so it does not have to say that it is a helper.
    (lib / "helpers" / "maths.py").write_text("def half(x):\n    return x / 2\n", encoding="utf-8")
    monkeypatch.setenv("SLIDERCAD_LIBRARIES_JSON", json.dumps([{"id": "my-lib", "name": "Mine", "path": str(lib)}]))
    return lib


def test_list_says_what_kind_each_file_is(shared_lib: Path, capsys: pytest.CaptureFixture[str]) -> None:
    payload = listing.run_list()
    assert [(i["kind"], i["id"]) for i in payload["items"]] == [
        ("model", "my-lib/tray"),
        ("spec", "my-lib/specs/disc"),
        ("helper", "my-lib/helpers/maths"),
        ("helper", "my-lib/helpers/threads"),
    ]
    assert payload["items"][0]["description"] == "Parametric tray, 90° corners."
    assert payload["libraries"][0]["missing_requires"][0]["id"] == "missing_dep"

    text = listing.format_text(payload)
    assert text.startswith("Mine (my-lib)\n")
    assert "Missing: missing_dep" in text
    assert text.index("MODELS:") < text.index("SPECS:") < text.index("HELPERS:")
    assert "COMPONENTS" not in text

    def ids(*args: str) -> list[str]:
        assert cli_main(["list", *args, "--json"]) == 0
        return [item["id"] for item in json.loads(capsys.readouterr().out)["items"]]

    assert ids("specs") == ["my-lib/specs/disc"]
    assert ids("components") == ids("libraries") == []
    assert ids("--in", str(shared_lib / "helpers")) == ["my-lib/helpers/maths", "my-lib/helpers/threads"]
    assert cli_main(["list", "components"]) == 0
    assert capsys.readouterr().out == "No components.\n"
    assert cli_main(["list", "--in", str(shared_lib / "tray" / "tray.py")]) == 2


def test_list_markdown_is_a_catalog_with_links(shared_lib: Path, cad_warmup_done: None) -> None:
    markdown = listing.format_markdown(listing.run_list(with_links=True))
    assert "| [`tray`](tray/) | Parametric tray, 90° corners. | [`disc`](specs/disc/) |" in markdown
    assert "### Shared Specs\n\n- [`specs/disc`](specs/disc/) — Disc magnet sizes." in markdown
    assert "### Shared Helpers\n\n- [`helpers/maths`](helpers/maths.py)\n" in markdown


def test_show_a_model_a_spec_and_a_helper(
    shared_lib: Path, cad_warmup_done: None, capsys: pytest.CaptureFixture[str]
) -> None:
    tray = show.run_show("my-lib/tray")
    assert tray["tags"] == ["Storage"]
    assert [preset["key"] for preset in tray["presets"]] == ["base", "wide"]
    assert [(link["group"], link["id"], link["preset"]) for link in tray["links"]] == [
        ("disc", "my-lib/specs/disc", "d6")
    ]
    # The spec's own values are the spec's to show.
    assert [parameter["path"] for parameter in tray["parameters"]] == ["width"]
    text = show.format_text(tray)
    assert "Type:         model, a standalone 3D model" in text
    assert "  width = 40.0 mm  [float, 5.0 to 90.0, step " in text
    assert "]\n      Outside width" in text
    assert "  disc: spec my-lib/specs/disc, preset d6" in text
    # A file, or the folder named after it, is as good as the ID.
    assert show.run_show(str(shared_lib / "tray" / "tray.py")) == show.run_show(str(shared_lib / "tray")) == tray

    disc = show.format_text(show.run_show("my-lib/specs/disc"))
    assert "  d (mm)  [float, step " in disc
    assert "  d6 (opens first, verified)  6 mm\n      d = 6.0" in disc

    threads = show.run_show("my-lib/helpers/threads")
    assert threads["definitions"] == [
        {"signature": "cut(d: float, *, pitch: float=1.0) -> int", "description": "Cut a thread."}
    ]

    assert cli_main(["show", "my-lib/nothing"]) == 2
    assert "slidercad-cli list" in capsys.readouterr().err
    (shared_lib / "tray" / "tray.py").write_text("class TrayParams(:\n", encoding="utf-8")
    assert cli_main(["show", "my-lib/tray"]) == 1
    assert "Error:" in capsys.readouterr().out


def test_piped_output_is_utf8_whatever_the_system_uses(shared_lib: Path) -> None:
    env = {
        **os.environ,
        "PYTHONIOENCODING": "cp1252",
        "PYTHONPATH": os.pathsep.join([str(REPO_ROOT), str(REPO_ROOT / "python")]),
    }
    result = subprocess.run(
        [sys.executable, "-m", "slidercad_cli", "list"], cwd=REPO_ROOT, env=env, capture_output=True, check=True
    )
    assert "90° corners" in result.stdout.decode("utf-8")


@pytest.mark.cad
def test_real_cad_check_demo_library_and_failures(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    assert cli_main(["check", str(DEMO_DIR)]) == 0
    out = capsys.readouterr().out
    assert "PASS:" in out

    assert cli_main(["list", "--in", str(DEMO_DIR), "--markdown"]) == 0
    md = capsys.readouterr().out
    assert "| [`gridfinity_bin`](gridfinity_bin/) |" in md
    assert "### Shared Components" in md
    assert "### Shared Specs" in md

    # Build a temp library exercising real CAD failures.
    bad_lib = tmp_path / "bad_lib"
    bad_lib.mkdir()
    _write_model(
        bad_lib,
        "broken_preset",
        """
from dataclasses import dataclass
from build123d import Box, Part
@dataclass
class BrokenPresetParams:
    size: float = 10.0
def create_broken_preset(p: BrokenPresetParams) -> Part:
    if p.size <= 0:
        raise ValueError("size must be positive")
    return Box(p.size, p.size, p.size)
""",
        presets={"presets": {"zero": {"label": "Zero", "params": {"size": 0.0}}}},
    )
    assert cli_main(["check", str(bad_lib / "broken_preset" / "broken_preset.py")]) == 1
    err_out = capsys.readouterr().out
    assert "broken_preset.py" in err_out
    assert "[zero]" in err_out

    # Empty compound / zero solids fails geometry check.
    _write_model(
        bad_lib,
        "empty_part",
        """
from dataclasses import dataclass
from build123d import Compound
@dataclass
class EmptyPartParams:
    w: float = 10.0
def create_empty_part(p: EmptyPartParams) -> Compound:
    return Compound()
""",
    )
    assert cli_main(["check", str(bad_lib / "empty_part" / "empty_part.py")]) == 1
    empty_out = capsys.readouterr().out
    assert "0 solid" in empty_out or "zero bounding box" in empty_out


def test_shared_worker_helpers_stem_links_evict_discovery_and_tags(tmp_path: Path, cad_warmup_done: None) -> None:
    import sys

    from slidercad_worker import discovery, export, model_loader, schema
    from slidercad_worker.state import WorkerState

    # 1. export.validate_filename_stem
    assert export.validate_filename_stem("bin_2x2x6u_mag6.1mm") is None
    for bad in ("", "  ", "Bin", "has space", "a/b", "part.stl", "bad..name", "-leading"):
        assert export.validate_filename_stem(bad) is not None

    # 2. schema.iter_component_links (nested groups + list-item groups)
    fields = [
        {"name": "plain", "path": "plain", "type": "float"},
        {
            "name": "outer",
            "path": "outer",
            "type": "group",
            "component_id": "lib/outer",
            "children": [
                {"name": "inner", "path": "outer.inner", "type": "group", "component_id": "lib/inner", "children": []}
            ],
        },
        {
            "name": "items",
            "path": "items",
            "type": "list",
            "item": {"name": "item", "path": "", "type": "group", "component_id": "lib/item", "children": []},
        },
    ]
    assert [(p, n["component_id"]) for p, n in schema.iter_component_links(fields)] == [
        ("outer", "lib/outer"),
        ("outer.inner", "lib/inner"),
        ("items", "lib/item"),
    ]

    # 3. WorkerState.evict_model + discovery.iter_model_files(library_root=...)
    lib = tmp_path / "lib"
    (lib / "tests").mkdir(parents=True)
    (lib / "tests" / "ignored_at_root.py").write_text("x = 1\n", encoding="utf-8")
    (lib / "sub" / "tests").mkdir(parents=True)
    nested_helper = lib / "sub" / "tests" / "helper_in_sub.py"
    nested_helper.write_text('__role__ = "helper"\n', encoding="utf-8")
    model_py = _write_model(
        lib,
        "box",
        "from dataclasses import dataclass\n@dataclass\nclass BoxParams:\n    w: float = 10.0\ndef create_box(p: BoxParams):\n    return p\n",
    )
    assert list(discovery.iter_model_files(lib)) == [model_py, nested_helper]
    assert list(discovery.iter_model_files(lib / "sub", library_root=lib)) == [nested_helper]

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib)}])
    state.load_model_module("lib/box")
    assert "lib/box" in state.loaded_modules
    assert model_loader.module_name("lib/box") in sys.modules
    state.evict_model("lib/box")
    assert "lib/box" not in state.loaded_modules
    assert model_loader.module_name("lib/box") not in sys.modules

    # 4. Tag normalization in show.py
    assert presets.normalize_tags(["  Gridfinity ", "gridfinity", "B-2", "Alpha", ""]) == ["Alpha", "B-2", "Gridfinity"]


def test_show_nested_library_picks_inner_and_flat_model_skips_root_readme(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_warmup_done: None
) -> None:
    outer = tmp_path / "outer"
    inner = outer / "inner"
    inner.mkdir(parents=True)
    (outer / "README.md").write_text("# Outer Library\n", encoding="utf-8")
    (outer / "flat_model.py").write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class FlatModelParams:\n"
        "    w: float = 10.0\n"
        "def create_flat_model(p: FlatModelParams):\n"
        "    return p\n",
        encoding="utf-8",
    )
    inner_model = _write_model(
        inner,
        "knob",
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class KnobParams:\n"
        "    d: float = 12.0\n"
        "def create_knob(p: KnobParams):\n"
        "    return p\n",
    )
    monkeypatch.setenv(
        "SLIDERCAD_LIBRARIES_JSON",
        json.dumps(
            [
                {"id": "outer", "name": "Outer", "path": str(outer)},
                {"id": "inner", "name": "Inner", "path": str(inner)},
            ]
        ),
    )

    knob = show.run_show(str(inner_model))
    assert knob["library_id"] == "inner"
    assert knob["id"] == "inner/knob"

    flat = show.run_show(str(outer / "flat_model.py"))
    assert flat["library_id"] == "outer"
    assert flat["readme"] == ""


def test_list_in_root_skip_dir_skips_helpers(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    lib = tmp_path / "lib"
    (lib / "tests" / "nested").mkdir(parents=True)
    (lib / "tests" / "test_helper.py").write_text("x = 1\n", encoding="utf-8")
    (lib / "tests" / "nested" / "deep.py").write_text("y = 2\n", encoding="utf-8")
    (lib / "sub" / "tests").mkdir(parents=True)
    (lib / "sub" / "tests" / "kept.py").write_text("z = 3\n", encoding="utf-8")
    monkeypatch.setenv("SLIDERCAD_LIBRARIES_JSON", json.dumps([{"id": "lib", "name": "Lib", "path": str(lib)}]))

    assert listing.run_list(folder=lib / "tests")["items"] == []
    kept = listing.run_list(folder=lib / "sub" / "tests")["items"]
    assert [item["id"] for item in kept] == ["lib/sub/tests/kept"]


def test_list_markdown_skips_non_model_imports_shows_errors_and_groups_libraries(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_warmup_done: None
) -> None:
    marker_comp = tmp_path / "imported_comp.txt"
    marker_spec = tmp_path / "imported_spec.txt"

    lib_a = tmp_path / "lib_a"
    _write_model(
        lib_a / "components",
        "peg",
        f'"""A peg."""\n__role__ = "component"\nfrom pathlib import Path\n'
        f"Path({str(marker_comp)!r}).write_text('imported')\n"
        "from dataclasses import dataclass\n@dataclass\nclass PegParams:\n    d: float = 4.0\n"
        "def create_peg(p: PegParams):\n    return p\n",
    )
    _write_model(
        lib_a / "specs",
        "bolt",
        f'"""Bolt spec."""\n__role__ = "spec"\nfrom pathlib import Path\n'
        f"Path({str(marker_spec)!r}).write_text('imported')\n"
        "from dataclasses import dataclass\n@dataclass\nclass BoltParams:\n    d: float = 3.0\n",
    )
    _write_model(lib_a, "broken", "def create_broken(:\n")

    lib_b = tmp_path / "lib_b"
    _write_model(
        lib_b,
        "box",
        '"""Simple box."""\nfrom dataclasses import dataclass\n@dataclass\nclass BoxParams:\n    w: float = 10.0\n'
        "def create_box(p: BoxParams):\n    return p\n",
    )

    monkeypatch.setenv("SLIDERCAD_LIBRARIES_JSON", json.dumps([{"id": "a", "name": "Lib A", "path": str(lib_a)}]))

    single_md = listing.format_markdown(listing.run_list(with_links=True))
    assert not marker_comp.exists()
    assert not marker_spec.exists()
    assert single_md.startswith("## Model Catalog\n")
    assert "| [`broken`](broken/) | Error: " in single_md

    # Error pipe characters are escaped so they don't break the markdown table.
    error_md = listing.format_markdown(
        {
            "libraries": [{"id": "a", "name": "Lib A"}],
            "items": [
                {
                    "id": "a/bad",
                    "library_id": "a",
                    "kind": "model",
                    "file": "bad/bad.py",
                    "description": "",
                    "error": "bad | syntax",
                    "links": [],
                }
            ],
        }
    )
    assert "| Error: bad \\| syntax |" in error_md

    assert listing.format_markdown(listing.run_list("libraries", with_links=True)) == ""
    components_md = listing.format_markdown(listing.run_list("components", with_links=True))
    assert "Model Catalog" not in components_md
    assert "### Shared Components" in components_md
    assert not marker_comp.exists()

    monkeypatch.setenv(
        "SLIDERCAD_LIBRARIES_JSON",
        json.dumps(
            [
                {"id": "a", "name": "Lib A", "path": str(lib_a)},
                {"id": "b", "name": "Lib B", "path": str(lib_b)},
            ]
        ),
    )
    multi_md = listing.format_markdown(listing.run_list(with_links=True))
    assert "## Lib A\n\n### Model Catalog" in multi_md
    assert "## Lib B\n\n### Model Catalog" in multi_md
    assert multi_md.index("## Lib A") < multi_md.index("[`broken`]") < multi_md.index("## Lib B")
    assert multi_md.index("## Lib B") < multi_md.index("[`box`]")


def _write_dynamic_library(lib: Path) -> None:
    """A model with a dynamic max, a dynamic when that fails and a spec group that filters its presets."""
    lib.mkdir()
    (lib / "library.json").write_text(json.dumps({"id": "lib"}), encoding="utf-8")
    _write_model(
        lib / "specs",
        "pin",
        """
__role__ = "spec"
from dataclasses import dataclass
from slidercad import param

@dataclass
class PinParams:
    d: float = param()
""",
        presets={
            "preferred": "thin",
            "presets": {
                "thin": {"label": "Thin", "params": {"d": 2.0}},
                "thick": {"label": "Thick", "params": {"d": 9.0}},
            },
        },
    )
    _write_model(
        lib,
        "peg",
        """
from dataclasses import dataclass
from slidercad import group, param
from specs.pin.pin import PinParams

@dataclass
class PegParams:
    width: float = param(10.0, min=1.0, max=lambda p: p.width * 2)
    note: float = param(1.0, when=lambda p: p.missing)
    pin: PinParams = group(PinParams, preset="thin", compatible=lambda s, p: s.d < 5 or "too thick")
    auto_pin: PinParams | None = group(PinParams, preset=lambda p: "thick" if p.width > 5 else "thin", enabled=False)

def create_peg(p: PegParams):
    return p
""",
    )


def test_show_describes_dynamic_keywords(tmp_path: Path, cad_warmup_done: None) -> None:
    _write_dynamic_library(tmp_path / "lib")
    payload = show.run_show("lib/peg", extra_libraries=[tmp_path / "lib"])
    by_path = {p["path"]: p for p in payload["parameters"]}
    assert by_path["width"]["dynamic"] == ["max"]
    assert "max" not in by_path["width"]
    assert payload["links"][0]["dynamic"] == ["compatible"]
    text = show.format_text(payload)
    assert "[float, at least 1.0, step 0.5, max set by the model]" in text
    assert "shown when the model says so" in text
    assert "pin: spec " in text and "(presets filtered by the model)" in text
    assert "auto_pin: spec " in text and "(Auto: preset chosen by the model)" in text


def test_show_evaluates_a_preset_and_set_values(
    tmp_path: Path, cad_warmup_done: None, capsys: pytest.CaptureFixture[str]
) -> None:
    lib = tmp_path / "lib"
    _write_dynamic_library(lib)
    (lib / "peg" / "presets.json").write_text(
        json.dumps({"presets": {"slim": {"label": "Slim", "params": {"width": 4.0}}}}), encoding="utf-8"
    )

    def evaluated(*args: str) -> dict[str, dict[str, object]]:
        assert cli_main(["show", "lib/peg", "--library", str(lib), "--json", *args]) == 0
        return {f["path"]: f for f in json.loads(capsys.readouterr().out)["evaluated"]["fields"]}

    slim = evaluated("--preset", "slim")
    assert (slim["width"]["value"], slim["width"]["min"], slim["width"]["max"]) == (4.0, 1.0, 8.0)
    assert slim["pin"]["preset"] == "thin"
    assert slim["pin"]["incompatible"] == {"thick": "too thick"}
    assert (slim["auto_pin"]["preset"], slim["auto_pin"]["auto"]) == ("thin", True)
    assert "AttributeError" in slim["note"]["errors"]["when"]

    # --with goes on top of the preset, and picks a spec's preset by its key.
    changed = evaluated("--preset", "slim", "--with", "width=6", "--with", "pin=thick", "--with", "auto_pin=thin")
    assert changed["width"]["max"] == 12.0
    assert changed["pin"]["preset"] == "thick"
    assert (changed["auto_pin"]["preset"], changed["auto_pin"]["auto"]) == ("thin", False)

    assert cli_main(["show", "lib/peg", "--library", str(lib), "--with", "width=0.5", "--with", "pin=thick"]) == 0
    text = capsys.readouterr().out
    assert "WITH PRESET base, width=0.5, pin=thick\n  width = 0.5  [1.0 to 1.0, past its min]" in text
    assert "  pin: thick  [does not fit]\n      thick does not fit: too thick" in text
    assert "  auto_pin: Auto (thin)" in text


@pytest.mark.parametrize(
    ("args", "message"),
    [
        (["--preset", "nope"], "Unknown preset 'nope'"),
        (["--with", "width"], "PATH=VALUE"),
        (["--with", "widht=3"], "--with widht: no such parameter"),
        (["--with", "width=wide"], "--with width: expected a number"),
        (["--with", "pin=m9"], "'m9' is not one of thin, thick"),
        (["--with", "pin.d=3"], "pick a preset with --with pin=KEY"),
    ],
)
def test_show_refuses_values_the_model_does_not_take(
    tmp_path: Path, cad_warmup_done: None, capsys: pytest.CaptureFixture[str], args: list[str], message: str
) -> None:
    _write_dynamic_library(tmp_path / "lib")
    assert cli_main(["show", "lib/peg", "--library", str(tmp_path / "lib"), *args]) == 2
    assert message in capsys.readouterr().err


def test_show_evaluates_groups_components_and_fixed_conditions(tmp_path: Path, cad_warmup_done: None) -> None:
    lib = tmp_path / "lib"
    lib.mkdir()
    (lib / "library.json").write_text(json.dumps({"id": "lib"}), encoding="utf-8")
    _write_model(
        lib / "components",
        "clip",
        """
__role__ = "component"
from dataclasses import dataclass
from slidercad import param

@dataclass
class ClipParams:
    wall: float = param(2.0)
    teeth: int = param(4, max=lambda p: p.wall * 2.75)

def create_clip(p: ClipParams):
    return p
""",
        presets={"presets": {"heavy": {"label": "Heavy", "params": {"wall": 4.0}}}},
    )
    _write_model(
        lib,
        "case",
        """
from dataclasses import dataclass
from typing import Literal
from slidercad import group, param
from components.clip.clip import ClipParams

@dataclass
class LidParams:
    lip: float = param(1.0)

@dataclass
class CaseParams:
    wall: float = param(2.0)
    style: Literal["plain", "ribbed"] = param("plain")
    ribs: int = param(3, when={"style": "ribbed"})
    lid: LidParams | None = group(LidParams, enabled=False)
    clip: ClipParams = group(ClipParams, bind={"wall": "wall"})
    spare: ClipParams | None = group(ClipParams, enabled=False)

def create_case(p: CaseParams):
    return p
""",
    )

    def evaluated(*settings: str) -> dict[str, dict[str, object]]:
        payload = show.run_show("lib/case", settings=settings, extra_libraries=[lib])
        assert payload["error"] == ""
        return {f["path"]: f for f in payload["evaluated"]["fields"]}

    base = evaluated("style=plain")
    assert base["ribs"]["shown"] is False
    assert (base["lid"]["on"], "lid.lip" in base) == (False, False)
    assert base["clip.teeth"]["max"] == 5  # 5.5, rounded inwards for an int

    changed = evaluated("style=ribbed", "wall=1", "lid.lip=3", "spare=heavy")
    assert changed["ribs"]["shown"] is True
    assert (changed["lid"]["on"], changed["lid.lip"]["value"]) == (True, 3)
    assert (changed["clip.teeth"]["max"], changed["clip.teeth"]["past"]) == (2, "max")  # wall is bound
    assert changed["spare.teeth"]["max"] == 11
    assert evaluated("lid={}", "lid=null")["lid"]["on"] is False
    with pytest.raises(workspace.SetupError, match="bind= sets this from wall"):
        evaluated("clip.wall=3")


def test_check_warns_when_a_dynamic_function_fails(tmp_path: Path, cad_available: None) -> None:
    lib = tmp_path / "lib"
    _write_dynamic_library(lib)
    code, report = check.run_check([lib], no_build=True)
    peg = next(f for f in report["files"] if f["file"].endswith("peg.py"))
    warnings = [c for c in peg["checks"] if c["code"] == "dynamic-error"]
    assert [(c["severity"], c["path"], c["key"]) for c in warnings] == [("warning", "note", "base")]
    assert "[base] note when=: AttributeError" in warnings[0]["message"]
    assert code == 0


def test_show_and_check_handle_spec_groups_and_optional_fields(tmp_path: Path) -> None:
    lib = tmp_path / "lib"
    spec_dir = lib / "specs" / "screw"
    spec_dir.mkdir(parents=True)
    (spec_dir / "screw.py").write_text(
        """__role__ = "spec"
from dataclasses import dataclass
from slidercad import group, param


@dataclass
class ScrewHead:
    diameter: float = param(unit="mm")
    height: float = param(unit="mm")


@dataclass
class ScrewParams:
    major_diameter: float = param(unit="mm")
    pitch: float | None = param(None, unit="mm")
    socket: ScrewHead | None = group(ScrewHead, enabled=False)
    flat: ScrewHead | None = group(ScrewHead, enabled=False)
""",
        encoding="utf-8",
    )
    presets_path = spec_dir / "presets.json"
    presets_path.write_text(
        json.dumps(
            {
                "preferred": "m3",
                "presets": {
                    "m3": {
                        "label": "M3",
                        "params": {"major_diameter": 3.0, "socket": {"diameter": 5.5, "height": 3.0}},
                    },
                    "m4": {
                        "label": "M4",
                        "params": {
                            "major_diameter": 4.0,
                            "pitch": 0.7,
                            "socket": {"diameter": 7.0, "height": 4.0},
                            "flat": {"diameter": 8.4, "height": 2.7},
                        },
                    },
                },
            }
        ),
        encoding="utf-8",
    )

    code, report = check.run_check([spec_dir / "screw.py"], no_build=True)
    assert code == 0, report
    payload = show.run_show("lib/specs/screw", extra_libraries=[lib])
    text = show.format_text(payload)
    assert "pitch (mm)  [float, step 0.1, optional]" in text
    assert "socket.diameter (mm)  [float, step 0.1, optional group]" in text
    assert "socket.diameter = 5.5, socket.height = 3.0" in text
    assert "flat.diameter = 8.4, flat.height = 2.7" in text

    # Partial nested variant group fails check cleanly.
    presets_path.write_text(
        json.dumps(
            {
                "preferred": "m3",
                "presets": {
                    "m3": {
                        "label": "M3",
                        "params": {"major_diameter": 3.0, "flat": {"diameter": 6.7}},
                    }
                },
            }
        ),
        encoding="utf-8",
    )
    bad_code, bad_report = check.run_check([spec_dir / "screw.py"], no_build=True)
    assert bad_code == 1
    errors = [c for f in bad_report["files"] for c in f["checks"] if c["severity"] == "error"]
    assert any("flat.height" in c["message"] for c in errors), errors

    # Non-None default inside a spec fails check cleanly.
    (spec_dir / "screw.py").write_text(
        """__role__ = "spec"
from dataclasses import dataclass
from slidercad import param


@dataclass
class ScrewParams:
    major_diameter: float = param(3.0, unit="mm")
""",
        encoding="utf-8",
    )
    presets_path.write_text(
        json.dumps({"preferred": "m3", "presets": {"m3": {"label": "M3", "params": {"major_diameter": 3.0}}}}),
        encoding="utf-8",
    )
    bad_def_code, bad_def_report = check.run_check([spec_dir / "screw.py"], no_build=True)
    assert bad_def_code == 1
    assert any(
        "may only omit a default or default to None" in c["message"]
        for f in bad_def_report["files"]
        for c in f["checks"]
    )
