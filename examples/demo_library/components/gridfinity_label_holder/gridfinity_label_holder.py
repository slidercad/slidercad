"""Shelf with a snap-in slot for printed Gridfinity labels.

The slot fits labels made to Pred's design.
"""

from __future__ import annotations

import math
from collections.abc import Sequence
from dataclasses import dataclass, field
from typing import Literal

from build123d import *
from slidercad import param

# ==============================================================================
# SliderCAD Discovery
# ==============================================================================
__role__ = "component"


def _floor_step(value: float, step: float) -> float:
    """``value`` rounded down to a multiple of ``step``, kept local so this file mirrors standalone."""
    return round(math.floor(value / step + 1e-9) * step, 6)


LABEL_ROOF_THICKNESS: float = 0.6

# Least material left around the slot, and the smallest slot and fin that work.
_MIN_DECK_FLOOR: float = 0.8
_MIN_OUTER_WALL: float = 0.8
_SLOT_MARGIN: float = 1.5
_MIN_SLOT_HEIGHT: float = 8.0
_MIN_SHELF_DEPTH: float = _MIN_SLOT_HEIGHT + _SLOT_MARGIN
_MIN_TAB_WIDTH: float = 3.0
_MIN_FIN_THICKNESS: float = 0.8
_MIN_OVERHANG_ANGLE: float = 25.0
_MAX_OVERHANG_ANGLE: float = 65.0
_GRID_CLEARANCE: float = 0.5

# The bin the holder is drawn in when it is opened on its own.
EXAMPLE_UNIT_SIZE: float = 42.0
EXAMPLE_WALL_THICKNESS: float = 1.2
EXAMPLE_TOP_Z: float = 28.0
EXAMPLE_FLOOR_Z: float = 6.75


@dataclass(frozen=True)
class LabelRoom:
    """The inside of the bin that a holder has to fit, with the names that ``create`` takes."""

    grid_x: int
    unit_size: float
    wall_thickness: float
    z_top: float
    floor_z: float
    row_x_min: float
    row_x_max: float
    top_cx: float
    compartment_y_spans: Sequence[tuple[float, float]]
    divider_x_locs: Sequence[float] = ()
    divider_thickness: float = 1.2


