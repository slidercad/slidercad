"""What a library holds: every model, component, spec, script and helper in it, described from its source."""

from __future__ import annotations

import ast
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad_worker import discovery, folder_imports
from slidercad_worker.state import WorkerState

from . import evaluate, picks, presets, workspace


class Kind(NamedTuple):
    key: str
    meaning: str
    plural: str
    plural_meaning: str


# In the order they are listed. `key` is what `check --json` calls the kind too.
KINDS = (
    Kind("model", "a standalone 3D model", "models", "standalone 3D models"),
    Kind("component", "a 3D part for models to build in", "components", "3D parts for models to build in"),
    Kind("spec", "a list of shared values", "specs", "lists of shared values"),
    Kind("helper", "Python code for other files to use", "helpers", "Python code for other files to use"),
    Kind("script", "build123d code without parameters", "scripts", "build123d code without parameters"),
)
KIND_BY_KEY = {kind.key: kind for kind in KINDS}


def _first_line(text: str | None) -> str:
    return (text or "").strip().partition("\n")[0].strip()


def _parse(path: Path) -> ast.Module | None:
    try:
        return ast.parse(path.read_text(encoding="utf-8-sig"), filename=str(path))
    except (OSError, UnicodeDecodeError, SyntaxError):
        return None


def _model_item(meta: Mapping[str, Any]) -> dict[str, Any]:
    return {
        "id": str(meta["id"]),
        "kind": "script" if meta.get("parametric") is False else str(meta.get("role") or "model"),
        "name": str(meta["name"]),
        "description": _first_line(str(meta.get("description") or "")),
        "file": str(meta["rel_path"]),
        "path": str(meta["path"]),
        "library_id": str(meta["library_id"]),
        "error": str(meta.get("parse_error") or ""),
    }


def _is_helper_file(rel: Path) -> bool:
    """Whether the file at `rel` in a library is an item of it when discovery does not take it for a model."""
    if rel.name.startswith("_") or rel.name == "setup.py":
        return False
    return len(rel.parts) == 1 or rel.parts[0] not in discovery.ROOT_ONLY_SKIP_DIRS


def _helper_id(rel: Path, library_id: str) -> str:
    folders = rel.parts[:-1]
    # <name>/<name>.py goes by its folder, as a model does.
    if folders and folders[-1] == rel.stem:
        folders = folders[:-1]
    return "/".join([library_id, *folders, rel.stem])


def _helper_item(path: Path, library_id: str, library_root: Path) -> dict[str, Any]:
    rel = path.relative_to(library_root)
    tree = _parse(path)
    return {
        "id": _helper_id(rel, library_id),
        "kind": "helper",
        "name": discovery.humanize_name(path.stem),
        "description": _first_line(ast.get_docstring(tree)) if tree else "",
        "file": rel.as_posix(),
        "path": str(path),
        "library_id": library_id,
        "error": "" if tree else "Not valid Python",
    }


def items_in(state: WorkerState, library: Mapping[str, Any], folder: Path | None = None) -> list[dict[str, Any]]:
    """Every item of `library`, or of one `folder` in it, by kind and then ID."""
    library_id, root = str(library["id"]), Path(library["root"])
    folder = folder or root
    items: list[dict[str, Any]] = []
    model_paths: set[Path] = set()
    for meta in state.models.values():
        path = Path(meta["path"])
        if meta["library_id"] == library_id and path.is_relative_to(folder):
            model_paths.add(path)
            items.append(_model_item(meta))
    # A file that discovery does not take for a model is there for the others to import.
    for path in discovery.iter_model_files(folder, library_root=root):
        if path not in model_paths and _is_helper_file(path.relative_to(root)):
            items.append(_helper_item(path, library_id, root))
    order = [kind.key for kind in KINDS]
    return sorted(items, key=lambda item: (order.index(item["kind"]), item["id"].lower()))


