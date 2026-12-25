from __future__ import annotations

from pathlib import Path

import pytest

from slidercad_worker import errors
from slidercad_worker.state import WorkerState


def test_model_name_discovery_and_rename(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "models" / "battery_caddy").mkdir(parents=True)
    py_path = lib_dir / "models" / "battery_caddy" / "battery_caddy.py"
    py_path.write_text(
        '"""Battery caddy."""\n'
        "from dataclasses import dataclass\n\n"
        "@dataclass\n"
        "class BatteryCaddyParams:\n"
        "    slots: int = 4\n"
        "def create_battery_caddy(params: BatteryCaddyParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        models, _ = state.discover_models()
        assert models[0]["name"] == "Battery Caddy"

        # 1. Rename display name only -> writes MODEL_NAME after imports
        res1 = state.rename_model("lib/models/battery_caddy", name="RC Battery Caddy")
        assert res1["ok"] is True
        assert res1["model_id"] == "lib/models/battery_caddy"
        assert res1["name"] == "RC Battery Caddy"
        assert 'MODEL_NAME: str = "RC Battery Caddy"' in py_path.read_text(encoding="utf-8")

        # 2. Rename both file stem and display name -> moves directory + updates MODEL_NAME
        res2 = state.rename_model("lib/models/battery_caddy", name="2S RC Battery Caddy", file_stem="rc_battery_caddy")
        assert res2["ok"] is True
        assert res2["model_id"] == "lib/models/rc_battery_caddy"
        assert res2["name"] == "2S RC Battery Caddy"
        new_py = lib_dir / "models" / "rc_battery_caddy" / "rc_battery_caddy.py"
        assert new_py.exists()
        assert not py_path.exists()
        assert 'MODEL_NAME: str = "2S RC Battery Caddy"' in new_py.read_text(encoding="utf-8")
    finally:
        state._evict_project_modules()


def _write_model(path: Path, content: bytes = b"X = 1\n") -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_bytes(content)
    return path


def _model_source(stem: str = "foo") -> bytes:
    return f"def create_{stem}():\n    return None\n".encode()


def _state_for(lib_dir: Path) -> WorkerState:
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    state.discover_models()
    return state


def test_rename_refuses_to_overwrite_sibling_in_model_folder(tmp_path: Path) -> None:
    model = _write_model(tmp_path / "foo" / "foo.py", _model_source())
    helper = _write_model(tmp_path / "foo" / "bar.py", b"HELPER = 1\n")
    state = _state_for(tmp_path)
    with pytest.raises(errors.HttpError):
        state.rename_model("lib/foo", file_stem="bar")
    assert model.exists()
    assert helper.read_bytes() == b"HELPER = 1\n"


def test_rename_never_moves_the_library_root(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    _write_model(lib_dir / "lib.py", _model_source("lib"))
    _write_model(lib_dir / "presets.json", b"{}")
    state = _state_for(lib_dir)
    model_id = next(iter(state.models))
    assert state.rename_model(model_id, file_stem="zzz")["ok"] is True
    assert (lib_dir / "zzz.py").exists()
    assert (lib_dir / "zzz.presets.json").exists()
    assert not (tmp_path / "zzz").exists()


@pytest.mark.parametrize(
    ("rel_path", "stem"),
    [("foo.py", "_hidden"), ("foo.py", "setup"), ("foo/foo.py", "build"), ("foo/foo.py", "tests")],
)
def test_rename_rejects_names_discovery_skips(tmp_path: Path, rel_path: str, stem: str) -> None:
    model = _write_model(tmp_path / rel_path, _model_source())
    state = _state_for(tmp_path)
    with pytest.raises(errors.HttpError):
        state.rename_model(next(iter(state.models)), file_stem=stem)
    assert model.exists()


def test_rename_display_name_preserves_bytes_around_non_ascii(tmp_path: Path) -> None:
    head = b'\xef\xbb\xbf# a\x0cb\r\nMODEL_NAME = "Caf\xc3\xa9"\r\n'
    tail = b"def create_foo():\r\n    return None\r\n"
    model = _write_model(tmp_path / "foo.py", head + tail)
    state = _state_for(tmp_path)
    state.rename_model("lib/foo", name="New")
    assert model.read_bytes() == head.replace(b"Caf\xc3\xa9", b"New") + tail
