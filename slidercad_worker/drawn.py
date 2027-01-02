"""The shapes of what was drawn lately, to measure a face or edge that is picked on screen."""

from __future__ import annotations

from collections import OrderedDict
from typing import Any

from . import reuse

# Going back and forth between a few presets or values then needs no new build.
MAX_DRAWN = 4
MAX_DRAWN_BYTES = 64 * 1024 * 1024

# What is on screen: the model id, the params JSON and the layout.
DrawnKey = tuple[str, str, str]
# The name and shape of each part by its id in the viewer, and whether it is reference geometry.
DrawnParts = dict[str, tuple[str, Any, bool]]


def _size(key: DrawnKey, parts: DrawnParts) -> int:
    return len(key[1]) + sum(reuse.shape_size(shape) for _, shape, _ in parts.values())


class DrawnCache:
    """The parts of recent renders, least recently used out first, within a number of bytes.

    The latest stays whatever its size: it is what is on screen, and the last build holds most of it anyway.
    """

    def __init__(self) -> None:
        self.bytes = 0
        self._entries: OrderedDict[DrawnKey, tuple[int, DrawnParts]] = OrderedDict()

    def __len__(self) -> int:
        return len(self._entries)

    def get(self, key: DrawnKey) -> DrawnParts:
        """The parts drawn for `key`, or none when they are not here."""
        if key not in self._entries:
            return {}
        self._entries.move_to_end(key)
        return self._entries[key][1]

    def put(self, key: DrawnKey, parts: DrawnParts) -> None:
        """Keep `parts`, along with any reference geometry that was drawn for the same values before."""
        parts = {**self.get(key), **parts}
        self._drop(key)
        try:
            size = _size(key, parts)
        except Exception:  # no reason to fail what was drawn: it is only not kept
            return
        self._entries[key] = size, parts
        self.bytes += size
        while len(self._entries) > 1 and (len(self._entries) > MAX_DRAWN or self.bytes > MAX_DRAWN_BYTES):
            self._drop(next(iter(self._entries)))

    def of_model(self, model_id: str) -> list[tuple[DrawnKey, DrawnParts]]:
        return [(key, parts) for key, (_, parts) in self._entries.items() if key[0] == model_id]

    def drop_model(self, model_id: str) -> None:
        for key, _ in self.of_model(model_id):
            self._drop(key)

    def clear(self) -> None:
        self._entries.clear()
        self.bytes = 0

    def _drop(self, key: DrawnKey) -> None:
        size, _ = self._entries.pop(key, (0, {}))
        self.bytes -= size
