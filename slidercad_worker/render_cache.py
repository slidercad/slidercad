"""Limits and sizing for the in-memory render cache."""

from __future__ import annotations

from typing import Any


MAX_RENDER_CACHE = 24
MAX_RENDER_CACHE_BYTES = 128 * 1024 * 1024


def estimate_render_payload_bytes(payload: dict[str, Any]) -> int:
    """Estimate serialized payload size in O(#parts) without full JSON traversal."""
    total = 4096
    shapes = payload.get("shapes")
    if not isinstance(shapes, dict):
        return total
    parts = shapes.get("parts")
    if not isinstance(parts, list):
        return total
    for part in parts:
        total += 256
        shape = part.get("shape") if isinstance(part, dict) else None
        if isinstance(shape, dict):
            for buf in shape.values():
                if isinstance(buf, dict):
                    raw_buf = buf.get("buffer")
                    if isinstance(raw_buf, str):
                        total += len(raw_buf)
    return total
