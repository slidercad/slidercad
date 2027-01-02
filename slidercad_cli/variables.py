"""User variables (<config>/variables.json) for slidercad_cli.

Stdlib-only, fail-closed parsing matching Go's ``internal/variables`` package.
"""

from __future__ import annotations

import json
import math
import os
import re
from collections.abc import Mapping
from pathlib import Path
from typing import Any, NoReturn

from slidercad.libraries import _slidercad_config_path

_MAX_NAME_LENGTH = 64
_VALID_NAME_RE = re.compile(r"^[A-Za-z_][A-Za-z0-9_]*$")


def _invalid(message: str) -> NoReturn:
    raise ValueError(message)


def variables_file(config_path: Path | None = None) -> Path:
    """Path to ``variables.json`` beside SliderCAD's ``config.json``."""
    if config_path is not None:
        cfg = config_path
    else:
        env_cfg = os.environ.get("SLIDERCAD_CONFIG_PATH", "").strip()
        cfg = Path(env_cfg).expanduser() if env_cfg else _slidercad_config_path()
    return cfg.parent / "variables.json"


def validate_name(name: str) -> None:
    """Raise ValueError if ``name`` is not a valid ASCII identifier (up to 64 chars)."""
    if not name:
        _invalid("variable name is required")
    if len(name) > _MAX_NAME_LENGTH:
        _invalid(f"variable name {name!r} exceeds {_MAX_NAME_LENGTH} characters")
    if not _VALID_NAME_RE.match(name):
        _invalid(
            f"invalid variable name {name!r}: use letters, digits, and underscores starting with a letter or underscore"
        )


def _parse_entry(raw: Any, where: str) -> dict[str, Any]:
    if not isinstance(raw, dict):
        _invalid(f"{where} must be a JSON object")
    if "value" not in raw:
        _invalid(f"{where} is missing required numeric field 'value'")
    val = raw["value"]
    if isinstance(val, bool) or not isinstance(val, (int, float)) or not math.isfinite(val):
        _invalid(f"{where}.value must be a finite number")

    entry: dict[str, Any] = {"value": val}
    if "unit" in raw:
        unit = raw["unit"]
        if not isinstance(unit, str):
            _invalid(f"{where}.unit must be a string")
        if trimmed := unit.strip():
            entry["unit"] = trimmed
    if "description" in raw:
        desc = raw["description"]
        if not isinstance(desc, str):
            _invalid(f"{where}.description must be a string")
        if trimmed := desc.strip():
            entry["description"] = trimmed
    return entry


def _parse_var_map(raw: Any, where: str) -> dict[str, dict[str, Any]]:
    if not isinstance(raw, dict):
        _invalid(f"{where} must be a JSON object")
    out: dict[str, dict[str, Any]] = {}
    for name, entry_raw in raw.items():
        if not isinstance(name, str):
            _invalid(f"{where} keys must be strings")
        validate_name(name)
        out[name] = _parse_entry(entry_raw, f"{where}.{name}")
    return out


def parse_user_variables(raw_text: str, filename: str = "variables.json") -> dict[str, Any]:
    """Parse ``variables.json`` fail-closed, returning ``{"global": ..., "libraries": ...}``."""
    stripped = raw_text.lstrip("\ufeff")
    if not stripped.strip():
        _invalid(f"{filename} is empty")
    try:
        doc = json.loads(stripped)
    except ValueError as exc:
        raise ValueError(f"Invalid JSON in {filename}: {exc}") from exc
    if not isinstance(doc, dict):
        _invalid(f"{filename} must contain a JSON object")

    global_vars: dict[str, dict[str, Any]] = {}
    if "global" in doc:
        global_vars = _parse_var_map(doc["global"], "global")

    libraries: dict[str, dict[str, dict[str, Any]]] = {}
    if "libraries" in doc:
        raw_libs = doc["libraries"]
        if not isinstance(raw_libs, dict):
            _invalid("libraries must be a JSON object")
        for lib_id, raw_lib_vars in raw_libs.items():
            if not isinstance(lib_id, str) or not lib_id.strip():
                _invalid("libraries key must not be empty")
            libraries[lib_id] = _parse_var_map(raw_lib_vars, f"libraries.{lib_id}")

    return {"global": global_vars, "libraries": libraries}


def load_user_variables(config_path: Path | None = None) -> dict[str, dict[str, Any]]:
    """Load global user variables from ``<config>/variables.json``; empty dict when missing.

    Raises ValueError if the file exists and is malformed.
    """
    path = variables_file(config_path)
    if not path.is_file():
        return {}
    try:
        text = path.read_text(encoding="utf-8-sig")
    except OSError as exc:
        raise ValueError(f"Could not read {path.name}: {exc}") from exc
    parsed = parse_user_variables(text, path.name)
    return dict(parsed["global"])


def global_values(config_path: Path | None = None) -> dict[str, float | int]:
    """Return ``{name: value}`` for every global user variable; empty dict when missing."""
    entries: Mapping[str, Mapping[str, Any]] = load_user_variables(config_path)
    return {name: entry["value"] for name, entry in entries.items()}
