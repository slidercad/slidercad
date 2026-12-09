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
"""

from __future__ import annotations

__role__ = "spec"

from dataclasses import dataclass

from build123d import Align, Cylinder, Part
from slidercad import default_preset, param

# ==============================================================================
# Standardized Export Configuration
# ==============================================================================
EXPORT_STL: bool = False  # Save .stl to repo-root exports/ (default: False)
EXPORT_STEP: bool = False  # Save .step to repo-root exports/ (default: False)


@default_preset(
    "6 × 2 mm Disc",
    desc="The most common hobby magnet, and the size Gridfinity bases are designed around",
)
@dataclass
class MagnetDiscParams:
    """Measured dimensions of a round disc magnet."""

    diameter: float = param(
        6.0,
        desc="Magnet diameter, as measured",
        unit="mm",
        min=2.0,
        max=30.0,
        step=0.01,
    )
    thickness: float = param(
        2.0,
        desc="Magnet thickness, as measured",
        unit="mm",
        min=0.5,
        max=10.0,
        step=0.01,
    )


def create_magnet_disc(params: MagnetDiscParams) -> Part:
    """Build the magnet itself, standing on z = 0, as reference geometry for model previews."""
    return Cylinder(
        radius=params.diameter / 2.0,
        height=params.thickness,
        align=(Align.CENTER, Align.CENTER, Align.MIN),
    )


def export_filename(params: MagnetDiscParams) -> str:
    """Return standardized lowercase filename stem (without extension) for exports."""
    return f"magnet_disc_{params.diameter:g}x{params.thickness:g}mm".replace(".", "_")


if __name__ == "__main__":
    from slidercad import run_model

    params = MagnetDiscParams()
    run_model(create_magnet_disc(params), export_filename(params), stl=EXPORT_STL, step=EXPORT_STEP)
