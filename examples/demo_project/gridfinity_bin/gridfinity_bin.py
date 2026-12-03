"""
Stackable Gridfinity storage bin with label holder, scoops, and dividers.

Composes five modular feature stages in `create_gridfinity_bin(params)`,
delegating standard Gridfinity geometry to shared components in `components/`:

1. `create_base_feet(params)`           - Standard 42 mm Gridfinity feet (`components/gridfinity_base`)
2. `create_bin_body(params)`            - Outer shell, solid angled drawer-spacer overhangs, and tapered compartments
3. `create_stacking_lip(params)`        - Continuous concentric top stacking rim (`components/gridfinity_stacking_lip`)
4. `create_compartment_scoops(params)`  - Circular finger-scoop ramps (adapts to vertical & overhanging walls)
5. `create_label_holders(params)`       - Pred-compatible horizontal label shelves (`components/gridfinity_label_holder`)
"""

from __future__ import annotations

import math
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, Optional
from build123d import *
from OCP.StdFail import StdFail_NotDone

try:
    from components.gridfinity_base import (
        GRIDFINITY_FOOT_HEIGHT,
        GridfinityBaseParams,
        create_gridfinity_base,
    )
    from components.gridfinity_label_holder import (
        GridfinityLabelHolderParams,
        create_gridfinity_label_holder,
        create_label_slot_cutouts,
    )
    from components.gridfinity_stacking_lip import (
        GridfinityStackingLipParams,
        create_gridfinity_stacking_lip,
    )
    from utils.params import group, param
except ImportError:
    import sys

    for _p in Path(__file__).resolve().parents:
        if (_p / "utils").is_dir():
            sys.path.insert(0, str(_p))
            break
    from components.gridfinity_base import (
        GRIDFINITY_FOOT_HEIGHT,
        GridfinityBaseParams,
        create_gridfinity_base,
    )
    from components.gridfinity_label_holder import (
        GridfinityLabelHolderParams,
        create_gridfinity_label_holder,
        create_label_slot_cutouts,
    )
    from components.gridfinity_stacking_lip import (
        GridfinityStackingLipParams,
        create_gridfinity_stacking_lip,
    )
    from utils.params import group, param

# ==============================================================================
# Standardized Export Configuration
# ==============================================================================
EXPORT_STL: bool = False     # Save .stl to repo-root exports/ (default: False)
EXPORT_STEP: bool = False    # Save .step to repo-root exports/ (default: False)


@dataclass
class CoreParams:
    """Grid units, pitch, walls, floor, and corner radius."""

    grid_x: int = param(
        2,
        label="Grid X (Width)",
        desc="Number of grid units along X",
        min=1, max=8, step=1,
    )
    grid_y: int = param(
        2,
        label="Grid Y (Depth)",
        desc="Number of grid units along Y",
        min=1, max=8, step=1,
    )
    grid_z: int = param(
        6,
        label="Grid Z (Height)",
        desc="Number of 7 mm height units along Z",
        min=2, max=12, step=1,
    )
    unit_size: float = param(
        42.0,
        desc="Base XY grid pitch (standard Gridfinity = 42)",
        unit="mm",
    )
    unit_z: float = param(
        7.0,
        label="Z Unit Pitch",
        desc="Vertical height unit pitch (standard = 7)",
        unit="mm",
    )
    grid_clearance: float = param(
        0.5,
        desc="Total XY clearance gap between adjacent bins",
        unit="mm",
    )
    wall_thickness: float = param(
        1.2,
        desc="Exterior wall thickness",
        unit="mm", min=0.8, max=4.0, step=0.2,
    )
    floor_thickness: float = param(
        2.0,
        desc="Solid floor thickness above base feet",
        unit="mm", min=1.0, max=6.0, step=0.2,
    )
    corner_radius: float = param(
        3.75,
        desc="Outer vertical corner radius",
        unit="mm", min=1.0, max=8.0, step=0.25,
    )


@dataclass
class ScoopParams:
    """Ergonomic compartment finger scoops."""

    enabled: bool = param(
        True,
        desc="Enable interior finger scoops",
    )
    style: Literal["directional", "bowl"] = param(
        "directional",
        desc="Per-wall scoops or 360° dish bottom",
    )
    bowl_radius: float = param(
        8.0,
        desc="All-around floor fillet radius",
        unit="mm", min=0.0, max=25.0, step=0.5, when={"style": "bowl"},
    )
    front_radius: float = param(
        12.0,
        desc="Front (-Y) finger scoop radius (0 = off)",
        unit="mm", min=0.0, max=25.0, step=0.5, when={"style": "directional"},
    )
    back_radius: float = param(
        6.0,
        desc="Back (+Y) finger scoop radius (0 = off)",
        unit="mm", min=0.0, max=25.0, step=0.5, when={"style": "directional"},
    )
    left_radius: float = param(
        0.0,
        desc="Left (-X) finger scoop radius (0 = off)",
        unit="mm", min=0.0, max=25.0, step=0.5, when={"style": "directional"},
    )
    right_radius: float = param(
        0.0,
        desc="Right (+X) finger scoop radius (0 = off)",
        unit="mm", min=0.0, max=25.0, step=0.5, when={"style": "directional"},
    )


