"""Stackable Gridfinity storage bin with label holder, scoops, and dividers.

The base feet, stacking lip and label holder come from `components/`.
"""

from __future__ import annotations

import math
from dataclasses import dataclass, replace
from typing import Literal

from build123d import *
from slidercad import group, param, register_libraries

register_libraries(__file__)

from components.gridfinity_base import GRIDFINITY_FOOT_HEIGHT, GridfinityBaseParams, create as create_gridfinity_base
from components.gridfinity_label_holder import (
    GridfinityLabelHolderParams,
    LabelRoom,
    create as create_gridfinity_label_holder,
    create_label_slot_cutouts,
)
from components.gridfinity_stacking_lip import GridfinityStackingLipParams, create as create_gridfinity_stacking_lip


def _floor_step(value: float, step: float) -> float:
    """``value`` rounded down to a multiple of ``step``, kept local so this file mirrors standalone."""
    return round(math.floor(value / step + 1e-9) * step, 6)


_MAX_SCOOP_RADIUS = 25.0
_MIN_SCOOP_RADIUS = 0.5  # a smaller scoop is left out
_MIN_CHAMFER_ANGLE = 30.0
_MAX_CHAMFER_ANGLE = 65.0
_SCOOP_BITE = 0.3  # how far scoops run into the walls of a bin with an overhang
_MIN_RIM_HEIGHT = 0.5  # least straight wall above an overhang's slope


@dataclass
class CoreParams:
    """Size of the bin and its walls."""

    grid_x: int = param(2, label="Grid X (Width)", description="Bin width in Gridfinity units", min=1, max=8, step=1)
    grid_y: int = param(2, label="Grid Y (Depth)", description="Bin depth in Gridfinity units", min=1, max=8, step=1)
    grid_z: int = param(
        6,
        label="Grid Z (Height)",
        description="Bin height in Gridfinity height units, not counting the stacking lip",
        min=2,
        max=24,
        step=1,
    )
    unit_size: float = param(
        42.0, description="Width of one grid unit; change it only for a non-standard baseplate", unit="mm"
    )
    unit_z: float = param(
        7.0, label="Z Unit Pitch", description="Height of one unit; change it only for non-standard bins", unit="mm"
    )
    grid_clearance: float = param(0.5, description="Total gap left between neighboring bins", unit="mm")
    wall_thickness: float = param(
        1.2, description="Thickness of the outside walls", unit="mm", min=0.8, max=4.0, step=0.2
    )
    floor_thickness: float = param(
        2.0, description="Solid floor above the base feet", unit="mm", min=1.0, max=6.0, step=0.2
    )
    corner_radius: float = param(
        3.75,
        description="Rounds the outside vertical corners and the feet; standard Gridfinity is 3.75",
        unit="mm",
        min=1.0,
        max=8.0,
        step=0.25,
    )


@dataclass
class ScoopParams:
    """Curved floors that make small parts easy to slide out."""

    enabled: bool = param(True, description="Add scoops inside the bin")
    style: Literal["directional", "bowl"] = param(
        "directional", description="directional: a ramp at each wall you choose. bowl: a floor rounded on all sides"
    )
    bowl_radius: float = param(
        8.0,
        description="How far the floor curves up the walls",
        unit="mm",
        min=0.0,
        max=lambda p: _max_bowl_radius(p),
        step=0.5,
        when={"style": "bowl"},
    )
    front_radius: float = param(
        12.0,
        description="Size of the ramp at the front wall (0 = off)",
        unit="mm",
        min=0.0,
        max=lambda p: _max_scoop_radius(p, "front"),
        step=0.5,
        when={"style": "directional"},
    )
    back_radius: float = param(
        6.0,
        description="Size of the ramp at the back wall (0 = off)",
        unit="mm",
        min=0.0,
        max=lambda p: _max_scoop_radius(p, "back"),
        step=0.5,
        when={"style": "directional"},
    )
    left_radius: float = param(
        0.0,
        description="Size of the ramp at the left wall (0 = off)",
        unit="mm",
        min=0.0,
        max=lambda p: _max_scoop_radius(p, "left"),
        step=0.5,
        when={"style": "directional"},
    )
    right_radius: float = param(
        0.0,
        description="Size of the ramp at the right wall (0 = off)",
        unit="mm",
        min=0.0,
        max=lambda p: _max_scoop_radius(p, "right"),
        step=0.5,
        when={"style": "directional"},
    )


