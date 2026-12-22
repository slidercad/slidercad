import { describe, expect, it } from 'vitest';
import {
	arrangementOnScreen,
	columnMaxWidth,
	DEFAULT_ARRANGEMENT,
	LAYOUTS,
	moveOptions,
	movePane,
	parseArrangement,
	sameArrangement,
	slotHeights,
	workspaceGrid,
	type Arrangement,
	type Destination,
	type PaneId,
} from './layout';

const layout = (label: string) => LAYOUTS.find((l) => l.label === label)!.arrangement;
const grid = (arrangement: Arrangement, width = 1600) => workspaceGrid(arrangementOnScreen(arrangement, width), 901);

/** Each side's columns as their slots, from the window's edge in: "explorer/params+readme" is two slots. */
const shape = ({ left, right }: Arrangement) =>
	[left, right].map((side) => side.map((c) => c.slots.map((slot) => slot.panes.join('+')).join('/')));

const move = (from: Arrangement, ...moves: [PaneId, Destination][]) =>
	moves.reduce((arrangement, [pane, to]) => movePane(arrangement, pane, to), from);

const README_BESIDE = move(DEFAULT_ARRANGEMENT, ['readme', { place: 'column', side: 'right' }]);

describe('workspaceGrid', () => {
	it('lays out the title bar layouts', () => {
		const right = grid(layout('Right Parameters'));
		expect(right.templateColumns).toBe('280px 1px minmax(0, 1fr) 1px 320px');
		expect(right.panes.params).toEqual({ column: 5, top: 0, height: undefined });
		expect(right.panes.readme).toEqual(right.panes.params);
		expect(right.viewport).toEqual({ column: 3 });
		expect(right.slotSplitters).toEqual([]);
		expect(right.corner).toEqual(['params', 'readme']);

		const side = grid(layout('Side by Side'));
		expect(side.templateColumns).toBe('280px 1px 320px 1px minmax(0, 1fr)');
		expect(side.corner).toEqual([]);

		const single = grid(layout('Single Column'));
		expect(single.templateColumns).toBe('320px 1px minmax(0, 1fr)');
		expect(single.panes.explorer).toEqual({ column: 1, top: 0, height: 300 });
		expect(single.slotSplitters).toMatchObject([{ name: 'the Explorer', placement: { top: 300, height: 1 } }]);
		expect(single.panes.params).toEqual({ column: 1, top: 301, height: undefined });
	});

	it('gives each column its own slots, and a splitter on the side facing the 3D view', () => {
		const stacked = move(
			layout('README Under Explorer'),
			['readme', { place: 'below', pane: 'params' }],
			['explorer', { place: 'column', side: 'right' }],
		);
		const { templateColumns, slotSplitters, columnSplitters, corner } = grid(stacked);
		expect(templateColumns).toBe('minmax(0, 1fr) 1px 280px 1px 360px');
		expect(slotSplitters.map((s) => s.placement.column)).toEqual([5]);
		expect(columnSplitters.map((s) => [s.side, s.column, s.name, s.placement.column])).toEqual([
			['right', 1, 'the Explorer', 2],
			['right', 0, 'the parameters and README', 4],
		]);
		expect(corner).toEqual(['readme']);
	});
});

describe('movePane', () => {
	const from = DEFAULT_ARRANGEMENT;

	it('gives a pane a column of its own beside the 3D view, or a place at another slot', () => {
		expect(shape(README_BESIDE)).toEqual([['explorer'], ['params', 'readme']]);
		expect(shape(move(from, ['params', { place: 'above', pane: 'explorer' }]))).toEqual([
			['params/explorer'],
			['readme'],
		]);
		expect(shape(move(from, ['params', { place: 'below', pane: 'readme' }]))).toEqual([
			['explorer'],
			['readme/params'],
		]);
		expect(shape(move(from, ['explorer', { place: 'tab', pane: 'readme' }]))).toEqual([
			[],
			['params+readme+explorer'],
		]);
	});

	it('puts a tab before or after another, in its own slot without resizing the column', () => {
		const narrow = structuredClone(from);
		narrow.right[0].width = 230;
		const swapped = move(narrow, ['readme', { place: 'tab', pane: 'params', before: true }]);
		expect(shape(swapped)).toEqual([['explorer'], ['readme+params']]);
		expect(swapped.right).toMatchObject([
			{ width: 230, slots: narrow.right[0].slots.map(({ height }) => ({ height })) },
		]);
		expect(arrangementOnScreen(swapped, 1600).right[0].width).toBe(230);
		expect(shape(move(swapped, ['readme', { place: 'tab', pane: 'params' }]))).toEqual(shape(from));

		const between = move(from, ['explorer', { place: 'tab', pane: 'readme', before: true }]);
		expect(shape(between)).toEqual([[], ['params+explorer+readme']]);
	});

	it('leaves the arrangement it was given alone', () => {
		const before = JSON.stringify(from);
		move(from, ['params', { place: 'tab', pane: 'explorer' }]);
		expect(JSON.stringify(from)).toBe(before);
	});

	it('widens a column for a pane that joins it, until it leaves', () => {
		expect(move(from, ['readme', { place: 'below', pane: 'explorer' }]).left[0].width).toBe(360);
		const wide = structuredClone(from);
		wide.left[0].width = 500;
		expect(move(wide, ['readme', { place: 'below', pane: 'explorer' }]).left[0].width).toBe(500);
		const visited = move(
			from,
			['readme', { place: 'below', pane: 'explorer' }],
			['readme', { place: 'tab', pane: 'params' }],
		);
		expect(visited.left[0].width).toBe(280);
	});

	it('gives a pane the size it was last dragged to', () => {
		const sized = { ...from, sizes: { explorer: { width: 400, height: 6 } } };
		const joined = move(sized, ['explorer', { place: 'above', pane: 'params' }]);
		expect(joined.right[0].slots.map((slot) => slot.height)).toEqual([1.5, 0.5]);
		expect(move(joined, ['explorer', { place: 'column', side: 'left' }]).left[0].width).toBe(400);
	});

	it('gets back to a title bar layout one move at a time', () => {
		const back = move(README_BESIDE, ['readme', { place: 'tab', pane: 'params' }]);
		expect(sameArrangement(back, from)).toBe(true);
		const single = move(
			from,
			['params', { place: 'below', pane: 'explorer' }],
			['readme', { place: 'tab', pane: 'params' }],
		);
		expect(sameArrangement(single, layout('Single Column'))).toBe(true);
	});
});