@dataclass
class GridfinityLabelHolderParams:
    """Shelf with a slot for snap-in printed labels."""

    shelf_full_width: bool = param(
        False, description="Run the shelf across the whole compartment instead of only under the label"
    )
    placement: Literal["center", "left", "right", "per_column"] = param(
        "center", description="Where the label sits across the bin; per_column puts a 1U label in every grid column"
    )
    units: int = param(
        1,
        description="Label width in grid units, up to the width of the bin",
        min=1,
        max=lambda p: 6 if p._room is None else min(6, p._room.grid_x),
        step=1,
        when=lambda p: p.placement != "per_column" and (p._room is None or p._room.grid_x > 1),
    )
    column: int | None = param(
        None,
        description="Grid column the label starts in, counted from the left (Auto = use Placement)",
        min=1,
        max=lambda p: 8 if p._room is None else max(1, p._room.grid_x - p.units + 1),
        step=1,
        when=lambda p: p.placement != "per_column" and (p._room is None or p._room.grid_x > p.units),
    )
    wall: Literal["back", "front"] = param("back", description="Which wall the shelf is on")
    width_margin: float = param(
        5.2,
        description="Taken off the label's grid width to size the slot; lower it for a wider slot",
        unit="mm",
        min=4.0,
        max=8.0,
        step=0.1,
    )
    height: float = param(
        11.8,
        description="Size of the slot from front to back; raise it if labels fit too tightly",
        unit="mm",
        min=_MIN_SLOT_HEIGHT,
        max=lambda p: max(_MIN_SLOT_HEIGHT, min(20.0, _floor_step(_slot_height_room(p), 0.1))),
        step=0.1,
        when=lambda p: _slot_height_room(p) > _MIN_SLOT_HEIGHT,
    )
    thickness: float = param(
        1.2,
        description="Height of the slot the label snaps into; raise it if labels buckle",
        unit="mm",
        min=0.6,
        max=3.0,
        step=0.05,
    )
    shelf_depth: float = param(
        14.5,
        description="How far the shelf reaches out from the wall",
        unit="mm",
        min=_MIN_SHELF_DEPTH,
        max=lambda p: max(_MIN_SHELF_DEPTH, min(25.0, _floor_step(_max_shelf_depth(_row_depth(p)), 0.1))),
        step=0.1,
        when=lambda p: _max_shelf_depth(_row_depth(p)) > _MIN_SHELF_DEPTH,
    )
    shelf_thickness: float = param(
        2.6,
        description="How thick the shelf is, including the slot cut into it",
        unit="mm",
        min=lambda p: _min_shelf_thickness(p),
        max=lambda p: max(_min_shelf_thickness(p), min(6.0, _floor_step(_headroom(p), 0.1))),
        step=0.1,
    )
    fin_count: int | None = param(
        None,
        description="Support fins under the shelf in each compartment (Auto = enough for Fin Max Span)",
        min=0,
        max=12,
        step=1,
    )
    fin_max_span: float = param(
        12.0,
        description="Widest gap between fins; lower it if the shelf sags while printing",
        unit="mm",
        min=4.0,
        max=lambda p: max(4.0, min(30.0, float(math.ceil(_longest_fin_gap(p) - 1e-6)))),
        step=1.0,
        when=lambda p: p.fin_count is None and _longest_fin_gap(p) > 4.0,
    )
    fin_thickness: float = param(
        0.8,
        description="How thick each support fin is",
        unit="mm",
        min=_MIN_FIN_THICKNESS,
        max=2.4,
        step=0.1,
        when=lambda p: _has_fins(p),
    )
    overhang_angle: float = param(
        35.0,
        description="Slope of the support fins under the shelf",
        unit="°",
        min=_MIN_OVERHANG_ANGLE,
        max=lambda p: max(_MIN_OVERHANG_ANGLE, min(_MAX_OVERHANG_ANGLE, _floor_step(_floor_angle(p), 1.0))),
        step=1.0,
        when=lambda p: _has_fins(p) and _floor_angle(p) > _MIN_OVERHANG_ANGLE,
    )
    tab_width: float = param(
        6.8,
        description="Size, front to back, of the slots that hold the label's side tabs",
        unit="mm",
        min=_MIN_TAB_WIDTH,
        max=lambda p: max(_MIN_TAB_WIDTH, min(12.0, _floor_step(_max_tab_width(_slot_height(p, _row_depth(p))), 0.1))),
        step=0.1,
        when=lambda p: p.tab_extension > 0.0 and _max_tab_width(_slot_height(p, _row_depth(p))) > _MIN_TAB_WIDTH,
    )
    tab_extension: float = param(
        0.8,
        description="How far the tab slots reach past each side of the label",
        unit="mm",
        min=0.0,
        max=lambda p: min(2.0, _floor_step(_max_tab_extension(p, _room(p).grid_x, _room(p).unit_size), 0.05)),
        step=0.05,
    )
    # The bin the holder is built into, set by the bin's own params so that the limits above can
    # follow it. None stands for the example bin. ``create`` takes the same values as arguments.
    _room: LabelRoom | None = field(default=None, repr=False, compare=False)


# ==============================================================================
# Sizes shared by the geometry and the slider limits
# ==============================================================================
def _example_grid_x(params: GridfinityLabelHolderParams) -> int:
    """Columns in the 3U-or-wider bin the holder is drawn in when it is opened on its own."""
    return max(3, (params.column or 1) + params.units - 1)


def _example_room(grid_x: int, unit_size: float, wall_thickness: float) -> LabelRoom:
    """The inside of a bin one unit deep, with no dividers."""
    inner_w = grid_x * unit_size - _GRID_CLEARANCE - 2.0 * wall_thickness
    inner_l = unit_size - _GRID_CLEARANCE - 2.0 * wall_thickness
    return LabelRoom(
        grid_x=grid_x,
        unit_size=unit_size,
        wall_thickness=wall_thickness,
        z_top=EXAMPLE_TOP_Z,
        floor_z=EXAMPLE_FLOOR_Z,
        row_x_min=-inner_w / 2.0,
        row_x_max=inner_w / 2.0,
        top_cx=0.0,
        compartment_y_spans=((-inner_l / 2.0, inner_l / 2.0),),
    )


