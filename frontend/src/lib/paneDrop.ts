import {
	arrangementFits,
	arrangementOnScreen,
	collapsedSlots,
	hasPane,
	moveFromScreen,
	sameArrangement,
	slotHeights,
	slotOf,
	SPLITTER_SIZE,
	withoutCollapsed,
	type Arrangement,
	type Column,
	type Destination,
	type IconPlace,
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

/** Where dragged panes would land. */
export interface Drop {
	to: Destination | IconPlace;
	/** What to light up: the room it would take, or a line where its tab or icon would go. */
	area: Area;
	line?: boolean;
}

/** Where a tab or an icon is on screen, or the title of a pane that has its slot to itself. */
export interface TabArea {
	pane: PaneId;
	area: Area;
}

/** How near its side a column takes a new one beside it, and the header of a slot, which takes a tab. In px. */
const COLUMN_EDGE = 32;
const SLOT_HEADER = 40;
/** The line where a tab or icon would go: its width, and how far it is from the tab or the box beside it, in px. */
const LINE_WIDTH = 2;
const TAB_LINE_GAP = 6;
const BOX_LINE_GAP = 5;
/** How wide a side without icons is for one dragged from the other side, in px: about as wide as with them. */
const ICON_STRIP_WIDTH = 36;
/** How much of a slot under its header splits it, or of a box of icons leaves it, at the top and at the bottom. */
const SPLIT_SHARE = 0.3;

/**
 * Where panes dropped at a point go, or null where they would not move or the window has no room for them.
 * They are one pane, or all those of a slot. Either half of the 3D view, and the sides of a column, take a
 * new column. A slot's header takes a tab between the ones there, which `tabs` has for every slot on
 * screen. Under the header, the middle takes a tab after the others, and the top and bottom split the slot
 * in half. Past a side of the workspace are the icons there, which `icons` has for every collapsed pane, or
 * it is the same as at that side.
 */
export function dropAt(
	arrangement: Arrangement,
	moved: PaneId[],
	x: number,
	y: number,
	workspace: Size,
	tabs: TabArea[],
	icons: TabArea[],
): Drop | null {
	const fromIcons = slotOf(arrangement, moved[0]).collapsed;
	const hasIcons = (side: Side) => collapsedSlots(arrangement, side).length > 0;
	const stripWidth = (side: Side) => (fromIcons && !hasIcons(side) ? ICON_STRIP_WIDTH : 0);
	const side = x < workspace.width / 2 ? 'left' : 'right';
	const fromSide = side === 'left' ? x : workspace.width - x;
	if (fromSide < stripWidth(side) && (fromIcons || hasIcons(side))) {
		return dropAmongIcons(arrangement, moved, y, side, workspace, icons);
	}

	const screen = arrangementOnScreen(arrangement, workspace.width);
	const columns = columnAreas(screen, workspace);
	x = Math.max(0, Math.min(workspace.width, x));
	const hit = columns.find(({ area }) => x >= area.left && x <= area.left + area.width);
	const drop = hit
		? dropInColumn(screen, moved, x, y, hit, tabs, hit.index === 0 ? stripWidth(hit.side) : 0)
		: dropInView(columns, x, workspace);
	if (!drop) return null;
	const result = moveFromScreen(arrangement, moved, drop.to, workspace.width);
	if (sameArrangement(withoutCollapsed(result), screen) || !arrangementFits(result, workspace.width)) return null;
	if (drop.area) return { ...drop, area: drop.area };
	const landed = columnAreas(arrangementOnScreen(result, workspace.width), workspace);
	return { to: drop.to, area: landed.find(({ column }) => hasPane(column, moved[0]))!.area };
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

/** `strip` is how much of the column's outer side takes icons instead. */
function dropInColumn(
	screen: Arrangement,
	moved: PaneId[],
	x: number,
	y: number,
	hit: PlacedColumn,
	tabs: TabArea[],
	strip: number,
): Target {
	const { side, index, area } = hit;
	const slot = slotAt(hit, y);
	if (y < slot.area.top + SLOT_HEADER) return dropAmongTabs(moved, x, slot.panes, tabs);
	const fromLeft = x - area.left;
	const fromOuterSide = side === 'left' ? fromLeft : area.width - fromLeft;
	const edge = Math.min(COLUMN_EDGE, area.width / 5);
	if (fromOuterSide < edge + strip) return newColumnOutside(screen[side][index], moved, side);
	if (fromOuterSide > area.width - edge) return newColumnOutside(screen[side][index + 1], moved, side);
	return dropInSlot(moved, y, slot);
}

/** A new column on the outer side of another, or beside the 3D view when there is no other. */
function newColumnOutside(column: Column | undefined, moved: PaneId[], side: Side): Target {
	if (!column) return { to: { place: 'column', side } };
	const outside = column.slots.flatMap((slot) => slot.panes).find((pane) => !moved.includes(pane));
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
function dropAmongTabs(moved: PaneId[], x: number, panes: PaneId[], tabs: TabArea[]): Target {
	const others = tabs.filter((tab) => !moved.includes(tab.pane) && panes.includes(tab.pane));
	if (others.length === 0) return null;
	const next = others.find(({ area }) => x < area.left + area.width / 2);
	const beside = next ?? others[others.length - 1];
	const { left, top, width, height } = beside.area;
	const middle = next ? left - TAB_LINE_GAP : left + width + TAB_LINE_GAP;
	return {
		to: { place: 'tab', pane: beside.pane, before: next !== undefined },
		area: { left: middle - LINE_WIDTH / 2, top, width: LINE_WIDTH, height },
		line: true,
	};
}

/**
 * Near the top or bottom of a box, and between two, panes get a box of their own. Further in they join the
 * others in the box, or a pane changes places with them when it is one of them.
 */
function dropAmongIcons(
	arrangement: Arrangement,
	moved: PaneId[],
	y: number,
	side: Side,
	workspace: Size,
	icons: TabArea[],
): Drop | null {
	const slots = collapsedSlots(arrangement, side);
	if (slots.length === 0) return { to: { place: 'icon', side }, area: iconStrip(side, workspace) };

	const boxes = slots.map((panes) => icons.filter((icon) => panes.includes(icon.pane)));
	const topOf = (box: TabArea[]) => box[0].area.top;
	const bottomOf = (box: TabArea[]) => box[box.length - 1].area.top + box[box.length - 1].area.height;
	const box = boxes.find((each) => y <= bottomOf(each) + BOX_LINE_GAP) ?? boxes[boxes.length - 1];
	const others = box.filter((icon) => !moved.includes(icon.pane));
	if (others.length === 0) return null;

	const { left, width, height } = box[0].area;
	const edge = height * SPLIT_SHARE;
	const lineAt = (middle: number) => ({
		area: { left, top: middle - LINE_WIDTH / 2, width, height: LINE_WIDTH },
		line: true,
	});
	const beside = others[0].pane;
	let drop: Drop;
	if (y < topOf(box) + edge) {
		drop = { to: { place: 'icon', side, beside, before: true }, ...lineAt(topOf(box) - BOX_LINE_GAP) };
	} else if (y > bottomOf(box) - edge) {
		drop = { to: { place: 'icon', side, beside, before: false }, ...lineAt(bottomOf(box) + BOX_LINE_GAP) };
	} else if (others.length === box.length) {
		const area = { left, top: topOf(box), width, height: bottomOf(box) - topOf(box) };
		drop = { to: { place: 'tab', pane: others[others.length - 1].pane }, area };
	} else {
		const next = others.find(({ area }) => y < area.top + area.height / 2);
		const to = {
			place: 'tab',
			pane: (next ?? others[others.length - 1]).pane,
			before: next !== undefined,
		} as const;
		drop = { to, ...lineAt(next ? next.area.top : bottomOf(others)) };
	}
	const result = moveFromScreen(arrangement, moved, drop.to, workspace.width);
	return JSON.stringify(collapsedSlots(result, side)) === JSON.stringify(slots) ? null : drop;
}

/** Where a side without icons takes one, over the workspace. */
export function iconStrip(side: Side, { width, height }: Size): Area {
	return { left: side === 'left' ? 0 : width - ICON_STRIP_WIDTH, top: 0, width: ICON_STRIP_WIDTH, height };
}

function dropInSlot(moved: PaneId[], y: number, { panes, area }: PlacedSlot): Target {
	const others = panes.filter((pane) => !moved.includes(pane));
	if (others.length === 0) return null;
	const beside = others[others.length - 1];

	const underHeader = (y - area.top - SLOT_HEADER) / (area.height - SLOT_HEADER);
	const height = Math.round(area.height / 2);
	if (underHeader < SPLIT_SHARE) {
		return { to: { place: 'above', pane: beside }, area: { ...area, height } };
	}
	if (underHeader > 1 - SPLIT_SHARE) {
		return {
			to: { place: 'below', pane: beside },
			area: { ...area, top: area.top + area.height - height, height },
		};
	}
	return others.length < panes.length ? null : { to: { place: 'tab', pane: beside }, area };
}
