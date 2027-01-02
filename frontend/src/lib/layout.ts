/**
 * How the workspace is arranged. Columns stand on each side of the 3D view; a column holds slots from
 * top to bottom, and a slot holds one or more panes as tabs. Pure functions; workspaceLayout.svelte.ts
 * holds the state.
 */

import { inDesktopWindow } from './desktopWindow';

export type PaneId = 'explorer' | 'params' | 'readme' | 'agent' | 'terminal' | 'git' | 'variables';

export interface Slot {
	/** Shown as tabs, in this order, when there are several. */
	panes: PaneId[];
	/** Its share of the column, relative to the other slots' heights. */
	height: number;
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
	/**
	 * The panes left out on screen, where only their icons in the dock are. Each keeps its place and size.
	 * Those that were collapsed together, such as a column, are a group and open together.
	 */
	collapsedGroups?: PaneId[][];
}

export type Side = 'left' | 'right';

interface PaneInfo {
	title: string;
	/** What it is called in a sentence, after "the". */
	noun: string;
	minWidth: number;
	/** The width it starts with. */
	width: number;
	/** The most buttons its header can have, besides those that hide its section and collapse its column. */
	headerButtons: number;
}

export const PANES: Readonly<Record<PaneId, PaneInfo>> = {
	explorer: { title: 'Explorer', noun: 'Explorer', minWidth: 208, width: 280, headerButtons: 5 },
	params: { title: 'Parameters', noun: 'parameters', minWidth: 220, width: 320, headerButtons: 2 },
	readme: { title: 'README', noun: 'README', minWidth: 320, width: 360, headerButtons: 1 },
	agent: { title: 'AI Agent', noun: 'AI agent', minWidth: 340, width: 420, headerButtons: 1 },
	terminal: { title: 'Terminal', noun: 'terminal', minWidth: 340, width: 420, headerButtons: 1 },
	git: { title: 'Source Control', noun: 'source control', minWidth: 260, width: 340, headerButtons: 2 },
	variables: { title: 'Variables', noun: 'variables', minWidth: 240, width: 300, headerButtons: 1 },
};

/** Those that run programs, so only the desktop app has them, never a browser. */
const DESKTOP_PANES: readonly PaneId[] = ['agent', 'terminal', 'git'];

/** Those with a terminal. */
const TERMINAL_PANES: readonly PaneId[] = ['agent', 'terminal'];

/** The panes this window has. */
export const PANE_IDS = (Object.keys(PANES) as PaneId[]).filter(
	(pane) => !DESKTOP_PANES.includes(pane) || inDesktopWindow(),
);

/**
 * What a slot with several tabs asks for, whichever panes they are, so putting them in another order
 * resizes nothing. At its least it has room for their icons and the most buttons a header can have, besides
 * the one that hides its section.
 */
const TABS_WIDTH: Record<number, { minWidth: number; width: number }> = {
	2: { minWidth: 220, width: 320 },
	3: { minWidth: 256, width: 320 },
	4: { minWidth: 292, width: 320 },
	5: { minWidth: 328, width: 328 },
	6: { minWidth: 364, width: 364 },
	7: { minWidth: 400, width: 400 },
};

/** What the button that hides a section takes in its header, which it has when its column has other slots. */
const SECTION_BUTTON_WIDTH = 26;

export const SPLITTER_SIZE = 1;
const VIEWPORT_MIN_WIDTH = 420;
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

interface OwnLayout extends NamedLayout {
	/** Without the AI agent it would be another of these. */
	desktopOnly?: boolean;
}

/** SliderCAD's own layouts, the default first. */
const OWN_LAYOUTS: OwnLayout[] = [
	{
		name: 'Default',
		arrangement: { left: [newColumn(['explorer'])], right: [newColumn(['params'], ['agent', 'readme'])] },
	},
	{
		name: 'Left Sidebar',
		arrangement: { left: [newColumn(['explorer'], ['params', 'readme'])], right: [] },
	},
	{
		name: 'AI Focus',
		arrangement: { left: [newColumn(['explorer'], ['params', 'readme'])], right: [newColumn(['agent'])] },
		desktopOnly: true,
	},
];