@dataclass
class DividersParams:
    """Interior compartment dividing walls."""

    enabled: bool = param(
        False,
        desc="Add interior dividing walls",
    )
    x: int = param(
        1,
        label="X Dividers",
        desc="Divider walls along X (0 = undivided)",
        min=0, max=6, step=1,
    )
    y: int = param(
        0,
        label="Y Dividers",
        desc="Divider walls along Y (0 = undivided)",
        min=0, max=6, step=1,
    )
    thickness: float = param(
        1.2,
        desc="Dividing wall thickness",
        unit="mm", min=0.8, max=3.0, step=0.2,
    )


@dataclass
class OverhangParams:
    """Drawer spacer gap overhangs (fills dead space above baseplate padding)."""

    enabled: bool = param(
        False,
        desc="Extend upper body over drawer spacer gaps",
    )
    front: float = param(
        0.0,
        desc="Extension past front (-Y) grid boundary",
        unit="mm", min=0.0, max=40.0, step=0.5,
    )
    back: float = param(
        0.0,
        desc="Extension past back (+Y) grid boundary",
        unit="mm", min=0.0, max=40.0, step=0.5,
    )
    left: float = param(
        0.0,
        desc="Extension past left (-X) grid boundary",
        unit="mm", min=0.0, max=40.0, step=0.5,
    )
    right: float = param(
        0.0,
        desc="Extension past right (+X) grid boundary",
        unit="mm", min=0.0, max=40.0, step=0.5,
    )
    chamfer_angle: float = param(
        45.0,
        desc="Print-safe underside transition angle",
        unit="°", min=30.0, max=65.0, step=1.0,
    )


@dataclass
class GridfinityBinParams:
    """Single source of truth parameters for the parametric Gridfinity bin."""

    core: CoreParams = group(CoreParams)
    base: GridfinityBaseParams | None = group(
        GridfinityBaseParams,
        label="Base Feet",
    )
    stacking_lip: GridfinityStackingLipParams | None = group(
        GridfinityStackingLipParams,
        label="Stacking Lip",
    )
    label: GridfinityLabelHolderParams | None = group(
        GridfinityLabelHolderParams,
        label="Label Holder",
    )
    scoop: ScoopParams = group(ScoopParams)
    dividers: DividersParams = group(DividersParams)
    overhang: OverhangParams = group(OverhangParams)


# ==============================================================================
# Helper: Derived Envelope & Overhang Taper Geometry
# ==============================================================================
@dataclass
class _BinEnvelope:
    """Internal pre-calculated envelope dimensions shared across components."""
    gx: int
    gy: int
    gz: int
    pitch_xy: float
    pitch_z: float
    foot_h: float
    body_h: float
    floor_z: float
    z_trans: float
    has_overhang: bool
    ov_f: float
    ov_b: float
    ov_l: float
    ov_r: float
    base_w: float
    base_l: float
    top_w: float
    top_l: float
    top_cx: float
    top_cy: float
    r_corner: float
    # Inner cavity dimensions at top (z >= z_trans)
    inner_w: float
    inner_l: float
    r_inner: float
    # Inner cavity dimensions at floor level (z = floor_z)
    floor_inner_w: float
    floor_inner_l: float
    floor_inner_cx: float
    floor_inner_cy: float
    floor_x_left: float
    floor_x_right: float
    floor_y_front: float
    floor_y_back: float
    top_x_left: float
    top_x_right: float
    top_y_front: float
    top_y_back: float
    # Compartment grid at top
    comp_w: float
    comp_l: float
    cx_count: int
    cy_count: int


