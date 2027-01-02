import { beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());

import { mockApi } from './testing/studio';
import { VariablesState } from './variablesState.svelte';

describe('VariablesState', () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});

	it('refreshes variables, populates byName, and records load errors / backup path', async () => {
		mockApi.getVariables.mockResolvedValueOnce({
			ok: true,
			variables: [{ name: 'magnet_gap', value: 0.15, unit: 'mm', description: 'Press fit', used_by: [] }],
			load_error: 'Recovered from corrupt file',
			corrupt_backup_path: '/cfg/variables.json.corrupt',
		});

		const state = new VariablesState();
		await state.refresh();

		expect(state.loaded).toBe(true);
		expect(state.loading).toBe(false);
		expect(state.variables).toHaveLength(1);
		expect(state.byName.get('magnet_gap')?.value).toBe(0.15);
		expect(state.loadError).toBe('Recovered from corrupt file');
		expect(state.corruptBackupPath).toBe('/cfg/variables.json.corrupt');
	});

	it('runs create, update, rename, and remove and invokes lifecycle callbacks', async () => {
		const onVariablesUpdated = vi.fn();
		const onVariableRenamed = vi.fn();
		const onVariableDeleted = vi.fn();
		const state = new VariablesState({ onVariablesUpdated, onVariableRenamed, onVariableDeleted });

		mockApi.createVariable.mockResolvedValueOnce({
			ok: true,
			variables: [{ name: 'gap', value: 0.2, unit: 'mm', used_by: [] }],
		});
		await state.create({ name: 'gap', value: 0.2, unit: 'mm' });
		expect(state.byName.get('gap')?.value).toBe(0.2);
		expect(onVariablesUpdated).toHaveBeenCalledTimes(1);

		mockApi.updateVariable.mockResolvedValueOnce({
			ok: true,
			variables: [{ name: 'gap', value: 0.25, unit: 'mm', used_by: [] }],
		});
		await state.update('gap', { value: 0.25, unit: 'mm' });
		expect(state.byName.get('gap')?.value).toBe(0.25);
		expect(onVariablesUpdated).toHaveBeenCalledTimes(2);

		mockApi.renameVariable.mockResolvedValueOnce({
			ok: true,
			variables: [{ name: 'clearance', value: 0.25, unit: 'mm', used_by: [] }],
		});
		await state.rename('gap', 'clearance');
		expect(state.byName.has('gap')).toBe(false);
		expect(state.byName.get('clearance')?.value).toBe(0.25);
		expect(onVariableRenamed).toHaveBeenCalledWith('gap', 'clearance');

		mockApi.deleteVariable.mockResolvedValueOnce({ ok: true, variables: [] });
		await state.remove('clearance');
		expect(state.variables).toEqual([]);
		expect(onVariableDeleted).toHaveBeenCalledWith('clearance');
	});

	it('opens and closes modal with optional focused variable', async () => {
		mockApi.getVariables.mockResolvedValue({ ok: true, variables: [] });
		const state = new VariablesState();
		state.openModal('magnet_gap');
		expect(state.modalOpen).toBe(true);
		expect(state.focusedVariable).toBe('magnet_gap');
		expect(mockApi.getVariables).toHaveBeenCalledTimes(1);

		state.closeModal();
		expect(state.modalOpen).toBe(false);
		expect(state.focusedVariable).toBeNull();
	});
});
