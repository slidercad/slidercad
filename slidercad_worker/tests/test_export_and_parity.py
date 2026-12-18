from __future__ import annotations

import base64
from pathlib import Path

import pytest
from conftest import REPO_ROOT, http_request, running_worker_server

from slidercad_worker import cad_warmup, errors, export, tessellate
from slidercad_worker.state import WorkerState


def _buffer_len(buf: dict[str, str], dtype: str) -> int:
    """Element count of a three-cad-viewer inline b64 buffer, as the viewport decodes it."""
    assert buf["codec"] == "b64", buf.get("codec")
    assert buf["dtype"] == dtype, buf.get("dtype")
    return len(base64.b64decode(buf["buffer"])) // 4  # float32 and uint32 are both 4 bytes


def test_bundled_slidercad_package_importable() -> None:
    import slidercad

    sdk_root = (REPO_ROOT / "python" / "slidercad").resolve()
    assert Path(slidercad.__file__).resolve().parent == sdk_root
    for name in ("param", "param_list", "group", "load_preset", "main", "register_libraries", "run_model"):
        assert hasattr(slidercad, name), f"slidercad missing {name}"


def test_export_quality_presets_and_format_allowlist(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None
) -> None:
    assert export.resolve_export_deflection("draft") == (0.02, 0.3)
    assert export.resolve_export_deflection("standard") == (0.001, 0.1)
    assert export.resolve_export_deflection("fine") == (0.0005, 0.05)
    assert export.resolve_export_deflection("custom", 0.002, 0.15) == (0.002, 0.15)

    for bad_args in (
        ("ultra", None, None),
        ("custom", None, 0.1),
        ("custom", True, 0.1),
        ("custom", float("nan"), 0.1),
        ("custom", 0.0, 0.1),
        ("custom", 0.01, 5.0),
    ):
        with pytest.raises(errors.HttpError) as exc_info:
            export.resolve_export_deflection(*bad_args)
        assert exc_info.value.status == 400

    lib_dir = tmp_path / "lib"
    (lib_dir / "models").mkdir(parents=True)
    (lib_dir / "models" / "part.py").write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class PartParams:\n"
        "    size: float = 10.0\n"
        "def create_part(params: PartParams):\n"
        "    return object()\n",
        encoding="utf-8",
    )

    recorded: list[tuple[str, float, float]] = []

    def fake_export(result, fmt, out_path, linear_deflection=0.001, angular_deflection=0.1):
        recorded.append((fmt, linear_deflection, angular_deflection))
        Path(out_path).write_bytes(b"solid test\nendsolid test\n")

    monkeypatch.setattr(export, "export_shape_to_file", fake_export)

    with running_worker_server(
        libraries=[{"id": "lib", "name": "Lib", "path": str(lib_dir)}],
        auth_token="tok",
    ) as (_state, token, port):
        auth = {"Authorization": f"Bearer {token}"}

        # Disallowed format -> 400
        status, _, _ = http_request(
            port,
            "POST",
            "/models/lib%2Fmodels%2Fpart/export",
            headers=auth,
            body={"format": "obj", "quality": "standard"},
        )
        assert status == 400

        # Invalid quality -> 400
        status, _, _ = http_request(
            port,
            "POST",
            "/models/lib%2Fmodels%2Fpart/export",
            headers=auth,
            body={"format": "stl", "quality": "invalid"},
        )
        assert status == 400

        # Fine STL export
        status, _, raw = http_request(
            port,
            "POST",
            "/models/lib%2Fmodels%2Fpart/export",
            headers=auth,
            body={"format": "stl", "quality": "fine"},
        )
        assert status == 200
        assert raw.startswith(b"solid test")
        assert recorded[-1] == ("stl", 0.0005, 0.05)

        # Custom 3MF export
        status, _, _ = http_request(
            port,
            "POST",
            "/models/lib%2Fmodels%2Fpart/export",
            headers=auth,
            body={
                "format": "3mf",
                "quality": "custom",
                "linear_deflection": 0.004,
                "angular_deflection": 0.2,
            },
        )
        assert status == 200
        assert recorded[-1] == ("3mf", 0.004, 0.2)