@dataclass
class DividersParams:
    """Walls that split the bin into compartments."""

    enabled: bool = param(False, description="Add walls inside the bin")
    x: int = param(
        1,
        label="X Dividers",
        description="Walls spaced across the width; one wall makes two columns",
        min=0,
        max=6,
        step=1,
    )
    y: int = param(
        0,
        label="Y Dividers",
        description="Walls spaced across the depth; one wall makes two rows",
        min=0,
        max=6,
        step=1,
    )
    thickness: float = param(
        1.2,
        description="Thickness of each dividing wall",
        unit="mm",
        min=0.8,
        max=3.0,
        step=0.2,
        when=lambda p: p.dividers.x + p.dividers.y > 0,
    )


@dataclass
class OverhangParams:
    """Widens the bin past its grid units, to use the gap at the edge of a drawer."""

    enabled: bool = param(False, description="Extend the bin past its grid units")
    front: float = param(
        0.0, description="How far the bin reaches past the grid at the front", unit="mm", min=0.0, max=40.0, step=0.5
    )
    back: float = param(
        0.0, description="How far the bin reaches past the grid at the back", unit="mm", min=0.0, max=40.0, step=0.5
    )
    left: float = param(
        0.0, description="How far the bin reaches past the grid on the left", unit="mm", min=0.0, max=40.0, step=0.5
    )
    right: float = param(
        0.0, description="How far the bin reaches past the grid on the right", unit="mm", min=0.0, max=40.0, step=0.5
    )
    chamfer_angle: float = param(
        45.0,
        description="Slope of the underside where the bin widens; it flattens if the bin is too short",
        unit="°",
        min=_MIN_CHAMFER_ANGLE,
        max=lambda p: max(_MIN_CHAMFER_ANGLE, min(_MAX_CHAMFER_ANGLE, _floor_step(_steepest_chamfer(p), 1.0))),
        step=1.0,
        when=lambda p: _largest_overhang(p) > 0.0 and _steepest_chamfer(p) > _MIN_CHAMFER_ANGLE,
    )


@dataclass
class GridfinityBinParams:
    """Parameters for the Gridfinity bin."""

    core: CoreParams = group(CoreParams)
    # The base's own grid size is hidden: the bin's Grid X and Grid Y size the feet.
    base: GridfinityBaseParams | None = group(GridfinityBaseParams, label="Base Feet", hide=("grid_x", "grid_y"))
    stacking_lip: GridfinityStackingLipParams | None = group(GridfinityStackingLipParams, label="Stacking Lip")
    label: GridfinityLabelHolderParams | None = group(GridfinityLabelHolderParams, label="Label Holder")
    scoop: ScoopParams = group(ScoopParams)
    dividers: DividersParams = group(DividersParams)
    overhang: OverhangParams = group(OverhangParams)

    def __post_init__(self) -> None:
        # A linked component's limits see only its own params, so tell the label holder about the bin.
        if self.label is not None:
            self.label = replace(self.label, _room=_label_room(self, _compute_envelope(self)))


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


def _largest_overhang(params: GridfinityBinParams) -> float:
    ov = params.overhang
    return max(0.0, ov.front, ov.back, ov.left, ov.right) if ov.enabled else 0.0


def _foot_height(params: GridfinityBinParams) -> float:
    return GRIDFINITY_FOOT_HEIGHT if params.base is not None else 0.0


def _steepest_chamfer(params: GridfinityBinParams) -> float:
    """The slope under the largest overhang that takes up the whole height of the bin."""
    rise = params.core.grid_z * params.core.unit_z - _MIN_RIM_HEIGHT - _foot_height(params)
    return math.degrees(math.atan2(rise, _largest_overhang(params)))


def _compute_envelope(params: GridfinityBinParams) -> _BinEnvelope:
    """Work out the dimensions that the build stages share."""
    c = params.core
    ov = params.overhang
    div = params.dividers

    gx = max(1, c.grid_x)
    gy = max(1, c.grid_y)
    gz = max(1, c.grid_z)
    pitch_xy = c.unit_size
    pitch_z = c.unit_z
    clr = c.grid_clearance

    foot_h = _foot_height(params)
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
    max_ov = _largest_overhang(params)
    has_overhang = max_ov > 0.0

    if has_overhang:
        angle_rad = math.radians(max(15.0, min(75.0, ov.chamfer_angle)))
        chamfer_rise = max_ov * math.tan(angle_rad)
        z_trans = min(body_h - _MIN_RIM_HEIGHT, foot_h + chamfer_rise)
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


