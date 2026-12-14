"""`slidercad-cli info`: inspect libraries, models, presets, component links, and catalog markdown."""

from __future__ import annotations

import json
from collections.abc import Mapping, Sequence
from pathlib import Path
from typing import Any

from slidercad_worker.state import WorkerState

from . import workspace


def _extract_links(
    fields: Sequence[Mapping[str, Any]],
    models_by_id: Mapping[str, Mapping[str, Any]],
) -> list[dict[str, Any]]:
    links: list[dict[str, Any]] = []
    for field in fields:
        ftype = field.get("type")
        if ftype == "group":
            comp_id = field.get("component_id")
            if isinstance(comp_id, str) and comp_id:
                target_meta = models_by_id.get(comp_id) or {}
                links.append(
                    {
                        "group": str(field.get("path") or field.get("name") or ""),
                        "component_id": comp_id,
                        "component_name": str(field.get("component_name") or target_meta.get("name") or comp_id),
                        "role": str(field.get("component_role") or target_meta.get("role") or ""),
                        "local_id": str(target_meta.get("local_id") or ""),
                        "rel_path": str(target_meta.get("rel_path") or ""),
                        "preset": str(field.get("component_preset") or ""),
                    }
                )
            links.extend(_extract_links(field.get("children") or (), models_by_id))
        elif ftype == "list":
            item = field.get("item")
            if isinstance(item, Mapping) and item.get("type") == "group":
                comp_id = item.get("component_id")
                if isinstance(comp_id, str) and comp_id:
                    target_meta = models_by_id.get(comp_id) or {}
                    links.append(
                        {
                            "group": str(field.get("path") or field.get("name") or ""),
                            "component_id": comp_id,
                            "component_name": str(item.get("component_name") or target_meta.get("name") or comp_id),
                            "role": str(item.get("component_role") or target_meta.get("role") or ""),
                            "local_id": str(target_meta.get("local_id") or ""),
                            "rel_path": str(target_meta.get("rel_path") or ""),
                            "preset": str(item.get("component_preset") or ""),
                        }
                    )
                links.extend(_extract_links(item.get("children") or (), models_by_id))
    return links


def _model_presets_info(meta: Mapping[str, Any]) -> tuple[list[str], str, list[dict[str, Any]], str]:
    """Read tags, preferred, and presets list from a model's presets.json (project-scope only)."""
    role = str(meta.get("role") or "model")
    presets_path = Path(str(meta.get("presets_path") or ""))
    doc, err = workspace.read_presets_file(presets_path)
    if err or doc is None:
        return [], "", [], err

    model_tags = [str(t) for t in (doc.get("tags") or []) if isinstance(t, str) and t.strip()]
    preferred = str(doc.get("preferred") or "").strip()
    entries: list[dict[str, Any]] = []

    if role != "spec" and meta.get("parametric") is not False:
        base_block = doc.get("base") if isinstance(doc.get("base"), Mapping) else {}
        base_tags = [str(t) for t in (base_block.get("tags") or []) if isinstance(t, str) and t.strip()]
        entries.append(
            {
                "key": "base",
                "label": str(base_block.get("label") or "Base"),
                "description": str(base_block.get("description") or ""),
                "tags": base_tags,
                "preferred": preferred == "",
            }
        )

    raw_presets = doc.get("presets")
    if isinstance(raw_presets, Mapping):
        for key, raw_entry in raw_presets.items():
            if not isinstance(raw_entry, Mapping):
                continue
            key_str = str(key)
            p_tags = [str(t) for t in (raw_entry.get("tags") or []) if isinstance(t, str) and t.strip()]
            entries.append(
                {
                    "key": key_str,
                    "label": str(raw_entry.get("label") or key_str),
                    "description": str(raw_entry.get("description") or ""),
                    "tags": p_tags,
                    "preferred": preferred == key_str,
                }
            )

    if role == "spec" and not preferred and entries:
        entries[0]["preferred"] = True

    return model_tags, preferred, entries, ""