def test_real_build123d_tessellation_and_exports(tmp_path: Path) -> None:
    b3d = pytest.importorskip("build123d")
    pytest.importorskip("ocp_tessellate")
    cad_warmup.wait()

    # Faces, edges and a bbox the viewport can frame a camera on, in the b64 wire format.
    box = b3d.Box(10, 20, 30)
    shape, bbox = tessellate._tessellate_shape(box, "parity-box")
    assert _buffer_len(shape["vertices"], "float32") > 0
    assert _buffer_len(shape["triangles"], "uint32") > 0
    assert _buffer_len(shape["edges"], "float32") > 0
    assert bbox["xmax"] - bbox["xmin"] == pytest.approx(10.0, abs=1e-3)
    assert bbox["ymax"] - bbox["ymin"] == pytest.approx(20.0, abs=1e-3)
    assert bbox["zmax"] - bbox["zmin"] == pytest.approx(30.0, abs=1e-3)

    cyl = b3d.Cylinder(radius=15.0, height=20.0)
    draft_stl = tmp_path / "draft.stl"
    fine_stl = tmp_path / "fine.stl"
    step_out = tmp_path / "cyl.step"
    threemf_out = tmp_path / "cyl.3mf"

    export.export_shape_to_file(cyl, "stl", draft_stl, *export.resolve_export_deflection("draft"))
    export.export_shape_to_file(cyl, "stl", fine_stl, *export.resolve_export_deflection("fine"))
    export.export_shape_to_file(cyl, "step", step_out)
    export.export_shape_to_file(cyl, "3mf", threemf_out, *export.resolve_export_deflection("standard"))

    # Regression: Part(children=[solid]) must preserve its root Part container on STEP export
    wrapped_part = b3d.Part(children=[cyl.solid()])
    wrapped_step = tmp_path / "wrapped_part.step"
    export.export_shape_to_file(wrapped_part, "step", wrapped_step)
    assert wrapped_step.stat().st_size > 0

    assert draft_stl.stat().st_size > 0
    assert fine_stl.stat().st_size > draft_stl.stat().st_size
    assert step_out.stat().st_size > 0
    assert threemf_out.stat().st_size > 0

    # Real demo_library gridfinity_bin render + Tier 1 script render
    demo_dir = REPO_ROOT / "examples" / "demo_library"
    tier1_dir = tmp_path / "tier1"
    (tier1_dir / "models").mkdir(parents=True)
    (tier1_dir / "models" / "quick_box.py").write_text(
        "from build123d import Box\npart = Box(5, 6, 7)\n",
        encoding="utf-8",
    )

    state = WorkerState(
        [
            {"id": "demo", "name": "Demo", "path": str(demo_dir)},
            {"id": "tier1", "name": "Tier1", "path": str(tier1_dir)},
        ]
    )
    try:
        rendered = state.render("demo/gridfinity_bin", {})
        assert rendered["ok"] is True
        # The shipped default is a 2x2 bin on the 42 mm grid, less the 0.5 mm inter-bin clearance.
        assert rendered["bbox"]["dx"] == pytest.approx(83.5, abs=1e-3)
        assert rendered["bbox"]["dy"] == pytest.approx(83.5, abs=1e-3)

        # The components the bin embeds are discovered in their own right, which is what makes the
        # inline component preset picker appear in its form.
        discovered = {m["id"] for m in state.discover_models()[0]}
        assert discovered >= {
            "demo/gridfinity_bin",
            "demo/components/gridfinity_base",
            "demo/components/gridfinity_label_holder",
            "demo/components/gridfinity_stacking_lip",
        }

        rendered_t1 = state.render("tier1/models/quick_box", {})
        assert rendered_t1["ok"] is True
        assert rendered_t1["bbox"]["dx"] == pytest.approx(5.0, abs=1e-3)
    finally:
        state.configure([])


