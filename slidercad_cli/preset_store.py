"""Writes presets through Go: `internal/presets` is the only code that writes preset files.

The slidercad-cli launcher that runs this CLI also answers `--internal-preset-store`, with one JSON request on
stdin and one JSON answer on stdout (`cmd/slidercad-cli/preset_store.go`).
"""

from __future__ import annotations

import json
import os
import shutil
import subprocess
from collections.abc import Mapping
from pathlib import Path
from typing import Any

from . import workspace

CLI_BIN_ENV = "SLIDERCAD_CLI_BIN"
_FLAG = "--internal-preset-store"
_REPO_ROOT = Path(__file__).resolve().parents[1]


class StoreError(ValueError):
    """The store refused a request, and wrote nothing. The message says why."""


def save(request: Mapping[str, Any]) -> dict[str, Any]:
    """Add or change a preset, and return what it became (`SaveResult` in Go).

    `request` has the fields of Go's `presetStoreRequest`, with absolute paths.
    """
    return _ask({"op": "save", **request})["result"]


def downgrade_base_verification(model_file: Path) -> bool:
    """Put the verification of the model's Base back to unverified. Returns whether there was one."""
    request = {"op": "downgrade_base_verification", "py_path": str(model_file.resolve())}
    return bool(_ask(request).get("verification_reset"))


def _command() -> tuple[list[str], Path | None]:
    """How to start the store, and the folder to do it in. Raises SetupError when there is no way to."""
    if cli_bin := os.environ.get(CLI_BIN_ENV, "").strip():
        return [cli_bin, _FLAG], None
    if (_REPO_ROOT / "cmd" / "slidercad-cli" / "main.go").is_file() and (go := shutil.which("go")):
        return [go, "run", "./cmd/slidercad-cli", _FLAG], _REPO_ROOT
    raise workspace.SetupError(
        "Writing presets needs the slidercad-cli command that comes with SliderCAD (or, in a source checkout, Go)"
    )


def _ask(request: Mapping[str, Any]) -> dict[str, Any]:
    command, folder = _command()
    text = json.dumps(request, ensure_ascii=False)
    try:
        done = subprocess.run(command, cwd=folder, input=text, capture_output=True, encoding="utf-8", check=False)
    except OSError as exc:
        raise workspace.SetupError(f"Could not run {command[0]} to write the preset: {exc}") from exc
    try:
        answer = json.loads(done.stdout)
    except ValueError:
        said = done.stderr.strip() or f"exit code {done.returncode}"
        raise workspace.SetupError(f"Could not write the preset using {command[0]}: {said}") from None
    if not answer.get("ok"):
        raise StoreError(str(answer.get("error") or "the preset could not be written"))
    return answer