# A rounded rectangle: center x, center y, width, length, corner radius.
_Outline = tuple[float, float, float, float, float]


def _tapered_block(bottom: _Outline, top: _Outline, z_bottom: float, z_top: float) -> Part:
    """Loft straight from ``bottom`` to ``top``.

    At a few corner radii OCCT returns a loft that is broken but passes as valid, and cutting or
    joining it then fills or empties the bin. Its volume gives it away, and a corner a hair rounder
    gets past the radius that fails.
    """

    def area(outline: _Outline) -> float:
        _, _, w, l, r = outline
        return w * l - (4.0 - math.pi) * r * r

    middle = tuple((a + b) / 2.0 for a, b in zip(bottom, top, strict=True))
    volume = (z_top - z_bottom) / 6.0 * (area(bottom) + 4.0 * area(middle) + area(top))
    for extra_radius in (0.0, 0.01, 0.02, 0.05):
        with BuildPart() as block:
            for (cx, cy, w, l, r), z in ((bottom, z_bottom), (top, z_top)):
                with BuildSketch(Plane.XY.offset(z)):
                    with Locations([(cx, cy)]):
                        RectangleRounded(w, l, r + extra_radius)
            loft(ruled=True)
        if abs(block.part.volume - volume) < 1e-3 * volume:
            return block.part
    raise ValueError("The slope under the overhang cannot be built. Change the Corner Radius a little.")


def _create_tapered_inner_envelope(env: _BinEnvelope) -> Part:
    """Build the solid that becomes the bin's whole interior.

    It tapers in along any overhang, so sloped walls keep their full thickness.
    """
    r_fl = max(0.5, min(env.r_inner, min(env.floor_inner_w, env.floor_inner_l) / 2.0 - 0.1))

    with BuildPart() as cav_builder:
        if env.has_overhang and env.z_trans > env.floor_z:
            floor = (env.floor_inner_cx, env.floor_inner_cy, env.floor_inner_w, env.floor_inner_l, r_fl)
            top = (env.top_cx, env.top_cy, env.inner_w, env.inner_l, env.r_inner)
            insert(_tapered_block(floor, top, env.floor_z, env.z_trans))

            if env.body_h > env.z_trans:
                with BuildSketch(Plane.XY.offset(env.z_trans)):
                    with Locations([(env.top_cx, env.top_cy)]):
                        RectangleRounded(env.inner_w, env.inner_l, env.r_inner)
                extrude(amount=env.body_h - env.z_trans)
        else:
            with BuildSketch(Plane.XY.offset(env.floor_z)):
                with Locations([(env.top_cx, env.top_cy)]):
                    RectangleRounded(env.inner_w, env.inner_l, env.r_inner)
            extrude(amount=env.body_h - env.floor_z)

    return cav_builder.part


# ==============================================================================
# Component 1: Standard Gridfinity Base Feet (via components/gridfinity_base)
# ==============================================================================
def create_base_feet(params: GridfinityBinParams) -> Part | None:
    """Build the base feet, with any magnet pockets and screw holes."""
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
    """Build the walls and floor above the feet, with any overhangs and compartments."""
    env = _compute_envelope(params)

    with BuildPart() as body_builder:
        # 1. Outer solid body (from foot_h up to body_h)
        if not env.has_overhang:
            with BuildSketch(Plane.XY.offset(env.foot_h)):
                RectangleRounded(env.base_w, env.base_l, env.r_corner)
            extrude(amount=env.body_h - env.foot_h)
        else:
            base = (0.0, 0.0, env.base_w, env.base_l, env.r_corner)
            top = (env.top_cx, env.top_cy, env.top_w, env.top_l, env.r_corner)
            insert(_tapered_block(base, top, env.foot_h, env.z_trans))

            if env.body_h > env.z_trans:
                with BuildSketch(Plane.XY.offset(env.z_trans)):
                    with Locations([(env.top_cx, env.top_cy)]):
                        RectangleRounded(env.top_w, env.top_l, env.r_corner)
                extrude(amount=env.body_h - env.z_trans)

        # 2. Subtract the compartments, whose floors a bowl scoop has already rounded
        for cavity in _compartment_cavities(params, env):
            insert(cavity, mode=Mode.SUBTRACT)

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
def create_stacking_lip(params: GridfinityBinParams) -> Part | None:
    """Build the stacking lip around the top of the bin."""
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
def _compartment_centres(env: _BinEnvelope, t_div: float) -> list[tuple[int, int, float, float]]:
    """Return ``(icx, icy, ccx, ccy)`` for every compartment in the grid."""
    out: list[tuple[int, int, float, float]] = []
    for icx in range(env.cx_count):
        for icy in range(env.cy_count):
            ccx = env.top_cx - env.inner_w / 2.0 + env.comp_w / 2.0 + icx * (env.comp_w + t_div)
            ccy = env.top_cy - env.inner_l / 2.0 + env.comp_l / 2.0 + icy * (env.comp_l + t_div)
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


