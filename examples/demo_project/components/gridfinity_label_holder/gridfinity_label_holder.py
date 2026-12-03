"""
Pred-compatible Gridfinity printable label holder shelf & recessed snap-in socket.

Shared geometry component intended to be imported and composed into Gridfinity
models (such as `gridfinity_bin`), while also supporting standalone preview and
export via `create_gridfinity_label_holder(...)`.

Features:
- Horizontal label shelf deck with two-tier recessed pocket and undercut
  side-tab retention slots under a 0.6 mm top retention roof
- FDM-friendly default clearances (`width_margin=5.2` -> 36.8 mm/1U,
  `height=11.8`, `thickness=1.2`, `shelf_depth=14.5`, `tab_width=6.8`) so
  printable Pred labels snap in cleanly without buckling upward
- Automatic outer boundary fins and bridged interior support fins
- Flexible X placement (`center`, `left`, `right`, `per_column`, or `column`)
"""

from __future__ import annotations

import math
from dataclasses import dataclass
from pathlib import Path
from typing import Literal, Optional, Sequence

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

LABEL_ROOF_THICKNESS: float = 0.6


@default_preset(
    "Pred Printable Label (Standard Fit)",
    desc="Pred-compatible recessed label shelf with FDM-friendly clearance to prevent label buckling",
)
@dataclass
class GridfinityLabelHolderParams:
    """Pred-compatible printable label holder shelf & recessed socket."""

    shelf_full_width: bool = param(
        False,
        desc="Span shelf full compartment width instead of sizing to label",
    )
    placement: Literal["center", "left", "right", "per_column"] = param(
        "center",
        desc="Label placement along X",
    )
    units: int = param(
        1,
        desc="Label width in grid units (clamped to Grid X)",
        min=1, max=6, step=1, when={"placement": ["center", "left", "right"]},
    )
    column: Optional[int] = param(
        None,
        desc="1-indexed column start (overrides left/center/right)",
        min=1, max=8, step=1, when={"placement": ["center", "left", "right"]},
    )
    wall: Literal["back", "front"] = param(
        "back",
        desc="Compartment wall for label shelf",
    )
    width_margin: float = param(
        5.2,
        desc="Margin subtracted from unit width for pocket X span (1U = 36.8 mm)",
        unit="mm", min=4.0, max=8.0, step=0.1,
    )
    height: float = param(
        11.8,
        desc="Label plate pocket depth (Y)",
        unit="mm", min=8.0, max=20.0, step=0.1,
    )
    thickness: float = param(
        1.2,
        desc="Recessed pocket & undercut tab slot height (Z)",
        unit="mm", min=0.6, max=3.0, step=0.05,
    )
    shelf_depth: float = param(
        14.5,
        desc="Inward depth (Y) of supporting shelf overhang",
        unit="mm", min=8.0, max=25.0, step=0.1,
    )
    shelf_thickness: float = param(
        2.6,
        desc="Vertical thickness of shelf deck",
        unit="mm", min=1.6, max=6.0, step=0.1,
    )
    fin_count: Optional[int] = param(
        None,
        desc="Manual support fin count per compartment (Auto = calculated)",
        min=0, max=12, step=1,
    )
    fin_max_span: float = param(
        12.0,
        desc="Max unsupported bridge span when fin count is Auto",
        unit="mm", min=4.0, max=30.0, step=1.0, when={"fin_count": None},
    )
    fin_thickness: float = param(
        0.8,
        desc="Thickness of each support fin",
        unit="mm", min=0.4, max=2.4, step=0.1,
    )
    overhang_angle: float = param(
        35.0,
        desc="Support fin angle underneath label shelf",
        unit="°", min=25.0, max=65.0, step=1.0,
    )
    tab_width: float = param(
        6.8,
        desc="Width (Y) of side snap-in retention tab slots",
        unit="mm", min=3.0, max=12.0, step=0.1,
    )
    tab_extension: float = param(
        0.8,
        desc="Extension (X) of side retention tab notches per side",
        unit="mm", min=0.0, max=2.0, step=0.05,
    )