def _compute_envelope(params: GridfinityBinParams) -> _BinEnvelope:
    """Computes derived dimensions for the bin, overhangs, and compartments."""
    c = params.core
    ov = params.overhang
    div = params.dividers

    gx = max(1, c.grid_x)
    gy = max(1, c.grid_y)
    gz = max(1, c.grid_z)
    pitch_xy = c.unit_size
    pitch_z = c.unit_z
    clr = c.grid_clearance

    foot_h = GRIDFINITY_FOOT_HEIGHT if params.base is not None else 0.0
    body_h = gz * pitch_z
    floor_z = foot_h + c.floor_thickness

    base_w = gx * pitch_xy - clr
    base_l = gy * pitch_xy - clr

    if ov.enabled:
        ov_f = max(0.0, ov.front)
        ov_b = max(0.0, ov.back)
        ov_l = max(0.0, ov.left)
        ov_r = max(0.0, ov.right)
    else:
        ov_f = ov_b = ov_l = ov_r = 0.0
    max_ov = max(ov_f, ov_b, ov_l, ov_r)
    has_overhang = max_ov > 0.0

    if has_overhang:
        angle_rad = math.radians(max(15.0, min(75.0, ov.chamfer_angle)))
        chamfer_rise = max_ov * math.tan(angle_rad)
        z_trans = min(body_h - 0.5, foot_h + chamfer_rise)
    else:
        z_trans = foot_h

    x_min = -base_w / 2.0 - ov_l
    x_max = base_w / 2.0 + ov_r
    y_min = -base_l / 2.0 - ov_f
    y_max = base_l / 2.0 + ov_b

    top_w = x_max - x_min
    top_l = y_max - y_min
    top_cx = (x_min + x_max) / 2.0
    top_cy = (y_min + y_max) / 2.0

    r_corner = max(0.5, min(c.corner_radius, min(base_w, base_l) / 2.0 - 0.1))

    t_wall = c.wall_thickness
    t_div = div.thickness
    if div.enabled:
        cx_count = max(0, div.x) + 1
        cy_count = max(0, div.y) + 1
    else:
        cx_count = 1
        cy_count = 1

    inner_w = top_w - 2.0 * t_wall
    inner_l = top_l - 2.0 * t_wall
    comp_w = (inner_w - (cx_count - 1) * t_div) / cx_count
    comp_l = (inner_l - (cy_count - 1) * t_div) / cy_count
    r_inner = max(0.5, min(r_corner - t_wall, min(comp_w, comp_l) / 2.0 - 0.1))

    top_x_left = top_cx - inner_w / 2.0
    top_x_right = top_cx + inner_w / 2.0
    top_y_front = top_cy - inner_l / 2.0
    top_y_back = top_cy + inner_l / 2.0

    # Compute inner cavity bounds at z = floor_z so sloped overhang walls stay solid with thickness >= t_wall
    if has_overhang and z_trans > floor_z:
        dz = z_trans - foot_h
        tau_floor = (floor_z - foot_h) / dz

        # Outer bounds at z = floor_z
        out_x_min_fl = -base_w / 2.0 - tau_floor * ov_l
        out_x_max_fl = base_w / 2.0 + tau_floor * ov_r
        out_y_min_fl = -base_l / 2.0 - tau_floor * ov_f
        out_y_max_fl = base_l / 2.0 + tau_floor * ov_b

        # Horizontal inset needed on each sloped side to maintain perpendicular thickness t_wall
        inset_l = t_wall * math.sqrt(1.0 + (ov_l / dz) ** 2)
        inset_r = t_wall * math.sqrt(1.0 + (ov_r / dz) ** 2)
        inset_f = t_wall * math.sqrt(1.0 + (ov_f / dz) ** 2)
        inset_b = t_wall * math.sqrt(1.0 + (ov_b / dz) ** 2)

        floor_x_left = out_x_min_fl + inset_l
        floor_x_right = out_x_max_fl - inset_r
        floor_y_front = out_y_min_fl + inset_f
        floor_y_back = out_y_max_fl - inset_b

        floor_inner_w = max(4.0, floor_x_right - floor_x_left)
        floor_inner_l = max(4.0, floor_y_back - floor_y_front)
        floor_inner_cx = (floor_x_left + floor_x_right) / 2.0
        floor_inner_cy = (floor_y_front + floor_y_back) / 2.0
    else:
        floor_inner_w = inner_w
        floor_inner_l = inner_l
        floor_inner_cx = top_cx
        floor_inner_cy = top_cy
        floor_x_left = top_x_left
        floor_x_right = top_x_right
        floor_y_front = top_y_front
        floor_y_back = top_y_back

    return _BinEnvelope(
        gx=gx,
        gy=gy,
        gz=gz,
        pitch_xy=pitch_xy,
        pitch_z=pitch_z,
        foot_h=foot_h,
        body_h=body_h,
        floor_z=floor_z,
        z_trans=z_trans,
        has_overhang=has_overhang,
        ov_f=ov_f,
        ov_b=ov_b,
        ov_l=ov_l,
        ov_r=ov_r,
        base_w=base_w,
        base_l=base_l,
        top_w=top_w,
        top_l=top_l,
        top_cx=top_cx,
        top_cy=top_cy,
        r_corner=r_corner,
        inner_w=inner_w,
        inner_l=inner_l,
        r_inner=r_inner,
        floor_inner_w=floor_inner_w,
        floor_inner_l=floor_inner_l,
        floor_inner_cx=floor_inner_cx,
        floor_inner_cy=floor_inner_cy,
        floor_x_left=floor_x_left,
        floor_x_right=floor_x_right,
        floor_y_front=floor_y_front,
        floor_y_back=floor_y_back,
        top_x_left=top_x_left,
        top_x_right=top_x_right,
        top_y_front=top_y_front,
        top_y_back=top_y_back,
        comp_w=comp_w,
        comp_l=comp_l,
        cx_count=cx_count,
        cy_count=cy_count,
    )


