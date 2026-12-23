/**
 * How the workspace is arranged. Columns stand on each side of the 3D view; a column holds slots from
 * top to bottom, and a slot holds one or more panes as tabs. Pure functions; workspaceLayout.svelte.ts
 * holds the state.
 */

import { inDesktopWindow } from './desktopWindow';

export type PaneId = 'explorer' | 'params' | 'readme' | 'agent';

export interface Slot {
	/** Shown as tabs, in this order, when there are several. */
	panes: PaneId[];
	/** Its share of the column, relative to the other slots' heights. */
	height: number;
	/** Left out on screen, where it is a box of icons at the side of the window. It keeps its place and size. */
	collapsed?: boolean;
}

export interface Column {
	slots: Slot[];
	/** In px. */
	width: number;
}

/** The columns on each side, from the window's edge in towards the 3D view. */
export interface Arrangement {
	left: Column[];
	right: Column[];
	/** The width each pane was last dragged to, if any, for when it has a column to itself again. */
	widths?: Partial<Record<PaneId, number>>;
	/** Every pane, in the order their icons have when collapsed, once the user has moved one. */
	iconOrder?: PaneId[];
}

export type Side = 'left' | 'right';

interface PaneInfo {
	title: string;
	/** What it is called in a sentence, after "the". */
	noun: string;
	/** The digit that with Ctrl or ⌘ shows it, or collapses it when it is on screen. */
	digit: string;
	minWidth: number;
	/** The width it starts with. */
	width: number;
	/** The most buttons its header can have. */
	headerButtons: number;
}

export const PANES: Readonly<Record<PaneId, PaneInfo>> = {
	explorer: { title: 'Explorer', noun: 'Explorer', digit: '1', minWidth: 176, width: 280, headerButtons: 5 },
	params: { title: 'Parameters', noun: 'parameters', digit: '2', minWidth: 220, width: 320, headerButtons: 2 },
	readme: { title: 'README', noun: 'README', digit: '3', minWidth: 320, width: 360, headerButtons: 2 },
	agent: { title: 'AI Agent', noun: 'AI agent', digit: '4', minWidth: 340, width: 520, headerButtons: 3 },
};

/** The panes this window has. The AI agent runs programs, so only the desktop app has it, never a browser. */
export const PANE_IDS = (Object.keys(PANES) as PaneId[]).filter((pane) => pane !== 'agent' || inDesktopWindow());

/**
 * What a slot with several tabs asks for, whichever panes they are, so putting them in another order
 * resizes nothing. At its least it has room for their icons and the most buttons a header can have.
 */
const TABS_WIDTH: Record<number, { minWidth: number; width: number }> = {
	2: { minWidth: 220, width: 320 },
	3: { minWidth: 256, width: 320 },
	4: { minWidth: 292, width: 320 },
};

export const SPLITTER_SIZE = 1;
export const VIEWPORT_MIN_WIDTH = 420;
export const SLOT_MIN_HEIGHT = 100;

const SIDES: readonly Side[] = ['left', 'right'];

function newSlot(panes: PaneId[]): Slot {
	return { panes, height: 1 };
}

function newColumn(...slots: PaneId[][]): Column {
	const column = { slots: slots.map(newSlot), width: 0 };
	return { ...column, width: columnWidth(column, 'width') };
}

/** An arrangement in the title bar's layout menu. */
export interface NamedLayout {
	name: string;
	arrangement: Arrangement;
}

/** SliderCAD's own layouts, the default first. They are named for where they have panes, not for which ones. */
export const BUILT_IN_LAYOUTS: NamedLayout[] = withEveryPane([
	{
		name: 'Left and Right',
		arrangement: { left: [newColumn(['explorer'])], right: [newColumn(['params', 'readme'])] },
	},
	{
		name: 'Left Stack and Right',
		arrangement: { left: [newColumn(['explorer'], ['readme'])], right: [newColumn(['params'])] },
	},
	{
		name: 'Single Column',
		arrangement: { left: [newColumn(['explorer'], ['params', 'readme'])], right: [] },
	},
	...(PANE_IDS.includes('agent')
		? [
				{
					name: 'Left Stack and Wide Right',
					arrangement: {
						left: [newColumn(['explorer'], ['params', 'readme'])],
						right: [newColumn(['agent'])],
					},
				},
			]
		: []),
]);

function withEveryPane(layouts: NamedLayout[]): NamedLayout[] {
	return layouts.map(({ name, arrangement }) => ({ name, arrangement: withPanesOfWindow(arrangement) }));
}

