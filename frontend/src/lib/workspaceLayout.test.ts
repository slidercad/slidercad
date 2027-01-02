import { beforeEach, describe, expect, it } from 'vitest';
import { columnOf, DEFAULT_ARRANGEMENT, PANE_IDS, type PaneId } from './layout';
import { TABBED_ARRANGEMENT } from './testing/arrangements';
import { workspaceLayout } from './workspaceLayout.svelte';

const widths = () => workspaceLayout.grid.templateColumns.match(/\d{3}px/g)?.map(parseFloat);
const resizeColumn = (side: 'left' | 'right', distance: number) => workspaceLayout.startColumnResize(side, 0)(distance);

describe('the width of a pane that is moved', () => {
	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		workspaceLayout.show('params');
	});

	it('is the one it had, once it has a column to itself again', () => {
		resizeColumn('left', 70);
		expect(widths()).toEqual([350, 320]);
		workspaceLayout.move(['explorer'], { place: 'tab', pane: 'readme' });
		workspaceLayout.move(['explorer'], { place: 'column', side: 'left' });
		expect(widths()).toEqual([350, 320]);
	});

	it('does not change while it is behind the tab that is resized', () => {
		resizeColumn('left', 70);
		workspaceLayout.move(['explorer'], { place: 'tab', pane: 'readme' });
		workspaceLayout.show('params');
		resizeColumn('right', -200);
		workspaceLayout.move(['explorer'], { place: 'column', side: 'left' });
		expect(widths()).toEqual([350, 520]);
	});

	it('is not lost to a move while the window is too narrow for it', () => {
		resizeColumn('left', 70);
		resizeColumn('right', -130);
		workspaceLayout.width = 1400;
		workspaceLayout.move(['readme'], { place: 'column', side: 'right' });
		expect(widths()![0]).toBeLessThan(350);
		workspaceLayout.move(['readme'], { place: 'tab', pane: 'params' });
		expect(widths()).toEqual([350, 450]);
	});

	it('is the one it started with after a double-click on its splitter', () => {
		resizeColumn('left', 70);
		workspaceLayout.resetColumn('left', 0);
		workspaceLayout.move(['explorer'], { place: 'column', side: 'right' });
		expect(columnOf(workspaceLayout.arrangement, 'explorer').width).toBe(280);
	});
});

describe('the height of a pane that is moved', () => {
	it('is half of the slot it is dropped on, whatever it had before', () => {
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		const drop = () => workspaceLayout.move(['explorer'], { place: 'above', pane: 'params' });
		const height = () => workspaceLayout.placementOf('explorer').height;
		drop();
		expect(height()).toBe(450);
		workspaceLayout.startSlotResize('right', 0, 0)(150);
		expect(height()).toBe(600);
		workspaceLayout.move(['explorer'], { place: 'column', side: 'left' });
		drop();
		expect(height()).toBe(450);

		workspaceLayout.startSlotResize('right', 0, 0)(150);
		workspaceLayout.resetSlots('right', 0, 0);
		expect(height()).toBe(450);
	});
});

