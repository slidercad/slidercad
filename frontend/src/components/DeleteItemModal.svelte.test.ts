import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { studio } from '../lib/studioState.svelte';
import { mockApi, supportDialogs } from '../lib/testing/studio';
import type { ItemContents } from '../lib/types';
import DeleteItemModal from './DeleteItemModal.svelte';

describe('DeleteItemModal', () => {
	let modal: Record<string, unknown>;
	const text = () => document.body.textContent!.replace(/\s+/g, ' ');
	const button = (name: string) =>
		[...document.querySelectorAll('button')].find((each) => each.textContent?.trim() === name);

	function contents(parts: Partial<ItemContents> = {}): ItemContents {
		return {
			ok: true,
			kind: 'model',
			name: 'Box',
			path: 'box',
			is_folder: true,
			files: ['box/box.py', 'box/presets.json'],
			file_count: 2,
			repository: false,
			imported_by: [],
			imports_checked: true,
			fingerprint: 'abc',
			user_presets: false,
			trash_available: true,
			...parts,
		};
	}

	function ask(parts: Partial<ItemContents> = {}, kind: 'model' | 'helper' = 'model') {
		studio.itemDeletion = { libraryId: 'lib', kind, target: 'lib/box', contents: contents(parts) };
		flushSync();
	}

	beforeEach(() => {
		vi.clearAllMocks();
		supportDialogs();
		studio.os = 'linux';
		studio.config = { ...studio.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
		mockApi.listModels.mockResolvedValue({ ok: true, models: [] });
		modal = mount(DeleteItemModal, { target: document.body });
	});

	afterEach(async () => {
		studio.itemDeletion = null;
		await unmount(modal);
		document.body.innerHTML = '';
	});

	it('says what goes, and what it leaves behind', () => {
		ask({
			file_count: 5,
			repository: true,
			imported_by: [{ library_id: 'other', library_name: 'Other', path: 'crate.py' }],
			imports_checked: false,
			user_presets: true,
		});
		expect(document.querySelector('h2')!.textContent).toBe('Delete Model');
		expect(text()).toContain('box/ ');
		expect(text()).toContain('box/presets.json and 3 more');
		expect(text()).toContain('Git repository');
		expect(text()).toContain('Other: crate.py');
		expect(text()).toContain('there may be more');
		expect(text()).toContain('Your presets for this model are kept if you restore it from the Trash.');
	});

	it('offers nothing to confirm without a trash', () => {
		ask({ trash_available: false }, 'helper');
		expect(document.querySelector('h2')!.textContent).toBe('Delete Helper');
		expect(text()).toContain('cannot be deleted in server mode');
		expect(button('Move to Trash')).toBeUndefined();
	});

	it('shows the files again when they changed, then deletes them', async () => {
		ask();
		mockApi.deleteItem.mockRejectedValueOnce(new ApiRequestError('The files have changed.', 409, 'item_changed'));
		mockApi.getItemContents.mockResolvedValueOnce(contents({ files: ['box/new.stl'], fingerprint: 'def' }));
		button('Move to Trash')!.click();
		await vi.waitFor(() => expect(text()).toContain('box/new.stl'));
		expect(text()).toContain('The files have changed.');

		mockApi.deleteItem.mockResolvedValueOnce({ ok: true });
		await vi.waitFor(() => expect(button('Move to Trash')!.disabled).toBe(false));
		button('Move to Trash')!.click();
		await vi.waitFor(() => expect(studio.itemDeletion).toBeNull());
		expect(mockApi.deleteItem).toHaveBeenLastCalledWith('lib', 'model', 'lib/box', 'def');
	});
});
