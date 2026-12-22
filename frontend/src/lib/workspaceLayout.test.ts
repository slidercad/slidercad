import { beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_ARRANGEMENT } from './layout';
import { workspaceLayout } from './workspaceLayout.svelte';

const widths = () => workspaceLayout.grid.templateColumns.match(/\d{3}px/g)?.map(parseFloat);
const resizeColumn = (side: 'left' | 'right', distance: number) => workspaceLayout.startColumnResize(side, 0)(distance);

describe('the size of a pane that is moved', () => {
	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 901;
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
		workspaceLayout.show('params');
	});

	it('is the width it had, once it has a column to itself again', () => {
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

	it('is the height it had, once it is beside the same pane again', () => {
		const height = () => workspaceLayout.grid.panes.explorer.height!;
		workspaceLayout.move('explorer', { place: 'above', pane: 'params' });
		const before = height();
		workspaceLayout.startSlotResize('right', 0, 0)(150);
		const dragged = height();
		expect(dragged).toBeGreaterThan(before + 140);
		workspaceLayout.move('explorer', { place: 'column', side: 'left' });
		workspaceLayout.move('explorer', { place: 'above', pane: 'params' });
		// Heights are whole pixels.
		expect(Math.abs(height() - dragged)).toBeLessThanOrEqual(1);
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
