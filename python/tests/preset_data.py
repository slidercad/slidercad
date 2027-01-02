"""Schema fields as SliderCAD's worker gives them, and a save as its Go side makes it, for the preset engine's tests."""

from __future__ import annotations

from collections.abc import Collection
from typing import Any


def field(path: str, **extra: Any) -> dict[str, Any]:
    return {"name": path.rsplit(".", 1)[-1], "path": path, "type": "value", **extra}


def group(path: str, children: list[dict[str, Any]], **extra: Any) -> dict[str, Any]:
    return field(path, type="group", children=children, **extra)


def changed(
    current: dict[str, Any], baseline: dict[str, Any], keep: Collection[str] = (), prefix: str = ""
) -> dict[str, Any]:
    """The sparse params a save stores, as Go diffs them (``sparseDiffWithShape``), with the paths ``keep``.

    It goes by the baseline's keys, so a value the baseline has no key for is lost, and a group
    with nothing to store is left out.
    """
    out: dict[str, Any] = {}
    for key, below in baseline.items():
        value = current.get(key, below)
        if isinstance(value, dict) and isinstance(below, dict):
            if inside := changed(value, below, keep, f"{prefix}{key}."):
                out[key] = inside
        elif value != below or prefix + key in keep:
            out[key] = value
    return out
