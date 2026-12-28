"""Gridfinity base feet, with optional magnet pockets and screw holes."""

from __future__ import annotations

import math
from dataclasses import dataclass

from build123d import *
from slidercad import group, param, register_libraries

register_libraries(__file__)

from specs.magnet_disc import MagnetDiscParams

# ==============================================================================
# SliderCAD Discovery
# ==============================================================================
__role__ = "component"


def _floor_step(value: float, step: float) -> float:
    """``value`` rounded down to a multiple of ``step``, kept local so this file mirrors standalone."""
    return round(math.floor(value / step + 1e-9) * step, 6)


GRIDFINITY_UNIT_XY: float = 42.0
GRIDFINITY_CLEARANCE: float = 0.5
GRIDFINITY_FOOT_HEIGHT: float = 4.75
GRIDFINITY_CORNER_RADIUS: float = 3.75

_HOLE_OFFSET: float = 13.0  # from the center of a foot to each magnet or screw
_BOTTOM_INSET: float = 2.95  # how much narrower the bottom of a foot is, on each side
_POCKET_WALL: float = 0.6  # least material beside and above a magnet pocket
_POCKET_LEDGE: float = 0.4  # least width of the rim a screw hole leaves for the magnet

_MAX_SCREW_DIAMETER: float = 6.0
_MAX_POCKET_DIAMETER: float = 2.0 * (
    (GRIDFINITY_UNIT_XY - GRIDFINITY_CLEARANCE) / 2.0 - _BOTTOM_INSET - _HOLE_OFFSET - _POCKET_WALL
)
_MAX_POCKET_DEPTH: float = GRIDFINITY_FOOT_HEIGHT - _POCKET_WALL


@dataclass
class GridfinityBaseParams:
    """Feet that sit in a standard Gridfinity baseplate."""

    grid_x: int | None = param(
        None,
        label="Gridfinity X Override",
        description="Makes the base wider than it needs to be (Auto = smallest that fits). Gridfinity Bin uses Grid X instead",
        unit="U",
        min=1,
        max=12,
        step=1,
    )
    grid_y: int | None = param(
        None,
        label="Gridfinity Y Override",
        description="Makes the base deeper than it needs to be (Auto = smallest that fits). Gridfinity Bin uses Grid Y instead",
        unit="U",
        min=1,
        max=12,
        step=1,
    )
    magnets: bool = param(
        False, label="Base Magnet Pockets", description="Cut a magnet pocket in each corner of every foot"
    )
    magnet: MagnetDiscParams = group(
        MagnetDiscParams,
        preset="disc_6x2",
        description="The magnets you are using: pick a size, or add your own measured size to the Magnet Disc spec",
        when={"magnets": True},
        compatible=lambda s, p: _magnet_problem(s, p),
    )
    magnet_clearance: float = param(
        0.1,
        label="Magnet Diametral Clearance",
        description="Extra pocket diameter over the magnet (lower for a press fit, higher for glue)",
        unit="mm",
        min=-0.2,
        max=lambda p: max(-0.2, min(0.6, _floor_step(_MAX_POCKET_DIAMETER - p.magnet.diameter, 0.05))),
        step=0.05,
        when={"magnets": True},
    )
    magnet_recess: float = param(
        0.2,
        description="Extra pocket depth so magnets sit just below the bottom of the foot",
        unit="mm",
        min=0.0,
        max=lambda p: max(0.0, min(1.0, _floor_step(_MAX_POCKET_DEPTH - p.magnet.thickness, 0.05))),
        step=0.05,
        when={"magnets": True},
    )
    screws: bool = param(
        False,
        label="Screw Holes",
        description="Cut a screw hole in each corner of every foot; with Base Magnet Pockets on, the heads sit in the pockets",
    )
    screw_diameter: float = param(
        3.0,
        description="Size of the hole the screw passes through",
        unit="mm",
        min=2.0,
        max=lambda p: max(2.0, min(_MAX_SCREW_DIAMETER, _floor_step(_max_screw_diameter(p.magnet, p), 0.1))),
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
    """Return (grid_x, grid_y, outer_x, outer_y) for the smallest base that covers (min_x, min_y).

    ``grid_x`` and ``grid_y`` can make it larger, never smaller.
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


def _max_screw_diameter(magnet: MagnetDiscParams, params: GridfinityBaseParams) -> float:
    """The widest screw hole that leaves a rim at the end of the pocket for ``magnet`` to rest on."""
    if not params.magnets:
        return _MAX_SCREW_DIAMETER
    return magnet.diameter + params.magnet_clearance - 2.0 * _POCKET_LEDGE


def _pocket_problem(magnet: MagnetDiscParams, params: GridfinityBaseParams) -> str | None:
    """Why the pocket for ``magnet`` would break out of the foot, or None."""
    if magnet.diameter + params.magnet_clearance > _MAX_POCKET_DIAMETER + 1e-6:
        return f"Too wide: a foot has room for a {_MAX_POCKET_DIAMETER:g} mm pocket"
    if magnet.thickness + params.magnet_recess > _MAX_POCKET_DEPTH + 1e-6:
        return f"Too thick: a foot has room for a {_MAX_POCKET_DEPTH:g} mm deep pocket"
    return None


def _magnet_problem(magnet: MagnetDiscParams, params: GridfinityBaseParams) -> str | None:
    """Why ``magnet`` does not fit these feet, or None."""
    if params.screws and params.screw_diameter > _max_screw_diameter(magnet, params) + 1e-6:
        return "Too small to rest on the rim around the screw hole"
    return _pocket_problem(magnet, params)


def create(
    params: GridfinityBaseParams,
    *,
    grid_x: int | None = None,
    grid_y: int | None = None,
    unit_size: float = GRIDFINITY_UNIT_XY,
    clearance: float = GRIDFINITY_CLEARANCE,
    corner_radius: float = GRIDFINITY_CORNER_RADIUS,
    magnet_offset: float = _HOLE_OFFSET,
) -> Part:
    """Build the grid of Gridfinity feet, standing on z = 0."""
    if params.magnets and (problem := _pocket_problem(params.magnet, params)):
        raise ValueError(f"The magnet does not fit. {problem}")
    gx = grid_x if grid_x is not None else (params.grid_x if params.grid_x is not None else 1)
    gy = grid_y if grid_y is not None else (params.grid_y if params.grid_y is not None else 1)
    gx = max(1, gx)
    gy = max(1, gy)

    unit_w = unit_size - clearance  # 41.5 mm standard
    r_top = corner_radius
    r_mid = max(0.3, r_top - 2.15)
    r_bot = max(0.2, r_top - _BOTTOM_INSET)

    with BuildPart(mode=Mode.PRIVATE) as single_foot:
        # Standard 3-stage ruled loft:
        #   z=0.00 -> z=0.80: 45° bottom chamfer (inset 2.95 mm -> 2.15 mm)
        #   z=0.80 -> z=2.60: vertical step (inset 2.15 mm, height 1.80 mm)
        #   z=2.60 -> z=4.75: 45° upper chamfer (inset 2.15 mm -> 0.00 mm)
        with BuildSketch(Plane.XY):
            RectangleRounded(unit_w - 2.0 * _BOTTOM_INSET, unit_w - 2.0 * _BOTTOM_INSET, r_bot)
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
    from slidercad import main

    main()
