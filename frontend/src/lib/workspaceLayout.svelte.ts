import {
	arrangementOnScreen,
	columnMaxWidth,
	columnWidth,
	DEFAULT_ARRANGEMENT,
	foldToFit,
	LAYOUTS,
	moveOptions,
	movePane,
	parseArrangement,
	rememberHeights,
	sameArrangement,
	setPaneSize,
	shareHeight,
	SLOT_MIN_HEIGHT,
	slotHeights,
	workspaceGrid,
	type Arrangement,
	type Destination,
	type MoveOption,
	type PaneId,
	type Side,
} from './layout';
import { dropAt, type Drop, type TabArea } from './paneDrop';

const LAYOUT_STORAGE_KEY = 'slidercad-layout';

function loadArrangement(): Arrangement {
	try {
		return parseArrangement(localStorage.getItem(LAYOUT_STORAGE_KEY));
	} catch {
		return DEFAULT_ARRANGEMENT;
	}
}

/** A pane being dragged by its header: where the pointer is in the workspace, and what a drop there does. */
interface PaneDrag {
	pane: PaneId;
	x: number;
	y: number;
	drop: Drop | null;
}

/** The workspace's panes and their sizes. Kept per machine in localStorage, not in settings. */
class WorkspaceLayout {
	/** As the user arranged it. Replaced whole, never changed in place. */
	arrangement = $state.raw<Arrangement>(loadArrangement());
	/** Every pane, the last one shown first. Of the panes in a slot, the earliest here is in front. */
	private shown = $state.raw<PaneId[]>(['params', 'explorer', 'readme']);
	width = $state(1200);
	height = $state(760);

	/** As the window has room for it. */
	private screen = $derived(arrangementOnScreen(this.arrangement, this.width));
	grid = $derived(workspaceGrid(this.screen, this.height));
	/** The title bar layout in use, unless panes have been moved since. */
	preset = $derived(LAYOUTS.find((layout) => sameArrangement(layout.arrangement, this.arrangement)));

	/** The panes that share a slot with this one, itself included: more than one makes them tabs. */
	tabsWith(pane: PaneId): PaneId[] {
		const slots = [...this.screen.left, ...this.screen.right].flatMap((column) => column.slots);
		return slots.find((slot) => slot.panes.includes(pane))?.panes ?? [pane];
	}

	/** The pane on screen in the slot this one is in. */
	frontOf(pane: PaneId): PaneId {
		const tabs = this.tabsWith(pane);
		return this.shown.find((other) => tabs.includes(other)) ?? pane;
	}

	/** Whether a pane is on screen, rather than behind another in its slot. */
	isInFront(pane: PaneId): boolean {
		return this.frontOf(pane) === pane;
	}

	/** Brings a pane to the front of its slot. */
	show(pane: PaneId): void {
		this.shown = [pane, ...this.shown.filter((other) => other !== pane)];
	}

	/** Puts the panes where one of the title bar layouts has them, at the sizes it starts with. */
	setArrangement(arrangement: Arrangement): void {
		this.arrangement = arrangement;
		this.save();
	}

	moveOptions(pane: PaneId): MoveOption[] {
		return moveOptions(this.screen, pane, this.width);
	}

	/** Moves a pane from where it is on screen, and shows it there unless only the order of its tabs changes. */
	move(pane: PaneId, to: Destination): void {
		const reorders = to.place === 'tab' && this.tabsWith(pane).includes(to.pane);
		this.setArrangement(movePane(foldToFit(this.arrangement, this.width), pane, to));
		if (!reorders) this.show(pane);
	}

	drag = $state.raw<PaneDrag | null>(null);

	/** Drags a pane to a point in the workspace, whose `tabs` are where they are on screen. It stays put until `endDrag`. */
	dragPane(pane: PaneId, x: number, y: number, tabs: TabArea[]): void {
		this.drag = { pane, x, y, drop: dropAt(this.arrangement, pane, x, y, this, tabs) };
	}

	/** Lets go of the dragged pane, or with `cancel` puts it back. */
	endDrag(cancel = false): void {
		const { drag } = this;
		this.drag = null;
		if (drag?.drop && !cancel) this.move(drag.pane, drag.drop.to);
	}

	/** Starts dragging a column's splitter. Call the result with the distance dragged so far, in px. */
	startColumnResize(side: Side, index: number): (distance: number) => void {
		const screen = this.screen;
		const column = screen[side][index];
		const max = columnMaxWidth(screen, column, this.width);
		// Not those behind a tab, which may have had another width to themselves.
		const resized = column.slots.map((slot) => this.frontOf(slot.panes[0]));
		return (distance) => {
			const wanted = column.width + (side === 'left' ? distance : -distance);
			const dragged = Math.max(columnWidth(column, 'minWidth'), Math.min(max, wanted));
			this.edit((next) => {
				// Keep every column at its width on screen, so no other one moves during the drag.
				for (const s of ['left', 'right'] as const) screen[s].forEach((c, i) => (next[s][i].width = c.width));
				next[side][index].width = dragged;
				setPaneSize(next, resized, 'width', dragged);
			});
		};
	}

	/** Starts dragging the splitter under a slot, which takes height from the slot below it or gives it some. */
	startSlotResize(side: Side, column: number, slot: number): (distance: number) => void {
		const heights = slotHeights(this.screen[side][column], this.height);
		const least = SLOT_MIN_HEIGHT - heights[slot];
		const most = heights[slot + 1] - SLOT_MIN_HEIGHT;
		return (distance) => {
			const moved = Math.max(least, Math.min(most, distance));
			this.edit((next) => {
				const { slots } = next[side][column];
				heights.forEach((height, i) => (slots[i].height = height));
				slots[slot].height += moved;
				slots[slot + 1].height -= moved;
				rememberHeights(next, next[side][column]);
			});
		};
	}

	resetColumn(side: Side, index: number): void {
		this.edit((next) => {
			const column = next[side][index];
			column.width = columnWidth(column, 'width');
			const panes = column.slots.flatMap((slot) => slot.panes);
			setPaneSize(next, panes, 'width');
		});
		this.save();
	}

	/** Divides the height of the slots above and below a splitter as it is when they are new. */
	resetSlots(side: Side, column: number, slot: number): void {
		this.edit((next) => {
			const { slots } = next[side][column];
			setPaneSize(next, [...slots[slot].panes, ...slots[slot + 1].panes], 'height');
			shareHeight(slots[slot], slots[slot + 1]);
		});
		this.save();
	}

	save(): void {
		try {
			localStorage.setItem(LAYOUT_STORAGE_KEY, JSON.stringify(this.arrangement));
		} catch {
			// ignore storage errors
		}
	}

	/**
	 * Changes sizes in the user's own arrangement. Its columns and slots are numbered as those on screen:
	 * folding for a narrow window only takes away the columns nearest the 3D view.
	 */
	private edit(change: (next: Arrangement) => void): void {
		const next = structuredClone(this.arrangement);
		change(next);
		this.arrangement = next;
	}
}

export const workspaceLayout = new WorkspaceLayout();