def _room(params: GridfinityLabelHolderParams) -> LabelRoom:
    """The bin that the slider limits are worked out for."""
    return params._room or _example_room(_example_grid_x(params), EXAMPLE_UNIT_SIZE, EXAMPLE_WALL_THICKNESS)


def _row_depth(params: GridfinityLabelHolderParams) -> float:
    """Front-to-back size of a compartment. They are all the same."""
    y_front, y_back = _room(params).compartment_y_spans[0]
    return y_back - y_front


def _max_shelf_depth(row_depth: float) -> float:
    return row_depth * 0.75


def _shelf_depth(params: GridfinityLabelHolderParams, row_depth: float) -> float:
    return min(params.shelf_depth, _max_shelf_depth(row_depth))


def _slot_height_room(params: GridfinityLabelHolderParams) -> float:
    return _shelf_depth(params, _row_depth(params)) - _SLOT_MARGIN


def _slot_height(params: GridfinityLabelHolderParams, row_depth: float) -> float:
    return min(params.height, _shelf_depth(params, row_depth) - _SLOT_MARGIN)


def _max_tab_width(slot_height: float) -> float:
    return slot_height - 1.0


def _max_tab_extension(params: GridfinityLabelHolderParams, grid_x: int, unit_size: float) -> float:
    """How far the tab slots can go before they thin the outside wall too much."""
    half_w = (grid_x * unit_size - _GRID_CLEARANCE) / 2.0 - _MIN_OUTER_WALL
    specs = compute_label_pocket_specs(params, grid_x=grid_x, unit_size=unit_size)
    return max(0.0, min(half_w - abs(cx) - pw / 2.0 for cx, pw, _ in specs))


def _thinnest_deck(params: GridfinityLabelHolderParams) -> float:
    return params.thickness + LABEL_ROOF_THICKNESS + _MIN_DECK_FLOOR


def _deck_thickness(params: GridfinityLabelHolderParams) -> float:
    return max(_thinnest_deck(params), params.shelf_thickness)


def _min_shelf_thickness(params: GridfinityLabelHolderParams) -> float:
    return -_floor_step(-_thinnest_deck(params), 0.1)


def _headroom(params: GridfinityLabelHolderParams) -> float:
    room = _room(params)
    return room.z_top - room.floor_z


def _floor_angle(params: GridfinityLabelHolderParams) -> float:
    """The fin slope that just reaches the floor of the bin; a steeper one is cut off there."""
    below = max(0.0, _headroom(params) - _deck_thickness(params))
    return math.degrees(math.atan2(below, _shelf_depth(params, _row_depth(params))))


def _fin_anchors(
    params: GridfinityLabelHolderParams, room: LabelRoom, x0: float, x1: float
) -> tuple[float, float, list[float]]:
    """Return the ends of the span to support under a shelf, and the fins at its open ends.

    An end is open when no wall or divider holds it up.
    """

    def is_open(x: float) -> bool:
        beside_wall = min(abs(x - room.row_x_min), abs(x - room.row_x_max)) < 1.0
        reach = room.divider_thickness / 2.0 + 1.0
        return not beside_wall and all(abs(x - x_div) >= reach for x_div in room.divider_x_locs)

    half_t = max(_MIN_FIN_THICKNESS, params.fin_thickness) / 2.0
    left_open, right_open = is_open(x0), is_open(x1)
    left = x0 + half_t if left_open else x0
    right = x1 - half_t if right_open else x1
    return left, right, [x for x, is_end in ((left, left_open), (right, right_open)) if is_end]


def _fin_positions(params: GridfinityLabelHolderParams, room: LabelRoom, x0: float, x1: float) -> list[float]:
    """Return the X center of every fin under the shelf from ``x0`` to ``x1``."""
    left, right, positions = _fin_anchors(params, room, x0, x1)
    span = right - left
    if span <= 2.0:
        return positions
    if params.fin_count is not None:
        count = max(0, params.fin_count)
    else:
        count = max(0, math.ceil(span / max(2.0, params.fin_max_span)) - 1)
    return positions + [left + i * span / (count + 1) for i in range(1, count + 1)]