def find_item(state: WorkerState, target: str, path: Path | None) -> dict[str, Any]:
    """The item at `path`, or the one whose ID is `target` when that names no file."""
    if path is not None and path.is_dir():
        path = workspace.own_model_file(path)
    if path is not None:
        owner = workspace.find_owning_library(state, path)
        libraries = [owner] if owner is not None else []
    else:
        libraries = list(state.libraries)
    for library in libraries:
        for item in items_in(state, library):
            if item["id"] == target if path is None else Path(item["path"]) == path:
                return item
    raise workspace.SetupError(
        f"Not the ID or file of anything in a library: {target} (run `slidercad-cli list` to see what there is)"
    )


def open_targets(
    targets: Sequence[str | Path],
    extra_libraries: Sequence[str | Path] = (),
    *,
    config_path: Path | None = None,
) -> tuple[WorkerState, list[Path]]:
    """A workspace, and the file or folder each target means, given as a path or as an ID that `list` prints.

    A path that exists wins over an ID that reads the same. Raises SetupError for a target that is neither.
    """
    is_path = [Path(target).expanduser().exists() for target in targets]
    existing = [target for target, found in zip(targets, is_path, strict=True) if found]
    state, resolved = workspace.build_workspace(existing, extra_libraries, config_path=config_path)
    paths = iter(resolved)
    return state, [
        next(paths) if found else Path(find_item(state, str(target), None)["path"]).resolve()
        for target, found in zip(targets, is_path, strict=True)
    ]


def used_by(state: WorkerState, item: Mapping[str, Any]) -> list[str]:
    """The IDs of the items, in any library, that import `item`. Reads their source and runs none of it."""
    path = Path(item["path"]).resolve()
    library_root = Path(state.libraries.by_id[item["library_id"]]["root"]).resolve()
    # <name>/<name>.py is imported through its folder too. Any other file shares its folder with other items.
    has_own_folder = path.stem == path.parent.name and path.parent != library_root
    found, _complete = folder_imports.importers(state.libraries, path.parent if has_own_folder else path)

    model_ids = {(meta["library_id"], meta["rel_path"]): str(meta["id"]) for meta in state.models.values()}
    ids: set[str] = set()
    for importer in found:
        library_id, rel_path = importer["library_id"], importer["path"]
        if model_id := model_ids.get((library_id, rel_path)):
            ids.add(model_id)
        elif _is_helper_file(Path(rel_path)):
            ids.add(_helper_id(Path(rel_path), library_id))
    return sorted(ids)


def _model_default(
    group: Mapping[str, Any], group_path: str, fields: Sequence[Mapping[str, Any]], defaults: Mapping[str, Any]
) -> Any:
    """What `group` is set to in the model's `defaults`, which an outer `group(params=...)` can change.

    Its own default is that of the class it is in. That is all there is for one inside a section that is off, or
    in a list item: paths there start at the item, so one can read the same as that of a group of the model.
    """
    value: Any = defaults
    found: Mapping[str, Any] = {}
    for name in group_path.split("."):
        if not isinstance(value, Mapping) or name not in value:
            return group.get("default")
        value = value[name]
        found = next((field for field in fields if field["name"] == name), {})
        fields = found.get("children") or ()
    return value if found is group else group.get("default")


def _is_off_by_default(group: Mapping[str, Any], default: Any, dynamic: Sequence[str]) -> bool:
    if group.get("nullable"):
        # For a spec with an Auto, None means Auto.
        return default is None and "preset" not in dynamic
    switch = evaluate.enabled_field(group)
    if switch is None:
        return False
    values = default if isinstance(default, Mapping) else {}
    return values.get("enabled", switch.get("default")) is False


def _preset_keys(state: WorkerState, meta: Mapping[str, Any]) -> list[str]:
    """The presets a group can pick for the component or spec `meta`, or none when its file is unusable."""
    if not meta:
        return []
    try:
        listing = workspace.model_presets(state, meta).listing
    except ValueError:
        return []  # The component's own `show` and `check` say why.
    return [preset["key"] for preset in listing if preset["key"] != presets.BASE]


