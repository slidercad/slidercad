import {
	arrange,
	arrangementFits,
	clampExplorerHeight,
	columnMaxWidth,
	columnMinWidth,
	DEFAULT_LAYOUT,
	parseLayout,
	resolveWidths,
	workspaceGrid,
	type Column,
	type LayoutMode,
	type StoredLayout,
} from './layout';

const LAYOUT_STORAGE_KEY = 'slidercad-layout';

function loadLayout(): StoredLayout {
	try {
		return parseLayout(localStorage.getItem(LAYOUT_STORAGE_KEY));
	} catch {
		return { ...DEFAULT_LAYOUT };
	}
}

/** The workspace's panes and their sizes. Kept per machine in localStorage, not in settings. */
class WorkspaceLayout {
	private stored = $state<StoredLayout>(loadLayout());
	width = $state(1200);
	height = $state(760);

	mode = $derived(this.stored.mode);
	/** Whether the window has room for the README in a pane of its own. */
	readmePaneFits = $derived(arrangementFits(arrange(this.stored.mode, true), this.width));
	/** The README's own pane is on screen. When it does not fit, the README is a tab until it does. */
	readmePaneOpen = $derived(this.stored.readmePane && this.readmePaneFits);

	private arrangement = $derived(arrange(this.stored.mode, this.readmePaneOpen));
	private widths = $derived(resolveWidths(this.arrangement, this.stored, this.width));
	private explorerHeight = $derived(clampExplorerHeight(this.stored.modelsHeight, this.height));
	grid = $derived(workspaceGrid(this.arrangement, this.widths, this.explorerHeight));

	setMode(mode: LayoutMode): void {
		this.stored.mode = mode;
		this.save();
	}

	setReadmePane(open: boolean): void {
		this.stored.readmePane = open;
		this.save();
	}

	/** Starts dragging a column's splitter. Call the result with the distance dragged so far, in px. */
	startColumnResize(column: Column, side: 'left' | 'right'): (distance: number) => void {
		const widths = { ...this.widths };
		const start = widths[column.width] ?? DEFAULT_LAYOUT[column.width];
		const max = columnMaxWidth(this.arrangement, column, widths, this.width);
		return (distance) => {
			const wanted = start + (side === 'left' ? distance : -distance);
			const dragged = Math.max(columnMinWidth(column), Math.min(max, wanted));
			// Keep every column at its width on screen, so no other one moves during the drag.
			Object.assign(this.stored, widths, { [column.width]: dragged });
		};
	}

	startExplorerResize(): (distance: number) => void {
		const start = this.explorerHeight;
		return (distance) => {
			this.stored.modelsHeight = clampExplorerHeight(start + distance, this.height);
		};
	}

	resetColumn(column: Column): void {
		this.stored[column.width] = DEFAULT_LAYOUT[column.width];
		this.save();
	}

	resetExplorerHeight(): void {
		this.stored.modelsHeight = DEFAULT_LAYOUT.modelsHeight;
		this.save();
	}

	save(): void {
		try {
			localStorage.setItem(LAYOUT_STORAGE_KEY, JSON.stringify(this.stored));
		} catch {
			// ignore storage errors
		}
	}
}

export const workspaceLayout = new WorkspaceLayout();
