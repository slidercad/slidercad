"""Rim around the top of a Gridfinity bin that the next bin stacks onto."""

from __future__ import annotations

from dataclasses import dataclass

from build123d import *
from slidercad import param

# ==============================================================================
# SliderCAD Discovery
# ==============================================================================
__role__ = "component"


STACKING_LIP_DEPTH: float = 2.6
STACKING_LIP_STEP_INSET: float = 1.9
STACKING_LIP_STAGE1_Z: float = 0.7
STACKING_LIP_STAGE2_Z: float = 2.5
# Height of a lip whose 45° top chamfer ran to a knife edge. The flat truncates it, so
# height = this - top_flat and the chamfer a stacked bin seats on stays at 45°.
STACKING_LIP_SHARP_HEIGHT: float = STACKING_LIP_STAGE2_Z + STACKING_LIP_STEP_INSET

# The 2x1 bin the lip is drawn on when it is opened on its own.
EXAMPLE_OUTER_W: float = 83.5
EXAMPLE_OUTER_L: float = 41.5
EXAMPLE_BODY_TOP_Z: float = 14.0
DEFAULT_CORNER_RADIUS: float = 3.75
DEFAULT_WALL_THICKNESS: float = 1.2


@dataclass
class GridfinityStackingLipParams:
    """Rim around the top that the next bin stacks onto."""

    top_flat: float = param(
        0.6,
        description="Width of the flat top of the rim; wider is sturdier and slightly shorter",
        unit="mm",
        min=0.4,
        max=1.2,
        step=0.05,
    )


def _corner_radius(outer_w: float, outer_l: float, corner_radius: float) -> float:
    return max(0.5, min(corner_radius, min(outer_w, outer_l) / 2.0 - 0.1))


def _bin_wall(
    outer_w: float,
    outer_l: float,
    corner_radius: float,
    wall_thickness: float,
    z_top: float,
    center: tuple[float, float],
) -> Part:
    """Draw the bin wall the lip sits on, from Z = 0 up to ``z_top``."""
    r_outer = _corner_radius(outer_w, outer_l, corner_radius)
    with BuildPart() as wall:
        with BuildSketch(Plane.XY):
            with Locations([center]):
                RectangleRounded(outer_w, outer_l, r_outer)
                RectangleRounded(
                    max(1.0, outer_w - 2.0 * wall_thickness),
                    max(1.0, outer_l - 2.0 * wall_thickness),
                    max(0.3, r_outer - wall_thickness),
                    mode=Mode.SUBTRACT,
                )
        extrude(amount=z_top)
    return wall.part


def create_gridfinity_stacking_lip(
    params: GridfinityStackingLipParams,
    *,
    outer_w: float | None = None,
    outer_l: float | None = None,
    corner_radius: float = DEFAULT_CORNER_RADIUS,
    wall_thickness: float = DEFAULT_WALL_THICKNESS,
    z_body_top: float | None = None,
    floor_z: float | None = None,
    center_x: float = 0.0,
    center_y: float = 0.0,
    cutout: Part | Solid | None = None,
) -> Part:
    """Build the stacking lip around the top of a bin.

    It is a solid prism with a ruled loft cut out of the middle, which stays valid at corner
    radii smaller than the lip is deep. Without ``outer_w`` or ``outer_l`` it fits the example bin
    that ``preview_gridfinity_stacking_lip`` draws.
    """
    standalone = outer_w is None or outer_l is None
    eff_w = EXAMPLE_OUTER_W if outer_w is None else outer_w
    eff_l = EXAMPLE_OUTER_L if outer_l is None else outer_l
    eff_z_top = EXAMPLE_BODY_TOP_Z if z_body_top is None else z_body_top
    eff_floor_z = 2.0 if floor_z is None else floor_z

    r_corner = _corner_radius(eff_w, eff_l, corner_radius)
    t_wall = wall_thickness
    lip_depth = STACKING_LIP_DEPTH
    support_h = max(0.2, lip_depth - t_wall)

    top_flat = max(0.4, min(1.2, params.top_flat))
    lip_h = STACKING_LIP_SHARP_HEIGHT - top_flat

    z_bot = max(eff_floor_z, eff_z_top - support_h)
    z0 = eff_z_top
    z1 = eff_z_top + STACKING_LIP_STAGE1_Z
    z2 = eff_z_top + STACKING_LIP_STAGE2_Z
    z3 = eff_z_top + lip_h

    inner_stages = [
        (z_bot, t_wall),
        (z0, lip_depth),
        (z1, STACKING_LIP_STEP_INSET),
        (z2, STACKING_LIP_STEP_INSET),
        (z3, top_flat),
    ]

    with BuildPart() as inner_cut:
        for z_stage, inset in inner_stages:
            w_s = max(1.0, eff_w - 2.0 * inset)
            l_s = max(1.0, eff_l - 2.0 * inset)
            r_s = max(0.2, min(r_corner - inset, min(w_s, l_s) / 2.0 - 0.1))
            with BuildSketch(Plane.XY.offset(z_stage)):
                with Locations([(center_x, center_y)]):
                    RectangleRounded(w_s, l_s, r_s)
        loft(ruled=True)

    with BuildPart() as lip_builder:
        with BuildSketch(Plane.XY.offset(z_bot)):
            with Locations([(center_x, center_y)]):
                RectangleRounded(eff_w, eff_l, r_corner)
        extrude(amount=z3 - z_bot)
        insert(inner_cut.part, mode=Mode.SUBTRACT)

        if cutout is not None:
            insert(cutout, mode=Mode.SUBTRACT)
        if standalone:
            wall = _bin_wall(eff_w, eff_l, corner_radius, t_wall, eff_z_top, (center_x, center_y))
            insert(wall, mode=Mode.SUBTRACT)

    lip_part = lip_builder.part
    assert lip_part is not None, "Failed to generate Gridfinity stacking lip"
    return lip_part


def preview_gridfinity_stacking_lip(params: GridfinityStackingLipParams) -> Part:
    """Show the top of the example bin the lip sits on."""
    wall = _bin_wall(
        EXAMPLE_OUTER_W, EXAMPLE_OUTER_L, DEFAULT_CORNER_RADIUS, DEFAULT_WALL_THICKNESS, EXAMPLE_BODY_TOP_Z, (0.0, 0.0)
    )
    wall.label = "Reference Bin Walls"
    return wall


def export_filename(params: GridfinityStackingLipParams) -> str:
    """Return standardized lowercase filename stem (without extension) for exports."""
    return f"gridfinity_stacking_lip_flat{params.top_flat:g}mm"


if __name__ == "__main__":
    from slidercad import main

    main()
