"""Size of a round disc magnet.

The presets are nominal sizes, and cheap magnets often measure a little under. Measure yours
and save the size as a preset, and every model that uses magnets can pick it.
"""

from __future__ import annotations

__role__ = "spec"

from dataclasses import dataclass

from slidercad import param


@dataclass
class MagnetDiscParams:
    """Size of a round disc magnet."""

    diameter: float = param(
        description="Measure a few of your magnets with calipers", unit="mm", min=2.0, max=30.0, step=0.01
    )
    thickness: float = param(
        description="Measure a stack of magnets and divide by how many there are",
        unit="mm",
        min=0.5,
        max=10.0,
        step=0.01,
    )
