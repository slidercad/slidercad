/**
 * How the workspace is arranged: which panes share a column, which side of the viewport each
 * column is on, and how wide it may be. Pure functions; workspaceLayout.svelte.ts holds the state.
 */

/** The arrangements offered in the title bar. */
export type LayoutMode = 'stacked' | 'side-by-side' | 'right';

export type PaneId = 'explorer' | 'params' | 'readme';

/** Stored sizes in px. One column keeps its own width in each arrangement that shares it. */
export interface PaneSizes {
	/** The column holding the Explorer over the parameters. */
	sidebarWidth: number;
	/** The Explorer in a column of its own. */
	modelsWidth: number;
	paramsWidth: number;
	readmeWidth: number;
	/** The Explorer's height when it sits over the parameters. */
	modelsHeight: number;
}

export type WidthKey = Exclude<keyof PaneSizes, 'modelsHeight'>;

/** Panes stacked top to bottom, sharing one stored width. */
export interface Column {
	panes: PaneId[];
	width: WidthKey;
}

/** The columns on each side of the viewport, from left to right. */
export interface Arrangement {
	left: Column[];
	right: Column[];
}

export interface StoredLayout extends PaneSizes {
	mode: LayoutMode;
	/** Whether the README has a pane of its own rather than a tab over the parameters. */
	readmePane: boolean;
}

export const DEFAULT_LAYOUT: StoredLayout = {
	mode: 'right',
	readmePane: false,
	sidebarWidth: 320,
	modelsWidth: 210,
	paramsWidth: 320,
	readmeWidth: 360,
	modelsHeight: 220,
};

export const SPLITTER_SIZE = 1;
export const VIEWPORT_MIN_WIDTH = 420;
const MIN_PANE_WIDTH: Record<PaneId, number> = { explorer: 150, params: 220, readme: 320 };
const MIN_EXPLORER_HEIGHT = 100;

const LAYOUT_MODES: readonly string[] = ['stacked', 'side-by-side', 'right'] satisfies LayoutMode[];

const EXPLORER: Column = { panes: ['explorer'], width: 'modelsWidth' };
const PARAMS: Column = { panes: ['params'], width: 'paramsWidth' };
const README: Column = { panes: ['readme'], width: 'readmeWidth' };
const EXPLORER_OVER_PARAMS: Column = { panes: ['explorer', 'params'], width: 'sidebarWidth' };

/** The README goes between the parameters and the viewport, so opening it moves neither other pane. */
export function arrange(mode: LayoutMode, readmePane: boolean): Arrangement {
	const readme = readmePane ? [README] : [];
	switch (mode) {
		case 'stacked':
			return { left: [EXPLORER_OVER_PARAMS, ...readme], right: [] };
		case 'side-by-side':
			return { left: [EXPLORER, PARAMS, ...readme], right: [] };
		case 'right':
			return { left: [EXPLORER], right: [...readme, PARAMS] };
	}
}

export function columnMinWidth(column: Column): number {
	return Math.max(...column.panes.map((pane) => MIN_PANE_WIDTH[pane]));
}

/** What the side columns may share once the viewport and splitters have their room. */
function sideWidth(columns: Column[], workspaceWidth: number): number {
	return workspaceWidth - VIEWPORT_MIN_WIDTH - columns.length * SPLITTER_SIZE;
}

function sum(values: number[]): number {
	return values.reduce((total, value) => total + value, 0);
}

/** Whether every column fits at its smallest beside a usable viewport. */
export function arrangementFits({ left, right }: Arrangement, workspaceWidth: number): boolean {
	const columns = [...left, ...right];
	return sum(columns.map(columnMinWidth)) <= sideWidth(columns, workspaceWidth);
}

/**
 * Each column's width on screen. Stored widths are used as they are when they fit; otherwise every
 * column gives up the same share of what it has above its minimum, and gets it back when there is room.
 */
export function resolveWidths(
	{ left, right }: Arrangement,
	sizes: PaneSizes,
	workspaceWidth: number,
): Partial<Record<WidthKey, number>> {
	const columns = [...left, ...right];
	const wanted = columns.map((column) => Math.max(columnMinWidth(column), sizes[column.width]));
	const spare = sum(wanted) - sum(columns.map(columnMinWidth));
	const excess = sum(wanted) - sideWidth(columns, workspaceWidth);
	const shrink = excess > 0 && spare > 0 ? Math.min(1, excess / spare) : 0;
	const widths: Partial<Record<WidthKey, number>> = {};
	columns.forEach((column, i) => {
		const min = columnMinWidth(column);
		widths[column.width] = Math.floor(wanted[i] - (wanted[i] - min) * shrink);
	});
	return widths;
}

