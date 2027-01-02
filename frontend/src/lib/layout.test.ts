import { afterEach, describe, expect, it, vi } from 'vitest';
import {
	arrangementOnScreen,
	collapsePanes,
	BUILT_IN_LAYOUTS,
	BUILT_IN_NAMES,
	columnMaxWidth,
	columnOf,
	columnWidth,
	DEFAULT_ARRANGEMENT,
	foldToFit,
	isCollapsed,
	moveFromScreen,
	movePanes,
	openPanes,
	PANES,
	parseArrangement,
	sameArrangement,
	slotHeights,
	withoutCollapsed,
	workspaceGrid,
	type Arrangement,
	type Destination,
	type PaneId,
} from './layout';
import { TABBED_ARRANGEMENT } from './testing/arrangements';

const layout = (name: string) => BUILT_IN_LAYOUTS.find((l) => l.name === name)!.arrangement;
const grid = (arrangement: Arrangement, width = 1600) => workspaceGrid(arrangementOnScreen(arrangement, width), 901);

/** Each side's columns as their slots, from the window's edge in: "explorer/params+readme" is two slots. */
const shape = ({ left, right }: Arrangement) =>
	[left, right].map((side) => side.map((c) => c.slots.map((slot) => slot.panes.join('+')).join('/')));

const move = (from: Arrangement, ...moves: [PaneId, Destination][]) =>
	moves.reduce((arrangement, [pane, to]) => movePanes(arrangement, [pane], to), from);

/** The Explorer, and beside it the parameters with the README's tab, both on the left. */
const LEFT_COLUMNS = move(
	layout('Left Sidebar'),
	['params', { place: 'column', side: 'left' }],
	['readme', { place: 'tab', pane: 'params' }],
);
const README_BESIDE = move(TABBED_ARRANGEMENT, ['readme', { place: 'column', side: 'right' }]);

describe('the built-in layouts', () => {
	it('leave out the AI agent in a browser, and keep variables collapsed by default', () => {
		expect(BUILT_IN_LAYOUTS.map(({ name }) => name)).toEqual(['Default', 'Left Sidebar']);
		expect(BUILT_IN_NAMES).toContain('AI Focus');
		expect(shape(withoutCollapsed(DEFAULT_ARRANGEMENT))).toEqual([['explorer'], ['params/readme']]);
		expect(shape(withoutCollapsed(layout('Left Sidebar')))).toEqual([['explorer/params+readme'], []]);
		for (const { name, arrangement } of BUILT_IN_LAYOUTS) {
			expect(isCollapsed(arrangement, 'variables'), name).toBe(true);
			expect(arrangement.collapsedGroups, name).toContainEqual(['variables']);
		}
	});

	it('have the widths of the panes they show', () => {
		expect(columnOf(DEFAULT_ARRANGEMENT, 'readme').width).toBe(PANES.readme.width);
		expect(columnOf(DEFAULT_ARRANGEMENT, 'variables').width).toBe(PANES.variables.width);
	});
});

describe('workspaceGrid', () => {
	it('lays out columns, tabs and stacks', () => {
		const right = grid(TABBED_ARRANGEMENT);
		expect(right.templateColumns).toBe('280px 1px minmax(0, 1fr) 1px 320px');
		expect(right.panes.params).toEqual({ column: 5, top: 0, height: undefined });
		expect(right.panes.readme).toEqual(right.panes.params);
		expect(right.viewport).toEqual({ column: 3 });
		expect(right.slotSplitters).toEqual([]);

		const side = grid(LEFT_COLUMNS);
		expect(side.templateColumns).toBe('280px 1px 320px 1px minmax(0, 1fr)');

		const single = grid(layout('Left Sidebar'));
		expect(single.templateColumns).toBe('320px 1px minmax(0, 1fr)');
		expect(single.panes.explorer).toEqual({ column: 1, top: 0, height: 450 });
		expect(single.slotSplitters).toMatchObject([{ name: 'the Explorer', placement: { top: 450, height: 1 } }]);
		expect(single.panes.params).toEqual({ column: 1, top: 451, height: undefined });
	});

	it('gives each column its own slots, and a splitter on the side facing the 3D view', () => {
		const stacked = move(DEFAULT_ARRANGEMENT, ['explorer', { place: 'column', side: 'right' }]);
		const { templateColumns, slotSplitters, columnSplitters } = grid(stacked);
		expect(templateColumns).toBe('minmax(0, 1fr) 1px 280px 1px 360px');
		expect(slotSplitters.map((s) => s.placement.column)).toEqual([5]);
		expect(columnSplitters.map((s) => [s.side, s.column, s.name, s.placement.column])).toEqual([
			['right', 1, 'the Explorer', 2],
			['right', 0, 'the parameters and README', 4],
		]);
	});
});

