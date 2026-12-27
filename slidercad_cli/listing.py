"""`slidercad-cli list`: what is in the user's libraries, and what kind of file each thing is."""

from __future__ import annotations

import json
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad_worker.state import WorkerState

from . import items, workspace

# Longer IDs than this push only their own description to the right.
MAX_ID_WIDTH = 56


def _library_info(state: WorkerState, read_only_paths: set[Path]) -> list[dict[str, Any]]:
    worker_info = state.library_info()
    libraries: list[dict[str, Any]] = []
    for lib in state.libraries:
        lib_id = str(lib["id"])
        info = worker_info.get(lib_id) or {}
        libraries.append(
            {
                "id": lib_id,
                "name": str(lib["name"]),
                "path": str(lib["path"]),
                "read_only": Path(lib["path"]) in read_only_paths,
                "manifest_id": str(info.get("manifest_id") or ""),
                "source": str(info.get("source") or ""),
                "requires": [
                    {k: str(v) for k, v in req.items()}
                    for req in (lib.get("requires") or ())
                    if isinstance(req, Mapping)
                ],
                "missing_requires": list(info.get("missing_requires") or ()),
                "manifest_error": str(info.get("manifest_error") or ""),
                "library_error": str(state.library_errors.get(lib_id) or ""),
            }
        )
    return libraries


def run_list(
    what: str | None = None,
    folder: str | Path | None = None,
    *,
    extra_libraries: Sequence[str | Path] = (),
    with_links: bool = False,
    config_path: Path | None = None,
) -> dict[str, Any]:
    """Every library and the items in it: all of them, one kind of them, or only those in `folder`.

    `what` is a kind's plural, or "libraries" for the libraries alone. `with_links` adds the
    components and specs each model uses, which takes importing it.
    """
    targets = [folder] if folder is not None else []
    state, resolved = workspace.build_workspace(targets, extra_libraries, config_path=config_path)
    inside = resolved[0] if resolved else None
    if inside is not None and not inside.is_dir():
        raise workspace.SetupError(f"Not a folder: {folder} (to see one file, use `slidercad-cli show`)")

    read_only = {Path(lib["path"]) for lib in workspace.load_configured_libraries(config_path) if lib["read_only"]}
    libraries = _library_info(state, read_only)
    if inside is not None:
        owner = workspace.find_owning_library(state, inside)
        libraries = [lib for lib in libraries if owner is not None and lib["id"] == owner["id"]]

    found: list[dict[str, Any]] = []
    if what != "libraries":
        shown = {lib["id"] for lib in libraries}
        for lib in state.libraries:
            if lib["id"] in shown:
                found.extend(items.items_in(state, lib, inside))
        found = [item for item in found if what is None or items.KIND_BY_KEY[item["kind"]].plural == what]
    if with_links:
        for item in found:
            item["links"] = _links_of(state, item)
    return {"version": 1, "libraries": libraries, "items": found}


def _links_of(state: WorkerState, item: Mapping[str, Any]) -> list[dict[str, Any]]:
    if item["kind"] != "model" or item["error"]:
        return []
    try:
        schema = state.get_schema(item["id"])
        return items.component_links(state, schema.get("fields") or (), schema.get("defaults"))
    except Exception:
        return []  # It does not import; `check` says why.


def _library_lines(lib: Mapping[str, Any]) -> list[str]:
    title = lib["name"] if lib["name"] == lib["id"] else f"{lib['name']} ({lib['id']})"
    lines = [f"{title}{', read-only' if lib['read_only'] else ''}", f"  {lib['path']}"]
    if lib["requires"]:
        needs = (req.get("alias") or req.get("id") or req.get("source") or "" for req in lib["requires"])
        lines.append(f"  Requires: {', '.join(needs)}")
    lines.extend(f"  Missing: {miss.get('alias') or miss.get('id')}" for miss in lib["missing_requires"])
    lines.extend(f"  Error: {lib[key]}" for key in ("manifest_error", "library_error") if lib[key])
    return lines