/**
 * An arrangement with the panes this window has. It may come from another version, or have been saved in the
 * desktop app and be read in a browser. One it lacks is added at the window's right edge, collapsed.
 */
function withPanesOfWindow(arrangement: Arrangement): Arrangement {
	const next = structuredClone(arrangement);
	const panes = panesOf(next);
	for (const pane of panes) if (!PANE_IDS.includes(pane)) takePanes(next, [pane]);
	const missing = PANE_IDS.filter((pane) => !panes.includes(pane));
	for (const pane of missing) {
		const column = newColumn([pane]);
		column.slots[0].collapsed = true;
		next.right.unshift(column);
	}
	if (next.iconOrder) next.iconOrder = [...next.iconOrder.filter((pane) => PANE_IDS.includes(pane)), ...missing];
	return next;
}

function panesOf({ left, right }: Arrangement): PaneId[] {
	return [...left, ...right].flatMap((column) => column.slots.flatMap((slot) => slot.panes));
}

export const DEFAULT_ARRANGEMENT = BUILT_IN_LAYOUTS[0].arrangement;

export function hasPane({ slots }: Column, pane: PaneId): boolean {
	return slots.some((slot) => slot.panes.includes(pane));
}

export function columnOf({ left, right }: Arrangement, pane: PaneId): Column {
	return [...left, ...right].find((column) => hasPane(column, pane))!;
}

export function slotOf(arrangement: Arrangement, pane: PaneId): Slot {
	return columnOf(arrangement, pane).slots.find((slot) => slot.panes.includes(pane))!;
}

export function sideOf(arrangement: Arrangement, pane: PaneId): Side {
	return arrangement.left.includes(columnOf(arrangement, pane)) ? 'left' : 'right';
}

/** An arrangement's columns and slots that are not collapsed. */
export function withoutCollapsed(arrangement: Arrangement): Arrangement {
	const [left, right] = SIDES.map((side) =>
		arrangement[side]
			.map((column) => ({ ...column, slots: column.slots.filter((slot) => !slot.collapsed) }))
			.filter((column) => column.slots.length > 0),
	);
	return { ...arrangement, left, right };
}

/** Every slot in the order of their icons, which until the user moves one goes from the window's edge in and down. */
function slotsByIcon({ left, right, iconOrder }: Arrangement): Slot[] {
	const slots = [...left, ...right].flatMap((column) => column.slots);
	if (!iconOrder) return slots;
	const place = (slot: Slot) => Math.min(...slot.panes.map((pane) => iconOrder.indexOf(pane)));
	return slots.sort((a, b) => place(a) - place(b));
}

/** The panes of each slot collapsed on a side, in the order of their icons. */
export function collapsedSlots(arrangement: Arrangement, side: Side): PaneId[][] {
	return slotsByIcon(arrangement)
		.filter((slot) => slot.collapsed)
		.map((slot) => slot.panes)
		.filter(([pane]) => sideOf(arrangement, pane) === side);
}

/** Whether two arrangements put every pane in the same place, whatever their sizes and what is collapsed. */
export function sameArrangement(a: Arrangement, b: Arrangement): boolean {
	const places = ({ left, right }: Arrangement) =>
		JSON.stringify([left, right].map((side) => side.map((column) => column.slots.map((slot) => slot.panes))));
	return places(a) === places(b);
}

/** The width a column starts with, or the least it can have. */
export function columnWidth({ slots }: Pick<Column, 'slots'>, size: 'width' | 'minWidth'): number {
	return Math.max(...slots.map((slot) => slotWidth(slot, size)));
}

/** Text in a terminal does not wrap well, so the AI agent asks for its own width whatever its tabs are. */
function slotWidth({ panes }: Slot, size: 'width' | 'minWidth'): number {
	const { [size]: width } = TABS_WIDTH[panes.length] ?? PANES[panes[0]];
	return panes.includes('agent') ? Math.max(width, PANES.agent[size]) : width;
}

export function sum(values: number[]): number {
	return values.reduce((total, value) => total + value, 0);
}

/** What the side columns may share once the 3D view and splitters have their room. */
function sideRoom(columnCount: number, workspaceWidth: number): number {
	return workspaceWidth - VIEWPORT_MIN_WIDTH - columnCount * SPLITTER_SIZE;
}

/** Whether every column on screen fits at its smallest beside a usable 3D view. */
export function arrangementFits(arrangement: Arrangement, workspaceWidth: number): boolean {
	const { left, right } = withoutCollapsed(arrangement);
	const columns = [...left, ...right];
	return sum(columns.map((c) => columnWidth(c, 'minWidth'))) <= sideRoom(columns.length, workspaceWidth);
}