describe('movePanes', () => {
	const from = TABBED_ARRANGEMENT;

	it('gives a pane a column of its own beside the 3D view, or a place at another slot', () => {
		expect(shape(withoutCollapsed(README_BESIDE))).toEqual([['explorer'], ['params', 'readme']]);
		expect(shape(withoutCollapsed(move(from, ['params', { place: 'above', pane: 'explorer' }])))).toEqual([
			['params/explorer'],
			['readme'],
		]);
		expect(shape(withoutCollapsed(move(from, ['params', { place: 'below', pane: 'readme' }])))).toEqual([
			['explorer'],
			['readme/params'],
		]);
		expect(shape(withoutCollapsed(move(from, ['explorer', { place: 'tab', pane: 'readme' }])))).toEqual([
			[],
			['params+readme+explorer'],
		]);
	});

	it('puts a tab before or after another, in its own slot without resizing the column', () => {
		const narrow = structuredClone(from);
		columnOf(narrow, 'params').width = 230;
		const swapped = move(narrow, ['readme', { place: 'tab', pane: 'params', before: true }]);
		expect(shape(withoutCollapsed(swapped))).toEqual([['explorer'], ['readme+params']]);
		expect(columnOf(swapped, 'params')).toMatchObject({
			width: 230,
			slots: columnOf(narrow, 'params').slots.map(({ height }) => ({ height })),
		});
		expect(arrangementOnScreen(swapped, 1600).right[0].width).toBe(230);
		expect(shape(move(swapped, ['readme', { place: 'tab', pane: 'params' }]))).toEqual(shape(from));

		const between = move(from, ['explorer', { place: 'tab', pane: 'readme', before: true }]);
		expect(shape(withoutCollapsed(between))).toEqual([[], ['params+explorer+readme']]);
	});

	it('moves the panes of a slot together', () => {
		const together = (to: Destination) => shape(withoutCollapsed(movePanes(from, ['params', 'readme'], to)));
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
		expect(columnOf(joined, 'params').slots.map((slot) => slot.height)).toEqual([0.5, 0.5]);
		expect(move(joined, ['explorer', { place: 'column', side: 'left' }]).left[0].width).toBe(400);
	});

	it('keeps the width of a column that moves whole', () => {
		const narrow = structuredClone(from);
		columnOf(narrow, 'params').width = 260;
		const together = movePanes(narrow, ['params', 'readme'], { place: 'column', side: 'left' });
		expect(shape(withoutCollapsed(together))).toEqual([['explorer', 'params+readme'], []]);
		expect(together.left[1].width).toBe(260);
		expect(move(narrow, ['params', { place: 'column', side: 'left' }]).left[1].width).toBe(320);
	});

	it('gets back to an arrangement one move at a time', () => {
		const back = move(README_BESIDE, ['readme', { place: 'tab', pane: 'params' }]);
		expect(sameArrangement(back, from)).toBe(true);
		const single = move(
			from,
			['params', { place: 'below', pane: 'explorer' }],
			['readme', { place: 'tab', pane: 'params' }],
		);
		expect(sameArrangement(single, layout('Left Sidebar'))).toBe(true);
	});
});

describe('a collapsed pane', () => {
	it('leaves its room to the rest of its column, or to the 3D view', () => {
		const single = grid(collapsePanes(layout('Left Sidebar'), ['explorer']));
		expect(single.panes).toEqual({
			params: { column: 1, top: 0, height: undefined },
			readme: { column: 1, top: 0, height: undefined },
		});
		expect(single.slotSplitters).toEqual([]);
		expect(grid(collapsePanes(TABBED_ARRANGEMENT, ['explorer'])).templateColumns).toBe('minmax(0, 1fr) 1px 320px');
	});

	it('needs no room, so another column need not fold', () => {
		expect(shape(arrangementOnScreen(README_BESIDE, 1000))).toEqual([['explorer'], ['params+readme']]);
		const without = arrangementOnScreen(collapsePanes(README_BESIDE, ['explorer']), 1000);
		expect(shape(without)).toEqual([[], ['params', 'readme']]);
	});

	it('keeps its place while others move or fold', () => {
		const from = collapsePanes(LEFT_COLUMNS, ['params', 'readme']);
		const moved = move(from, ['explorer', { place: 'column', side: 'right' }]);
		expect(shape(moved)).toEqual([['params+readme'], ['variables', 'explorer']]);
		expect(isCollapsed(moved, 'readme')).toBe(true);

		const stacked = collapsePanes(move(README_BESIDE, ['explorer', { place: 'above', pane: 'readme' }]), [
			'explorer',
		]);
		expect(shape(foldToFit(stacked, 900))).toEqual([[], ['variables', 'params+readme', 'explorer']]);
	});

	it('does not count as another arrangement', () => {
		expect(sameArrangement(collapsePanes(TABBED_ARRANGEMENT, ['explorer']), TABBED_ARRANGEMENT)).toBe(true);
	});
});

