"""
Standard 42 mm Gridfinity base feet with optional magnet pockets.

Shared geometry component intended to be imported and composed into other models
(such as `gridfinity_bin` and `bottle_caddy`), while also supporting standalone preview
and export via `create_gridfinity_base(...)`.

Magnet pockets are sized from the `magnet_disc` spec plus this component's own fit
clearance and recess, so a measured magnet saved once in the spec sizes every base.
"""

from __future__ import annotations

import math
from dataclasses import dataclass

from build123d import *
from slidercad import base_preset, group, param, register_libraries

register_libraries(__file__)

from specs.magnet_disc import MagnetDiscParams

# ==============================================================================
# SliderCAD Discovery
# ==============================================================================
__role__ = "component"

# ==============================================================================
# Standardized Export Configuration
# ==============================================================================
EXPORT_STL: bool = False  # Save .stl to repo-root exports/ (default: False)
EXPORT_STEP: bool = False  # Save .step to repo-root exports/ (default: False)

GRIDFINITY_UNIT_XY: float = 42.0
GRIDFINITY_CLEARANCE: float = 0.5
GRIDFINITY_FOOT_HEIGHT: float = 4.75
GRIDFINITY_CORNER_RADIUS: float = 3.75


@base_preset(
    "Solid Feet (No Magnets)",
    desc="42 mm-pitch solid Gridfinity base feet without corner magnet pockets",
)
@dataclass
class GridfinityBaseParams:
    """Standard 42 mm Gridfinity-compatible modular base feet."""

    grid_x: int | None = param(
        None,
        label="Gridfinity X Override",
        desc="Feet along X for standalone or auto-sized models (Gridfinity Bin uses Grid X)",
        unit="U",
        min=1,
        max=12,
        step=1,
    )
    grid_y: int | None = param(
        None,
        label="Gridfinity Y Override",
        desc="Feet along Y for standalone or auto-sized models (Gridfinity Bin uses Grid Y)",
        unit="U",
        min=1,
        max=12,
        step=1,
    )
    magnets: bool = param(
        False,
        label="Base Magnet Pockets",
        desc="Cut 4 corner magnet pockets per Gridfinity foot cell",
    )
    magnet: MagnetDiscParams = group(
        MagnetDiscParams,
        preset="disc_6x2",
        desc="The magnets you are using: pick a size, or add your own measured size to the Magnet Disc spec",
        when={"magnets": True},
    )
    magnet_clearance: float = param(
        0.1,
        label="Magnet Diametral Clearance",
        desc="Extra pocket diameter over the magnet (lower for a press fit, higher for glue)",
        unit="mm",
        min=-0.2,
        max=0.6,
        step=0.05,
        when={"magnets": True},
    )
    magnet_recess: float = param(
        0.2,
        desc="Extra pocket depth so magnets sit just below the foot's bottom face",
        unit="mm",
        min=0.0,
        max=1.0,
        step=0.05,
        when={"magnets": True},
    )
    screws: bool = param(
        False,
        label="Screw Holes",
        desc="Cut corner screw holes (combine with Base Magnet Pockets to recess screw heads flush)",
    )
    screw_diameter: float = param(
        3.0,
        desc="Screw through-hole diameter",
        unit="mm",
        min=2.0,
        max=6.0,
        step=0.1,
        when={"screws": True},
    )


def compute_gridfinity_footprint(
    min_x: float,
    min_y: float,
    *,
    unit_size: float = GRIDFINITY_UNIT_XY,
    clearance: float = GRIDFINITY_CLEARANCE,
    grid_x: int | None = None,
    grid_y: int | None = None,
) -> tuple[int, int, float, float]:
    """Compute Gridfinity (grid_x, grid_y, outer_x, outer_y) enclosing (min_x, min_y).

    If manual ``grid_x`` or ``grid_y`` overrides are supplied, they are clamped
    to at least the minimum unit count required to enclose ``(min_x, min_y)``.
    """
    auto_gx = max(1, math.ceil((min_x + clearance - 1e-6) / unit_size))
    auto_gy = max(1, math.ceil((min_y + clearance - 1e-6) / unit_size))

    gx = max(auto_gx, grid_x) if grid_x is not None else auto_gx
    gy = max(auto_gy, grid_y) if grid_y is not None else auto_gy

    outer_x = gx * unit_size - clearance
    outer_y = gy * unit_size - clearance
    return (gx, gy, outer_x, outer_y)


