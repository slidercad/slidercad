import { afterEach, describe, expect, it, vi } from 'vitest';
import {
	arrangementOnScreen,
	collapsedSlots,
	BUILT_IN_LAYOUTS,
	columnMaxWidth,
	DEFAULT_ARRANGEMENT,
	foldToFit,
	moveFromScreen,
	movePanes,
	parseArrangement,
	sameArrangement,
	slotHeights,
	slotOf,
	workspaceGrid,
	type Arrangement,
	type Destination,
	type IconPlace,
	type PaneId,
} from './layout';

const layout = (name: string) => BUILT_IN_LAYOUTS.find((l) => l.name === name)!.arrangement;
const grid = (arrangement: Arrangement, width = 1600) => workspaceGrid(arrangementOnScreen(arrangement, width), 901);

/** Each side's columns as their slots, from the window's edge in: "explorer/params+readme" is two slots. */
const shape = ({ left, right }: Arrangement) =>
	[left, right].map((side) => side.map((c) => c.slots.map((slot) => slot.panes.join('+')).join('/')));

const move = (from: Arrangement, ...moves: [PaneId, Destination][]) =>
	moves.reduce((arrangement, [pane, to]) => movePanes(arrangement, [pane], to), from);

/** The Explorer, and beside it the parameters with the README's tab, both on the left. */
const LEFT_COLUMNS = move(
	layout('Single Column'),
	['params', { place: 'column', side: 'left' }],
	['readme', { place: 'tab', pane: 'params' }],
);
const README_BESIDE = move(DEFAULT_ARRANGEMENT, ['readme', { place: 'column', side: 'right' }]);