def _bowl_radius_cap(env: _BinEnvelope) -> float:
    """The largest bowl radius a compartment with upright walls has room for, or 0 when it has none."""
    size = min(env.comp_w, env.comp_l)
    return min(size * 0.42, (env.body_h - env.floor_z) * 0.75) if size > 2.5 else 0.0


def _max_bowl_radius(params: GridfinityBinParams) -> float:
    """The bowl radius from which no compartment's floor changes any more."""
    env = _compute_envelope(params)
    if env.has_overhang:
        ramps = replace(params, scoop=_overhang_scoops(params.scoop))
        return max(_max_scoop_radius(ramps, wall) for wall in _OPPOSITE)
    return max(0.0, min(_MAX_SCOOP_RADIUS, _floor_step(_bowl_radius_cap(env), 0.5)))


def _overhang_scoops(scoop: ScoopParams) -> ScoopParams:
    """Return the scoops to build in a bin with an overhang, where a bowl is a ramp against each wall.

    A fillet beside a sloped wall cannot get much larger than the corner radius. Ramps of the same
    size meet at the corners in a way that OCCT cannot always cut, so the sides are a hair larger.
    """
    if scoop.style == "directional":
        return scoop
    # Never 0, so that the slider's limit counts all four.
    radius = max(scoop.bowl_radius, 1e-6)
    side = radius + 0.01
    return replace(
        scoop, style="directional", front_radius=radius, back_radius=radius, left_radius=side, right_radius=side
    )


def _compartment_cavities(params: GridfinityBinParams, env: _BinEnvelope) -> list[Part]:
    """Return the empty space of every compartment.

    It leaves out what a bowl fills, and with an overhang every scoop: OCCT often fails to join a scoop
    to a sloped wall it lies exactly on, or to the next scoop, but it cuts one that runs into the wall.
    """
    cavity_h = env.body_h - env.floor_z
    if cavity_h <= 0.0:
        return []
    inner_env_part = _create_tapered_inner_envelope(env)
    centres = _compartment_centres(env, params.dividers.thickness)
    has_bowl = params.scoop.enabled and params.scoop.style == "bowl" and not env.has_overhang
    ramps = _overhang_scoops(params.scoop) if env.has_overhang and params.scoop.enabled else None
    clip = _grow_cavity(env, _SCOOP_BITE)
    clip_part = _create_tapered_inner_envelope(clip) if ramps is not None else None

    def cavity_at(icx: int, icy: int, ccx: float, ccy: float) -> Part:
        if len(centres) == 1:
            cavity = inner_env_part
        else:
            with BuildPart() as prism:
                with BuildSketch(Plane.XY.offset(env.floor_z)):
                    with Locations([(ccx, ccy)]):
                        RectangleRounded(env.comp_w, env.comp_l, env.r_inner)
                extrude(amount=cavity_h)
                if env.has_overhang:
                    insert(inner_env_part, mode=Mode.INTERSECT)
            cavity = prism.part
        if ramps is not None:
            with BuildPart() as ramped:
                insert(cavity)
                for wall, side in _scoop_sides(env, icx, icy, ccx, ccy).items():
                    ramp = _build_directional_scoop(clip, ccx, ccy, ramps, wall, side, clip_part)
                    if ramp is not None:
                        insert(ramp, mode=Mode.SUBTRACT)
            return ramped.part
        radius = min(params.scoop.bowl_radius, _bowl_radius_cap(env)) if has_bowl else 0.0
        if radius < _MIN_SCOOP_RADIUS:
            return cavity
        with BuildPart() as bowl:
            insert(cavity)
            fillet(bowl.faces().sort_by(Axis.Z)[0].edges(), radius=radius)
        return bowl.part

    if env.has_overhang:  # which tapers each outer wall by its own amount
        return [cavity_at(*centre) for centre in centres]
    first = cavity_at(*centres[0])
    _, _, x0, y0 = centres[0]
    return [first.moved(Location((ccx - x0, ccy - y0, 0.0))) for _, _, ccx, ccy in centres]