def _create_tapered_inner_envelope(env: _BinEnvelope) -> Part:
    """
    Builds the overall interior cavity solid (from z = floor_z to z = body_h)
    that tapers inward along any angled overhang walls so exterior walls remain
    100% solid with full perpendicular wall thickness.
    """
    r_fl = max(0.5, min(env.r_inner, min(env.floor_inner_w, env.floor_inner_l) / 2.0 - 0.1))

    with BuildPart() as cav_builder:
        if env.has_overhang and env.z_trans > env.floor_z:
            with BuildSketch(Plane.XY.offset(env.floor_z)) as sk_fl:
                with Locations([(env.floor_inner_cx, env.floor_inner_cy)]):
                    RectangleRounded(env.floor_inner_w, env.floor_inner_l, r_fl)
            with BuildSketch(Plane.XY.offset(env.z_trans)) as sk_tr:
                with Locations([(env.top_cx, env.top_cy)]):
                    RectangleRounded(env.inner_w, env.inner_l, env.r_inner)
            loft(ruled=True)

            if env.body_h > env.z_trans:
                with BuildSketch(Plane.XY.offset(env.z_trans)) as sk_up:
                    with Locations([(env.top_cx, env.top_cy)]):
                        RectangleRounded(env.inner_w, env.inner_l, env.r_inner)
                extrude(amount=env.body_h - env.z_trans)
        else:
            with BuildSketch(Plane.XY.offset(env.floor_z)) as sk_full:
                with Locations([(env.top_cx, env.top_cy)]):
                    RectangleRounded(env.inner_w, env.inner_l, env.r_inner)
            extrude(amount=env.body_h - env.floor_z)

    return cav_builder.part


# ==============================================================================
# Component 1: Standard Gridfinity Base Feet (via components/gridfinity_base)
# ==============================================================================
def create_base_feet(params: GridfinityBinParams) -> Optional[Part]:
    """
    Generates the N x M array of standard 3-stage Gridfinity base feet (z = 0 to 4.75mm),
    including optional magnet pockets and mounting screw through-holes.
    """
    if params.base is None:
        return None
    env = _compute_envelope(params)
    return create_gridfinity_base(
        params.base,
        grid_x=env.gx,
        grid_y=env.gy,
        unit_size=env.pitch_xy,
        clearance=params.core.grid_clearance,
        corner_radius=env.r_corner,
    )


# ==============================================================================
# Component 2: Main Bin Body, Overhangs & Interior Compartments
# ==============================================================================
def create_bin_body(params: GridfinityBinParams) -> Part:
    """
    Generates the main bin body from z = 4.75mm up to z = grid_z * unit_z,
    including solid angled drawer-spacer overhangs and subdivided interior compartments.
    """
    env = _compute_envelope(params)

    with BuildPart() as body_builder:
        # 1. Outer solid body (from foot_h up to body_h)
        if not env.has_overhang:
            with BuildSketch(Plane.XY.offset(env.foot_h)) as sk_body:
                RectangleRounded(env.base_w, env.base_l, env.r_corner)
            extrude(amount=env.body_h - env.foot_h)
        else:
            with BuildSketch(Plane.XY.offset(env.foot_h)) as sk_base:
                RectangleRounded(env.base_w, env.base_l, env.r_corner)
            with BuildSketch(Plane.XY.offset(env.z_trans)) as sk_trans:
                with Locations([(env.top_cx, env.top_cy)]):
                    RectangleRounded(env.top_w, env.top_l, env.r_corner)
            loft(ruled=True)

            if env.body_h > env.z_trans:
                with BuildSketch(Plane.XY.offset(env.z_trans)) as sk_upper:
                    with Locations([(env.top_cx, env.top_cy)]):
                        RectangleRounded(env.top_w, env.top_l, env.r_corner)
                extrude(amount=env.body_h - env.z_trans)

        # 2. Subtract subdivided interior compartments (clipped to the tapered inner envelope)
        t_div = params.dividers.thickness
        cavity_h = env.body_h - env.floor_z
        if cavity_h > 0:
            inner_env_part = _create_tapered_inner_envelope(env)

            if env.cx_count == 1 and env.cy_count == 1:
                insert(inner_env_part, mode=Mode.SUBTRACT)
            else:
                with BuildPart() as prisms_builder:
                    with BuildSketch(Plane.XY.offset(env.floor_z)) as comp_sk:
                        locs = []
                        for icx in range(env.cx_count):
                            for icy in range(env.cy_count):
                                ccx = (
                                    env.top_cx
                                    - env.inner_w / 2.0
                                    + env.comp_w / 2.0
                                    + icx * (env.comp_w + t_div)
                                )
                                ccy = (
                                    env.top_cy
                                    - env.inner_l / 2.0
                                    + env.comp_l / 2.0
                                    + icy * (env.comp_l + t_div)
                                )
                                locs.append((ccx, ccy))
                        with Locations(locs):
                            RectangleRounded(env.comp_w, env.comp_l, env.r_inner)
                    extrude(amount=cavity_h)
                    insert(inner_env_part, mode=Mode.INTERSECT)

                insert(prisms_builder.part, mode=Mode.SUBTRACT)

        # 3. If a label pocket spans across an interior X-divider (e.g. full_width or center_1u),
        #    recess the top of the X-divider for the label socket while keeping the divider
        #    wall underneath as structural support for the shelf deck.
        if params.label is not None:
            slot_cutout = _bin_label_slot_cutouts(params, env)
            if slot_cutout is not None:
                insert(slot_cutout, mode=Mode.SUBTRACT)

    return body_builder.part