def _inspect_model(state: WorkerState, meta: Mapping[str, Any]) -> dict[str, Any]:
    model_id = str(meta["id"])
    role = "script" if meta.get("parametric") is False else str(meta.get("role") or "model")
    tier = workspace.model_tier(meta)
    tags, preferred, presets_list, presets_err = _model_presets_info(meta)

    links: list[dict[str, Any]] = []
    schema_error = ""
    description = str(meta.get("description") or "")
    if meta.get("parametric") is True and not meta.get("parse_error"):
        try:
            schema_resp = state.get_schema(model_id)
            links = _extract_links(schema_resp.get("fields") or (), state.models)
            if not description:
                description = str(schema_resp.get("description") or "")
        except Exception as exc:
            schema_error = str(exc)

    item: dict[str, Any] = {
        "id": model_id,
        "local_id": str(meta["local_id"]),
        "name": str(meta["name"]),
        "file": str(meta["rel_path"]),
        "path": str(meta["path"]),
        "library_id": str(meta["library_id"]),
        "kind": role,
        "tier": tier,
        "entrypoint": str(meta.get("entrypoint") or ""),
        "params_class": str(meta.get("params_class") or ""),
        "has_preview": bool(meta.get("has_preview")),
        "description": description,
        "parse_error": str(meta.get("parse_error") or ""),
        "tags": tags,
        "preferred": preferred,
        "presets": presets_list,
        "links": links,
    }
    if presets_err:
        item["presets_error"] = presets_err
    if schema_error:
        item["schema_error"] = schema_error
    return item