describe('collapsing', () => {
	const collapsed = () => PANE_IDS.filter((pane) => workspaceLayout.isCollapsed(pane));
	const height = (pane: PaneId) => workspaceLayout.placementOf(pane).height;

	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		workspaceLayout.show('params');
	});

	it('takes a column off the screen, and opens all of it with the pane asked for in front', () => {
		workspaceLayout.move(['explorer'], { place: 'above', pane: 'params' });
		expect(PANE_IDS.map((pane) => workspaceLayout.isAtTop(pane))).toEqual([true, false, false, false]);
		workspaceLayout.collapseColumn('explorer');
		expect(widths()).toBeUndefined();
		expect(collapsed()).toEqual(['explorer', 'params', 'readme', 'variables']);

		workspaceLayout.show('readme');
		expect(collapsed()).toEqual(['variables']);
		expect(PANE_IDS.filter((pane) => workspaceLayout.isOnScreen(pane))).toEqual(['explorer', 'readme']);
	});

	it('leaves a pane that was collapsed before its column out when that opens', () => {
		workspaceLayout.move(['explorer'], { place: 'above', pane: 'params' });
		workspaceLayout.collapse(['readme']);
		workspaceLayout.collapseColumn('params');
		workspaceLayout.show('params');
		expect(collapsed()).toEqual(['readme', 'variables']);
	});

	it('leaves the other column at the same side, unless a narrow window folds them into one', () => {
		workspaceLayout.move(['readme'], { place: 'column', side: 'right' });
		workspaceLayout.collapseColumn('readme');
		expect(collapsed()).toEqual(['readme', 'variables']);
		workspaceLayout.show('readme');
		workspaceLayout.width = 1000;
		workspaceLayout.collapseColumn('readme');
		expect(collapsed()).toEqual(['params', 'readme', 'variables']);
	});

	it('takes every pane off the screen, and opens those that were on it', () => {
		workspaceLayout.collapse(['readme']);
		workspaceLayout.toggleAll();
		expect(collapsed()).toEqual(['explorer', 'params', 'readme', 'variables']);
		workspaceLayout.toggleAll();
		expect(collapsed()).toEqual(['readme', 'variables']);

		// From the dock, one column at a time.
		workspaceLayout.toggleAll();
		workspaceLayout.show('params');
		expect(collapsed()).toEqual(['explorer', 'readme', 'variables']);
	});

	it('takes one tab off the screen and leaves the others at the size they had', () => {
		resizeColumn('right', -80);
		workspaceLayout.show('readme');
		workspaceLayout.collapse(['readme']);
		expect(widths()).toEqual([280, 400]);
		expect(collapsed()).toEqual(['readme', 'variables']);
		expect(workspaceLayout.isOnScreen('params')).toBe(true);
		expect(workspaceLayout.tabsWith('params')).toEqual(['params']);

		workspaceLayout.show('readme');
		expect(widths()).toEqual([280, 400]);
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
		expect(workspaceLayout.tabsWith('params')).toEqual(['params', 'readme']);
	});

	it('ends for a tab dropped beside the one it was next to, which it goes in front of', () => {
		workspaceLayout.collapse(['readme']);
		workspaceLayout.move(['readme'], { place: 'tab', pane: 'params', before: true });
		expect(workspaceLayout.tabsWith('params')).toEqual(['readme', 'params']);
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
	});

	it('ends for what is dropped back on screen, with the same tab in front', () => {
		workspaceLayout.show('readme');
		workspaceLayout.collapse(['params', 'readme']);
		workspaceLayout.move(['params', 'readme'], { place: 'below', pane: 'explorer' });
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
		expect(workspaceLayout.tabsWith('readme')).toEqual(['params', 'readme']);

		workspaceLayout.collapse(['params', 'readme']);
		workspaceLayout.move(['params'], { place: 'column', side: 'right' });
		expect(workspaceLayout.isOnScreen('params')).toBe(true);
		expect(collapsed()).toEqual(['readme', 'variables']);
	});

	it('gives a slot back the height it had, whatever was resized meanwhile', () => {
		workspaceLayout.move(['explorer'], { place: 'above', pane: 'params' });
		workspaceLayout.move(['readme'], { place: 'below', pane: 'params' });
		workspaceLayout.startSlotResize('right', 0, 0)(-150);
		expect(height('explorer')).toBeCloseTo(299, -1);
		workspaceLayout.collapse(['explorer']);
		workspaceLayout.startSlotResize('right', 0, 0)(100);
		workspaceLayout.show('explorer');
		expect(height('explorer')).toBeCloseTo(299, -1);
	});

	it('leaves the right column to resize when another is collapsed before it', () => {
		workspaceLayout.move(['readme'], { place: 'column', side: 'right' });
		workspaceLayout.collapse(['params']);
		resizeColumn('right', -40);
		expect(widths()).toEqual([280, 400]);
		workspaceLayout.show('params');
		expect(widths()).toEqual([280, 400, 320]);
	});
});