describe('moveOptions', () => {
	const labels = (screen: Arrangement, pane: PaneId, width = 1600) =>
		moveOptions(screen, pane, width).map((option) => option.label + (option.fits ? '' : ' (no room)'));

	it('offers every other place, without saying the same thing twice', () => {
		expect(labels(DEFAULT_ARRANGEMENT, 'readme')).toEqual([
			'Move Left of 3D View',
			'Move Right of 3D View',
			'Move Below Explorer',
			'Move Below Parameters',
			'Tab with Explorer',
		]);
		expect(labels(DEFAULT_ARRANGEMENT, 'explorer')).toEqual([
			'Move Right of 3D View',
			'Move Below Parameters and README',
			'Tab with Parameters and README',
		]);
	});

	it('marks the places the window has no room for', () => {
		expect(labels(DEFAULT_ARRANGEMENT, 'readme', 1113)).toContain('Move Right of 3D View');
		expect(labels(DEFAULT_ARRANGEMENT, 'readme', 1112)).toContain('Move Right of 3D View (no room)');
	});
});

describe('sizes on screen', () => {
	const sized = structuredClone(DEFAULT_ARRANGEMENT);
	sized.left[0].width = 300;
	sized.right[0].width = 700;
	const widths = (arrangement: Arrangement, width: number) => {
		const { left, right } = arrangementOnScreen(arrangement, width);
		return [...left, ...right].map((column) => column.width);
	};

	it('have no fixed maximum, only room for the 3D view', () => {
		expect(widths(sized, 1600)).toEqual([300, 700]);
	});

	it('shrink in step when the window narrows, never below their minimum', () => {
		const [explorer, params] = widths(sized, 1100);
		expect(explorer + params).toBeLessThanOrEqual(1100 - 420 - 2);
		expect(explorer).toBeGreaterThan(150);
		expect(params).toBeGreaterThan(220);
		expect(widths(sized, 600)).toEqual([150, 220]);
	});

	it('stop a drag where the 3D view reaches its minimum', () => {
		const screen = arrangementOnScreen(DEFAULT_ARRANGEMENT, 1200);
		expect(columnMaxWidth(screen, screen.right[0], 1200)).toBe(1200 - 420 - 2 - 280);
	});

	it('fold the column beside the 3D view into tabs while it does not fit', () => {
		expect(shape(arrangementOnScreen(README_BESIDE, 1113))).toEqual([['explorer'], ['params', 'readme']]);
		expect(shape(arrangementOnScreen(README_BESIDE, 1112))).toEqual([['explorer'], ['params+readme']]);
		const single = move(layout('Single Column'), ['readme', { place: 'column', side: 'left' }]);
		expect(shape(arrangementOnScreen(single, 900))).toEqual([['explorer/params+readme'], []]);
	});

	it('keep every slot tall enough to use', () => {
		const column = structuredClone(layout('Single Column').left[0]);
		column.slots[0].height = 0.001;
		expect(slotHeights(column, 701)).toEqual([100, 600]);
	});
});

describe('parseArrangement', () => {
	it('reads back what was saved', () => {
		const saved = { ...README_BESIDE, sizes: { explorer: { width: 300 } } };
		expect(parseArrangement(JSON.stringify(saved))).toEqual(saved);
	});

	it('falls back to the default for anything it cannot show whole', () => {
		const without = structuredClone(DEFAULT_ARRANGEMENT);
		without.right[0].slots[0].panes = ['params'];
		const twice = structuredClone(DEFAULT_ARRANGEMENT);
		twice.left[0].slots[0].panes = ['explorer', 'params'];
		const sizeless = {
			...DEFAULT_ARRANGEMENT,
			left: [{ slots: DEFAULT_ARRANGEMENT.left[0].slots, width: 'wide' }],
		};
		for (const bad of [
			null,
			'{broken',
			'null',
			'{"mode":"right"}',
			...[without, twice, sizeless, { ...DEFAULT_ARRANGEMENT, sizes: { explorer: { width: 'wide' } } }].map((a) =>
				JSON.stringify(a),
			),
		]) {
			expect(parseArrangement(bad)).toBe(DEFAULT_ARRANGEMENT);
		}
	});
});