@dataclass(frozen=True)
class _ScoopSide:
    """One wall of a compartment, as a scoop against it sees it."""

    axis: Literal["y", "x"]
    s: float  # +1 when the inside of the compartment is toward + on the axis
    corner: float  # where the wall meets the floor
    slope: float  # how far the wall leans out by the top
    span: float  # floor from this wall to the opposite one


_OPPOSITE = {"front": "back", "back": "front", "left": "right", "right": "left"}


def _scoop_sides(env: _BinEnvelope, icx: int, icy: int, ccx: float, ccy: float) -> dict[str, _ScoopSide]:
    """Return the four walls of a compartment, or none when its floor is too small for a scoop."""
    x_left, x_right, y_front, y_back = _compartment_floor_bounds(env, icx, icy, ccx, ccy)
    w, l = x_right - x_left, y_back - y_front
    if w <= 2.0 or l <= 2.0:
        return {}
    return {
        "front": _ScoopSide("y", 1.0, y_front, max(0.0, y_front - (ccy - env.comp_l / 2.0)), l),
        "back": _ScoopSide("y", -1.0, y_back, max(0.0, (ccy + env.comp_l / 2.0) - y_back), l),
        "left": _ScoopSide("x", 1.0, x_left, max(0.0, x_left - (ccx - env.comp_w / 2.0)), w),
        "right": _ScoopSide("x", -1.0, x_right, max(0.0, (ccx + env.comp_w / 2.0) - x_right), w),
    }


def _scoop_radius_cap(env: _BinEnvelope, scoop: ScoopParams, wall: str, side: _ScoopSide) -> tuple[float, float]:
    """Return the largest radius that fits against ``side``, and the angle between its wall and the floor."""
    if side.slope > 1e-4 and env.z_trans > env.floor_z:
        rise = env.z_trans - env.floor_z
        alpha = math.atan2(rise, side.slope)
        wall_length = math.hypot(side.slope, rise)
    else:
        alpha = math.pi / 2.0
        wall_length = env.body_h - env.floor_z - 1.0
    # Two scoops that face each other share the floor.
    share = 0.45 if getattr(scoop, f"{_OPPOSITE[wall]}_radius") > 0.0 else 0.65
    return min(side.span * share, wall_length * 0.95) / math.tan(alpha / 2.0), alpha


def _max_scoop_radius(params: GridfinityBinParams, wall: str) -> float:
    """The radius from which the scoop at ``wall`` grows in no compartment any more."""
    env = _compute_envelope(params)
    caps = [0.0]
    for centre in _compartment_centres(env, params.dividers.thickness):
        side = _scoop_sides(env, *centre).get(wall)
        if side is not None:
            caps.append(_scoop_radius_cap(env, params.scoop, wall, side)[0])
    return min(_MAX_SCOOP_RADIUS, _floor_step(max(caps), 0.5))


def _grow_cavity(env: _BinEnvelope, by: float) -> _BinEnvelope:
    """Return ``env`` with the cavity and its compartments larger by ``by`` on every side."""
    return replace(
        env,
        inner_w=env.inner_w + 2.0 * by,
        inner_l=env.inner_l + 2.0 * by,
        floor_inner_w=env.floor_inner_w + 2.0 * by,
        floor_inner_l=env.floor_inner_l + 2.0 * by,
        comp_w=env.comp_w + 2.0 * by,
        comp_l=env.comp_l + 2.0 * by,
        r_inner=env.r_inner + by,
    )


