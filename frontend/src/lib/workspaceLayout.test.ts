import { beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_ARRANGEMENT, PANE_IDS, type PaneId } from './layout';
import { workspaceLayout } from './workspaceLayout.svelte';

const widths = () => workspaceLayout.grid.templateColumns.match(/\d{3}px/g)?.map(parseFloat);
const resizeColumn = (side: 'left' | 'right', distance: number) => workspaceLayout.startColumnResize(side, 0)(distance);

describe('the width of a pane that is moved', () => {
	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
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
		expect(workspaceLayout.arrangement.right[1].width).toBe(280);
	});
});

describe('the height of a pane that is moved', () => {
	it('is half of the slot it is dropped on, whatever it had before', () => {
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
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
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
		workspaceLayout.show('params');
	});

	it('takes a slot off the screen with its tabs, and opens it on the one asked for', () => {
		workspaceLayout.collapse('params');
		expect(widths()).toEqual([280]);
		expect(collapsed()).toEqual(['params', 'readme']);
		expect(workspaceLayout.isOnScreen('params')).toBe(false);
		expect(workspaceLayout.tabsWith('params')).toEqual(['params', 'readme']);

		workspaceLayout.show('readme');
		expect(widths()).toEqual([280, 320]);
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
		expect(collapsed()).toEqual([]);
	});

	it('ends for what is dropped back on screen, with the same tab in front', () => {
		workspaceLayout.show('readme');
		workspaceLayout.collapse('readme');
		workspaceLayout.move(['params', 'readme'], { place: 'below', pane: 'explorer' });
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
		expect(workspaceLayout.tabsWith('readme')).toEqual(['params', 'readme']);

		workspaceLayout.collapse('readme');
		workspaceLayout.move(['params'], { place: 'column', side: 'right' });
		expect(workspaceLayout.isOnScreen('params')).toBe(true);
		expect(collapsed()).toEqual(['readme']);
	});

	it('gives a slot back the height it had, whatever was resized meanwhile', () => {
		workspaceLayout.move(['explorer'], { place: 'above', pane: 'params' });
		workspaceLayout.move(['readme'], { place: 'below', pane: 'params' });
		workspaceLayout.startSlotResize('right', 0, 0)(-150);
		expect(height('explorer')).toBeCloseTo(299, -1);
		workspaceLayout.collapse('explorer');
		workspaceLayout.startSlotResize('right', 0, 0)(100);
		workspaceLayout.show('explorer');
		expect(height('explorer')).toBeCloseTo(299, -1);
	});

	it('leaves the right column to resize when another is collapsed before it', () => {
		workspaceLayout.move(['readme'], { place: 'column', side: 'right' });
		workspaceLayout.collapse('params');
		resizeColumn('right', -40);
		expect(widths()).toEqual([280, 400]);
		workspaceLayout.show('params');
		expect(widths()).toEqual([280, 400, 320]);
	});
});

describe('a drag', () => {
	const dock = { area: { left: -36, top: 0, width: 36, height: 901 }, icons: [], isSource: false };
	const dragTo = (pane: PaneId, x: number, y: number) => workspaceLayout.dragTo([pane], x, y, [], dock);

	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
		workspaceLayout.show('params');
	});

	it('shows the layout that letting go leaves, and is undone when it is cancelled', () => {
		dragTo('readme', 100, 850);
		const during = workspaceLayout.grid;
		expect(during.panes.explorer).toMatchObject({ column: 1, height: 450 });
		expect(during.panes.readme).toMatchObject({ column: 1, top: 451 });
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
		workspaceLayout.endDrag(true);
		expect(workspaceLayout.arrangement).toBe(DEFAULT_ARRANGEMENT);
		expect(workspaceLayout.isOnScreen('readme')).toBe(false);

		dragTo('readme', 100, 850);
		workspaceLayout.endDrag();
		expect(workspaceLayout.grid).toEqual(during);
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
	});

	it('lays the panes out anew only when it would end elsewhere', () => {
		dragTo('readme', 100, 850);
		const { drag } = workspaceLayout;
		dragTo('readme', 110, 840);
		expect(workspaceLayout.drag).toBe(drag);
		expect(workspaceLayout.pointer).toEqual({ x: 110, y: 840 });
		expect([workspaceLayout.isOnScreen('readme'), workspaceLayout.isOpen('readme')]).toEqual([true, false]);
		dragTo('readme', -10, 840);
		expect(workspaceLayout.isCollapsed('readme')).toBe(true);
		workspaceLayout.endDrag(true);
	});
});
