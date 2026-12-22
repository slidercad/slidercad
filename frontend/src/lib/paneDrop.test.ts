import { describe, expect, it } from 'vitest';
import { collapsedSlots, DEFAULT_ARRANGEMENT, movePanes, slotOf, type Arrangement, type PaneId } from './layout';
import { dropAt, type TabArea } from './paneDrop';

const WORKSPACE = { width: 1600, height: 900 };

const tab = (pane: PaneId, left: number, width: number): TabArea => ({
	pane,
	area: { left, top: 8, width, height: 24 },
});
const TABS = [tab('explorer', 12, 60), tab('params', 1292, 80), tab('readme', 1384, 50)];

function drop(pane: PaneId, x: number, y: number, from: Arrangement = DEFAULT_ARRANGEMENT, width = WORKSPACE.width) {
	return dropAt(from, [pane], x, y, { ...WORKSPACE, width }, TABS, []);
}

const collapse = (from: Arrangement, ...panes: PaneId[]) => {
	const next = structuredClone(from);
	for (const pane of panes) slotOf(next, pane).collapsed = true;
	return next;
};

// The Explorer spans 0 to 280, and the parameters, with the README's tab, 1280 to 1600.
describe('dropAt', () => {
	it('gives a pane a column of its own on the half of the 3D view it is dropped on', () => {
		expect(drop('readme', 300, 450)).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 281, top: 0, width: 360, height: 900 },
		});
		expect(drop('readme', 1200, 450)).toEqual({
			to: { place: 'column', side: 'right' },
			area: { left: 1600 - 321 - 360, top: 0, width: 360, height: 900 },
		});
	});

	it('makes a new column at either side of another', () => {
		expect(drop('readme', 5, 450)).toEqual({
			to: { place: 'column', side: 'left', outside: 'explorer' },
			area: { left: 0, top: 0, width: 360, height: 900 },
		});
		expect(drop('readme', -20, 450)).toEqual(drop('readme', 5, 450));
		expect(drop('readme', 275, 450)?.to).toEqual({ place: 'column', side: 'left' });
		expect(drop('explorer', 1595, 450)).toEqual({
			to: { place: 'column', side: 'right', outside: 'params' },
			area: { left: 1320, top: 0, width: 280, height: 900 },
		});
		const outermost = movePanes(DEFAULT_ARRANGEMENT, ['readme'], {
			place: 'column',
			side: 'left',
			outside: 'explorer',
		});
		expect(outermost.left.map((column) => column.slots[0].panes)).toEqual([['readme'], ['explorer']]);
	});

	it('takes a tab in the middle, and splits the slot at its top and bottom', () => {
		const whole = { left: 0, top: 0, width: 280, height: 900 };
		expect(drop('params', 100, 450)).toEqual({ to: { place: 'tab', pane: 'explorer' }, area: whole });
		expect(drop('params', 100, 100)).toEqual({
			to: { place: 'above', pane: 'explorer' },
			area: { ...whole, height: 450 },
		});
		expect(drop('params', 100, 850)).toEqual({
			to: { place: 'below', pane: 'explorer' },
			area: { ...whole, top: 450, height: 450 },
		});
	});

	it('takes a tab between those in a header, with a line where it goes', () => {
		const line = (left: number) => ({ area: { left, top: 8, width: 2, height: 24 }, line: true });
		// The middles of the tabs are at 42, 1332 and 1409.
		expect(drop('explorer', 1285, 10)).toEqual({
			to: { place: 'tab', pane: 'params', before: true },
			...line(1285),
		});
		expect(drop('explorer', 1340, 10)).toEqual({
			to: { place: 'tab', pane: 'readme', before: true },
			...line(1377),
		});
		expect(drop('explorer', 1590, 10)).toEqual({
			to: { place: 'tab', pane: 'readme', before: false },
			...line(1439),
		});
		expect(drop('params', 5, 10)?.to).toEqual({ place: 'tab', pane: 'explorer', before: true });
	});

	it('puts the tabs of a slot in another order, once the pointer is past the middle of the next one', () => {
		expect(drop('readme', 1331, 10)?.to).toEqual({ place: 'tab', pane: 'params', before: true });
		expect(drop('readme', 1333, 10)).toBeNull();
		expect(drop('params', 1410, 10)?.to).toEqual({ place: 'tab', pane: 'readme', before: false });
		expect(drop('params', 1408, 10)).toBeNull();
	});

	it('finds the slot under the pointer in a split column', () => {
		const split = movePanes(DEFAULT_ARRANGEMENT, ['readme'], { place: 'below', pane: 'params' });
		expect(drop('explorer', 1400, 200, split)?.to).toEqual({ place: 'tab', pane: 'params' });
		expect(drop('explorer', 1400, 700, split)?.to).toEqual({ place: 'tab', pane: 'readme' });
	});

	it('refuses a place the pane is already in', () => {
		expect(drop('explorer', 100, 450)).toBeNull();
		expect(drop('explorer', 300, 450)).toBeNull();
		expect(drop('params', 1400, 450)).toBeNull();
		expect(drop('explorer', 100, 10)).toBeNull();
		expect(drop('readme', 1400, 850)?.to).toEqual({ place: 'below', pane: 'params' });
	});

	it('leaves what is collapsed out of it', () => {
		expect(drop('readme', 5, 450, collapse(DEFAULT_ARRANGEMENT, 'explorer'))).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 0, top: 0, width: 360, height: 900 },
		});
	});

	it('takes all the tabs of a slot together, and nowhere in the slot itself', () => {
		const together = (x: number, y: number) =>
			dropAt(DEFAULT_ARRANGEMENT, ['params', 'readme'], x, y, WORKSPACE, TABS, []);
		expect(together(300, 450)).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 281, top: 0, width: 320, height: 900 },
		});
		expect(together(100, 450)?.to).toEqual({ place: 'tab', pane: 'explorer' });
		expect(together(100, 880)?.to).toEqual({ place: 'below', pane: 'explorer' });
		for (const [x, y] of [
			[1200, 450],
			[1285, 450],
			[1595, 450],
			[1400, 20],
			[1400, 100],
			[1400, 450],
			[1400, 880],
		]) {
			expect(together(x, y), `${x}, ${y}`).toBeNull();
		}
	});

	it('refuses a place the window has no room for', () => {
		expect(drop('readme', 300, 450, DEFAULT_ARRANGEMENT, 1138)).toBeNull();
		expect(drop('readme', 300, 450, DEFAULT_ARRANGEMENT, 1139)).not.toBeNull();
	});
});