def _shelf_intervals(params: GridfinityLabelHolderParams, room: LabelRoom) -> list[tuple[float, float]]:
    """Return the X spans of the shelf in ``room``."""
    specs = compute_label_pocket_specs(params, grid_x=room.grid_x, unit_size=room.unit_size, top_cx=room.top_cx)
    return compute_label_shelf_intervals(
        params,
        specs,
        row_x_min=room.row_x_min,
        row_x_max=room.row_x_max,
        unit_size=room.unit_size,
        wall_thickness=room.wall_thickness,
    )


def _has_fins(params: GridfinityLabelHolderParams) -> bool:
    room = _room(params)
    return any(_fin_positions(params, room, x0, x1) for x0, x1 in _shelf_intervals(params, room))


def _longest_fin_gap(params: GridfinityLabelHolderParams) -> float:
    """The widest span that Fin Max Span can split; from there on it adds no fins."""
    room = _room(params)
    anchors = (_fin_anchors(params, room, x0, x1) for x0, x1 in _shelf_intervals(params, room))
    return max(right - left for left, right, _ in anchors)


def compute_label_pocket_specs(
    params: GridfinityLabelHolderParams, *, grid_x: int, unit_size: float = 42.0, top_cx: float = 0.0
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
) -> Part | None:
    """Build the cutouts for the label slots, to subtract from the shelf.

    Each is an open window for the label, with a wider undercut below it for the side tabs. The
    thin roof left over the undercut holds the label down.
    """
    if params.thickness <= 0:
        return None

    roof_t = LABEL_ROOF_THICKNESS
    slot_h = params.thickness
    total_recess = roof_t + slot_h
    tab_ext = min(params.tab_extension, _max_tab_extension(params, grid_x, unit_size))

    specs = compute_label_pocket_specs(params, grid_x=grid_x, unit_size=unit_size, top_cx=top_cx)
    pocket_x_specs = [(scx, pw) for scx, pw, _ in specs]

    row_pockets: list[tuple[float, float, float]] = []
    for y_front, y_back in compartment_y_spans:
        shelf_d = _shelf_depth(params, y_back - y_front)
        if shelf_d <= 4.0:
            continue
        lh = _slot_height(params, y_back - y_front)
        tab_w = min(params.tab_width, _max_tab_width(lh))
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


