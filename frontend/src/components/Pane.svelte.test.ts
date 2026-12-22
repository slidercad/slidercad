import { createRawSnippet, flushSync, mount, tick, unmount } from 'svelte';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_ARRANGEMENT, type PaneId } from '../lib/layout';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import Pane from './Pane.svelte';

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

const isBehind = (pane: HTMLElement) => pane.classList.contains('workspace-pane--behind');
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
		expect([explorer, params, readme].map(isBehind)).toEqual([false, false, true]);

		tabs(params)[1].click();
		await tick();
		expect([explorer, params, readme].map(isBehind)).toEqual([false, true, false]);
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
		expect(workspaceLayout.isInFront('readme')).toBe(true);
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
		expect(workspaceLayout.drag?.pane).toBe('readme');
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
		expect(workspaceLayout.isInFront('params')).toBe(true);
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
