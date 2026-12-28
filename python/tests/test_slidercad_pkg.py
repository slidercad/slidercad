from __future__ import annotations

import importlib
import json
import re
import subprocess
import sys
import types
from dataclasses import MISSING, dataclass, field, fields, make_dataclass
from pathlib import Path
from typing import Any

import pytest

PKG_ROOT = Path(__file__).resolve().parents[1]
if str(PKG_ROOT) not in sys.path:
    sys.path.insert(0, str(PKG_ROOT))

import slidercad
from slidercad import (
    get_exports_dir,
    group,
    param,
    param_list,
    register_libraries,
    run_model,
    show_in_viewer,
)


def test_unknown_export_raises_import_error() -> None:
    with pytest.raises(ImportError, match=r"cannot import name 'no_such_name' from 'slidercad'"):
        from slidercad import no_such_name  # noqa: F401
    assert not hasattr(slidercad, "no_such_name")


def test_version_comes_from_init() -> None:
    # pyproject.toml must not carry a version of its own: hatchling reads __version__, and the
    # app reads it too when it builds the wheel it installs (internal/setup/sdk.go).
    pyproject = (PKG_ROOT / "pyproject.toml").read_text(encoding="utf-8")
    assert re.search(r"(?m)^version\s*=", pyproject) is None
    assert re.search(r'(?m)^dynamic\s*=\s*\["version"\]', pyproject) is not None
    assert re.search(r'(?m)^path\s*=\s*"slidercad/__init__\.py"', pyproject) is not None
    assert re.fullmatch(r"\d+\.\d+\.\d+", slidercad.__version__)


def test_readme_links_are_absolute_for_pypi() -> None:
    readme = (PKG_ROOT / "README.md").read_text(encoding="utf-8")
    links = re.findall(r"\[[^\]]+\]\(([^)]+)\)", readme)
    assert links
    for url in links:
        assert url.startswith("https://"), f"PyPI README link must be absolute https:// URL, got {url!r}"


def test_all_package_modules_carry_apache_spdx_header() -> None:
    py_files = sorted((PKG_ROOT / "slidercad").glob("*.py"))
    assert py_files
    for py_file in py_files:
        head = py_file.read_text(encoding="utf-8").splitlines()[:3]
        assert any("SPDX-License-Identifier: Apache-2.0" in line for line in head), py_file.name


def test_param_param_list_and_group_metadata(tmp_path: Path) -> None:
    comp_dir = tmp_path / "components" / "lip"
    comp_dir.mkdir(parents=True)
    (comp_dir / "lip.py").write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class LipParams:\n"
        "    height: float = param(4.4, unit='mm', min=1.0, max=10.0)\n"
        "    bevel: float = param(0.8, unit='mm')\n",
        encoding="utf-8",
    )
    (comp_dir / "presets.json").write_text(
        json.dumps({"presets": {"tall": {"label": "Tall", "params": {"height": 8.0}}}}),
        encoding="utf-8",
    )

    spec = importlib.util.spec_from_file_location("test_lip_mod", comp_dir / "lip.py")
    assert spec is not None and spec.loader is not None
    lip_mod = importlib.util.module_from_spec(spec)
    sys.modules[spec.name] = lip_mod
    try:
        spec.loader.exec_module(lip_mod)
        LipParams = lip_mod.LipParams

        @dataclass
        class BoxParams:
            width: float = param(
                40.0, label="Width", description="Overall width", unit="mm", min=5.0, max=200.0, step=1.0
            )
            holes: list[float] = param_list(
                lambda: [10.0, 20.0], item_label="Hole", description="Hole positions", unit="mm"
            )
            lip: LipParams = group(LipParams, preset="tall", params={"bevel": 1.2}, description="Top lip")
            optional_lip: LipParams | None = group(LipParams, enabled=False)

        meta_by_name = {f.name: dict(f.metadata) for f in fields(BoxParams)}
        assert meta_by_name["width"] == {
            "label": "Width",
            "description": "Overall width",
            "unit": "mm",
            "min": 5.0,
            "max": 200.0,
            "step": 1.0,
        }
        assert meta_by_name["holes"] == {"item_label": "Hole", "description": "Hole positions", "unit": "mm"}
        assert meta_by_name["lip"] == {
            "description": "Top lip",
            "component_preset": "tall",
            "group_params": {"bevel": 1.2},
        }

        inst = BoxParams()
        assert inst.width == 40.0
        assert inst.holes == [10.0, 20.0]
        assert inst.lip.height == 8.0
        assert inst.lip.bevel == 1.2
        assert inst.optional_lip is None
    finally:
        sys.modules.pop(spec.name, None)