/** Sizes as wanted when they fit in `room`; otherwise each gives up the same share of what it has above its least. */
function shrinkToFit(wanted: number[], least: number[], room: number): number[] {
	const spare = sum(wanted) - sum(least);
	const excess = sum(wanted) - room;
	const share = excess > 0 && spare > 0 ? Math.min(1, excess / spare) : 0;
	return wanted.map((size, i) => Math.floor(size - (size - least[i]) * share));
}

/**
 * The arrangement with as many columns as a window this wide has room for. While they do not fit, the one
 * beside the 3D view folds into the bottom slot of the next one out, as tabs.
 */
export function foldToFit(arrangement: Arrangement, workspaceWidth: number): Arrangement {
	const folded = structuredClone(arrangement);
	while (!arrangementFits(folded, workspaceWidth)) {
		const shown = withoutCollapsed(folded);
		const side = shown.left.length >= shown.right.length ? 'left' : 'right';
		const [outer, inner] = shown[side].slice(-2);
		if (!inner) break;
		const panes = inner.slots.flatMap((slot) => slot.panes);
		// What is collapsed there keeps its place.
		takePanes(folded, panes);
		slotOf(folded, outer.slots[outer.slots.length - 1].panes[0]).panes.push(...panes);
	}
	return folded;
}

/**
 * The arrangement as a window this wide shows it: folded to fit, without what is collapsed, and with the
 * widths on screen. Every column gives up some of its own when there is too little room, and gets it back
 * when there is more.
 */
export function arrangementOnScreen(arrangement: Arrangement, workspaceWidth: number): Arrangement {
	const screen = withoutCollapsed(foldToFit(arrangement, workspaceWidth));
	const columns = [...screen.left, ...screen.right];
	const least = columns.map((column) => columnWidth(column, 'minWidth'));
	const wanted = columns.map((column, i) => Math.max(least[i], column.width));
	const widths = shrinkToFit(wanted, least, sideRoom(columns.length, workspaceWidth));
	columns.forEach((column, i) => (column.width = widths[i]));
	return screen;
}

/** The widest a column on screen can be dragged while the others keep their width. */
export function columnMaxWidth(screen: Arrangement, column: Column, workspaceWidth: number): number {
	const columns = [...screen.left, ...screen.right];
	const others = sum(columns.filter((other) => other !== column).map((other) => other.width));
	return Math.max(columnWidth(column, 'minWidth'), sideRoom(columns.length, workspaceWidth) - others);
}

/** Each slot's height on screen, in px. */
export function slotHeights({ slots }: Column, workspaceHeight: number): number[] {
	const room = workspaceHeight - (slots.length - 1) * SPLITTER_SIZE;
	const total = sum(slots.map((slot) => slot.height));
	const wanted = slots.map((slot) => Math.max(SLOT_MIN_HEIGHT, (slot.height / total) * room));
	return shrinkToFit(
		wanted,
		slots.map(() => SLOT_MIN_HEIGHT),
		room,
	);
}

/**
 * Somewhere a pane can go: above or below another pane's slot, into that slot as the tab after or before
 * that pane's, or a column of its own. That goes on the outer side of the column with the pane named, or
 * beside the 3D view when none is.
 */
export type Destination =
	| { place: 'above' | 'below'; pane: PaneId }
	| { place: 'tab'; pane: PaneId; before?: boolean }
	| { place: 'column'; side: Side; outside?: PaneId };

/**
 * Among the icons of collapsed panes on a side: in a box of its own, before or after the one that has
 * another pane's icon if there are any. To join that box is to become a tab of its slot.
 */
export interface IconPlace {
	place: 'icon';
	side: Side;
	beside?: PaneId;
	before?: boolean;
}

/**
 * Moves one pane, or all those of a slot together, from where a window this wide has them. A move among
 * the icons leaves the rest as the user arranged it, unless only this window has what moves in one slot.
 */
export function moveFromScreen(
	arrangement: Arrangement,
	moved: PaneId[],
	to: Destination | IconPlace,
	workspaceWidth: number,
): Arrangement {
	const amongIcons = to.place === 'icon' || (to.place === 'tab' && slotOf(arrangement, to.pane).collapsed);
	const { panes } = slotOf(arrangement, moved[0]);
	const inOneSlot = moved.every((pane) => panes.includes(pane));
	const from = amongIcons && inOneSlot ? arrangement : foldToFit(arrangement, workspaceWidth);
	return to.place === 'icon' ? moveIcons(from, moved, to) : movePanes(from, moved, to);
}