def test_tessellate_result_sanitizes_viewer_selector_chars(monkeypatch: pytest.MonkeyPatch) -> None:
    fake_shape_data = {"vertices": "", "triangles": "", "normals": "", "edges": ""}
    fake_bbox = {"xmin": 0.0, "xmax": 1.0, "ymin": 0.0, "ymax": 1.0, "zmin": 0.0, "zmax": 1.0}
    monkeypatch.setattr(tessellate, "_tessellate_shape", lambda shp, tag: (dict(fake_shape_data), dict(fake_bbox)))

    class _FakeShape:
        def __init__(self, label: str = "") -> None:
            self.label = label
            self.color = None

    shapes, _, _ = tessellate.tessellate_result(_FakeShape(), '19" Rack Mount Bracket')
    assert shapes["name"] == "19\u2033 Rack Mount Bracket"
    assert shapes["id"] == "/19\u2033 Rack Mount Bracket"
    assert shapes["parts"][0]["name"] == "19\u2033 Rack Mount Bracket"
    assert shapes["parts"][0]["id"] == "/19\u2033 Rack Mount Bracket/19\u2033 Rack Mount Bracket"

    bad_chars = {'"', "\\", "\n", "\r", "\f"}
    shapes2, _, _ = tessellate.tessellate_result(
        {
            '1/2" Clamp\\Bracket\nA': _FakeShape(),
            "   ": _FakeShape(),
        },
        'Root\\Path/Name\n"Test"',
    )
    root_name = shapes2["name"]
    assert not any(ch in root_name for ch in bad_chars)
    assert "/" not in root_name
    assert shapes2["id"] == f"/{root_name}"
    assert [p["name"] for p in shapes2["parts"]] == ["1_2\u2033 Clamp_Bracket_A", "Part"]
    for part in shapes2["parts"]:
        assert not any(ch in part["name"] for ch in bad_chars)
        assert "/" not in part["name"]
        assert part["id"] == f"/{root_name}/{part['name']}"

    empty_root, _, _ = tessellate.tessellate_result(_FakeShape(), "   ")
    assert empty_root["name"] == "Model"
    assert empty_root["id"] == "/Model"


