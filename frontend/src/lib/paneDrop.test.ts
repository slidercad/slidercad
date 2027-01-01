import { describe, expect, it } from 'vitest';
import { collapsePanes, movePanes, type Arrangement, type PaneId } from './layout';
import { dropAt, type Dock, type Drop, type TabArea } from './paneDrop';
import { TABBED_ARRANGEMENT } from './testing/arrangements';

const WORKSPACE = { width: 1600, height: 900 };
const DOCK: Dock = { area: { left: -36, top: 0, width: 36, height: 900 }, icons: [], isSource: false };

const tab = (pane: PaneId, left: number, width: number): TabArea => ({
	pane,
	area: { left, top: 8, width, height: 24 },
});
const TABS = [tab('explorer', 12, 60), tab('params', 1292, 80), tab('readme', 1384, 50)];

/** Where a drop goes and what lights up. */
function landing(drop: Drop | null) {
	return drop && { to: drop.to, area: 'area' in drop ? drop.area : undefined };
}

function drop(pane: PaneId, x: number, y: number, from: Arrangement = TABBED_ARRANGEMENT, width = WORKSPACE.width) {
	return landing(dropAt(from, [pane], x, y, { ...WORKSPACE, width }, TABS, DOCK));
}

// The Explorer spans 0 to 280, and the parameters, with the README's tab, 1280 to 1600.
describe('dropAt', () => {
	it('gives a pane a column of its own on the half of the 3D view it is dropped on', () => {
		expect(drop('readme', 300, 450)).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 281, top: 0, width: 6, height: 900 },
		});
		expect(drop('readme', 1200, 450)).toEqual({
			to: { place: 'column', side: 'right' },
			area: { left: 1600 - 321 - 6, top: 0, width: 6, height: 900 },
		});
	});

	it('makes a new column at either side of another', () => {
		expect(drop('readme', 5, 450)).toEqual({
			to: { place: 'column', side: 'left', outside: 'explorer' },
			area: { left: 0, top: 0, width: 6, height: 900 },
		});
		expect(drop('readme', 275, 450)?.to).toEqual({ place: 'column', side: 'left' });
		expect(drop('explorer', 1595, 450)).toEqual({
			to: { place: 'column', side: 'right', outside: 'params' },
			area: { left: 1594, top: 0, width: 6, height: 900 },
		});
		const outermost = movePanes(TABBED_ARRANGEMENT, ['readme'], {
			place: 'column',
			side: 'left',
			outside: 'explorer',
		});
		expect(outermost.left.map((column) => column.slots[0].panes)).toEqual([['readme'], ['explorer']]);
	});

	it('lights up a new column by the columns as they are, also when the one that is dragged goes from there', () => {
		const outside = { place: 'column', side: 'left', outside: 'explorer' } as const;
		const two = movePanes(TABBED_ARRANGEMENT, ['readme'], outside);
		// The README is from 0 to 360, and the Explorer from 361 to 641.
		expect(drop('readme', 700, 450, two)).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 642, top: 0, width: 6, height: 900 },
		});
		expect(drop('params', 355, 450, two)).toEqual({
			to: outside,
			area: { left: 361, top: 0, width: 6, height: 900 },
		});
	});

	it('takes a tab in the middle, and splits the slot at its top and bottom', () => {
		// All of the Explorer or an edge of it, as it is now, though its column then gets wider for the parameters.
		const whole = { left: 0, top: 0, width: 280, height: 900 };
		expect(drop('params', 100, 450)).toEqual({ to: { place: 'tab', pane: 'explorer' }, area: whole });
		expect(drop('params', 100, 60)).toEqual({
			to: { place: 'above', pane: 'explorer' },
			area: { ...whole, height: 6 },
		});
		expect(drop('params', 100, 850)).toEqual({
			to: { place: 'below', pane: 'explorer' },
			area: { ...whole, top: 894, height: 6 },
		});
	});

	it('splits a slot only near its top and bottom, by a share of a low one, and under a header with tabs', () => {
		const ends = (pane: PaneId, x: number, from: Arrangement, top: number, bottom: number) => {
			const places = [top - 1, top + 1, bottom - 1, bottom + 1].map((y) => drop(pane, x, y, from)?.to.place);
			expect(places, `${top} to ${bottom}`).toEqual(['above', 'tab', 'tab', 'below']);
		};
		ends('params', 100, TABBED_ARRANGEMENT, 80, 820);
		ends('explorer', 1400, TABBED_ARRANGEMENT, 40 + 80, 820);
		// The Explorer from 0 to 200, over the AI Agent.
		const slots = [
			{ height: 200, panes: ['explorer' as const] },
			{ height: 699, panes: ['agent' as const] },
		];
		ends('params', 100, { ...TABBED_ARRANGEMENT, left: [{ width: 280, slots }] }, 40, 160);
	});

	it('changes from below to a tab to above on the way up a slot with only a title, and not back', () => {
		const places: (string | undefined)[] = [];
		for (let y = 899; y >= -10; y--) {
			const place = drop('params', 100, y)?.to.place;
			if (place !== places[places.length - 1]) places.push(place);
		}
		expect(places).toEqual(['below', 'tab', 'above']);
		expect(drop('params', 5, 10)?.to).toEqual({ place: 'column', side: 'left', outside: 'explorer' });
	});

	it('takes a tab between those in a header, and lights up a bar there', () => {
		const bar = (left: number) => ({ left, top: 8, width: 6, height: 24 });
		// The parameters' tab is from 1292 to 1372, and the README's from 1384 to 1434.
		expect(drop('explorer', 1285, 10)).toEqual({
			to: { place: 'tab', pane: 'params', before: true },
			area: bar(1283),
		});
		expect(drop('explorer', 1340, 10)).toEqual({
			to: { place: 'tab', pane: 'readme', before: true },
			area: bar(1375),
		});
		expect(drop('explorer', 1590, 10)).toEqual({
			to: { place: 'tab', pane: 'readme', before: false },
			area: bar(1437),
		});
	});

	it('puts the tabs of a slot in another order, once the pointer is past the middle of the next one', () => {
		expect(drop('readme', 1331, 10)).toEqual({ to: { place: 'tab', pane: 'params', before: true } });
		expect(drop('readme', 1333, 10)).toBeNull();
		expect(drop('params', 1410, 10)?.to).toEqual({ place: 'tab', pane: 'readme', before: false });
		expect(drop('params', 1408, 10)).toBeNull();
	});

	it('finds the slot under the pointer in a split column', () => {
		const split = movePanes(TABBED_ARRANGEMENT, ['readme'], { place: 'below', pane: 'params' });
		expect(drop('explorer', 1400, 200, split)?.to).toEqual({ place: 'tab', pane: 'params' });
		expect(drop('explorer', 1400, 700, split)?.to).toEqual({ place: 'tab', pane: 'readme' });
	});

	it('swaps the slots of a stacked column, from anywhere in the far part of the other', () => {
		const stacked = movePanes(TABBED_ARRANGEMENT, ['readme'], { place: 'below', pane: 'params' });
		const column = { left: 1280, width: 320 };
		// The slots are from 0 to 449 and from 450 to 900.
		for (const y of [-10, 20, 79]) {
			expect(drop('readme', 1440, y, stacked)).toEqual({
				to: { place: 'above', pane: 'params' },
				area: { ...column, top: 0, height: 6 },
			});
		}
		for (const y of [821, 899]) {
			expect(drop('params', 1440, y, stacked)).toEqual({
				to: { place: 'below', pane: 'readme' },
				area: { ...column, top: 894, height: 6 },
			});
		}
		// The near part would leave them as they are, and the middle takes a tab.
		expect(drop('readme', 1440, 440, stacked)).toBeNull();
		for (const y of [460, 500]) expect(drop('params', 1440, y, stacked)).toBeNull();
		expect(drop('readme', 1440, 220, stacked)).toEqual({
			to: { place: 'tab', pane: 'params' },
			area: { ...column, top: 0, height: 449 },
		});
	});

	it('refuses a place the pane is already in', () => {
		expect(drop('explorer', 100, 450)).toBeNull();
		expect(drop('explorer', 300, 450)).toBeNull();
		expect(drop('params', 1400, 450)).toBeNull();
		expect(drop('explorer', 100, 10)).toBeNull();
		expect(drop('readme', 1400, 850)?.to).toEqual({ place: 'below', pane: 'params' });
	});

	it('leaves what is collapsed out of it', () => {
		expect(drop('readme', 5, 450, collapsePanes(TABBED_ARRANGEMENT, ['explorer']))).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 0, top: 0, width: 6, height: 900 },
		});
	});

	it('takes all the tabs of a slot together, and nowhere in the slot itself', () => {
		const together = (x: number, y: number) =>
			landing(dropAt(TABBED_ARRANGEMENT, ['params', 'readme'], x, y, WORKSPACE, TABS, DOCK));
		expect(together(300, 450)).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 281, top: 0, width: 6, height: 900 },
		});
		expect(together(100, 450)?.to).toEqual({ place: 'tab', pane: 'explorer' });
		expect(together(100, 880)?.to).toEqual({ place: 'below', pane: 'explorer' });
		for (const [x, y] of [
			[1200, 450],
			[1285, 450],
			[1595, 450],
			[1400, 20],
			[1400, 60],
			[1400, 450],
			[1400, 880],
		]) {
			expect(together(x, y), `${x}, ${y}`).toBeNull();
		}
	});

	it('refuses a place the window has no room for', () => {
		expect(drop('readme', 300, 450, TABBED_ARRANGEMENT, 1170)).toBeNull();
		expect(drop('readme', 300, 450, TABBED_ARRANGEMENT, 1171)).not.toBeNull();
	});
});

