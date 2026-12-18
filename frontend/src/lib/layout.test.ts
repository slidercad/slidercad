import { describe, expect, it } from 'vitest';
import {
	arrange,
	arrangementFits,
	columnMaxWidth,
	DEFAULT_LAYOUT,
	parseLayout,
	resolveWidths,
	workspaceGrid,
} from './layout';

const grid = (mode: Parameters<typeof arrange>[0], readmePane: boolean) => {
	const arrangement = arrange(mode, readmePane);
	return workspaceGrid(arrangement, resolveWidths(arrangement, DEFAULT_LAYOUT, 1600), 220);
};

describe('workspaceGrid', () => {
	it('lays out the three arrangements', () => {
		expect(grid('right', false)).toMatchObject({
			templateColumns: '210px 1px minmax(0, 1fr) 1px 320px',
			panes: { explorer: { column: 1 }, viewport: { column: 3 }, params: { column: 5 } },
			explorerSplitter: null,
			corner: 'params',
		});
		expect(grid('side-by-side', false)).toMatchObject({
			templateColumns: '210px 1px 320px 1px minmax(0, 1fr)',
			corner: 'viewport',
		});
		expect(grid('stacked', false)).toMatchObject({
			templateColumns: '320px 1px minmax(0, 1fr)',
			templateRows: '220px 1px minmax(0, 1fr)',
			panes: { explorer: { column: 1, row: 1 }, params: { column: 1, row: 3 }, viewport: { column: 3 } },
			explorerSplitter: { column: 1, row: 2 },
		});
	});

	it('puts the README between the parameters and the viewport', () => {
		expect(grid('right', true).templateColumns).toBe('210px 1px minmax(0, 1fr) 1px 360px 1px 320px');
		expect(grid('right', true).corner).toBe('params');
		expect(grid('side-by-side', true).templateColumns).toBe('210px 1px 320px 1px 360px 1px minmax(0, 1fr)');
		expect(grid('stacked', true).templateColumns).toBe('320px 1px 360px 1px minmax(0, 1fr)');
	});

	it('gives every column one splitter, on the side facing the viewport', () => {
		const splitters = grid('right', true).columnSplitters;
		expect(splitters.map((s) => [s.column.width, s.side, s.placement.column])).toEqual([
			['modelsWidth', 'left', 2],
			['readmeWidth', 'right', 4],
			['paramsWidth', 'right', 6],
		]);
	});
});

describe('column widths', () => {
	const arrangement = arrange('right', false);
	const sizes = { ...DEFAULT_LAYOUT, modelsWidth: 300, paramsWidth: 700 };

	it('has no fixed maximum, only room for the viewport', () => {
		expect(resolveWidths(arrangement, sizes, 1600)).toEqual({ modelsWidth: 300, paramsWidth: 700 });
	});

	it('shrinks every column in step when the window narrows, never below its minimum', () => {
		const widths = resolveWidths(arrangement, sizes, 1100);
		expect(widths.modelsWidth! + widths.paramsWidth!).toBeLessThanOrEqual(1100 - 420 - 2);
		expect(widths.modelsWidth).toBeGreaterThan(150);
		expect(widths.paramsWidth).toBeGreaterThan(220);
		expect(resolveWidths(arrangement, sizes, 600)).toEqual({ modelsWidth: 150, paramsWidth: 220 });
	});

	it('stops a drag where the viewport reaches its minimum', () => {
		const params = arrangement.right[0];
		const widths = resolveWidths(arrangement, DEFAULT_LAYOUT, 1200);
		expect(columnMaxWidth(arrangement, params, widths, 1200)).toBe(1200 - 420 - 2 - 210);
	});

	it('says when the README pane has no room', () => {
		expect(arrangementFits(arrange('right', true), 1113)).toBe(true);
		expect(arrangementFits(arrange('right', true), 1112)).toBe(false);
	});
});

describe('parseLayout', () => {
	it('keeps valid values and falls back for the rest', () => {
		expect(parseLayout(null)).toEqual(DEFAULT_LAYOUT);
		expect(parseLayout('{broken')).toEqual(DEFAULT_LAYOUT);
		expect(parseLayout('{"mode":"sideways","paramsWidth":"wide","modelsWidth":250,"readmePane":true}')).toEqual({
			...DEFAULT_LAYOUT,
			modelsWidth: 250,
			readmePane: true,
		});
	});
});