def test_preview_hook_and_show_reference_excluded_from_export(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None
) -> None:
    from slidercad_worker import state as state_mod

    class _FakeShape:
        def __init__(self, label: str = "") -> None:
            self.label = label
            self.color = None
            self.wrapped = object()

    class _FakeCompound:
        def __init__(self, children: list[object]) -> None:
            self.children = children
            self.label = ""
            self.color = None

    lib_dir = tmp_path / "lib"
    (lib_dir / "bracket").mkdir(parents=True)
    (lib_dir / "script_ref").mkdir(parents=True)

    (lib_dir / "bracket" / "bracket.py").write_text(
        "from dataclasses import dataclass\n"
        "CREATE_CALLS = []\n"
        "PREVIEW_CALLS = []\n"
        "class _S:\n"
        "    def __init__(self, kind, val, label=''):\n"
        "        self.kind = kind\n"
        "        self.val = val\n"
        "        self.label = label\n"
        "        self.color = None\n"
        "        self.wrapped = object()\n"
        "@dataclass\n"
        "class BracketParams:\n"
        "    width: float = 10.0\n"
        "def create_bracket(params: BracketParams):\n"
        "    CREATE_CALLS.append(params.width)\n"
        "    return _S('part', params.width, 'Bracket')\n"
        "def preview_bracket(params: BracketParams):\n"
        "    PREVIEW_CALLS.append(params.width)\n"
        "    return _S('ref', params.width, 'Reference')\n",
        encoding="utf-8",
    )
    (lib_dir / "script_ref" / "script_ref.py").write_text(
        "from build123d import Box\n"
        "from ocp_vscode import show\n"
        "from slidercad import show_reference\n"
        "class _S:\n"
        "    def __init__(self, kind):\n"
        "        self.kind = kind\n"
        "        self.label = ''\n"
        "        self.color = None\n"
        "        self.wrapped = object()\n"
        "PART = _S('script_part')\n"
        "REF = _S('script_ref')\n"
        "show(PART, names=['Main'])\n"
        "show_reference(REF, names=['Ref Extrusion'])\n",
        encoding="utf-8",
    )

    def fake_tess(shp: object, _tag: str):
        kind = getattr(shp, "kind", "part")
        if kind in ("part", "script_part"):
            bb = {"xmin": 0.0, "xmax": 10.0, "ymin": 0.0, "ymax": 10.0, "zmin": 0.0, "zmax": 5.0}
        else:
            bb = {"xmin": -50.0, "xmax": 50.0, "ymin": -50.0, "ymax": 50.0, "zmin": -20.0, "zmax": 20.0}
        return {"vertices": "", "triangles": "", "normals": "", "edges": ""}, bb

    monkeypatch.setattr(tessellate, "_tessellate_shape", fake_tess)
    monkeypatch.setattr(
        tessellate,
        "unwrap_shape",
        lambda obj: obj.shape if isinstance(obj, tessellate.CapturedShape) else obj,
    )

    import sys
    import types

    exported: list[object] = []
    fake_b3d = types.ModuleType("build123d")
    fake_b3d.Compound = _FakeCompound
    fake_b3d.Box = lambda *a: _FakeShape("Box")
    fake_b3d.export_step = lambda obj, path: exported.append(obj) or Path(path).write_text("STEP")
    monkeypatch.setitem(sys.modules, "build123d", fake_b3d)

    worker = state_mod.WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    assert worker.models["lib/bracket"].get("has_preview") is True
    assert worker.models["lib/script_ref"].get("has_preview") is True

    # 1. include_preview=False skips preview_bracket and returns no reference_part_ids
    r_no_prev = worker.render("lib/bracket", {"width": 10.0}, include_preview=False)
    mod = worker.loaded_modules["lib/bracket"]
    assert len(mod.CREATE_CALLS) == 1
    assert len(mod.PREVIEW_CALLS) == 0
    assert "reference_part_ids" not in r_no_prev

    # 2. Toggling preview ON reuses last_build (no extra create_bracket) and runs preview_bracket
    r_prev = worker.render("lib/bracket", {"width": 10.0}, include_preview=True)
    assert len(mod.CREATE_CALLS) == 1
    assert len(mod.PREVIEW_CALLS) == 1
    assert r_prev["reference_part_ids"] == ["/Bracket/Reference"]
    assert r_prev["bbox"]["dx"] == 10.0 and r_prev["bbox"]["dy"] == 10.0 and r_prev["bbox"]["dz"] == 5.0

    # 3. Export never includes preview geometry or calls preview_bracket
    out_step = tmp_path / "bracket.step"
    worker.export("lib/bracket", {"width": 10.0}, "step", str(out_step))
    assert len(mod.PREVIEW_CALLS) == 1
    assert len(exported) == 1 and getattr(exported[0], "kind", None) == "part"

    # 4. Tier 1 script separates show() from show_reference() in render & export
    r_script = worker.render("lib/script_ref", {}, include_preview=True)
    assert r_script["reference_part_ids"] == ["/Script Ref/Ref Extrusion"]
    assert r_script["bbox"]["dx"] == 10.0
    exported.clear()
    worker.export("lib/script_ref", {}, "step", str(tmp_path / "script.step"))
    assert len(exported) == 1 and getattr(exported[0], "kind", None) == "script_part"


def test_iterable_color_parsed_for_reference_parts() -> None:
    class _IterableColor:
        def __iter__(self):
            return iter((0.35, 0.62, 0.85, 0.28))

    class _Shape:
        def __init__(self, label: str, color: object = None) -> None:
            self.label = label
            self.color = color
            self.wrapped = object()

    parts = tessellate.collect_named_parts(
        [_Shape("Panel", _IterableColor()), _Shape("Bar", None), _Shape("Magnet", (0.55, 0.58, 0.64))],
        "Reference",
        is_reference=True,
    )
    assert [(n, col, a, r) for n, _, col, a, r in parts] == [
        ("Panel", "#599ed9", 0.28, True),
        ("Bar", tessellate.DEFAULT_REFERENCE_HEX, tessellate.DEFAULT_REFERENCE_ALPHA, True),
        # The standard gray given as a colour without an alpha: solid, for parts that sit in a pocket.
        ("Magnet", tessellate.DEFAULT_REFERENCE_HEX, 1.0, True),
    ]


