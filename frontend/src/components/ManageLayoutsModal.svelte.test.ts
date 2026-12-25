import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { DEFAULT_ARRANGEMENT } from '../lib/layout';
import { layouts } from '../lib/layouts.svelte';
import { studio } from '../lib/studioState.svelte';
import ManageLayoutsModal from './ManageLayoutsModal.svelte';

describe('ManageLayoutsModal', () => {
	let modal: Record<string, unknown>;
	const button = (name: string) =>
		[...document.querySelectorAll('button')].find(
			(each) => (each.getAttribute('aria-label') ?? each.textContent?.trim()) === name,
		)!;
	const focused = () =>
		document.activeElement?.getAttribute('aria-label') ?? document.activeElement?.textContent?.trim();
	const press = async (name: string) => {
		button(name).focus();
		button(name).click();
		flushSync();
		await new Promise((resolve) => setTimeout(resolve));
	};

	beforeEach(() => {
		HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
			this.open = true;
		};
		HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
			this.open = false;
		};
		studio.config = {
			...studio.config,
			layouts: [{ name: 'Mine', arrangement: DEFAULT_ARRANGEMENT }],
		};
		layouts.dialog = 'manage';
		modal = mount(ManageLayoutsModal, { target: document.body });
		flushSync();
	});

	afterEach(async () => {
		layouts.dialog = null;
		await unmount(modal);
		document.body.innerHTML = '';
		vi.restoreAllMocks();
	});

	it('keeps the focus on the row while it is renamed or deleted', async () => {
		await press('Delete Mine');
		expect(focused()).toBe('Cancel');
		await press('Cancel');
		expect(focused()).toBe('Delete Mine');
		await press('Rename Mine');
		expect(focused()).toBe('New name for Mine');
		await press('Cancel');
		expect(focused()).toBe('Rename Mine');
	});

	it('moves the focus to Close once a layout is deleted', async () => {
		vi.spyOn(layouts, 'delete').mockImplementation(async () => {
			studio.config = { ...studio.config, layouts: [] };
		});
		await press('Delete Mine');
		await press('Delete');
		expect(focused()).toBe('Close');
	});

	it('gives the focus back when a change fails', async () => {
		vi.spyOn(layouts, 'delete').mockRejectedValue(new Error('disk full'));
		await press('Delete Mine');
		await press('Delete');
		expect(document.body.textContent).toContain('disk full');
		expect(focused()).toBe('Cancel');
	});

	it('says why a name cannot be taken on the box itself', async () => {
		await press('Rename Mine');
		const input = document.querySelector('input')!;
		input.value = 'Single Column';
		input.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		const hint = document.getElementById(input.getAttribute('aria-describedby') ?? '');
		expect(hint?.textContent).toContain('Another layout has this name.');
	});
});
