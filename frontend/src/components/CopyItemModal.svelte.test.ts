import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';
import { studio } from '../lib/studioState.svelte';
import { makeHelper, makeModel, supportDialogs } from '../lib/testing/studio';
import CopyItemModal, { type CopyableItem } from './CopyItemModal.svelte';

describe('CopyItemModal', () => {
	let modal: Record<string, unknown> | undefined;
	const onClose = vi.fn();

	function open(target: CopyableItem) {
		modal = mount(CopyItemModal, {
			target: document.body,
			props: { target, onClose },
		});
		flushSync();
	}

	function setInput(input: HTMLInputElement, value: string) {
		input.value = value;
		input.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
	}

	beforeEach(() => {
		supportDialogs();
	});

	afterEach(async () => {
		if (modal) await unmount(modal);
		modal = undefined;
		onClose.mockReset();
		document.body.innerHTML = '';
		vi.restoreAllMocks();
	});

	it('derives the file stem from the model name until edited manually and submits', async () => {
		const copySpy = vi
			.spyOn(studio, 'copyItem')
			.mockResolvedValue({
				ok: true,
				new_model_id: 'lib/models/latch_v2',
				new_path: 'models/latch_v2/latch_v2.py',
			});
		const model = makeModel('lib/models/latch', {
			name: 'Box Latch',
			folders: ['models'],
			rel_path: 'models/latch/latch.py',
		});

		open({ kind: 'model', model });

		const [nameInput, fileInput] = [...document.querySelectorAll<HTMLInputElement>('input')];
		expect(nameInput.value).toBe('Box Latch Copy');
		expect(fileInput.value).toBe('box_latch_copy');
		expect(document.body.textContent).toContain('models/box_latch_copy/box_latch_copy.py');

		setInput(nameInput, 'Box Latch V2');
		expect(fileInput.value).toBe('box_latch_v2');
		expect(document.body.textContent).toContain('models/box_latch_v2/box_latch_v2.py');

		setInput(fileInput, 'latch_v2');
		setInput(nameInput, 'Box Latch Heavy');
		expect(fileInput.value).toBe('latch_v2');

		document.querySelector<HTMLFormElement>('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
		await Promise.resolve();

		expect(copySpy).toHaveBeenCalledWith('lib', {
			kind: 'model',
			target: 'lib/models/latch',
			new_name: 'latch_v2',
			name: 'Box Latch Heavy',
		});
		expect(onClose).toHaveBeenCalled();
	});

	it('copies a helper without a display name field', async () => {
		const copySpy = vi
			.spyOn(studio, 'copyItem')
			.mockResolvedValue({ ok: true, new_path: 'helpers/screws_copy.py' });
		open({ kind: 'helper', helper: makeHelper('lib', 'helpers/screws.py') });

		const inputs = [...document.querySelectorAll<HTMLInputElement>('input')];
		expect(inputs).toHaveLength(1);
		expect(inputs[0].value).toBe('screws_copy');
		expect(document.body.textContent).toContain('helpers/screws_copy.py');

		document.querySelector<HTMLFormElement>('form')!.dispatchEvent(new Event('submit', { cancelable: true }));
		await Promise.resolve();

		expect(copySpy).toHaveBeenCalledWith('lib', {
			kind: 'helper',
			target: 'helpers/screws.py',
			new_name: 'screws_copy',
		});
		expect(onClose).toHaveBeenCalled();
	});
});