def compute_label_pocket_specs(
    params: GridfinityLabelHolderParams,
    *,
    grid_x: int,
    unit_size: float = 42.0,
    top_cx: float = 0.0,
) -> list[tuple[float, float, int]]:
    """Compute ``(center_x, pocket_width, units)`` for each label pocket along X."""
    gx = max(1, grid_x)
    units = max(1, min(gx, params.units))
    unit_pw = max(8.0, units * unit_size - params.width_margin)

    specs: list[tuple[float, float, int]] = []
    if params.placement == "per_column":
        pw = max(8.0, unit_size - params.width_margin)
        for ix in range(gx):
            scx = top_cx + (ix - (gx - 1) / 2.0) * unit_size
            specs.append((scx, pw, 1))
    else:
        if params.column is not None:
            start_col = max(1, min(gx - units + 1, params.column))
            col_offset = (start_col - 1) + (units - 1) / 2.0
            scx = top_cx + (col_offset - (gx - 1) / 2.0) * unit_size
        elif params.placement == "left":
            col_offset = (units - 1) / 2.0
            scx = top_cx + (col_offset - (gx - 1) / 2.0) * unit_size
        elif params.placement == "right":
            col_offset = (gx - units) + (units - 1) / 2.0
            scx = top_cx + (col_offset - (gx - 1) / 2.0) * unit_size
        else:  # "center"
            scx = top_cx
        specs.append((scx, unit_pw, units))

    return specs


def compute_label_shelf_intervals(
    params: GridfinityLabelHolderParams,
    specs: list[tuple[float, float, int]],
    *,
    row_x_min: float,
    row_x_max: float,
    unit_size: float = 42.0,
    wall_thickness: float = 1.2,
) -> list[tuple[float, float]]:
    """Compute merged X-span intervals ``[x_min, x_max]`` for the horizontal shelf deck."""
    if params.shelf_full_width:
        return [(row_x_min, row_x_max)]

    raw_intervals: list[tuple[float, float]] = []
    for scx, pw, u in specs:
        deck_w = u * unit_size - 2.0 * wall_thickness
        deck_w = max(pw + 2.0 * params.tab_extension + 1.0, deck_w)
        x0 = max(row_x_min, scx - deck_w / 2.0)
        x1 = min(row_x_max, scx + deck_w / 2.0)
        raw_intervals.append((x0, x1))

    raw_intervals.sort()
    merged: list[tuple[float, float]] = []
    for x0, x1 in raw_intervals:
        if not merged:
            merged.append((x0, x1))
        else:
            prev_x0, prev_x1 = merged[-1]
            if x0 <= prev_x1 + 1.0:
                merged[-1] = (prev_x0, max(prev_x1, x1))
            else:
                merged.append((x0, x1))

    return merged