/** The widest a column can be dragged while the others keep their width on screen. */
export function columnMaxWidth(
	{ left, right }: Arrangement,
	column: Column,
	widths: Partial<Record<WidthKey, number>>,
	workspaceWidth: number,
): number {
	const columns = [...left, ...right];
	const others = sum(columns.filter((c) => c.width !== column.width).map((c) => widths[c.width] ?? 0));
	return Math.max(columnMinWidth(column), sideWidth(columns, workspaceWidth) - others);
}

export function clampExplorerHeight(height: number, workspaceHeight: number): number {
	const max = Math.max(120, Math.floor(workspaceHeight * 0.7));
	return Math.max(MIN_EXPLORER_HEIGHT, Math.min(max, height));
}

/** Where one pane or splitter goes in the workspace's CSS grid. */
export interface Placement {
	column: number;
	/** Omitted for anything as tall as the workspace. */
	row?: number;
}

export interface WorkspaceGrid {
	templateColumns: string;
	templateRows: string;
	panes: Partial<Record<PaneId | 'viewport', Placement>>;
	/** The vertical splitter that resizes each column, on the side facing the viewport. */
	columnSplitters: { column: Column; placement: Placement; side: 'left' | 'right' }[];
	/** The horizontal splitter under the Explorer, when something is stacked below it. */
	explorerSplitter: Placement | null;
	/** The pane in the window's bottom right corner, which leaves room for the resize grip. */
	corner: PaneId | 'viewport';
}

export function workspaceGrid(
	{ left, right }: Arrangement,
	widths: Partial<Record<WidthKey, number>>,
	explorerHeight: number,
): WorkspaceGrid {
	const tracks: string[] = [];
	const addTrack = (track: string): number => tracks.push(track);
	const grid: WorkspaceGrid = {
		templateColumns: '',
		templateRows: 'minmax(0, 1fr)',
		panes: {},
		columnSplitters: [],
		explorerSplitter: null,
		corner: 'viewport',
	};

	const placePanes = (column: Column): void => {
		const track = addTrack(`${widths[column.width] ?? 0}px`);
		if (column.panes.length === 1) {
			grid.panes[column.panes[0]] = { column: track };
			return;
		}
		// Only the Explorer is ever stacked over another pane.
		const [top, bottom] = column.panes;
		grid.templateRows = `${explorerHeight}px ${SPLITTER_SIZE}px minmax(0, 1fr)`;
		grid.panes[top] = { column: track, row: 1 };
		grid.explorerSplitter = { column: track, row: 2 };
		grid.panes[bottom] = { column: track, row: 3 };
	};
	const placeSplitter = (column: Column, side: 'left' | 'right'): void => {
		const track = addTrack(`${SPLITTER_SIZE}px`);
		grid.columnSplitters.push({ column, side, placement: { column: track } });
	};

	for (const column of left) {
		placePanes(column);
		placeSplitter(column, 'left');
	}
	grid.panes.viewport = { column: addTrack('minmax(0, 1fr)') };
	for (const column of right) {
		placeSplitter(column, 'right');
		placePanes(column);
		grid.corner = column.panes[column.panes.length - 1];
	}
	grid.templateColumns = tracks.join(' ');
	return grid;
}

/** The inline style for a placement; with none given, the element is as tall as the workspace. */
export function placementStyle(placement: Placement | undefined): string {
	return placement ? `grid-column: ${placement.column}; grid-row: ${placement.row ?? '1 / -1'}` : '';
}

/** Reads a saved layout, keeping the default for anything missing or malformed. */
export function parseLayout(raw: string | null): StoredLayout {
	const layout = { ...DEFAULT_LAYOUT };
	let stored: unknown;
	try {
		stored = JSON.parse(raw ?? '');
	} catch {
		return layout;
	}
	if (typeof stored !== 'object' || stored === null) return layout;
	const { mode, readmePane, ...sizes } = stored as Record<string, unknown>;
	if (typeof mode === 'string' && LAYOUT_MODES.includes(mode)) layout.mode = mode as LayoutMode;
	if (typeof readmePane === 'boolean') layout.readmePane = readmePane;
	for (const key of ['sidebarWidth', 'modelsWidth', 'paramsWidth', 'readmeWidth', 'modelsHeight'] as const) {
		const size = sizes[key];
		if (typeof size === 'number' && Number.isFinite(size)) layout[key] = size;
	}
	return layout;
}
