import {
	arrangementFits,
	arrangementOnScreen,
	foldToFit,
	hasPane,
	movePane,
	newSlotHeight,
	sameArrangement,
	slotHeights,
	SPLITTER_SIZE,
	type Arrangement,
	type Column,
	type Destination,
	type PaneId,
	type PaneSizes,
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
	/** What to light up: the room it would take, or a line where its tab would go. */
	area: Area;
	line?: boolean;
}

/** Where a tab is on screen, or the title of a pane that has its slot to itself. */
export interface TabArea {
	pane: PaneId;
	area: Area;
}

/** How near its side a column takes a new one beside it, and the header of a slot, which takes a tab. In px. */
const COLUMN_EDGE = 32;
const SLOT_HEADER = 40;
/** The line where a tab would go: its width, and how far it is from the tab beside it, in px. */
const TAB_LINE_WIDTH = 2;
const TAB_LINE_GAP = 6;
/** How much of a slot under its header splits it, at the top and at the bottom. The rest takes a tab. */
const SPLIT_SHARE = 0.3;

/**
 * Where a pane dropped at a point goes, or null where it would not move or the window has no room for it.
 * Either half of the 3D view, and the sides of a column, take a new column. A slot's header takes a tab
 * between the ones there, which `tabs` has for every slot on screen. Under the header, the middle takes a
 * tab after the others, and the top and bottom split the slot.
 */
export function dropAt(
	arrangement: Arrangement,
	pane: PaneId,
	x: number,
	y: number,
	workspace: Size,
	tabs: TabArea[],
): Drop | null {
	const screen = arrangementOnScreen(arrangement, workspace.width);
	const columns = columnAreas(screen, workspace);
	const hit = columns.find(({ area }) => x >= area.left && x <= area.left + area.width);
	const drop = hit ? dropInColumn(screen, pane, x, y, hit, tabs) : dropInView(columns, x, workspace);
	if (!drop) return null;
	const result = movePane(foldToFit(arrangement, workspace.width), pane, drop.to);
	if (sameArrangement(result, screen) || !arrangementFits(result, workspace.width)) return null;
	if (drop.area) return { ...drop, area: drop.area };
	const landed = columnAreas(arrangementOnScreen(result, workspace.width), workspace);
	return { to: drop.to, area: landed.find(({ column }) => hasPane(column, pane))!.area };
}

/** A new column's area is left out: it is where the column stands after the move. */
type Target = (Omit<Drop, 'area'> & { area?: Area }) | null;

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

function dropInColumn(
	screen: Arrangement,
	pane: PaneId,
	x: number,
	y: number,
	hit: PlacedColumn,
	tabs: TabArea[],
): Target {
	const { side, index, area } = hit;
	const slot = slotAt(hit, y);
	if (y < slot.area.top + SLOT_HEADER) return dropAmongTabs(pane, x, slot.panes, tabs);
	const fromLeft = x - area.left;
	const fromOuterSide = side === 'left' ? fromLeft : area.width - fromLeft;
	const edge = Math.min(COLUMN_EDGE, area.width / 5);
	if (fromOuterSide < edge) return newColumnOutside(screen[side][index], pane, side);
	if (fromOuterSide > area.width - edge) return newColumnOutside(screen[side][index + 1], pane, side);
	return dropInSlot(pane, y, slot, screen.sizes);
}

/** A new column on the outer side of another, or beside the 3D view when there is no other. */
function newColumnOutside(column: Column | undefined, pane: PaneId, side: Side): Target {
	if (!column) return { to: { place: 'column', side } };
	const outside = column.slots.flatMap((slot) => slot.panes).find((other) => other !== pane);
	return outside ? { to: { place: 'column', side, outside } } : null;
}

interface PlacedSlot {
	panes: PaneId[];
	area: Area;
}

function slotAt({ column, area }: PlacedColumn, y: number): PlacedSlot {
	const heights = slotHeights(column, area.height);
	let top = 0;
	let index = 0;
	while (index < heights.length - 1 && y > top + heights[index]) {
		top += heights[index] + SPLITTER_SIZE;
		index++;
	}
	return { panes: column.slots[index].panes, area: { ...area, top, height: heights[index] } };
}

/** Before the first tab whose middle is past the pointer, or after the last one. */
function dropAmongTabs(pane: PaneId, x: number, panes: PaneId[], tabs: TabArea[]): Target {
	const others = tabs.filter((tab) => tab.pane !== pane && panes.includes(tab.pane));
	if (others.length === 0) return null;
	const next = others.find(({ area }) => x < area.left + area.width / 2);
	const beside = next ?? others[others.length - 1];
	const { left, top, width, height } = beside.area;
	const middle = next ? left - TAB_LINE_GAP : left + width + TAB_LINE_GAP;
	return {
		to: { place: 'tab', pane: beside.pane, before: next !== undefined },
		area: { left: middle - TAB_LINE_WIDTH / 2, top, width: TAB_LINE_WIDTH, height },
		line: true,
	};
}

function dropInSlot(pane: PaneId, y: number, { panes, area }: PlacedSlot, sizes?: PaneSizes): Target {
	const others = panes.filter((other) => other !== pane);
	if (others.length === 0) return null;
	const beside = others[others.length - 1];

	const underHeader = (y - area.top - SLOT_HEADER) / (area.height - SLOT_HEADER);
	const [own, theirs] = [newSlotHeight([pane], sizes), newSlotHeight(others, sizes)];
	const height = Math.round((area.height * own) / (own + theirs));
	if (underHeader < SPLIT_SHARE) {
		return { to: { place: 'above', pane: beside }, area: { ...area, height } };
	}
	if (underHeader > 1 - SPLIT_SHARE) {
		return {
			to: { place: 'below', pane: beside },
			area: { ...area, top: area.top + area.height - height, height },
		};
	}
	return panes.includes(pane) ? null : { to: { place: 'tab', pane: beside }, area };
}
