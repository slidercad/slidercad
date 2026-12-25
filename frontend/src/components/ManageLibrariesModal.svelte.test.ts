import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

const onDisk = new Set(['/docs/slidercad/taken']);
const createLibrary = vi.fn();
const saveConfig = vi.fn();
vi.mock('../lib/api', async (original) => ({
	...(await original<typeof import('../lib/api')>()),
	getSetupDefaults: () => Promise.resolve({ default_my_models_dir: '/docs/slidercad/my-models' }),
	inspectSetupDir: (path: string) => Promise.resolve({ ok: true, info: { path, exists: onDisk.has(path) } }),
	createLibrary: (path: string) => createLibrary(path),
	saveConfig: (libraries: unknown) => saveConfig(libraries),
}));

import { studio } from '../lib/studioState.svelte';
import ManageLibrariesModal from './ManageLibrariesModal.svelte';

describe('ManageLibrariesModal', () => {
	let modal: Record<string, unknown>;
	const text = () => document.body.textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...document.querySelectorAll('button')].find(
			(each) => (each.getAttribute('aria-label') ?? each.textContent?.trim()) === name,
		)!;

	async function addLibrary(name: string) {
		button('New library…').click();
		await vi.waitFor(() => expect(text()).toContain('A folder of your own in /docs/slidercad'));
		const input = document.querySelector<HTMLInputElement>('[aria-label="Library name"]')!;
		input.value = name;
		input.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		button('Add').click();
	}

	beforeEach(() => {
		HTMLDialogElement.prototype.showModal ??= function (this: HTMLDialogElement) {
			this.open = true;
		};
		HTMLDialogElement.prototype.close ??= function (this: HTMLDialogElement) {
			this.open = false;
		};
		vi.spyOn(studio, 'refreshLibraryStatus').mockResolvedValue();
		vi.spyOn(studio, 'applySavedConfig').mockResolvedValue();
		createLibrary.mockReset().mockResolvedValue({ ok: true });
		saveConfig.mockReset().mockResolvedValue({ config: { libraries: [] } });
		studio.config = { ...studio.config, libraries: [] };
		studio.librariesOpen = true;
		modal = mount(ManageLibrariesModal, { target: document.body });
		flushSync();
	});

	afterEach(async () => {
		studio.librariesOpen = false;
		await unmount(modal);
		document.body.innerHTML = '';
		vi.restoreAllMocks();
	});

	it('makes the folder of a new library only on Save', async () => {
		await addLibrary('My Brackets');
		await vi.waitFor(() => expect(text()).toContain('/docs/slidercad/my-brackets'));
		expect(createLibrary).not.toHaveBeenCalled();
		button('Save').click();
		await vi.waitFor(() => expect(saveConfig).toHaveBeenCalled());
		expect(createLibrary).toHaveBeenCalledExactlyOnceWith('/docs/slidercad/my-brackets');
		expect(saveConfig.mock.calls[0][0]).toMatchObject([
			{ name: 'My Brackets', path: '/docs/slidercad/my-brackets' },
		]);
	});

	it('does not take over a folder that is already there', async () => {
		await addLibrary('Taken');
		await vi.waitFor(() => expect(text()).toContain('There already is a folder /docs/slidercad/taken'));
		expect(text()).toContain('Model Libraries (0)');
	});

	it('starts the download, not Save, on Enter in the repository field', async () => {
		studio.hasDesktop = true;
		flushSync();
		button('Download a library from GitHub…').click();
		flushSync();
		const input = document.querySelector<HTMLInputElement>('[aria-label="GitHub repository"]')!;
		const enter = () => {
			const event = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true });
			input.dispatchEvent(event);
			flushSync();
			return event;
		};
		// Nothing to download yet, and still not Save.
		expect(enter().defaultPrevented).toBe(true);
		expect(input.disabled).toBe(false);

		input.value = 'owner/repo';
		input.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		expect(enter().defaultPrevented).toBe(true);
		// The field waits while the download is being confirmed.
		expect(input.disabled).toBe(true);
		studio.hasDesktop = false;
	});

	it('adds a new library once on a double Enter, without complaint', async () => {
		button('New library…').click();
		await vi.waitFor(() => expect(text()).toContain('A folder of your own in /docs/slidercad'));
		const input = document.querySelector<HTMLInputElement>('[aria-label="Library name"]')!;
		input.value = 'Twice';
		input.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		for (let i = 0; i < 2; i++) input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }));
		await vi.waitFor(() => expect(text()).toContain('Model Libraries (1)'));
		await new Promise((resolve) => setTimeout(resolve));
		expect(text()).not.toContain('already added');
	});
});