def create_label_slot_cutouts(
    params: GridfinityLabelHolderParams,
    *,
    grid_x: int,
    z_top: float,
    compartment_y_spans: Sequence[tuple[float, float]],
    unit_size: float = 42.0,
    top_cx: float = 0.0,
) -> Optional[Part]:
    """Build the two-tier negative cutout solid for label pockets and undercut side-tab slots.

    - Main label window (``sw x lh``): open through ``z_top`` down to
      ``z_top - (LABEL_ROOF_THICKNESS + params.thickness)``.
    - Undercut side tab slots (``(sw + 2 * tab_extension) x tab_w``): cut horizontally
      from the pocket floor up to ``z_top - LABEL_ROOF_THICKNESS``, leaving a 0.6 mm
      overhanging retention roof flush with ``z_top``.
    """
    if params.thickness <= 0:
        return None

    roof_t = LABEL_ROOF_THICKNESS
    slot_h = params.thickness
    total_recess = roof_t + slot_h
    tab_ext = params.tab_extension

    specs = compute_label_pocket_specs(
        params,
        grid_x=grid_x,
        unit_size=unit_size,
        top_cx=top_cx,
    )
    pocket_x_specs = [(scx, pw) for scx, pw, _ in specs]

    row_pockets: list[tuple[float, float, float]] = []
    for y_front, y_back in compartment_y_spans:
        comp_l = y_back - y_front
        shelf_d = min(params.shelf_depth, comp_l * 0.75)
        if shelf_d <= 4.0:
            continue
        lh = min(params.height, shelf_d - 1.5)
        tab_w = min(params.tab_width, lh - 1.0)
        y_pc = (y_back - shelf_d / 2.0) if params.wall == "back" else (y_front + shelf_d / 2.0)
        row_pockets.append((y_pc, lh, tab_w))

    if not row_pockets:
        return None

    with BuildPart() as cutout_builder:
        # Tier 1: Main label window open through top surface (z_top down to z_top - total_recess)
        with BuildSketch(Plane.XY.offset(z_top)):
            for y_pc, lh, _ in row_pockets:
                r_win = min(1.0, lh / 4.0)
                for scx, sw in pocket_x_specs:
                    with Locations([(scx, y_pc)]):
                        RectangleRounded(sw, lh, r_win)
        extrude(amount=-total_recess)

        # Tier 2: Undercut side snap-tab slots beneath the 0.6 mm retention roof
        if tab_ext > 0:
            tab_rows = [(y_pc, tab_w) for y_pc, _, tab_w in row_pockets if tab_w > 0]
            if tab_rows:
                with BuildSketch(Plane.XY.offset(z_top - roof_t)):
                    for y_pc, tab_w in tab_rows:
                        r_tab = min(0.25, tab_w / 8.0)
                        for scx, sw in pocket_x_specs:
                            with Locations([(scx, y_pc)]):
                                RectangleRounded(sw + 2.0 * tab_ext, tab_w, r_tab)
                extrude(amount=-slot_h)

    return cutout_builder.part


