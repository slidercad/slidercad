"""
Continuous concentric Gridfinity top stacking lip.

Shared geometry component intended to be imported and composed into Gridfinity
models (such as `gridfinity_bin`), while also supporting standalone preview and
export via `create_gridfinity_stacking_lip(...)`.
"""

from __future__ import annotations

from dataclasses import dataclass
from pathlib import Path
from typing import Optional

from build123d import *

try:
    from utils.params import default_preset, param
except ImportError:
    import sys

    for _p in Path(__file__).resolve().parents:
        if (_p / "utils").is_dir():
            sys.path.insert(0, str(_p))
            break
    from utils.params import default_preset, param

# ==============================================================================
# SliderCAD Discovery
# ==============================================================================
__role__ = "component"

# ==============================================================================
# Standardized Export Configuration
# ==============================================================================
EXPORT_STL: bool = False      # Save .stl to repo-root exports/ (default: False)
EXPORT_STEP: bool = False     # Save .step to repo-root exports/ (default: False)

STACKING_LIP_DEPTH: float = 2.6
STACKING_LIP_STEP_INSET: float = 1.9
STACKING_LIP_STAGE1_Z: float = 0.7
STACKING_LIP_STAGE2_Z: float = 2.5


@default_preset(
    "Standard Stacking Lip",
    desc="Continuous Gridfinity top stacking rim with 0.6 mm printable flat top",
)
@dataclass
class GridfinityStackingLipParams:
    """Continuous Gridfinity top stacking rim."""

    height: float = param(
        3.8,
        desc="Stacking lip height above body top",
        unit="mm", min=2.6, max=6.0, step=0.1,
    )
    top_flat: float = param(
        0.6,
        desc="Flat top rim width (prevents fragile knife-edge)",
        unit="mm", min=0.4, max=1.2, step=0.05,
    )


def create_gridfinity_stacking_lip(
    params: GridfinityStackingLipParams,
    *,
    outer_w: Optional[float] = None,
    outer_l: Optional[float] = None,
    corner_radius: float = 3.75,
    wall_thickness: float = 1.2,
    z_body_top: Optional[float] = None,
    floor_z: Optional[float] = None,
    center_x: float = 0.0,
    center_y: float = 0.0,
    cutout: Optional[Part | Solid] = None,
) -> Part | Compound:
    """Generate the continuous Gridfinity stacking lip around the top perimeter.

    Constructed as an outer perimeter prism minus a multi-stage ruled inner loft so
    the lip remains valid and self-intersection-free at any corner radius
    (including tight radii smaller than the 2.6 mm lip depth).

    - Standalone (``outer_w`` or ``outer_l`` omitted): builds a 2×1U translucent
      reference bin wall frame alongside the stacking lip so both straight walls
      and rounded corners are clearly visible.
    - Embedded (``outer_w`` and ``outer_l`` provided): returns only the stacking
      lip ``Part`` positioned at ``(center_x, center_y, z_body_top)``.
    """
    standalone = outer_w is None or outer_l is None
    eff_w = 83.5 if outer_w is None else outer_w
    eff_l = 41.5 if outer_l is None else outer_l
    eff_z_top = 14.0 if z_body_top is None else z_body_top
    eff_floor_z = 2.0 if floor_z is None else floor_z

    r_corner = max(0.5, min(corner_radius, min(eff_w, eff_l) / 2.0 - 0.1))
    t_wall = wall_thickness
    lip_depth = STACKING_LIP_DEPTH
    support_h = max(0.2, lip_depth - t_wall)

    lip_h = max(STACKING_LIP_DEPTH, params.height)
    top_flat = max(0.4, min(1.2, params.top_flat))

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

    ref_part: Optional[Part] = None
    if standalone:
        r_inner = max(0.3, r_corner - t_wall)
        with BuildPart() as ref_builder:
            with BuildSketch(Plane.XY):
                with Locations([(center_x, center_y)]):
                    RectangleRounded(eff_w, eff_l, r_corner)
                    RectangleRounded(
                        max(1.0, eff_w - 2.0 * t_wall),
                        max(1.0, eff_l - 2.0 * t_wall),
                        r_inner,
                        mode=Mode.SUBTRACT,
                    )
            extrude(amount=eff_z_top)
        ref_part = ref_builder.part

    with BuildPart() as lip_builder:
        with BuildSketch(Plane.XY.offset(z_bot)):
            with Locations([(center_x, center_y)]):
                RectangleRounded(eff_w, eff_l, r_corner)
        extrude(amount=z3 - z_bot)
        insert(inner_cut.part, mode=Mode.SUBTRACT)

        if cutout is not None:
            insert(cutout, mode=Mode.SUBTRACT)
        if standalone and ref_part is not None:
            insert(ref_part, mode=Mode.SUBTRACT)

    lip_part = lip_builder.part
    assert lip_part is not None, "Failed to generate Gridfinity stacking lip"

    if standalone and ref_part is not None:
        lip_part.label = "Stacking Lip"
        ref_part.label = "Reference Bin Walls"
        ref_part.color = Color(0.55, 0.58, 0.64, 0.30)
        return Compound(children=[lip_part, ref_part])
    return lip_part


def export_filename(params: GridfinityStackingLipParams) -> str:
    """Return standardized lowercase filename stem (without extension) for exports."""
    return f"gridfinity_stacking_lip_{params.height:g}mm_flat{params.top_flat:g}mm"


if __name__ == "__main__":
    from utils.runner import run_model

    params = GridfinityStackingLipParams()
    part = create_gridfinity_stacking_lip(params)
    run_model(part, export_filename(params), stl=EXPORT_STL, step=EXPORT_STEP)