describe('the dock', () => {
	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		workspaceLayout.dockOrder = ['explorer', 'params', 'readme'];
	});

	/** What must stay the same in the dock when panes are only collapsed: its order, and with that its shortcuts. */
	const dock = () => ({
		icons: workspaceLayout.dockIcons,
		groups: workspaceLayout.dockIconGroups,
		resting: workspaceLayout.dockGroups(),
	});
	const collapsed = () => PANE_IDS.filter((pane) => workspaceLayout.isCollapsed(pane));

	it('groups the tabs of a slot, also while any or all of them are collapsed', () => {
		const expectGrouped = () => {
			expect(workspaceLayout.dockGroupOf('params')).toEqual(['params', 'readme']);
			expect(workspaceLayout.dockGroupOf('readme')).toEqual(['params', 'readme']);
			expect(workspaceLayout.dockGroupOf('explorer')).toEqual(['explorer']);
		};
		expectGrouped();
		workspaceLayout.collapse(['readme']);
		expectGrouped();
		workspaceLayout.collapse(['params']);
		expectGrouped();
		workspaceLayout.show('params');
		workspaceLayout.show('readme');
		workspaceLayout.collapse(['params', 'readme']);
		expectGrouped();
	});

	describe.each<{ order: PaneId[] }>([
		{ order: ['explorer', 'params', 'readme'] },
		{ order: ['params', 'explorer', 'readme'] },
	])('in the order $order', ({ order }) => {
		beforeEach(() => {
			workspaceLayout.dockOrder = order;
		});

		it.each<PaneId>(['params', 'readme'])(
			'stays as it is when a column of separate slots collapses and its %s icon opens it all',
			(clicked) => {
				workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
				const before = dock();
				expect(before.icons).toEqual(order);
				expect(before.groups).toEqual(order.map((pane) => [pane]));

				workspaceLayout.collapseColumn('params');
				expect(collapsed()).toEqual(['params', 'readme', 'variables']);
				expect(dock()).toEqual(before);
				workspaceLayout.show(clicked);
				expect(collapsed()).toEqual(['variables']);
				expect(dock()).toEqual(before);
			},
		);

		it.each([
			{ name: 'separate slots', arrangement: DEFAULT_ARRANGEMENT },
			{ name: 'tabs', arrangement: TABBED_ARRANGEMENT },
		])('stays as it is when every column collapses and opens again, with $name', ({ arrangement }) => {
			workspaceLayout.setArrangement(arrangement);
			const before = dock();
			workspaceLayout.toggleAll();
			expect(collapsed()).toEqual(PANE_IDS);
			expect(dock()).toEqual(before);
			workspaceLayout.toggleAll();
			expect(collapsed()).toEqual(['variables']);
			expect(dock()).toEqual(before);
		});

		it.each<{ first: PaneId[] }>([{ first: [] }, { first: ['readme'] }, { first: ['params'] }])(
			'groups only the tabs of a collapsed column that has another slot, with $first collapsed before it',
			({ first }) => {
				workspaceLayout.move(['explorer'], { place: 'above', pane: 'params' });
				const before = dock();
				expect(before.groups).toHaveLength(2);
				expect(before.groups).toContainEqual(['params', 'readme']);
				expect(before.groups).toContainEqual(['explorer']);

				if (first.length > 0) workspaceLayout.collapse(first);
				expect(dock()).toEqual(before);
				workspaceLayout.collapseColumn('explorer');
				expect(collapsed()).toEqual(PANE_IDS);
				expect(dock()).toEqual(before);
				workspaceLayout.show('explorer');
				expect(collapsed()).toEqual([...first, 'variables']);
				expect(dock()).toEqual(before);
			},
		);
	});

	it('groups what a narrow window folds into tabs only while that is on screen', () => {
		workspaceLayout.move(['readme'], { place: 'column', side: 'right' });
		workspaceLayout.dockOrder = ['params', 'explorer', 'readme'];
		const apart = [['params'], ['explorer'], ['readme']];
		const folded = [['params', 'readme'], ['explorer']];
		expect(workspaceLayout.dockIconGroups).toEqual(apart);
		workspaceLayout.width = 1000;
		expect(workspaceLayout.tabsWith('params')).toEqual(['params', 'readme']);
		expect(workspaceLayout.dockIconGroups).toEqual(folded);

		workspaceLayout.collapseColumn('params');
		expect(collapsed()).toEqual(['params', 'readme', 'variables']);
		expect(workspaceLayout.dockIconGroups).toEqual(apart);
		workspaceLayout.show('readme');
		expect(collapsed()).toEqual(['variables']);
		expect(workspaceLayout.dockIconGroups).toEqual(folded);
	});

	it('keeps grouped icons contiguous in dockIcons even when dockOrder puts another icon between them', () => {
		workspaceLayout.dockOrder = ['params', 'explorer', 'readme'];
		expect(workspaceLayout.dockIcons).toEqual(['params', 'readme', 'explorer']);
		expect(workspaceLayout.dockGroups()).toEqual([['params', 'readme'], ['explorer']]);
	});
});

describe('a stacked pane', () => {
	it('has another slot on screen above or below it', () => {
		workspaceLayout.width = 1600;
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
		const stacked = () => PANE_IDS.filter((pane) => workspaceLayout.isStacked(pane));
		expect(stacked()).toEqual(['params', 'readme']);
		workspaceLayout.collapse(['readme']);
		expect(stacked()).toEqual([]);
	});
});