def test_preview_edge_cases_and_script_isolation(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, cad_available: None
) -> None:
    import sys
    import types

    from slidercad_worker import state as state_mod

    class _FakeShape:
        def __init__(self, kind: str = "part", label: str = "") -> None:
            self.kind = kind
            self.label = label
            self.color = None
            self.wrapped = object()

    class _FakeBuilder:
        def __init__(self, part: object) -> None:
            self.part = part

    class _FakeCompound:
        def __init__(self, children: list[object]) -> None:
            self.children = children
            self.label = ""
            self.color = None

    def fake_tess(shp: object, _tag: str):
        kind = getattr(shp, "kind", "part")
        if kind == "ref":
            bb = {"xmin": -50.0, "xmax": 50.0, "ymin": -50.0, "ymax": 50.0, "zmin": -20.0, "zmax": 20.0}
        elif kind == "bad_ref":
            raise RuntimeError("tessellation boom")
        else:
            bb = {"xmin": 0.0, "xmax": 10.0, "ymin": 0.0, "ymax": 10.0, "zmin": 0.0, "zmax": 5.0}
        return {"vertices": "", "triangles": "", "normals": "", "edges": ""}, bb

    monkeypatch.setattr(tessellate, "_tessellate_shape", fake_tess)
    monkeypatch.setattr(
        tessellate,
        "unwrap_shape",
        lambda obj: (
            obj.part if hasattr(obj, "part") else (obj.shape if isinstance(obj, tessellate.CapturedShape) else obj)
        ),
    )

    exported: list[object] = []
    fake_b3d = types.ModuleType("build123d")
    fake_b3d.Compound = _FakeCompound
    fake_b3d.Shape = _FakeShape
    fake_b3d.BuildPart = _FakeBuilder
    fake_b3d.export_step = lambda obj, path: exported.append(obj) or Path(path).write_text("STEP")
    monkeypatch.setitem(sys.modules, "build123d", fake_b3d)

    lib1 = tmp_path / "lib1"
    lib2 = tmp_path / "lib2"
    (lib1 / "helpers").mkdir(parents=True)
    (lib1 / "helpers" / "ctx.py").write_text("CTX_VAL = 42\n", encoding="utf-8")
    (lib2 / "other").mkdir(parents=True)
    (lib2 / "other" / "other.py").write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class OtherParams:\n"
        "    x: float = 1.0\n"
        "def create_other(params: OtherParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    # 1. Cross-library last_build reuse activates lib1 before preview_<stem>
    (lib1 / "part_a").mkdir(parents=True)
    (lib1 / "part_a" / "part_a.py").write_text(
        "from dataclasses import dataclass\n"
        "from build123d import Shape\n"
        "@dataclass\n"
        "class PartAParams:\n"
        "    w: float = 10.0\n"
        "def create_part_a(params: PartAParams):\n"
        "    return Shape('part', 'Main')\n"
        "def preview_part_a(params: PartAParams):\n"
        "    from helpers.ctx import CTX_VAL\n"
        "    return Shape('ref', f'Ctx_{CTX_VAL}')\n",
        encoding="utf-8",
    )

    # 2. Failing preview_<stem> still renders printable part with preview_warning
    (lib1 / "bad_prev").mkdir(parents=True)
    (lib1 / "bad_prev" / "bad_prev.py").write_text(
        "from dataclasses import dataclass\n"
        "from build123d import Shape\n"
        "@dataclass\n"
        "class BadPrevParams:\n"
        "    w: float = 10.0\n"
        "def create_bad_prev(params: BadPrevParams):\n"
        "    return Shape('part', 'Main')\n"
        "def preview_bad_prev(params: BadPrevParams):\n"
        "    raise ValueError('bad preview math')\n",
        encoding="utf-8",
    )

    # 3. Tier 1 script using run_model(..., preview=...) excludes preview from export
    (lib1 / "runner_script.py").write_text(
        "from build123d import Shape\n"
        "from slidercad import run_model\n"
        "p = Shape('part', 'Part')\n"
        "r = Shape('ref', 'RefWall')\n"
        "run_model(p, 'runner_script', preview=r)\n",
        encoding="utf-8",
    )

    # 4. Tier 1 script calling show_reference(ref_builder.part) without show() skips ref_builder in fallback
    (lib1 / "ref_only.py").write_text(
        "from build123d import Shape, BuildPart\n"
        "from slidercad import show_reference\n"
        "ref_shape = Shape('ref', 'Wall')\n"
        "ref_builder = BuildPart(ref_shape)\n"
        "show_reference(ref_builder.part)\n",
        encoding="utf-8",
    )

    # 5. Tier 1 script calling show_reference() inside a helper function (hidden from AST)
    (lib1 / "helper_ref.py").write_text(
        "from build123d import Shape\n"
        "from ocp_vscode import show\n"
        "from slidercad import show_reference\n"
        "def _emit_ctx():\n"
        "    show_reference({'Wall': Shape('ref')})\n"
        "part = Shape('part', 'Part')\n"
        "show(part)\n"
        "_emit_ctx()\n",
        encoding="utf-8",
    )

    worker = state_mod.WorkerState(
        [
            {"id": "lib1", "name": "Lib1", "path": str(lib1)},
            {"id": "lib2", "name": "Lib2", "path": str(lib2)},
        ]
    )
    assert worker.models["lib1/runner_script"].get("has_preview") is True
    assert worker.models["lib1/helper_ref"].get("has_preview") is None

    # Cross-library last_build reuse
    r_no = worker.render("lib1/part_a", {"w": 10.0}, include_preview=False)
    assert r_no["ok"] is True
    worker.get_schema("lib2/other")  # activates lib2
    r_yes = worker.render("lib1/part_a", {"w": 10.0}, include_preview=True)
    assert r_yes["ok"] is True
    assert r_yes["reference_part_ids"] == ["/Part A/Ctx_42"]
    assert "preview_warning" not in r_yes

    # Failing preview_<stem>
    r_bad = worker.render("lib1/bad_prev", {"w": 10.0}, include_preview=True)
    assert r_bad["ok"] is True
    assert r_bad["has_preview"] is True
    assert "reference_part_ids" not in r_bad
    assert "bad preview math" in r_bad["preview_warning"]
    assert "ValueError: bad preview math" in r_bad["preview_traceback"]
    assert "preview_bad_prev" in r_bad["preview_traceback"]

    # run_model(..., preview=...) export isolation
    r_run = worker.render("lib1/runner_script", {}, include_preview=True)
    assert r_run["reference_part_ids"] == ["/Runner Script/RefWall"]
    assert r_run["bbox"]["dx"] == 10.0
    exported.clear()
    worker.export("lib1/runner_script", {}, "step", str(tmp_path / "runner.step"))
    assert len(exported) == 1 and getattr(exported[0], "kind", None) == "part"

    # show_reference() without show() must not export reference shape
    with pytest.raises(Exception, match="no build123d geometry"):
        worker.render("lib1/ref_only", {}, include_preview=True)

    # Hidden show_reference() inside helper reports has_preview=True even when include_preview=False
    r_helper_off = worker.render("lib1/helper_ref", {}, include_preview=False)
    assert r_helper_off["has_preview"] is True
    assert "reference_part_ids" not in r_helper_off
    r_helper_on = worker.render("lib1/helper_ref", {}, include_preview=True)
    assert r_helper_on["reference_part_ids"] == ["/Helper Ref/Wall"]

    # Empty printable geometry must fail even when preview_result is non-empty
    with pytest.raises(ValueError, match="no geometry"):
        tessellate.tessellate_result(
            [],
            "EmptyPart",
            preview_result=_FakeShape("ref", "Wall"),
        )

    # Compound color propagates to uncolored children in collect_named_parts
    comp = _FakeCompound([_FakeShape("ref", "Rail"), _FakeShape("ref", "Nut")])
    comp.color = (0.2, 0.5, 0.8, 0.4)
    comp_parts = tessellate.collect_named_parts(comp, "Reference", is_reference=True)
    assert [(n, col, a, r) for n, _, col, a, r in comp_parts] == [
        ("Rail", "#3380cc", 0.4, True),
        ("Nut", "#3380cc", 0.4, True),
    ]
