import {
	arrangementFits,
	arrangementOnScreen,
	collapsePanes,
	leastWidth,
	moveFromScreen,
	sameArrangement,
	slotHeights,
	SPLITTER_SIZE,
	withoutCollapsed,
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

/** What a drop does: it makes another arrangement of the panes, or puts an icon elsewhere in the dock. */
export type Drop =
	| {
			to: Destination | { place: 'dock' };
			arrangement: Arrangement;
			/** What to light up, over the panes as they are. None when only tabs change their order. */
			area?: Area;
	  }
	| { to: { place: 'icon'; order: PaneId[] } };

/** Where a tab or an icon is on screen, or the title of a pane that has its slot to itself. */
export interface TabArea {
	pane: PaneId;
	area: Area;
}

/** The dock at the left of the workspace. Its icons are from the top. */
export interface Dock {
	area: Area;
	icons: TabArea[];
	/** Contiguous dock groups in visual order; icons in a group stay and move together. */
	groups?: PaneId[][];
	/** Whether what is dragged is one of its icons. */
	isSource: boolean;
	/** Whether what is dragged is a whole group of its icons, which only moves within the dock. */
	groupOnly?: boolean;
}

/** How near its side a column takes a new one beside it, and how tall the header of a slot is. In px. */
const COLUMN_EDGE = 32;
const SLOT_HEADER = 40;
/** How much of a slot splits it, at the top and at the bottom, and the most that is in px, to stay near the edge. */
const SPLIT_SHARE = 0.2;
const SPLIT_LIMIT = 80;
/** How thick the bar is that lights up where panes would go in beside others. In px. */
const INSERTION_BAR = 6;
/** The gap between two tabs, as in --nav-pane-tabs-gap. In px. */
const TAB_GAP = 12;
/** How far into the workspace a group of dock icons can stray and still be moved in the dock. In px. */
const DOCK_GROUP_DRAG_SLACK = 32;

/**
 * Where panes dropped at a point go, or null where they would not move or would need room the window lacks.
 * They are one pane, or all those of a slot. Either half of the 3D view, and the sides of a column, take a
 * new column. The middle of a slot takes a tab after the others, and its top and bottom split it in half. A
 * header with tabs takes one between them, which `tabs` has for every slot on screen, while one with only a
 * title is part of the top. Past the left side of the workspace is the dock, which a group of its icons does
 * not leave.
 *
 * All of this goes by where things were as the drag began. They stay there until the drop: only the tabs of
 * a slot and the icons in the dock change their order meanwhile.
 */
export function dropAt(
	arrangement: Arrangement,
	moved: PaneId[],
	x: number,
	y: number,
	workspace: Size,
	tabs: TabArea[],
	dock: Dock,
): Drop | null {
	if (dock.groupOnly) {
		return x <= DOCK_GROUP_DRAG_SLACK ? dropAmongIcons(moved, y, dock.icons, dock.groups) : null;
	}
	if (x < 0) {
		if (dock.isSource) return dropAmongIcons(moved, y, dock.icons, dock.groups);
		return { to: { place: 'dock' }, arrangement: collapsePanes(arrangement, moved), area: dock.area };
	}

	const screen = arrangementOnScreen(arrangement, workspace.width);
	const columns = columnAreas(screen, workspace);
	x = Math.min(workspace.width, x);
	const hit = columns.find(({ area }) => x >= area.left && x <= area.left + area.width);
	const to = hit ? dropInColumn(screen, moved, x, y, hit, tabs) : dropInView(columns, x, workspace);
	if (!to) return null;
	const result = moveFromScreen(arrangement, moved, to, workspace.width);
	if (sameArrangement(withoutCollapsed(result), screen)) return null;
	// In a window too narrow even for what it has, what needs no more room is still taken.
	if (!arrangementFits(result, workspace.width) && leastWidth(result) > leastWidth(screen)) return null;
	if (to.place === 'tab' && slotWith(moved[0], columns)?.panes.includes(to.pane)) return { to, arrangement: result };
	return { to, arrangement: result, area: areaLit(to, columns, workspace, tabs) };
}

/**
 * What a drop lights up: all of a slot whose middle takes a tab, and elsewhere a bar where the panes go in,
 * along an edge or between two tabs. It goes by the panes as they are on screen, not as the drop leaves them,
 * which would be over the wrong ones.
 */
function areaLit(to: Destination, columns: PlacedColumn[], workspace: Size, tabs: TabArea[]): Area {
	if (to.place === 'column') return newColumnBar(to.side, to.outside, columns, workspace);
	if (to.place === 'tab' && to.before !== undefined) return tabBar(to.pane, to.before, tabs);
	const slot = slotWith(to.pane, columns)!.area;
	if (to.place === 'tab') return slot;
	const top = to.place === 'above' ? slot.top : slot.top + slot.height - INSERTION_BAR;
	return { ...slot, top, height: INSERTION_BAR };
}

/** In the middle of the gap before or after a tab. */
function tabBar(pane: PaneId, before: boolean, tabs: TabArea[]): Area {
	const { area } = tabs.find((tab) => tab.pane === pane)!;
	const gap = before ? area.left - TAB_GAP : area.left + area.width;
	return { ...area, left: gap + (TAB_GAP - INSERTION_BAR) / 2, width: INSERTION_BAR };
}

/** Along the outer side of the column with the pane `outside`, or beside the 3D view when there is none. */
function newColumnBar(side: Side, outside: PaneId | undefined, columns: PlacedColumn[], workspace: Size): Area {
	const onSide = columns.filter((column) => column.side === side);
	const beside = outside ? onSide.findIndex((column) => slotWith(outside, [column])) : onSide.length;
	const fromEdge = onSide.slice(0, beside).reduce((sum, { area }) => sum + area.width + SPLITTER_SIZE, 0);
	const left = side === 'left' ? fromEdge : workspace.width - fromEdge - INSERTION_BAR;
	return { left, top: 0, width: INSERTION_BAR, height: workspace.height };
}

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

function dropInView(columns: PlacedColumn[], x: number, workspace: Size): Destination {
	const inner = (side: Side) => columns.filter((c) => c.side === side).reduce((sum, c) => sum + c.area.width, 0);
	const middle = (inner('left') + workspace.width - inner('right')) / 2;
	return { place: 'column', side: x < middle ? 'left' : 'right' };
}

function dropInColumn(
	screen: Arrangement,
	moved: PaneId[],
	x: number,
	y: number,
	hit: PlacedColumn,
	tabs: TabArea[],
): Destination | null {
	const { side, index, area } = hit;
	const slots = slotsIn(hit);
	const slot = slots.find(({ area }) => y <= area.top + area.height) ?? slots[slots.length - 1];
	if (slot.panes.length > 1 && y < slot.area.top + SLOT_HEADER) return dropAmongTabs(moved, x, slot.panes, tabs);
	const fromLeft = x - area.left;
	const fromOuterSide = side === 'left' ? fromLeft : area.width - fromLeft;
	const edge = Math.min(COLUMN_EDGE, area.width / 5);
	if (fromOuterSide < edge) return newColumnOutside(screen[side][index], moved, side);
	if (fromOuterSide > area.width - edge) return newColumnOutside(screen[side][index + 1], moved, side);
	return dropInSlot(moved, y, slot);
}

/** A new column on the outer side of another, or beside the 3D view when there is no other. */
function newColumnOutside(column: Column | undefined, moved: PaneId[], side: Side): Destination | null {
	if (!column) return { place: 'column', side };
	const outside = column.slots.flatMap((slot) => slot.panes).find((pane) => !moved.includes(pane));
	return outside ? { place: 'column', side, outside } : null;
}

interface PlacedSlot {
	panes: PaneId[];
	area: Area;
}

function slotsIn({ column, area }: PlacedColumn): PlacedSlot[] {
	const heights = slotHeights(column, area.height);
	let top = 0;
	return column.slots.map(({ panes }, i) => {
		// The lowest reaches the bottom, as in the grid: heights in whole px may leave some over.
		const height = i === heights.length - 1 ? area.height - top : heights[i];
		const slot = { panes, area: { ...area, top, height } };
		top += heights[i] + SPLITTER_SIZE;
		return slot;
	});
}

function slotWith(pane: PaneId, columns: PlacedColumn[]): PlacedSlot | undefined {
	return columns.flatMap(slotsIn).find(({ panes }) => panes.includes(pane));
}

/** Before the first tab whose middle is past the pointer, or after the last one. */
function dropAmongTabs(moved: PaneId[], x: number, panes: PaneId[], tabs: TabArea[]): Destination | null {
	const others = tabs.filter((tab) => !moved.includes(tab.pane) && panes.includes(tab.pane));
	if (others.length === 0) return null;
	const next = others.find(({ area }) => x < area.left + area.width / 2);
	return { place: 'tab', pane: (next ?? others[others.length - 1]).pane, before: next !== undefined };
}

interface DockBlock {
	panes: PaneId[];
	top: number;
	bottom: number;
	icons: TabArea[];
}

function dockBlocks(icons: TabArea[], groups?: PaneId[][]): DockBlock[] {
	const byPane = new Map(icons.map((icon) => [icon.pane, icon]));
	const lists = groups?.length ? groups : icons.map(({ pane }) => [pane]);
	return lists.flatMap((panes) => {
		const blockIcons = panes.flatMap((pane) => {
			const icon = byPane.get(pane);
			return icon ? [icon] : [];
		});
		if (blockIcons.length === 0) return [];
		const top = Math.min(...blockIcons.map(({ area }) => area.top));
		const bottom = Math.max(...blockIcons.map(({ area }) => area.top + area.height));
		return [{ panes: blockIcons.map(({ pane }) => pane), top, bottom, icons: blockIcons }];
	});
}

/** Which of the spans, from the top, a point is in. The gap between two is shared evenly by them. */
function spanAt(y: number, spans: { top: number; bottom: number }[]): number {
	const last = spans.length - 1;
	const found = spans.findIndex(({ bottom }, i) => y <= (i < last ? (bottom + spans[i + 1].top) / 2 : bottom));
	return found === -1 ? last : found;
}

/**
 * Reorders dock icons while keeping grouped icons together. A group dragged by its handle (or a standalone icon)
 * moves among the other blocks; a single icon inside a group only reorders within its own group.
 */
function dropAmongIcons(moved: PaneId[], y: number, icons: TabArea[], groups?: PaneId[][]): Drop | null {
	const blocks = dockBlocks(icons, groups);
	const from = blocks.findIndex((block) => block.panes.includes(moved[0]));
	if (from === -1) return null;
	const block = blocks[from];
	if (moved.length === 1 && block.icons.length > 1) {
		const [pane] = moved;
		const target = spanAt(
			y,
			block.icons.map(({ area }) => ({ top: area.top, bottom: area.top + area.height })),
		);
		if (block.panes[target] === pane) return null;
		const reordered = block.panes.filter((other) => other !== pane);
		reordered.splice(target, 0, pane);
		const order = blocks.flatMap((b, i) => (i === from ? reordered : b.panes));
		return { to: { place: 'icon', order } };
	}
	const to = spanAt(y, blocks);
	if (to === from) return null;
	const next = blocks.filter((_, i) => i !== from);
	next.splice(to, 0, block);
	return { to: { place: 'icon', order: next.flatMap((each) => each.panes) } };
}

function dropInSlot(moved: PaneId[], y: number, { panes, area }: PlacedSlot): Destination | null {
	const others = panes.filter((pane) => !moved.includes(pane));
	if (others.length === 0) return null;
	const pane = others[others.length - 1];
	const edge = Math.min(SPLIT_LIMIT, area.height * SPLIT_SHARE);
	// A header with tabs is not part of the top.
	const top = area.top + (panes.length > 1 ? SLOT_HEADER : 0);
	if (y < top + edge) return { place: 'above', pane };
	if (y > area.top + area.height - edge) return { place: 'below', pane };
	return others.length < panes.length ? null : { place: 'tab', pane };
}
