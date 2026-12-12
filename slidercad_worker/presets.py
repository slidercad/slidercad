"""Where a model's presets.json lives.

The Go side stores presets and ``slidercad.presets`` says what they mean. The worker only needs
the file's location, reported with each model and moved along when a model is renamed.
"""

from __future__ import annotations

from pathlib import Path


def sidecar_path(model_dir: Path, stem: str) -> Path:
    """Project preset file for a model (docs/MODEL_CONTRACT.md, file scoping)."""
    return model_dir / ("presets.json" if model_dir.name == stem else f"{stem}.presets.json")
