import {
	arrangementFits,
	arrangementOnScreen,
	hasPane,
	movePane,
	PANES,
	sameArrangement,
	slotHeights,
	SPLITTER_SIZE,
	type Arrangement,
	type Column,
	type Destination,
	type PaneId,
	type Side,
} from './layout';

/** Part of the workspace, in px from its top left corner. */
export interface Area {
	left: number;
	top: number;
	width: number;
	height: number;
}

type Size = Pick<Area, 'width' | 'height'>;

/** Where a dragged pane would land. */
export interface Drop {
	to: Destination;
	/** The room it would take, to light up. */
	area: Area;
}

/** How near its side a column takes a new one beside it, and the header of a slot, which takes a tab. In px. */
const COLUMN_EDGE = 32;
const SLOT_HEADER = 40;
/** How much of a slot under its header splits it, at the top and at the bottom. The rest takes a tab. */
const SPLIT_SHARE = 0.3;

/**
 * Where a pane dropped at a point goes, or null where it would not move or the window has no room for it.
 * Either half of the 3D view, and the sides of a column, take a new column. In a slot, the header and the
 * middle take a tab, and the top and bottom split it.
 */
export function dropAt(screen: Arrangement, pane: PaneId, x: number, y: number, workspace: Size): Drop | null {
	const columns = columnAreas(screen, workspace);
	const hit = columns.find(({ area }) => x >= area.left && x <= area.left + area.width);
	const drop = hit ? dropInColumn(screen, pane, x, y, hit) : dropInView(columns, x, workspace);
	if (!drop) return null;
	const result = movePane(screen, pane, drop.to);
	if (sameArrangement(result, screen) || !arrangementFits(result, workspace.width)) return null;
	if (drop.area) return { to: drop.to, area: drop.area };
	const landed = columnAreas(arrangementOnScreen(result, workspace.width), workspace);
	return { to: drop.to, area: landed.find(({ column }) => hasPane(column, pane))!.area };
}

/** A new column's area is left out: it is where the column stands after the move. */
type Target = { to: Destination; area?: Area } | null;

interface PlacedColumn {
	side: Side;
	index: number;
	column: Column;
	area: Area;
}

function columnAreas(screen: Arrangement, workspace: Size): PlacedColumn[] {
	return (['left', 'right'] as const).flatMap((side) => {
		let fromEdge = 0;
		return screen[side].map((column, index) => {
			const left = side === 'left' ? fromEdge : workspace.width - fromEdge - column.width;
			fromEdge += column.width + SPLITTER_SIZE;
			return { side, index, column, area: { left, top: 0, width: column.width, height: workspace.height } };
		});
	});
}

function dropInView(columns: PlacedColumn[], x: number, workspace: Size): Target {
	const inner = (side: Side) => columns.filter((c) => c.side === side).reduce((sum, c) => sum + c.area.width, 0);
	const middle = (inner('left') + workspace.width - inner('right')) / 2;
	return { to: { place: 'column', side: x < middle ? 'left' : 'right' } };
}

function dropInColumn(screen: Arrangement, pane: PaneId, x: number, y: number, hit: PlacedColumn): Target {
	const { side, index, area } = hit;
	const fromLeft = x - area.left;
	const fromOuterSide = side === 'left' ? fromLeft : area.width - fromLeft;
	const edge = Math.min(COLUMN_EDGE, area.width / 5);
	if (fromOuterSide < edge) return newColumnOutside(screen[side][index], pane, side);
	if (fromOuterSide > area.width - edge) return newColumnOutside(screen[side][index + 1], pane, side);
	return dropInSlot(pane, y, hit);
}

/** A new column on the outer side of another, or beside the 3D view when there is no other. */
function newColumnOutside(column: Column | undefined, pane: PaneId, side: Side): Target {
	if (!column) return { to: { place: 'column', side } };
	const outside = column.slots.flatMap((slot) => slot.panes).find((other) => other !== pane);
	return outside ? { to: { place: 'column', side, outside } } : null;
}

function dropInSlot(pane: PaneId, y: number, { column, area }: PlacedColumn): Target {
	const heights = slotHeights(column, area.height);
	let top = 0;
	let index = 0;
	while (index < heights.length - 1 && y > top + heights[index]) {
		top += heights[index] + SPLITTER_SIZE;
		index++;
	}
	const { panes } = column.slots[index];
	const beside = panes.find((other) => other !== pane);
	if (!beside) return null;

	const slot: Area = { ...area, top, height: heights[index] };
	const underHeader = (y - top - SLOT_HEADER) / (slot.height - SLOT_HEADER);
	const share = PANES[pane].height / (PANES[pane].height + PANES[beside].height);
	const height = Math.round(slot.height * share);
	if (underHeader >= 0 && underHeader < SPLIT_SHARE) {
		return { to: { place: 'above', pane: beside }, area: { ...slot, height } };
	}
	if (underHeader > 1 - SPLIT_SHARE) {
		return { to: { place: 'below', pane: beside }, area: { ...slot, top: top + slot.height - height, height } };
	}
	return panes.includes(pane) ? null : { to: { place: 'tab', pane: beside }, area: slot };
}