describe('collapsing', () => {
	const collapsed = (arrangement: Arrangement) =>
		(['explorer', 'params', 'readme'] as const).filter((pane) => isCollapsed(arrangement, pane));
	const onScreen = (arrangement: Arrangement) => shape(arrangementOnScreen(arrangement, 1600));

	it('takes one tab of several off the screen, and opens it where it was among them', () => {
		const one = collapsePanes(TABBED_ARRANGEMENT, ['params']);
		expect(onScreen(one)).toEqual([['explorer'], ['readme']]);
		expect(onScreen(openPanes(one, ['params']))).toEqual([['explorer'], ['params+readme']]);
	});

	it('opens together what was collapsed together, and nothing else', () => {
		const readme = collapsePanes(README_BESIDE, ['readme']);
		const all = collapsePanes(readme, ['explorer', 'params']);
		expect(collapsed(openPanes(all, ['params']))).toEqual(['readme']);
		expect(collapsed(openPanes(all, ['readme']))).toEqual(['explorer', 'params']);
	});

	it('leaves a pane where it was when others move, and opens only the one that is moved', () => {
		const one = collapsePanes(TABBED_ARRANGEMENT, ['params']);
		const without = move(one, ['readme', { place: 'below', pane: 'explorer' }]);
		expect(shape(without)).toEqual([['explorer/readme'], ['variables', 'params']]);
		expect(collapsed(without)).toEqual(['params']);

		const both = collapsePanes(TABBED_ARRANGEMENT, ['params', 'readme']);
		const dragged = move(both, ['readme', { place: 'below', pane: 'explorer' }]);
		expect(collapsed(dragged)).toEqual(['params']);
		expect(collapsed(openPanes(dragged, ['params']))).toEqual([]);
	});
});

describe('sizes on screen', () => {
	const sized = structuredClone(TABBED_ARRANGEMENT);
	sized.left[0].width = 300;
	columnOf(sized, 'params').width = 700;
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
		expect(explorer).toBeGreaterThan(208);
		expect(params).toBeGreaterThan(220);
		expect(widths(sized, 600)).toEqual([208, 220]);
		const together = move(sized, ['explorer', { place: 'tab', pane: 'params' }]);
		expect(widths(together, 600)).toEqual([256]);
	});

	it('stop a drag where the 3D view reaches its minimum', () => {
		const screen = arrangementOnScreen(TABBED_ARRANGEMENT, 1200);
		expect(columnMaxWidth(screen, screen.right[0], 1200)).toBe(1200 - 420 - 2 - 280);
	});

	it('fold the column beside the 3D view into tabs while it does not fit', () => {
		expect(shape(arrangementOnScreen(README_BESIDE, 1171))).toEqual([['explorer'], ['params', 'readme']]);
		expect(shape(arrangementOnScreen(README_BESIDE, 1170))).toEqual([['explorer'], ['params+readme']]);
		const single = move(layout('Left Sidebar'), ['readme', { place: 'column', side: 'left' }]);
		expect(shape(arrangementOnScreen(single, 900))).toEqual([['explorer/params+readme'], []]);
	});

	it('leave tabs in a stack room for the button that hides their section', () => {
		const alone = columnOf(TABBED_ARRANGEMENT, 'params');
		const stacked = layout('Left Sidebar').left[0];
		expect(columnWidth(stacked, 'minWidth')).toBeGreaterThan(columnWidth(alone, 'minWidth'));
		expect(columnWidth(stacked, 'width')).toBe(columnWidth(alone, 'width'));
	});

	it('keep every slot tall enough to use', () => {
		const column = structuredClone(layout('Left Sidebar').left[0]);
		column.slots[0].height = 0.001;
		expect(slotHeights(column, 701)).toEqual([100, 600]);
	});
});

