import { flushSync, mount, unmount, type Component } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { movableItem } from '../lib/explorerDrag';
import { studio } from '../lib/studioState.svelte';
import { makeHelper, makeModel, makeRefactorPreview, mockApi, supportDialogs } from '../lib/testing/studio';
import RenameItemModal from './RenameItemModal.svelte';
import RenameModelModal from './RenameModelModal.svelte';

const onClose = vi.fn();
let modal: Record<string, unknown>;

const text = () => document.body.textContent!.replace(/\s+/g, ' ');
const submit = () => document.querySelector<HTMLButtonElement>('button[type="submit"]')!;

function show<Props extends Record<string, unknown>>(component: Component<Props>, props: Props) {
	modal = mount(component, { target: document.body, props });
	flushSync();
}

function type(input: HTMLInputElement, value: string) {
	input.value = value;
	input.dispatchEvent(new Event('input', { bubbles: true }));
	flushSync();
}

beforeEach(() => {
	vi.clearAllMocks();
	supportDialogs();
	studio.config = { ...studio.config, libraries: [{ id: 'lib', name: 'Lib', path: '/lib' }] };
	mockApi.listModels.mockResolvedValue({ ok: true, models: [] });
	mockApi.applyRefactor.mockResolvedValue({ ok: true, moved_models: [], new_model_id: '', new_path: 'x' });
});

afterEach(async () => {
	await unmount(modal);
	document.body.innerHTML = '';
});

describe('RenameModelModal', () => {
	const nameInput = () => document.querySelector<HTMLInputElement>('#rename-model-display-name')!;
	const stemInput = () => document.querySelector<HTMLInputElement>('#rename-model-file-stem')!;

	beforeEach(() => show(RenameModelModal, { open: true, model: makeModel('lib/box', { name: 'Box' }), onClose }));

	it('changes only the display name at once', async () => {
		mockApi.renameModel.mockResolvedValue({ ok: true });
		expect(submit().disabled).toBe(true);
		type(nameInput(), 'Crate');
		expect(submit().disabled).toBe(false);
		submit().click();
		await vi.waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(mockApi.renameModel).toHaveBeenCalledWith('lib/box', { name: 'Crate' });
		expect(mockApi.previewRefactor).not.toHaveBeenCalled();
	});

	it('previews a new file name once the typing stops, and applies what it showed', async () => {
		mockApi.previewRefactor.mockResolvedValue(
			makeRefactorPreview({
				rewrites: [
					{
						library_id: 'lib',
						library_name: 'Lib',
						path: 'tray.py',
						changes: [{ line: 1, old_text: 'import box', new_text: 'import crate' }],
					},
				],
			}),
		);
		type(stemInput(), 'cra');
		type(stemInput(), 'crate');
		expect(submit().disabled).toBe(true);
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		expect(mockApi.previewRefactor.mock.calls).toEqual([
			['lib', { kind: 'model', model_id: 'lib/box', new_name: 'crate' }],
		]);
		expect(submit().textContent!.trim()).toBe('Rename & Update Imports');
		submit().click();
		await vi.waitFor(() => expect(onClose).toHaveBeenCalled());
		expect(mockApi.applyRefactor).toHaveBeenCalledWith('lib', {
			kind: 'model',
			model_id: 'lib/box',
			new_name: 'crate',
			fingerprint: 'abc',
		});
	});

	it('refuses a file name that Python cannot import', () => {
		type(stemInput(), 'parts/crate');
		expect(text()).toContain('Use letters, digits, and underscores');
		expect(submit().disabled).toBe(true);
	});
});

describe('RenameItemModal', () => {
	it('renames a helper by its file name', async () => {
		mockApi.previewRefactor.mockResolvedValue(makeRefactorPreview());
		const target = movableItem({ kind: 'helper', helper: makeHelper('lib', 'helpers/screws.py') });
		show(RenameItemModal, { target, onClose });
		const input = document.querySelector('input')!;
		expect(input.value).toBe('screws');
		type(input, 'bolts.py');
		await vi.waitFor(() => expect(submit().disabled).toBe(false));
		expect(mockApi.previewRefactor).toHaveBeenCalledWith('lib', {
			kind: 'helper',
			rel_path: 'helpers/screws.py',
			new_name: 'bolts',
		});
	});

	it('renames a folder by the name it has on disk, and shows why it cannot', async () => {
		mockApi.previewRefactor.mockRejectedValue(new Error("'bin' already exists there"));
		show(RenameItemModal, {
			target: {
				kind: 'folder' as const,
				libraryId: 'lib',
				label: 'My Clips',
				relPath: 'parts/my_clips',
				currentParent: 'parts',
			},
			onClose,
		});
		const input = document.querySelector('input')!;
		expect(input.value).toBe('my_clips');
		type(input, ' ');
		expect(text()).toContain('Name is required.');
		type(input, 'bin');
		await vi.waitFor(() => expect(text()).toContain('already exists there'));
		expect(submit().disabled).toBe(true);
	});
});