def _link_options(node: Mapping[str, Any], default: Any, dynamic: Sequence[str]) -> dict[str, Any]:
    """What a model's `group(...)` says about a link beyond its preset, leaving out what it does not say."""
    options: dict[str, Any] = {}
    if node.get("nullable"):
        options["nullable"] = True
    if _is_off_by_default(node, default, dynamic):
        options["enabled"] = False
    if isinstance(node.get("when"), Mapping):
        options["when"] = dict(node["when"])
    for key in ("bind", "pinned_params"):
        if node.get(key):
            options[key] = dict(node[key])
    return options


def component_links(
    state: WorkerState, fields: Sequence[Mapping[str, Any]], defaults: Mapping[str, Any] | None = None
) -> list[dict[str, Any]]:
    """The components and specs that `fields` link to, the group each one is in and how that group uses it.

    The presets are those of the model's defaults: what an outer component's preset or `bind=` gives a
    group, not only what its own `group(preset=...)` says. `defaults` are the model's, which say whether a
    link inside another group is off by default.
    """
    try:
        bundles = workspace.collect_component_bundles(state, fields)
    except Exception:
        bundles = {}  # A component's presets cannot be read. `check` says why, and the links are still known.
    return list(_links(state, fields, bundles, defaults or {}))


def _links(
    state: WorkerState,
    scope: Sequence[Mapping[str, Any]],
    bundles: picks.Bundles,
    defaults: Mapping[str, Any],
    list_path: str = "",
) -> Iterator[dict[str, Any]]:
    """The links in `scope`: a model's fields, or the item of the list at `list_path`, whose paths start afresh."""
    sources = picks.bound_sources(scope)
    on = picks.follow_bindings(picks.all_picks(scope, bundles), scope)
    groups = picks.groups_by_path(scope)

    def walk(level: Sequence[Mapping[str, Any]]) -> Iterator[dict[str, Any]]:
        for field in level:
            item = field.get("item")
            if isinstance(item, Mapping) and item.get("type") == "group":
                yield from _links(state, [item], bundles, {}, str(field["path"]))
            if field.get("type") != "group":
                continue
            if field.get("component_id"):
                yield link(field)
            yield from walk(field.get("children") or ())

    def link(node: Mapping[str, Any]) -> dict[str, Any]:
        path, component_id = str(node["path"]), str(node["component_id"])
        meta = state.models.get(component_id) or {}
        source = sources.get(path, "")
        keywords = list(node.get("dynamic") or ())
        if source:  # Whether it is Auto is up to what it is bound to.
            keywords = [k for k in keywords if k != "preset"] + [
                k for k in groups[source].get("dynamic") or () if k == "preset"
            ]
        return {
            "group": path or list_path,
            "id": component_id,
            "kind": str(node.get("component_role") or meta.get("role") or ""),
            "file": str(meta.get("rel_path") or ""),
            "preset": "" if on[path] == presets.BASE else on[path],
            "bound_to": source,
            "dynamic": keywords,
            "presets": _preset_keys(state, meta),
            **_link_options(node, _model_default(node, path, scope, defaults), keywords),
        }

    yield from walk(scope)


def public_definitions(path: Path) -> list[dict[str, str]]:
    """The functions and classes a helper offers: signature and the first line of the docstring."""
    tree = _parse(path)
    definitions: list[dict[str, str]] = []
    for node in tree.body if tree else ():
        if not isinstance(node, (ast.FunctionDef, ast.ClassDef)) or node.name.startswith("_"):
            continue
        signature = f"class {node.name}"
        if isinstance(node, ast.FunctionDef):
            returns = f" -> {ast.unparse(node.returns)}" if node.returns else ""
            signature = f"{node.name}({ast.unparse(node.args)}){returns}"
        definitions.append({"signature": signature, "description": _first_line(ast.get_docstring(node))})
    return definitions