def _build_directional_scoop(
    env: _BinEnvelope,
    ccx: float,
    ccy: float,
    scoop: ScoopParams,
    wall: str,
    side: _ScoopSide,
    clip_part: Part | None = None,
) -> Part | None:
    """Return the fill that ramps one compartment wall down to its floor."""
    cap, alpha = _scoop_radius_cap(env, scoop, wall, side)
    sr = min(getattr(scoop, f"{wall}_radius"), cap)
    if sr < _MIN_SCOOP_RADIUS:
        return None

    axis, s, wall_corner = side.axis, side.s, side.corner
    tan_half = math.tan(alpha / 2.0)

    # Avoid exact equal-radius Steinmetz singularity where the horizontal
    # scoop cylinder meets the vertical compartment corner cylinder (r_inner).
    l_tan = sr * tan_half
    if abs(sr - env.r_inner) < 1e-3 or abs(l_tan - env.r_inner) < 1e-3:
        sr -= 1e-3
        l_tan = sr * tan_half

    scoop_h = l_tan * math.sin(alpha)
    if scoop_h <= 1e-3:
        return None

    c_arc = wall_corner + s * l_tan
    cz_arc = env.floor_z + sr
    wall_top = wall_corner - s * l_tan * math.cos(alpha)
    z_top = env.floor_z + scoop_h
    pad = 1.0
    # A curve that only touches a sloped wall is easily missed by OCCT, so there it just crosses it.
    shift = 0.0 if clip_part is None else 0.01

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
            with Locations([(c_arc - s * shift, cz_arc - shift)]):
                Circle(sr)
        extrude(amount=half_ext, both=True, mode=Mode.SUBTRACT)

        if clip_part is not None:
            insert(clip_part, mode=Mode.INTERSECT)

    return comp_scoop.part


def create_compartment_scoops(params: GridfinityBinParams) -> Part | None:
    """Build the finger scoops at the walls of every compartment.

    A bowl, and every scoop in a bin with an overhang, is left out of the cavity instead. Otherwise
    all compartments are the same, so their scoops are built once and moved into place.
    """
    env = _compute_envelope(params)
    if not params.scoop.enabled or params.scoop.style != "directional" or env.has_overhang:
        return None
    if env.body_h - env.floor_z <= 1.0:
        return None

    centres = _compartment_centres(env, params.dividers.thickness)
    icx, icy, x0, y0 = centres[0]
    sides = _scoop_sides(env, icx, icy, x0, y0).items()
    built = [_build_directional_scoop(env, x0, y0, params.scoop, wall, side) for wall, side in sides]
    scoops = [scoop for scoop in built if scoop is not None]
    if not scoops:
        return None

    with BuildPart() as all_scoops:
        insert([scoop.moved(Location((ccx - x0, ccy - y0, 0.0))) for _, _, ccx, ccy in centres for scoop in scoops])
    return all_scoops.part


# ==============================================================================
# Component 5: Printable Label Holder (via components/gridfinity_label_holder)
# ==============================================================================
def _compartment_y_spans(params: GridfinityBinParams, env: _BinEnvelope) -> list[tuple[float, float]]:
    """Return ``(y_front, y_back)`` spans for each compartment row along Y."""
    t_div = params.dividers.thickness
    y0 = env.top_cy - env.inner_l / 2.0
    spans: list[tuple[float, float]] = []
    for icy in range(env.cy_count):
        y_front = y0 + icy * (env.comp_l + t_div)
        spans.append((y_front, y_front + env.comp_l))
    return spans


def _label_room(params: GridfinityBinParams, env: _BinEnvelope) -> LabelRoom:
    """Describe the inside of the bin to the label holder."""
    t_div = params.dividers.thickness
    row_x_min = env.top_cx - env.inner_w / 2.0
    return LabelRoom(
        grid_x=env.gx,
        unit_size=env.pitch_xy,
        wall_thickness=params.core.wall_thickness,
        z_top=env.body_h,
        floor_z=env.floor_z,
        row_x_min=row_x_min,
        row_x_max=env.top_cx + env.inner_w / 2.0,
        top_cx=env.top_cx,
        compartment_y_spans=_compartment_y_spans(params, env),
        divider_x_locs=[row_x_min + i * env.comp_w + (i - 0.5) * t_div for i in range(1, env.cx_count)],
        divider_thickness=t_div,
    )


def _bin_label_slot_cutouts(params: GridfinityBinParams, env: _BinEnvelope) -> Part | None:
    """Build the label slot cutouts, from the shared label holder component."""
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


def create_label_holders(params: GridfinityBinParams) -> Part | None:
    """Build the label shelf and cut its label slots."""
    if params.label is None:
        return None

    env = _compute_envelope(params)
    return create_gridfinity_label_holder(
        params.label, **vars(_label_room(params, env)), inner_envelope=_create_tapered_inner_envelope(env)
    )


# ==============================================================================
# Top-Level Generator: Compose All Standalone Components
# ==============================================================================
def create(params: GridfinityBinParams) -> Part:
    """Build the Gridfinity bin."""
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
    from slidercad import main

    main()
