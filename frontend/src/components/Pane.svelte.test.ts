import { createRawSnippet, flushSync, mount, tick, unmount } from 'svelte';
import { afterAll, afterEach, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { DEFAULT_ARRANGEMENT, type PaneId } from '../lib/layout';
import { workspaceLayout } from '../lib/workspaceLayout.svelte';
import Pane from './Pane.svelte';

let mounted: Record<string, unknown>[] = [];

function mountPane(pane: PaneId): HTMLElement {
	const target = document.createElement('div');
	document.body.appendChild(target);
	const children = createRawSnippet(() => ({ render: () => `<p>Body of ${pane}</p>` }));
	mounted.push(mount(Pane, { target, props: { pane, id: `test-${pane}`, children } }));
	flushSync();
	return target.querySelector('section')!;
}

const isBehind = (pane: HTMLElement) => pane.classList.contains('workspace-pane--behind');
const tabs = (pane: HTMLElement) => [...pane.querySelectorAll<HTMLButtonElement>('[role="tab"]')];
const menuButton = (pane: HTMLElement) => pane.querySelector<HTMLButtonElement>('[aria-haspopup="menu"]')!;
const menuItems = () => [...document.querySelectorAll<HTMLButtonElement>('[role="menuitem"]')];
const choose = (label: string) => {
	menuItems()
		.find((item) => item.textContent?.trim() === label)!
		.click();
	flushSync();
};

describe('Pane', () => {
	// happy-dom has no popovers.
	beforeAll(() => {
		HTMLElement.prototype.showPopover = () => {};
	});
	afterAll(() => {
		Reflect.deleteProperty(HTMLElement.prototype, 'showPopover');
	});

	beforeEach(() => {
		workspaceLayout.width = 1600;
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

	it('moves from its menu, then the focus returns to the button', () => {
		const params = mountPane('params');
		menuButton(params).click();
		flushSync();
		expect(menuButton(params).getAttribute('aria-expanded')).toBe('true');

		choose('Move Below Explorer');
		expect(menuItems()).toEqual([]);
		expect(document.activeElement).toBe(menuButton(params));
		expect(tabs(params)).toEqual([]);
		expect(params.style.marginTop).not.toBe('0px');
		expect(workspaceLayout.preset).toBeUndefined();
	});

	it('closes its menu when the button is pressed again', () => {
		const params = mountPane('params');
		for (const open of [true, false]) {
			menuButton(params).dispatchEvent(new Event('pointerdown', { bubbles: true }));
			menuButton(params).click();
			flushSync();
			expect(menuItems().length > 0).toBe(open);
		}
	});

	it('disables a place the window has no room for', () => {
		workspaceLayout.width = 1050;
		workspaceLayout.show('readme');
		const readme = mountPane('readme');
		menuButton(readme).click();
		flushSync();
		const disabled = menuItems().filter((item) => item.disabled);
		expect(disabled.map((item) => item.textContent?.trim())).toEqual([
			'Move Left of 3D View',
			'Move Right of 3D View',
		]);
	});
});
