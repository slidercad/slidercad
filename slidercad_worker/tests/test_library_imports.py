from __future__ import annotations

import importlib
import json
import os
import sys
import types
from pathlib import Path

import pytest

from conftest import PARAMETRIC_SRC, _write
from slidercad_worker import library_isolation
from slidercad_worker.state import WorkerState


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


def test_cross_library_component_linking(tmp_path: Path, cad_warmup_done: None) -> None:
    shared_dir = tmp_path / "shared"
    user_dir = tmp_path / "user"
    (shared_dir / "components" / "pull_tab").mkdir(parents=True)
    (user_dir / "models" / "my_lid").mkdir(parents=True)

    (shared_dir / "components" / "__init__.py").write_text("", encoding="utf-8")
    (shared_dir / "components" / "pull_tab" / "__init__.py").write_text(
        "from .pull_tab import PullTabParams, create\n",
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
        "def create(params: PullTabParams):\n"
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
        "def create(params: MyLidParams):\n"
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
        "def create(params: PullTabParams):\n"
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
        "def create(params: MyLidParams):\n"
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
            "def create(params: PullTabParams):\n"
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
        "def create(params: PullTabParams):\n"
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
        "def create(params: LidAParams):\n"
        "    return params\n",
    )
    _write(
        user_b / "lid_b.py",
        "from dataclasses import dataclass\n"
        "from official.components.pull_tab import PullTabParams\n"
        "@dataclass\n"
        "class LidBParams:\n"
        "    x: float = 1.0\n"
        "def create(params: LidBParams):\n"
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
        "def create(params: BinParams):\n"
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
        "def create(params: BinParams):\n"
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
    _write(root / "parts" / "lid" / "__init__.py", "from .lid import LidParams, create\n")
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
        "def create(params: LidParams):\n"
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
        "from workshop.parts.lid import LidParams, create as create_lid\n"
        "@dataclass\n"
        "class BoxParams:\n"
        "    depth: float = param(20.0, unit='mm')\n"
        "    lid: LidParams = group(LidParams)\n"
        "def create(params: BoxParams):\n"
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
        # The lazy import inside create runs here, after loading has finished.
        assert mod.create(mod.BoxParams()) == (3.0, 2, "workshop.standards.hinge.hinge", True)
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
    assert libraries.get("repo-models")["root"] == (repo / "models").resolve()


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
        "def create(params: BoxParams):\n"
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
        assert mod.create(mod.BoxParams()) == 49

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
        "def create(params: ModelParams):\n"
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
        "def create(params: BoxParams):\n"
        "    return CLIP\n",
    )

    orig_sys_path = list(sys.path)
    state = WorkerState([{"id": "user", "name": "User", "path": str(user_dir)}])
    try:
        state.discover_models()
        _meta, mod = state.load_model_module("user/box")
        assert mod.RESOLVED == {}
        assert mod.create(mod.BoxParams()) == 99
        assert "unregistered_sib" not in sys.modules
        assert getattr(sys, "_slidercad_worker", False) is False
    finally:
        state._evict_project_modules()
        sys.modules.pop("components", None)
        sys.modules.pop("components.clip", None)
        sys.modules.pop("unregistered_sib", None)
        sys.path[:] = orig_sys_path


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


def test_loaded_library_modules_are_told_by_where_their_files_really_are(
    tmp_path: Path, monkeypatch: pytest.MonkeyPatch
) -> None:
    root, beside = tmp_path / "lib", tmp_path / "lib_two"
    for folder in (root, beside):
        folder.mkdir()
        (folder / "part.py").write_text("", encoding="utf-8")
    places = {"inside": root / "part.py", "beside": beside / "part.py"}
    try:
        (root / "elsewhere.py").symlink_to(beside / "part.py")
        (beside / "back.py").symlink_to(root / "part.py")
        places |= {"links_out": root / "elsewhere.py", "links_in": beside / "back.py"}
    except OSError:  # Windows, without the right to make links
        pass
    for name, place in places.items():
        module = types.ModuleType(f"_where_{name}")
        module.__file__ = str(place)
        monkeypatch.setitem(sys.modules, module.__name__, module)

    found = library_isolation._library_module_names([root.resolve()])
    assert {name for name in found if name.startswith("_where_")} == {
        f"_where_{name}" for name in places if name in ("inside", "links_in")
    }
