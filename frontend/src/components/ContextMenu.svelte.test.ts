import { createRawSnippet, flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import ContextMenu from './ContextMenu.svelte';

describe('ContextMenu', () => {
	let menu: Record<string, unknown>;
	let opener: HTMLButtonElement;
	let other: HTMLInputElement;
	const onClose = vi.fn();
	const panel = () => document.querySelector<HTMLElement>('[role="menu"]');
	const props = $state({ open: false, x: 0, y: 0, label: 'Actions', onClose });

	async function openMenu() {
		opener.focus();
		props.open = true;
		flushSync();
		await vi.waitFor(() => expect(document.activeElement).toBe(panel()));
	}

	beforeEach(() => {
		// happy-dom has no popovers.
		HTMLElement.prototype.showPopover = () => {};
		const matches = Element.prototype.matches;
		vi.spyOn(HTMLElement.prototype, 'matches').mockImplementation(function (this: HTMLElement, selector) {
			return selector !== ':popover-open' && matches.call(this, selector);
		});
		opener = document.body.appendChild(document.createElement('button'));
		other = document.body.appendChild(document.createElement('input'));
		onClose.mockReset().mockImplementation(() => (props.open = false));
		const children = createRawSnippet(() => ({ render: () => '<button role="menuitem">Act</button>' }));
		menu = mount(ContextMenu, { target: document.body, props: Object.assign(props, { children }) });
	});

	afterEach(async () => {
		props.open = false;
		await unmount(menu);
		Reflect.deleteProperty(HTMLElement.prototype, 'showPopover');
		document.body.innerHTML = '';
		vi.restoreAllMocks();
	});

	it.each(['Escape', 'Tab'])('closes on %s and gives the focus back to what had it', async (key) => {
		await openMenu();
		window.dispatchEvent(new KeyboardEvent('keydown', { key, cancelable: true }));
		flushSync();
		expect(panel()).toBeNull();
		expect(document.activeElement).toBe(opener);
	});

	it('leaves the focus where an action put it', async () => {
		await openMenu();
		other.focus();
		onClose();
		flushSync();
		expect(document.activeElement).toBe(other);
	});
});
