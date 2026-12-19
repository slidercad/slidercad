"""The README headings that SliderCAD links parameters to."""

from __future__ import annotations

import re
from collections.abc import Iterator, Mapping, Sequence
from pathlib import Path
from typing import Any

_HEADING = re.compile(r" {0,3}(#{1,6})\s+(.*?)(?:\s+#+)?\s*$")
_FENCE = re.compile(r" {0,3}(```+|~~~+)")


def _normalize(text: str) -> str:
    return " ".join(text.split()).lower()


def parameter_headings(source: str) -> list[str]:
    """The ``###`` headings under ``## Parameters``, without backticks or asterisks."""
    headings: list[str] = []
    in_parameters = False
    fence = ""
    for line in source.splitlines():
        if mark := _FENCE.match(line):
            if not fence:
                fence = mark[1]
            elif mark[1].startswith(fence):
                fence = ""
            continue
        heading = None if fence else _HEADING.match(line)
        if heading is None:
            continue
        level, title = len(heading[1]), re.sub(r"[`*]", "", heading[2]).strip()
        if level <= 2:
            in_parameters = level == 2 and _normalize(title) == "parameters"
        elif level == 3 and in_parameters:
            headings.append(title)
    return headings


def _visible_fields(fields: Sequence[Mapping[str, Any]]) -> Iterator[Mapping[str, Any]]:
    for field in fields:
        if not field.get("hidden"):
            yield field
            yield from _visible_fields(field.get("children") or [])


def heading_problems(source: str, fields: Sequence[Mapping[str, Any]]) -> list[str]:
    """What is wrong with each heading under ``## Parameters`` that links to no field.

    A heading names a field by its path, or by its label or name when only one field has it. The
    app matches by the same rule (``frontend/src/lib/readmeParameters.ts``), so change them together.
    """
    visible = list(_visible_fields(fields))
    problems: list[str] = []
    for heading in parameter_headings(source):
        text = _normalize(heading)
        if any(_normalize(str(f["path"])) == text for f in visible):
            continue
        paths = [str(f["path"]) for f in visible if text in (_normalize(str(f["label"])), _normalize(str(f["name"])))]
        if not paths:
            problems.append(f"README heading {heading!r} under Parameters names no parameter or group")
        elif len(paths) > 1:
            problems.append(f"README heading {heading!r} names {len(paths)} parameters; use a path: {', '.join(paths)}")
    return problems


def model_readme(py_path: Path) -> str | None:
    """The README the app shows for a model: one in a folder of the model's own."""
    path = py_path.parent / "README.md"
    if py_path.stem != py_path.parent.name or not path.is_file():
        return None
    return path.read_text(encoding="utf-8", errors="replace")