describe('a drag', () => {
	const dock = { area: { left: -36, top: 0, width: 36, height: 901 }, icons: [], isSource: false };
	const dragTo = (pane: PaneId, x: number, y: number) => workspaceLayout.dragTo([pane], x, y, [], dock);

	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		workspaceLayout.show('params');
	});

	/** Everything that places the panes on screen and in the dock. */
	const shown = () => ({
		grid: workspaceLayout.grid,
		panes: PANE_IDS.map((pane) => [
			workspaceLayout.tabsWith(pane),
			workspaceLayout.placementOf(pane),
			workspaceLayout.isCollapsed(pane),
			workspaceLayout.isOnScreen(pane),
			workspaceLayout.dockGroupOf(pane),
		]),
		dockIcons: workspaceLayout.dockIcons,
	});
	const area = () => {
		const drop = workspaceLayout.drag?.drop;
		return drop && 'area' in drop ? drop.area : undefined;
	};

	it('leaves every pane where it is until it ends, and lights up where the dragged one would go', () => {
		const before = shown();
		for (const [x, y, landing] of [
			[100, 60, { left: 0, top: 0, width: 280, height: 6 }],
			[100, 450, { left: 0, top: 0, width: 280, height: 901 }],
			[100, 850, { left: 0, top: 895, width: 280, height: 6 }],
			[5, 450, { left: 0, top: 0, width: 6, height: 901 }],
			[300, 450, { left: 281, top: 0, width: 6, height: 901 }],
			[1400, 450, undefined],
			[-10, 450, dock.area],
		] as const) {
			dragTo('params', x, y);
			expect(area(), `${x}, ${y}`).toEqual(landing);
			expect(shown(), `${x}, ${y}`).toEqual(before);
		}
		workspaceLayout.endDrag(true);
		expect(workspaceLayout.arrangement).toBe(TABBED_ARRANGEMENT);
		expect(shown()).toEqual(before);
	});

	it('lays the panes out anew once it ends', () => {
		dragTo('readme', 100, 850);
		workspaceLayout.endDrag();
		expect(workspaceLayout.grid.panes.explorer).toMatchObject({ column: 1, height: 450 });
		expect(workspaceLayout.grid.panes.readme).toMatchObject({ column: 1, top: 451 });
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);

		dragTo('readme', -10, 450);
		expect(workspaceLayout.isCollapsed('readme')).toBe(false);
		workspaceLayout.endDrag();
		expect(workspaceLayout.isCollapsed('readme')).toBe(true);
	});

	it('shows another order of the tabs in a slot at once, with the same one in front', () => {
		const tabs = (['params', 'readme'] as const).map((pane, i) => ({
			pane,
			area: { left: 1292 + i * 92, top: 8, width: 80, height: 24 },
		}));
		workspaceLayout.dragTo(['readme'], 1300, 10, tabs, dock);
		expect(workspaceLayout.isTabReorder).toBe(true);
		expect(workspaceLayout.tabsWith('params')).toEqual(['readme', 'params']);
		expect(workspaceLayout.isOnScreen('params')).toBe(true);
		workspaceLayout.dragTo(['readme'], 100, 10, tabs, dock);
		expect(workspaceLayout.isTabReorder).toBe(false);
		expect(workspaceLayout.tabsWith('params')).toEqual(['params', 'readme']);
		workspaceLayout.endDrag(true);
	});

	it('shows another order of the icons in the dock at once, which drags no pane', () => {
		workspaceLayout.dockOrder = ['explorer', 'params', 'readme'];
		const icons = (['explorer', 'params', 'readme'] as const).map((pane, i) => ({
			pane,
			area: { left: -32, top: 5 + i * 28, width: 26, height: 26 },
		}));
		const source = { ...dock, icons, groups: workspaceLayout.dockGroups(), isSource: true };
		workspaceLayout.dragTo(['explorer'], -20, 80, [], source);
		expect(workspaceLayout.dockIcons).toEqual(['params', 'readme', 'explorer']);
		expect(workspaceLayout.isDraggingPane('explorer')).toBe(false);
		workspaceLayout.dragTo(['explorer'], 1400, 450, [], source);
		expect(workspaceLayout.dockIcons).toEqual(['explorer', 'params', 'readme']);
		expect(workspaceLayout.isDraggingPane('explorer')).toBe(true);
		workspaceLayout.endDrag(true);
		expect(workspaceLayout.isDraggingPane('explorer')).toBe(false);
	});

	it('of a group of icons drags no pane, also over the workspace', () => {
		const source = { ...dock, groups: workspaceLayout.dockGroups(), isSource: true, groupOnly: true };
		workspaceLayout.dragTo(['explorer', 'readme'], 100, 450, [], source);
		expect(workspaceLayout.drag?.drop).toBeNull();
		expect(workspaceLayout.isDraggingPane('explorer')).toBe(false);
		workspaceLayout.endDrag(true);
	});

	it('is replaced only when it would end elsewhere', () => {
		dragTo('readme', 100, 850);
		const { drag } = workspaceLayout;
		dragTo('readme', 110, 840);
		expect(workspaceLayout.drag).toBe(drag);
		expect(workspaceLayout.pointer).toEqual({ x: 110, y: 840 });
		workspaceLayout.endDrag(true);
	});
});
