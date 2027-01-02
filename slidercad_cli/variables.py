"""User variables (<config>/variables.json) for slidercad_cli, as Go's `internal/variables` reads them."""

from __future__ import annotations

import os
from pathlib import Path
from typing import Any

from slidercad._variables import (
    VARIABLES_FILE,
    VariablesError,
    parse_document,
    parse_entries,
    read_document,
    values,
)
from slidercad.libraries import _slidercad_config_path


def variables_file(config_path: Path | None = None) -> Path:
    """Path to `variables.json` beside SliderCAD's `config.json`."""
    if config_path is None:
        env_cfg = os.environ.get("SLIDERCAD_CONFIG_PATH", "").strip()
        config_path = Path(env_cfg).expanduser() if env_cfg else _slidercad_config_path()
    return config_path.parent / VARIABLES_FILE


def parse_user_variables(raw_text: str) -> dict[str, Any]:
    """Parse the user's `variables.json` fail-closed, returning `{"global": ..., "libraries": ...}`."""
    return _user_variables(parse_document(raw_text))


def _user_variables(doc: dict[str, Any]) -> dict[str, Any]:
    libraries = doc.get("libraries", {})
    if not isinstance(libraries, dict):
        raise VariablesError("libraries must be a JSON object")
    if any(not library_id.strip() for library_id in libraries):
        raise VariablesError("libraries key must not be empty")
    return {
        "global": parse_entries(doc.get("global", {}), "global"),
        "libraries": {lib_id: parse_entries(raw, f"libraries.{lib_id}") for lib_id, raw in libraries.items()},
    }


def load_user_variables(config_path: Path | None = None) -> dict[str, dict[str, Any]]:
    """The global user variables from `<config>/variables.json`; empty when missing.

    Raises ValueError if the file exists and is malformed.
    """
    return _user_variables(read_document(variables_file(config_path)))["global"]


def global_values(config_path: Path | None = None) -> dict[str, float | int]:
    """`{name: value}` for every global user variable; empty when missing."""
    return values(load_user_variables(config_path))
