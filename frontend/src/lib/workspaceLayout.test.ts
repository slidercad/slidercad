import { beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_ARRANGEMENT } from './layout';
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
		workspaceLayout.move('explorer', { place: 'tab', pane: 'readme' });
		workspaceLayout.move('explorer', { place: 'column', side: 'left' });
		expect(widths()).toEqual([350, 320]);
	});

	it('does not change while it is behind the tab that is resized', () => {
		resizeColumn('left', 70);
		workspaceLayout.move('explorer', { place: 'tab', pane: 'readme' });
		workspaceLayout.show('params');
		resizeColumn('right', -200);
		workspaceLayout.move('explorer', { place: 'column', side: 'left' });
		expect(widths()).toEqual([350, 520]);
	});

	it('is not lost to a move while the window is too narrow for it', () => {
		resizeColumn('left', 70);
		resizeColumn('right', -130);
		workspaceLayout.width = 1400;
		workspaceLayout.move('readme', { place: 'column', side: 'right' });
		expect(widths()![0]).toBeLessThan(350);
		workspaceLayout.move('readme', { place: 'tab', pane: 'params' });
		expect(widths()).toEqual([350, 450]);
	});

	it('is the one it started with after a double-click on its splitter', () => {
		resizeColumn('left', 70);
		workspaceLayout.resetColumn('left', 0);
		workspaceLayout.move('explorer', { place: 'column', side: 'right' });
		expect(workspaceLayout.arrangement.right[1].width).toBe(280);
	});
});

describe('the height of a pane that is moved', () => {
	it('is half of the slot it is dropped on, whatever it had before', () => {
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
		const drop = () => workspaceLayout.move('explorer', { place: 'above', pane: 'params' });
		const height = () => workspaceLayout.grid.panes.explorer.height;
		drop();
		expect(height()).toBe(450);
		workspaceLayout.startSlotResize('right', 0, 0)(150);
		expect(height()).toBe(600);
		workspaceLayout.move('explorer', { place: 'column', side: 'left' });
		drop();
		expect(height()).toBe(450);

		workspaceLayout.startSlotResize('right', 0, 0)(150);
		workspaceLayout.resetSlots('right', 0, 0);
		expect(height()).toBe(450);
	});
});
