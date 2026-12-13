"""
Disc magnet size specification.

The dimensions of a round magnet you actually own. Models read the diameter and
thickness and decide for themselves how to pocket it: fit clearance, recess depth and
polarity belong to the model, because the same magnet press-fits into one part and is
glued into another.

The presets are nominal sizes. Budget magnets often measure a little under, so measure a
few from your bag with calipers and save them as your own preset: every model that links
this spec can then pick that preset, and correcting it later updates every model saved
against it.

A spec holds values only and never builds geometry: `components/magnet` draws the magnet.
"""

from __future__ import annotations

__role__ = "spec"

from dataclasses import dataclass

from slidercad import param


@dataclass
class MagnetDiscParams:
    """Measured dimensions of a round disc magnet."""

    diameter: float = param(
        description="Magnet diameter, as measured",
        unit="mm",
        min=2.0,
        max=30.0,
        step=0.01,
    )
    thickness: float = param(
        description="Magnet thickness, as measured",
        unit="mm",
        min=0.5,
        max=10.0,
        step=0.01,
    )
