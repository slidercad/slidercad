import { describe, expect, it } from 'vitest';
import { arrangementOnScreen, DEFAULT_ARRANGEMENT, movePane, type Arrangement, type PaneId } from './layout';
import { dropAt, type TabArea } from './paneDrop';

const WORKSPACE = { width: 1600, height: 900 };

const tab = (pane: PaneId, left: number, width: number): TabArea => ({
	pane,
	area: { left, top: 8, width, height: 24 },
});
const TABS = [tab('explorer', 12, 60), tab('params', 1292, 80), tab('readme', 1384, 50)];

function drop(pane: PaneId, x: number, y: number, from: Arrangement = DEFAULT_ARRANGEMENT, width = WORKSPACE.width) {
	return dropAt(arrangementOnScreen(from, width), pane, x, y, { ...WORKSPACE, width }, TABS);
}

// The Explorer spans 0 to 210, and the parameters, with the README's tab, 1280 to 1600.
describe('dropAt', () => {
	it('gives a pane a column of its own on the half of the 3D view it is dropped on', () => {
		expect(drop('readme', 300, 450)).toEqual({
			to: { place: 'column', side: 'left' },
			area: { left: 211, top: 0, width: 360, height: 900 },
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
		expect(drop('readme', 205, 450)?.to).toEqual({ place: 'column', side: 'left' });
		expect(drop('explorer', 1595, 450)).toEqual({
			to: { place: 'column', side: 'right', outside: 'params' },
			area: { left: 1390, top: 0, width: 210, height: 900 },
		});
		const outermost = movePane(DEFAULT_ARRANGEMENT, 'readme', {
			place: 'column',
			side: 'left',
			outside: 'explorer',
		});
		expect(outermost.left.map((column) => column.slots[0].panes)).toEqual([['readme'], ['explorer']]);
	});

	it('takes a tab in the middle, and splits the slot at its top and bottom', () => {
		const whole = { left: 0, top: 0, width: 210, height: 900 };
		expect(drop('params', 100, 450)).toEqual({ to: { place: 'tab', pane: 'explorer' }, area: whole });
		expect(drop('params', 100, 100)).toEqual({
			to: { place: 'above', pane: 'explorer' },
			area: { ...whole, height: 600 },
		});
		expect(drop('params', 100, 850)).toEqual({
			to: { place: 'below', pane: 'explorer' },
			area: { ...whole, top: 300, height: 600 },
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
		const split = movePane(DEFAULT_ARRANGEMENT, 'readme', { place: 'below', pane: 'params' });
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

	it('refuses a place the window has no room for', () => {
		expect(drop('readme', 300, 450, DEFAULT_ARRANGEMENT, 1112)).toBeNull();
		expect(drop('readme', 300, 450, DEFAULT_ARRANGEMENT, 1113)).not.toBeNull();
	});
});
