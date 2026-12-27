"""What a library holds: every model, component, spec, script and helper in it, described from its source."""

from __future__ import annotations

import ast
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any, NamedTuple

from slidercad_worker import discovery
from slidercad_worker.state import WorkerState

from . import picks, presets, workspace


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


def _helper_item(path: Path, library_id: str, library_root: Path) -> dict[str, Any]:
    rel = path.relative_to(library_root)
    folders = rel.parts[:-1]
    # <name>/<name>.py goes by its folder, as a model does.
    if folders and folders[-1] == path.stem:
        folders = folders[:-1]
    tree = _parse(path)
    return {
        "id": "/".join([library_id, *folders, path.stem]),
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
        if path in model_paths:
            continue
        rel = path.relative_to(root)
        if len(rel.parts) > 1 and rel.parts[0] in discovery.ROOT_ONLY_SKIP_DIRS:
            continue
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


def component_links(state: WorkerState, fields: Sequence[Mapping[str, Any]]) -> list[dict[str, Any]]:
    """The components and specs that `fields` link to, the group each one is in, and the preset it is on.

    The presets are those of the model's defaults: what an outer component's preset or `bind=` gives a
    group, not only what its own `group(preset=...)` says.
    """
    try:
        bundles = workspace.collect_component_bundles(state, fields)
    except Exception:
        bundles = {}  # A component's presets cannot be read. `check` says why, and the links are still known.
    return list(_links(state, fields, bundles))


def _links(
    state: WorkerState, scope: Sequence[Mapping[str, Any]], bundles: picks.Bundles, list_path: str = ""
) -> Iterator[dict[str, Any]]:
    """The links in `scope`: a model's fields, or the item of the list at `list_path`, whose paths start afresh."""
    sources = picks.bound_sources(scope)
    on = picks.follow_bindings(picks.all_picks(scope, bundles), scope)
    groups = picks.groups_by_path(scope)

    def walk(level: Sequence[Mapping[str, Any]]) -> Iterator[dict[str, Any]]:
        for field in level:
            item = field.get("item")
            if isinstance(item, Mapping) and item.get("type") == "group":
                yield from _links(state, [item], bundles, str(field["path"]))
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
