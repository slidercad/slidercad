# SPDX-License-Identifier: Apache-2.0
# SPDX-FileCopyrightText: Copyright 2026 Luke Covalt
"""``variables.json``: named numbers that presets link their fields to (docs/MODEL_CONTRACT.md, section 6.1).

A library has its own at its root, which scripts read through ``load_preset``. The user's own are
beside SliderCAD's config.json and only ``slidercad-cli`` reads them, through the same parser.
Unknown keys are ignored. Anything else that is not as it should be is an error, never skipped.
"""

from __future__ import annotations

import json
import math
import re
from collections.abc import Mapping
from pathlib import Path
from typing import Any

VARIABLES_FILE = "variables.json"

_MAX_NAME_LENGTH = 64
_NAME = re.compile(r"[A-Za-z_][A-Za-z0-9_]*")


class VariablesError(ValueError):
    """A variables file that cannot be used, and why."""


def is_finite_number(value: Any) -> bool:
    if isinstance(value, bool) or not isinstance(value, (int, float)):
        return False
    try:
        return math.isfinite(value)
    except OverflowError:  # an int too large for a float
        return False


def _check_name(name: str) -> None:
    if not name:
        raise VariablesError("variable name is required")
    if len(name) > _MAX_NAME_LENGTH:
        raise VariablesError(f"variable name {name!r} exceeds {_MAX_NAME_LENGTH} characters")
    if not _NAME.fullmatch(name):
        raise VariablesError(
            f"invalid variable name {name!r}: use letters, digits, and underscores starting with a letter or underscore"
        )


def _parse_entry(raw: Any, where: str) -> dict[str, Any]:
    if not isinstance(raw, dict):
        raise VariablesError(f"{where} must be a JSON object")
    if "value" not in raw:
        raise VariablesError(f"{where} is missing required numeric field 'value'")
    if not is_finite_number(raw["value"]):
        raise VariablesError(f"{where}.value must be a finite number")

    entry: dict[str, Any] = {"value": raw["value"]}
    for key in ("unit", "description"):
        if key not in raw:
            continue
        if not isinstance(raw[key], str):
            raise VariablesError(f"{where}.{key} must be a string")
        if text := raw[key].strip():
            entry[key] = text
    return entry


def parse_entries(raw: Any, where: str) -> dict[str, dict[str, Any]]:
    """A ``{name: {value, unit?, description?}}`` object. ``where`` is what errors call it."""
    if not isinstance(raw, dict):
        raise VariablesError(f"{where} must be a JSON object")
    for name in raw:
        _check_name(name)
    return {name: _parse_entry(entry, f"{where}.{name}") for name, entry in raw.items()}


def parse_document(text: str, filename: str = VARIABLES_FILE) -> dict[str, Any]:
    """The JSON object that the text of a variables file holds."""
    text = text.removeprefix("\ufeff")
    if not text.strip():
        raise VariablesError(f"{filename} is empty")
    try:
        doc = json.loads(text)
    except ValueError as exc:
        raise VariablesError(f"Invalid JSON in {filename}: {exc}") from exc
    if not isinstance(doc, dict):
        raise VariablesError(f"{filename} must contain a JSON object")
    return doc


def read_document(path: Path) -> dict[str, Any]:
    """``parse_document`` of a file, or {} when there is none."""
    if not path.is_file():
        return {}
    try:
        text = path.read_text(encoding="utf-8")
    except (OSError, UnicodeDecodeError) as exc:
        raise VariablesError(f"Could not read {path.name}: {exc}") from exc
    return parse_document(text, path.name)


def values(entries: Mapping[str, Mapping[str, Any]]) -> dict[str, int | float]:
    """The number of each variable."""
    return {name: entry["value"] for name, entry in entries.items()}


def library_values(root: Path) -> dict[str, int | float]:
    """The library's own variables, from the ``variables.json`` at its root. An error names the file."""
    path = root / VARIABLES_FILE
    try:
        doc = read_document(path)
        return values(parse_entries(doc["variables"], "variables")) if "variables" in doc else {}
    except ValueError as exc:
        raise VariablesError(f"{path}: {exc}") from exc