def test_register_libraries_adds_active_root_and_resolves_siblings(tmp_path: Path) -> None:
    provider = tmp_path / "shared-parts"
    (provider / "components" / "tab").mkdir(parents=True)
    (provider / "library.json").write_text(
        json.dumps({"id": "shared_parts", "source": "github.com/example/shared-parts"}),
        encoding="utf-8",
    )
    (provider / "components" / "tab" / "__init__.py").write_text("TAB_W = 12.5\n", encoding="utf-8")

    consumer = tmp_path / "my-lib"
    (consumer / "components" / "local_foot").mkdir(parents=True)
    (consumer / "components" / "local_foot" / "__init__.py").write_text("FOOT_H = 5.0\n", encoding="utf-8")
    (consumer / "library.json").write_text(
        json.dumps({"id": "my_lib", "requires": [{"id": "shared_parts", "source": "github.com/example/shared-parts"}]}),
        encoding="utf-8",
    )
    model_file = consumer / "box" / "box.py"
    model_file.parent.mkdir(parents=True)
    model_file.write_text(
        "from slidercad import register_libraries\n"
        "resolved = register_libraries()\n"
        "from components.local_foot import FOOT_H\n"
        "from shared_parts.components.tab import TAB_W\n"
        "print(f'{FOOT_H}|{TAB_W}|{sorted(resolved.keys())}')\n",
        encoding="utf-8",
    )

    env = dict(**{k: v for k, v in __import__("os").environ.items() if not k.startswith("SLIDERCAD_LIB_")})
    env["PYTHONPATH"] = str(PKG_ROOT)
    env["APPDATA"] = str(tmp_path / "isolated-cfg")
    env["XDG_CONFIG_HOME"] = str(tmp_path / "isolated-cfg")
    proc = subprocess.run(
        [sys.executable, str(model_file)],
        capture_output=True,
        text=True,
        env=env,
        check=False,
    )
    assert proc.returncode == 0, f"stderr:\n{proc.stderr}\nstdout:\n{proc.stdout}"
    assert proc.stdout.strip() == "5.0|12.5|['shared_parts']"


