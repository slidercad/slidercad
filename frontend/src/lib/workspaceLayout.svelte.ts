import {
	arrangementOnScreen,
	collapsePanes,
	columnMaxWidth,
	columnOf,
	columnWidth,
	isCollapsed,
	moveFromScreen,
	openPanes,
	PANE_IDS,
	panesOf,
	parseArrangement,
	sideOf,
	SLOT_MIN_HEIGHT,
	slotHeights,
	slotOf,
	sum,
	workspaceGrid,
	type Arrangement,
	type Column,
	type Destination,
	type PaneId,
	type Placement,
	type Side,
} from './layout';
import { dropAt, type Dock, type Drop, type TabArea } from './paneDrop';
import { readStored, writeStored } from './storage';

const LAYOUT_STORAGE_KEY = 'slidercad-layout';
const DOCK_STORAGE_KEY = 'slidercad-dock';

/** The order of the icons in the dock: as the user put them, then any pane that is new since. */
function loadDockOrder(): PaneId[] {
	let saved: unknown;
	try {
		saved = JSON.parse(readStored(DOCK_STORAGE_KEY) ?? '[]');
	} catch {
		// The usual order will do.
	}
	const known = Array.isArray(saved) ? saved.filter((pane): pane is PaneId => PANE_IDS.includes(pane as PaneId)) : [];
	return [...new Set([...known, ...PANE_IDS])];
}

/** A pane being dragged by its tab or icon, or all those of a slot by their header, and what a drop now does. */
interface PaneDrag {
	panes: PaneId[];
	drop: Drop | null;
	/** Whether it began on an icon in the dock. */
	fromDock?: boolean;
	/** Whether it is a whole group of icons, which only moves within the dock. */
	groupOnly?: boolean;
}

/** The workspace's panes and their sizes. Kept per machine in localStorage, not in settings. */
class WorkspaceLayout {
	/** As the user arranged it. Replaced whole, never changed in place. */
	arrangement = $state.raw<Arrangement>(parseArrangement(readStored(LAYOUT_STORAGE_KEY)));
	/** Every pane, in the order of their icons in the dock. It is no part of a layout, so that they stay put. */
	dockOrder = $state.raw<PaneId[]>(loadDockOrder());
	/** Every pane, the last one shown first. Of the panes in a slot, the earliest here is in front. */
	private shown = $state.raw<PaneId[]>(['params', 'explorer', 'agent', 'readme', 'terminal', 'git']);
	width = $state(1200);
	height = $state(760);

	drag = $state.raw<PaneDrag | null>(null);
	/** Where the pointer is in the workspace during a drag. */
	pointer = $state.raw({ x: 0, y: 0 });

	/** The panes as a drag that only puts the tabs of a slot in another order would leave them. */
	private reordered = $derived.by(() => {
		const drop = this.drag?.drop;
		return drop?.to.place === 'tab' && 'arrangement' in drop && !drop.area ? drop.arrangement : null;
	});
	/** What to show: the panes as the user has them. During a drag only tabs change their order within a slot. */
	private view = $derived(this.reordered ?? this.arrangement);
	/** That, as the window has room for it. */
	private screen = $derived(arrangementOnScreen(this.view, this.width));
	grid = $derived(workspaceGrid(this.screen, this.height));

	/** The panes that share a slot with this one, itself included: more than one makes them tabs. */
	tabsWith(pane: PaneId): PaneId[] {
		return slotOf(this.isCollapsed(pane) ? this.view : this.screen, pane).panes;
	}

	sideOf(pane: PaneId): Side {
		return sideOf(this.view, pane);
	}

