from __future__ import annotations

import ast
import importlib
import json
import os
import shutil
import sys
import types
from pathlib import Path

import pytest
from conftest import http_request, running_worker_server

from slidercad_worker import errors, import_diagnostics, library_isolation, model_loader, tessellate
from slidercad_worker.state import WorkerState


class _DummyWrapped:
    pass


class _DummyShape:
    def __init__(self, label: str = "") -> None:
        self.wrapped = _DummyWrapped()
        self.label = label


def test_progressive_3tier_discovery_and_canonical_ids(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "models" / "box_part").mkdir(parents=True)
    (lib_dir / "models" / "shared").mkdir(parents=True)
    (lib_dir / "utils").mkdir(parents=True)

    # Tier 3 canonical folder <name>/<name>.py -> presets.json
    (lib_dir / "models" / "box_part" / "box_part.py").write_text(
        '"""Parametric box."""\n'
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BoxPartParams:\n"
        "    w: float = 10.0\n"
        "def create_box_part(params: BoxPartParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    # Shared folder standalone scripts -> <stem>.presets.json
    (lib_dir / "models" / "shared" / "script_show.py").write_text(
        '"""Arbitrary script using show()."""\n'
        "from build123d import Box\n"
        "from ocp_vscode import show\n"
        "b = Box(1, 2, 3)\n"
        'show(b, names=["CustomBox"], colors=["#112233"])\n',
        encoding="utf-8",
    )
    (lib_dir / "models" / "shared" / "broken.py").write_text(
        "def broken(:\n",
        encoding="utf-8",
    )
    # Non-CAD script should be ignored
    (lib_dir / "models" / "shared" / "notes.py").write_text(
        "X = 42\n",
        encoding="utf-8",
    )
    # A helper whose function name trips the entrypoint heuristic opts out by declaring
    # the role. The folder it sits in has nothing to do with it.
    (lib_dir / "utils" / "helper.py").write_text(
        '__role__ = "helper"\ndef create_ignored(): pass\n',
        encoding="utf-8",
    )

    with running_worker_server(
        libraries=[{"id": "code-cad", "name": "Code CAD", "path": str(lib_dir)}],
        auth_token="tok",
    ) as (_state, token, port):
        auth = {"Authorization": f"Bearer {token}"}
        status, _, raw = http_request(port, "GET", "/models", headers=auth)
        assert status == 200
        models = json.loads(raw)["models"]
        by_id = {m["id"]: m for m in models}

        # local_id is the path below the library root; no directory name is stripped
        assert set(by_id.keys()) == {
            "code-cad/models/box_part",
            "code-cad/models/shared/script_show",
            "code-cad/models/shared/broken",
        }
        assert by_id["code-cad/models/box_part"]["parametric"] is True
        assert by_id["code-cad/models/box_part"]["role"] == "model"
        assert Path(by_id["code-cad/models/box_part"]["presets_path"]).name == "presets.json"

        assert by_id["code-cad/models/shared/script_show"]["parametric"] is False
        assert Path(by_id["code-cad/models/shared/script_show"]["presets_path"]).name == "script_show.presets.json"

        # A file that has never parsed reports no interface at all, only the error
        broken = by_id["code-cad/models/shared/broken"]
        assert "parametric" not in broken
        assert "SyntaxError" in broken["parse_error"]

        # Tier 1 script schema returns empty fields without executing the script
        status, _, raw = http_request(
            port, "GET", "/models/code-cad%2Fmodels%2Fshared%2Fscript_show/schema", headers=auth
        )
        assert status == 200
        schema = json.loads(raw)
        assert schema["fields"] == []
        assert schema["defaults"] == {}
        assert schema["model"]["parametric"] is False

        # Error model returns 422 on schema and render
        status, _, raw = http_request(port, "GET", "/models/code-cad%2Fmodels%2Fshared%2Fbroken/schema", headers=auth)
        assert status == 422
        assert "SyntaxError" in json.loads(raw)["error"]

        status, _, raw = http_request(
            port,
            "POST",
            "/models/code-cad%2Fmodels%2Fshared%2Fbroken/render",
            headers=auth,
            body={"params": {}},
        )
        assert status == 422


def test_models_routes_return_libraries_and_pick_up_manifest_edits(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    lib_dir.mkdir()
    (lib_dir / "part.py").write_text("def create_part(): return None\n", encoding="utf-8")
    manifest = lib_dir / "library.json"
    manifest.write_text(json.dumps({"id": "first", "source": "github.com/acme/first"}), encoding="utf-8")
    config = [{"id": "lib", "name": "Lib", "path": str(lib_dir)}]

    with running_worker_server(libraries=config, auth_token="tok") as (_state, token, port):
        auth = {"Authorization": f"Bearer {token}"}

        def fetch(method: str, path: str) -> dict:
            body = {"libraries": config} if path == "/configure" else None
            status, _, raw = http_request(port, method, path, headers=auth, body=body)
            assert status == 200
            return json.loads(raw)

        for method, path in (("POST", "/configure"), ("POST", "/reload"), ("GET", "/models")):
            payload = fetch(method, path)
            assert payload["libraries"]["lib"]["manifest_id"] == "first", path

        # An external edit shows on the next plain refresh, with no /reload in between
        manifest.write_text(json.dumps({"id": "second", "source": "github.com/acme/second"}), encoding="utf-8")
        info = fetch("GET", "/models")["libraries"]["lib"]
        assert info["manifest_id"] == "second"
        assert info["source"] == "github.com/acme/second"


def test_tier1_script_show_capture_and_toplevel_fallback(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None
) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "models").mkdir(parents=True)

    (lib_dir / "models" / "via_show.py").write_text(
        "from build123d import Box\n"
        "from ocp_vscode import show\n"
        "part_a = Box(2, 2, 2)\n"
        'show(part_a, names=["CapturedBox"], colors=["#abcdef"])\n',
        encoding="utf-8",
    )
    (lib_dir / "models" / "via_var.py").write_text(
        "from build123d import Box\nresult = Box(4, 5, 6)\n",
        encoding="utf-8",
    )

    # Provide lightweight fake build123d module so Tier 1 capture/fallback runs cleanly even without OCCT installed
    fake_b3d = types.ModuleType("build123d")
    fake_b3d.Box = lambda *a, **kw: _DummyShape("Box")  # type: ignore[attr-defined]
    monkeypatch.setitem(sys.modules, "build123d", fake_b3d)

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    state.discover_models()

    _, res_show, _, _ = state.build_shape("lib/models/via_show", {})
    parts_show = tessellate.collect_named_parts(res_show, "via_show")
    assert len(parts_show) == 1
    assert parts_show[0][0] == "CapturedBox"
    assert parts_show[0][2] == "#abcdef"

    _, res_var, _, _ = state.build_shape("lib/models/via_var", {})
    parts_var = tessellate.collect_named_parts(res_var, "via_var")
    assert len(parts_var) == 1
    assert parts_var[0][0] == "Box"


def test_ast_discovery_cache_hits_and_invalidates(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "models").mkdir(parents=True)
    p1 = lib_dir / "models" / "part_one.py"
    p1.write_text("def create_part_one(): return None\n", encoding="utf-8")

    parse_calls = {"count": 0}
    real_parse = ast.parse

    def counting_parse(*args, **kwargs):
        parse_calls["count"] += 1
        return real_parse(*args, **kwargs)

    monkeypatch.setattr(ast, "parse", counting_parse)

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    # WorkerState.__init__ calls configure -> discover_models once
    assert parse_calls["count"] == 1

    # Second discover without changes hits (mtime_ns, size) cache
    state.discover_models()
    assert parse_calls["count"] == 1

    # Modify file content & bump mtime -> invalidates cache for changed file
    p1.write_text("def create_part_one():\n    return 1\n", encoding="utf-8")
    st = p1.stat()
    os.utime(p1, ns=(st.st_atime_ns, st.st_mtime_ns + 1_000_000))
    state.discover_models()
    assert parse_calls["count"] == 2

    # Delete file -> pruned from _ast_cache
    p1.unlink()
    state.discover_models()
    assert str(p1) not in state._ast_cache


def test_render_cache_byte_cap_and_deterministic_cache_tag(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None
) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "models").mkdir(parents=True)
    p1 = lib_dir / "models" / "cube.py"
    p1.write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class CubeParams:\n"
        "    size: float = 10.0\n"
        "def create_cube(params: CubeParams):\n"
        "    return params.size\n",
        encoding="utf-8",
    )

    # Keep a small byte cap to verify LRU byte eviction deterministically
    monkeypatch.setattr("slidercad_worker.state.MAX_RENDER_CACHE_BYTES", 15000)

    seen_prefixes: list[str] = []

    def fake_tessellate(result, model_name, cache_prefix=""):
        seen_prefixes.append(cache_prefix)
        payload_buf = "A" * 5000
        shapes = {
            "version": 3,
            "name": model_name,
            "id": f"/{model_name}",
            "loc": [[0.0, 0.0, 0.0], [0.0, 0.0, 0.0, 1.0]],
            "bb": {"xmin": 0.0, "xmax": 1.0, "ymin": 0.0, "ymax": 1.0, "zmin": 0.0, "zmax": 1.0},
            "parts": [{"shape": {"vertices": {"dtype": "float32", "codec": "b64", "buffer": payload_buf}}}],
        }
        bbox = {
            "xmin": 0.0,
            "xmax": 1.0,
            "ymin": 0.0,
            "ymax": 1.0,
            "zmin": 0.0,
            "zmax": 1.0,
            "dx": 1.0,
            "dy": 1.0,
            "dz": 1.0,
        }
        return shapes, bbox, []

    monkeypatch.setattr(tessellate, "tessellate_result", fake_tessellate)

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])

    # Verify deterministic cache_prefix after clearing cache (not dependent on monotonic_ns)
    r1 = state.render("lib/models/cube", {"size": 10.0})
    assert r1["cached"] is False
    r1_cached = state.render("lib/models/cube", {"size": 10.0})
    assert r1_cached["cached"] is True

    state._render_cache.clear()
    state.render("lib/models/cube", {"size": 10.0})
    assert len(seen_prefixes) == 2
    assert seen_prefixes[0] == seen_prefixes[1]
    assert seen_prefixes[0].startswith("lib/models/cube:")

    # Adding 2 more entries (~9.3 KiB each -> > 15 KiB cap) evicts older entries
    state.render("lib/models/cube", {"size": 20.0})
    state.render("lib/models/cube", {"size": 30.0})
    assert state._render_cache.bytes <= 15000
    assert len(state._render_cache) == 1
    assert ("lib/models/cube", json.dumps({"size": 30.0}, sort_keys=True), False) in state._render_cache

    state.reload_project()
    assert state._render_cache.bytes == 0
    assert len(state._render_cache) == 0


