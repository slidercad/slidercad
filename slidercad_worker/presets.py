"""Where a model's presets.json lives, and reading a component preset from it.

The Go side owns presets: it lists, saves and verifies them. The worker only needs the file's
location (reported with each model, and moved along when a model is renamed) and, when
update-defaults enables a component group from one of its presets, that preset's params.
"""

from __future__ import annotations

import inspect
import json
from pathlib import Path
from typing import Any


def sidecar_path(model_dir: Path, stem: str) -> Path:
    """Project preset file for a model (docs/MODEL_CONTRACT.md, file scoping)."""
    return model_dir / ("presets.json" if model_dir.name == stem else f"{stem}.presets.json")


def load_component_preset_params(cls: type, preset_key: str) -> dict[str, Any]:
    """Load sparse ``params`` for ``preset_key`` from ``cls``'s component presets.json."""
    if not preset_key or preset_key == "default":
        return {}
    try:
        src = inspect.getsourcefile(cls)
    except Exception:
        src = None
    if not src:
        return {}
    src_path = Path(src).resolve()
    presets_path = sidecar_path(src_path.parent, src_path.stem)
    if not presets_path.is_file():
        return {}
    try:
        data = json.loads(presets_path.read_text(encoding="utf-8-sig"))
    except Exception:
        return {}
    if not isinstance(data, dict):
        return {}
    presets = data.get("presets")
    if not isinstance(presets, dict):
        return {}
    entry = presets.get(preset_key)
    if not isinstance(entry, dict):
        return {}
    raw_params = entry.get("params")
    return dict(raw_params) if isinstance(raw_params, dict) else {}
