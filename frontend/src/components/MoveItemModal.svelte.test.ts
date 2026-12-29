import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { movableItem } from '../lib/explorerDrag';
import { studio } from '../lib/studioState.svelte';
import { makeModel, makeRefactorPreview, mockApi, supportDialogs } from '../lib/testing/studio';
import type { RefactorPreview } from '../lib/types';
import MoveItemModal from './MoveItemModal.svelte';

const box = makeModel('lib/box');
const importer = { library_id: 'lib', library_name: 'Lib', path: 'crate.py' };

describe('MoveItemModal', () => {
	let modal: Record<string, unknown>;
	const text = () => document.body.textContent!.replace(/\s+/g, ' ');
	const submit = () => document.querySelector<HTMLButtonElement>('button[type="submit"]')!;
	const folders = () => [...document.querySelectorAll('label')].map((e) => e.textContent!.trim());
	const picked = () => document.querySelector('input:checked')?.closest('label')?.textContent?.trim();

	async function open(preview: Partial<RefactorPreview> = {}, destination?: { libraryId: string; relPath: string }) {
		mockApi.previewRefactor.mockResolvedValue(makeRefactorPreview(preview));
		studio.openMoveModal(movableItem({ kind: 'model', model: box }), destination);
		flushSync();
		await vi.waitFor(() => expect(text()).not.toContain('Checking imports'));
		flushSync();
	}

	beforeEach(() => {
		vi.clearAllMocks();
		supportDialogs();
		studio.config = {
			...studio.config,
			libraries: [
				{ id: 'lib', name: 'Lib', path: '/lib' },
				{ id: 'other', name: 'Other', path: '/other' },
				{ id: 'locked', name: 'Locked', path: '/locked', read_only: true },
			],
		};
		studio.models = [
			box,
			makeModel('lib/parts/clip', { folders: ['parts'], folder_labels: ['Parts'] }),
			makeModel('locked/parts/clip', { folders: ['parts'], folder_labels: ['Parts'] }),
		];
		modal = mount(MoveItemModal, { target: document.body });
	});

	afterEach(async () => {
		studio.moveTarget = null;
		await unmount(modal);
		document.body.innerHTML = '';
	});

	it('lists the folders it can go in, and previews the first', async () => {
		await open();
		expect(folders()).toEqual(['parts/', 'Top level']);
		expect(picked()).toBe('parts/');
		expect(mockApi.previewRefactor).toHaveBeenCalledWith('lib', {
			kind: 'model',
			model_id: 'lib/box',
			target_library_id: 'lib',
			target_folder: 'parts',
		});
		expect(submit().textContent!.trim()).toBe('Move');
		expect(submit().disabled).toBe(false);
	});

	it('starts on the folder it was dropped on, and previews again when another is picked', async () => {
		await open({}, { libraryId: 'other', relPath: '' });
		expect(picked()).toBe('Top level');
		document.querySelector<HTMLInputElement>('input[type="radio"]')!.click();
		flushSync();
		expect(submit().disabled).toBe(true);
		await vi.waitFor(() => expect(mockApi.previewRefactor).toHaveBeenCalledTimes(2));
		expect(mockApi.previewRefactor.mock.lastCall![1]).toMatchObject({ target_folder: 'parts' });
	});

	it('never shows the answer about a folder that is no longer picked', async () => {
		let answerFirst!: (preview: RefactorPreview) => void;
		mockApi.previewRefactor.mockReturnValueOnce(new Promise((resolve) => (answerFirst = resolve)));
		studio.openMoveModal(movableItem({ kind: 'model', model: box }));
		flushSync();
		await vi.waitFor(() => expect(mockApi.previewRefactor).toHaveBeenCalledTimes(1));
		mockApi.previewRefactor.mockResolvedValueOnce(makeRefactorPreview({ target_path: 'second.py' }));
		document.querySelectorAll<HTMLInputElement>('input[type="radio"]')[1].click();
		flushSync();
		await vi.waitFor(() => expect(text()).toContain('second.py'));
		answerFirst(makeRefactorPreview({ target_path: 'first.py' }));
		await new Promise((resolve) => setTimeout(resolve));
		flushSync();
		expect(text()).toContain('second.py');
		expect(text()).not.toContain('first.py');
	});

	it('shows what it would change, and what it cannot', async () => {
		await open({
			target_library_id: 'other',
			target_library_name: 'Other',
			companion_files: ['a', 'b', 'c', 'd', 'e', 'f', 'g'],
			user_presets_count: 1,
			rewrites: [{ ...importer, changes: [{ line: 4, old_text: 'import box', new_text: 'import parts.box' }] }],
			read_only_importers: [{ library_id: 'locked', library_name: 'Locked', path: 'knob.py' }],
			imports_checked: false,
		});
		expect(text()).toContain('box.py → Other: parts/box.py');
		expect(text()).toContain('a, b, c, d, e and 2 more');
		expect(text()).toContain('Your presets for 1 model go along.');
		expect(text()).toContain('Imports to update in 1 file');
		expect(document.querySelector('del')!.textContent).toBe('import box');
		expect(document.querySelector('ins')!.textContent).toBe('import parts.box');
		expect(text()).toContain("won't be updated automatically");
		expect(text()).toContain('Locked: knob.py');
		expect(text()).toContain('Not every file could be checked');
		expect(submit().textContent!.trim()).toBe('Move & Update Imports');
	});

	it('cannot be confirmed while an import cannot be rewritten', async () => {
		await open({ can_apply: false, unrewritable: [{ ...importer, reason: 'It is a link to another file' }] });
		expect(text()).toContain('crate.py: It is a link to another file');
		expect(submit().disabled).toBe(true);
	});

	it('previews again when the files changed, for the user to confirm anew', async () => {
		await open();
		mockApi.applyRefactor.mockRejectedValueOnce(
			new ApiRequestError('The files have changed.', 409, 'refactor_changed'),
		);
		mockApi.previewRefactor.mockResolvedValue(makeRefactorPreview({ fingerprint: 'def' }));
		submit().click();
		await vi.waitFor(() => expect(text()).toContain('The files have changed.'));
		flushSync();
		expect(studio.moveTarget).not.toBeNull();

		mockApi.applyRefactor.mockResolvedValueOnce({ ok: true, moved_models: [], new_model_id: '', new_path: '' });
		mockApi.listModels.mockResolvedValueOnce({ ok: true, models: [] });
		submit().click();
		await vi.waitFor(() => expect(studio.moveTarget).toBeNull());
		expect(mockApi.applyRefactor.mock.lastCall![1]).toMatchObject({ fingerprint: 'def', target_folder: 'parts' });
	});

	it('says so when there is nowhere to go', async () => {
		studio.config = { ...studio.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
		studio.models = [box];
		await open();
		expect(text()).toContain('There is no other folder');
		expect(submit().disabled).toBe(true);
		expect(mockApi.previewRefactor).not.toHaveBeenCalled();
	});
});
