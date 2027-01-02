import { beforeEach, describe, expect, it, vi } from 'vitest';
vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());
import { mockApi } from './testing/studio';
import { VariablesState } from './variablesState.svelte';

const entry = { name: 'gap', scope: 'library', library_id: 'lib', value: 1, used_by: [] };
const response = { ok: true, variables: [entry], libraries: [{ id: 'lib', name: 'Parts', read_only: false }] };
const edit = { name: 'gap', scope: 'library', library_id: 'lib', action: 'update' as const, value: 1 };
const empty = { plan: 'first', problems: [], unchecked: [], presets: [], source_changes: [] };
describe('VariablesState', () => {
	beforeEach(() => {
		vi.clearAllMocks();
	});
	it('opens on a specific library and reports load errors', async () => {
		mockApi.getVariables.mockResolvedValueOnce({
			...response,
			load_error: 'Corrupt file',
			corrupt_backup_path: '/cfg/backup',
		});
		const state = new VariablesState();
		state.openModal({ libraryId: 'lib', name: 'gap' });
		expect(state.modalOpen).toBe(true);
		expect(state.focus?.libraryId).toBe('lib');
		await vi.waitFor(() => expect(state.loaded).toBe(true));
		expect(state.catalog.resolve('lib', 'gap')?.value).toBe(1);
		expect(state.loadError).toBe('Corrupt file');
		expect(state.corruptBackupPath).toBe('/cfg/backup');
		state.closeModal();
		expect(state.focus).toBeNull();
	});
	it('automatically applies an empty plan, including its hash', async () => {
		const changed = vi.fn();
		const state = new VariablesState(changed);
		mockApi.changeVariable.mockResolvedValueOnce(empty).mockResolvedValueOnce(response);
		expect(await state.change(edit)).toBeNull();
		expect(mockApi.changeVariable.mock.calls).toEqual([
			[edit, { dry_run: true }],
			[edit, { expected_plan: 'first' }],
		]);
		expect(changed).toHaveBeenCalledTimes(1);
		expect(state.variables).toEqual([entry]);
	});
	it('requires a fresh confirmation even when a replacement plan is empty', async () => {
		const preview = { ...empty, unchecked: [{ model_id: 'lib/box', model_name: 'Box', reason: 'Failed' }] };
		const fresh = { ...empty, plan: 'second' };
		const state = new VariablesState();
		mockApi.changeVariable
			.mockResolvedValueOnce(preview)
			.mockResolvedValueOnce(fresh)
			.mockResolvedValueOnce(response);
		expect(await state.change(edit)).toEqual(preview);
		expect(await state.change(edit, 'first')).toEqual(fresh);
		expect(state.variables).toEqual([]);
		expect(await state.change(edit, 'second')).toBeNull();
		expect(mockApi.changeVariable).toHaveBeenLastCalledWith(edit, { expected_plan: 'second' });
	});
});