/**
 * Collapses panes to a box of their own. They keep their place in the arrangement if they can: next to the
 * tabs they leave they get a slot, and on the other side a column.
 */
function moveIcons(arrangement: Arrangement, moved: PaneId[], { side, beside, before }: IconPlace): Arrangement {
	const iconOrder = slotsByIcon(arrangement)
		.flatMap((slot) => slot.panes)
		.filter((pane) => !moved.includes(pane));
	const box = beside ? iconOrder.filter((pane) => slotOf(arrangement, beside).panes.includes(pane)) : iconOrder;
	iconOrder.splice(iconOrder.indexOf(box[0]) + (before ? 0 : box.length), 0, ...moved);

	const left = slotOf(arrangement, moved[0]).panes.find((pane) => !moved.includes(pane));
	let next = structuredClone(arrangement);
	if (sideOf(arrangement, moved[0]) !== side) {
		next = movePanes(arrangement, moved, { place: 'column', side });
	} else if (left) {
		const above = iconOrder.indexOf(moved[0]) < iconOrder.indexOf(left);
		next = movePanes(arrangement, moved, { place: above ? 'above' : 'below', pane: left });
	}
	slotOf(next, moved[0]).collapsed = true;
	return { ...next, iconOrder };
}

/** Moves one pane, or all those of a slot together. */
export function movePanes(arrangement: Arrangement, moved: PaneId[], to: Destination): Arrangement {
	const next = structuredClone(arrangement);
	const from = takePanes(next, moved);
	const joined = to.place === 'column' ? addColumn(next, moved, to) : joinColumn(next, moved, to);
	const movesColumn = to.place === 'column' && from.slots.length === 0;
	if (movesColumn) joined.width = from.width;
	else if (joined !== from) joined.width = Math.max(joined.width, columnWidth(joined, 'width'));
	// A pane that now has a column to itself gets the width it was last dragged to.
	for (const column of [from, joined]) {
		const panes = column.slots.flatMap((slot) => slot.panes);
		if (panes.length === 1) column.width = next.widths?.[panes[0]] ?? PANES[panes[0]].width;
	}
	return next;
}

/** Takes panes out of their column, along with the slots or the column they leave empty, and returns it. */
function takePanes(arrangement: Arrangement, taken: PaneId[]): Column {
	const from = columnOf(arrangement, taken[0]);
	for (const slot of from.slots) slot.panes = slot.panes.filter((pane) => !taken.includes(pane));
	from.slots = from.slots.filter((slot) => slot.panes.length > 0);
	for (const side of SIDES) arrangement[side] = arrangement[side].filter((column) => column.slots.length > 0);
	return from;
}

function addColumn(
	arrangement: Arrangement,
	added: PaneId[],
	{ side, outside }: Extract<Destination, { place: 'column' }>,
): Column {
	const columns = arrangement[side];
	const column = newColumn(added);
	columns.splice(outside ? columns.indexOf(columnOf(arrangement, outside)) : columns.length, 0, column);
	return column;
}

function joinColumn(arrangement: Arrangement, added: PaneId[], to: Exclude<Destination, { place: 'column' }>): Column {
	const column = columnOf(arrangement, to.pane);
	const target = slotOf(arrangement, to.pane);
	const index = column.slots.indexOf(target);
	if (to.place === 'tab') {
		target.panes.splice(target.panes.indexOf(to.pane) + (to.before ? 0 : 1), 0, ...added);
		return column;
	}
	target.height /= 2;
	column.slots.splice(to.place === 'above' ? index : index + 1, 0, { panes: added, height: target.height });
	return column;
}

/** Where something goes in the workspace's CSS grid, which has one row. */
export interface Placement {
	column: number;
	/** In px, for anything that shares its column with others. The lowest is as tall as what is left. */
	top?: number;
	height?: number;
	/** In px, for anything not as wide as its column. */
	width?: number;
}

export interface WorkspaceGrid {
	templateColumns: string;
	viewport: Placement;
	/** Panes in the same slot have the same place. One that is not on screen has none. */
	panes: Partial<Record<PaneId, Placement>>;
	/** The vertical splitter that resizes each column, on the side facing the 3D view. */
	columnSplitters: { side: Side; column: number; name: string; placement: Placement }[];
	/** The horizontal splitter under each slot but the last, numbered by the slot above it. */
	slotSplitters: { side: Side; column: number; slot: number; name: string; placement: Placement }[];
	/** The panes in the window's bottom right corner, which leave room for the resize grip. */
	corner: PaneId[];
}