def create_gridfinity_label_holder(
    params: GridfinityLabelHolderParams,
    *,
    grid_x: Optional[int] = None,
    unit_size: float = 42.0,
    wall_thickness: float = 1.2,
    z_top: Optional[float] = None,
    floor_z: Optional[float] = None,
    row_x_min: Optional[float] = None,
    row_x_max: Optional[float] = None,
    top_cx: float = 0.0,
    compartment_y_spans: Optional[Sequence[tuple[float, float]]] = None,
    divider_x_locs: Sequence[float] = (),
    divider_thickness: float = 1.2,
    inner_envelope: Optional[Part | Solid] = None,
) -> Optional[Part | Compound]:
    """Generate the Pred-compatible label holder shelf, support fins, and recessed socket.

    - Standalone (``compartment_y_spans=None``): builds a 3U-wide translucent
      reference bin frame alongside the label holder so placement (`left`,
      `center`, `right`, `per_column`), `wall` (`back`/`front`), and
      `shelf_full_width` are clearly visible as distinct parts.
    - Embedded (``compartment_y_spans`` provided): builds the shelf decks, wall-support
      ledges, and support fins clipped to ``inner_envelope``, with the two-tier label
      slot cutouts subtracted.
    """
    standalone = compartment_y_spans is None
    if standalone:
        eff_gx = max(3, grid_x) if grid_x is not None else max(3, params.units, params.column or 1)
    else:
        eff_gx = max(1, grid_x if grid_x is not None else params.units)
    outer_w = eff_gx * unit_size - 0.5
    outer_l = unit_size - 0.5
    inner_w = outer_w - 2.0 * wall_thickness
    inner_l = outer_l - 2.0 * wall_thickness

    eff_z_top = 28.0 if z_top is None else z_top
    eff_floor_z = 6.75 if floor_z is None else floor_z
    eff_row_x_min = (top_cx - inner_w / 2.0) if row_x_min is None else row_x_min
    eff_row_x_max = (top_cx + inner_w / 2.0) if row_x_max is None else row_x_max
    eff_y_spans = (
        [(-inner_l / 2.0, inner_l / 2.0)]
        if standalone
        else list(compartment_y_spans)
    )

    roof_t = LABEL_ROOF_THICKNESS
    recess_total = params.thickness + roof_t
    deck_t = max(recess_total + 0.8, params.shelf_thickness)
    angle_rad = math.radians(max(25.0, min(65.0, params.overhang_angle)))

    z_deck_bot = eff_z_top - deck_t
    ledge_h = min(0.8, max(0.0, z_deck_bot - eff_floor_z))
    fin_t = max(0.8, params.fin_thickness)
    max_span = max(2.0, params.fin_max_span)

    specs = compute_label_pocket_specs(
        params,
        grid_x=eff_gx,
        unit_size=unit_size,
        top_cx=top_cx,
    )
    intervals = compute_label_shelf_intervals(
        params,
        specs,
        row_x_min=eff_row_x_min,
        row_x_max=eff_row_x_max,
        unit_size=unit_size,
        wall_thickness=wall_thickness,
    )

    def is_adjacent_to_wall_or_divider(x_val: float) -> bool:
        if abs(x_val - eff_row_x_min) < 1.0 or abs(x_val - eff_row_x_max) < 1.0:
            return True
        for x_div in divider_x_locs:
            if abs(x_val - x_div) < (divider_thickness / 2.0 + 1.0):
                return True
        return False

    shelf_solids: list[Part] = []

    ref_part: Optional[Part] = None
    if standalone:
        frame_h = max(4.0, eff_z_top - eff_floor_z)
        with BuildPart() as ref_builder:
            with BuildSketch(Plane.XY.offset(eff_floor_z)):
                with Locations([(top_cx, 0.0)]):
                    Rectangle(outer_w, outer_l)
                    Rectangle(inner_w, inner_l, mode=Mode.SUBTRACT)
            extrude(amount=frame_h)
        ref_part = ref_builder.part

    for y_front, y_back in eff_y_spans:
        comp_l = y_back - y_front
        ccy = (y_front + y_back) / 2.0
        shelf_d = min(params.shelf_depth, comp_l * 0.75)
        if shelf_d <= 4.0:
            continue

        fin_drop_h = shelf_d * math.tan(angle_rad)
        z_fin_bot = max(eff_floor_z, z_deck_bot - fin_drop_h)
        fin_tip_h = min(0.8, max(0.0, (z_deck_bot - z_fin_bot) * 0.5))

        if params.wall == "back":
            y_wall = y_back
            y_tip = y_wall - shelf_d
            s_y = -1.0
        else:
            y_wall = y_front
            y_tip = y_wall + shelf_d
            s_y = 1.0

        for x0, x1 in intervals:
            deck_span = x1 - x0
            deck_cx = (x0 + x1) / 2.0

            # 1. Horizontal shelf deck
            with BuildPart() as comp_deck:
                with BuildSketch(Plane.YZ.offset(deck_cx)):
                    Polygon(
                        (y_wall, eff_z_top),
                        (y_tip, eff_z_top),
                        (y_tip, z_deck_bot),
                        (y_wall, z_deck_bot),
                        align=None,
                    )
                extrude(amount=deck_span / 2.0, both=True)
                if inner_envelope is not None:
                    insert(inner_envelope, mode=Mode.INTERSECT)
            if comp_deck.part is not None:
                shelf_solids.append(comp_deck.part)

            # 2. Wall-support ledges (under shelf deck at exterior walls)
            if ledge_h > 0.2:
                with BuildPart() as b_ledge:
                    with BuildSketch(Plane.YZ.offset(deck_cx)):
                        Polygon(
                            (y_wall, z_deck_bot),
                            (y_wall + s_y * ledge_h, z_deck_bot),
                            (y_wall, z_deck_bot - ledge_h),
                            align=None,
                        )
                    extrude(amount=deck_span / 2.0, both=True)
                    if inner_envelope is not None:
                        insert(inner_envelope, mode=Mode.INTERSECT)
                if b_ledge.part is not None:
                    shelf_solids.append(b_ledge.part)

                y_shelf_mid = (y_wall + y_tip) / 2.0
                ledge_plane = Plane(
                    origin=(0.0, y_shelf_mid, 0.0),
                    x_dir=(1, 0, 0),
                    z_dir=(0, -1, 0),
                )

                if abs(x0 - eff_row_x_min) < 1.0:
                    with BuildPart() as l_ledge:
                        with BuildSketch(ledge_plane):
                            Polygon(
                                (eff_row_x_min, z_deck_bot),
                                (eff_row_x_min + ledge_h, z_deck_bot),
                                (eff_row_x_min, z_deck_bot - ledge_h),
                                align=None,
                            )
                        extrude(amount=shelf_d / 2.0, both=True)
                        if inner_envelope is not None:
                            insert(inner_envelope, mode=Mode.INTERSECT)
                    if l_ledge.part is not None:
                        shelf_solids.append(l_ledge.part)

                if abs(x1 - eff_row_x_max) < 1.0:
                    with BuildPart() as r_ledge:
                        with BuildSketch(ledge_plane):
                            Polygon(
                                (eff_row_x_max, z_deck_bot),
                                (eff_row_x_max - ledge_h, z_deck_bot),
                                (eff_row_x_max, z_deck_bot - ledge_h),
                                align=None,
                            )
                        extrude(amount=shelf_d / 2.0, both=True)
                        if inner_envelope is not None:
                            insert(inner_envelope, mode=Mode.INTERSECT)
                    if r_ledge.part is not None:
                        shelf_solids.append(r_ledge.part)

            # 3. Support fins (including outer boundary fins at open edges)
            left_open = not is_adjacent_to_wall_or_divider(x0)
            right_open = not is_adjacent_to_wall_or_divider(x1)

            fin_positions: list[float] = []
            if left_open:
                fin_positions.append(x0 + fin_t / 2.0)
            if right_open:
                fin_positions.append(x1 - fin_t / 2.0)

            x_anchor_left = (x0 + fin_t / 2.0) if left_open else x0
            x_anchor_right = (x1 - fin_t / 2.0) if right_open else x1
            inner_span = x_anchor_right - x_anchor_left

            if inner_span > 2.0:
                if params.fin_count is not None:
                    n_inter = max(0, params.fin_count)
                else:
                    n_inter = max(0, math.ceil(inner_span / max_span) - 1)

                if n_inter > 0:
                    step = inner_span / (n_inter + 1)
                    for i in range(1, n_inter + 1):
                        fin_positions.append(x_anchor_left + i * step)

            for fx in fin_positions:
                with BuildPart() as fin_part:
                    with BuildSketch(Plane.YZ.offset(fx)):
                        Polygon(
                            (y_wall, z_deck_bot),
                            (y_tip, z_deck_bot),
                            (y_tip, z_deck_bot - fin_tip_h),
                            (y_wall, z_fin_bot),
                            align=None,
                        )
                    extrude(amount=fin_t / 2.0, both=True)
                    if inner_envelope is not None:
                        insert(inner_envelope, mode=Mode.INTERSECT)
                if fin_part.part is not None:
                    shelf_solids.append(fin_part.part)

    if not shelf_solids:
        return None

    with BuildPart() as label_builder:
        insert(shelf_solids)
        cutouts = create_label_slot_cutouts(
            params,
            grid_x=eff_gx,
            z_top=eff_z_top,
            compartment_y_spans=eff_y_spans,
            unit_size=unit_size,
            top_cx=top_cx,
        )
        if cutouts is not None:
            insert(cutouts, mode=Mode.SUBTRACT)

    holder_part = label_builder.part
    if standalone and ref_part is not None and holder_part is not None:
        holder_part.label = "Label Holder"
        ref_part.label = "Reference Bin Walls"
        ref_part.color = Color(0.55, 0.58, 0.64, 0.30)
        return Compound(children=[holder_part, ref_part])
    return holder_part


def export_filename(params: GridfinityLabelHolderParams) -> str:
    """Return standardized lowercase filename stem (without extension) for exports."""
    span = "per_column" if params.placement == "per_column" else f"{params.units}u"
    suffix = "_full" if params.shelf_full_width else ""
    return f"gridfinity_label_holder_{span}_{params.wall}{suffix}"


if __name__ == "__main__":
    from utils.runner import run_model

    params = GridfinityLabelHolderParams()
    part = create_gridfinity_label_holder(params)
    if part is not None:
        run_model(part, export_filename(params), stl=EXPORT_STL, step=EXPORT_STEP)
