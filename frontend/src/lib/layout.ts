/**
 * How the workspace is arranged. Columns stand on each side of the 3D view; a column holds slots from
 * top to bottom, and a slot holds one or more panes as tabs. Pure functions; workspaceLayout.svelte.ts
 * holds the state.
 */

export type PaneId = 'explorer' | 'params' | 'readme';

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
	sizes?: PaneSizes;
}

/** The size each pane was last dragged to, if any, for when it is moved. A height is relative, as in PANES. */
export type PaneSizes = Partial<Record<PaneId, { width?: number; height?: number }>>;

export type Side = 'left' | 'right';

interface PaneInfo {
	title: string;
	/** What it is called in a sentence, after "the". */
	noun: string;
	minWidth: number;
	/** The width and the relative height it starts with. */
	width: number;
	height: number;
}

export const PANES: Record<PaneId, PaneInfo> = {
	explorer: { title: 'Explorer', noun: 'Explorer', minWidth: 150, width: 280, height: 1 },
	params: { title: 'Parameters', noun: 'parameters', minWidth: 220, width: 320, height: 2 },
	readme: { title: 'README', noun: 'README', minWidth: 320, width: 360, height: 2 },
};

/** What a slot with tabs asks for, whichever panes they are, so putting them in another order resizes nothing. */
const TABS_WIDTH = { minWidth: 220, width: 320 };

export const SPLITTER_SIZE = 1;
export const VIEWPORT_MIN_WIDTH = 420;
export const SLOT_MIN_HEIGHT = 100;

const SIDES: readonly Side[] = ['left', 'right'];

/** The relative height a slot with these panes gets when it is new. */
export function newSlotHeight(panes: PaneId[], sizes?: PaneSizes): number {
	return Math.max(...panes.map((pane) => sizes?.[pane]?.height ?? PANES[pane].height));
}

function newSlot(panes: PaneId[]): Slot {
	return { panes, height: newSlotHeight(panes) };
}

function newColumn(...slots: PaneId[][]): Column {
	const column = { slots: slots.map(newSlot), width: 0 };
	return { ...column, width: columnWidth(column, 'width') };
}

/** The arrangements offered in the title bar. */
export const LAYOUTS: { label: string; arrangement: Arrangement }[] = [
	{
		label: 'Single Column',
		arrangement: { left: [newColumn(['explorer'], ['params', 'readme'])], right: [] },
	},
	{
		label: 'Side by Side',
		arrangement: { left: [newColumn(['explorer']), newColumn(['params', 'readme'])], right: [] },
	},
	{
		label: 'Right Parameters',
		arrangement: { left: [newColumn(['explorer'])], right: [newColumn(['params', 'readme'])] },
	},
	{
		label: 'README Under Explorer',
		arrangement: { left: [newColumn(['explorer'], ['readme'])], right: [newColumn(['params'])] },
	},
];

export const DEFAULT_ARRANGEMENT = LAYOUTS[2].arrangement;

/** Whether two arrangements put every pane in the same place, whatever their sizes. */
export function sameArrangement(a: Arrangement, b: Arrangement): boolean {
	const places = ({ left, right }: Arrangement) =>
		JSON.stringify([left, right].map((side) => side.map((column) => column.slots.map((slot) => slot.panes))));
	return places(a) === places(b);
}

/** The width a column starts with, or the least it can have. */
export function columnWidth({ slots }: Pick<Column, 'slots'>, size: 'width' | 'minWidth'): number {
	return Math.max(...slots.map(({ panes }) => (panes.length > 1 ? TABS_WIDTH : PANES[panes[0]])[size]));
}

function sum(values: number[]): number {
	return values.reduce((total, value) => total + value, 0);
}

/** What the side columns may share once the 3D view and splitters have their room. */
function sideRoom(columnCount: number, workspaceWidth: number): number {
	return workspaceWidth - VIEWPORT_MIN_WIDTH - columnCount * SPLITTER_SIZE;
}

/** Whether every column fits at its smallest beside a usable 3D view. */
export function arrangementFits({ left, right }: Arrangement, workspaceWidth: number): boolean {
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
		const side = folded.left.length >= folded.right.length ? folded.left : folded.right;
		if (side.length < 2) break;
		const column = side.pop()!;
		const { slots } = side[side.length - 1];
		slots[slots.length - 1].panes.push(...column.slots.flatMap((slot) => slot.panes));
	}
	return folded;
}

