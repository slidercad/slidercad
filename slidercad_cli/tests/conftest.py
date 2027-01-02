from __future__ import annotations

import json
import shutil
import subprocess
import sys
import threading
from collections.abc import Callable, Iterator
from pathlib import Path
from typing import Any

REPO_ROOT = Path(__file__).resolve().parents[2]
PYTHON_PKG_DIR = REPO_ROOT / "python"
for _p in (PYTHON_PKG_DIR, REPO_ROOT):
    if str(_p) not in sys.path:
        sys.path.insert(0, str(_p))

import pytest

from slidercad_cli import preset_store, presets
from slidercad_worker import cad_warmup, library_isolation


@pytest.fixture(autouse=True)
def isolated_slidercad_env(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Iterator[None]:
    """Keep the host's SliderCAD config out of each test, and each test's libraries out of the next.

    The CLI runs once per process, so it leaves its libraries importable when it finishes.
    """
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(tmp_path / "nonexistent-config.json"))
    monkeypatch.delenv("SLIDERCAD_LIBRARIES_JSON", raising=False)
    monkeypatch.delenv("SLIDERCAD_SDK_DIR", raising=False)
    monkeypatch.delenv("SLIDERCAD_CLI_BIN", raising=False)
    monkeypatch.setattr(sys, "dont_write_bytecode", True)
    monkeypatch.setattr(sys, "path", list(sys.path))
    yield
    # Found before any is removed, as a namespace package finds its folders through its parent's.
    leaving = [n for n, m in list(sys.modules.items()) if library_isolation.module_belongs_to_roots(m, [tmp_path])]
    for name in leaving:
        del sys.modules[name]


@pytest.fixture
def cad_warmup_done(monkeypatch: pytest.MonkeyPatch) -> None:
    """Mark CAD warmup finished without importing build123d."""
    done = threading.Event()
    done.set()
    monkeypatch.setattr(cad_warmup, "_DONE", done)
    monkeypatch.setattr(cad_warmup, "_STARTED", True)


@pytest.fixture
def cad_available(cad_warmup_done: None, monkeypatch: pytest.MonkeyPatch) -> None:
    """Mark CAD warmup finished and pretend build123d is available for mocked build tests."""
    monkeypatch.setattr(cad_warmup, "HAS_BUILD123D", True)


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

def create(p: TabParams):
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

def create(p: BoxParams):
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
        self.add(
            "specs/screw", SCREW, {"preferred": "m3", "presets": {"m3": preset_entry(d=3.0), "m4": preset_entry(d=4.0)}}
        )
        self.add("components/tab", TAB, {"base": {"label": "Small"}, "presets": {"wide": preset_entry(size=9.0)}})
        self.add("box", BOX, {"base": {"label": "Standard"}, "presets": {"big": preset_entry(width=80.0)}})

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


def preset_entry(**params: Any) -> dict[str, Any]:
    return {"label": "A preset", "params": params}


@pytest.fixture
def lib(tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None) -> Library:
    library = Library(tmp_path)
    monkeypatch.setenv("SLIDERCAD_CONFIG_PATH", str(library.config))
    return library


@pytest.fixture
def open_in_app(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> Callable[..., None]:
    """Report a model as open in SliderCAD, for `--current`."""

    def report(**state: Any) -> None:
        path = tmp_path / "app-1.json"
        path.write_text(json.dumps(state), encoding="utf-8")
        monkeypatch.setenv("SLIDERCAD_OPEN_MODEL_FILE", str(path))

    return report


@pytest.fixture(scope="session")
def built_store(tmp_path_factory: pytest.TempPathFactory) -> Path:
    """The slidercad-cli launcher, which writes presets for the CLI."""
    go = shutil.which("go")
    if go is None:
        pytest.skip("writing presets for real needs Go")
    path = tmp_path_factory.mktemp("bin") / "slidercad-cli.exe"
    subprocess.run([go, "build", "-o", str(path), "./cmd/slidercad-cli"], cwd=REPO_ROOT, check=True)
    return path


@pytest.fixture
def real_store(built_store: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """Write presets as the slidercad-cli command does."""
    monkeypatch.setenv("SLIDERCAD_CLI_BIN", str(built_store))


@pytest.fixture
def store_requests(monkeypatch: pytest.MonkeyPatch) -> list[dict[str, Any]]:
    """What the CLI asks Go to write, which is not written: for tests that need no Go."""
    requests: list[dict[str, Any]] = []

    def ask(request: dict[str, Any]) -> dict[str, Any]:
        requests.append(json.loads(json.dumps(request)))
        saved = {"action": "updated", "key": request.get("key"), "scope": request.get("scope"), "path": "presets.json"}
        names = {"label": request.get("label") or "", "description": request.get("description") or ""}
        return {"ok": True, "verification_reset": True, "result": {**saved, **names, "verification_reset": False}}

    monkeypatch.setattr(preset_store, "_ask", ask)
    return requests


class Cli:
    """Runs one command in this process, with --json."""

    def __init__(self, capsys: pytest.CaptureFixture[str]) -> None:
        self.capsys = capsys

    def ok(self, *args: str) -> dict[str, Any]:
        code, out, err = self.run(*args, "--json")
        assert code == 0, out + err
        answer = json.loads(out)
        assert (answer["version"], answer["ok"]) == (1, True)
        return answer

    def refused(self, *args: str) -> dict[str, Any]:
        """A refusal with exit code 1, whose message text output has too."""
        code, out, err = self.run(*args, "--json")
        assert code == 1, out + err
        answer = json.loads(out)
        assert (answer["version"], answer["ok"]) == (1, False)
        code, out, err = self.run(*args)
        assert (code, out) == (1, "")
        assert f"error: {answer['error']}" in err
        return answer

    def misused(self, *args: str) -> str:
        """What is on stderr for invalid arguments, which exit 2 and print nothing else."""
        code, out, err = self.run(*args)
        assert (code, out) == (2, "")
        return err

    def run(self, *args: str) -> tuple[int, str, str]:
        from slidercad_cli.__main__ import main

        self.capsys.readouterr()
        try:
            code = main(args)
        except SystemExit as exc:
            code = int(exc.code or 0)
        out, err = self.capsys.readouterr()
        return code, out, err


@pytest.fixture
def cli(capsys: pytest.CaptureFixture[str]) -> Cli:
    return Cli(capsys)


def on_screen(**changes: Any) -> dict[str, Any]:
    """The values of the box's `big` preset, as the page reports them, with `changes`."""
    tab = {"size": 5.0, "screw": {"d": 3.0}}
    return {"width": 80, "style": "plain", "holes": [1, 2], "lid": None, "tab": tab, "spare": None, **changes}
