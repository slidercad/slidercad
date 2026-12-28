# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""Unit tests for slidercad.main() CLI runner."""

from __future__ import annotations

import importlib.util
import json
import sys
import types
from pathlib import Path

import pytest
from slidercad import main


class _FakeShape:
    def __init__(self, label: str = "", value: object = None) -> None:
        self.label = label
        self.value = value
        self.color = None


def _install_fake_cad(
    monkeypatch: pytest.MonkeyPatch,
) -> tuple[list[tuple[str, str]], list[tuple[tuple[object, ...], dict[str, object]]]]:
    exported: list[tuple[str, str]] = []
    shown: list[tuple[tuple[object, ...], dict[str, object]]] = []

    fake_b3d = types.ModuleType("build123d")

    def _export_stl(_part: object, path: str) -> None:
        Path(path).write_text("solid fake\nendsolid fake\n", encoding="utf-8")
        exported.append(("stl", path))

    def _export_step(_part: object, path: str) -> None:
        Path(path).write_text("ISO-10303-21;\n", encoding="utf-8")
        exported.append(("step", path))

    class _FakeMesher:
        def add_shape(self, _part: object) -> None:
            pass

        def write(self, path: str) -> None:
            Path(path).write_bytes(b"PK\x03\x04")
            exported.append(("3mf", path))

    fake_b3d.export_stl = _export_stl
    fake_b3d.export_step = _export_step
    fake_b3d.Mesher = _FakeMesher
    fake_b3d.Compound = lambda children: types.SimpleNamespace(children=children)
    monkeypatch.setitem(sys.modules, "build123d", fake_b3d)

    fake_viewer = types.ModuleType("ocp_viewer")
    fake_viewer.set_defaults = lambda **_kw: None
    fake_viewer.show = lambda *a, **kw: shown.append((a, kw))
    monkeypatch.setitem(sys.modules, "ocp_viewer", fake_viewer)

    return exported, shown


def _load_module(path: Path, mod_name: str, monkeypatch: pytest.MonkeyPatch) -> types.ModuleType:
    spec = importlib.util.spec_from_file_location(mod_name, str(path))
    assert spec is not None and spec.loader is not None
    mod = importlib.util.module_from_spec(spec)
    monkeypatch.setitem(sys.modules, mod_name, mod)
    spec.loader.exec_module(mod)
    return mod


def _write_sample_library(tmp_path: Path) -> tuple[Path, Path]:
    lib_root = tmp_path / "lib"
    comp_dir = lib_root / "components" / "lip"
    model_dir = lib_root / "widget"
    comp_dir.mkdir(parents=True)
    model_dir.mkdir(parents=True)
    (lib_root / "library.json").write_text(json.dumps({"id": "lib"}), encoding="utf-8")

    (comp_dir / "lip.py").write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import param\n"
        "__role__ = 'component'\n"
        "@dataclass\n"
        "class LipParams:\n"
        "    height: float = param(2.0)\n",
        encoding="utf-8",
    )
    (comp_dir / "presets.json").write_text(
        json.dumps({"presets": {"tall": {"label": "Tall", "params": {"height": 5.0}}}}),
        encoding="utf-8",
    )

    model_file = model_dir / "widget.py"
    model_file.write_text(
        "from dataclasses import dataclass\n"
        "from slidercad import group, main, param\n"
        "from components.lip.lip import LipParams\n"
        "\n"
        "class Shape:\n"
        "    def __init__(self, size):\n"
        "        self.size = size\n"
        "\n"
        "PREVIEW_CALLS = []\n"
        "BUILD_CALLS = []\n"
        "\n"
        "@dataclass\n"
        "class WidgetParams:\n"
        "    width: float = param(10.0)\n"
        "    lip: LipParams = group(LipParams)\n"
        "\n"
        "def export_filename(params: WidgetParams) -> str:\n"
        "    return f'widget_{int(params.width)}x{int(params.lip.height)}'\n"
        "\n"
        "def create(params: WidgetParams):\n"
        "    BUILD_CALLS.append(params)\n"
        "    return (Shape(params.width), Shape(params.lip.height))\n"
        "\n"
        "def reference(params: WidgetParams):\n"
        "    PREVIEW_CALLS.append(params)\n"
        "    return {'Ref': 'ref_shape'}\n"
        "\n"
        "def run_via_caller_frame(argv):\n"
        "    return main(argv)\n",
        encoding="utf-8",
    )
    (model_dir / "presets.json").write_text(
        json.dumps(
            {
                "preferred": "wide",
                "base": {"label": "Default Box"},
                "presets": {
                    "wide": {
                        "label": "Wide",
                        "params": {"width": 25.0},
                        "component_presets": {"lip": "tall"},
                    }
                },
            }
        ),
        encoding="utf-8",
    )
    return lib_root, model_file