/** Lays out an arrangement whose widths are those on screen. */
export function workspaceGrid(screen: Arrangement, workspaceHeight: number): WorkspaceGrid {
	const tracks: string[] = [];
	const addTrack = (track: string): number => tracks.push(track);
	const panes: WorkspaceGrid['panes'] = {};
	const columnSplitters: WorkspaceGrid['columnSplitters'] = [];
	const slotSplitters: WorkspaceGrid['slotSplitters'] = [];
	const nameOf = (slots: Slot[]) => `the ${slots.map((slot) => PANES[slot.panes[0]].noun).join(' and ')}`;

	const placeColumn = (side: Side, index: number): void => {
		const column = screen[side][index];
		const track = addTrack(`${column.width}px`);
		const heights = slotHeights(column, workspaceHeight);
		let top = 0;
		column.slots.forEach((slot, i) => {
			const last = i === column.slots.length - 1;
			for (const pane of slot.panes) panes[pane] = { column: track, top, height: last ? undefined : heights[i] };
			top += heights[i];
			if (last) return;
			const placement = { column: track, top, height: SPLITTER_SIZE };
			slotSplitters.push({ side, column: index, slot: i, name: nameOf([slot]), placement });
			top += SPLITTER_SIZE;
		});
	};
	const placeSplitter = (side: Side, index: number): void => {
		const placement = { column: addTrack(`${SPLITTER_SIZE}px`) };
		columnSplitters.push({ side, column: index, name: nameOf(screen[side][index].slots), placement });
	};

	screen.left.forEach((_, i) => {
		placeColumn('left', i);
		placeSplitter('left', i);
	});
	const viewport = { column: addTrack('minmax(0, 1fr)') };
	for (let i = screen.right.length - 1; i >= 0; i--) {
		placeSplitter('right', i);
		placeColumn('right', i);
	}
	const outermost = screen.right[0]?.slots ?? [];
	return {
		templateColumns: tracks.join(' '),
		viewport,
		panes,
		columnSplitters,
		slotSplitters,
		corner: outermost[outermost.length - 1]?.panes ?? [],
	};
}

/** The inline style for a placement; with no height, the element reaches the bottom of the workspace. */
export function placementStyle({ column, top = 0, height, width }: Placement): string {
	return [
		`grid-area: 1 / ${column}; margin-top: ${top}px;`,
		height === undefined ? '' : ` height: ${height}px; align-self: start;`,
		width === undefined ? '' : ` width: ${width}px; justify-self: start;`,
	].join('');
}

/** A saved arrangement with the panes this window has, or null when it is malformed. */
export function readArrangement(value: unknown): Arrangement | null {
	if (!isArrangement(value)) return null;
	const { left, right, widths, iconOrder } = value;
	return withPanesOfWindow({ left, right, widths, iconOrder });
}

/** The arrangement in a stored text, or the default when there is none that can be used. */
export function parseArrangement(raw: string | null): Arrangement {
	try {
		return readArrangement(JSON.parse(raw ?? '')) ?? DEFAULT_ARRANGEMENT;
	} catch {
		return DEFAULT_ARRANGEMENT;
	}
}

function isArrangement(value: unknown): value is Arrangement {
	const { left, right, widths, iconOrder } = (value ?? {}) as Record<string, unknown>;
	if (!Array.isArray(left) || !Array.isArray(right) || !areWidths(widths)) return false;
	const columns: unknown[] = [...left, ...right];
	const panes = columns.flatMap((column) => {
		const { slots, width } = (column ?? {}) as Record<string, unknown>;
		if (!isSize(width) || !Array.isArray(slots) || slots.length === 0) return [null];
		return slots.flatMap((slot: unknown) => {
			const { panes, height, collapsed } = (slot ?? {}) as Record<string, unknown>;
			if (collapsed !== undefined && typeof collapsed !== 'boolean') return [null];
			return isSize(height) && Array.isArray(panes) && panes.length > 0 ? panes : [null];
		});
	});
	return arePanes(panes) && (iconOrder === undefined || (arePanes(iconOrder) && iconOrder.length === panes.length));
}

/** Whether a list has panes, each of them once. */
function arePanes(value: unknown): value is PaneId[] {
	return (
		Array.isArray(value)
		&& value.length > 0
		&& new Set(value).size === value.length
		&& value.every((pane) => Object.keys(PANES).includes(pane as string))
	);
}

function areWidths(value: unknown): boolean {
	if (value === undefined) return true;
	return typeof value === 'object' && value !== null && Object.values(value).every(isSize);
}

function isSize(value: unknown): value is number {
	return typeof value === 'number' && Number.isFinite(value) && value > 0;
}