# ==============================================================================
# Component 3: Concentric Top Stacking Lip (via components/gridfinity_stacking_lip)
# ==============================================================================
def create_stacking_lip(params: GridfinityBinParams) -> Optional[Part]:
    """
    Generates the continuous Gridfinity stacking lip around the entire top perimeter.
    """
    if params.stacking_lip is None:
        return None

    env = _compute_envelope(params)
    slot_cutout = _bin_label_slot_cutouts(params, env) if params.label is not None else None

    lip = create_gridfinity_stacking_lip(
        params.stacking_lip,
        outer_w=env.top_w,
        outer_l=env.top_l,
        corner_radius=env.r_corner,
        wall_thickness=params.core.wall_thickness,
        z_body_top=env.body_h,
        floor_z=env.floor_z,
        center_x=env.top_cx,
        center_y=env.top_cy,
        cutout=slot_cutout,
    )
    return lip if isinstance(lip, Part) else None


# ==============================================================================
# Component 4: Ergonomic Compartment Finger Scoops
# ==============================================================================
def _compartment_centres(
    env: _BinEnvelope, t_div: float
) -> list[tuple[int, int, float, float]]:
    """Return ``(icx, icy, ccx, ccy)`` for every compartment in the grid."""
    out: list[tuple[int, int, float, float]] = []
    for icx in range(env.cx_count):
        for icy in range(env.cy_count):
            ccx = (
                env.top_cx
                - env.inner_w / 2.0
                + env.comp_w / 2.0
                + icx * (env.comp_w + t_div)
            )
            ccy = (
                env.top_cy
                - env.inner_l / 2.0
                + env.comp_l / 2.0
                + icy * (env.comp_l + t_div)
            )
            out.append((icx, icy, ccx, ccy))
    return out


def _compartment_floor_bounds(
    env: _BinEnvelope, icx: int, icy: int, ccx: float, ccy: float
) -> tuple[float, float, float, float]:
    """Return a compartment's ``(x_left, x_right, y_front, y_back)`` at floor level.

    Interior walls sit where the top profile puts them; a compartment on the outside of
    the grid instead reaches to the floor of the tapered cavity, which an overhang pushes
    outward below ``z_trans``.
    """
    x_left_top = ccx - env.comp_w / 2.0
    x_right_top = ccx + env.comp_w / 2.0
    y_front_top = ccy - env.comp_l / 2.0
    y_back_top = ccy + env.comp_l / 2.0
    return (
        env.floor_x_left if icx == 0 else x_left_top,
        env.floor_x_right if icx == env.cx_count - 1 else x_right_top,
        env.floor_y_front if icy == 0 else y_front_top,
        env.floor_y_back if icy == env.cy_count - 1 else y_back_top,
    )


def _build_bowl_scoop(
    env: _BinEnvelope,
    ccx: float,
    ccy: float,
    req_bowl_r: float,
    comp_fl_w: float,
    comp_fl_l: float,
    cavity_h: float,
    inner_env_part: Part,
) -> Optional[Part]:
    """Return the fill that turns one compartment's floor into a 360° dish."""
    r_bowl = min(req_bowl_r, min(comp_fl_w, comp_fl_l) * 0.42, cavity_h * 0.75)
    if r_bowl <= 0.5:
        return None

    # Build the unfilleted lower compartment prism (clipped to tapered inner envelope)
    prism_h = min(cavity_h, r_bowl + 2.0)
    with BuildPart() as unfilleted_cav:
        with BuildSketch(Plane.XY.offset(env.floor_z)):
            with Locations([(ccx, ccy)]):
                RectangleRounded(env.comp_w, env.comp_l, env.r_inner)
        extrude(amount=prism_h)
        insert(inner_env_part, mode=Mode.INTERSECT)

    # Clipping against the tapered envelope can leave a floor that will not carry the radius
    # the compartment was sized for, so ask the solid itself what it will take rather than
    # letting the fillet fail. The common untapered case answers on the first try.
    bot_edges = unfilleted_cav.part.faces().sort_by(Axis.Z)[0].edges()
    try:
        with BuildPart() as filleted_cav:
            insert(unfilleted_cav.part)
            fillet(filleted_cav.faces().sort_by(Axis.Z)[0].edges(), radius=r_bowl)
    except (ValueError, StdFail_NotDone):
        try:
            safe_r = unfilleted_cav.part.max_fillet(bot_edges, tolerance=0.05) * 0.95
        except RuntimeError:
            return None
        if safe_r <= 0.5:
            return None
        with BuildPart() as filleted_cav:
            insert(unfilleted_cav.part)
            fillet(filleted_cav.faces().sort_by(Axis.Z)[0].edges(), radius=safe_r)

    with BuildPart() as bowl_scoop:
        insert(unfilleted_cav.part)
        insert(filleted_cav.part, mode=Mode.SUBTRACT)

    return bowl_scoop.part