def create(
    params: GridfinityLabelHolderParams,
    *,
    grid_x: int | None = None,
    unit_size: float = EXAMPLE_UNIT_SIZE,
    wall_thickness: float = EXAMPLE_WALL_THICKNESS,
    z_top: float | None = None,
    floor_z: float | None = None,
    row_x_min: float | None = None,
    row_x_max: float | None = None,
    top_cx: float = 0.0,
    compartment_y_spans: Sequence[tuple[float, float]] | None = None,
    divider_x_locs: Sequence[float] = (),
    divider_thickness: float = 1.2,
    inner_envelope: Part | Solid | None = None,
) -> Part | None:
    """Build the label shelf with its support fins and label slots.

    With ``compartment_y_spans`` it builds only the shelf, clipped to ``inner_envelope``, for a
    bin to use. Without it, it fits the example bin that ``reference`` draws.
    """
    standalone = compartment_y_spans is None
    if standalone:
        eff_gx = max(3, grid_x) if grid_x is not None else _example_grid_x(params)
    else:
        eff_gx = max(1, grid_x if grid_x is not None else params.units)
    example = _example_room(eff_gx, unit_size, wall_thickness)
    room = LabelRoom(
        grid_x=eff_gx,
        unit_size=unit_size,
        wall_thickness=wall_thickness,
        z_top=example.z_top if z_top is None else z_top,
        floor_z=example.floor_z if floor_z is None else floor_z,
        row_x_min=top_cx + example.row_x_min if row_x_min is None else row_x_min,
        row_x_max=top_cx + example.row_x_max if row_x_max is None else row_x_max,
        top_cx=top_cx,
        compartment_y_spans=example.compartment_y_spans if standalone else compartment_y_spans,
        divider_x_locs=divider_x_locs,
        divider_thickness=divider_thickness,
    )
    eff_z_top, eff_floor_z = room.z_top, room.floor_z
    eff_row_x_min, eff_row_x_max = room.row_x_min, room.row_x_max

    angle_rad = math.radians(max(_MIN_OVERHANG_ANGLE, min(_MAX_OVERHANG_ANGLE, params.overhang_angle)))

    z_deck_bot = eff_z_top - _deck_thickness(params)
    ledge_h = min(0.8, max(0.0, z_deck_bot - eff_floor_z))
    fin_t = max(_MIN_FIN_THICKNESS, params.fin_thickness)

    intervals = _shelf_intervals(params, room)

    shelf_solids: list[Part] = []

    def add_clipped(piece: Part | None) -> None:
        """Keep the part of ``piece`` inside the bin cavity, if any of it is.

        A steep overhang can pull the cavity wall far enough in at shelf height that a
        wall ledge lands wholly in solid wall, where it is not needed.
        """
        if piece is None:
            return
        if inner_envelope is None:
            shelf_solids.append(piece)
            return
        overlap = piece.intersect(inner_envelope)
        if overlap is None or not any(s.volume > 1e-6 for s in overlap.solids()):
            return
        with BuildPart() as clipped:
            insert(piece)
            insert(inner_envelope, mode=Mode.INTERSECT)
        shelf_solids.append(clipped.part)

    for y_front, y_back in room.compartment_y_spans:
        shelf_d = _shelf_depth(params, y_back - y_front)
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
                        (y_wall, eff_z_top), (y_tip, eff_z_top), (y_tip, z_deck_bot), (y_wall, z_deck_bot), align=None
                    )
                extrude(amount=deck_span / 2.0, both=True)
            add_clipped(comp_deck.part)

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
                add_clipped(b_ledge.part)

                y_shelf_mid = (y_wall + y_tip) / 2.0
                ledge_plane = Plane(origin=(0.0, y_shelf_mid, 0.0), x_dir=(1, 0, 0), z_dir=(0, -1, 0))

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
                    add_clipped(l_ledge.part)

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
                    add_clipped(r_ledge.part)

            # 3. Support fins (including outer boundary fins at open edges)
            for fx in _fin_positions(params, room, x0, x1):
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
                add_clipped(fin_part.part)

    if not shelf_solids:
        return None

    with BuildPart() as label_builder:
        insert(shelf_solids)
        cutouts = create_label_slot_cutouts(
            params,
            grid_x=eff_gx,
            z_top=eff_z_top,
            compartment_y_spans=room.compartment_y_spans,
            unit_size=unit_size,
            top_cx=top_cx,
        )
        if cutouts is not None:
            insert(cutouts, mode=Mode.SUBTRACT)

    return label_builder.part


def reference(params: GridfinityLabelHolderParams) -> Part:
    """Show the walls of the example bin the holder sits in."""
    outer_w = _example_grid_x(params) * EXAMPLE_UNIT_SIZE - 0.5
    outer_l = EXAMPLE_UNIT_SIZE - 0.5
    with BuildPart() as walls:
        with BuildSketch(Plane.XY.offset(EXAMPLE_FLOOR_Z)):
            Rectangle(outer_w, outer_l)
            Rectangle(
                outer_w - 2.0 * EXAMPLE_WALL_THICKNESS, outer_l - 2.0 * EXAMPLE_WALL_THICKNESS, mode=Mode.SUBTRACT
            )
        extrude(amount=EXAMPLE_TOP_Z - EXAMPLE_FLOOR_Z)
    walls.part.label = "Reference Bin Walls"
    return walls.part


def export_filename(params: GridfinityLabelHolderParams) -> str:
    """Return standardized lowercase filename stem (without extension) for exports."""
    span = "per_column" if params.placement == "per_column" else f"{params.units}u"
    suffix = "_full" if params.shelf_full_width else ""
    return f"gridfinity_label_holder_{span}_{params.wall}{suffix}"


if __name__ == "__main__":
    from slidercad import main

    main()