def test_main_does_not_show_an_imported_reference(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    _, shown = _install_fake_cad(monkeypatch)
    (tmp_path / "imported_peg.py").write_text(
        "def reference(params):\n    return params.peg_height\n", encoding="utf-8"
    )
    model_file = tmp_path / "board.py"
    model_file.write_text(
        "from imported_peg import reference\ndef create(width: float = 1.0):\n    return width\n", encoding="utf-8"
    )
    monkeypatch.syspath_prepend(str(tmp_path))
    try:
        assert main([], module=_load_module(model_file, "test_board_mod", monkeypatch)) == []
    finally:
        sys.modules.pop("imported_peg", None)
    assert [objs for objs, _ in shown] == [(1.0,)]


def test_main_defaults_presets_export_and_flags(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    exported, shown = _install_fake_cad(monkeypatch)
    lib_root, model_file = _write_sample_library(tmp_path)
    monkeypatch.syspath_prepend(str(lib_root))
    before_mods = set(sys.modules)
    try:
        mod = _load_module(model_file, "test_widget_mod_1", monkeypatch)

        # Default run uses base defaults, builds part, calls reference(), and shows in viewer
        out = main([], module=mod)
        assert out == []
        assert exported == []
        assert len(mod.BUILD_CALLS) == 1
        assert len(mod.PREVIEW_CALLS) == 1
        assert len(shown) == 1

        # --list-presets prints base + presets without building geometry
        mod.BUILD_CALLS.clear()
        mod.PREVIEW_CALLS.clear()
        shown.clear()
        assert main(["--list-presets"], module=mod) == []
        assert mod.BUILD_CALLS == []
        assert mod.PREVIEW_CALLS == []
        stdout = capsys.readouterr().out
        assert "base - Default Box" in stdout
        assert "wide - Wide (preferred)" in stdout

        # --preset wide resolves component_presets and exports comma-separated + repeated formats
        out = main(["--preset", "wide", "--export", "stl,3mf", "--export", "step", "--no-show"], module=mod)
        assert out == [
            lib_root.resolve() / "exports" / "widget_25x5.stl",
            lib_root.resolve() / "exports" / "widget_25x5.3mf",
            lib_root.resolve() / "exports" / "widget_25x5.step",
        ]
        assert all(p.is_file() for p in out)
        # --no-show skips viewer AND skips reference()
        assert shown == []
        assert mod.PREVIEW_CALLS == []

        # --preset base uses class defaults and --out overrides output directory
        custom_out = tmp_path / "custom"
        out_base = main(["--preset", "base", "--export", "stl", "--out", str(custom_out), "--no-preview"], module=mod)
        assert out_base == [custom_out / "widget_10x2.stl"]
        assert mod.PREVIEW_CALLS == []
        assert len(shown) == 1

        # Caller-frame resolution (without explicit module=) works too
        shown.clear()
        out_frame = mod.run_via_caller_frame(["--no-show"])
        assert out_frame == []
        assert shown == []
    finally:
        for name in list(sys.modules):
            if name not in before_mods and (name == "components" or name.startswith("components.")):
                sys.modules.pop(name, None)


def test_main_errors_and_edge_cases(tmp_path: Path, monkeypatch: pytest.MonkeyPatch) -> None:
    _install_fake_cad(monkeypatch)
    lib_root, model_file = _write_sample_library(tmp_path)
    monkeypatch.syspath_prepend(str(lib_root))
    before_mods = set(sys.modules)
    try:
        mod = _load_module(model_file, "test_widget_mod_2", monkeypatch)

        with pytest.raises(SystemExit) as exc_preset:
            main(["--preset", "missing"], module=mod)
        assert exc_preset.value.code == 2

        with pytest.raises(SystemExit) as exc_fmt:
            main(["--export", "obj"], module=mod)
        assert exc_fmt.value.code == 2

        # Fallback stem when export_filename is absent
        fallback_file = tmp_path / "fallback.py"
        fallback_file.write_text(
            "from dataclasses import dataclass\n"
            "from slidercad import param\n"
            "@dataclass\n"
            "class FallbackParams:\n"
            "    size: int = param(4)\n"
            "def create(params: FallbackParams):\n"
            "    return params.size\n",
            encoding="utf-8",
        )
        (tmp_path / "fallback.presets.json").write_text(
            json.dumps({"presets": {"large": {"label": "Large", "params": {"size": 8}}}}),
            encoding="utf-8",
        )
        fallback_mod = _load_module(fallback_file, "test_fallback_mod", monkeypatch)
        out_dir = tmp_path / "exports"
        assert main(
            ["--preset", "large", "--export", "3mf", "--output-dir", str(out_dir), "--no-show"], module=fallback_mod
        ) == [out_dir / "fallback_large.3mf"]

        # create() returning None exits cleanly with []
        none_file = tmp_path / "empty_part.py"
        none_file.write_text(
            "from dataclasses import dataclass\n"
            "@dataclass\n"
            "class EmptyPartParams:\n"
            "    x: int = 1\n"
            "def create(params: EmptyPartParams):\n"
            "    return None\n",
            encoding="utf-8",
        )
        none_mod = _load_module(none_file, "test_none_mod", monkeypatch)
        assert main(["--export", "stl", "--no-show"], module=none_mod) == []

        # Tier 2 function with no Params dataclass
        tier2_file = tmp_path / "plain_fn.py"
        tier2_file.write_text("def create():\n    return 'box'\n", encoding="utf-8")
        tier2_mod = _load_module(tier2_file, "test_tier2_mod", monkeypatch)
        assert main(["--export", "stl", "--output-dir", str(out_dir), "--no-show"], module=tier2_mod) == [
            out_dir / "plain_fn.stl"
        ]
        with pytest.raises(SystemExit) as exc_tier2_preset:
            main(["--preset", "base"], module=tier2_mod)
        assert exc_tier2_preset.value.code == 2

        # Spec module raises ValueError
        spec_file = tmp_path / "spec_mod.py"
        spec_file.write_text("__role__ = 'spec'\n", encoding="utf-8")
        spec_mod = _load_module(spec_file, "test_spec_mod", monkeypatch)
        with pytest.raises(ValueError, match="is a spec"):
            main([], module=spec_mod)

        # Missing entrypoint raises AttributeError
        missing_file = tmp_path / "missing_ep.py"
        missing_file.write_text("x = 1\n", encoding="utf-8")
        missing_mod = _load_module(missing_file, "test_missing_mod", monkeypatch)
        with pytest.raises(AttributeError, match=r"defines no create\(\)"):
            main([], module=missing_mod)
    finally:
        for name in list(sys.modules):
            if name not in before_mods and (name == "components" or name.startswith("components.")):
                sys.modules.pop(name, None)


def test_main_takes_the_params_class_from_what_create_is_annotated_with(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, capsys: pytest.CaptureFixture[str]
) -> None:
    _install_fake_cad(monkeypatch)
    model_file = tmp_path / "cable-clip.py"
    model_file.write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class Unrelated:\n"
        "    w: float = 1.0\n"
        "@dataclass\n"
        "class Sizes:\n"
        "    w: float = 2.0\n"
        "BUILT = []\n"
        "def create(sizes: 'Sizes', /, scale: float = 3.0):\n"
        "    BUILT.append(sizes.w * scale)\n",
        encoding="utf-8",
    )
    mod = _load_module(model_file, "test_annotated_mod", monkeypatch)
    assert main(["--no-show"], module=mod) == []
    assert mod.BUILT == [6.0]
    assert "create() returned None" in capsys.readouterr().out


@pytest.mark.parametrize(
    "signature", ["*, sizes: Sizes = None", "sizes: Imported = None", "sizes: int = 1", "*sizes: Sizes", ""]
)
def test_main_calls_create_without_params_unless_its_first_argument_takes_them(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch, signature: str
) -> None:
    _install_fake_cad(monkeypatch)
    model_file = tmp_path / "plain.py"
    model_file.write_text(
        "from dataclasses import dataclass\n"
        "@dataclass\n"
        "class Sizes:\n"
        "    w: float = 2.0\n"
        "@dataclass\n"
        "class Imported:\n"
        "    w: float = 2.0\n"
        "Imported.__module__ = 'elsewhere'\n"
        f"def create({signature}):\n"
        "    return None\n",
        encoding="utf-8",
    )
    mod = _load_module(model_file, "test_plain_mod", monkeypatch)
    with pytest.raises(SystemExit):
        main(["--preset", "base"], module=mod)
    assert main(["--no-show"], module=mod) == []


@pytest.mark.skipif(sys.version_info < (3, 14), reason="older versions evaluate annotations at definition")
def test_main_runs_a_model_with_a_return_hint_for_type_checkers_only(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    _install_fake_cad(monkeypatch)
    model_file = tmp_path / "peg.py"
    model_file.write_text(
        "from dataclasses import dataclass\n"
        "from typing import TYPE_CHECKING\n"
        "if TYPE_CHECKING:\n"
        "    from build123d import Part\n"
        "@dataclass\n"
        "class PegParams:\n"
        "    d: float = 4.0\n"
        "def create(params: PegParams) -> Part:\n"
        "    return params.d\n",
        encoding="utf-8",
    )
    mod = _load_module(model_file, "test_type_checking_mod", monkeypatch)
    out = main(["--export", "stl", "--out", str(tmp_path), "--no-show"], module=mod)
    assert out == [tmp_path / "peg.stl"]
