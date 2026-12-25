import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it } from 'vitest';
import { layouts } from '../lib/layouts.svelte';
import LayoutMenu from './LayoutMenu.svelte';

describe('LayoutMenu', () => {
	let menu: Record<string, unknown>;
	const dropdown = () => document.querySelector<HTMLElement>('.dropdown')!;
	const trigger = () => document.querySelector<HTMLElement>('[aria-label="Layout view"]')!;
	const item = () => dropdown().querySelector<HTMLButtonElement>('.dropdown-content button')!;
	const isClosed = () => dropdown().classList.contains('dropdown-close');
	function press(key: string, on: Element = document.activeElement!) {
		const event = new KeyboardEvent('keydown', { key, bubbles: true, cancelable: true });
		on.dispatchEvent(event);
		return event;
	}

	beforeEach(() => {
		menu = mount(LayoutMenu, { target: document.body });
		flushSync();
		trigger().focus();
	});

	afterEach(async () => {
		await unmount(menu);
		layouts.dialog = null;
		document.body.innerHTML = '';
	});

	it('closes on Escape, keeps the focus on its trigger, and opens again with Enter or Space', () => {
		item().focus();
		expect(press('Escape').defaultPrevented).toBe(true);
		expect(isClosed()).toBe(true);
		expect(document.activeElement).toBe(trigger());
		// Closed, it leaves the key to the app.
		expect(press('Escape').defaultPrevented).toBe(false);
		press('Enter');
		expect(isClosed()).toBe(false);
		press('Escape');
		expect(press(' ').defaultPrevented).toBe(true);
		expect(isClosed()).toBe(false);
		press('Escape');
		trigger().click();
		expect(isClosed()).toBe(false);
	});

	it('returns the focus to its trigger after a pick', () => {
		item().focus();
		item().click();
		expect(document.activeElement).toBe(trigger());
		expect(isClosed()).toBe(true);
	});

	it('stays closed when the window is left and come back to', () => {
		press('Escape');
		// The trigger keeps the focus, and is told that it lost it.
		trigger().dispatchEvent(new FocusEvent('focusout', { bubbles: true }));
		expect(isClosed()).toBe(true);
	});

	it('opens again once the focus has left it, but not when a dialog hands the focus back', () => {
		const dialog = document.body.appendChild(document.createElement('dialog'));
		const inDialog = dialog.appendChild(document.createElement('button'));
		const elsewhere = document.body.appendChild(document.createElement('button'));
		press('Escape');
		inDialog.focus();
		expect(isClosed()).toBe(true);
		trigger().focus();
		elsewhere.focus();
		expect(isClosed()).toBe(false);
	});
});