describe('workspaceGrid', () => {
	it('lays out the title bar layouts', () => {
		const right = grid(layout('Left and Right'));
		expect(right.templateColumns).toBe('280px 1px minmax(0, 1fr) 1px 320px');
		expect(right.panes.params).toEqual({ column: 5, top: 0, height: undefined });
		expect(right.panes.readme).toEqual(right.panes.params);
		expect(right.viewport).toEqual({ column: 3 });
		expect(right.slotSplitters).toEqual([]);
		expect(right.corner).toEqual(['params', 'readme']);

		const side = grid(LEFT_COLUMNS);
		expect(side.templateColumns).toBe('280px 1px 320px 1px minmax(0, 1fr)');
		expect(side.corner).toEqual([]);

		const single = grid(layout('Single Column'));
		expect(single.templateColumns).toBe('320px 1px minmax(0, 1fr)');
		expect(single.panes.explorer).toEqual({ column: 1, top: 0, height: 450 });
		expect(single.slotSplitters).toMatchObject([{ name: 'the Explorer', placement: { top: 450, height: 1 } }]);
		expect(single.panes.params).toEqual({ column: 1, top: 451, height: undefined });
	});

	it('gives each column its own slots, and a splitter on the side facing the 3D view', () => {
		const stacked = move(
			layout('Left Stack and Right'),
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

describe('movePanes', () => {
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

	it('moves the panes of a slot together', () => {
		const together = (to: Destination) => shape(movePanes(from, ['params', 'readme'], to));
		expect(together({ place: 'below', pane: 'explorer' })).toEqual([['explorer/params+readme'], []]);
		expect(together({ place: 'tab', pane: 'explorer', before: true })).toEqual([['params+readme+explorer'], []]);
		expect(together({ place: 'column', side: 'left' })).toEqual([['explorer', 'params+readme'], []]);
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

	it('splits a slot in half, and gives a pane alone in its column the width it was last dragged to', () => {
		const joined = move({ ...from, widths: { explorer: 400 } }, ['explorer', { place: 'above', pane: 'params' }]);
		expect(joined.right[0].slots.map((slot) => slot.height)).toEqual([0.5, 0.5]);
		expect(move(joined, ['explorer', { place: 'column', side: 'left' }]).left[0].width).toBe(400);
	});

	it('keeps the width of a column that moves whole', () => {
		const narrow = structuredClone(from);
		narrow.right[0].width = 260;
		const together = movePanes(narrow, ['params', 'readme'], { place: 'column', side: 'left' });
		expect(shape(together)).toEqual([['explorer', 'params+readme'], []]);
		expect(together.left[1].width).toBe(260);
		expect(move(narrow, ['params', { place: 'column', side: 'left' }]).left[1].width).toBe(320);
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

/** With the slots of these panes collapsed. */
const collapse = (from: Arrangement, ...panes: PaneId[]) => {
	const next = structuredClone(from);
	for (const pane of panes) slotOf(next, pane).collapsed = true;
	return next;
};

describe('a collapsed slot', () => {
	it('leaves its room to the rest of its column, or to the 3D view', () => {
		const single = grid(collapse(layout('Single Column'), 'explorer'));
		expect(single.panes).toEqual({
			params: { column: 1, top: 0, height: undefined },
			readme: { column: 1, top: 0, height: undefined },
		});
		expect(single.slotSplitters).toEqual([]);
		expect(grid(collapse(DEFAULT_ARRANGEMENT, 'explorer')).templateColumns).toBe('minmax(0, 1fr) 1px 320px');
	});

	it('needs no room, so another column need not fold', () => {
		expect(shape(arrangementOnScreen(README_BESIDE, 1000))).toEqual([['explorer'], ['params+readme']]);
		const without = arrangementOnScreen(collapse(README_BESIDE, 'explorer'), 1000);
		expect(shape(without)).toEqual([[], ['params', 'readme']]);
	});

	it('keeps its place while others move or fold', () => {
		const from = collapse(LEFT_COLUMNS, 'params');
		const moved = move(from, ['explorer', { place: 'column', side: 'right' }]);
		expect(shape(moved)).toEqual([['params+readme'], ['explorer']]);
		expect(slotOf(moved, 'readme').collapsed).toBe(true);

		const stacked = collapse(move(README_BESIDE, ['explorer', { place: 'above', pane: 'readme' }]), 'explorer');
		expect(shape(foldToFit(stacked, 900))).toEqual([[], ['params+readme', 'explorer']]);
	});

	it('does not count as another arrangement', () => {
		expect(sameArrangement(collapse(DEFAULT_ARRANGEMENT, 'explorer'), DEFAULT_ARRANGEMENT)).toBe(true);
	});
});

describe('moving icons', () => {
	const icons = (arrangement: Arrangement) =>
		(['left', 'right'] as const).map((side) => collapsedSlots(arrangement, side));
	const place = (from: Arrangement, moved: PaneId[], to: Omit<IconPlace, 'place'>) =>
		moveFromScreen(from, moved, { place: 'icon', ...to }, 1600);

	it('changes their order and not where they open', () => {
		const from = collapse(LEFT_COLUMNS, 'explorer', 'params');
		expect(icons(from)).toEqual([[['explorer'], ['params', 'readme']], []]);
		const after = place(from, ['explorer'], { side: 'left', beside: 'params', before: false });
		expect(icons(after)).toEqual([[['params', 'readme'], ['explorer']], []]);
		expect(shape(after)).toEqual(shape(from));
		const back = place(after, ['params', 'readme'], { side: 'left', beside: 'explorer', before: false });
		expect(icons(back)).toEqual(icons(from));
		expect(slotOf(back, 'params')).toEqual(slotOf(from, 'params'));
	});

	it('takes a tab out into a slot of its own, on the side of the others its icon is on', () => {
		const from = collapse(DEFAULT_ARRANGEMENT, 'params');
		const above = place(from, ['readme'], { side: 'right', beside: 'params', before: true });
		expect(icons(above)).toEqual([[], [['readme'], ['params']]]);
		expect(shape(above)).toEqual([['explorer'], ['readme/params']]);
		const below = place(from, ['readme'], { side: 'right', beside: 'params', before: false });
		expect(shape(below)).toEqual([['explorer'], ['params/readme']]);
	});

	it('collapses a pane that is on screen, and leaves the tabs it was with', () => {
		const from = collapse(DEFAULT_ARRANGEMENT, 'explorer');
		const docked = place(from, ['readme'], { side: 'left', beside: 'explorer', before: false });
		expect(icons(docked)).toEqual([[['explorer'], ['readme']], []]);
		expect(shape(docked)).toEqual([['explorer', 'readme'], ['params']]);
	});

	it('goes to a side without any, together or one at a time', () => {
		const from = collapse(DEFAULT_ARRANGEMENT, 'params');
		expect(icons(place(from, ['params', 'readme'], { side: 'left' }))).toEqual([[['params', 'readme']], []]);
		expect(icons(place(from, ['params'], { side: 'left' }))).toEqual([[['params']], [['readme']]]);
	});

	it('joins the box of another slot, which stays collapsed', () => {
		const from = collapse(DEFAULT_ARRANGEMENT, 'explorer', 'params');
		const joined = moveFromScreen(from, ['readme'], { place: 'tab', pane: 'explorer' }, 1600);
		expect(icons(joined)).toEqual([[['explorer', 'readme']], [['params']]]);
	});

	it('takes tabs along that share a slot only because the window is narrow', () => {
		const from = collapse(README_BESIDE, 'explorer');
		const moved: PaneId[] = ['params', 'readme'];
		expect(shape(arrangementOnScreen(from, 900))).toEqual([[], ['params+readme']]);
		const beside = { place: 'icon', side: 'left', beside: 'explorer', before: false } as const;
		expect(icons(moveFromScreen(from, moved, beside, 900))).toEqual([[['explorer'], moved], []]);
		const joined = moveFromScreen(from, moved, { place: 'tab', pane: 'explorer' }, 900);
		expect(icons(joined)).toEqual([[['explorer', ...moved]], []]);
		expect(shape(joined)).toEqual([['explorer+params+readme'], []]);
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
		expect(explorer).toBeGreaterThan(176);
		expect(params).toBeGreaterThan(220);
		expect(widths(sized, 600)).toEqual([176, 220]);
		const together = move(sized, ['explorer', { place: 'tab', pane: 'params' }]);
		expect(widths(together, 600)).toEqual([256]);
	});

	it('stop a drag where the 3D view reaches its minimum', () => {
		const screen = arrangementOnScreen(DEFAULT_ARRANGEMENT, 1200);
		expect(columnMaxWidth(screen, screen.right[0], 1200)).toBe(1200 - 420 - 2 - 280);
	});

	it('fold the column beside the 3D view into tabs while it does not fit', () => {
		expect(shape(arrangementOnScreen(README_BESIDE, 1139))).toEqual([['explorer'], ['params', 'readme']]);
		expect(shape(arrangementOnScreen(README_BESIDE, 1138))).toEqual([['explorer'], ['params+readme']]);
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
		const saved = {
			...collapse(README_BESIDE, 'explorer'),
			widths: { explorer: 300 },
			iconOrder: ['readme', 'params', 'explorer'],
		};
		expect(parseArrangement(JSON.stringify(saved))).toEqual(saved);
	});

	it('adds a pane that is missing, collapsed at the right edge', () => {
		const without = structuredClone(DEFAULT_ARRANGEMENT);
		without.right[0].slots[0].panes = ['params'];
		without.iconOrder = ['params', 'explorer'];
		const read = parseArrangement(JSON.stringify(without));
		expect(shape(read)).toEqual([['explorer'], ['readme', 'params']]);
		expect(collapsedSlots(read, 'right')).toEqual([['readme']]);
		expect(read.iconOrder).toEqual(['params', 'explorer', 'readme']);
	});

	it('leaves out the AI agent in a browser, which does not have it', () => {
		const saved = structuredClone(DEFAULT_ARRANGEMENT);
		saved.right[0].slots[0].panes.push('agent');
		saved.right.unshift({ slots: [{ panes: ['readme'], height: 1 }], width: 300 });
		saved.right[1].slots[0].panes = ['params', 'agent'];
		expect(shape(parseArrangement(JSON.stringify(saved)))).toEqual([['explorer'], ['readme', 'params']]);
	});

	it('falls back to the default for anything malformed', () => {
		const unknown = structuredClone(DEFAULT_ARRANGEMENT) as unknown as { left: { slots: { panes: string[] }[] }[] };
		unknown.left[0].slots[0].panes = ['toString'];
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
			...[
				unknown,
				twice,
				sizeless,
				{ ...DEFAULT_ARRANGEMENT, widths: { explorer: 'wide' } },
				{ ...DEFAULT_ARRANGEMENT, iconOrder: ['readme', 'params'] },
			].map((a) => JSON.stringify(a)),
		]) {
			expect(parseArrangement(bad)).toBe(DEFAULT_ARRANGEMENT);
		}
	});
});

describe('in the desktop app', () => {
	afterEach(() => {
		vi.unstubAllGlobals();
		vi.resetModules();
	});

	async function desktopLayout() {
		vi.stubGlobal('chrome', { webview: { postMessage: () => {} } });
		vi.resetModules();
		return import('./layout');
	}

	it('has the AI agent in every layout, open in one of them', async () => {
		const desktop = await desktopLayout();
		expect(desktop.PANE_IDS).toEqual(['explorer', 'params', 'readme', 'agent']);
		const open = desktop.BUILT_IN_LAYOUTS.filter(
			({ arrangement }) => !desktop.slotOf(arrangement, 'agent').collapsed,
		);
		expect(open.map(({ name }) => name)).toEqual(['Left Stack and Wide Right']);
	});

	it('keeps what was saved before there was an AI agent', async () => {
		const desktop = await desktopLayout();
		const saved = collapse(README_BESIDE, 'explorer');
		const read = desktop.parseArrangement(JSON.stringify(saved));
		expect(read.left).toEqual(saved.left);
		expect(read.right.slice(1)).toEqual(saved.right);
		expect(desktop.collapsedSlots(read, 'right')).toEqual([['agent']]);
	});

	it('gives tabs the width the AI agent needs', async () => {
		const desktop = await desktopLayout();
		const tabs = { slots: [{ panes: ['explorer', 'agent'] as PaneId[], height: 1 }] };
		expect(desktop.columnWidth(tabs, 'minWidth')).toBe(desktop.PANES.agent.minWidth);
		expect(desktop.columnWidth(tabs, 'width')).toBe(desktop.PANES.agent.width);
	});
});