def test_register_libraries_prefers_the_copy_registered_in_slidercad(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    """Two copies of a required library: the one in SliderCAD's config wins over a sibling checkout.

    Before, two matches bound neither, and the model's import failed.
    """
    from slidercad import _library_imports

    manifest = json.dumps({"id": "shared_parts", "source": "github.com/example/shared-parts"})
    downloaded = tmp_path / "downloaded" / "shared-parts"
    checkout = tmp_path / "repos" / "shared-parts"
    for root, width in ((downloaded, "12.5"), (checkout, "99.0")):
        (root / "tab").mkdir(parents=True)
        (root / "library.json").write_text(manifest, encoding="utf-8")
        (root / "tab" / "__init__.py").write_text(f"TAB_W = {width}\n", encoding="utf-8")
    consumer = tmp_path / "repos" / "my-lib"
    consumer.mkdir()
    (consumer / "library.json").write_text(
        json.dumps({"id": "my_lib", "requires": [{"id": "shared_parts", "source": "github.com/example/shared-parts"}]}),
        encoding="utf-8",
    )
    model = consumer / "box.py"
    model.write_text("# model\n", encoding="utf-8")
    config = tmp_path / "config.json"
    config.write_text(json.dumps({"libraries": [{"id": "shared-parts", "path": str(downloaded)}]}), encoding="utf-8")

    monkeypatch.setattr(sys, "path", list(sys.path))
    monkeypatch.setattr("slidercad.libraries._slidercad_config_path", lambda: config)
    for key in [k for k in __import__("os").environ if k.startswith("SLIDERCAD_LIB_")]:
        monkeypatch.delenv(key)
    prev_roots = set(_library_imports._library_roots)
    try:
        resolved = register_libraries(model)
        assert resolved["shared_parts"] == downloaded.resolve()
        assert importlib.import_module("shared_parts.tab").TAB_W == 12.5
    finally:
        _library_imports.uninstall()
        _library_imports._library_roots = frozenset(prev_roots)
        for mod_name in list(sys.modules):
            if mod_name == "shared_parts" or mod_name.startswith("shared_parts."):
                sys.modules.pop(mod_name, None)


def test_register_libraries_keeps_a_namespaced_librarys_own_imports_inside_it(tmp_path: Path) -> None:
    """Standalone runs resolve a provider's plain imports in the provider, as the app does.

    The consumer has its own `standards/hinge`, which the provider's import must not pick up.
    Folder names are arbitrary on purpose: nothing depends on `components` or `specs`.
    """
    provider = tmp_path / "workshop"
    (provider / "standards" / "hinge").mkdir(parents=True)
    (provider / "parts" / "lid").mkdir(parents=True)
    (provider / "library.json").write_text(json.dumps({"id": "workshop"}), encoding="utf-8")
    (provider / "standards" / "hinge" / "__init__.py").write_text("PIN = 3.0\n", encoding="utf-8")
    (provider / "parts" / "lid" / "__init__.py").write_text(
        "from standards.hinge import PIN\ndef pin():\n    import standards.hinge as lazy\n    return lazy.PIN\n",
        encoding="utf-8",
    )

    consumer = tmp_path / "garage"
    (consumer / "standards" / "hinge").mkdir(parents=True)
    (consumer / "standards" / "hinge" / "__init__.py").write_text("PIN = 99.0\n", encoding="utf-8")
    (consumer / "library.json").write_text(
        json.dumps({"id": "garage", "requires": [{"id": "workshop"}]}), encoding="utf-8"
    )
    model_file = consumer / "box" / "box.py"
    model_file.parent.mkdir(parents=True)
    model_file.write_text(
        "from slidercad import register_libraries\n"
        "register_libraries()\n"
        "from standards.hinge import PIN as OWN_PIN\n"
        "from workshop.parts.lid import PIN, pin\n"
        "print(f'{OWN_PIN}|{PIN}|{pin()}')\n",
        encoding="utf-8",
    )

    env = {k: v for k, v in __import__("os").environ.items() if not k.startswith("SLIDERCAD_LIB_")}
    env["PYTHONPATH"] = str(PKG_ROOT)
    env["APPDATA"] = str(tmp_path / "isolated-cfg")
    env["XDG_CONFIG_HOME"] = str(tmp_path / "isolated-cfg")
    proc = subprocess.run([sys.executable, str(model_file)], capture_output=True, text=True, env=env, check=False)
    assert proc.returncode == 0, f"stderr:\n{proc.stderr}\nstdout:\n{proc.stdout}"
    assert proc.stdout.strip() == "99.0|3.0|3.0"


def test_library_root_ignores_folder_names(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    """Where a library starts never depends on what its folders are called.

    The repository holds a `components/` and a `utils/` folder below its root; before, either
    one made its parent the library root.
    """
    from slidercad import libraries as lib_mod

    repo = tmp_path / "repo"
    (repo / ".git").mkdir(parents=True)
    (repo / "cad" / "components").mkdir(parents=True)
    (repo / "cad" / "utils").mkdir(parents=True)
    model = repo / "cad" / "box" / "box.py"
    model.parent.mkdir(parents=True)
    model.write_text("# model\n", encoding="utf-8")
    config = tmp_path / "config.json"
    monkeypatch.setattr(lib_mod, "_slidercad_config_path", lambda: config)

    # Unregistered and undeclared: the repository holding the file.
    assert lib_mod._find_current_library_root(model) == repo.resolve()

    # A library.json declares the library, whatever it contains.
    (repo / "cad" / "library.json").write_text("{}", encoding="utf-8")
    assert lib_mod._find_current_library_root(model) == (repo / "cad").resolve()

    # A library registered in SliderCAD is the same library standalone as in the app.
    config.write_text(
        json.dumps({"libraries": [{"id": "box-only", "path": str(repo / "cad" / "box")}]}), encoding="utf-8"
    )
    assert lib_mod._find_current_library_root(model) == (repo / "cad" / "box").resolve()


def test_sibling_libraries_are_recognised_without_folder_names(tmp_path: Path) -> None:
    """A sibling is a library if it declares one or holds Python near its top, whatever its folders are called."""
    from slidercad.libraries import _looks_like_library

    declared = tmp_path / "declared"
    declared.mkdir()
    (declared / "library.json").write_text("{}", encoding="utf-8")
    grouped = tmp_path / "grouped"
    (grouped / "brackets").mkdir(parents=True)
    (grouped / "brackets" / "shelf.py").write_text("# model\n", encoding="utf-8")
    named_only = tmp_path / "named_only"
    (named_only / "components").mkdir(parents=True)
    (named_only / "models").mkdir()
    (named_only / "utils").mkdir()

    assert _looks_like_library(declared)
    assert _looks_like_library(grouped)
    assert not _looks_like_library(named_only)


def test_register_libraries_never_shadows_slidercad_or_local_modules(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    consumer = tmp_path / "consumer"
    consumer.mkdir(parents=True)
    (consumer / "library.json").write_text(json.dumps({"id": "consumer"}), encoding="utf-8")
    (consumer / "helpers").mkdir(parents=True)
    (consumer / "helpers" / "util.py").write_text("X = 1\n", encoding="utf-8")
    model_file = consumer / "part" / "part.py"
    model_file.parent.mkdir(parents=True)
    model_file.write_text("# model\n", encoding="utf-8")

    collision = tmp_path / "slidercad"
    collision.mkdir(parents=True)
    (collision / "library.json").write_text(json.dumps({"id": "slidercad"}), encoding="utf-8")
    local_collision = tmp_path / "helpers"
    local_collision.mkdir(parents=True)
    (local_collision / "library.json").write_text(json.dumps({"id": "helpers"}), encoding="utf-8")

    monkeypatch.setattr("slidercad.libraries._slidercad_config_path", lambda: tmp_path / "missing-config.json")
    orig_path = list(sys.path)
    try:
        resolved = register_libraries(model_file)
        assert "slidercad" not in resolved
        assert "helpers" not in resolved
        assert str(consumer.resolve()) in sys.path
    finally:
        sys.path[:] = orig_path


def test_register_libraries_is_noop_inside_worker(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    lib = tmp_path / "my-lib"
    sib = tmp_path / "other-lib"
    lib.mkdir(parents=True)
    sib.mkdir(parents=True)
    (lib / "library.json").write_text(json.dumps({"id": "my_lib"}), encoding="utf-8")
    (sib / "library.json").write_text(json.dumps({"id": "other_lib"}), encoding="utf-8")
    model = lib / "box" / "box.py"
    model.parent.mkdir(parents=True)
    model.write_text("# box\n", encoding="utf-8")

    monkeypatch.setattr(sys, "_slidercad_worker", True, raising=False)
    orig_path = list(sys.path)
    try:
        assert register_libraries(model) == {}
        assert str(lib.resolve()) not in sys.path
        assert "other_lib" not in sys.modules
    finally:
        sys.path[:] = orig_path


def test_get_exports_dir_and_run_model(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    lib_root = tmp_path / "my-lib"
    lib_root.mkdir(parents=True)
    (lib_root / "library.json").write_text(json.dumps({"id": "my_lib"}), encoding="utf-8")
    model_file = lib_root / "widget" / "widget.py"
    model_file.parent.mkdir(parents=True)
    model_file.write_text("# widget\n", encoding="utf-8")

    assert get_exports_dir(caller_file=model_file) == lib_root.resolve() / "exports"
    assert get_exports_dir("custom_out", caller_file=model_file) == lib_root.resolve() / "custom_out"
    abs_out = tmp_path / "abs_exports"
    assert get_exports_dir(abs_out, caller_file=model_file) == abs_out

    # show_in_viewer is a safe no-op when neither viewer is installed
    monkeypatch.setitem(sys.modules, "ocp_viewer", None)
    monkeypatch.setitem(sys.modules, "ocp_vscode", None)
    show_in_viewer(object())

    # show_in_viewer delegates to ocp_viewer when present
    shown: list[tuple[tuple[object, ...], dict[str, object]]] = []
    defaults_set: list[dict[str, object]] = []
    fake_viewer = types.ModuleType("ocp_viewer")
    fake_viewer.set_defaults = lambda **kw: defaults_set.append(kw)
    fake_viewer.show = lambda *a, **kw: shown.append((a, kw))
    monkeypatch.setitem(sys.modules, "ocp_viewer", fake_viewer)
    sentinel = object()
    show_in_viewer(sentinel, names=["part"])
    assert defaults_set == [{"orbit_control": True}]
    assert shown == [((sentinel,), {"names": ["part"]})]

    # Fake build123d module to exercise export paths without requiring OpenCASCADE
    fake_b3d = types.ModuleType("build123d")
    exported_calls: list[tuple[str, str]] = []

    def _export_stl(_part: object, path: str) -> None:
        Path(path).write_text("solid fake\nendsolid fake\n", encoding="utf-8")
        exported_calls.append(("stl", path))

    def _export_step(_part: object, path: str) -> None:
        Path(path).write_text("ISO-10303-21;\n", encoding="utf-8")
        exported_calls.append(("step", path))

    class _FakeMesher:
        def add_shape(self, _part: object) -> None:
            pass

        def write(self, path: str) -> None:
            Path(path).write_bytes(b"PK\x03\x04")
            exported_calls.append(("3mf", path))

    fake_b3d.export_stl = _export_stl
    fake_b3d.export_step = _export_step
    fake_b3d.Mesher = _FakeMesher
    monkeypatch.setitem(sys.modules, "build123d", fake_b3d)

    out_files = run_model(
        object(),
        "widget_40mm",
        export=("stl", "step", "3mf"),
        show=False,
        caller_file=model_file,
    )
    assert out_files == [
        lib_root.resolve() / "exports" / "widget_40mm.stl",
        lib_root.resolve() / "exports" / "widget_40mm.step",
        lib_root.resolve() / "exports" / "widget_40mm.3mf",
    ]
    assert all(p.is_file() for p in out_files)
    assert [kind for kind, _ in exported_calls] == ["stl", "step", "3mf"]

    # Single string, case-insensitive, and deduplicated export formats
    exported_calls.clear()
    single_out = run_model(
        object(),
        "widget_40mm",
        export=("STL", "stl", "3mf"),
        show=False,
        caller_file=model_file,
    )
    assert [kind for kind, _ in exported_calls] == ["stl", "3mf"]
    assert len(single_out) == 2

    exported_calls.clear()
    str_out = run_model(object(), "widget_str", export="3mf", show=False, caller_file=model_file)
    assert str_out == [lib_root.resolve() / "exports" / "widget_str.3mf"]

    with pytest.raises(ValueError, match=r"Unknown export format 'obj'; valid formats: stl, step, 3mf"):
        run_model(object(), "widget_bad", export="obj", show=False, caller_file=model_file)

    with pytest.raises(TypeError, match="export must be a format string or iterable"):
        run_model(object(), "widget_bad", export=True, show=False, caller_file=model_file)  # type: ignore[arg-type]

    with pytest.raises(TypeError):
        run_model(object(), "widget_bad", stl=True, show=False, caller_file=model_file)  # type: ignore[call-arg]

    with pytest.raises(TypeError):
        run_model(object(), "widget_bad", threemf=True, show=False, caller_file=model_file)  # type: ignore[call-arg]

    with pytest.raises(TypeError):
        run_model(object(), "widget_bad", show_part=False, caller_file=model_file)  # type: ignore[call-arg]


def test_group_show_and_hide_field_scoping() -> None:
    @dataclass
    class Sub:
        a: int = 1
        b: int = 2
        c: int = 3
        _internal: int = 99

    f_default = group(Sub)
    assert "hidden_fields" not in f_default.metadata

    f_show = group(Sub, show=("a", "c"))
    assert f_show.metadata["hidden_fields"] == ("b",)

    f_hide = group(Sub, hide=("b",))
    assert f_hide.metadata["hidden_fields"] == ("b",)

    f_hide_empty = group(Sub, hide=())
    assert f_hide_empty.metadata["hidden_fields"] == ()

    f_empty = group(Sub, show=())
    assert f_empty.metadata["hidden_fields"] == ("a", "b", "c")

    with pytest.raises(ValueError, match="either 'show' or 'hide'"):
        group(Sub, show=("a",), hide=("b",))

    with pytest.raises(ValueError, match=r"Unknown field.*valid fields: a, b, c"):
        group(Sub, show=("a", "missing"))

    with pytest.raises(ValueError, match="Unknown field"):
        group(Sub, hide=("_internal",))

    with pytest.raises(ValueError, match="requires a dataclass factory"):
        group(dict, show=("a",))

    with pytest.raises(ValueError, match="requires a dataclass factory"):
        group(lambda: None, hide=("a",))

    with pytest.raises(TypeError, match=r"not a string.*show=\('a',\)"):
        group(Sub, show="a")  # type: ignore[arg-type]

    with pytest.raises(TypeError, match=r"not a string.*hide=\('b',\)"):
        group(Sub, hide="b")  # type: ignore[arg-type]

    # Pinning a hidden field in params= is allowed so authors can fix constants and hide their sliders
    f_pinned_hidden = group(Sub, show=("a",), params={"b": 5})
    assert f_pinned_hidden.metadata["hidden_fields"] == ("b", "c")
    assert f_pinned_hidden.default_factory().b == 5  # type: ignore[misc]


@dataclass
class _Tip:
    length: float = 1.0


@dataclass
class _Arm:
    width: float = 2.0
    tip: _Tip = field(default_factory=_Tip)
    spare: _Tip | None = None


@dataclass
class _Rig:
    arm: _Arm | None = group(_Arm, enabled=False, params={"width": 9.0, "tip": {"length": 7.0}})


def test_group_params_switch_on_a_group_inside_with_its_own_params() -> None:
    built = group(_Rig, params={"arm": {"tip": {"length": 8.0}}}).default_factory()  # type: ignore[misc]
    assert built.arm == _Arm(9.0, _Tip(8.0))


def test_group_params_rejects_what_it_would_leave_out() -> None:
    built = group(_Arm, params={"tip": {"length": 3}, "spare": {"length": 4}}).default_factory()  # type: ignore[misc]
    assert (built.tip, built.spare) == (_Tip(3.0), _Tip(4.0))
    assert group(_Arm, params={"spare": None}).default_factory().spare is None  # type: ignore[misc]

    for enabled in (True, False):  # a group that starts off is checked too
        with pytest.raises(
            ValueError, match=r"group\(_Arm, params=\.\.\.\): widht \(valid fields: spare, tip, width\)"
        ):
            group(_Arm, enabled=enabled, params={"widht": 3})
    with pytest.raises(ValueError, match=r"group\(_Arm, params=\.\.\.\): tip\.lenght \(valid fields: length\)"):
        group(_Arm, params={"tip": {"lenght": 3}})
    for name, value, kind in (("tip", "long", "str"), ("spare", _Tip(3.0), "_Tip")):
        with pytest.raises(TypeError, match=rf"'{name}' is a group, so it takes a dict of its fields, not {kind}"):
            group(_Arm, params={name: value})


def test_show_reference_and_run_model_preview(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    from slidercad import DEFAULT_REFERENCE_COLOR, runner, show_reference

    class _Shape:
        def __init__(self, label: str = "") -> None:
            self.label = label
            self.color = None

    part = _Shape("Part")
    ref = _Shape("Ref Extrusion")

    captured: list[tuple[tuple[object, ...], dict[str, object]]] = []
    prev = runner._set_reference_capture(lambda *objs, **kw: captured.append((objs, kw)))
    try:
        show_reference(ref, names=["Ref Extrusion"])
    finally:
        runner._set_reference_capture(prev)
    assert captured == [((ref,), {"names": ["Ref Extrusion"], "colors": None})]

    shown: list[tuple[tuple[object, ...], dict[str, object]]] = []
    monkeypatch.setattr(runner, "show_in_viewer", lambda *objs, **kw: shown.append((objs, kw)))
    show_reference(ref)
    assert shown == [((ref,), {"names": None, "colors": [DEFAULT_REFERENCE_COLOR]})]

    lib_root = tmp_path / "lib"
    lib_root.mkdir()
    (lib_root / "library.json").write_text(json.dumps({"id": "lib"}), encoding="utf-8")
    model_file = lib_root / "m.py"
    model_file.write_text("# m\n", encoding="utf-8")

    exported_objs: list[object] = []
    fake_b3d = types.ModuleType("build123d")
    fake_b3d.export_stl = lambda obj, p: exported_objs.append(obj) or Path(p).write_text("stl")
    monkeypatch.setitem(sys.modules, "build123d", fake_b3d)

    shown.clear()
    run_model(part, "m_test", preview=ref, export="stl", show=True, caller_file=model_file)
    assert exported_objs == [part]
    assert shown == [((part, ref), {"colors": [None, DEFAULT_REFERENCE_COLOR]})]
    # Must not mutate the caller's preview shape in place
    assert ref.color is None

    # Standalone show_reference flattens nested lists so *objs and colors align 1:1
    ref_a = _Shape("A")
    ref_b = _Shape("B")
    shown.clear()
    show_reference([ref_a, None, ref_b])
    assert shown == [((ref_a, ref_b), {"names": None, "colors": [DEFAULT_REFERENCE_COLOR, DEFAULT_REFERENCE_COLOR]})]

    # Standalone run_model with list, dict, or Compound preview passes colors without mutating shapes
    ref_list_1 = _Shape("L1")
    ref_list_2 = _Shape("L2")
    ref_list_2.color = (0.2, 0.5, 0.9, 0.4)
    shown.clear()
    run_model(part, "m_test", preview=[ref_list_1, ref_list_2], show=True, caller_file=model_file)
    assert shown == [
        ((part, ref_list_1, ref_list_2), {"colors": [None, DEFAULT_REFERENCE_COLOR, (0.2, 0.5, 0.9, 0.4)]})
    ]
    assert ref_list_1.color is None

    ref_dict_1 = _Shape()
    shown.clear()
    run_model(part, "m_test", preview={"Wall": ref_dict_1}, show=True, caller_file=model_file)
    assert shown == [((part, ref_dict_1), {"names": ["Part", "Wall"], "colors": [None, DEFAULT_REFERENCE_COLOR]})]
    assert ref_dict_1.color is None

    # Inside SliderCAD capture hook, run_model routes preview through show_reference only
    shown.clear()
    captured.clear()
    prev = runner._set_reference_capture(lambda *objs, **kw: captured.append((objs, kw)))
    try:
        run_model(part, "m_test", preview=ref, show=True, caller_file=model_file)
    finally:
        runner._set_reference_capture(prev)
    assert shown == [((part,), {})]
    assert captured == [((ref,), {"names": None, "colors": None})]


def test_nested_register_libraries_via_aliases_keeps_consumer_root_isolated(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    from slidercad import _library_imports

    consumer = tmp_path / "a" / "consumer"
    provider = tmp_path / "b" / "provider"
    (consumer / "specs").mkdir(parents=True)
    (provider / "specs").mkdir(parents=True)
    (provider / "components").mkdir(parents=True)

    (consumer / "library.json").write_text(json.dumps({"id": "consumer"}), encoding="utf-8")
    (provider / "library.json").write_text(json.dumps({"id": "provider"}), encoding="utf-8")
    (consumer / "specs" / "disc.py").write_text("VALUE = 'consumer-disc'\n", encoding="utf-8")
    (provider / "specs" / "disc.py").write_text("VALUE = 'provider-disc'\n", encoding="utf-8")
    (provider / "components" / "base.py").write_text(
        "from slidercad import register_libraries\nregister_libraries(__file__)\nfrom specs.disc import VALUE\n",
        encoding="utf-8",
    )
    consumer_model = consumer / "my_bin.py"
    consumer_model.write_text("# consumer\n", encoding="utf-8")

    monkeypatch.setattr(sys, "path", list(sys.path))
    # Without this, the developer's own SliderCAD config.json supplies extra libraries.
    monkeypatch.setattr("slidercad.libraries._slidercad_config_path", lambda: tmp_path / "missing-config.json")
    prev_roots = set(_library_imports._library_roots)
    try:
        register_libraries(consumer_model, aliases={"provider": provider})
        base = importlib.import_module("provider.components.base")
        assert base.VALUE == "provider-disc"
        assert str(provider.resolve()) not in sys.path
        assert _library_imports._norm(consumer.resolve()) in _library_imports._library_roots
    finally:
        _library_imports.uninstall()
        _library_imports._library_roots = frozenset(prev_roots)
        for mod_name in list(sys.modules):
            if mod_name in {"provider", "specs"} or mod_name.startswith(("provider.", "specs.")):
                sys.modules.pop(mod_name, None)


def _load_spec_module(tmp_path: Path, presets: dict[str, object]) -> types.ModuleType:
    """Write a two-field `magnet` spec beside its presets.json and import it."""
    spec_dir = tmp_path / "specs" / "magnet"
    spec_dir.mkdir(parents=True)
    (spec_dir / "magnet.py").write_text(
        "from __future__ import annotations\n"
        "__role__ = 'spec'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "@dataclass\n"
        "class MagnetParams:\n"
        "    diameter: float = param(unit='mm', min=2.0)\n"
        "    thickness: float = param(unit='mm', min=1.0)\n",
        encoding="utf-8",
    )
    (spec_dir / "presets.json").write_text(json.dumps({"presets": presets}), encoding="utf-8")
    module_spec = importlib.util.spec_from_file_location("test_magnet_spec", spec_dir / "magnet.py")
    assert module_spec is not None and module_spec.loader is not None
    module = importlib.util.module_from_spec(module_spec)
    sys.modules[module_spec.name] = module
    module_spec.loader.exec_module(module)
    return module


def test_param_without_a_default_makes_a_required_field(tmp_path: Path) -> None:
    magnet = _load_spec_module(tmp_path, {"disc": {"params": {"diameter": 6, "thickness": 2}}})
    try:
        meta = dict(fields(magnet.MagnetParams)[0].metadata)
        assert meta == {"unit": "mm", "min": 2.0}
        with pytest.raises(TypeError, match="diameter"):
            magnet.MagnetParams()
    finally:
        sys.modules.pop("test_magnet_spec", None)


def test_spec_group_builds_the_named_preset_and_requires_one(tmp_path: Path) -> None:
    mod = _load_spec_module(
        tmp_path,
        {
            "disc": {"params": {"diameter": 6, "thickness": 2}},
            "thin": {"params": {"diameter": 6, "thickness": 1}},
            "partial": {"params": {"diameter": 8}},
        },
    )
    try:

        @dataclass
        class HolderParams:
            magnet: mod.MagnetParams = group(mod.MagnetParams, preset="thin")

        built = HolderParams().magnet
        assert (built.diameter, built.thickness) == (6.0, 1)
        assert isinstance(built.diameter, float)
        assert dict(fields(HolderParams)[0].metadata)["component_preset"] == "thin"

        with pytest.raises(ValueError, match=r"group\(MagnetParams\) needs preset=.*disc, thin, partial"):
            group(mod.MagnetParams)
        for scope in (
            {"show": ("diameter",)},
            {"show": ()},
            {"hide": ()},
            {"params": {"diameter": 7}},
            {"bind": {"diameter": "hole"}},
        ):
            with pytest.raises(ValueError, match="a spec's values are edited in the spec"):
                group(mod.MagnetParams, preset="thin", **scope)
        with pytest.raises(ValueError, match="specs have no Base"):
            group(mod.MagnetParams, preset="base")
        with pytest.raises(ValueError, match="no preset 'missing'"):
            group(mod.MagnetParams, preset="missing")
        with pytest.raises(ValueError, match="Preset 'partial' of spec MagnetParams is missing field.*thickness"):
            group(mod.MagnetParams, preset="partial")
    finally:
        sys.modules.pop("test_magnet_spec", None)


def test_group_params_cannot_choose_the_preset_of_a_spec_inside(tmp_path: Path) -> None:
    mod = _load_spec_module(tmp_path, {"disc": {"params": {"diameter": 6, "thickness": 2}}})
    try:
        # make_dataclass, so that the annotations are the classes: local names would not resolve
        mount_cls = make_dataclass(
            "MountParams",
            [
                ("magnet", mod.MagnetParams, group(mod.MagnetParams, preset="disc")),
                ("spare", mod.MagnetParams | None, group(mod.MagnetParams, preset="disc", enabled=False)),
            ],
        )
        case_cls = make_dataclass("CaseParams", [("mount", mount_cls, field(default_factory=mount_cls))])

        chosen = mod.MagnetParams(diameter=6.0, thickness=2.0)
        for name, value in (("magnet", "disc"), ("spare", "missing"), ("magnet", chosen)):
            with pytest.raises(TypeError, match=rf"cannot choose the preset of spec '{name}' \(MagnetParams\).*bind="):
                group(mount_cls, params={name: value})
        for value in ("disc", {"diameter": 8.0}):
            with pytest.raises(TypeError, match=r"group\(CaseParams, params=\.\.\.\) .* spec 'mount\.magnet'"):
                group(case_cls, params={"mount": {"magnet": value}})

        # A spec's values are edited only in the spec, so not even a complete dict of them will do.
        for name in ("magnet", "spare"):
            for values in ({"diameter": 8.0}, {"diameter": 6.0, "thickness": 2.0}, {}):
                message = (
                    rf"cannot set the values of spec '{name}' \(MagnetParams\).*edited only in the spec.*bind=.*preset="
                )
                with pytest.raises(TypeError, match=message):
                    group(mount_cls, params={name: values})
        assert group(mount_cls, params={"spare": None}).default_factory().spare is None  # type: ignore[misc]
    finally:
        sys.modules.pop("test_magnet_spec", None)


def test_class_presets_sets_spec_role_and_disabled_spec_defaults(tmp_path: Path) -> None:
    from slidercad.class_presets import _fields, load_preset

    _load_spec_module(
        tmp_path,
        {
            "disc": {"params": {"diameter": 6, "thickness": 2}},
            "big": {"params": {"diameter": 10, "thickness": 3}},
        },
    )
    holder_dir = tmp_path / "models" / "holder"
    holder_dir.mkdir(parents=True)
    holder_py = holder_dir / "holder.py"
    holder_py.write_text(
        "from __future__ import annotations\n"
        "from dataclasses import dataclass\n"
        "from slidercad import group\n"
        "from test_magnet_spec import MagnetParams\n"
        "@dataclass\n"
        "class HolderParams:\n"
        "    magnet: MagnetParams | None = group(MagnetParams, preset='disc', enabled=False)\n",
        encoding="utf-8",
    )
    (holder_dir / "presets.json").write_text(
        json.dumps(
            {
                "presets": {
                    "on": {"label": "On", "component_presets": {"magnet": "big"}},
                    "bad_override": {"label": "Bad", "params": {"magnet": {"diameter": 99}}},
                }
            }
        ),
        encoding="utf-8",
    )
    holder_spec = importlib.util.spec_from_file_location("test_holder_mod", holder_py)
    assert holder_spec is not None and holder_spec.loader is not None
    holder_mod = importlib.util.module_from_spec(holder_spec)
    sys.modules[holder_spec.name] = holder_mod
    try:
        holder_spec.loader.exec_module(holder_mod)
        components: dict[str, dict[str, object]] = {}
        schema = _fields(holder_mod.HolderParams, "", set(), components)
        magnet_field = schema[0]
        assert magnet_field["component_role"] == "spec"
        assert magnet_field["component_preset"] == "disc"
        assert magnet_field["group_defaults"] == {"diameter": 6.0, "thickness": 2}
        comp_id = str(magnet_field["component_id"])
        assert components[comp_id]["role"] == "spec"

        loaded_on = load_preset(holder_mod.HolderParams, "on")
        assert loaded_on.magnet is not None
        assert (loaded_on.magnet.diameter, loaded_on.magnet.thickness) == (10.0, 3)

        loaded_bad = load_preset(holder_mod.HolderParams, "bad_override")
        assert loaded_bad.magnet is None
    finally:
        sys.modules.pop("test_holder_mod", None)
        sys.modules.pop("test_magnet_spec", None)


def _load_variant_spec_module(tmp_path: Path, presets: dict[str, object], name: str = "test_screw_spec") -> Any:
    """Write a `machine_screw` spec with a sibling `ScrewHead` group, optional plain field, and optional heads."""
    spec_dir = tmp_path / "specs" / "machine_screw"
    spec_dir.mkdir(parents=True, exist_ok=True)
    (spec_dir / "machine_screw.py").write_text(
        "from __future__ import annotations\n"
        "__role__ = 'spec'\n"
        "from dataclasses import dataclass\n"
        "from slidercad import group, param\n"
        "@dataclass\n"
        "class ScrewHead:\n"
        "    diameter: float = param(unit='mm')\n"
        "    height: float = param(unit='mm')\n"
        "@dataclass\n"
        "class MachineScrewParams:\n"
        "    major_diameter: float = param(unit='mm')\n"
        "    pitch: float | None = param(None, unit='mm')\n"
        "    socket: ScrewHead | None = group(ScrewHead, enabled=False)\n"
        "    flat: ScrewHead | None = group(ScrewHead, enabled=False)\n",
        encoding="utf-8",
    )
    (spec_dir / "presets.json").write_text(json.dumps({"presets": presets}), encoding="utf-8")
    module_spec = importlib.util.spec_from_file_location(name, spec_dir / "machine_screw.py")
    assert module_spec is not None and module_spec.loader is not None
    module = importlib.util.module_from_spec(module_spec)
    sys.modules[name] = module
    module_spec.loader.exec_module(module)
    return module


def test_is_spec_only_matches_the_params_dataclass(tmp_path: Path) -> None:
    from slidercad.params import is_spec

    mod = _load_variant_spec_module(
        tmp_path,
        {"m3": {"label": "M3", "params": {"major_diameter": 3.0}}},
        name="test_screw_is_spec",
    )
    try:
        assert is_spec(mod.MachineScrewParams) is True
        assert is_spec(mod.ScrewHead) is False

        class PlainParams: ...

        PlainParams.__module__ = mod.__name__
        assert is_spec(PlainParams) is False, "not a dataclass"
        mod.__role__ = "component"
        assert is_spec(mod.MachineScrewParams) is False
    finally:
        sys.modules.pop("test_screw_is_spec", None)


def test_spec_groups_build_nested_dataclasses_and_check_completeness(tmp_path: Path) -> None:
    from slidercad.class_presets import load_preset
    from slidercad.params import build_instance, check_spec_presets, spec_preset_params, validate_spec_class

    mod = _load_variant_spec_module(
        tmp_path,
        {
            "m3": {"label": "M3", "params": {"major_diameter": 3, "socket": {"diameter": 5.5, "height": 3}}},
            "m4": {
                "label": "M4",
                "params": {
                    "major_diameter": 4.0,
                    "pitch": 0.7,
                    "socket": {"diameter": 7.0, "height": 4.0},
                    "flat": {"diameter": 8.4, "height": 2.7},
                },
            },
            "partial_head": {
                "label": "Partial",
                "params": {"major_diameter": 5.0, "flat": {"diameter": 10.0}},
            },
            "bad_group_type": {
                "label": "Bad Type",
                "params": {"major_diameter": 5.0, "flat": 10.0},
            },
        },
        name="test_screw_nested",
    )
    try:
        validate_spec_class(mod.MachineScrewParams)
        m3 = load_preset(mod.MachineScrewParams, "m3")
        assert isinstance(m3.major_diameter, float) and m3.major_diameter == 3.0
        assert m3.pitch is None
        assert isinstance(m3.socket, mod.ScrewHead)
        assert (m3.socket.diameter, m3.socket.height) == (5.5, 3.0)
        assert m3.flat is None

        m4 = build_instance(mod.MachineScrewParams, spec_preset_params(mod.MachineScrewParams, "m4"))
        assert m4.pitch == 0.7
        assert isinstance(m4.flat, mod.ScrewHead)
        assert (m4.flat.diameter, m4.flat.height) == (8.4, 2.7)

        with pytest.raises(ValueError, match=r"missing field\(s\): flat\.height"):
            spec_preset_params(mod.MachineScrewParams, "partial_head")
        with pytest.raises(ValueError, match=r"group 'flat' to float, expected an object"):
            spec_preset_params(mod.MachineScrewParams, "bad_group_type")
        with pytest.raises(ValueError, match="missing field"):
            check_spec_presets(mod.MachineScrewParams)
    finally:
        sys.modules.pop("test_screw_nested", None)


def test_validate_spec_class_rejects_bad_defaults_and_required_groups(tmp_path: Path) -> None:
    from slidercad.params import validate_spec_class

    @dataclass
    class RequiredSub:
        diameter: float = param(unit="mm")

    @dataclass
    class OuterRequired:
        sub: RequiredSub = group(RequiredSub)

    OuterRequired.__annotations__["sub"] = RequiredSub
    assert fields(OuterRequired)[0].default is MISSING
    validate_spec_class(OuterRequired)

    @dataclass
    class NonNoneDefault:
        x: float = param(1.0)

    with pytest.raises(ValueError, match="may only omit a default or default to None"):
        validate_spec_class(NonNoneDefault)

    @dataclass
    class NonOptionalNone:
        x: float = param(None)

    with pytest.raises(ValueError, match="default None requires an optional type"):
        validate_spec_class(NonOptionalNone)

    @dataclass
    class SubWithDefault:
        diameter: float = param(5.0)

    @dataclass
    class OuterBadSub:
        sub: SubWithDefault | None = group(SubWithDefault, enabled=False)

    OuterBadSub.__annotations__["sub"] = SubWithDefault | None
    with pytest.raises(ValueError, match="SubWithDefault.diameter.*may only omit a default"):
        validate_spec_class(OuterBadSub)

    @dataclass
    class OuterWithBind:
        sub: RequiredSub = field(default=MISSING, metadata={"bind": {"diameter": "x"}})

    OuterWithBind.__annotations__["sub"] = RequiredSub
    with pytest.raises(ValueError, match="groups inside a spec cannot use bind"):
        validate_spec_class(OuterWithBind)
