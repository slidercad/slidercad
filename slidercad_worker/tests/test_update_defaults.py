from __future__ import annotations

import hashlib
import json
import os
import time
from pathlib import Path

import pytest
from conftest import http_request, running_worker_server

from slidercad_worker import errors, source_edit
from slidercad_worker.state import WorkerState


def test_bom_file_discovery_and_line1_default_update_preserves_bom(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    model_dir = lib_dir / "models" / "bom_part"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "bom_part.py"

    # Put a dataclass field on line 1 right after the 3-byte UTF-8 BOM to exercise bom_len offset math,
    # plus a multi-line param() field on subsequent lines.
    src = (
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BomPartParams:\n"
        "    width: float = 10.0\n"
        "    height: float = 20.0\n"
        "def create_bom_part(params: BomPartParams):\n"
        "    return None\n"
    )
    # Also test a BOM script with a dataclass field literal directly on line 1 to exercise bom_len offset math
    line1_py = model_dir / "line1_bom.py"
    line1_src = (
        "class Line1BomParams: val: float = 5.0\n"
        "import dataclasses\n"
        "Line1BomParams = dataclasses.dataclass(Line1BomParams)\n"
        "def create_line1_bom(params: Line1BomParams): return None\n"
    )
    py_path.write_bytes(b"\xef\xbb\xbf" + src.encode("utf-8"))
    line1_py.write_bytes(b"\xef\xbb\xbf" + line1_src.encode("utf-8"))

    state = WorkerState([{"id": "demo", "name": "Demo", "path": str(lib_dir)}])
    models, _ = state.discover_models()
    by_id = {m["id"]: m for m in models}
    assert "demo/models/bom_part" in by_id
    assert by_id["demo/models/bom_part"]["parametric"] is True

    # Dry-run preview
    preview = state.update_defaults("demo/models/bom_part", {"width": 15.5, "height": 25.0}, dry_run=True)
    assert preview["ok"] is True
    assert preview["sha256"] == hashlib.sha256(py_path.read_bytes()).hexdigest()
    assert len(preview["changes"]) == 2
    assert preview["changes"][0]["old_literal"] == "10.0"
    assert preview["changes"][0]["new_literal"] == "15.5"

    # Apply with matching SHA-256
    applied = state.update_defaults(
        "demo/models/bom_part",
        {"width": 15.5, "height": 25.0},
        dry_run=False,
        expected_sha256=preview["sha256"],
    )
    assert applied["ok"] is True
    assert applied["updated"] == 2
    updated_bytes = py_path.read_bytes()
    assert updated_bytes.startswith(b"\xef\xbb\xbf")
    assert "width: float = 15.5" in updated_bytes.decode("utf-8-sig")
    assert "height: float = 25.0" in updated_bytes.decode("utf-8-sig")

    # Line-1 offset check with BOM
    line1_preview = state.update_defaults("demo/models/bom_part/line1_bom", {"val": 9.25}, dry_run=True)
    assert line1_preview["ok"] is True
    assert len(line1_preview["changes"]) == 1
    assert line1_preview["changes"][0]["line"] == 1
    assert line1_preview["changes"][0]["old_literal"] == "5.0"
    assert line1_preview["changes"][0]["new_literal"] == "9.25"
    line1_apply = state.update_defaults(
        "demo/models/bom_part/line1_bom",
        {"val": 9.25},
        dry_run=False,
        expected_sha256=line1_preview["sha256"],
    )
    assert line1_apply["ok"] is True
    assert line1_apply["updated"] == 1
    assert line1_py.read_bytes().startswith(b"\xef\xbb\xbfclass Line1BomParams: val: float = 9.25\n")


def test_update_defaults_requires_expected_sha256_on_apply(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    model_dir = lib_dir / "models" / "lock_part"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "lock_part.py"
    py_path.write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class LockPartParams:\n"
        "    thickness: float = 3.0\n"
        "    computed: float = 1.0 + 2.0\n"
        "def create_lock_part(params: LockPartParams):\n"
        "    return None\n",
        encoding="utf-8",
    )
    original = py_path.read_text(encoding="utf-8")

    with running_worker_server(
        libraries=[{"id": "demo", "name": "Demo", "path": str(lib_dir)}],
        auth_token="tok",
    ) as (_state, token, port):
        auth = {"Authorization": f"Bearer {token}"}

        # 1. Missing expected_sha256 with dry_run=False -> HTTP 400
        status, _, raw = http_request(
            port,
            "POST",
            "/models/demo%2Fmodels%2Flock_part/update-defaults",
            headers=auth,
            body={"dry_run": False, "params": {"thickness": 5.0}},
        )
        assert status == 400
        resp = json.loads(raw)
        assert resp["ok"] is False
        assert "expected_sha256" in resp["error"]
        assert py_path.read_text(encoding="utf-8") == original

        # 2. Stale expected_sha256 -> ok=False, file untouched
        status, _, raw = http_request(
            port,
            "POST",
            "/models/demo%2Fmodels%2Flock_part/update-defaults",
            headers=auth,
            body={"dry_run": False, "expected_sha256": "deadbeef", "params": {"thickness": 5.0}},
        )
        assert json.loads(raw)["ok"] is False
        assert py_path.read_text(encoding="utf-8") == original

        # 3. Unsupported non-literal field preserves unsupported diagnostics
        status, _, raw = http_request(
            port,
            "POST",
            "/models/demo%2Fmodels%2Flock_part/update-defaults",
            headers=auth,
            body={"dry_run": False, "params": {"computed": 9.0}},
        )
        bad_resp = json.loads(raw)
        assert bad_resp["ok"] is False
        assert len(bad_resp["unsupported"]) == 1
        assert bad_resp["unsupported"][0]["path"] == "computed"
        assert py_path.read_text(encoding="utf-8") == original


def test_replace_with_retry_recovers_from_transient_permission_errors(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    src = tmp_path / "src.tmp"
    dst = tmp_path / "dst.py"
    src.write_text("new", encoding="utf-8")
    dst.write_text("old", encoding="utf-8")

    real_replace = os.replace
    attempts = {"count": 0}

    def flaky_replace(a: Path, b: Path) -> None:
        attempts["count"] += 1
        if attempts["count"] <= 2:
            raise PermissionError("WinError 5: Access is denied")
        real_replace(a, b)

    monkeypatch.setattr(os, "replace", flaky_replace)
    monkeypatch.setattr(time, "sleep", lambda _s: None)

    source_edit._replace_with_retry(src, dst, attempts=5, initial_delay=0.001)
    assert attempts["count"] == 3
    assert dst.read_text(encoding="utf-8") == "new"

    # Exhausting retries raises PermissionError
    src2 = tmp_path / "src2.tmp"
    src2.write_text("newer", encoding="utf-8")

    def always_fail(_a: Path, _b: Path) -> None:
        raise PermissionError("locked")

    monkeypatch.setattr(os, "replace", always_fail)
    with pytest.raises(PermissionError):
        source_edit._replace_with_retry(src2, dst, attempts=3, initial_delay=0.001)


def test_update_defaults_preserves_tuple_literals(tmp_path: Path) -> None:
    assert source_edit.format_python_literal(()) == "()"
    assert source_edit.format_python_literal((5.0,)) == "(5.0,)"
    assert source_edit.format_python_literal((3.0, 4.0)) == "(3.0, 4.0)"
    assert source_edit.format_python_literal([3.0, 4.0]) == "[3.0, 4.0]"

    lib_dir = tmp_path / "lib"
    model_dir = lib_dir / "models" / "tuple_part"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "tuple_part.py"
    py_path.write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class TuplePartParams:\n"
        "    coords: tuple[float, ...] = (\n"
        "        1.0,\n"
        "        2.0,\n"
        "    )\n"
        "    single: tuple[float, ...] = (1.0, 2.0)\n"
        "    empty_tup: tuple[float, ...] = (1.0, 2.0)\n"
        "def create_tuple_part(params: TuplePartParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "demo", "name": "Demo", "path": str(lib_dir)}])
    preview = state.update_defaults(
        "demo/models/tuple_part",
        {"coords": [3.0, 4.0], "single": [5.0], "empty_tup": []},
        dry_run=True,
    )
    assert preview["ok"] is True
    by_path = {c["path"]: c for c in preview["changes"]}
    assert by_path["coords"]["new_literal"] == "(3.0, 4.0)"
    assert by_path["single"]["new_literal"] == "(5.0,)"
    assert by_path["empty_tup"]["new_literal"] == "()"

    applied = state.update_defaults(
        "demo/models/tuple_part",
        {"coords": [3.0, 4.0], "single": [5.0], "empty_tup": []},
        dry_run=False,
        expected_sha256=preview["sha256"],
    )
    assert applied["ok"] is True
    assert applied["updated"] == 3
    text = py_path.read_text(encoding="utf-8")
    assert "coords: tuple[float, ...] = (3.0, 4.0)" in text
    assert "single: tuple[float, ...] = (5.0,)" in text
    assert "empty_tup: tuple[float, ...] = ()" in text


def test_update_defaults_partial_apply_with_external_component(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    comp_dir = lib_dir / "components"
    comp_dir.mkdir(parents=True)
    comp_path = comp_dir / "pull_tab.py"
    comp_src = (
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class PullTabParams:\n"
        "    enabled: bool = True\n"
        "    length: float = 12.0\n"
    )
    comp_path.write_text(comp_src, encoding="utf-8")

    model_dir = lib_dir / "models" / "can_lid"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "can_lid.py"
    py_src = (
        "from dataclasses import dataclass, field\n"
        "from components.pull_tab import PullTabParams\n"
        "@dataclass\n"
        "class CanLidParams:\n"
        "    diameter: float = 65.0\n"
        "    pull_tab: PullTabParams = field(default_factory=PullTabParams)\n"
        "def create_can_lid(params: CanLidParams):\n"
        "    return None\n"
    )
    py_path.write_text(py_src, encoding="utf-8")

    state = WorkerState([{"id": "demo", "name": "Demo", "path": str(lib_dir)}])

    # 1. Only external component field changed -> fails closed
    only_ext = state.update_defaults(
        "demo/models/can_lid",
        {"diameter": 65.0, "pull_tab": {"enabled": True, "length": 18.0}},
        dry_run=False,
        expected_sha256="ignored",
    )
    assert only_ext["ok"] is False
    assert only_ext["changes"] == []
    assert len(only_ext["unsupported"]) == 1
    u = only_ext["unsupported"][0]
    assert u["path"] == "pull_tab.length"
    assert u["reason_code"] == "external_component"
    assert u["owner_class"] == "PullTabParams"
    assert u["in_library"] is True
    assert u["source_rel_path"] == "components/pull_tab.py"
    assert u["source_file"] == str(comp_path.resolve())
    assert py_path.read_text(encoding="utf-8") == py_src
    assert comp_path.read_text(encoding="utf-8") == comp_src

    # 2. Mixed local + external component changes -> preview + partial apply succeeds
    preview = state.update_defaults(
        "demo/models/can_lid",
        {"diameter": 54.0, "pull_tab": {"enabled": True, "length": 18.0}},
        dry_run=True,
    )
    assert preview["ok"] is True
    assert len(preview["changes"]) == 1
    assert preview["changes"][0]["path"] == "diameter"
    assert len(preview["unsupported"]) == 1
    assert preview["unsupported"][0]["path"] == "pull_tab.length"

    applied = state.update_defaults(
        "demo/models/can_lid",
        {"diameter": 54.0, "pull_tab": {"enabled": True, "length": 18.0}},
        dry_run=False,
        expected_sha256=preview["sha256"],
    )
    assert applied["ok"] is True
    assert applied["updated"] == 1
    assert len(applied["unsupported"]) == 1
    assert applied["unsupported"][0]["path"] == "pull_tab.length"
    assert "diameter: float = 54.0" in py_path.read_text(encoding="utf-8")
    # External shared component file must remain untouched
    assert comp_path.read_text(encoding="utf-8") == comp_src


def test_update_defaults_base_preset_add_update_remove_and_bom(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    model_dir = lib_dir / "models" / "caddy"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "caddy.py"

    # Model with slidercad import, no @base_preset yet, and UTF-8 BOM
    src = (
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n"
        "\n"
        "@dataclass\n"
        "class CaddyParams:\n"
        "    slots: int = param(4, desc='Number of slots')\n"
        "\n"
        "def create_caddy(params: CaddyParams):\n"
        "    return None\n"
    )
    py_path.write_bytes(b"\xef\xbb\xbf" + src.encode("utf-8"))

    state = WorkerState([{"id": "demo", "name": "Demo", "path": str(lib_dir)}])

    # 1. Preview without base_preset returns empty raw metadata & can_edit=True
    preview0 = state.update_defaults("demo/models/caddy", {}, dry_run=True)
    assert preview0["ok"] is True
    assert preview0["base_preset"] == {"label": "", "description": "", "can_edit": True}
    assert "base_preset_change" not in preview0

    # 2. Validation error when description is non-empty and label is empty
    with pytest.raises(errors.HttpError) as exc_info:
        state.update_defaults(
            "demo/models/caddy",
            {},
            dry_run=True,
            new_base_preset={"label": "   ", "description": "Some desc"},
        )
    assert exc_info.value.status == 400

    # 3. Add @base_preset + update parameter default atomically (preserving BOM)
    preview_add = state.update_defaults(
        "demo/models/caddy",
        {"slots": 6},
        dry_run=True,
        new_base_preset={"label": "2S Shorty 4×1", "description": "Upright pit caddy"},
    )
    assert preview_add["ok"] is True
    assert preview_add["base_preset_change"]["action"] == "add"
    assert len(preview_add["changes"]) == 1

    applied_add = state.update_defaults(
        "demo/models/caddy",
        {"slots": 6},
        dry_run=False,
        expected_sha256=preview_add["sha256"],
        new_base_preset={"label": "2S Shorty 4×1", "description": "Upright pit caddy"},
    )
    assert applied_add["ok"] is True
    assert applied_add["updated"] == 1
    assert applied_add["base_preset_updated"] is True
    assert applied_add["base_preset"] == {
        "label": "2S Shorty 4×1",
        "description": "Upright pit caddy",
        "can_edit": True,
    }
    raw_after_add = py_path.read_bytes()
    assert raw_after_add.startswith(b"\xef\xbb\xbf")
    text_after_add = raw_after_add.decode("utf-8-sig")
    assert "from slidercad import base_preset, group, param" in text_after_add
    assert '@base_preset("2S Shorty 4×1", desc="Upright pit caddy")' in text_after_add

    # Schema reflects newly added @base_preset
    schema = state.get_schema("demo/models/caddy")
    assert schema["base_preset"] == {
        "label": "2S Shorty 4×1",
        "description": "Upright pit caddy",
    }

    # 4. Update existing @base_preset to multi-line (long label+desc) without changing params
    long_desc = "4-pack pinwheel on a 2x2 Gridfinity base with a support-free center finger pull loop"
    preview_upd = state.update_defaults(
        "demo/models/caddy",
        {},
        dry_run=True,
        new_base_preset={"label": "2S Shorty Pinwheel", "description": long_desc},
    )
    assert preview_upd["ok"] is True
    assert preview_upd["base_preset_change"]["action"] == "update"
    assert preview_upd["changes"] == []

    applied_upd = state.update_defaults(
        "demo/models/caddy",
        {},
        dry_run=False,
        expected_sha256=preview_upd["sha256"],
        new_base_preset={"label": "2S Shorty Pinwheel", "description": long_desc},
    )
    assert applied_upd["ok"] is True
    assert applied_upd["updated"] == 0
    assert applied_upd["base_preset_updated"] is True
    schema2 = state.get_schema("demo/models/caddy")
    assert schema2["base_preset"] == {
        "label": "2S Shorty Pinwheel",
        "description": long_desc,
    }

    # 5. Remove @base_preset by clearing both label and description
    preview_rem = state.update_defaults(
        "demo/models/caddy",
        {},
        dry_run=True,
        new_base_preset={"label": "", "description": ""},
    )
    assert preview_rem["base_preset_change"]["action"] == "remove"
    applied_rem = state.update_defaults(
        "demo/models/caddy",
        {},
        dry_run=False,
        expected_sha256=preview_rem["sha256"],
        new_base_preset={"label": "", "description": ""},
    )
    assert applied_rem["ok"] is True
    assert applied_rem["base_preset_updated"] is True
    assert "@base_preset" not in py_path.read_text(encoding="utf-8-sig")
    schema3 = state.get_schema("demo/models/caddy")
    assert "base_preset" not in schema3


def test_update_defaults_base_preset_on_bare_dataclass_inserts_slidercad_import(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    model_dir = lib_dir / "models" / "bare"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "bare.py"
    py_path.write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class BareParams:\n"
        "    width: float = 10.0\n"
        "def create_bare(params: BareParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "demo", "name": "Demo", "path": str(lib_dir)}])
    preview = state.update_defaults(
        "demo/models/bare",
        {"width": 12.0},
        dry_run=True,
        new_base_preset={"label": "Standard Bare", "description": ""},
    )
    assert preview["ok"] is True
    assert preview["base_preset"]["can_edit"] is True
    assert len(preview["changes"]) == 1

    applied = state.update_defaults(
        "demo/models/bare",
        {"width": 12.0},
        dry_run=False,
        expected_sha256=preview["sha256"],
        new_base_preset={"label": "Standard Bare", "description": ""},
    )
    assert applied["ok"] is True
    assert applied["base_preset_updated"] is True
    updated_src = py_path.read_text(encoding="utf-8")
    assert "from slidercad import base_preset\n" in updated_src
    assert '@base_preset("Standard Bare")' in updated_src
    assert state.get_schema("demo/models/bare")["base_preset"] == {"label": "Standard Bare"}


def test_update_defaults_local_nullable_group_toggle_and_subfield_edit(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    model_dir = lib_dir / "models" / "box"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "box.py"
    py_path.write_text(
        "from dataclasses import dataclass, field\n"
        "from slidercad import group, param\n"
        "@dataclass\n"
        "class LidParams:\n"
        "    thickness: float = param(2.0, unit='mm')\n"
        "@dataclass\n"
        "class RimParams:\n"
        "    height: float = param(4.0, unit='mm')\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    lid: LidParams | None = group(LidParams, enabled=False)\n"
        "    rim: RimParams | None = group(RimParams)\n"
        "    raw_opt: LidParams | None = field(default=None)\n"
        "def create_box(params: BoxParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "demo", "name": "Demo", "path": str(lib_dir)}])

    # Toggle lid False->True + edit lid.thickness, toggle rim True->False (omitted enabled=),
    # and verify non-group() raw_opt still reports nullable_group_toggle.
    preview = state.update_defaults(
        "demo/models/box",
        {"lid": {"thickness": 3.5}, "rim": None, "raw_opt": {"thickness": 2.0}},
        dry_run=True,
    )
    assert preview["ok"] is True
    by_path = {c["path"]: c for c in preview["changes"]}
    assert by_path["lid"]["old_literal"] == "enabled=False"
    assert by_path["lid"]["new_literal"] == "enabled=True"
    assert by_path["lid.thickness"]["new_literal"] == "3.5"
    assert by_path["rim"]["old_literal"] == "enabled=True"
    assert by_path["rim"]["new_literal"] == "enabled=False"
    assert [u["path"] for u in preview["unsupported"]] == ["raw_opt"]
    assert preview["unsupported"][0]["reason_code"] == "nullable_group_toggle"

    applied = state.update_defaults(
        "demo/models/box",
        {"lid": {"thickness": 3.5}, "rim": None},
        dry_run=False,
        expected_sha256=preview["sha256"],
    )
    assert applied["ok"] is True
    assert applied["updated"] == 3
    text = py_path.read_text(encoding="utf-8")
    assert "thickness: float = param(3.5, unit='mm')" in text
    assert "lid: LidParams | None = group(LidParams, enabled=True)" in text
    assert "rim: RimParams | None = group(RimParams, enabled=False)" in text


def test_update_defaults_external_component_group_preset_and_params(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    comp_dir = lib_dir / "components" / "gridfinity_base"
    comp_dir.mkdir(parents=True)
    comp_py = comp_dir / "gridfinity_base.py"
    comp_src = (
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class GridfinityBaseParams:\n"
        "    magnets: bool = param(True)\n"
        "    magnet_depth: float = param(2.2)\n"
        "    units_x: int | None = param(None)\n"
        "def create_gridfinity_base(params: GridfinityBaseParams):\n"
        "    return None\n"
    )
    comp_py.write_text(comp_src, encoding="utf-8")
    (comp_dir / "presets.json").write_text(
        json.dumps(
            {
                "presets": {
                    "no_magnets": {
                        "label": "No Magnets",
                        "params": {"magnets": False},
                    }
                },
            }
        ),
        encoding="utf-8",
    )

    model_dir = lib_dir / "models" / "caddy"
    model_dir.mkdir(parents=True)
    py_path = model_dir / "caddy.py"
    py_src = (
        "from dataclasses import dataclass\n"
        "from components.gridfinity_base.gridfinity_base import GridfinityBaseParams\n"
        "from slidercad import group, param\n"
        "@dataclass\n"
        "class CaddyParams:\n"
        "    slots: int = param(4)\n"
        "    gridfinity: GridfinityBaseParams | None = group(\n"
        "        GridfinityBaseParams,\n"
        "        enabled=False,\n"
        '        label="Gridfinity Base",\n'
        "    )\n"
        "def create_caddy(params: CaddyParams):\n"
        "    return None\n"
    )
    py_path.write_bytes(b"\xef\xbb\xbf" + py_src.encode("utf-8"))

    state = WorkerState([{"id": "demo", "name": "Demo", "path": str(lib_dir)}])

    # 1. Enable gridfinity + select preset "no_magnets" + override units_x=3
    p1 = state.update_defaults(
        "demo/models/caddy",
        {
            "slots": 4,
            "gridfinity": {"magnets": False, "magnet_depth": 2.2, "units_x": 3},
        },
        dry_run=True,
        component_presets={"gridfinity": "no_magnets"},
    )
    assert p1["ok"] is True
    assert p1["unsupported"] == []
    by_path1 = {c["path"]: c for c in p1["changes"]}
    assert by_path1["gridfinity"]["new_literal"] == "enabled=True"
    assert by_path1["gridfinity (preset)"]["new_literal"] == '"no_magnets"'
    assert by_path1["gridfinity.units_x"]["new_literal"] == "3"
    assert "gridfinity.magnets" not in by_path1

    a1 = state.update_defaults(
        "demo/models/caddy",
        {
            "slots": 4,
            "gridfinity": {"magnets": False, "magnet_depth": 2.2, "units_x": 3},
        },
        dry_run=False,
        expected_sha256=p1["sha256"],
        component_presets={"gridfinity": "no_magnets"},
    )
    assert a1["ok"] is True
    raw1 = py_path.read_bytes()
    assert raw1.startswith(b"\xef\xbb\xbf")
    text1 = raw1.decode("utf-8-sig")
    assert "enabled=True," in text1
    assert 'preset="no_magnets",' in text1
    assert 'params={"units_x": 3},' in text1
    assert 'label="Gridfinity Base",' in text1
    assert comp_py.read_text(encoding="utf-8") == comp_src

    # Schema reflects component_preset and overridden default
    schema1 = state.get_schema("demo/models/caddy")
    gf1 = next(f for f in schema1["fields"] if f["name"] == "gridfinity")
    assert gf1["component_preset"] == "no_magnets"
    assert schema1["defaults"]["gridfinity"]["units_x"] == 3
    assert schema1["defaults"]["gridfinity"]["magnets"] is False

    # 2. Revert to "base" preset with no overrides -> removes preset= and params=
    p2 = state.update_defaults(
        "demo/models/caddy",
        {
            "slots": 4,
            "gridfinity": {"magnets": True, "magnet_depth": 2.2, "units_x": None},
        },
        dry_run=True,
        component_presets={"gridfinity": "base"},
    )
    assert p2["ok"] is True
    a2 = state.update_defaults(
        "demo/models/caddy",
        {
            "slots": 4,
            "gridfinity": {"magnets": True, "magnet_depth": 2.2, "units_x": None},
        },
        dry_run=False,
        expected_sha256=p2["sha256"],
        component_presets={"gridfinity": "base"},
    )
    assert a2["ok"] is True
    text2 = py_path.read_text(encoding="utf-8-sig")
    assert "preset=" not in text2
    assert "params=" not in text2
    assert "enabled=True," in text2

    # 3. Disable gridfinity -> sets enabled=False
    p3 = state.update_defaults(
        "demo/models/caddy",
        {"slots": 4, "gridfinity": None},
        dry_run=True,
    )
    a3 = state.update_defaults(
        "demo/models/caddy",
        {"slots": 4, "gridfinity": None},
        dry_run=False,
        expected_sha256=p3["sha256"],
    )
    assert a3["ok"] is True
    assert "enabled=False," in py_path.read_text(encoding="utf-8-sig")
    assert comp_py.read_text(encoding="utf-8") == comp_src


def test_update_defaults_omits_hidden_group_fields(tmp_path: Path) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "specs").mkdir(parents=True)
    (lib_dir / "models").mkdir(parents=True)

    (lib_dir / "specs" / "profile.py").write_text(
        "__role__ = 'spec'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class ProfileParams:\n"
        "    slot_width: float = param(6.0)\n"
        "    wall: float = param(2.0)\n",
        encoding="utf-8",
    )
    (lib_dir / "specs" / "profile.presets.json").write_text(
        json.dumps({"presets": {"s30": {"label": "3030", "params": {"slot_width": 8.0, "wall": 3.0}}}}),
        encoding="utf-8",
    )

    py_path = lib_dir / "models" / "bracket.py"
    py_path.write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n"
        "from specs.profile import ProfileParams\n"
        "@dataclass\n"
        "class BracketParams:\n"
        "    length: float = param(40.0)\n"
        '    profile: ProfileParams = group(ProfileParams, preset="s30", show=())\n'
        "def create_bracket(params: BracketParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    preview = state.update_defaults(
        "lib/models/bracket",
        {
            "length": 50.0,
            "profile": {"slot_width": 10.0, "wall": 4.0},
        },
        dry_run=True,
        component_presets={"profile": "s30"},
    )
    assert preview["ok"] is True
    apply_res = state.update_defaults(
        "lib/models/bracket",
        {
            "length": 50.0,
            "profile": {"slot_width": 10.0, "wall": 4.0},
        },
        dry_run=False,
        expected_sha256=preview["sha256"],
        component_presets={"profile": "s30"},
    )
    assert apply_res["ok"] is True
    written = py_path.read_text(encoding="utf-8")
    assert "params=" not in written
    assert 'preset="s30"' in written
    assert "50.0" in written

    # Re-importing the updated model must succeed without ValueError from group(..., show=())
    reloaded = state.get_schema("lib/models/bracket")
    assert reloaded["ok"] is True
    assert reloaded["defaults"]["length"] == 50.0
    assert reloaded["defaults"]["profile"]["slot_width"] == 8.0


def test_update_defaults_omits_implicitly_hidden_default_spec_fields_and_supports_multiple_specs(
    tmp_path: Path,
) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "specs").mkdir(parents=True)
    (lib_dir / "models").mkdir(parents=True)

    (lib_dir / "specs" / "extrusion.py").write_text(
        "__role__ = 'spec'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class ExtrusionParams:\n"
        "    slot_width: float = param(6.0)\n"
        "    profile_width: float = param(20.0)\n",
        encoding="utf-8",
    )
    (lib_dir / "specs" / "extrusion.presets.json").write_text(
        json.dumps(
            {
                "presets": {
                    "s10": {"label": "10 Series", "params": {"slot_width": 6.5, "profile_width": 25.4}},
                    "s15": {"label": "15 Series", "params": {"slot_width": 8.1, "profile_width": 38.1}},
                }
            }
        ),
        encoding="utf-8",
    )

    py_path = lib_dir / "models" / "adapter.py"
    py_path.write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n"
        "from specs.extrusion import ExtrusionParams\n"
        "@dataclass\n"
        "class AdapterParams:\n"
        "    thickness: float = param(4.0)\n"
        '    rail_a: ExtrusionParams = group(ExtrusionParams, preset="s10")\n'
        '    rail_b: ExtrusionParams = group(ExtrusionParams, preset="s10")\n'
        "def create_adapter(params: AdapterParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    # Even if stale/user-scoped field values differ from preset defaults, default-linked specs
    # (no show=/hide=) must NOT dump hidden fields into params={...}.
    preview = state.update_defaults(
        "lib/models/adapter",
        {
            "thickness": 6.0,
            "rail_a": {"slot_width": 9.9, "profile_width": 99.0},
            "rail_b": {"slot_width": 5.5, "profile_width": 15.0},
        },
        dry_run=True,
        component_presets={"rail_a": "s15", "rail_b": "s10"},
    )
    assert preview["ok"] is True
    apply_res = state.update_defaults(
        "lib/models/adapter",
        {
            "thickness": 6.0,
            "rail_a": {"slot_width": 9.9, "profile_width": 99.0},
            "rail_b": {"slot_width": 5.5, "profile_width": 15.0},
        },
        dry_run=False,
        expected_sha256=preview["sha256"],
        component_presets={"rail_a": "s15", "rail_b": "s10"},
    )
    assert apply_res["ok"] is True
    written = py_path.read_text(encoding="utf-8")
    assert "params=" not in written
    assert 'preset="s15"' in written
    assert 'preset="s10"' in written
    assert "6.0" in written

    reloaded = state.get_schema("lib/models/adapter")
    assert reloaded["ok"] is True
    assert reloaded["defaults"]["rail_a"] == {"slot_width": 8.1, "profile_width": 38.1}
    assert reloaded["defaults"]["rail_b"] == {"slot_width": 6.5, "profile_width": 25.4}


def test_update_defaults_preserves_author_pinned_params_on_hidden_spec_and_component_fields(
    tmp_path: Path,
) -> None:
    lib_dir = tmp_path / "lib"
    (lib_dir / "specs").mkdir(parents=True)
    (lib_dir / "components").mkdir(parents=True)
    (lib_dir / "models").mkdir(parents=True)

    (lib_dir / "specs" / "pinned_profile.py").write_text(
        "__role__ = 'spec'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class PinnedProfileParams:\n"
        "    width: float = param()\n"
        "    slot: float = param()\n",
        encoding="utf-8",
    )
    (lib_dir / "specs" / "pinned_profile.presets.json").write_text(
        json.dumps({"presets": {"standard": {"params": {"width": 40.0, "slot": 8.0}}}}),
        encoding="utf-8",
    )
    (lib_dir / "components" / "pinned_fastener.py").write_text(
        "__role__ = 'component'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class PinnedFastenerParams:\n"
        "    head_style: str = param('counterbore')\n"
        "    elongation: float = param(0.0)\n"
        "def create_pinned_fastener(params: PinnedFastenerParams):\n"
        "    return None\n",
        encoding="utf-8",
    )
    (lib_dir / "components" / "pinned_fastener.presets.json").write_text(
        json.dumps(
            {
                "presets": {
                    "heavy": {
                        "label": "Heavy",
                        "params": {"head_style": "countersunk", "elongation": 6.0},
                    }
                }
            }
        ),
        encoding="utf-8",
    )

    py_path = lib_dir / "models" / "pinned_bracket.py"
    py_path.write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n"
        "from specs.pinned_profile import PinnedProfileParams\n"
        "from components.pinned_fastener import PinnedFastenerParams\n"
        "@dataclass\n"
        "class PinnedBracketParams:\n"
        "    height: float = param(20.0)\n"
        '    profile: PinnedProfileParams = group(PinnedProfileParams, preset="standard", params={"width": 45.0})\n'
        '    fastener: PinnedFastenerParams = group(PinnedFastenerParams, params={"head_style": "through"}, hide=("head_style",))\n'
        "def create_pinned_bracket(params: PinnedBracketParams):\n"
        "    return None\n",
        encoding="utf-8",
    )

    state = WorkerState([{"id": "lib", "name": "Lib", "path": str(lib_dir)}])
    initial_schema = state.get_schema("lib/models/pinned_bracket")
    by_name = {f["name"]: f for f in initial_schema["fields"]}
    assert by_name["profile"]["pinned_params"] == {"width": 45.0}
    assert by_name["fastener"]["pinned_params"] == {"head_style": "through"}

    # Moving an unrelated slider and a visible fastener slider must preserve both pinned hidden fields
    overrides = {
        "height": 30.0,
        "profile": {"width": 45.0, "slot": 8.0},
        "fastener": {"head_style": "through", "elongation": 4.0},
    }
    preview = state.update_defaults("lib/models/pinned_bracket", overrides, dry_run=True)
    assert preview["ok"] is True
    changed_paths = [c["path"] for c in preview["changes"]]
    assert "height" in changed_paths
    assert "fastener.elongation" in changed_paths
    # Profile was not modified and must not be rewritten or stripped of params={"width": 45.0}
    assert not any(p.startswith("profile") for p in changed_paths)

    applied = state.update_defaults(
        "lib/models/pinned_bracket",
        overrides,
        dry_run=False,
        expected_sha256=preview["sha256"],
    )
    assert applied["ok"] is True
    written = py_path.read_text(encoding="utf-8")
    assert 'params={"width": 45.0}' in written
    assert '"head_style": "through"' in written
    assert '"elongation": 4.0' in written

    reloaded = state.get_schema("lib/models/pinned_bracket")
    assert reloaded["ok"] is True
    assert reloaded["defaults"]["height"] == 30.0
    assert reloaded["defaults"]["profile"] == {"width": 45.0, "slot": 8.0}
    assert reloaded["defaults"]["fastener"] == {"head_style": "through", "elongation": 4.0}

    # Switching fastener to preset "heavy" (which sets head_style="countersunk") and saving defaults
    # must STILL preserve the hidden pin head_style="through" in source!
    switch_overrides = {
        "height": 30.0,
        "profile": {"width": 45.0, "slot": 8.0},
        "fastener": {"head_style": "through", "elongation": 6.0},
    }
    prev_switch = state.update_defaults(
        "lib/models/pinned_bracket",
        switch_overrides,
        dry_run=True,
        component_presets={"fastener": "heavy"},
    )
    assert prev_switch["ok"] is True
    applied_switch = state.update_defaults(
        "lib/models/pinned_bracket",
        switch_overrides,
        dry_run=False,
        expected_sha256=prev_switch["sha256"],
        component_presets={"fastener": "heavy"},
    )
    assert applied_switch["ok"] is True
    written_switch = py_path.read_text(encoding="utf-8")
    assert 'preset="heavy"' in written_switch
    assert '"head_style": "through"' in written_switch
    reloaded_switch = state.get_schema("lib/models/pinned_bracket")
    assert reloaded_switch["defaults"]["fastener"] == {"head_style": "through", "elongation": 6.0}