def test_tier1_show_list_flattening_and_pos_exclusion(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None
) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "models").mkdir(parents=True)

    (lib_dir / "models" / "show_list.py").write_text(
        "from build123d import Box\n"
        "from ocp_vscode import show\n"
        "a = Box(1, 1, 1)\n"
        "b = Box(2, 2, 2)\n"
        "c = Box(3, 3, 3)\n"
        "show([a, b])\n"
        "show(c)\n",
        encoding="utf-8",
    )
    (lib_dir / "models" / "with_pos.py").write_text(
        "from build123d import Box, Pos\nmy_part = Box(1, 2, 3)\nmy_pos = Pos(10, 0, 0)\n",
        encoding="utf-8",
    )
    # Non-CAD script using plt.show() must NOT be discovered as a CAD model
    (lib_dir / "models" / "plot_helper.py").write_text(
        "import matplotlib.pyplot as plt\nplt.plot([1, 2], [3, 4])\nplt.show()\n",
        encoding="utf-8",
    )

    class _FakeShape:
        def __init__(self, label: str = "") -> None:
            self.wrapped = _DummyWrapped()
            self.label = label

    class _FakePos:
        def __init__(self, *args: float) -> None:
            self.wrapped = _DummyWrapped()
            self.coords = args

    fake_b3d = types.ModuleType("build123d")
    fake_b3d.Shape = _FakeShape  # type: ignore[attr-defined]
    fake_b3d.BuildPart = type("BuildPart", (), {})  # type: ignore[attr-defined]
    fake_b3d.BuildSketch = type("BuildSketch", (), {})  # type: ignore[attr-defined]
    fake_b3d.BuildLine = type("BuildLine", (), {})  # type: ignore[attr-defined]
    fake_b3d.Box = lambda *a, **kw: _FakeShape("Box")  # type: ignore[attr-defined]
    fake_b3d.Pos = _FakePos  # type: ignore[attr-defined]

    monkeypatch.setitem(sys.modules, "build123d", fake_b3d)

    assert model_loader._is_script_shape(_FakePos(1, 2, 3)) is False
    assert model_loader._is_script_shape(_FakeShape("Box")) is True

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    models, _ = state.discover_models()
    by_id = {m["id"]: m for m in models}
    assert "lib/models/plot_helper" not in by_id
    assert set(by_id.keys()) == {"lib/models/show_list", "lib/models/with_pos"}

    _, res_list, _, _ = state.build_shape("lib/models/show_list", {})
    parts = tessellate.collect_named_parts(res_list, "show_list")
    assert len(parts) == 3
    assert all(isinstance(shp, _FakeShape) for _, shp, _, _, _ in parts)

    # Nested list passed directly to collect_named_parts also flattens cleanly
    nested_parts = tessellate.collect_named_parts([[_FakeShape("A"), _FakeShape("B")], _FakeShape("C")], "nested")
    assert [p[0] for p in nested_parts] == ["A", "B", "C"]
    assert all(isinstance(p[1], _FakeShape) for p in nested_parts)

    _, res_pos, _, _ = state.build_shape("lib/models/with_pos", {})
    assert isinstance(res_pos, _FakeShape)


