# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""A library's ``library.json``, and which libraries meet what it requires.

SliderCAD's worker and standalone runs (``register_libraries``) both go through here, so one
library finds another by the same rules in the app and in a script.
"""

from __future__ import annotations

import json
import keyword
import re
from collections.abc import Iterable, Mapping
from pathlib import Path
from typing import Any


def namespace_id(raw: Any) -> str:
    """``raw`` as a lowercase Python identifier a library can be imported by, or "" if it cannot be one."""
    if not isinstance(raw, str):
        return ""
    name = re.sub(r"[^a-z0-9_]+", "_", raw.strip().lower()).strip("_")
    return name if name.isidentifier() and not keyword.iskeyword(name) else ""


def _source_id(raw: Any) -> str:
    """A repository URL reduced to what identifies it (``github.com/owner/repo``), however it was written."""
    if not isinstance(raw, str):
        return ""
    source = raw.strip()
    for prefix in ("https://", "http://", "ssh://", "git://"):
        if source.lower().startswith(prefix):
            source = source[len(prefix) :]
            break
    if source.startswith("git@") and ":" in source:
        host, path = source.removeprefix("git@").split(":", 1)
        source = f"{host}/{path}"
    return source.rstrip("/").lower().removesuffix(".git").rstrip("/")


def read_manifest(root: Path) -> tuple[dict[str, Any], str]:
    """The ``id``, ``source`` and ``requires`` of the library at ``root``, and what is wrong with its library.json.

    The file is optional: without one, or with one that cannot be read, all three are empty.
    """
    empty: dict[str, Any] = {"id": "", "source": "", "requires": []}
    path = root / "library.json"
    if not path.is_file():
        return empty, ""
    try:
        raw = json.loads(path.read_text(encoding="utf-8-sig"))
    except (OSError, ValueError) as exc:
        return empty, f"Invalid library.json: {exc}"
    if not isinstance(raw, dict):
        return empty, "Invalid library.json: root must be a JSON object"

    listed = raw.get("requires")
    requires = [_requirement(item) for item in listed if isinstance(item, dict)] if isinstance(listed, list) else []
    return {
        "id": namespace_id(raw.get("id")),
        "source": _source_id(raw.get("source")),
        "requires": [req for req in requires if req["alias"] and (req["id"] or req["source"])],
    }, ""


def _requirement(item: Mapping[str, Any]) -> dict[str, str]:
    """One ``requires`` entry, with the ``alias`` it is imported by: its ``as``, else its ID, else its repository."""
    library_id, source = namespace_id(item.get("id")), _source_id(item.get("source"))
    alias = namespace_id(item.get("as")) or library_id or namespace_id(source.rpartition("/")[2])
    return {"id": library_id, "source": source, "alias": alias}


def libraries_meeting(requirement: Mapping[str, str], libraries: Iterable[dict[str, Any]]) -> list[dict[str, Any]]:
    """Those of ``libraries`` that a ``requires`` entry could mean.

    When both sides name a source, only the source counts. A library that matches by source
    comes before any that names none and matches by ID. Each library has its ``id`` in
    SliderCAD, its ``manifest_id`` and ``source`` from library.json, and its ``default_namespace``.
    """
    by_source: list[dict[str, Any]] = []
    by_id: list[dict[str, Any]] = []
    for library in libraries:
        if requirement["source"] and library["source"]:
            if requirement["source"] == library["source"]:
                by_source.append(library)
        elif requirement["id"] and requirement["id"] in (
            library["manifest_id"],
            library["default_namespace"],
            namespace_id(library["id"]),
        ):
            by_id.append(library)
    return by_source or by_id