def _build_directional_scoop(
    env: _BinEnvelope,
    ccx: float,
    ccy: float,
    axis: Literal["y", "x"],
    s: float,
    wall_corner: float,
    d_slope: float,
    comp_floor_span: float,
    max_frac: float,
    req_radius: float,
    cavity_h: float,
    inner_env_part: Part,
) -> Optional[Part]:
    """Return the fill that ramps one compartment wall down to its floor."""
    if d_slope > 1e-4 and env.z_trans > env.floor_z:
        dz_slope = env.z_trans - env.floor_z
        alpha = math.atan2(dz_slope, d_slope)
        wall_seg_len = math.hypot(d_slope, dz_slope)
    else:
        alpha = math.pi / 2.0
        wall_seg_len = cavity_h - 1.0

    tan_half = math.tan(alpha / 2.0)
    if tan_half <= 1e-4:
        return None

    max_tan_len = min(comp_floor_span * max_frac, wall_seg_len * 0.95)
    sr = min(req_radius, max_tan_len / tan_half)
    if sr <= 0.5:
        return None

    # Avoid exact equal-radius Steinmetz singularity where the horizontal
    # scoop cylinder meets the vertical compartment corner cylinder (r_inner).
    l_tan = sr * tan_half
    if abs(sr - env.r_inner) < 1e-3 or abs(l_tan - env.r_inner) < 1e-3:
        sr -= 1e-3
        if sr <= 0.5:
            return None
        l_tan = sr * tan_half

    scoop_h = l_tan * math.sin(alpha)
    if scoop_h <= 1e-3:
        return None

    c_arc = wall_corner + s * l_tan
    cz_arc = env.floor_z + sr
    wall_top = wall_corner - s * l_tan * math.cos(alpha)
    z_top = env.floor_z + scoop_h
    pad = 1.0

    if axis == "y":
        prof_plane = Plane(origin=(ccx, 0.0, 0.0), x_dir=(0, 1, 0), z_dir=(1, 0, 0))
        half_ext = env.comp_w / 2.0 + pad
    else:
        prof_plane = Plane(origin=(0.0, ccy, 0.0), x_dir=(1, 0, 0), z_dir=(0, -1, 0))
        half_ext = env.comp_l / 2.0 + pad

    # Build the scoop by clipping the rounded compartment prism with a planar
    # bounding wedge and subtracting the exact tangent fillet cylinder. This
    # avoids OCCT boolean failures on coplanar knife-edge cylinder intersections.
    with BuildPart() as comp_scoop:
        with BuildSketch(Plane.XY.offset(env.floor_z)):
            with Locations([(ccx, ccy)]):
                RectangleRounded(env.comp_w, env.comp_l, env.r_inner)
        extrude(amount=scoop_h)

        with BuildSketch(prof_plane):
            Polygon(
                (wall_corner - s * pad, env.floor_z - pad),
                (c_arc, env.floor_z - pad),
                (c_arc, z_top + pad),
                (wall_top - s * pad, z_top + pad),
                align=None,
            )
        extrude(amount=half_ext, both=True, mode=Mode.INTERSECT)

        with BuildSketch(prof_plane):
            with Locations([(c_arc, cz_arc)]):
                Circle(sr)
        extrude(amount=half_ext, both=True, mode=Mode.SUBTRACT)

        if env.has_overhang and env.z_trans > env.floor_z:
            insert(inner_env_part, mode=Mode.INTERSECT)

    return comp_scoop.part