	/**
	 * Where a pane is in the grid. One that is collapsed is laid out over the 3D view, unseen, at about the
	 * size it had, which keeps its scroll position.
	 */
	placementOf(pane: PaneId): Placement {
		const onScreen = this.grid.panes[pane];
		if (onScreen) return onScreen;
		const column = columnOf(this.view, pane);
		const slot = column.slots.indexOf(slotOf(this.view, pane));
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

	/** Whether a drag puts the tabs of a slot in another order, which shows at once. */
	get isTabReorder(): boolean {
		return this.reordered !== null;
	}

	/** Whether a pane is being dragged, unless that only moves its icon in the dock. */
	isDraggingPane(pane: PaneId): boolean {
		if (!this.drag?.panes.includes(pane) || this.drag.groupOnly) return false;
		return !(this.drag.fromDock && this.pointer.x < 0);
	}

	/** Whether all the panes that share a slot with this one are being dragged, itself included. */
	isDraggingSlot(pane: PaneId): boolean {
		return this.tabsWith(pane).every((tab) => this.isDraggingPane(tab));
	}

	/** Brings a pane to the front of its slot. What is collapsed stays so. */
	bringToFront(pane: PaneId): void {
		this.shown = inFront(this.shown, [pane]);
	}

	/**
	 * What `show` last put on screen, in a new object each time. That is a pane the user opened, not one that
	 * came out along with it or from behind another's tab.
	 */
	opened = $state.raw<{ pane: PaneId } | null>(null);

	/** Puts a pane on screen: in front of its slot, and opened with its group if it is collapsed. */
	show(pane: PaneId): void {
		this.bringToFront(pane);
		if (this.isCollapsed(pane)) this.setArrangement(openPanes(this.arrangement, [pane]));
		this.opened = { pane };
	}

	isCollapsed(pane: PaneId): boolean {
		return isCollapsed(this.view, pane);
	}

	/**
	 * The panes grouped with this one in the dock, itself included: those collapsed together so they open as
	 * one, or those sharing its slot (including any that are collapsed), plus any folded into that slot by a
	 * narrow window.
	 */
	dockGroupOf(pane: PaneId): PaneId[] {
		const collapsed = this.view.collapsedGroups?.find((group) => group.length > 1 && group.includes(pane));
		if (collapsed) return collapsed;
		const inMultiCollapsed = (other: PaneId) =>
			this.view.collapsedGroups?.some((group) => group.length > 1 && group.includes(other)) ?? false;
		const baseSlot = slotOf(this.view, pane).panes;
		const screenSlot = baseSlot.flatMap((member) =>
			this.isCollapsed(member) ? [] : slotOf(this.screen, member).panes,
		);
		const members = new Set<PaneId>([...baseSlot, ...screenSlot]);
		for (const member of [...members]) {
			for (const peer of slotOf(this.view, member).panes) members.add(peer);
		}
		return [...members].filter((other) => !inMultiCollapsed(other));
	}

	/** Collapses panes together, which leaves their room to those beside them. */
	collapse(panes: PaneId[]): void {
		this.setArrangement(collapsePanes(this.arrangement, panes));
	}

	/** Whether a pane is in the highest slot of its column on screen, whose header has the column's button. */
	isAtTop(pane: PaneId): boolean {
		return this.grid.panes[pane]?.top === 0;
	}

	/** Whether a pane's column on screen has other slots above or below its own. */
	isStacked(pane: PaneId): boolean {
		return !this.isCollapsed(pane) && columnOf(this.screen, pane).slots.length > 1;
	}

	/** Collapses every pane in the column that this one is in on screen. */
	collapseColumn(pane: PaneId): void {
		this.collapse(panesIn(columnOf(this.screen, pane)));
	}

	/** Whether any pane is on screen beside the 3D view. */
	anyOnScreen = $derived(panesOf(this.screen).length > 0);
	/** What toggleAll last collapsed, which is what it opens again. */
	private collapsedByToggle: PaneId[] = PANE_IDS;

	/** Collapses every column that is on screen, or opens them again once none is. */
	toggleAll(): void {
		if (this.anyOnScreen) {
			const columns = [...this.screen.left, ...this.screen.right].map(panesIn);
			this.collapsedByToggle = columns.flat();
			this.setArrangement(columns.reduce(collapsePanes, this.arrangement));
		} else {
			this.setArrangement(openPanes(this.arrangement, this.collapsedByToggle));
		}
	}

	/** Puts the panes where another arrangement has them, at its sizes. */
	setArrangement(arrangement: Arrangement): void {
		this.arrangement = arrangement;
		this.save();
	}

	/**
	 * Moves a pane, or all those of a slot, from where they are on screen or their icons. They go in front of
	 * the slot they join, unless only the order of its tabs changes.
	 */
	move(moved: PaneId[], to: Destination): void {
		const reorders = to.place === 'tab' && !this.isCollapsed(moved[0]) && this.tabsWith(moved[0]).includes(to.pane);
		this.setArrangement(moveFromScreen(this.arrangement, moved, to, this.width));
		if (!reorders) this.shown = inFront(this.shown, moved);
	}

	/** Partitions `order` into contiguous dock groups, keeping each group's members in their order there. */
	private partitionDock(order: PaneId[]): PaneId[][] {
		const groups: PaneId[][] = [];
		const placed = new Set<PaneId>();
		for (const pane of order) {
			if (placed.has(pane)) continue;
			const members = this.dockGroupOf(pane);
			const group = order.filter((other) => members.includes(other) && !placed.has(other));
			for (const member of group) placed.add(member);
			groups.push(group);
		}
		return groups;
	}

	/** The dock icons partitioned into contiguous groups, keeping each group's members in their dock order. */
	private groupedDockOrder = $derived(this.partitionDock(this.dockOrder));

	/** The dock's contiguous icon groups in visual order, including any live drag reorder. */
	dockIconGroups = $derived(
		this.drag?.drop?.to.place === 'icon' ? this.partitionDock(this.drag.drop.to.order) : this.groupedDockOrder,
	);

	/** The icons in the dock from the top, with grouped panes kept together and any dragged icon where it would go. */
	dockIcons = $derived(this.dockIconGroups.flat());

	/** The dock's contiguous icon groups, in their current visual order. */
	dockGroups(): PaneId[][] {
		return this.groupedDockOrder;
	}

	/** Drags panes to a point in the workspace. `tabs` and `dock` are where those were before the drag. */
	dragTo(panes: PaneId[], x: number, y: number, tabs: TabArea[], dock: Dock): void {
		this.pointer = { x, y };
		const drop = dropAt(this.arrangement, panes, x, y, this, tabs, dock);
		// What a drop does is replaced only when that changes, and the pointer at every move.
		if (!this.drag || JSON.stringify(drop?.to) !== JSON.stringify(this.drag.drop?.to)) {
			this.drag = { panes, drop, fromDock: dock.isSource, groupOnly: dock.groupOnly };
		}
	}

	/** Lets go of the dragged panes, or with `cancel` puts them back. */
	endDrag(cancel = false): void {
		const { drag } = this;
		this.drag = null;
		if (!drag?.drop || cancel) return;
		const { to } = drag.drop;
		if (to.place === 'dock') {
			this.collapse(drag.panes);
		} else if (to.place === 'icon') {
			this.dockOrder = to.order;
			writeStored(DOCK_STORAGE_KEY, JSON.stringify(to.order));
		} else {
			this.move(drag.panes, to);
		}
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
		writeStored(LAYOUT_STORAGE_KEY, JSON.stringify(this.arrangement));
	}

	/** Changes sizes in the user's own arrangement. */
	private edit(change: (next: Arrangement) => void): void {
		const next = structuredClone(this.arrangement);
		change(next);
		this.arrangement = next;
	}
}

function panesIn({ slots }: Column): PaneId[] {
	return slots.flatMap((slot) => slot.panes);
}

/** The panes last shown first, once those moved are shown. Of several, the one in front stays there. */
function inFront(shown: PaneId[], moved: PaneId[]): PaneId[] {
	const front = shown.find((pane) => moved.includes(pane))!;
	return [front, ...shown.filter((pane) => pane !== front)];
}

/**
 * The user's own column for one on screen, where others may be missing. The first pane of a slot on
 * screen is always its own: any that a narrow window folds into it come after.
 */
function ownColumn(arrangement: Arrangement, { slots }: Column): Column {
	return columnOf(arrangement, slots[0].panes[0]);
}

export const workspaceLayout = new WorkspaceLayout();