def test_component_discovery_and_schema_linking(tmp_path: Path, cad_warmup_done: None) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "components" / "pull_tab").mkdir(parents=True)
    (lib_dir / "components" / "hardware" / "knob").mkdir(parents=True)
    (lib_dir / "models" / "can_lid").mkdir(parents=True)
    (lib_dir / "models" / "spacer").mkdir(parents=True)

    (lib_dir / "components" / "__init__.py").write_text("", encoding="utf-8")
    (lib_dir / "components" / "helper.py").write_text("VALUE = 42\n", encoding="utf-8")

    (lib_dir / "components" / "pull_tab" / "__init__.py").write_text(
        "from .pull_tab import PullTabParams, create_pull_tab\n",
        encoding="utf-8",
    )
    (lib_dir / "components" / "pull_tab" / "pull_tab.py").write_text(
        '__role__ = "component"\n'
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class PullTabParams:\n"
        "    length: float = param(6.0, unit='mm')\n"
        "    width: float = param(16.0, unit='mm')\n"
        "def create_pull_tab(params: PullTabParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    (lib_dir / "components" / "hardware" / "knob" / "knob.py").write_text(
        '__role__ = "component"\n'
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class KnobParams:\n"
        "    diameter: float = param(20.0, unit='mm')\n"
        "def create_knob(params: KnobParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    (lib_dir / "gridfinity").mkdir(parents=True)
    (lib_dir / "gridfinity" / "clip.py").write_text(
        '__role__ = "component"\n'
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class ClipParams:\n"
        "    tab: float = param(2.0, unit='mm')\n"
        "def create_clip(params: ClipParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    (lib_dir / "gridfinity" / "bin.py").write_text(
        "from __future__ import annotations\n"
        "from dataclasses import dataclass\n"
        "from gridfinity.clip import ClipParams\n"
        "from slidercad import group, param\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    units: int = param(2)\n"
        "    clip: ClipParams | None = group(ClipParams)\n"
        "def create_bin(params: BinParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    (lib_dir / "models" / "spacer" / "spacer.py").write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class SpacerParams:\n"
        "    thickness: float = param(3.0, unit='mm')\n"
        "def create_spacer(params: SpacerParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    (lib_dir / "models" / "can_lid" / "can_lid.py").write_text(
        "from __future__ import annotations\n"
        "from dataclasses import dataclass\n"
        "from components.pull_tab import PullTabParams\n"
        "from models.spacer.spacer import SpacerParams\n"
        "from slidercad import group, param\n"
        "@dataclass\n"
        "class CoreParams:\n"
        "    diameter: float = param(54.0, unit='mm')\n"
        "@dataclass\n"
        "class CanLidParams:\n"
        "    core: CoreParams = group(CoreParams)\n"
        "    pull_tab: PullTabParams | None = group(PullTabParams)\n"
        "    spacer: SpacerParams | None = group(SpacerParams, enabled=False)\n"
        "def create_can_lid(params: CanLidParams):\n"
        "    return params\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        models, _ = state.discover_models()
        by_id = {m["id"]: m for m in models}

        # Non-CAD helper in components/ is still ignored; parametric components are discovered
        assert "lib/components/helper" not in by_id
        assert set(by_id.keys()) == {
            "lib/models/can_lid",
            "lib/models/spacer",
            "lib/components/pull_tab",
            "lib/components/hardware/knob",
            "lib/gridfinity/bin",
            "lib/gridfinity/clip",
        }

        # Role is declared in source, not derived from the directory
        assert by_id["lib/models/can_lid"]["role"] == "model"
        assert by_id["lib/components/pull_tab"]["role"] == "component"
        assert by_id["lib/components/pull_tab"]["folders"] == ["components"]
        assert (
            by_id["lib/components/pull_tab"]["presets_path"]
            .replace(os.sep, "/")
            .endswith("components/pull_tab/presets.json")
        )
        assert by_id["lib/components/hardware/knob"]["role"] == "component"
        assert by_id["lib/components/hardware/knob"]["folders"] == ["components", "hardware"]

        # A component co-located with its model needs no special directory
        assert by_id["lib/gridfinity/clip"]["role"] == "component"
        assert by_id["lib/gridfinity/clip"]["folders"] == ["gridfinity"]

        # Components sort last within their own folder, never hoisted out of it
        assert [(m["local_id"], m["role"]) for m in models] == [
            ("components/pull_tab", "component"),
            ("components/hardware/knob", "component"),
            ("gridfinity/bin", "model"),
            ("gridfinity/clip", "component"),
            ("models/can_lid", "model"),
            ("models/spacer", "model"),
        ]

        # Parent model schema automatically links both component and imported-model groups
        schema = state.get_schema("lib/models/can_lid")
        fields_by_name = {f["name"]: f for f in schema["fields"]}

        assert "component_id" not in fields_by_name["core"]

        pt_field = fields_by_name["pull_tab"]
        assert pt_field["type"] == "group"
        assert pt_field["nullable"] is True
        assert pt_field["component_id"] == "lib/components/pull_tab"
        assert pt_field["component_name"] == "Pull Tab"
        assert pt_field["default"] == {"length": 6.0, "width": 16.0}
        assert pt_field["group_defaults"] == {"length": 6.0, "width": 16.0}
        assert schema["defaults"]["pull_tab"] == {"length": 6.0, "width": 16.0}

        sp_field = fields_by_name["spacer"]
        assert sp_field["type"] == "group"
        assert sp_field["nullable"] is True
        assert sp_field["component_id"] == "lib/models/spacer"
        assert sp_field["component_name"] == "Spacer"
        assert sp_field["default"] is None
        assert sp_field["group_defaults"] == {"thickness": 3.0}
        assert schema["defaults"]["spacer"] is None

        # Update-defaults supports group() toggles and overrides on linked component groups
        plan = state.update_defaults(
            "lib/models/can_lid", {"pull_tab": None, "spacer": {"thickness": 5.0}}, dry_run=True
        )
        assert plan["unsupported"] == []
        changes_by_path = {c["path"]: c for c in plan["changes"]}
        assert changes_by_path["pull_tab"]["new_literal"] == "enabled=False"
        assert changes_by_path["spacer"]["new_literal"] == "enabled=True"
        assert changes_by_path["spacer.thickness"]["new_literal"] == "5.0"
    finally:
        state._evict_project_modules()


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


def test_get_schema_prefers_module_docstring_over_function_docstring(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    model_dir = lib_dir / "models" / "box"
    model_dir.mkdir(parents=True)
    (model_dir / "box.py").write_text(
        '"""Storage box for small hardware."""\n\n'
        "from dataclasses import dataclass\n\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    width: float = 40.0\n\n"
        "def create_box(params: BoxParams):\n"
        '    """Decoupled generator function returning CAD geometry."""\n'
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        schema = state.get_schema("lib/models/box")
        assert schema["description"] == "Storage box for small hardware."
    finally:
        state._evict_project_modules()


PARAMETRIC_SRC = (
    '"""Gridfinity bin."""\n'
    "from build123d import Box\n"
    "from dataclasses import dataclass\n"
    "@dataclass\n"
    "class BinParams:\n"
    "    units: int = 2\n"
    "def create_bin(params: BinParams):\n"
    "    return None\n"
)


def _write(path: Path, source: str) -> Path:
    path.parent.mkdir(parents=True, exist_ok=True)
    path.write_text(source, encoding="utf-8")
    # Discovery caches on (mtime_ns, size); bump mtime so rewrites are seen
    # even when a test runs faster than the filesystem's timestamp resolution.
    os.utime(path, ns=(0, _write.clock))
    _write.clock += 10_000_000
    return path


_write.clock = 1_000_000_000_000_000_000


def test_interface_is_sticky_across_transient_parse_failures(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    bin_py = _write(lib_dir / "gridfinity" / "bin.py", PARAMETRIC_SRC)
    _write(lib_dir / "gridfinity" / "never.py", "def never(:\n")

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        models, _ = state.discover_models()
        by_id = {m["id"]: m for m in models}
        assert by_id["lib/gridfinity/bin"]["parametric"] is True
        assert by_id["lib/gridfinity/bin"]["params_class"] == "BinParams"

        # A file that has never parsed has no interface to report at all
        never = by_id["lib/gridfinity/never"]
        assert "parametric" not in never
        assert "SyntaxError" in never["parse_error"]

        # Break the established model the way a keystroke would
        _write(bin_py, PARAMETRIC_SRC.replace("def create_bin(params: BinParams):", "def create_bin(params:"))
        models, _ = state.discover_models()
        by_id = {m["id"]: m for m in models}
        broken = by_id["lib/gridfinity/bin"]
        assert broken["parametric"] is True, "interface must survive a transient parse failure"
        assert broken["params_class"] == "BinParams"
        assert broken["description"] == "Gridfinity bin."
        assert "SyntaxError" in broken["parse_error"]

        # ...and clears cleanly once the file parses again
        _write(bin_py, PARAMETRIC_SRC)
        models, _ = state.discover_models()
        by_id = {m["id"]: m for m in models}
        assert by_id["lib/gridfinity/bin"]["parse_error"] == ""
        assert by_id["lib/gridfinity/bin"]["parametric"] is True
    finally:
        state._evict_project_modules()


def test_role_declaration(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "rc" / "chassis.py", PARAMETRIC_SRC)
    _write(lib_dir / "rc" / "mount.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    _write(lib_dir / "rc" / "typo.py", '__role__ = "Component"\n' + PARAMETRIC_SRC)
    _write(lib_dir / "flat.py", PARAMETRIC_SRC)
    # A helper beside the models it serves opts out with the role, at any depth.
    _write(lib_dir / "rc" / "utils" / "geometry.py", '__role__ = "helper"\n' + PARAMETRIC_SRC)
    # Without that declaration a folder called utils/ confers nothing: this one is a model.
    _write(lib_dir / "rc" / "utils" / "undeclared.py", PARAMETRIC_SRC)

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        models, _ = state.discover_models()
        by_id = {m["id"]: m for m in models}

        assert "lib/rc/utils/geometry" not in by_id, "a declared helper is skipped at any depth"
        assert "lib/rc/utils/undeclared" in by_id, "no directory name may exclude a model"

        assert by_id["lib/rc/chassis"]["role"] == "model"
        assert by_id["lib/rc/mount"]["role"] == "component"

        # An unknown __role__ warns and falls back rather than losing the model
        assert by_id["lib/rc/typo"]["role"] == "model"
        assert "unknown __role__" in capsys.readouterr().err
    finally:
        state._evict_project_modules()


def test_role_change_does_not_change_model_id(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    clip = _write(lib_dir / "gridfinity" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        models, _ = state.discover_models()
        assert [(m["id"], m["role"]) for m in models] == [("lib/gridfinity/clip", "component")]

        # Promoting a component to a standalone model is an edit, not a file move
        _write(clip, PARAMETRIC_SRC)
        models, _ = state.discover_models()
        assert [(m["id"], m["role"]) for m in models] == [("lib/gridfinity/clip", "model")]
    finally:
        state._evict_project_modules()


def test_library_roots_never_shadow_the_standard_library(tmp_path: Path) -> None:
    """A root-level package whose name collides with a real module must lose, not win.

    A library root is a folder the user organises freely, so a part called `platform` or
    `socket` is a plausible name. Ahead of sys.path such a package shadows the real module for
    the whole worker process, including imports build123d makes later; behind it the real one
    wins and the collision costs only that name. Asserting an `import platform` would prove
    nothing, since sys.modules already holds it -- the ordering itself is the contract.
    """
    import importlib.util

    lib_dir = tmp_path / "lib"
    # A regular package (it has __init__.py) named exactly like a standard library module.
    _write(lib_dir / "platform" / "__init__.py", "from .platform import MODEL_NAME\n")
    _write(lib_dir / "platform" / "platform.py", 'MODEL_NAME = "Platform Bracket"\n' + PARAMETRIC_SRC)
    _write(lib_dir / "utils" / "helpers.py", "VALUE = 7\n")
    _write(lib_dir / "bracket.py", PARAMETRIC_SRC)

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        state.discover_models()
        state.libraries.activate("lib")

        assert str(lib_dir) in sys.path, "the library root must be importable"

        # The root must sit behind whatever entry carries the standard library.
        stdlib_dir = Path(os.__file__).resolve().parent
        stdlib_positions = [i for i, entry in enumerate(sys.path) if entry and Path(entry).resolve() == stdlib_dir]
        assert stdlib_positions, "expected the standard library directory on sys.path"
        assert sys.path.index(str(lib_dir)) > min(stdlib_positions)

        # Resolving the colliding name from scratch must reach the real module, not the library.
        saved = sys.modules.pop("platform", None)
        try:
            spec = importlib.util.find_spec("platform")
            assert spec is not None
            assert str(lib_dir) not in (spec.origin or "")
        finally:
            if saved is not None:
                sys.modules["platform"] = saved

        # The library's own helpers stay reachable from the appended root.
        helpers = importlib.import_module("utils.helpers")
        assert helpers.VALUE == 7

        # Re-activating the same library must not promote the root ahead of the stdlib.
        before = sys.path.index(str(lib_dir))
        state.libraries.activate("lib")
        assert sys.path.index(str(lib_dir)) == before
    finally:
        sys.modules.pop("utils.helpers", None)
        sys.modules.pop("utils", None)
        state._evict_project_modules()


def test_switching_libraries_takes_nested_namespace_packages_along(tmp_path: Path) -> None:
    """`specs/pin/` has no __init__.py, so `specs.pin` finds its folder through `specs`.

    Removing `specs` first used to hide where `specs.pin` came from, leaving it behind for the
    next library to import by mistake.
    """
    _write(tmp_path / "a" / "specs" / "pin" / "pin.py", "VALUE = 'a'\n")
    _write(tmp_path / "b" / "other.py", "VALUE = 'b'\n")
    state = WorkerState(
        [
            {"id": "a", "name": "A", "path": str(tmp_path / "a")},
            {"id": "b", "name": "B", "path": str(tmp_path / "b")},
        ]
    )
    try:
        state.libraries.activate("a")
        assert importlib.import_module("specs.pin.pin").VALUE == "a"
        state.libraries.activate("b")
        assert [name for name in sys.modules if name.split(".")[0] == "specs"] == []
        state.libraries.activate("a")
        assert sys.modules["specs.pin.pin"].VALUE == "a"
    finally:
        state._evict_project_modules()


def test_helper_role_and_nested_cad_usage_are_not_models(tmp_path: Path, capsys: pytest.CaptureFixture[str]) -> None:
    """Support code stays out of discovery without needing a reserved folder name."""
    lib_dir = tmp_path / "lib"

    # A helper whose build123d imports and show() call all sit inside functions, like
    # utils/runner.py. Importing it builds nothing, so it is not a Tier 1 script.
    _write(
        lib_dir / "exporting" / "runner.py",
        '"""Export helpers for build123d models."""\n'
        "def run_model(part, stem):\n"
        "    from build123d import export_stl\n"
        "    export_stl(part, stem)\n"
        "def preview(part):\n"
        "    from ocp_viewer import show\n"
        "    show(part)\n",
    )

    # A helper with a top-level entrypoint name has no static tell, so it declares the role.
    _write(lib_dir / "exporting" / "naming.py", '__role__ = "helper"\ndef build(stem):\n    return stem\n')

    # A real Tier 1 script does its work on import, and is still found.
    _write(lib_dir / "showcase.py", "from build123d import Box\nshow(Box(1, 1, 1))\n")
    _write(lib_dir / "bin.py", PARAMETRIC_SRC)

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        models, _ = state.discover_models()
        by_id = {m["id"]: m for m in models}

        assert "lib/exporting/runner" not in by_id, "nested build123d use must not look like a script"
        assert "lib/exporting/naming" not in by_id, '__role__ = "helper" must opt out of discovery'
        assert by_id["lib/showcase"]["parametric"] is False
        assert by_id["lib/bin"]["parametric"] is True

        # Opting out is silent: a helper is not a mistake, unlike a misspelled role.
        assert "unknown __role__" not in capsys.readouterr().err
    finally:
        state._evict_project_modules()


def test_disabled_by_default_spec_schema_populates_group_defaults_and_preset(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    _write(
        lib_dir / "specs" / "magnet.py",
        '__role__ = "spec"\n'
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class MagnetParams:\n"
        "    diameter: float = param(unit='mm')\n"
        "    thickness: float = param(unit='mm')\n",
    )
    _write(
        lib_dir / "specs" / "magnet.presets.json",
        json.dumps(
            {
                "presets": {
                    "d6x2": {"label": "6x2", "params": {"diameter": 6, "thickness": 2}},
                    "d8x3": {"label": "8x3", "params": {"diameter": 8, "thickness": 3}},
                }
            }
        ),
    )
    _write(
        lib_dir / "models" / "box.py",
        "from __future__ import annotations\n"
        "from dataclasses import dataclass\n"
        "from slidercad import group\n"
        "from specs.magnet import MagnetParams\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    magnet: MagnetParams | None = group(MagnetParams, preset='d6x2', enabled=False)\n"
        "def create_box(params: BoxParams):\n"
        "    return params\n",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        schema = state.get_schema("lib/models/box")
        magnet = next(f for f in schema["fields"] if f["name"] == "magnet")
        assert magnet["default"] is None
        assert magnet["component_preset"] == "d6x2"
        assert magnet["group_defaults"] == {"diameter": 6.0, "thickness": 2}
        assert "pinned_params" not in magnet
    finally:
        state._evict_project_modules()


def test_missing_module_hint_points_at_where_the_module_went(tmp_path: Path) -> None:
    """A broken library import should name its own fix, not just its failure."""
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "gridfinity" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    _write(lib_dir / "utils" / "params.py", "def param(x):\n    return x\n")
    _write(lib_dir / "bin.py", PARAMETRIC_SRC)
    roots = [lib_dir]

    # What still resolves is left alone, including the discovery-skipped utils package.
    assert library_isolation.module_resolves_under_roots("gridfinity.clip", roots)
    assert library_isolation.module_resolves_under_roots("utils.params", roots)
    assert import_diagnostics._missing_module_hint("gridfinity.clip", roots) == ""
    assert import_diagnostics._missing_module_hint("utils.params", roots) == ""

    # The component moved out of components/, so the old import names the new location.
    hint = import_diagnostics._missing_module_hint("components.clip", roots)
    assert "'gridfinity.clip'" in hint, hint
    assert "update the import" in hint

    # An external package is not the library's problem and gets no hint.
    assert import_diagnostics._missing_module_hint("numpy.linalg", roots) == ""

    # Two candidates are reported rather than guessed between.
    _write(lib_dir / "rack" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    ambiguous = import_diagnostics._missing_module_hint("components.clip", roots)
    assert "'gridfinity.clip'" in ambiguous and "'rack.clip'" in ambiguous, ambiguous
    assert "right one" in ambiguous


def test_missing_module_hint_skips_unimportable_folder_names(tmp_path: Path) -> None:
    """A folder no import statement could name is never suggested as a fix."""
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "my parts" / "clip.py", PARAMETRIC_SRC)
    _write(lib_dir / "spare-parts" / "clip.py", PARAMETRIC_SRC)

    assert import_diagnostics._find_module_candidates("components.clip", [lib_dir]) == []
    assert import_diagnostics._missing_module_hint("components.clip", [lib_dir]) == ""


def test_model_load_reports_where_a_moved_import_went(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "gridfinity" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    # The model still imports the component from its old home, before anything else.
    _write(
        lib_dir / "bin.py",
        "from components.clip import ClipParams\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    units: int = 2\n"
        "def create_bin(params: BinParams):\n"
        "    return None\n",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        state.discover_models()
        with pytest.raises(ModuleNotFoundError) as excinfo:
            state.load_model_module("lib/bin")
        message = str(excinfo.value)
        assert "components.clip" in message
        assert "'gridfinity.clip'" in message, message
        # The original failure is preserved as the cause, so the traceback still points at the file.
        assert isinstance(excinfo.value.__cause__, ModuleNotFoundError)
    finally:
        state._evict_project_modules()


def test_cross_library_component_linking(tmp_path: Path, cad_warmup_done: None) -> None:
    shared_dir = tmp_path / "shared"
    user_dir = tmp_path / "user"
    (shared_dir / "components" / "pull_tab").mkdir(parents=True)
    (user_dir / "models" / "my_lid").mkdir(parents=True)

    (shared_dir / "components" / "__init__.py").write_text("", encoding="utf-8")
    (shared_dir / "components" / "pull_tab" / "__init__.py").write_text(
        "from .pull_tab import PullTabParams, create_pull_tab\n",
        encoding="utf-8",
    )
    (shared_dir / "components" / "pull_tab" / "pull_tab.py").write_text(
        "from __future__ import annotations\n"
        '__role__ = "component"\n'
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class PullTabParams:\n"
        "    length: float = param(6.0, unit='mm')\n"
        "    width: float = param(16.0, unit='mm')\n"
        "def create_pull_tab(params: PullTabParams):\n"
        "    return params\n",
        encoding="utf-8",
    )
    (user_dir / "models" / "my_lid" / "my_lid.py").write_text(
        "from __future__ import annotations\n"
        "from dataclasses import dataclass\n"
        "import sys\n"
        "from pathlib import Path\n"
        "from slidercad import group, param\n"
        "_shared = Path(__file__).resolve().parents[3] / 'shared'\n"
        "if str(_shared) not in sys.path:\n"
        "    sys.path.append(str(_shared))\n"
        "from components.pull_tab import PullTabParams\n"
        "@dataclass\n"
        "class MyLidParams:\n"
        "    diameter: float = param(54.0, unit='mm')\n"
        "    pull_tab: PullTabParams | None = group(PullTabParams)\n"
        "def create_my_lid(params: MyLidParams):\n"
        "    return params\n",
        encoding="utf-8",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "shared", "name": "Shared", "path": str(shared_dir)},
            {"id": "user", "name": "User", "path": str(user_dir)},
        ]
    )
    try:
        state.discover_models()

        schema = state.get_schema("user/models/my_lid")
        fields_by_name = {f["name"]: f for f in schema["fields"]}
        pt_field = fields_by_name["pull_tab"]
        assert pt_field["type"] == "group"
        assert pt_field["component_id"] == "shared/components/pull_tab"
        assert pt_field["component_name"] == "Pull Tab"
        assert pt_field["group_defaults"] == {"length": 6.0, "width": 16.0}

        # Switching to the referenced component (as Go's loadComponentBundles does) and back keeps the link intact.
        comp_schema = state.get_schema("shared/components/pull_tab")
        assert comp_schema["model"]["id"] == "shared/components/pull_tab"
        schema_again = state.get_schema("user/models/my_lid")
        pt_again = {f["name"]: f for f in schema_again["fields"]}["pull_tab"]
        assert pt_again["component_id"] == "shared/components/pull_tab"
        assert {c["name"]: c["type"] for c in pt_again["children"]} == {
            "length": "float",
            "width": "float",
        }

        # When two libraries expose the same resolved file, _build_component_path_index prefers `library_id`.
        shared_comp_path = (shared_dir / "components" / "pull_tab" / "pull_tab.py").resolve()
        dup_id = "user/dup_pull_tab"
        state.models[dup_id] = {
            "id": dup_id,
            "library_id": "user",
            "name": "Pull Tab (User)",
            "path": str(shared_comp_path),
            "parametric": True,
        }
        assert state._build_component_path_index("user")[shared_comp_path]["library_id"] == "user"
        assert state._build_component_path_index("shared")[shared_comp_path]["library_id"] == "shared"
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_stale_pycache_namespace_package_diagnostic_and_recovery(tmp_path: Path, cad_warmup_done: None) -> None:
    shared_dir = tmp_path / "shared"
    user_dir = tmp_path / "user"

    # Real component lives in sibling `shared` library
    _write(shared_dir / "components" / "__init__.py", "")
    _write(shared_dir / "components" / "clip" / "__init__.py", "from .clip import ClipParams\n")
    _write(
        shared_dir / "components" / "clip" / "clip.py",
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class ClipParams:\n"
        "    width: float = 10.0\n"
        "def create_clip(params: ClipParams):\n"
        "    return params\n",
    )

    # Stale __pycache__-only directory left behind in `user` library after git deleted sources
    stale_dir = user_dir / "components" / "clip"
    (stale_dir / "__pycache__").mkdir(parents=True)
    (stale_dir / "__pycache__" / "clip.cpython-314.pyc").write_bytes(b"stale")

    _write(
        user_dir / "bin.py",
        "from pathlib import Path\n"
        "import sys\n"
        "try:\n"
        "    from components.clip import ClipParams\n"
        "except ImportError:\n"
        "    _shared = Path(__file__).resolve().parents[1] / 'shared'\n"
        "    if _shared.is_dir() and str(_shared) not in sys.path:\n"
        "        sys.path.append(str(_shared))\n"
        "    from components.clip import ClipParams\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    width: float = 20.0\n"
        "def create_bin(params: BinParams):\n"
        "    return params\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "shared", "name": "Shared", "path": str(shared_dir)},
            {"id": "user", "name": "User", "path": str(user_dir)},
        ]
    )
    try:
        state.discover_models()
        with pytest.raises(ImportError) as excinfo:
            state.load_model_module("user/bin")
        message = str(excinfo.value)
        assert str(stale_dir.resolve()) in message, message
        assert "__pycache__" in message, message
        assert "empty namespace package" in message, message
        assert isinstance(excinfo.value.__cause__, ImportError)

        # Poisoned namespace packages must be evicted so deleting the folder recovers in-place.
        assert "components" not in sys.modules
        assert "components.clip" not in sys.modules

        shutil.rmtree(user_dir / "components")
        _meta, mod = state.load_model_module("user/bin")
        assert hasattr(mod, "BinParams")
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.path[:] = orig_sys_path


def test_stale_empty_namespace_dir_also_surfaces_moved_module_hint(tmp_path: Path, cad_warmup_done: None) -> None:
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "gridfinity" / "clip.py", '__role__ = "component"\n' + PARAMETRIC_SRC)
    stale_dir = lib_dir / "components" / "clip"
    stale_dir.mkdir(parents=True)
    _write(
        lib_dir / "bin.py",
        "from components.clip import ClipParams\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    units: int = 2\n"
        "def create_bin(params: BinParams):\n"
        "    return None\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        state.discover_models()
        with pytest.raises(ImportError) as excinfo:
            state.load_model_module("lib/bin")
        message = str(excinfo.value)
        assert str(stale_dir.resolve()) in message, message
        assert "empty namespace package" in message, message
        assert "'gridfinity.clip'" in message, message
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.path[:] = orig_sys_path


def test_real_package_missing_symbol_not_flagged_as_stale_namespace(tmp_path: Path, cad_warmup_done: None) -> None:
    lib_dir = tmp_path / "lib"
    _write(lib_dir / "components" / "__init__.py", "")
    _write(lib_dir / "components" / "clip.py", "EXISTING = 1\n")
    _write(
        lib_dir / "bin.py",
        "from components.clip import MissingSymbol\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    units: int = 2\n"
        "def create_bin(params: BinParams):\n"
        "    return None\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    try:
        state.discover_models()
        with pytest.raises(ImportError) as excinfo:
            state.load_model_module("lib/bin")
        message = str(excinfo.value)
        assert "MissingSymbol" in message
        assert "empty namespace package" not in message
        assert "__pycache__" not in message
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.path[:] = orig_sys_path


def test_namespaced_cross_library_imports_and_warm_reload(tmp_path: Path, cad_warmup_done: None) -> None:
    provider_dir = tmp_path / "official-dir"
    user_dir = tmp_path / "user"

    # Provider folder name ("official-dir") differs from its manifest id ("slidercad_models")
    _write(
        provider_dir / "library.json",
        json.dumps({"id": "slidercad_models", "source": "github.com/slidercad/models"}),
    )
    _write(provider_dir / "components" / "__init__.py", "")
    _write(
        provider_dir / "components" / "pull_tab" / "__init__.py",
        "from .pull_tab import PullTabParams\n",
    )
    _write(
        provider_dir / "components" / "pull_tab" / "pull_tab.py",
        "__role__ = 'component'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class PullTabParams:\n"
        "    length: float = param(6.0, unit='mm')\n"
        "    width: float = param(16.0, unit='mm')\n"
        "def create_pull_tab(params: PullTabParams):\n"
        "    return params\n",
    )

    _write(
        user_dir / "my_lid.py",
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n"
        "from slidercad_models.components.pull_tab import PullTabParams\n"
        "@dataclass\n"
        "class MyLidParams:\n"
        "    diameter: float = param(54.0, unit='mm')\n"
        "    pull_tab: PullTabParams | None = group(PullTabParams)\n"
        "def create_my_lid(params: MyLidParams):\n"
        "    return params\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "official", "name": "Official", "path": str(provider_dir)},
            {"id": "user", "name": "User", "path": str(user_dir)},
        ]
    )
    try:
        state.discover_models()
        schema = state.get_schema("user/my_lid")
        pt_field = {f["name"]: f for f in schema["fields"]}["pull_tab"]
        assert pt_field["component_id"] == "official/components/pull_tab"
        assert pt_field["group_defaults"] == {"length": 6.0, "width": 16.0}

        # Switching to the component and back preserves linking
        comp_schema = state.get_schema("official/components/pull_tab")
        assert comp_schema["model"]["id"] == "official/components/pull_tab"
        schema_again = state.get_schema("user/my_lid")
        pt_again = {f["name"]: f for f in schema_again["fields"]}["pull_tab"]
        assert pt_again["component_id"] == "official/components/pull_tab"

        # Editing the provider component + warm reload picks up the updated default
        _write(
            provider_dir / "components" / "pull_tab" / "pull_tab.py",
            "__role__ = 'component'\n"
            "from dataclasses import dataclass\n"
            "from slidercad import param\n"
            "@dataclass\n"
            "class PullTabParams:\n"
            "    length: float = param(9.5, unit='mm')\n"
            "    width: float = param(16.0, unit='mm')\n"
            "def create_pull_tab(params: PullTabParams):\n"
            "    return params\n",
        )
        state.reload_project()
        reloaded = state.get_schema("user/my_lid")
        pt_reloaded = {f["name"]: f for f in reloaded["fields"]}["pull_tab"]
        assert pt_reloaded["group_defaults"] == {"length": 9.5, "width": 16.0}
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_consumer_scoped_requires_alias_is_isolated(tmp_path: Path, cad_warmup_done: None) -> None:
    provider_dir = tmp_path / "provider"
    user_a = tmp_path / "user_a"
    user_b = tmp_path / "user_b"

    _write(
        provider_dir / "library.json",
        json.dumps({"id": "slidercad_models", "source": "github.com/slidercad/models"}),
    )
    _write(provider_dir / "components" / "__init__.py", "")
    _write(
        provider_dir / "components" / "pull_tab" / "__init__.py",
        "from .pull_tab import PullTabParams\n",
    )
    _write(
        provider_dir / "components" / "pull_tab" / "pull_tab.py",
        "__role__ = 'component'\n"
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class PullTabParams:\n"
        "    length: float = 6.0\n"
        "def create_pull_tab(params: PullTabParams):\n"
        "    return params\n",
    )

    _write(
        user_a / "library.json",
        json.dumps(
            {
                "requires": [
                    {
                        "id": "slidercad_models",
                        "source": "github.com/slidercad/models",
                        "as": "official",
                    }
                ]
            }
        ),
    )
    _write(
        user_a / "lid_a.py",
        "from dataclasses import dataclass\n"
        "from official.components.pull_tab import PullTabParams\n"
        "@dataclass\n"
        "class LidAParams:\n"
        "    x: float = 1.0\n"
        "def create_lid_a(params: LidAParams):\n"
        "    return params\n",
    )
    _write(
        user_b / "lid_b.py",
        "from dataclasses import dataclass\n"
        "from official.components.pull_tab import PullTabParams\n"
        "@dataclass\n"
        "class LidBParams:\n"
        "    x: float = 1.0\n"
        "def create_lid_b(params: LidBParams):\n"
        "    return params\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "prov", "name": "Provider", "path": str(provider_dir)},
            {"id": "user-a", "name": "User A", "path": str(user_a)},
            {"id": "user-b", "name": "User B", "path": str(user_b)},
        ]
    )
    try:
        state.discover_models()
        # user_a declared "as": "official" so it succeeds
        _meta, mod_a = state.load_model_module("user-a/lid_a")
        assert hasattr(mod_a, "LidAParams")

        # user_b did NOT declare "official", so consumer alias must not leak
        with pytest.raises(ModuleNotFoundError):
            state.load_model_module("user-b/lid_b")
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_missing_required_library_reports_actionable_error(tmp_path: Path, cad_warmup_done: None) -> None:
    user_dir = tmp_path / "user"
    _write(
        user_dir / "library.json",
        json.dumps(
            {
                "requires": [
                    {
                        "id": "slidercad_models",
                        "source": "github.com/slidercad/models",
                        "as": "slidercad_models",
                    }
                ]
            }
        ),
    )
    _write(
        user_dir / "bin.py",
        "from dataclasses import dataclass\n"
        "from slidercad_models.components.pull_tab import PullTabParams\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    x: float = 1.0\n"
        "def create_bin(params: BinParams):\n"
        "    return params\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState([{"id": "user", "name": "User", "path": str(user_dir)}])
    try:
        state.discover_models()
        with pytest.raises(ModuleNotFoundError) as excinfo:
            state.load_model_module("user/bin")
        msg = str(excinfo.value)
        assert "slidercad_models" in msg
        assert "github.com/slidercad/models" in msg
        assert "Manage Libraries" in msg
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_ambiguous_default_namespace_reports_both_libraries(tmp_path: Path, cad_warmup_done: None) -> None:
    lib_one = tmp_path / "one"
    lib_two = tmp_path / "two"
    user_dir = tmp_path / "user"

    _write(lib_one / "library.json", json.dumps({"id": "shared_parts"}))
    _write(lib_two / "library.json", json.dumps({"id": "shared_parts"}))
    _write(lib_one / "part.py", "X = 1\n")
    _write(lib_two / "part.py", "X = 2\n")
    _write(
        user_dir / "bin.py",
        "from dataclasses import dataclass\n"
        "from shared_parts.part import X\n"
        "@dataclass\n"
        "class BinParams:\n"
        "    x: float = 1.0\n"
        "def create_bin(params: BinParams):\n"
        "    return params\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "one", "name": "Parts One", "path": str(lib_one)},
            {"id": "two", "name": "Parts Two", "path": str(lib_two)},
            {"id": "user", "name": "User", "path": str(user_dir)},
        ]
    )
    try:
        state.discover_models()
        with pytest.raises(ModuleNotFoundError) as excinfo:
            state.load_model_module("user/bin")
        msg = str(excinfo.value)
        assert "shared_parts" in msg
        assert "Parts One" in msg and "Parts Two" in msg
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_standalone_register_libraries_resolves_env_sibling_and_config(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    import importlib

    from slidercad import libraries as lib_mod

    # 1. Sibling directory resolution via library.json
    sib_dir = tmp_path / "sibling-models"
    consumer_dir = tmp_path / "consumer"
    _write(sib_dir / "library.json", json.dumps({"id": "sib_models", "source": "github.com/acme/sib"}))
    _write(sib_dir / "widget.py", "WIDGET_ID = 42\n")
    _write(
        consumer_dir / "library.json",
        json.dumps({"requires": [{"id": "sib_models", "as": "sib_alias"}]}),
    )
    model_file = consumer_dir / "models" / "my_model.py"
    _write(model_file, "# model\n")

    # 2. SLIDERCAD_LIB_<ALIAS> env var resolution
    env_dir = tmp_path / "elsewhere" / "custom-lib"
    _write(env_dir / "gadget.py", "GADGET_ID = 99\n")

    # 3. SliderCAD config.json resolution
    cfg_dir = tmp_path / "elsewhere" / "cfg-lib"
    _write(cfg_dir / "library.json", json.dumps({"id": "cfg_lib"}))
    _write(cfg_dir / "bolt.py", "BOLT_ID = 7\n")
    cfg_path = tmp_path / "config.json"
    cfg_path.write_text(
        json.dumps({"libraries": [{"id": "cfg-lib", "name": "Cfg", "path": str(cfg_dir)}]}),
        encoding="utf-8",
    )

    monkeypatch.setenv("SLIDERCAD_LIB_ENV_LIB", str(env_dir))
    monkeypatch.setattr(lib_mod, "_slidercad_config_path", lambda: cfg_path)

    _write(
        consumer_dir / "library.json",
        json.dumps(
            {
                "requires": [
                    {"id": "sib_models", "as": "sib_alias"},
                    {"id": "env_lib", "as": "env_lib"},
                ]
            }
        ),
    )

    orig_sys_path = list(sys.path)
    try:
        resolved = lib_mod.register_libraries(model_file)
        assert resolved["sib_alias"] == sib_dir.resolve()
        assert resolved["env_lib"] == env_dir.resolve()
        assert resolved["cfg_lib"] == cfg_dir.resolve()

        sib_mod = importlib.import_module("sib_alias.widget")
        env_mod = importlib.import_module("env_lib.gadget")
        cfg_mod = importlib.import_module("cfg_lib.bolt")
        assert sib_mod.WIDGET_ID == 42
        assert env_mod.GADGET_ID == 99
        assert cfg_mod.BOLT_ID == 7
    finally:
        sys.path[:] = orig_sys_path
        for mod_name in list(sys.modules.keys()):
            if mod_name.startswith(("sib_alias", "env_lib", "cfg_lib", "sib_models")):
                sys.modules.pop(mod_name, None)


def _write_workshop_library(root: Path) -> None:
    """A provider whose files import each other by plain top-level name, as any library may.

    The folder names are deliberately not `components` or `specs`: no name is special.
    """
    _write(root / "library.json", json.dumps({"id": "workshop", "source": "example.com/workshop"}))
    _write(root / "shared_math.py", "SCALE = 2\n")
    # A folder sharing a standard library name: the standard library must still win.
    _write(root / "json" / "__init__.py", "SHADOWED = True\n")
    _write(root / "standards" / "hinge" / "__init__.py", "from .hinge import HingeParams\n")
    _write(
        root / "standards" / "hinge" / "hinge.py",
        "__role__ = 'spec'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class HingeParams:\n"
        "    pin: float = param(unit='mm')\n",
    )
    _write(
        root / "standards" / "hinge" / "presets.json", json.dumps({"presets": {"standard": {"params": {"pin": 3.0}}}})
    )
    _write(root / "parts" / "lid" / "__init__.py", "from .lid import LidParams, create_lid\n")
    _write(
        root / "parts" / "lid" / "lid.py",
        "__role__ = 'component'\n"
        "import json\n"
        "from dataclasses import dataclass\n"
        "import shared_math\n"
        "from slidercad import group, param\n"
        "from standards.hinge import HingeParams\n"
        "@dataclass\n"
        "class LidParams:\n"
        "    width: float = param(40.0, unit='mm')\n"
        "    hinge: HingeParams = group(HingeParams, preset='standard')\n"
        "def create_lid(params: LidParams):\n"
        "    import standards.hinge.hinge as hinge_module\n"
        "    return (params.hinge.pin, shared_math.SCALE, hinge_module.__name__, hasattr(json, 'dumps'))\n",
    )


@pytest.mark.parametrize("own_standards", [False, True], ids=["plain-consumer", "consumer-with-same-folder"])
def test_library_imported_by_namespace_resolves_its_own_imports(
    tmp_path: Path, cad_warmup_done: None, own_standards: bool
) -> None:
    """A provider's plain imports stay inside the provider when another library imports it.

    Without this, a consumer with no `standards/` made the provider's import fail, and a consumer
    with its own `standards/hinge` silently replaced the provider's spec with its own values.
    """
    provider = tmp_path / "workshop"
    consumer = tmp_path / "garage"
    _write_workshop_library(provider)
    _write(consumer / "library.json", json.dumps({"id": "garage", "requires": [{"id": "workshop"}]}))
    if own_standards:
        _write(consumer / "standards" / "hinge" / "__init__.py", "from .hinge import HingeParams\n")
        _write(
            consumer / "standards" / "hinge" / "hinge.py",
            "from dataclasses import dataclass\n@dataclass\nclass HingeParams:\n    pin: float = 99.0\n",
        )
    _write(
        consumer / "box" / "box.py",
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n"
        "from workshop.parts.lid import LidParams, create_lid\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    depth: float = param(20.0, unit='mm')\n"
        "    lid: LidParams = group(LidParams)\n"
        "def create_box(params: BoxParams):\n"
        "    return create_lid(params.lid)\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "workshop", "name": "Workshop", "path": str(provider)},
            {"id": "garage", "name": "Garage", "path": str(consumer)},
        ]
    )
    try:
        state.discover_models()
        _meta, mod = state.load_model_module("garage/box")
        # The lazy import inside create_lid runs here, after loading has finished.
        assert mod.create_box(mod.BoxParams()) == (3.0, 2, "workshop.standards.hinge.hinge", True)
        assert type(mod.BoxParams().lid.hinge).__module__ == "workshop.standards.hinge.hinge"

        lid = {f["name"]: f for f in state.get_schema("garage/box")["fields"]}["lid"]
        assert lid["component_id"] == "workshop/parts/lid"
        hinge = {f["name"]: f for f in lid["children"]}["hinge"]
        assert hinge["component_id"] == "workshop/standards/hinge"

        # Opening the provider itself still uses its plain imports directly.
        assert state.get_schema("workshop/parts/lid")["model"]["id"] == "workshop/parts/lid"
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_library_root_is_the_folder_added_whatever_it_is_called(tmp_path: Path) -> None:
    """A library added as a folder named `models` beside `components/` gets no extra import root."""
    repo = tmp_path / "repo"
    _write(repo / "components" / "clip.py", "X = 1\n")
    _write(repo / "models" / "box.py", "Y = 2\n")

    libraries = library_isolation.Libraries()
    libraries.configure([{"id": "repo-models", "name": "Models", "path": str(repo / "models")}])
    assert libraries.get("repo-models")["import_roots"] == [(repo / "models").resolve()]


def test_library_namespace_never_shadows_active_library_local_packages(tmp_path: Path, cad_warmup_done: None) -> None:
    """A registered library named `utils` or `components` must not shadow another library's own."""
    utils_lib = tmp_path / "utils-lib"
    comp_lib = tmp_path / "components-lib"
    user_lib = tmp_path / "user"

    _write(utils_lib / "library.json", json.dumps({"id": "utils"}))
    _write(utils_lib / "thing.py", "X = 1\n")
    _write(comp_lib / "library.json", json.dumps({"id": "components"}))
    _write(comp_lib / "other.py", "Y = 2\n")

    _write(user_lib / "utils" / "local_helper.py", "HELPER_OK = 7\n")
    _write(user_lib / "components" / "clip.py", "CLIP_OK = 42\n")
    _write(
        user_lib / "box.py",
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "from utils.local_helper import HELPER_OK\n"
        "from components.clip import CLIP_OK\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    width: float = param(10.0, unit='mm')\n"
        "def create_box(params: BoxParams):\n"
        "    return CLIP_OK + HELPER_OK\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "utils", "name": "Utils Repo", "path": str(utils_lib)},
            {"id": "components", "name": "Components Repo", "path": str(comp_lib)},
            {"id": "user", "name": "User", "path": str(user_lib)},
        ]
    )
    try:
        state.discover_models()
        # First load: user's utils/ and components/ must win over the registered libraries.
        _meta, mod = state.load_model_module("user/box")
        assert mod.create_box(mod.BoxParams()) == 49

        # Re-activating the same library must not pop user's already-loaded utils/components.
        state.libraries.activate("user")
        assert not getattr(sys.modules["utils"], "__slidercad_library_namespace__", False)
        assert not getattr(sys.modules["components"], "__slidercad_library_namespace__", False)
    finally:
        state._evict_project_modules()
        sys.modules.pop("utils", None)
        sys.modules.pop("utils.local_helper", None)
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.path[:] = orig_sys_path


def test_requires_source_takes_precedence_over_sourceless_id_match(tmp_path: Path, cad_warmup_done: None) -> None:
    """A `requires` entry with both `id` and `source` resolves to the exact source match."""
    official_dir = tmp_path / "official"
    fork_dir = tmp_path / "fork"
    consumer_dir = tmp_path / "consumer"

    _write(
        official_dir / "library.json",
        json.dumps({"id": "slidercad_models", "source": "github.com/slidercad/models"}),
    )
    _write(official_dir / "part.py", "ORIGIN = 'official'\n")

    # Fork shares the same id/slug but omits `source`
    _write(fork_dir / "library.json", json.dumps({"id": "slidercad_models"}))
    _write(fork_dir / "part.py", "ORIGIN = 'fork'\n")

    _write(
        consumer_dir / "library.json",
        json.dumps(
            {
                "requires": [
                    {
                        "id": "slidercad_models",
                        "source": "github.com/slidercad/models",
                        "as": "off",
                    }
                ]
            }
        ),
    )
    _write(
        consumer_dir / "model.py",
        "from dataclasses import dataclass\n"
        "from off.part import ORIGIN\n"
        "@dataclass\n"
        "class ModelParams:\n"
        "    x: float = 1.0\n"
        "def create_model(params: ModelParams):\n"
        "    return ORIGIN\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "prov", "name": "Provider", "path": str(official_dir)},
            {"id": "fork", "name": "Fork", "path": str(fork_dir)},
            {"id": "consumer", "name": "Consumer", "path": str(consumer_dir)},
        ]
    )
    try:
        state.discover_models()
        resolved, missing, ambiguous = state.libraries.resolve_namespaces("consumer")
        assert "off" in resolved
        assert resolved["off"]["name"] == "Provider"
        assert "off" not in missing
        assert "off" not in ambiguous

        _meta, mod = state.load_model_module("consumer/model")
        assert mod.ORIGIN == "official"
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_build_shape_enriches_lazy_cross_library_import_failure(tmp_path: Path, cad_available: None) -> None:
    """A lazy bare import inside create_*() fails cleanly with a namespaced import hint."""
    shared_dir = tmp_path / "shared"
    user_dir = tmp_path / "user"

    _write(shared_dir / "components" / "__init__.py", "")
    _write(shared_dir / "components" / "clip.py", "VAL = 99\n")
    _write(
        user_dir / "lazy_box.py",
        "from dataclasses import dataclass\n"
        "from pathlib import Path\n"
        "import sys\n"
        "_shared = Path(__file__).resolve().parents[1] / 'shared'\n"
        "if str(_shared) not in sys.path:\n"
        "    sys.path.append(str(_shared))\n"
        "@dataclass\n"
        "class LazyBoxParams:\n"
        "    width: float = 10.0\n"
        "def create_lazy_box(params: LazyBoxParams):\n"
        "    from components.clip import VAL\n"
        "    return VAL\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState(
        [
            {"id": "shared", "name": "Shared", "path": str(shared_dir)},
            {"id": "user", "name": "User", "path": str(user_dir)},
        ]
    )
    try:
        state.discover_models()
        with pytest.raises(ModuleNotFoundError) as excinfo:
            state.build_shape("user/lazy_box", {})
        msg = str(excinfo.value)
        assert "shared.components" in msg, msg
        assert str(shared_dir.resolve()) not in sys.path
    finally:
        state._evict_project_modules()
        sys.path[:] = orig_sys_path


def test_standalone_register_libraries_no_arg_source_precedence_and_sibling_filter(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """No-arg register_libraries() uses caller's library.json, skips non-libraries, and prefers source."""
    import importlib.util

    from slidercad import libraries as lib_mod

    workspace = tmp_path / "workspace"
    provider_dir = workspace / "official"
    fork_dir = workspace / "fork"
    plain_dir = workspace / "plain_notes"
    utils_sib = workspace / "utils"
    consumer_dir = workspace / "consumer"

    _write(
        provider_dir / "library.json",
        json.dumps({"id": "shared_lib", "source": "github.com/acme/shared"}),
    )
    _write(provider_dir / "part.py", "WHO = 'official'\n")
    _write(fork_dir / "library.json", json.dumps({"id": "shared_lib"}))
    _write(fork_dir / "part.py", "WHO = 'fork'\n")

    # Plain sibling directory without any library markers should not be auto-registered
    (plain_dir / "docs").mkdir(parents=True)
    (plain_dir / "docs" / "readme.txt").write_text("not a library\n", encoding="utf-8")

    # Sibling library named `utils` must not shadow consumer's own `utils/`
    _write(utils_sib / "library.json", json.dumps({"id": "utils"}))
    _write(utils_sib / "mod.py", "X = 1\n")

    _write(
        consumer_dir / "library.json",
        json.dumps(
            {
                "requires": [
                    {
                        "id": "shared_lib",
                        "source": "github.com/acme/shared",
                        "as": "sibalias",
                    }
                ]
            }
        ),
    )
    _write(consumer_dir / "utils" / "helper.py", "LOCAL = True\n")
    caller_script = consumer_dir / "models" / "caller.py"
    _write(
        caller_script,
        "from slidercad import register_libraries\nRESOLVED = register_libraries()\n",
    )

    monkeypatch.setattr(lib_mod, "_slidercad_config_path", lambda: tmp_path / "missing_config.json")

    orig_sys_path = list(sys.path)
    spec = importlib.util.spec_from_file_location("test_noarg_caller", str(caller_script))
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    try:
        spec.loader.exec_module(mod)
        resolved = mod.RESOLVED
        assert resolved.get("sibalias") == provider_dir.resolve()
        assert "plain_notes" not in resolved
        assert "utils" not in resolved
    finally:
        sys.path[:] = orig_sys_path
        for mod_name in list(sys.modules.keys()):
            if mod_name.startswith(("sibalias", "plain_notes", "shared_lib")):
                sys.modules.pop(mod_name, None)


def test_worker_suppresses_top_level_register_libraries(tmp_path: Path, cad_warmup_done: None) -> None:
    """Calling register_libraries(__file__) in a model is a no-op inside WorkerState."""
    unregistered = tmp_path / "unregistered_sib"
    user_dir = tmp_path / "user"

    _write(unregistered / "library.json", json.dumps({"id": "unregistered_sib"}))
    _write(unregistered / "part.py", "VAL = 1\n")
    _write(user_dir / "components" / "clip.py", "CLIP = 99\n")
    _write(
        user_dir / "box" / "box.py",
        "from dataclasses import dataclass\n"
        "from slidercad import param, register_libraries\n"
        "RESOLVED = register_libraries(__file__)\n"
        "from components.clip import CLIP\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    w: float = param(10.0, unit='mm')\n"
        "def create_box(params: BoxParams):\n"
        "    return CLIP\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState([{"id": "user", "name": "User", "path": str(user_dir)}])
    try:
        state.discover_models()
        _meta, mod = state.load_model_module("user/box")
        assert mod.RESOLVED == {}
        assert mod.create_box(mod.BoxParams()) == 99
        assert "unregistered_sib" not in sys.modules
        assert getattr(sys, "_slidercad_worker", False) is False
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.modules.pop("unregistered_sib", None)
        sys.path[:] = orig_sys_path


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


def test_spec_role_is_values_only_and_never_renders(tmp_path: Path, cad_available: None) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "specs").mkdir(parents=True)
    (lib_dir / "models").mkdir(parents=True)

    # A stray helper function is not an entrypoint: specs have none.
    (lib_dir / "specs" / "fastener_spec.py").write_text(
        '"""Fastener specifications."""\n'
        '__role__ = "spec"\n'
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class FastenerSpecParams:\n"
        "    diameter: float = param(unit='mm')\n"
        "    head_diameter: float = param(unit='mm')\n"
        "def create_helper_cutout(d: float):\n"
        "    return d\n",
        encoding="utf-8",
    )
    (lib_dir / "specs" / "fastener_spec.presets.json").write_text(
        json.dumps(
            {
                "preferred": "m8",
                "presets": {
                    "m8": {"label": "M8", "params": {"diameter": 8.4, "head_diameter": 13.0}},
                    "m5": {"label": "M5", "params": {"diameter": 5.3, "head_diameter": 8.5}},
                },
            }
        ),
        encoding="utf-8",
    )
    # Geometry does not belong in a spec: build123d, create_<stem> and preview_<stem> are all refused.
    for stem, extra in {
        "imports_cad": "from build123d import Box\n",
        "has_create": "def create_has_create(params):\n    return 1\n",
        "has_preview": "def preview_has_preview(params):\n    return 1\n",
    }.items():
        (lib_dir / "specs" / f"{stem}.py").write_text(
            f'__role__ = "spec"\nfrom dataclasses import dataclass\n{extra}'
            f"@dataclass\nclass {''.join(w.capitalize() for w in stem.split('_'))}Params:\n    x: int\n",
            encoding="utf-8",
        )
    # Spec without @dataclass *Params must be flagged.
    (lib_dir / "specs" / "bad_spec.py").write_text(
        '__role__ = "spec"\nclass BadSpecParams:\n    x: int = 1\n',
        encoding="utf-8",
    )
    # Parent model linking the spec.
    (lib_dir / "models" / "bracket.py").write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import group\n"
        "from specs.fastener_spec import FastenerSpecParams\n"
        "@dataclass\n"
        "class BracketParams:\n"
        '    fastener: FastenerSpecParams = group(FastenerSpecParams, preset="m5")\n'
        "def create_bracket(params: BracketParams):\n"
        "    return params.fastener.diameter\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    models, _ = state.discover_models()
    by_id = {m["id"]: m for m in models}

    assert "@dataclass" in by_id["lib/specs/bad_spec"]["parse_error"]
    for stem in ("imports_cad", "has_create", "has_preview"):
        assert by_id[f"lib/specs/{stem}"]["role"] == "spec"
        assert "move the geometry into a component" in by_id[f"lib/specs/{stem}"]["parse_error"]

    fastener_meta = by_id["lib/specs/fastener_spec"]
    assert fastener_meta["role"] == "spec"
    assert fastener_meta["parametric"] is True
    assert fastener_meta["parse_error"] == ""
    assert fastener_meta["entrypoint"] == ""
    assert not fastener_meta.get("has_preview")

    # A spec's schema has fields but no defaults.
    sc = state.get_schema("lib/specs/fastener_spec")
    assert sc["description"] == "Fastener specifications."
    assert sc["defaults"] == {}
    assert [f["name"] for f in sc["fields"]] == ["diameter", "head_diameter"]
    assert all("default" not in f and not f.get("hidden") for f in sc["fields"])

    # A spec never renders or exports, and has no source defaults to update.
    values = {"diameter": 8.4, "head_diameter": 13.0}
    with pytest.raises(errors.HttpError) as r_exc:
        state.render("lib/specs/fastener_spec", values)
    assert r_exc.value.status == 400
    with pytest.raises(errors.HttpError) as e_exc:
        state.export("lib/specs/fastener_spec", values, "step", "")
    assert e_exc.value.status == 400
    with pytest.raises(errors.HttpError) as n_exc:
        state.get_export_filename("lib/specs/fastener_spec", values)
    assert n_exc.value.status == 400
    with pytest.raises(errors.HttpError) as u_exc:
        state.update_defaults("lib/specs/fastener_spec", values)
    assert u_exc.value.status == 400
    assert "no defaults in its code" in u_exc.value.message

    # An incomplete preset is reported by preset key and field name when the spec is opened.
    presets_file = lib_dir / "specs" / "fastener_spec.presets.json"
    complete = presets_file.read_text(encoding="utf-8")
    presets_file.write_text(json.dumps({"presets": {"m3": {"params": {"diameter": 3.4}}}}), encoding="utf-8")
    with pytest.raises(errors.HttpError) as p_exc:
        state.get_schema("lib/specs/fastener_spec")
    assert p_exc.value.status == 422
    assert "Preset 'm3' of spec FastenerSpecParams is missing field(s): head_diameter" in p_exc.value.message
    presets_file.write_text(complete, encoding="utf-8")

    # Parent model links the spec as component_role="spec" and always hides its children.
    bracket_schema = state.get_schema("lib/models/bracket")
    by_name = {f["name"]: f for f in bracket_schema["fields"]}

    assert by_name["fastener"]["component_id"] == "lib/specs/fastener_spec"
    assert by_name["fastener"]["component_role"] == "spec"
    assert by_name["fastener"]["component_preset"] == "m5"
    assert by_name["fastener"]["default"] == {"diameter": 5.3, "head_diameter": 8.5}
    assert all(c.get("hidden") is True for c in by_name["fastener"]["children"])
    # The group carries the values of the preset it names, so its children have defaults here.
    assert {c["name"]: c["default"] for c in by_name["fastener"]["children"]} == {
        "diameter": 5.3,
        "head_diameter": 8.5,
    }


def test_only_a_spec_may_leave_a_field_without_a_default(tmp_path: Path, cad_available: None) -> None:
    lib_dir = tmp_path / "lib"
    lib_dir.mkdir()
    (lib_dir / "plain.py").write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class PlainParams:\n"
        "    width: float = param(unit='mm')\n"
        "def create_plain(params: PlainParams):\n"
        "    return None\n",
        encoding="utf-8",
    )
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    state.discover_models()
    with pytest.raises(
        errors.HttpError, match="has no default for field 'width': only a spec's fields may omit one"
    ) as exc_info:
        state.get_schema("lib/plain")
    assert exc_info.value.status == 422


def test_main_guard_preview_does_not_mark_script_has_preview(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    lib_dir.mkdir(parents=True)
    script = lib_dir / "plain_box.py"
    script.write_text(
        "from build123d import Box\n"
        "from slidercad import run_model\n"
        "part = Box(10, 10, 10)\n"
        'if __name__ == "__main__":\n'
        "    run_model(part, 'plain_box', preview=Box(20, 20, 1))\n",
        encoding="utf-8",
    )
    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    models, _ = state.discover_models()
    by_id = {m["id"]: m for m in models}
    assert by_id["lib/plain_box"]["parametric"] is False
    assert not by_id["lib/plain_box"].get("has_preview")


def test_library_info_reports_manifest_and_missing_requires(tmp_path: Path) -> None:
    app = tmp_path / "app"
    dep = tmp_path / "dep"
    for root in (app, dep):
        root.mkdir()
    (app / "library.json").write_text(
        json.dumps(
            {
                "id": "app",
                "source": "https://github.com/Me/App.git",
                "requires": [
                    {"id": "dep", "source": "github.com/me/dep"},
                    {"id": "missing", "source": "git@github.com:someone/missing.git", "as": "extra"},
                ],
            }
        ),
        encoding="utf-8",
    )
    (dep / "library.json").write_text(json.dumps({"id": "dep", "source": "github.com/me/dep"}), encoding="utf-8")
    broken = tmp_path / "broken"
    broken.mkdir()
    (broken / "library.json").write_text("{not json", encoding="utf-8")

    state = WorkerState(
        [
            {"id": "app", "name": "App", "path": str(app)},
            {"id": "dep", "name": "Dep", "path": str(dep)},
            {"id": "broken", "name": "Broken", "path": str(broken)},
        ]
    )
    info = state.library_info()

    assert info["app"]["manifest_id"] == "app"
    assert info["app"]["source"] == "github.com/me/app"
    assert info["app"]["missing_requires"] == [
        {"alias": "extra", "id": "missing", "source": "github.com/someone/missing"}
    ]
    assert info["dep"]["missing_requires"] == []
    assert info["broken"]["manifest_error"].startswith("Invalid library.json")

    # Removing the dependency makes it missing.
    state.configure([{"id": "app", "name": "App", "path": str(app)}])
    assert [r["alias"] for r in state.library_info()["app"]["missing_requires"]] == ["dep", "extra"]