/** Also of those a browser does not offer, so that no saved layout takes one and then doubles it on the desktop. */
export const BUILT_IN_NAMES = OWN_LAYOUTS.map((layout) => layout.name);

/** Those this window offers, with the panes it has. */
export const BUILT_IN_LAYOUTS: NamedLayout[] = OWN_LAYOUTS.filter(
	({ desktopOnly }) => !desktopOnly || inDesktopWindow(),
).map(({ name, arrangement }) => ({ name, arrangement: withStartingWidths(withPanesOfWindow(arrangement)) }));

/** An arrangement whose columns have the widths they start with, whatever panes were taken out of them. */
function withStartingWidths(arrangement: Arrangement): Arrangement {
	const [left, right] = SIDES.map((side) =>
		arrangement[side].map((column) => ({ ...column, width: columnWidth(column, 'width') })),
	);
	return { ...arrangement, left, right };
}

/**
 * An arrangement with the panes this window has. It may come from another version, or have been saved in the
 * desktop app and be read in a browser. One it lacks is added at the window's right edge, collapsed.
 */
function withPanesOfWindow(arrangement: Arrangement): Arrangement {
	const next = structuredClone(arrangement);
	const panes = panesOf(next);
	for (const pane of panes) if (!PANE_IDS.includes(pane)) takePanes(next, [pane]);
	next.collapsedGroups = next.collapsedGroups
		?.map((group) => group.filter((pane) => PANE_IDS.includes(pane)))
		.filter((group) => group.length > 0);
	const missing = PANE_IDS.filter((pane) => !panes.includes(pane));
	for (const pane of missing) next.right.unshift(newColumn([pane]));
	return missing.reduce((arrangement, pane) => collapsePanes(arrangement, [pane]), next);
}

export function panesOf({ left, right }: Arrangement): PaneId[] {
	return [...left, ...right].flatMap((column) => column.slots.flatMap((slot) => slot.panes));
}

export const DEFAULT_ARRANGEMENT = BUILT_IN_LAYOUTS[0].arrangement;