describe('dropAt in a window too narrow for the columns it has', () => {
	/** One column a side, which nothing folds, in less than the two ask for. */
	const WIDTH = 800;
	const tabs = [tab('params', 592, 80), tab('readme', 684, 50)];
	const drop = (pane: PaneId, x: number, y: number) =>
		landing(dropAt(TABBED_ARRANGEMENT, [pane], x, y, { ...WORKSPACE, width: WIDTH }, tabs, DOCK));

	it('still takes what needs no more room, such as another order of tabs', () => {
		expect(drop('readme', 600, 10)?.to).toEqual({ place: 'tab', pane: 'params', before: true });
		expect(drop('explorer', 700, 450)?.to).toEqual({ place: 'tab', pane: 'readme' });
	});

	it('refuses what would need more', () => {
		expect(drop('readme', 300, 450)).toBeNull();
	});
});

describe('dropAt in the dock', () => {
	/** With three icons, which end at 31, 59 and 87. */
	const icons = (['explorer', 'params', 'readme'] as const).map((pane, i) => ({
		pane,
		area: { left: -32, top: 5 + i * 28, width: 26, height: 26 },
	}));
	const drop = (moved: PaneId[], x: number, y: number, isSource: boolean, from = TABBED_ARRANGEMENT) =>
		landing(dropAt(from, moved, x, y, WORKSPACE, TABS, { ...DOCK, icons, isSource }));

	it('collapses what comes from the screen, wherever it is dropped there', () => {
		const inDock = { to: { place: 'dock' }, area: DOCK.area };
		expect(drop(['explorer'], -5, 20, false)).toEqual(inDock);
		expect(drop(['params', 'readme'], -30, 850, false)).toEqual(inDock);
		expect(drop(['readme'], 5, 450, false)?.to).toMatchObject({ place: 'column', side: 'left' });
	});

	it('gives an icon the place of the one under the pointer, and pushes those between aside', () => {
		const order = (moved: PaneId, y: number) => drop([moved], -20, y, true)?.to;
		expect(order('readme', 40)).toEqual({ place: 'icon', order: ['explorer', 'readme', 'params'] });
		expect(order('readme', 0)).toEqual({ place: 'icon', order: ['readme', 'explorer', 'params'] });
		expect(order('explorer', 40)).toEqual({ place: 'icon', order: ['params', 'explorer', 'readme'] });
		expect(order('explorer', 800)).toEqual({ place: 'icon', order: ['params', 'readme', 'explorer'] });
		expect(order('params', 45)).toBeUndefined();
	});

	it('keeps a standalone icon moving past a group, and clamps a grouped icon to its own group', () => {
		const groups: PaneId[][] = [['explorer'], ['params', 'readme']];
		const order = (moved: PaneId, y: number) =>
			landing(
				dropAt(TABBED_ARRANGEMENT, [moved], -20, y, WORKSPACE, TABS, {
					...DOCK,
					icons,
					groups,
					isSource: true,
				}),
			)?.to;
		// Dragging a standalone icon onto either member of a group pushes the whole group past it.
		expect(order('explorer', 40)).toEqual({ place: 'icon', order: ['params', 'readme', 'explorer'] });
		expect(order('explorer', 70)).toEqual({ place: 'icon', order: ['params', 'readme', 'explorer'] });
		// Dragging a grouped icon past the top or bottom of its group clamps to the ends of its own group.
		expect(order('readme', 10)).toEqual({ place: 'icon', order: ['explorer', 'readme', 'params'] });
		expect(order('params', 10)).toBeUndefined();
		expect(order('params', 800)).toEqual({ place: 'icon', order: ['explorer', 'readme', 'params'] });
		expect(order('readme', 800)).toBeUndefined();
		// Dragging a grouped icon onto its mate reorders within the group.
		expect(order('readme', 40)).toEqual({ place: 'icon', order: ['explorer', 'readme', 'params'] });
		expect(order('params', 70)).toEqual({ place: 'icon', order: ['explorer', 'readme', 'params'] });
		expect(order('params', 40)).toBeUndefined();
	});

	describe('with a whole group dragged by its handle', () => {
		const dropGroup = (groups: PaneId[][], moved: PaneId[], y: number, x = -20) => {
			const panes = groups.flat();
			// They end at 31, 59, 87 and so on, 2 apart.
			const icons = panes.map((pane, i) => ({
				pane,
				area: { left: -32, top: 5 + i * 28, width: 26, height: 26 },
			}));
			const dock = { ...DOCK, icons, groups, isSource: true, groupOnly: true };
			return dropAt(TABBED_ARRANGEMENT, moved, x, y, WORKSPACE, TABS, dock);
		};
		const moved: PaneId[] = ['params', 'readme'];
		const to = (...order: PaneId[]) => ({ to: { place: 'icon', order } });

		it('moves it past other icons, to the very top and the very bottom', () => {
			const groups: PaneId[][] = [['explorer'], moved, ['agent']];
			expect(dropGroup(groups, moved, -50)).toEqual(to('params', 'readme', 'explorer', 'agent'));
			expect(dropGroup(groups, moved, 800)).toEqual(to('explorer', 'agent', 'params', 'readme'));
		});

		it('moves it past another group, either way', () => {
			const other: PaneId[] = ['explorer', 'agent'];
			expect(dropGroup([other, moved], moved, 50)).toEqual(to('params', 'readme', 'explorer', 'agent'));
			expect(dropGroup([moved, other], moved, 70)).toEqual(to('explorer', 'agent', 'params', 'readme'));
		});

		it('never reorders the icons inside it', () => {
			for (const y of [34, 45, 59, 61, 75, 87]) {
				expect(dropGroup([['explorer'], moved, ['agent']], moved, y), `${y}`).toBeNull();
			}
		});

		it('allows for a hand that strays from the dock, and goes nowhere in the workspace', () => {
			const groups: PaneId[][] = [['explorer'], moved];
			for (const x of [-20, 0, 32]) {
				expect(dropGroup(groups, moved, 10, x), `${x}`).toEqual(to('params', 'readme', 'explorer'));
			}
			for (const x of [33, 300, 1400]) expect(dropGroup(groups, moved, 10, x), `${x}`).toBeNull();
		});

		it('passes a neighbour from the middle of the gap between them, either way', () => {
			// The gaps are from 31 to 33 and from 87 to 89.
			const groups: PaneId[][] = [['explorer'], moved, ['agent']];
			expect(dropGroup(groups, moved, 32)).toEqual(to('params', 'readme', 'explorer', 'agent'));
			expect(dropGroup(groups, moved, 32.5)).toBeNull();
			expect(dropGroup(groups, moved, 88)).toBeNull();
			expect(dropGroup(groups, moved, 88.5)).toEqual(to('explorer', 'agent', 'params', 'readme'));
		});
	});

	it('lets an icon take its pane to a place in the workspace, collapsed or not', () => {
		const collapsed = collapsePanes(TABBED_ARRANGEMENT, ['explorer']);
		expect(drop(['explorer'], 1400, 450, true, collapsed)?.to).toEqual({ place: 'tab', pane: 'readme' });
		expect(drop(['readme'], 300, 450, true)?.to).toEqual({ place: 'column', side: 'left' });
	});
});
