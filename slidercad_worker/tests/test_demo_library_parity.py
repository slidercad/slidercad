"""The demo library must stay byte-identical to the slidercad-models files it mirrors.

The demo exists so a fresh install has something to open with no network. It is not a
simplified teaching copy: a user who downloads the reference library next must find the same
model, or the demo has taught them the wrong thing. Keeping the files identical is what makes
"two copies" a mirror rather than a fork.

``slidercad-models`` is a separate repository, so CI can only check what lives here: that the
mirrored set is complete and self-consistent. Re-syncing against the upstream checkout is the
manual obligation recorded in ``AGENTS.md``; ``tools/sync_demo_library.py --check`` does it when
that checkout is present.
"""

from __future__ import annotations

import ast
import json
from pathlib import Path

import pytest

REPO_ROOT = Path(__file__).resolve().parents[2]
DEMO = REPO_ROOT / "examples" / "demo_project"

# Every file the demo library is expected to hold, as served to a scaffolded project.
MIRRORED = (
    "gridfinity_bin/gridfinity_bin.py",
    "gridfinity_bin/presets.json",
    "gridfinity_bin/README.md",
    "components/gridfinity_base/__init__.py",
    "components/gridfinity_base/gridfinity_base.py",
    "components/gridfinity_base/presets.json",
    "components/gridfinity_label_holder/__init__.py",
    "components/gridfinity_label_holder/gridfinity_label_holder.py",
    "components/gridfinity_label_holder/presets.json",
    "components/gridfinity_stacking_lip/__init__.py",
    "components/gridfinity_stacking_lip/gridfinity_stacking_lip.py",
    "components/gridfinity_stacking_lip/presets.json",
    "specs/magnet_disc/__init__.py",
    "specs/magnet_disc/magnet_disc.py",
    "specs/magnet_disc/presets.json",
)


def test_every_mirrored_file_is_present() -> None:
    missing = [rel for rel in MIRRORED if not (DEMO / rel).is_file()]
    assert not missing, f"demo library is missing mirrored files: {missing}"


def test_demo_holds_nothing_unmirrored() -> None:
    """A file here that is not in MIRRORED is either unembedded or an accidental fork."""
    allowed = set(MIRRORED) | {"AGENTS.md"}
    found = {p.relative_to(DEMO).as_posix() for p in DEMO.rglob("*") if p.is_file() and "__pycache__" not in p.parts}
    assert found - allowed == set(), f"unexpected files in the demo library: {sorted(found - allowed)}"


@pytest.mark.parametrize("rel", [r for r in MIRRORED if r.endswith(".py")])
def test_mirrored_python_parses_and_uses_insert(rel: str) -> None:
    src = (DEMO / rel).read_text(encoding="utf-8")
    tree = ast.parse(src, filename=rel)
    # add() is build123d's deprecated alias for insert(); a mirrored file must not reintroduce it.
    bare_add = [
        node.lineno
        for node in ast.walk(tree)
        if isinstance(node, ast.Call) and isinstance(node.func, ast.Name) and node.func.id == "add"
    ]
    assert not bare_add, f"{rel} calls deprecated add() at lines {bare_add}; use insert()"


@pytest.mark.parametrize("rel", [r for r in MIRRORED if r.endswith(".json")])
def test_mirrored_presets_are_valid_json_with_labels(rel: str) -> None:
    data = json.loads((DEMO / rel).read_text(encoding="utf-8"))
    assert isinstance(data, dict), f"{rel} must hold a JSON object"
    for key, entry in (data.get("presets") or {}).items():
        assert (entry or {}).get("label"), f"{rel}: preset {key!r} has no label"


def test_the_bin_declares_no_role_and_components_declare_component() -> None:
    def role(rel: str) -> str | None:
        tree = ast.parse((DEMO / rel).read_text(encoding="utf-8"), filename=rel)
        for node in tree.body:
            if isinstance(node, ast.Assign) and any(
                isinstance(t, ast.Name) and t.id == "__role__" for t in node.targets
            ):
                return node.value.value if isinstance(node.value, ast.Constant) else None
        return None

    assert role("gridfinity_bin/gridfinity_bin.py") is None, "the bin is a model, not a component"
    for rel in MIRRORED:
        if rel.startswith("components/") and rel.endswith(".py") and "__init__" not in rel:
            assert role(rel) == "component", f"{rel} must declare __role__ = 'component'"
        if rel.startswith("specs/") and rel.endswith(".py") and "__init__" not in rel:
            assert role(rel) == "spec", f"{rel} must declare __role__ = 'spec'"


def test_mirrored_specs_hold_values_only_with_complete_presets() -> None:
    """A spec has no defaults and no geometry, so each of its presets sets every field."""
    for rel in (r for r in MIRRORED if r.startswith("specs/") and r.endswith(".py") and "__init__" not in r):
        tree = ast.parse((DEMO / rel).read_text(encoding="utf-8"), filename=rel)
        imported = {
            alias.name.split(".")[0] for node in ast.walk(tree) if isinstance(node, ast.Import) for alias in node.names
        } | {(node.module or "").split(".")[0] for node in ast.walk(tree) if isinstance(node, ast.ImportFrom)}
        assert "build123d" not in imported, f"{rel} must not import build123d"
        assert not [
            n for n in tree.body if isinstance(n, ast.FunctionDef) and n.name.startswith(("create_", "preview_"))
        ]
        fields = {
            stmt.target.id
            for cls in tree.body
            if isinstance(cls, ast.ClassDef) and cls.name.endswith("Params")
            for stmt in cls.body
            if isinstance(stmt, ast.AnnAssign) and isinstance(stmt.target, ast.Name)
        }
        data = json.loads((DEMO / rel).with_name("presets.json").read_text(encoding="utf-8"))
        assert data["preferred"] in data["presets"], f"{rel}: preferred must name one of its presets"
        for key, entry in data["presets"].items():
            assert set(entry["params"]) == fields, f"{rel}: preset {key!r} must set exactly {sorted(fields)}"