function hasPane({ slots }: Column, pane: PaneId): boolean {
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

export function isCollapsed({ collapsedGroups = [] }: Arrangement, pane: PaneId): boolean {
	return collapsedGroups.some((group) => group.includes(pane));
}

/** An arrangement without the panes that are collapsed, nor the slots and columns that leaves empty. */
export function withoutCollapsed(arrangement: Arrangement): Arrangement {
	const openSlots = ({ slots }: Column) =>
		slots
			.map((slot) => ({ ...slot, panes: slot.panes.filter((pane) => !isCollapsed(arrangement, pane)) }))
			.filter((slot) => slot.panes.length > 0);
	const [left, right] = SIDES.map((side) =>
		arrangement[side]
			.map((column) => ({ ...column, slots: openSlots(column) }))
			.filter((column) => column.slots.length > 0),
	);
	return { ...arrangement, left, right };
}

/** Whether two arrangements put every pane in the same place, whatever their sizes and what is collapsed. */
export function sameArrangement(a: Arrangement, b: Arrangement): boolean {
	const places = ({ left, right }: Arrangement) =>
		JSON.stringify([left, right].map((side) => side.map((column) => column.slots.map((slot) => slot.panes))));
	return places(a) === places(b);
}

/** The width a column starts with, or the least it can have. */
export function columnWidth({ slots }: Pick<Column, 'slots'>, size: 'width' | 'minWidth'): number {
	const extra = size === 'minWidth' && slots.length > 1 ? SECTION_BUTTON_WIDTH : 0;
	return Math.max(...slots.map((slot) => slotWidth(slot, size, extra)));
}

/** Text in a terminal does not wrap well, so a pane with one asks for its own width whatever its tabs are. */
function slotWidth({ panes }: Slot, size: 'width' | 'minWidth', tabsExtra: number): number {
	const tabs = TABS_WIDTH[panes.length];
	const width = tabs ? tabs[size] + tabsExtra : PANES[panes[0]][size];
	const terminals = panes.filter((pane) => TERMINAL_PANES.includes(pane));
	return Math.max(width, ...terminals.map((pane) => PANES[pane][size]));
}

export function sum(values: number[]): number {
	return values.reduce((total, value) => total + value, 0);
}

/** What the side columns may share once the 3D view and splitters have their room. */
function sideRoom(columnCount: number, workspaceWidth: number): number {
	return workspaceWidth - VIEWPORT_MIN_WIDTH - columnCount * SPLITTER_SIZE;
}

/** The least width that the columns on screen and their splitters can have. */
export function leastWidth(arrangement: Arrangement): number {
	const { left, right } = withoutCollapsed(arrangement);
	return sum([...left, ...right].map((column) => columnWidth(column, 'minWidth') + SPLITTER_SIZE));
}

/** Whether every column on screen fits at its smallest beside a usable 3D view. */
export function arrangementFits(arrangement: Arrangement, workspaceWidth: number): boolean {
	return leastWidth(arrangement) <= workspaceWidth - VIEWPORT_MIN_WIDTH;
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

/** Moves one pane, or all those of a slot together, from where a window this wide has them. */
export function moveFromScreen(
	arrangement: Arrangement,
	moved: PaneId[],
	to: Destination,
	workspaceWidth: number,
): Arrangement {
	return movePanes(foldToFit(arrangement, workspaceWidth), moved, to);
}

/** Collapses panes together. They keep their place, for when they open again. */
export function collapsePanes(arrangement: Arrangement, panes: PaneId[]): Arrangement {
	return { ...arrangement, collapsedGroups: [...(arrangement.collapsedGroups ?? []), panes] };
}

/** Opens panes where they were, each with those it was collapsed together with. */
export function openPanes(arrangement: Arrangement, panes: PaneId[]): Arrangement {
	const stillCollapsed = arrangement.collapsedGroups?.filter((group) => !group.some((pane) => panes.includes(pane)));
	return { ...arrangement, collapsedGroups: stillCollapsed };
}

/** Moves one pane, or all those of a slot together. One that was collapsed opens, without the rest of its group. */
export function movePanes(arrangement: Arrangement, moved: PaneId[], to: Destination): Arrangement {
	const next = structuredClone(arrangement);
	next.collapsedGroups = next.collapsedGroups
		?.map((group) => group.filter((pane) => !moved.includes(pane)))
		.filter((group) => group.length > 0);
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

/**
 * Takes panes out of the arrangement, along with the slots and columns that leaves empty, and returns the
 * column the first was in. The others may be elsewhere: tabs of one slot only while the window is narrow.
 */
function takePanes(arrangement: Arrangement, taken: PaneId[]): Column {
	const from = columnOf(arrangement, taken[0]);
	for (const side of SIDES) {
		for (const column of arrangement[side]) {
			for (const slot of column.slots) slot.panes = slot.panes.filter((pane) => !taken.includes(pane));
			column.slots = column.slots.filter((slot) => slot.panes.length > 0);
		}
		arrangement[side] = arrangement[side].filter((column) => column.slots.length > 0);
	}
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
	return { templateColumns: tracks.join(' '), viewport, panes, columnSplitters, slotSplitters };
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
	const { left, right, widths, collapsedGroups } = value;
	return withPanesOfWindow({ left, right, widths, collapsedGroups });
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
	const { left, right, widths, collapsedGroups = [] } = (value ?? {}) as Record<string, unknown>;
	if (!Array.isArray(left) || !Array.isArray(right) || !areWidths(widths)) return false;
	if (!Array.isArray(collapsedGroups) || !collapsedGroups.every(Array.isArray)) return false;
	const columns: unknown[] = [...left, ...right];
	const panes = columns.flatMap((column) => {
		const { slots, width } = (column ?? {}) as Record<string, unknown>;
		if (!isSize(width) || !Array.isArray(slots) || slots.length === 0) return [null];
		return slots.flatMap((slot: unknown) => {
			const { panes, height } = (slot ?? {}) as Record<string, unknown>;
			return isSize(height) && Array.isArray(panes) && panes.length > 0 ? panes : [null];
		});
	});
	return arePanes(panes);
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