def create_compartment_scoops(params: GridfinityBinParams) -> Optional[Part]:
    """
    Generates ergonomic compartment finger scoops in one of two styles:
      - `scoop.style == "bowl"`: 360° all-around floor fillet of radius `scoop.bowl_radius`.
      - `scoop.style == "directional"`: Independent circular tangent finger-scoop ramps on any
        combination of front (-Y), back (+Y), left (-X), and right (+X) (0.0 to disable).

    Automatically adapts to both vertical walls (90° corner) and angled overhang walls,
    clipping strictly to the tapered interior cavity so a scoop never protrudes outside.

    Compartments are not all alike: one on the outside of the grid is clipped by the cavity
    wall, so its scoop differs from an interior one even when the two measure the same. There
    are only ever a handful of such classes though, and without an overhang the bin is
    symmetric, so a low edge and a high edge give the same solid. Each class is therefore
    built once and placed by transform, which keeps the boolean count flat as the divider
    counts grow instead of multiplying by compartment. An overhang tapers each outer wall by
    its own amount, so nothing is shared there and every compartment is built in full.
    """
    if not params.scoop.enabled:
        return None

    env = _compute_envelope(params)
    cavity_h = env.body_h - env.floor_z
    if cavity_h <= 1.0:
        return None

    t_div = params.dividers.thickness
    inner_env_part = _create_tapered_inner_envelope(env)
    centres = _compartment_centres(env, t_div)
    scoop_solids: list[Part] = []

    def _reuse_key(icx: int, icy: int) -> Optional[tuple[bool, bool]]:
        """Return the class of compartments whose scoop is this one's, moved.

        A compartment on the outside of the grid is clipped by the cavity wall, so it is a
        different solid from an interior one even when the two measure the same; the class
        records which axes it sits on the edge of. An overhang tapers each outer wall by its
        own amount, so nothing is shared there and the caller builds every compartment.
        """
        if env.has_overhang:
            return None
        return (icx in (0, env.cx_count - 1), icy in (0, env.cy_count - 1))

    def _place(proto: Part, at: tuple[float, float], ccx: float, ccy: float) -> Part:
        """Return ``proto`` moved from its own compartment centre to this one."""
        return proto.moved(Location((ccx - at[0], ccy - at[1], 0.0)))

    if params.scoop.style == "bowl":
        req_bowl_r = max(0.0, params.scoop.bowl_radius)
        if req_bowl_r <= 0.5:
            return None

        bowl_cache: dict[tuple[bool, bool], tuple[Part, tuple[float, float]]] = {}
        for icx, icy, ccx, ccy in centres:
            x_left, x_right, y_front, y_back = _compartment_floor_bounds(
                env, icx, icy, ccx, ccy
            )
            comp_fl_w = x_right - x_left
            comp_fl_l = y_back - y_front
            if min(comp_fl_w, comp_fl_l) <= 2.5:
                continue

            key = _reuse_key(icx, icy)
            cached = bowl_cache.get(key) if key is not None else None
            if cached is not None:
                scoop_solids.append(_place(cached[0], cached[1], ccx, ccy))
                continue

            part = _build_bowl_scoop(
                env, ccx, ccy, req_bowl_r, comp_fl_w, comp_fl_l, cavity_h, inner_env_part
            )
            if part is None:
                continue
            if key is not None:
                bowl_cache[key] = (part, (ccx, ccy))
            scoop_solids.append(part)

        if not scoop_solids:
            return None
        with BuildPart() as all_bowl_scoops:
            insert(scoop_solids)
        return all_bowl_scoops.part

    # Directional mode: independent front (-Y), back (+Y), left (-X), right (+X) scoops
    r_front = max(0.0, params.scoop.front_radius)
    r_back = max(0.0, params.scoop.back_radius)
    r_left = max(0.0, params.scoop.left_radius)
    r_right = max(0.0, params.scoop.right_radius)
    if r_front <= 0.0 and r_back <= 0.0 and r_left <= 0.0 and r_right <= 0.0:
        return None

    active_y_scoops: list[tuple[Literal["front", "back"], float]] = []
    if r_front > 0.0:
        active_y_scoops.append(("front", r_front))
    if r_back > 0.0:
        active_y_scoops.append(("back", r_back))

    active_x_scoops: list[tuple[Literal["left", "right"], float]] = []
    if r_left > 0.0:
        active_x_scoops.append(("left", r_left))
    if r_right > 0.0:
        active_x_scoops.append(("right", r_right))

    max_y_frac = 0.45 if len(active_y_scoops) == 2 else 0.65
    max_x_frac = 0.45 if len(active_x_scoops) == 2 else 0.65

    # One prototype per (compartment class, wall side).
    protos: dict[tuple[tuple[bool, bool], str], tuple[Part, tuple[float, float]]] = {}

    for icx, icy, ccx, ccy in centres:
        x_left, x_right, y_front, y_back = _compartment_floor_bounds(
            env, icx, icy, ccx, ccy
        )
        comp_floor_w = x_right - x_left
        comp_floor_l = y_back - y_front
        if comp_floor_w <= 2.0 or comp_floor_l <= 2.0:
            continue

        sides: list[tuple[str, Literal["y", "x"], float, float, float, float, float, float]] = []
        for wall_side, req_radius in active_y_scoops:
            if wall_side == "front":
                s = 1.0  # Interior is in +Y direction from front wall
                corner = y_front
                slope = max(0.0, y_front - (ccy - env.comp_l / 2.0))
            else:
                s = -1.0  # Interior is in -Y direction from back wall
                corner = y_back
                slope = max(0.0, (ccy + env.comp_l / 2.0) - y_back)
            sides.append((wall_side, "y", s, corner, slope, comp_floor_l, max_y_frac, req_radius))
        for wall_side, req_radius in active_x_scoops:
            if wall_side == "left":
                s = 1.0  # Interior is in +X direction from left wall
                corner = x_left
                slope = max(0.0, x_left - (ccx - env.comp_w / 2.0))
            else:
                s = -1.0  # Interior is in -X direction from right wall
                corner = x_right
                slope = max(0.0, (ccx + env.comp_w / 2.0) - x_right)
            sides.append((wall_side, "x", s, corner, slope, comp_floor_w, max_x_frac, req_radius))

        cls = _reuse_key(icx, icy)
        for wall_side, axis, s, corner, slope, span, max_frac, req_radius in sides:
            cached = protos.get((cls, wall_side)) if cls is not None else None
            if cached is not None:
                scoop_solids.append(_place(cached[0], cached[1], ccx, ccy))
                continue

            part = _build_directional_scoop(
                env, ccx, ccy, axis, s, corner, slope, span, max_frac, req_radius,
                cavity_h, inner_env_part,
            )
            if part is None:
                continue
            if cls is not None:
                protos[(cls, wall_side)] = (part, (ccx, ccy))
            scoop_solids.append(part)

    if not scoop_solids:
        return None

    with BuildPart() as all_scoops:
        insert(scoop_solids)

    return all_scoops.part


