import { createRawSnippet, flushSync, mount, tick, unmount } from 'svelte';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_ARRANGEMENT, type PaneId } from '../lib/layout';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import Pane from './Pane.svelte';
import PaneRail from './PaneRail.svelte';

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

const isHidden = (pane: HTMLElement) => pane.classList.contains('workspace-pane--hidden');
const tabs = (pane: HTMLElement) => [...pane.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
const header = (pane: HTMLElement) => pane.querySelector<HTMLElement>('.nav-pane__title-row')!;
const openMenu = (on: HTMLElement) => {
	on.dispatchEvent(new MouseEvent('contextmenu', { bubbles: true, cancelable: true }));
	flushSync();
};
const pointer = (type: string, on: EventTarget, clientX: number, clientY: number) => {
	on.dispatchEvent(new PointerEvent(type, { bubbles: true, button: 0, pointerId: 1, clientX, clientY }));
	flushSync();
};
const menuItems = () => [...document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
const choose = (label: string) => {
	menuItems()
		.find((item) => item.textContent?.trim() === label)!
		.click();
	flushSync();
};

describe('Pane', () => {
	// happy-dom has neither popovers nor pointer capture.
	beforeAll(() => {
		HTMLElement.prototype.showPopover = () => {};
		HTMLElement.prototype.setPointerCapture = () => {};
	});
	afterAll(() => {
		Reflect.deleteProperty(HTMLElement.prototype, 'showPopover');
		Reflect.deleteProperty(HTMLElement.prototype, 'setPointerCapture');
	});

	beforeEach(() => {
		workspaceLayout.width = 1600;
		workspaceLayout.height = 900;
		workspaceLayout.setArrangement(DEFAULT_ARRANGEMENT);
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

	it('moves from the menu of its header, then the focus returns to where it was', () => {
		const params = mountPane('params');
		tabs(params)[0].focus();
		openMenu(header(params));
		choose('Move Below Explorer');
		expect(menuItems()).toEqual([]);
		expect(tabs(params)).toEqual([]);
		expect(params.style.marginTop).not.toBe('0px');
		expect(workspaceLayout.preset).toBeUndefined();
	});

	it('offers to move the pane whose tab is right-clicked, not the one in front', () => {
		const params = mountPane('params');
		openMenu(tabs(params)[1]);
		choose('Move Right of 3D View');
		expect(workspaceLayout.tabsWith('params')).toEqual(['params']);
		expect(workspaceLayout.isOnScreen('readme')).toBe(true);
	});

	it('disables a place the window has no room for', () => {
		workspaceLayout.width = 1050;
		const params = mountPane('params');
		openMenu(tabs(params)[1]);
		const disabled = menuItems().filter((item) => item.disabled);
		expect(disabled.map((item) => item.textContent?.trim())).toEqual([
			'Move Left of 3D View',
			'Move Right of 3D View',
		]);
	});

	it('moves by dragging its tab, once the pointer has gone further than a click', () => {
		const readme = tabs(mountPane('params'))[1];
		pointer('pointerdown', readme, 1450, 20);
		pointer('pointermove', readme, 1452, 20);
		expect(workspaceLayout.drag).toBeNull();
		pointer('pointermove', readme, 100, 850);
		expect(workspaceLayout.drag?.panes).toEqual(['readme']);
		expect(workspaceLayout.tabsWith('readme')).toEqual(['params', 'readme']);
		pointer('pointerup', readme, 100, 850);
		expect(workspaceLayout.drag).toBeNull();
		expect(workspaceLayout.tabsWith('readme')).toEqual(['readme']);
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

	it('collapses from its button, a double-click or its menu, and opens again from its icon', async () => {
		const explorer = mountPane('explorer');
		mounted.push(mount(PaneRail, { target: document.body, props: { side: 'left' } }));
		flushSync();
		const button = (label: string) => document.querySelector<HTMLButtonElement>(`button[aria-label="${label}"]`);
		expect(button('Show Explorer')).toBeNull();
		for (const collapse of [
			() => button('Collapse Explorer')!.click(),
			() => header(explorer).dispatchEvent(new MouseEvent('dblclick', { bubbles: true })),
			() => {
				openMenu(header(explorer));
				choose('Collapse');
			},
		]) {
			collapse();
			await tick();
			expect(isHidden(explorer)).toBe(true);
			expect(document.activeElement).toBe(button('Show Explorer'));
			button('Show Explorer')!.click();
			await tick();
			expect(isHidden(explorer)).toBe(false);
			expect(button('Show Explorer')).toBeNull();
			expect(document.activeElement).toBe(button('Collapse Explorer'));
		}
		button('Collapse Explorer')!.dispatchEvent(new MouseEvent('dblclick', { bubbles: true }));
		await tick();
		expect(isHidden(explorer)).toBe(false);
	});

	it('shares a box of icons with its tabs, which opens as one and is dragged by its grip or an icon', async () => {
		mountPane('explorer');
		const params = mountPane('params');
		for (const side of ['left', 'right'] as const)
			mounted.push(mount(PaneRail, { target: document.body, props: { side } }));
		flushSync();
		const boxes = () =>
			[...document.querySelectorAll('.pane-rail__box')].map((box) =>
				[...box.querySelectorAll('button')].map((icon) => icon.getAttribute('aria-label')),
			);
		const collapse = async () => {
			document.querySelector<HTMLButtonElement>('button[aria-label="Collapse Parameters and README"]')!.click();
			await tick();
		};
		const drag = (from: Element, x: number) => {
			pointer('pointerdown', from, 1615, 20);
			pointer('pointermove', from, x, 850);
			pointer('pointerup', from, x, 850);
		};
		await collapse();
		expect(boxes()).toEqual([['Show Parameters', 'Show README']]);
		document.querySelector<HTMLButtonElement>('#pane-rail-params')!.click();
		await tick();
		expect(boxes()).toEqual([]);
		expect(tabs(params)).toHaveLength(2);

		await collapse();
		drag(document.querySelector('.pane-rail__grip')!, 10);
		expect(workspaceLayout.collapsedSlots('left')).toEqual([['params', 'readme']]);
		expect(document.querySelector('.pane-rail--right')).toBeNull();
		drag(document.querySelector('#pane-rail-readme')!, 1590);
		expect(boxes()).toEqual([['Show Parameters'], ['Show README']]);
		expect(document.querySelector('.pane-rail__grip')).toBeNull();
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
			expect(workspaceLayout.arrangement).toBe(DEFAULT_ARRANGEMENT);
		}
	});
});