def run_info(
    target: str | Path | None = None,
    *,
    extra_libraries: Sequence[str | Path] = (),
    config_path: Path | None = None,
) -> tuple[int, dict[str, Any]]:
    """Collect library and model metadata for `target` (or all configured libraries when omitted)."""
    targets = [target] if target is not None else ()
    state, resolved_targets = workspace.build_workspace(targets, extra_libraries, config_path=config_path)

    lib_info_map = state.library_info()
    target_path = resolved_targets[0] if resolved_targets else None

    selected_models: list[dict[str, Any]] = []
    selected_lib_ids: set[str] = set()

    if target_path is not None:
        entries = workspace.resolve_targets(state, resolved_targets)
        for entry in entries:
            if entry["kind"] == "model":
                meta = entry["meta"]
                selected_models.append(_inspect_model(state, meta))
                selected_lib_ids.add(str(meta["library_id"]))
        if not selected_lib_ids:
            for lib in state.libraries:
                root = Path(lib["root"])
                if target_path == root or root in target_path.parents or target_path in root.parents:
                    selected_lib_ids.add(str(lib["id"]))
    else:
        for meta in state.models.values():
            selected_models.append(_inspect_model(state, meta))
        selected_lib_ids = {str(lib["id"]) for lib in state.libraries}

    libraries_out: list[dict[str, Any]] = []
    for lib in state.libraries:
        lib_id = str(lib["id"])
        if target_path is not None and lib_id not in selected_lib_ids:
            continue
        info = lib_info_map.get(lib_id) or {}
        libraries_out.append(
            {
                "id": lib_id,
                "name": str(lib["name"]),
                "path": str(lib["path"]),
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

    payload = {
        "version": 1,
        "libraries": libraries_out,
        "models": selected_models,
    }
    return 0, payload


def _markdown_target(rel_path: str) -> str:
    p = Path(rel_path)
    if p.parent.name == p.stem:
        return f"{p.parent.as_posix()}/"
    return p.as_posix()


def format_markdown(payload: Mapping[str, Any]) -> str:
    """Format `info` payload as a Model Catalog markdown table plus Shared Components/Specs lists."""
    models = payload.get("models") or []
    main_models = [m for m in models if m.get("kind") in ("model", "script")]
    components = [m for m in models if m.get("kind") == "component"]
    specs = [m for m in models if m.get("kind") == "spec"]

    lines: list[str] = ["## Model Catalog", ""]
    lines.append("| Model | Description | Shared Components & Specs |")
    lines.append("| :--- | :--- | :--- |")
    for m in sorted(main_models, key=lambda x: str(x["local_id"]).lower()):
        target = _markdown_target(str(m["file"]))
        desc = str(m.get("description") or "—").replace("|", "\\|")
        seen_links: set[str] = set()
        link_parts: list[str] = []
        for link in m.get("links") or []:
            cid = str(link.get("component_id") or "")
            if not cid or cid in seen_links:
                continue
            seen_links.add(cid)
            same_lib = cid.startswith(f"{m['library_id']}/")
            if same_lib and link.get("rel_path") and link.get("local_id"):
                link_label = Path(str(link["local_id"])).name
                link_href = _markdown_target(str(link["rel_path"]))
                link_parts.append(f"[`{link_label}`]({link_href})")
            else:
                link_parts.append(f"`{cid}`")
        links_cell = ", ".join(link_parts) if link_parts else "—"
        lines.append(f"| [`{m['local_id']}`]({target}) | {desc} | {links_cell} |")

    if components:
        lines.extend(["", "### Shared Components", ""])
        for comp in sorted(components, key=lambda x: str(x["local_id"]).lower()):
            target = _markdown_target(str(comp["file"]))
            desc = str(comp.get("description") or "")
            suffix = f" — {desc}" if desc else ""
            lines.append(f"- [`{comp['local_id']}`]({target}){suffix}")

    if specs:
        lines.extend(["", "### Shared Specs", ""])
        for spec in sorted(specs, key=lambda x: str(x["local_id"]).lower()):
            target = _markdown_target(str(spec["file"]))
            desc = str(spec.get("description") or "")
            suffix = f" — {desc}" if desc else ""
            lines.append(f"- [`{spec['local_id']}`]({target}){suffix}")

    return "\n".join(lines)


def format_human(payload: Mapping[str, Any]) -> str:
    """Format `info` payload as readable terminal text."""
    lines: list[str] = []
    libraries = payload.get("libraries") or []
    models = payload.get("models") or []

    if libraries:
        lines.append("Libraries:")
        for lib in libraries:
            extra: list[str] = []
            if lib.get("manifest_id"):
                extra.append(f"id={lib['manifest_id']}")
            if lib.get("requires"):
                req_names = ", ".join(r.get("alias") or r.get("id") or r.get("source") for r in lib["requires"])
                extra.append(f"requires=[{req_names}]")
            meta_str = f" ({', '.join(extra)})" if extra else ""
            lines.append(f"  {lib['id']}: {lib['path']}{meta_str}")
            if lib.get("manifest_error"):
                lines.append(f"    manifest error: {lib['manifest_error']}")
            if lib.get("library_error"):
                lines.append(f"    error: {lib['library_error']}")
            for miss in lib.get("missing_requires") or []:
                lines.append(f"    missing requires: {miss.get('alias') or miss.get('id')}")

    if models:
        if lines:
            lines.append("")
        lines.append("Models:")
        for m in models:
            tags_str = f" tags=[{', '.join(m['tags'])}]" if m.get("tags") else ""
            lines.append(f"  {m['id']} [{m['kind']}, {m['tier']}] ({m['file']}){tags_str}")
            if m.get("description"):
                lines.append(f"    {m['description']}")
            if m.get("parse_error"):
                lines.append(f"    parse error: {m['parse_error']}")
            if m.get("presets"):
                preset_strs = [f"{p['key']}{'*' if p.get('preferred') else ''}" for p in m["presets"]]
                lines.append(f"    presets: {', '.join(preset_strs)}")
            if m.get("links"):
                link_strs = []
                for link in m["links"]:
                    p_str = f" ({link['preset']})" if link.get("preset") else ""
                    link_strs.append(f"{link['group']} -> {link['component_id']}{p_str}")
                lines.append(f"    links: {', '.join(link_strs)}")
    elif not libraries:
        lines.append("No libraries configured.")

    return "\n".join(lines)


def run(args: Any) -> int:
    """CLI entrypoint for `slidercad-cli info`."""
    _, payload = run_info(
        args.path,
        extra_libraries=args.library or (),
    )
    if args.json:
        print(json.dumps(payload, indent=2))
    elif args.markdown:
        print(format_markdown(payload))
    else:
        print(format_human(payload))
    return 0