// Icons are 26 high and 1700 is past the right side, where each box is 10 from the next.
describe('dropAt among icons', () => {
	const ICON = 26;
	const both = collapse(DEFAULT_ARRANGEMENT, 'explorer', 'params');
	const stacked = movePanes(DEFAULT_ARRANGEMENT, ['explorer'], { place: 'above', pane: 'params' });
	const right = collapse(stacked, 'explorer', 'params');

	/** The icons of a side, from the top. */
	function iconsOf(from: Arrangement): TabArea[] {
		return (['left', 'right'] as const).flatMap((side) => {
			let top = 5;
			return collapsedSlots(from, side).flatMap((panes) => {
				const box = panes.map((pane, i) => ({
					pane,
					area: { left: side === 'left' ? -32 : 1605, top: top + i * ICON, width: ICON, height: ICON },
				}));
				top += panes.length * ICON + 10;
				return box;
			});
		});
	}
	const drop = (moved: PaneId[], x: number, y: number, from: Arrangement) =>
		dropAt(from, moved, x, y, WORKSPACE, TABS, iconsOf(from));

	it('puts one before or after a box, with a line between the two', () => {
		expect(collapsedSlots(right, 'right')).toEqual([['explorer'], ['params', 'readme']]);
		const line = (top: number) => ({ area: { left: 1605, top, width: ICON, height: 2 }, line: true });
		expect(drop(['explorer'], 1620, 88, right)).toEqual({
			to: { place: 'icon', side: 'right', beside: 'params', before: false },
			...line(97),
		});
		expect(drop(['params', 'readme'], 1620, 0, right)).toEqual({
			to: { place: 'icon', side: 'right', beside: 'explorer', before: true },
			...line(-1),
		});
		expect(drop(['readme'], 1620, 42, right)?.to).toEqual({
			place: 'icon',
			side: 'right',
			beside: 'params',
			before: true,
		});
	});

	it('joins the box it is in the middle of, and changes places in its own', () => {
		expect(drop(['explorer'], 1620, 60, right)).toEqual({
			to: { place: 'tab', pane: 'readme' },
			area: { left: 1605, top: 41, width: ICON, height: 2 * ICON },
		});
		expect(drop(['readme'], 1620, 51, right)?.to).toEqual({ place: 'tab', pane: 'params', before: true });
	});

	it('refuses the place it is already in', () => {
		expect(drop(['explorer'], 1620, 18, right)).toBeNull();
		expect(drop(['explorer'], 1620, 43, right)).toBeNull();
		expect(drop(['params', 'readme'], 1620, 60, right)).toBeNull();
		expect(drop(['readme'], 1620, 70, right)).toBeNull();
	});

	it('goes to the other side, on a strip over the workspace while that has no icons', () => {
		const strip = { left: 0, top: 0, width: 36, height: 900 };
		expect(drop(['readme'], 20, 450, right)).toEqual({ to: { place: 'icon', side: 'left' }, area: strip });
		expect(drop(['params', 'readme'], -5, 450, right)).toEqual({
			to: { place: 'icon', side: 'left' },
			area: strip,
		});
		expect(drop(['params'], -20, 450, both)?.to).toMatchObject({ place: 'icon', side: 'left', beside: 'explorer' });
		expect(drop(['params'], 20, 450, both)?.to).toEqual({ place: 'column', side: 'left' });
	});

	it('leaves a column its outer side, past the strip', () => {
		const from = collapse(DEFAULT_ARRANGEMENT, 'params');
		expect(drop(['readme'], 40, 450, from)?.to).toEqual({ place: 'column', side: 'left', outside: 'explorer' });
	});

	it('takes a pane from the screen only where icons are', () => {
		const from = collapse(DEFAULT_ARRANGEMENT, 'params');
		expect(drop(['explorer'], 1620, 450, from)?.to).toMatchObject({ place: 'icon', side: 'right', before: false });
		expect(drop(['readme'], 5, 450, DEFAULT_ARRANGEMENT)?.to).toMatchObject({ place: 'column', side: 'left' });
	});
});
