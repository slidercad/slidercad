import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, mockApi } from '../lib/testing/studio';
import VariablesManager from './VariablesManager.svelte';

let cleanup: (() => void) | null = null;

function mountManager(onNavigate = vi.fn()) {
	const target = document.createElement('div');
	document.body.appendChild(target);
	const instance = mount(VariablesManager, {
		target,
		props: { mode: 'modal', onNavigate },
	});
	cleanup = () => {
		void unmount(instance);
		target.remove();
	};
	flushSync();
	return { target, onNavigate };
}

beforeEach(() => {
	vi.clearAllMocks();
	studio.clearActiveModel();
	studio.variables.variables = [];
	studio.variables.loadError = '';
	studio.variables.corruptBackupPath = '';
	studio.variables.focusedVariable = null;
	mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });
});

afterEach(() => {
	cleanup?.();
	cleanup = null;
});

describe('VariablesManager', () => {
	it('shows empty state and creates a new variable with math evaluation', async () => {
		mockApi.createVariable.mockResolvedValueOnce({
			ok: true,
			variables: [
				{
					name: 'magnet_gap',
					value: 0.15,
					unit: 'mm',
					description: 'Press fit',
					used_by: [],
				},
			],
		});

		const { target } = mountManager();
		expect(target.textContent).toContain('No user variables yet');

		const newBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
			b.textContent?.includes('New Variable'),
		)!;
		newBtn.click();
		flushSync();

		const nameEl = target.querySelector<HTMLInputElement>('input[aria-label="Variable name"]')!;
		const valEl = target.querySelector<HTMLInputElement>('input[aria-label="Variable value"]')!;
		const unitEl = target.querySelector<HTMLInputElement>('input[aria-label="Variable unit"]')!;
		const descEl = target.querySelector<HTMLInputElement>('input[aria-label="Variable description"]')!;

		nameEl.value = 'magnet_gap';
		nameEl.dispatchEvent(new Event('input', { bubbles: true }));
		valEl.value = '0.3 / 2';
		valEl.dispatchEvent(new Event('input', { bubbles: true }));
		unitEl.value = 'mm';
		unitEl.dispatchEvent(new Event('input', { bubbles: true }));
		descEl.value = 'Press fit';
		descEl.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();

		nameEl.closest('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
		await vi.waitFor(() =>
			expect(mockApi.createVariable).toHaveBeenCalledWith({
				name: 'magnet_gap',
				value: 0.15,
				unit: 'mm',
				description: 'Press fit',
			}),
		);
		flushSync();
		expect(target.textContent).toContain('magnet_gap');
		expect(target.textContent).toContain('0.15 mm');
	});

	it('blocks live int conflicts and surfaces server 422 int conflicts on edit', async () => {
		const box = makeModel('lib/box');
		const detail = makeDetail(box, 4);
		detail.fields = [{ name: 'count', path: 'count', label: 'Count', type: 'int', default: 4, description: '' }];
		detail.defaults = { count: 4 };
		detail.presets = [{ key: 'base', label: 'Base', description: '', source: 'base', params: { count: 4 } }];
		mockApi.getModel.mockResolvedValueOnce(detail);
		await studio.selectModel('lib/box');

		studio.variables.variables = [{ name: 'n_slots', value: 4, used_by: [] }];
		studio.paramLinks = { count: 'n_slots' };
		flushSync();

		const { target } = mountManager();
		target.querySelector<HTMLButtonElement>('button[aria-label="Edit n_slots"]')!.click();
		flushSync();

		const valEl = target.querySelector<HTMLInputElement>('input[aria-label="Edit value for n_slots"]')!;
		valEl.value = '4.5';
		valEl.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();

		valEl.closest('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
		flushSync();
		expect(target.querySelector('[role="alert"]')?.textContent).toContain('Count');
		expect(mockApi.updateVariable).not.toHaveBeenCalled();

		// Remove live link so client check passes, then verify server 422 error displays clearly.
		studio.paramLinks = {};
		mockApi.updateVariable.mockRejectedValueOnce(
			new ApiRequestError(
				'Cannot set "n_slots" to 4.5 because integer field "count" is linked',
				422,
				'variable_int_conflict',
			),
		);
		valEl.closest('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
		await vi.waitFor(() =>
			expect(target.querySelector('[role="alert"]')?.textContent).toContain('integer field "count"'),
		);
	});

	it('renames and deletes with inline bake confirmation, and navigates on usage click', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValue(makeDetail(box, 10));
		studio.variables.variables = [
			{
				name: 'gap',
				value: 0.2,
				unit: 'mm',
				used_by: [
					{
						model_id: 'lib/box',
						model_name: 'Box',
						preset_key: 'base',
						preset_label: 'Base',
						field_path: 'width',
						scope: 'user',
					},
				],
			},
		];
		flushSync();

		const { target, onNavigate } = mountManager();

		// Expand usages and click usage to navigate
		const usesBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
			b.textContent?.includes('1 use'),
		)!;
		usesBtn.click();
		flushSync();
		const usageBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
			b.textContent?.includes('Box'),
		)!;
		usageBtn.click();
		await vi.waitFor(() => expect(onNavigate).toHaveBeenCalledTimes(1));

		// Rename
		mockApi.renameVariable.mockResolvedValueOnce({
			ok: true,
			variables: [
				{
					name: 'clearance',
					value: 0.2,
					unit: 'mm',
					used_by: studio.variables.variables[0].used_by,
				},
			],
		});
		target.querySelector<HTMLButtonElement>('button[aria-label="Rename gap"]')!.click();
		flushSync();
		const renameEl = target.querySelector<HTMLInputElement>('input[aria-label="New name for gap"]')!;
		renameEl.value = 'clearance';
		renameEl.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		renameEl.closest('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
		await vi.waitFor(() => expect(mockApi.renameVariable).toHaveBeenCalledWith('gap', { new_name: 'clearance' }));
		await vi.waitFor(() => {
			flushSync();
			const btn = target.querySelector<HTMLButtonElement>('button[aria-label="Delete clearance"]');
			expect(btn).not.toBeNull();
			expect(btn!.disabled).toBe(false);
		});

		// Delete inline confirmation mentions baking value
		mockApi.deleteVariable.mockResolvedValueOnce({ ok: true, variables: [] });
		target.querySelector<HTMLButtonElement>('button[aria-label="Delete clearance"]')!.click();
		flushSync();
		expect(target.textContent?.replace(/\s+/g, ' ')).toContain('bakes 0.2 mm into 1 linked field');
		const confirmBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find(
			(b) => b.textContent?.trim() === 'Delete',
		)!;
		confirmBtn.click();
		await vi.waitFor(() => expect(mockApi.deleteVariable).toHaveBeenCalledWith('clearance'));
	});

	it('expands the usage list without throwing when mounted with focusedVariable set', () => {
		studio.variables.variables = [
			{
				name: 'gap',
				value: 0.2,
				unit: 'mm',
				used_by: [
					{
						model_id: 'lib/box',
						model_name: 'Box',
						preset_key: 'base',
						preset_label: 'Base',
						field_path: 'width',
						scope: 'user',
					},
				],
			},
		];
		studio.variables.focusedVariable = 'gap';

		const { target } = mountManager();

		const usesBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
			b.textContent?.includes('1 use'),
		)!;
		expect(usesBtn.getAttribute('aria-expanded')).toBe('true');
		expect(target.textContent).toContain('Box');
	});
});