def format_text(payload: Mapping[str, Any], what: str | None = None) -> str:
    """One block per library, and in it one line per item under a heading for its kind."""
    if not payload["libraries"]:
        return "No libraries. Add one in SliderCAD, or name a folder with --in."
    blocks: list[str] = []
    for lib in payload["libraries"]:
        own = [item for item in payload["items"] if item["library_id"] == lib["id"]]
        if not own and what not in (None, "libraries"):
            continue
        lines = _library_lines(lib)
        width = min(MAX_ID_WIDTH, max((len(item["id"]) for item in own), default=0))
        for kind in items.KINDS:
            of_kind = [item for item in own if item["kind"] == kind.key]
            if not of_kind:
                continue
            lines.extend(["", f"  {kind.plural.upper()}: {kind.plural_meaning}"])
            for item in of_kind:
                about = f"Error: {item['error']}" if item["error"] else item["description"]
                lines.append(f"    {item['id']:<{width}}  {about}".rstrip())
        if not own and what is None:
            lines.extend(["", "  Nothing in it yet."])
        blocks.append("\n".join(lines))
    return "\n\n".join(blocks) or f"No {what}."


def _markdown_target(rel_path: str) -> str:
    p = Path(rel_path)
    if p.parent.name == p.stem:
        return f"{p.parent.as_posix()}/"
    return p.as_posix()


def _markdown_links(item: Mapping[str, Any]) -> str:
    parts: dict[str, str] = {}
    for link in item.get("links") or ():
        same_library = link["id"].startswith(f"{item['library_id']}/")
        parts[link["id"]] = (
            f"[`{link['id'].rpartition('/')[2]}`]({_markdown_target(link['file'])})"
            if same_library and link["file"]
            else f"`{link['id']}`"
        )
    return ", ".join(parts.values()) or "—"


def _format_library_markdown(lib_items: Sequence[Mapping[str, Any]], *, table_heading: str) -> list[str]:
    def local_id(item: Mapping[str, Any]) -> str:
        return str(item["id"]).removeprefix(f"{item['library_id']}/")

    lines: list[str] = []
    catalog = [item for item in lib_items if item["kind"] in ("model", "script")]
    if catalog:
        lines.extend(
            [table_heading, "", "| Model | Description | Shared Components & Specs |", "| :--- | :--- | :--- |"]
        )
        for item in catalog:
            raw_about = f"Error: {item['error']}" if item["error"] else (item["description"] or "—")
            about = raw_about.replace("|", "\\|")
            target = _markdown_target(item["file"])
            lines.append(f"| [`{local_id(item)}`]({target}) | {about} | {_markdown_links(item)} |")
    for key in ("component", "spec", "helper"):
        shared = [item for item in lib_items if item["kind"] == key]
        if shared:
            if lines:
                lines.append("")
            lines.extend([f"### Shared {items.KIND_BY_KEY[key].plural.capitalize()}", ""])
        for item in shared:
            about = f" — {item['description']}" if item["description"] else ""
            lines.append(f"- [`{local_id(item)}`]({_markdown_target(item['file'])}){about}")
    return lines


def format_markdown(payload: Mapping[str, Any]) -> str:
    """A catalog for a library's README: a table of its models, then lists of what they share."""
    libraries = payload["libraries"]
    if len(libraries) <= 1:
        return "\n".join(_format_library_markdown(payload["items"], table_heading="## Model Catalog"))
    blocks: list[str] = []
    for lib in libraries:
        own = [item for item in payload["items"] if item["library_id"] == lib["id"]]
        if not own:
            continue
        blocks.append(
            "\n".join([f"## {lib['name']}", "", *_format_library_markdown(own, table_heading="### Model Catalog")])
        )
    return "\n\n".join(blocks)


def run(args: Any) -> int:
    """CLI entrypoint for `slidercad-cli list`."""
    with workspace.model_output_to_stderr():
        payload = run_list(args.what, args.folder, extra_libraries=args.library, with_links=args.markdown)
    if args.json:
        print(json.dumps(payload, indent=2, ensure_ascii=False))
    elif args.markdown:
        print(format_markdown(payload))
    else:
        print(format_text(payload, args.what))
    return 0
