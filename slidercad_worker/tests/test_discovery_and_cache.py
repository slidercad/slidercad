from __future__ import annotations

import ast
import json
import os
import sys
import types
from pathlib import Path

import pytest
from conftest import PARAMETRIC_SRC, _write, http_request, running_worker_server

from slidercad_worker import errors, model_loader, tessellate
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
