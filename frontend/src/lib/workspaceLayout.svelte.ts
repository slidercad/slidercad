import {
	arrangementOnScreen,
	collapsedSlots,
	columnMaxWidth,
	columnOf,
	columnWidth,
	DEFAULT_ARRANGEMENT,
	LAYOUTS,
	moveFromScreen,
	moveOptions,
	parseArrangement,
	sameArrangement,
	sideOf,
	SLOT_MIN_HEIGHT,
	slotHeights,
	slotOf,
	sum,
	workspaceGrid,
	type Arrangement,
	type Column,
	type Destination,
	type IconPlace,
	type MoveOption,
	type PaneId,
	type Placement,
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

/** A pane being dragged by its header or icon, or a slot's panes by their box: where the pointer is in the workspace, and what a drop there does. */
interface PaneDrag {
	panes: PaneId[];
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
		return slotOf(this.isCollapsed(pane) ? this.arrangement : this.screen, pane).panes;
	}

	sideOf(pane: PaneId): Side {
		return sideOf(this.arrangement, pane);
	}

	/**
	 * Where a pane is in the grid. One that is collapsed is laid out over the 3D view, unseen, at about the
	 * size it had, which keeps its scroll position.
	 */
	placementOf(pane: PaneId): Placement {
		const onScreen = this.grid.panes[pane];
		if (onScreen) return onScreen;
		const column = columnOf(this.arrangement, pane);
		const slot = column.slots.indexOf(slotOf(this.arrangement, pane));
		return { ...this.grid.viewport, width: column.width, height: slotHeights(column, this.height)[slot] };
	}

	/** The pane shown in the slot this one is in, when that is not collapsed. */
	frontOf(pane: PaneId): PaneId {
		const tabs = this.tabsWith(pane);
		return this.shown.find((other) => tabs.includes(other)) ?? pane;
	}

	/** Whether a pane is on screen, rather than collapsed or behind another in its slot. */
	isOnScreen(pane: PaneId): boolean {
		return !this.isCollapsed(pane) && this.frontOf(pane) === pane;
	}

	/** Brings a pane to the front of its slot, which stays collapsed if it is. */
	bringToFront(pane: PaneId): void {
		this.shown = [pane, ...this.shown.filter((other) => other !== pane)];
	}

	/** Puts a pane on screen: in front of its slot, which opens if it is collapsed. */
	show(pane: PaneId): void {
		this.bringToFront(pane);
		if (!this.isCollapsed(pane)) return;
		this.edit((next) => delete slotOf(next, pane).collapsed);
		this.save();
	}

	isCollapsed(pane: PaneId): boolean {
		return slotOf(this.arrangement, pane).collapsed === true;
	}

	/** Collapses the slot a pane is in, with all its tabs, to a box of icons at its side of the window. */
	collapse(pane: PaneId): void {
		const panes = this.tabsWith(pane);
		this.edit((next) => {
			for (const each of panes) slotOf(next, each).collapsed = true;
		});
		this.save();
	}

	/** The panes of each slot collapsed on a side, in the order of their icons. */
	collapsedSlots(side: Side): PaneId[][] {
		return collapsedSlots(this.arrangement, side);
	}

	/** Whether the workspace reaches the window's bottom right corner, where the resize grip is. */
	hasWindowCorner = $derived(this.collapsedSlots('right').length === 0);

	/** Puts the panes where one of the title bar layouts has them, at the sizes it starts with. */
	setArrangement(arrangement: Arrangement): void {
		this.arrangement = arrangement;
		this.save();
	}

	moveOptions(pane: PaneId): MoveOption[] {
		return moveOptions(this.screen, pane, this.width);
	}

	/**
	 * Moves a pane, or all those of a slot, from where they are on screen or their icons. They go in front of
	 * the slot they join, unless only the order of its tabs changes.
	 */
	move(moved: PaneId[], to: Destination | IconPlace): void {
		const reorders = to.place === 'tab' && this.tabsWith(moved[0]).includes(to.pane);
		this.setArrangement(moveFromScreen(this.arrangement, moved, to, this.width));
		if (!reorders) this.bringToFront(this.shown.find((pane) => moved.includes(pane))!);
	}

	drag = $state.raw<PaneDrag | null>(null);

	/** Drags panes to a point in the workspace. `tabs` and `icons` are where they are on screen. They stay put until `endDrag`. */
	dragTo(panes: PaneId[], x: number, y: number, tabs: TabArea[], icons: TabArea[]): void {
		this.drag = { panes, x, y, drop: dropAt(this.arrangement, panes, x, y, this, tabs, icons) };
	}

	/** Lets go of the dragged panes, or with `cancel` puts them back. */
	endDrag(cancel = false): void {
		const { drag } = this;
		this.drag = null;
		if (drag?.drop && !cancel) this.move(drag.panes, drag.drop.to);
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
				for (const shown of [...screen.left, ...screen.right]) ownColumn(next, shown).width = shown.width;
				ownColumn(next, column).width = dragged;
				next.widths = { ...next.widths, ...Object.fromEntries(resized.map((pane) => [pane, dragged])) };
			});
		};
	}

	/** Starts dragging the splitter under a slot, which takes height from the slot below it or gives it some. */
	startSlotResize(side: Side, column: number, slot: number): (distance: number) => void {
		const { slots } = this.screen[side][column];
		const heights = slotHeights(this.screen[side][column], this.height);
		// Heights stay on the scale they had, to compare with those of slots that are collapsed.
		const scale = sum(slots.map(({ height }) => height)) / sum(heights);
		const least = SLOT_MIN_HEIGHT - heights[slot];
		const most = heights[slot + 1] - SLOT_MIN_HEIGHT;
		return (distance) => {
			const moved = Math.max(least, Math.min(most, distance));
			this.edit((next) => {
				const dragged = [...heights];
				dragged[slot] += moved;
				dragged[slot + 1] -= moved;
				slots.forEach(({ panes }, i) => (slotOf(next, panes[0]).height = dragged[i] * scale));
			});
		};
	}

	resetColumn(side: Side, index: number): void {
		this.edit((next) => {
			const column = ownColumn(next, this.screen[side][index]);
			column.width = columnWidth(column, 'width');
			for (const pane of column.slots.flatMap((slot) => slot.panes)) delete next.widths?.[pane];
		});
		this.save();
	}

	/** Divides the height of the slots above and below a splitter evenly, as when one is dropped on the other. */
	resetSlots(side: Side, column: number, slot: number): void {
		this.edit((next) => {
			const [upper, lower] = this.screen[side][column].slots
				.slice(slot, slot + 2)
				.map(({ panes }) => slotOf(next, panes[0]));
			upper.height = lower.height = (upper.height + lower.height) / 2;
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

	/** Changes sizes or what is collapsed in the user's own arrangement. */
	private edit(change: (next: Arrangement) => void): void {
		const next = structuredClone(this.arrangement);
		change(next);
		this.arrangement = next;
	}
}

/**
 * The user's own column for one on screen, where others may be missing. The first pane of a slot on
 * screen is always its own: any that a narrow window folds into it come after.
 */
function ownColumn(arrangement: Arrangement, { slots }: Column): Column {
	return columnOf(arrangement, slots[0].panes[0]);
}

export const workspaceLayout = new WorkspaceLayout();