/**
 * The arrangement as a window this wide shows it: folded to fit, and with the widths on screen. Every
 * column gives up some of its own when there is too little room, and gets it back when there is more.
 */
export function arrangementOnScreen(arrangement: Arrangement, workspaceWidth: number): Arrangement {
	const screen = foldToFit(arrangement, workspaceWidth);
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

/** Divides the height two slots have between them as it is when they are new. */
export function shareHeight(upper: Slot, lower: Slot, sizes?: PaneSizes): void {
	const total = upper.height + lower.height;
	const [upperPart, lowerPart] = [upper, lower].map((slot) => newSlotHeight(slot.panes, sizes));
	upper.height = (total * upperPart) / (upperPart + lowerPart);
	lower.height = total - upper.height;
}

/** Remembers a size some panes were dragged to, or without one forgets it. */
export function setPaneSize(
	arrangement: Arrangement,
	panes: PaneId[],
	dimension: 'width' | 'height',
	size?: number,
): void {
	const sizes = (arrangement.sizes ??= {});
	for (const pane of panes) sizes[pane] = { ...sizes[pane], [dimension]: size };
}

/** Remembers the heights of a column's slots, scaled so that they compare with those of panes never resized. */
export function rememberHeights(arrangement: Arrangement, { slots }: Column): void {
	const scale = sum(slots.map((slot) => newSlotHeight(slot.panes))) / sum(slots.map((slot) => slot.height));
	for (const slot of slots) setPaneSize(arrangement, slot.panes, 'height', slot.height * scale);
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

export function hasPane({ slots }: Column, pane: PaneId): boolean {
	return slots.some((slot) => slot.panes.includes(pane));
}

export function movePane(arrangement: Arrangement, pane: PaneId, to: Destination): Arrangement {
	const next = structuredClone(arrangement);
	const from = takePane(next, pane);
	const joined = to.place === 'column' ? addColumn(next, pane, to) : joinColumn(next, pane, to);
	if (joined !== from) joined.width = Math.max(joined.width, columnWidth(joined, 'width'));
	// A pane that now has a column to itself gets the width it was last dragged to.
	for (const column of [from, joined]) {
		const panes = column.slots.flatMap((slot) => slot.panes);
		if (panes.length === 1) column.width = next.sizes?.[panes[0]]?.width ?? PANES[panes[0]].width;
	}
	return next;
}

/** Takes a pane out, along with the slot or column it leaves empty, and returns the column it was in. */
function takePane(arrangement: Arrangement, pane: PaneId): Column {
	const from = [...arrangement.left, ...arrangement.right].find((column) => hasPane(column, pane))!;
	for (const slot of from.slots) slot.panes = slot.panes.filter((other) => other !== pane);
	from.slots = from.slots.filter((slot) => slot.panes.length > 0);
	for (const side of SIDES) arrangement[side] = arrangement[side].filter((column) => column.slots.length > 0);
	return from;
}

function addColumn(
	arrangement: Arrangement,
	pane: PaneId,
	{ side, outside }: Extract<Destination, { place: 'column' }>,
): Column {
	const columns = arrangement[side];
	const column = newColumn([pane]);
	columns.splice(outside ? columns.findIndex((c) => hasPane(c, outside)) : columns.length, 0, column);
	return column;
}

function joinColumn(arrangement: Arrangement, pane: PaneId, to: Exclude<Destination, { place: 'column' }>): Column {
	const column = [...arrangement.left, ...arrangement.right].find((c) => hasPane(c, to.pane))!;
	const index = column.slots.findIndex((slot) => slot.panes.includes(to.pane));
	const target = column.slots[index];
	if (to.place === 'tab') {
		target.panes.splice(target.panes.indexOf(to.pane) + (to.before ? 0 : 1), 0, pane);
		return column;
	}
	const added: Slot = { panes: [pane], height: 0 };
	if (to.place === 'above') shareHeight(added, target, arrangement.sizes);
	else shareHeight(target, added, arrangement.sizes);
	column.slots.splice(to.place === 'above' ? index : index + 1, 0, added);
	return column;
}

export interface MoveOption {
	to: Destination;
	label: string;
	/** Whether the window has room for the result. */
	fits: boolean;
}

/**
 * Where a pane can go from its menu. There is no "above", which is the other pane moved below: the menu
 * is the short way to every arrangement, and dragging is the direct one.
 */
export function moveOptions(screen: Arrangement, pane: PaneId, workspaceWidth: number): MoveOption[] {
	const others = [...screen.left, ...[...screen.right].reverse()]
		.flatMap((column) => column.slots)
		.map((slot) => ({
			shared: slot.panes.includes(pane),
			panes: slot.panes.filter((other) => other !== pane),
		}))
		.filter(({ panes }) => panes.length > 0)
		.map((slot) => ({ ...slot, names: slot.panes.map((other) => PANES[other].title).join(' and ') }));
	const options: { to: Destination; label: string }[] = [
		{ to: { place: 'column', side: 'left' }, label: 'Move Left of 3D View' },
		{ to: { place: 'column', side: 'right' }, label: 'Move Right of 3D View' },
		...others.map(({ panes, names }) => ({
			to: { place: 'below', pane: panes[0] } as const,
			label: `Move Below ${names}`,
		})),
		...others
			.filter(({ shared }) => !shared)
			.map(({ panes, names }) => ({
				to: { place: 'tab', pane: panes[panes.length - 1] } as const,
				label: `Tab with ${names}`,
			})),
	];
	return options.flatMap((option) => {
		const result = movePane(screen, pane, option.to);
		if (sameArrangement(result, screen)) return [];
		return [{ ...option, fits: arrangementFits(result, workspaceWidth) }];
	});
}

/** Where something goes in the workspace's CSS grid, which has one row. */
export interface Placement {
	column: number;
	/** In px, for anything that shares its column with others. The lowest is as tall as what is left. */
	top?: number;
	height?: number;
}

export interface WorkspaceGrid {
	templateColumns: string;
	viewport: Placement;
	/** Panes in the same slot have the same place. */
	panes: Record<PaneId, Placement>;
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
	const panes: Partial<Record<PaneId, Placement>> = {};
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
		panes: panes as Record<PaneId, Placement>,
		columnSplitters,
		slotSplitters,
		corner: outermost[outermost.length - 1]?.panes ?? [],
	};
}

/** The inline style for a placement; with no height, the element reaches the bottom of the workspace. */
export function placementStyle({ column, top = 0, height }: Placement): string {
	const place = `grid-area: 1 / ${column}; margin-top: ${top}px;`;
	return height === undefined ? place : `${place} height: ${height}px; align-self: start;`;
}

/** Reads a saved arrangement, or the default when it is missing, malformed or lacks a pane. */
export function parseArrangement(raw: string | null): Arrangement {
	let stored: unknown;
	try {
		stored = JSON.parse(raw ?? '');
	} catch {
		return DEFAULT_ARRANGEMENT;
	}
	if (!isArrangement(stored)) return DEFAULT_ARRANGEMENT;
	const { left, right, sizes } = stored;
	return { left, right, sizes };
}

function isArrangement(value: unknown): value is Arrangement {
	const { left, right, sizes } = (value ?? {}) as Record<string, unknown>;
	if (!Array.isArray(left) || !Array.isArray(right) || !isPaneSizes(sizes)) return false;
	const columns: unknown[] = [...left, ...right];
	const panes = columns.flatMap((column) => {
		const { slots, width } = (column ?? {}) as Record<string, unknown>;
		if (!isSize(width) || !Array.isArray(slots) || slots.length === 0) return [null];
		return slots.flatMap((slot: unknown) => {
			const { panes, height } = (slot ?? {}) as Record<string, unknown>;
			return isSize(height) && Array.isArray(panes) && panes.length > 0 ? panes : [null];
		});
	});
	// Every pane once, and nothing else.
	return JSON.stringify([...panes].sort()) === JSON.stringify(Object.keys(PANES).sort());
}

function isPaneSizes(value: unknown): boolean {
	if (value === undefined) return true;
	if (typeof value !== 'object' || value === null) return false;
	return Object.values(value).every((size: unknown) => {
		const { width, height } = (size ?? {}) as Record<string, unknown>;
		return [width, height].every((given) => given === undefined || isSize(given));
	});
}

function isSize(value: unknown): value is number {
	return typeof value === 'number' && Number.isFinite(value) && value > 0;
}