def magnet_pocket_size(params: GridfinityBaseParams) -> tuple[float, float]:
    """Return the magnet pocket (diameter, depth): the magnet plus clearance and recess."""
    diameter = round(params.magnet.diameter + params.magnet_clearance, 4)
    depth = round(params.magnet.thickness + params.magnet_recess, 4)
    return (diameter, depth)


def create_gridfinity_base(
    params: GridfinityBaseParams,
    *,
    grid_x: int | None = None,
    grid_y: int | None = None,
    unit_size: float = GRIDFINITY_UNIT_XY,
    clearance: float = GRIDFINITY_CLEARANCE,
    corner_radius: float = GRIDFINITY_CORNER_RADIUS,
    magnet_offset: float = 13.0,
) -> Part:
    """Build an N × M array of standard 3-stage Gridfinity feet from z = 0 to 4.75 mm."""
    gx = grid_x if grid_x is not None else (params.grid_x if params.grid_x is not None else 1)
    gy = grid_y if grid_y is not None else (params.grid_y if params.grid_y is not None else 1)
    gx = max(1, gx)
    gy = max(1, gy)

    unit_w = unit_size - clearance  # 41.5 mm standard
    r_top = corner_radius
    r_mid = max(0.3, r_top - 2.15)
    r_bot = max(0.2, r_top - 2.95)

    with BuildPart(mode=Mode.PRIVATE) as single_foot:
        # Standard 3-stage ruled loft:
        #   z=0.00 -> z=0.80: 45° bottom chamfer (inset 2.95 mm -> 2.15 mm)
        #   z=0.80 -> z=2.60: vertical step (inset 2.15 mm, height 1.80 mm)
        #   z=2.60 -> z=4.75: 45° upper chamfer (inset 2.15 mm -> 0.00 mm)
        with BuildSketch(Plane.XY):
            RectangleRounded(unit_w - 2.0 * 2.95, unit_w - 2.0 * 2.95, r_bot)
        with BuildSketch(Plane.XY.offset(0.8)):
            RectangleRounded(unit_w - 2.0 * 2.15, unit_w - 2.0 * 2.15, r_mid)
        with BuildSketch(Plane.XY.offset(2.6)):
            RectangleRounded(unit_w - 2.0 * 2.15, unit_w - 2.0 * 2.15, r_mid)
        with BuildSketch(Plane.XY.offset(GRIDFINITY_FOOT_HEIGHT)):
            RectangleRounded(unit_w, unit_w, r_top)
        loft(ruled=True)

        if params.magnets or params.screws:
            mo = magnet_offset
            hole_locs = [(-mo, -mo), (mo, -mo), (-mo, mo), (mo, mo)]

            pocket_diameter, pocket_depth = magnet_pocket_size(params)
            if params.magnets and pocket_depth > 0.0 and pocket_diameter > 0.0:
                with BuildSketch(Plane.XY):
                    with Locations(hole_locs):
                        Circle(pocket_diameter / 2.0)
                extrude(amount=pocket_depth, mode=Mode.SUBTRACT)

            if params.screws and params.screw_diameter > 0.0:
                with BuildSketch(Plane.XY):
                    with Locations(hole_locs):
                        Circle(params.screw_diameter / 2.0)
                extrude(amount=GRIDFINITY_FOOT_HEIGHT, mode=Mode.SUBTRACT)

    with BuildPart(mode=Mode.PRIVATE) as feet_grid:
        with GridLocations(unit_size, unit_size, gx, gy):
            insert(single_foot.part)

    assert feet_grid.part is not None, "Failed to generate Gridfinity base feet"
    return feet_grid.part


def export_filename(params: GridfinityBaseParams) -> str:
    """Return standardized lowercase filename stem (without extension) for exports."""
    gx = params.grid_x if params.grid_x is not None else 1
    gy = params.grid_y if params.grid_y is not None else 1
    parts: list[str] = []
    if params.magnets:
        pocket_diameter, pocket_depth = magnet_pocket_size(params)
        parts.append(f"mag{pocket_diameter:g}x{pocket_depth:g}mm")
    if params.screws:
        parts.append(f"screw{params.screw_diameter:g}mm")
    variant = "_".join(parts) if parts else "solid"
    return f"gridfinity_base_{gx}x{gy}u_{variant}"


if __name__ == "__main__":
    from slidercad import run_model

    params = GridfinityBaseParams()
    part = create_gridfinity_base(params)
    run_model(part, export_filename(params), stl=EXPORT_STL, step=EXPORT_STEP)