# ==============================================================================
# Component 5: Printable Label Holder (via components/gridfinity_label_holder)
# ==============================================================================
def _compartment_y_spans(
    params: GridfinityBinParams, env: _BinEnvelope
) -> list[tuple[float, float]]:
    """Return ``(y_front, y_back)`` spans for each compartment row along Y."""
    t_div = params.dividers.thickness
    y0 = env.top_cy - env.inner_l / 2.0
    spans: list[tuple[float, float]] = []
    for icy in range(env.cy_count):
        y_front = y0 + icy * (env.comp_l + t_div)
        spans.append((y_front, y_front + env.comp_l))
    return spans


def _bin_label_slot_cutouts(
    params: GridfinityBinParams, env: _BinEnvelope
) -> Optional[Part]:
    """Delegate two-tier label pocket & undercut tab slot cutouts to shared component."""
    if params.label is None:
        return None
    return create_label_slot_cutouts(
        params.label,
        grid_x=env.gx,
        z_top=env.body_h,
        compartment_y_spans=_compartment_y_spans(params, env),
        unit_size=env.pitch_xy,
        top_cx=env.top_cx,
    )


def create_label_holders(params: GridfinityBinParams) -> Optional[Part]:
    """Generate the Pred-compatible printable label holder shelf and recessed socket."""
    if params.label is None:
        return None

    env = _compute_envelope(params)
    t_div = params.dividers.thickness
    row_x_min = env.top_cx - env.inner_w / 2.0
    row_x_max = env.top_cx + env.inner_w / 2.0

    divider_x_locs: list[float] = []
    if env.cx_count > 1:
        for icx in range(1, env.cx_count):
            divider_x_locs.append(row_x_min + icx * env.comp_w + (icx - 0.5) * t_div)

    return create_gridfinity_label_holder(
        params.label,
        grid_x=env.gx,
        unit_size=env.pitch_xy,
        wall_thickness=params.core.wall_thickness,
        z_top=env.body_h,
        floor_z=env.floor_z,
        row_x_min=row_x_min,
        row_x_max=row_x_max,
        top_cx=env.top_cx,
        compartment_y_spans=_compartment_y_spans(params, env),
        divider_x_locs=divider_x_locs,
        divider_thickness=t_div,
        inner_envelope=_create_tapered_inner_envelope(env),
    )


# ==============================================================================
# Top-Level Generator: Compose All Standalone Components
# ==============================================================================
def create_gridfinity_bin(params: GridfinityBinParams) -> Part:
    """
    Build a Gridfinity storage bin with Pred-compatible label holders.

    Composes standalone feature stages:
      1. Base Feet (`create_base_feet`)
      2. Main Bin Body & Compartments (`create_bin_body`)
      3. Compartment Finger Scoops (`create_compartment_scoops`)
      4. Pred Printable Label Holders (`create_label_holders`)
      5. Continuous Top Stacking Lip (`create_stacking_lip`)
    """
    feet = create_base_feet(params)
    body = create_bin_body(params)
    scoops = create_compartment_scoops(params)
    labels = create_label_holders(params)
    lip = create_stacking_lip(params)

    parts = [p for p in (feet, body, scoops, labels, lip) if p is not None]
    solids = []
    for p in parts:
        solids.extend(p.solids())
    if len(solids) == 1:
        return Part(children=[solids[0]])
    fused = solids[0].fuse(*solids[1:])
    return fused if isinstance(fused, Part) else Part(children=[fused])


def export_filename(params: GridfinityBinParams) -> str:
    """Return standardized lowercase filename stem (without extension) for exports."""
    dims = f"{params.core.grid_x}x{params.core.grid_y}x{params.core.grid_z}u"
    if params.label is not None:
        if params.label.column is not None:
            placement_str = f"col{params.label.column}_{params.label.units}u"
        elif params.label.placement in ("left", "center", "right"):
            placement_str = f"{params.label.placement}_{params.label.units}u"
        else:
            placement_str = params.label.placement
        label_tag = f"label_{placement_str}"
    else:
        label_tag = "standard"
    base_tag = "" if params.base is not None else "_flat"
    return f"gridfinity_bin_{dims}{base_tag}_{label_tag}"


# ==============================================================================
# Model Execution & Export
# ==============================================================================
if __name__ == "__main__":
    from utils.runner import run_model

    # Instantiate default parameters directly from dataclass definitions
    params = GridfinityBinParams()
    part = create_gridfinity_bin(params)
    run_model(part, export_filename(params), stl=EXPORT_STL, step=EXPORT_STEP)
