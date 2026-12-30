import { createRawSnippet, flushSync, mount, tick, unmount } from 'svelte';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it, vi } from 'vitest';
import { DEFAULT_ARRANGEMENT, type PaneId } from '../lib/layout';
import { TABBED_ARRANGEMENT } from '../lib/testing/arrangements';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import Pane from './Pane.svelte';
import PaneDock from './PaneDock.svelte';
import PaneDragPreview from './PaneDragPreview.svelte';

let mounted: Record<string, unknown>[] = [];

function mountPane(pane: PaneId): HTMLElement {
	const target = document.createElement('div');
	target.className = 'workspace';
	document.body.appendChild(target);
	const children = createRawSnippet(() => ({ render: () => `<p>Body of ${pane}</p>` }));
	mounted.push(mount(Pane, { target, props: { pane, id: `test-${pane}`, children } }));
	flushSync();
	return target.querySelector('section')!;
}

/** Mounts the dock, and returns what finds an icon in it. */
function mountDock() {
	mounted.push(mount(PaneDock, { target: document.body }));
	flushSync();
	return (name: string) => document.querySelector<HTMLButtonElement>(`.pane-dock [aria-label="${name}"]`)!;
}

const isHidden = (pane: HTMLElement) => pane.classList.contains('workspace-pane--hidden');
const tabs = (pane: HTMLElement) => [...pane.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
const sectionButton = (pane: HTMLElement) => pane.querySelector<HTMLButtonElement>('button[aria-label="Hide Section"]');
const columnButton = (pane: HTMLElement) =>
	pane.querySelector<HTMLButtonElement>('button[aria-label="Collapse Column"]');
const header = (pane: HTMLElement) => pane.querySelector<HTMLElement>('.nav-pane__title-row')!;
/** Once a drag has begun the workspace has the pointer, as what was pressed may be drawn elsewhere by now. */
const pointer = (type: string, pressed: EventTarget, clientX: number, clientY: number) => {
	const on = workspaceLayout.drag ? document.querySelector('.workspace')! : pressed;
	on.dispatchEvent(new PointerEvent(type, { bubbles: true, button: 0, pointerId: 1, clientX, clientY }));
	flushSync();
};
describe('Pane', () => {
	// happy-dom has no pointer capture.
	beforeAll(() => {
		HTMLElement.prototype.setPointerCapture = () => {};
	});
	afterAll(() => {
		Reflect.deleteProperty(HTMLElement.prototype, 'setPointerCapture');
	});

	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 900;
		workspaceLayout.setArrangement(TABBED_ARRANGEMENT);
		workspaceLayout.show('params');
	});

	afterEach(async () => {
		// A drag ignores the click that ends it for a moment more.
		await new Promise((resolve) => setTimeout(resolve));
		for (const instance of mounted) await unmount(instance);
		mounted = [];
		document.body.innerHTML = '';
	});

	it('shows its title alone, or the tabs of its slot, and one pane of a slot at a time', async () => {
		const explorer = mountPane('explorer');
		const params = mountPane('params');
		const readme = mountPane('readme');
		expect(tabs(explorer)).toEqual([]);
		expect(tabs(params).map((tab) => tab.textContent?.trim())).toEqual(['Parameters', 'README']);
		expect([explorer, params, readme].map(isHidden)).toEqual([false, false, true]);

		tabs(params)[1].click();
		await tick();
		expect([explorer, params, readme].map(isHidden)).toEqual([false, true, false]);
		expect(document.activeElement).toBe(tabs(readme)[1]);
	});

	it('moves by dragging its tab, once the pointer has gone further than a click', () => {
		const readme = tabs(mountPane('params'))[1];
		pointer('pointerdown', readme, 1450, 20);
		pointer('pointermove', readme, 1452, 20);
		expect(workspaceLayout.drag).toBeNull();
		pointer('pointermove', readme, 100, 850);
		expect(workspaceLayout.drag?.panes).toEqual(['readme']);
		// The layout shows it there already, but it is the user's own only once they let go.
		expect(workspaceLayout.tabsWith('readme')).toEqual(['readme']);
		expect(workspaceLayout.arrangement).toBe(TABBED_ARRANGEMENT);
		pointer('pointerup', readme, 100, 850);
		expect(workspaceLayout.drag).toBeNull();
		expect(workspaceLayout.tabsWith('readme')).toEqual(['readme']);
	});

	it('moves with all its tabs by dragging the rest of its header, and keeps the same one in front', async () => {
		const params = mountPane('params');
		tabs(params)[1].click();
		await tick();
		pointer('pointerdown', params.querySelector('[role="tablist"]')!, 1500, 20);
		pointer('pointermove', params, 100, 850);
		expect(workspaceLayout.drag?.panes).toEqual(['params', 'readme']);
		pointer('pointerup', params, 100, 850);
		expect(workspaceLayout.arrangement.left[0].slots.map((slot) => slot.panes)).toEqual([
			['explorer'],
			['params', 'readme'],
		]);
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
	});

	it('puts its tabs in another order by dragging one past the next, and keeps the same one in front', () => {
		const [params, readme] = tabs(mountPane('params'));
		params.getBoundingClientRect = () => new DOMRect(1292, 8, 80, 24);
		readme.getBoundingClientRect = () => new DOMRect(1384, 8, 50, 24);
		pointer('pointerdown', readme, 1400, 20);
		pointer('pointermove', readme, 1300, 20);
		pointer('pointerup', readme, 1300, 20);
		expect(workspaceLayout.tabsWith('readme')).toEqual(['readme', 'params']);
		expect(workspaceLayout.isOnScreen('params')).toBe(true);
	});

	it('slides its tabs when their order changes, and not after a pane that is resized', async () => {
		const both = tabs(mountPane('params'));
		let x = 0;
		// Never in the same place twice, as while the pane they are in is resized.
		for (const tab of both) tab.getBoundingClientRect = () => new DOMRect(x++, 8, 80, 24);
		const animate = vi.fn(() => ({ cancel: () => {} }) as unknown as Animation);
		for (const tab of both) tab.animate = animate;

		const resize = workspaceLayout.startColumnResize('right', 0);
		for (const distance of [-10, -20, -30]) {
			resize(distance);
			await tick();
		}
		expect(animate).not.toHaveBeenCalled();

		workspaceLayout.move(['readme'], { place: 'tab', pane: 'params', before: true });
		await tick();
		expect(tabs(document.body).map((tab) => tab.dataset.pane)).toEqual(['readme', 'params']);
		expect(animate).toHaveBeenCalled();
	});

	it('selects no text while the pointer is down on its header', () => {
		const explorer = mountPane('explorer');
		const selects = () => explorer.dispatchEvent(new Event('selectstart', { bubbles: true, cancelable: true }));
		expect(selects()).toBe(true);
		pointer('pointerdown', header(explorer), 50, 10);
		expect(selects()).toBe(false);
		pointer('pointermove', header(explorer), 400, 500);
		expect(selects()).toBe(false);
		pointer('pointerup', header(explorer), 50, 500);
		expect(selects()).toBe(true);
	});

	it('collapses from its button, a double-click or its icon in the dock, which opens it again', async () => {
		const explorer = mountPane('explorer');
		const icon = mountDock()('Explorer');
		expect(icon.getAttribute('aria-pressed')).toBe('true');
		const button = () => columnButton(explorer)!;
		for (const collapse of [
			() => button().click(),
			() => header(explorer).dispatchEvent(new MouseEvent('dblclick', { bubbles: true })),
			() => icon.click(),
		]) {
			collapse();
			await tick();
			expect(isHidden(explorer)).toBe(true);
			expect(icon.getAttribute('aria-pressed')).toBe('false');
			icon.click();
			await tick();
			expect(isHidden(explorer)).toBe(false);
		}
		button().click();
		await tick();
		expect(document.activeElement).toBe(icon);
		icon.click();
		await tick();
		button().dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
		await tick();
		expect(isHidden(explorer)).toBe(false);
	});

	it('is brought forward or collapsed from the dock, where only the icon of a pane on screen is lit', async () => {
		const panes = (['explorer', 'params', 'readme'] as const).map(mountPane);
		const [explorer, params, readme] = panes;
		const icon = mountDock();
		const lit = () =>
			['Explorer', 'Parameters', 'README'].map((name) => icon(name).getAttribute('aria-pressed') === 'true');
		const click = async (button: HTMLButtonElement) => {
			button.click();
			await tick();
		};
		const states = () =>
			['Explorer', 'Parameters', 'README'].map((name) => icon(name).getAttribute('data-pane-state'));
		expect(lit()).toEqual([true, true, false]);
		expect(states()).toEqual(['visible', 'visible', 'tabbed']);
		expect(icon('Parameters').title).toBe('Hide Parameters');
		expect(icon('README').title).toBe('Show README');
		await click(icon('README'));
		expect(panes.map(isHidden)).toEqual([false, true, false]);
		expect(states()).toEqual(['visible', 'tabbed', 'visible']);
		await click(icon('README'));
		expect(panes.map(isHidden)).toEqual([false, false, true]);
		expect(states()).toEqual(['visible', 'visible', 'collapsed']);

		await click(icon('README'));
		workspaceLayout.move(['explorer'], { place: 'above', pane: 'params' });
		await tick();
		expect([explorer, params, readme].map((pane) => columnButton(pane) !== null)).toEqual([true, false, false]);
		await click(columnButton(explorer)!);
		expect(lit()).toEqual([false, false, false]);
		await click(icon('Parameters'));
		expect(states()).toEqual(['visible', 'visible', 'tabbed']);
		expect(panes.map(isHidden)).toEqual([false, false, true]);
	});

	it('has a button to hide its section in every slot of a stack, and only there', async () => {
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
		const [explorer, params, readme] = (['explorer', 'params', 'readme'] as const).map(mountPane);
		const buttons = () =>
			[explorer, params, readme].map((pane) => [sectionButton(pane), columnButton(pane)].map(Boolean));
		expect(buttons()).toEqual([
			[false, true],
			[true, true],
			[true, false],
		]);
		sectionButton(readme)!.click();
		await tick();
		expect(isHidden(readme)).toBe(true);
		expect(isHidden(params)).toBe(false);
		expect(sectionButton(params)).toBeNull();
	});

	it('is framed in the dock with neighbours it shares a slot with, and lit when one is pointed at', () => {
		// Another test may have moved the icons.
		workspaceLayout.dockOrder = ['explorer', 'params', 'readme'];
		const icon = mountDock();
		const item = (name: string) => icon(name).parentElement!;
		expect(item('Explorer').className).not.toContain('--group');
		expect(item('Parameters').classList).toContain('pane-dock__item--grouped');
		expect(item('Parameters').classList).toContain('pane-dock__item--group-start');
		expect(item('README').classList).toContain('pane-dock__item--grouped');
		expect(item('README').classList).toContain('pane-dock__item--group-end');

		item('Parameters').dispatchEvent(new PointerEvent('pointerenter'));
		flushSync();
		expect(item('Parameters').classList).toContain('pane-dock__item--group-hovered');
		expect(item('README').classList).toContain('pane-dock__item--group-hovered');

		// Even if saved dockOrder splits a group, dockIcons keeps its members adjacent and framed.
		workspaceLayout.dockOrder = ['params', 'explorer', 'readme'];
		flushSync();
		expect(workspaceLayout.dockIcons).toEqual(['params', 'readme', 'explorer']);
		expect(item('Parameters').classList).toContain('pane-dock__item--group-start');
		expect(item('README').classList).toContain('pane-dock__item--group-end');
		workspaceLayout.dockOrder = ['explorer', 'params', 'readme'];
		flushSync();
		expect(item('Parameters').classList).not.toContain('pane-dock__item--group-collapsed');

		workspaceLayout.collapse(['readme']);
		flushSync();
		expect(item('Parameters').classList).toContain('pane-dock__item--grouped');
		expect(item('README').classList).toContain('pane-dock__item--grouped');
		expect(item('Parameters').classList).not.toContain('pane-dock__item--group-collapsed');
		expect(item('README').classList).not.toContain('pane-dock__item--group-collapsed');

		workspaceLayout.collapse(['params']);
		flushSync();
		expect(item('Parameters').classList).toContain('pane-dock__item--grouped');
		expect(item('Parameters').classList).toContain('pane-dock__item--group-collapsed');
		expect(item('README').classList).toContain('pane-dock__item--group-collapsed');
	});

	it('collapses where it is dropped on the dock, and an icon dragged there only changes the order', () => {
		const explorer = mountPane('explorer');
		const icon = mountDock();
		const drag = (from: Element, x: number, y: number) => {
			pointer('pointerdown', from, 50, 10);
			pointer('pointermove', from, x, y);
			pointer('pointerup', from, x, y);
		};
		drag(header(explorer), -10, 400);
		expect(workspaceLayout.isCollapsed('explorer')).toBe(true);
		drag(icon('Explorer'), 100, 400);
		expect(workspaceLayout.isCollapsed('explorer')).toBe(false);
		drag(icon('Explorer'), -10, 400);
		expect(workspaceLayout.isCollapsed('explorer')).toBe(false);
		expect(workspaceLayout.dockOrder).toEqual(['params', 'readme', 'explorer']);
		drag(icon('README'), -10, 400);
		expect(workspaceLayout.dockOrder).toEqual(['explorer', 'params', 'readme']);
	});

	describe('grouped with another in the dock', () => {
		/** The dock with the Explorer from 5 to 31, and the group under it, whose handle is from 33 to 45. */
		function mountGroupedDock() {
			workspaceLayout.dockOrder = ['explorer', 'params', 'readme'];
			mountPane('explorer');
			const icon = mountDock();
			mounted.push(mount(PaneDragPreview, { target: document.body }));
			const item = (name: string) => icon(name).closest<HTMLElement>('.pane-dock__item')!;
			const place = (name: string, top: number, height: number) =>
				(item(name).getBoundingClientRect = () => new DOMRect(-32, top, 26, height));
			place('Explorer', 5, 26);
			place('Parameters', 33, 38);
			place('README', 73, 26);
			const handle = () => document.querySelector<HTMLElement>('.pane-dock__group-handle')!;
			const label = () => document.querySelector('.pane-drag-label')?.textContent?.trim();
			return { icon, item, place, handle, label };
		}

		it('has a handle above the first icon of the group, and no other', () => {
			const { item, handle } = mountGroupedDock();
			expect(document.querySelectorAll('.pane-dock__group-handle')).toHaveLength(1);
			expect(item('Parameters').firstElementChild).toBe(handle());
			workspaceLayout.move(['readme'], { place: 'below', pane: 'params' });
			flushSync();
			expect(handle()).toBeNull();
		});

		it('moves with its group by the handle, which never reorders the icons in it', () => {
			const { item, place, handle, label } = mountGroupedDock();
			const isLit = () =>
				['Parameters', 'README'].map((name) =>
					item(name).classList.contains('pane-dock__item--group-dragging'),
				);
			const pressed = handle();
			pointer('pointerdown', pressed, -20, 40);
			pointer('pointermove', pressed, -20, 90);
			expect(workspaceLayout.dockIcons).toEqual(['explorer', 'params', 'readme']);
			expect(isLit()).toEqual([true, true]);
			expect(label()).toBe('Parameters and README');
			pointer('pointermove', pressed, 10, 10);
			expect(workspaceLayout.dockIcons).toEqual(['params', 'readme', 'explorer']);
			expect(isLit()).toEqual([true, true]);
			expect(label()).toBe('Parameters and README');
			pointer('pointerup', pressed, 10, 10);
			expect(workspaceLayout.dockOrder).toEqual(['params', 'readme', 'explorer']);
			expect(isLit()).toEqual([false, false]);

			place('Parameters', 5, 38);
			place('README', 45, 26);
			place('Explorer', 73, 26);
			pointer('pointerdown', handle(), -20, 10);
			pointer('pointermove', handle(), -20, 90);
			pointer('pointerup', handle(), -20, 90);
			expect(workspaceLayout.dockOrder).toEqual(['explorer', 'params', 'readme']);
			expect(workspaceLayout.arrangement).toBe(TABBED_ARRANGEMENT);
		});

		it('is reordered within the group by its icon, which takes the group along past others', () => {
			const { icon, label } = mountGroupedDock();
			pointer('pointerdown', icon('README'), -20, 85);
			pointer('pointermove', icon('README'), -20, 60);
			expect(workspaceLayout.dockIcons).toEqual(['explorer', 'readme', 'params']);
			expect(label()).toBe('README');
			pointer('pointermove', icon('README'), -20, 10);
			expect(workspaceLayout.dockIcons).toEqual(['params', 'readme', 'explorer']);
			expect(label()).toBe('Parameters and README');
			pointer('pointerup', icon('README'), -20, 10);
			expect(workspaceLayout.dockOrder).toEqual(['params', 'readme', 'explorer']);
		});
	});

	it('stays put when a drag is cancelled with Escape or let go where it cannot land', () => {
		const explorer = mountPane('explorer');
		const cancel = () => window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }));
		for (const [x, finish] of [
			[1400, cancel],
			[100, () => pointer('pointerup', header(explorer), 100, 500)],
		] as const) {
			pointer('pointerdown', header(explorer), 50, 10);
			pointer('pointermove', header(explorer), x, 500);
			expect(workspaceLayout.drag).not.toBeNull();
			finish();
			expect(workspaceLayout.drag).toBeNull();
			expect(workspaceLayout.arrangement).toBe(TABBED_ARRANGEMENT);
		}
	});

	it('has its dock icon take the focus when it is hidden with the focus in it', async () => {
		const params = mountPane('params');
		const icon = mountDock();
		const body = params.querySelector('p')!;
		body.tabIndex = 0;
		body.focus();
		workspaceLayout.collapse(['params']);
		flushSync();
		await tick();
		expect(document.activeElement).toBe(icon('Parameters'));
	});
});