describe('parseArrangement', () => {
	it('reads back what was saved', () => {
		const saved = {
			...collapsePanes(README_BESIDE, ['explorer']),
			widths: { explorer: 300 },
		};
		expect(parseArrangement(JSON.stringify(saved))).toEqual(saved);
	});

	it('adds a pane that is missing, collapsed at the right edge', () => {
		const without = structuredClone(TABBED_ARRANGEMENT);
		columnOf(without, 'params').slots[0].panes = ['params'];
		const read = parseArrangement(JSON.stringify(without));
		expect(shape(read)).toEqual([['explorer'], ['readme', 'variables', 'params']]);
		expect(isCollapsed(read, 'readme')).toBe(true);
	});

	it("leaves out the desktop app's panes in a browser, which does not have them", () => {
		const saved = structuredClone(TABBED_ARRANGEMENT);
		columnOf(saved, 'params').slots[0].panes = ['params', 'agent'];
		saved.right.unshift({ slots: [{ panes: ['readme'], height: 1 }], width: 300 });
		saved.right.unshift({ slots: [{ panes: ['terminal'], height: 1 }], width: 420 });
		saved.right.unshift({ slots: [{ panes: ['git'], height: 1 }], width: 340 });
		expect(shape(parseArrangement(JSON.stringify(saved)))).toEqual([
			['explorer'],
			['readme', 'variables', 'params'],
		]);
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
				{ ...DEFAULT_ARRANGEMENT, collapsedGroups: ['params'] },
				{ ...DEFAULT_ARRANGEMENT, widths: { explorer: 'wide' } },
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

	it('has the AI agent in every layout, open in all but the sidebar', async () => {
		const desktop = await desktopLayout();
		expect(desktop.PANE_IDS).toEqual(['explorer', 'params', 'readme', 'agent', 'terminal', 'git', 'variables']);
		const open = desktop.BUILT_IN_LAYOUTS.filter(({ arrangement }) => !desktop.isCollapsed(arrangement, 'agent'));
		expect(open.map(({ name }) => name)).toEqual(['Default', 'AI Focus']);
		expect(shape(desktop.withoutCollapsed(desktop.DEFAULT_ARRANGEMENT))).toEqual([
			['explorer'],
			['params/agent+readme'],
		]);
		expect(desktop.columnOf(desktop.DEFAULT_ARRANGEMENT, 'agent').width).toBe(desktop.PANES.agent.width);
	});

	it.each(['terminal', 'git', 'variables'] as const)(
		'has the %s pane in every layout, always collapsed',
		async (pane) => {
			const desktop = await desktopLayout();
			expect(desktop.BUILT_IN_LAYOUTS.map(({ name }) => name)).toEqual(['Default', 'Left Sidebar', 'AI Focus']);
			for (const { name, arrangement } of desktop.BUILT_IN_LAYOUTS) {
				expect(desktop.panesOf(arrangement), name).toContain(pane);
				expect(desktop.isCollapsed(arrangement, pane), name).toBe(true);
				// Opens by itself, not with whatever else is collapsed.
				expect(desktop.columnOf(arrangement, pane).width, name).toBe(desktop.PANES[pane].width);
				expect(arrangement.collapsedGroups, name).toContainEqual([pane]);
			}
		},
	);

	it('keeps what was saved before there was an AI agent', async () => {
		const desktop = await desktopLayout();
		const saved = collapsePanes(README_BESIDE, ['explorer']);
		const read = desktop.parseArrangement(JSON.stringify(saved));
		expect(read.left).toEqual(saved.left);
		expect(read.right.slice(3)).toEqual(saved.right);
		expect(isCollapsed(read, 'agent')).toBe(true);
	});

	it.each(['agent', 'terminal'] as const)('gives tabs the width the %s pane needs', async (pane) => {
		const desktop = await desktopLayout();
		const tabs = { slots: [{ panes: ['explorer', pane] as PaneId[], height: 1 }] };
		expect(desktop.columnWidth(tabs, 'minWidth')).toBe(desktop.PANES[pane].minWidth);
		expect(desktop.columnWidth(tabs, 'width')).toBe(desktop.PANES[pane].width);
	});

	it('does not widen tabs for source control, whose text wraps', async () => {
		const desktop = await desktopLayout();
		const tabs = { slots: [{ panes: ['explorer', 'git'] as PaneId[], height: 1 }] };
		expect(desktop.columnWidth(tabs, 'minWidth')).toBe(220);
	});

	it('has room for all seven panes in one slot', async () => {
		const desktop = await desktopLayout();
		const tabs = { slots: [{ panes: [...desktop.PANE_IDS], height: 1 }] };
		expect(desktop.columnWidth(tabs, 'minWidth')).toBeGreaterThanOrEqual(400);
	});
});

describe('panes dragged together out of a window that widened meanwhile', () => {
	it('leave every column they were in, so none is there twice', () => {
		const apart = move(TABBED_ARRANGEMENT, ['readme', { place: 'column', side: 'right' }]);
		// Narrow, the two are tabs of one slot and are dragged as one; wide again at the drop, they are not.
		const moved = moveFromScreen(apart, ['params', 'readme'], { place: 'below', pane: 'explorer' }, 1600);
		expect(shape(withoutCollapsed(moved))).toEqual([['explorer/params+readme'], []]);
	});
});

describe('an arrangement saved where there were more panes', () => {
	it('keeps nothing of the ones this window lacks, also among the collapsed', () => {
		const saved = collapsePanes(TABBED_ARRANGEMENT, ['explorer', 'agent']);
		saved.right = [...saved.right, { width: 520, slots: [{ height: 1, panes: ['agent'] }] }];
		expect(parseArrangement(JSON.stringify(saved)).collapsedGroups).toEqual([['variables'], ['explorer']]);
	});
});
