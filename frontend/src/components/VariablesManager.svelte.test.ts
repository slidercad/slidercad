import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());

import { ApiRequestError } from '../lib/api';
import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, mockApi, supportDialogs } from '../lib/testing/studio';
import type { ParamDiffRow } from '../lib/paramDiff';
// happy-dom cannot parse a table row outside its table.
const table = vi.hoisted(() => ({ rows: [] as ParamDiffRow[] }));
vi.mock('./ParamDiffTable.svelte', () => ({
	default: (_anchor: unknown, props: { rows: ParamDiffRow[] }) => void (table.rows = props.rows),
}));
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
	studio.variables.modalOpen = false;
	studio.variables.focus = null;
	studio.variables.libraries = [];
	mockApi.renderModel.mockResolvedValue({ ok: true, shapes: { id: '/box' } });
});

afterEach(() => {
	cleanup?.();
	cleanup = null;
});

describe('VariablesManager', () => {
	it('shows empty state and creates a new variable with math evaluation', async () => {
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [
				{
					name: 'magnet_gap',
					value: 0.15,
					unit: 'mm',
					description: 'Press fit',
					scope: 'global',
					library_id: '',
					used_by: [],
				},
			],
		});

		const { target } = mountManager();
		expect(target.textContent).toContain('No variables yet');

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
			expect(mockApi.changeVariable).toHaveBeenCalledWith(
				{
					action: 'create',
					scope: 'global',
					library_id: '',
					name: 'magnet_gap',
					value: 0.15,
					unit: 'mm',
					description: 'Press fit',
				},
				{},
			),
		);
		flushSync();
		await vi.waitFor(() => expect(target.textContent).toContain('magnet_gap'));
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

		studio.variables.variables = [{ name: 'n_slots', value: 4, scope: 'global', library_id: '', used_by: [] }];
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
		await vi.waitFor(() => expect(target.querySelector('[role="alert"]')?.textContent).toContain('Count'));
		expect(mockApi.changeVariable).not.toHaveBeenCalled();

		// Remove live link so client check passes, then verify server 422 error displays clearly.
		studio.paramLinks = {};
		mockApi.changeVariable.mockRejectedValueOnce(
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

	it('renames and deletes with confirmation, and navigates on usage click', async () => {
		const box = makeModel('lib/box');
		mockApi.getModel.mockResolvedValue(makeDetail(box, 10));
		studio.variables.variables = [
			{
				name: 'gap',
				value: 0.2,
				unit: 'mm',
				scope: 'global',
				library_id: '',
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
		const usesBtn = target.querySelector<HTMLButtonElement>('button[aria-label="Used by gap"]')!;
		expect(usesBtn.textContent).toMatch(/1\s+use/);
		usesBtn.click();
		flushSync();
		const usageBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find((b) =>
			b.textContent?.includes('Box'),
		)!;
		usageBtn.click();
		await vi.waitFor(() => expect(onNavigate).toHaveBeenCalledTimes(1));

		// Rename
		mockApi.changeVariable.mockResolvedValueOnce({
			ok: true,
			libraries: [],
			variables: [
				{
					name: 'clearance',
					value: 0.2,
					unit: 'mm',
					scope: 'global',
					library_id: '',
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
		await vi.waitFor(() =>
			expect(mockApi.changeVariable).toHaveBeenCalledWith(
				{ action: 'rename', scope: 'global', library_id: '', name: 'gap', new_name: 'clearance' },
				{},
			),
		);
		await vi.waitFor(() => {
			flushSync();
			const btn = target.querySelector<HTMLButtonElement>('button[aria-label="Delete clearance"]');
			expect(btn).not.toBeNull();
			expect(btn!.disabled).toBe(false);
		});

		// Delete explains what happens to links without a fallback.
		mockApi.changeVariable.mockResolvedValueOnce({ ok: true, libraries: [], variables: [] });
		target.querySelector<HTMLButtonElement>('button[aria-label="Delete clearance"]')!.click();
		flushSync();
		expect(target.textContent?.replace(/\s+/g, ' ')).toContain('become the number 0.2 mm');
		const confirmBtn = [...target.querySelectorAll<HTMLButtonElement>('button')].find(
			(b) => b.textContent?.trim() === 'Delete',
		)!;
		confirmBtn.click();
		await vi.waitFor(() =>
			expect(mockApi.changeVariable).toHaveBeenCalledWith(
				{ scope: 'global', library_id: '', action: 'delete', name: 'clearance' },
				{},
			),
		);
	});

	it('expands the usage list for the focused definition', () => {
		studio.variables.variables = [
			{
				name: 'gap',
				value: 0.2,
				unit: 'mm',
				scope: 'global',
				library_id: '',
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
		studio.variables.focus = { libraryId: 'lib', name: 'gap' };

		const { target } = mountManager();

		const usesBtn = target.querySelector<HTMLButtonElement>('button[aria-label="Used by gap"]')!;
		expect(usesBtn.textContent).toMatch(/1\s+use/);
		expect(usesBtn.getAttribute('aria-expanded')).toBe('true');
		expect(target.textContent).toContain('Box');
	});
});

const lib = { id: 'lib', name: 'Shop', read_only: false };
const gap = {
	scope: 'library',
	library_id: 'lib',
	name: 'gap',
	value: 2,
	unit: 'mm',
	description: 'Wall gap',
	used_by: [],
};
const local = { ...gap, scope: 'user_library', value: 4 };
const global = { ...gap, scope: 'global', library_id: '', name: 'size' };
const plan = {
	plan: 'p1',
	presets: [
		{
			model_id: 'lib/box',
			model_name: 'Box',
			preset_key: 'base',
			preset_label: 'Base',
			field_paths: ['width'],
			resets_verification: true,
		},
	],
	source_changes: [{ file: 'box.py', line: 10, path: 'width', before: '2', after: '4' }],
	unchecked: [{ model_id: 'lib/case', model_name: 'Case', reason: 'Missing model' }],
	problems: [],
};
function button(target: HTMLElement, label: string) {
	return [...target.querySelectorAll<HTMLButtonElement>('button')].find(
		(b) => b.getAttribute('aria-label') === label || b.textContent?.trim() === label,
	)!;
}
function click(target: HTMLElement, label: string) {
	button(target, label).click();
	flushSync();
}
function submit(target: HTMLElement) {
	target.querySelector('form')!.dispatchEvent(new Event('submit', { cancelable: true, bubbles: true }));
	flushSync();
}

describe('library variables', () => {
	beforeEach(() => {
		supportDialogs();
		studio.variables.variables = [gap, local, global];
		studio.variables.libraries = [lib];
	});

	it('previews library edits, shows impact, and waits for confirmation again on conflict', async () => {
		mockApi.changeVariable
			.mockResolvedValueOnce(plan)
			.mockResolvedValueOnce({ ...plan, plan: 'p2' })
			.mockResolvedValueOnce({ ok: true, libraries: [lib], variables: [{ ...gap, value: 4 }] });
		const { target } = mountManager();
		expect(target.textContent).toContain('Yours 4 mm');
		expect(target.textContent).toContain('Library’s 2 mm');
		expect(target.textContent).toContain('Yours for this library');
		expect(target.textContent).toContain('Yours for all libraries');
		click(target, 'Edit gap');
		const value = target.querySelector<HTMLInputElement>('[aria-label="Edit value for gap"]')!;
		value.value = '4';
		value.dispatchEvent(new Event('input'));
		submit(target);
		await vi.waitFor(() => expect(target.textContent).toContain('Resets verification'));
		expect(target.textContent).toContain('Verification notes are kept');
		expect(target.textContent).toContain('Box');
		expect(target.textContent).toContain('Missing model');
		expect(table.rows).toEqual([
			expect.objectContaining({ line: 10, path: 'box.py · width', before: '2', after: '4' }),
		]);
		const edit = expect.objectContaining({ action: 'update', library_id: 'lib', scope: 'library', value: 4 });
		expect(mockApi.changeVariable).toHaveBeenCalledWith(edit, { dry_run: true });
		click(target, 'Apply Changes');
		await vi.waitFor(() => expect(target.textContent).toContain('library changed'));
		expect(mockApi.changeVariable).toHaveBeenLastCalledWith(edit, { expected_plan: 'p1' });
		click(target, 'Apply Changes');
		await vi.waitFor(() => expect(mockApi.changeVariable).toHaveBeenLastCalledWith(edit, { expected_plan: 'p2' }));
	});

	it('copies globals and blocks plans with errors', async () => {
		mockApi.changeVariable.mockResolvedValueOnce({ ...plan, problems: ['Fractional count'] });
		const { target } = mountManager();
		click(target, 'Move size to Library');
		expect(target.textContent).toContain('global variable will be kept');
		submit(target);
		await vi.waitFor(() => expect(target.textContent).toContain('Fractional count'));
		expect(mockApi.changeVariable).toHaveBeenCalledWith(
			{ scope: 'global', library_id: 'lib', action: 'promote', name: 'size' },
			{ dry_run: true },
		);
		expect(button(target, 'Apply Changes').disabled).toBe(true);
	});

	it('starts with the current library and can switch to another one', async () => {
		const other = { id: 'parts', name: 'Parts', read_only: true };
		studio.variables.libraries = [other, lib];
		mockApi.getModel.mockResolvedValueOnce(makeDetail(makeModel('lib/box'), 20));
		await studio.selectModel('lib/box');
		const { target } = mountManager();
		expect(target.querySelector('[aria-label="Library: Shop"]')).not.toBeNull();
		click(target, 'Parts');
		expect(target.querySelector('[aria-label="Library: Parts"]')).not.toBeNull();

		expect(button(target, 'Edit gap')).toBeUndefined();
		click(target, 'New Variable');
		expect(target.textContent).toContain('read-only');
		expect([...target.querySelectorAll('option')].map((o) => o.value)).toEqual(['global', 'user_library']);
	});

	it('allows override and revert in a locked library without changing the library', async () => {
		const libraries = [{ ...lib, read_only: true }];
		studio.variables.libraries = libraries;
		studio.variables.variables = [gap, global];
		mockApi.changeVariable
			.mockResolvedValueOnce({ ok: true, libraries, variables: [gap, local, global] })
			.mockResolvedValueOnce({ ok: true, libraries, variables: [gap, global] });
		const { target } = mountManager();
		for (const label of ['Edit gap', 'Delete gap', 'Rename gap', 'Move size to Library']) {
			expect(button(target, label).disabled).toBe(true);
			expect(button(target, label).title).toContain('read-only');
		}
		click(target, 'Override gap');
		submit(target);
		await vi.waitFor(() => expect(button(target, 'Revert gap')).toBeDefined());
		expect(mockApi.changeVariable).toHaveBeenCalledWith(
			expect.objectContaining({ scope: 'user_library', library_id: 'lib', action: 'create', name: 'gap' }),
			{},
		);
		click(target, 'Revert gap');
		submit(target);
		await vi.waitFor(() => expect(button(target, 'Override gap')).toBeDefined());
		expect(mockApi.changeVariable).toHaveBeenLastCalledWith(
			{ scope: 'user_library', library_id: 'lib', action: 'delete', name: 'gap' },
			{},
		);
	});

	it('creates shared names and focuses a foreign definition from a field', async () => {
		const other = { id: 'parts', name: 'Parts', read_only: false };
		studio.variables.libraries = [lib, other];
		studio.variables.focus = { libraryId: 'parts', name: 'gap' };
		studio.variables.variables = [gap, { ...gap, library_id: 'parts', description: 'From parts' }];
		const { target } = mountManager();
		expect(target.textContent).toContain('From parts');
		expect(button(target, 'Used by gap').getAttribute('aria-expanded')).toBe('true');
		click(target, 'New Variable');
		const select = target.querySelector('select')!;
		select.value = 'library';
		select.dispatchEvent(new Event('change', { bubbles: true }));
		flushSync();
		expect(select.value).toBe('library');
		for (const [label, value] of [
			['name', 'width'],
			['value', '8'],
		]) {
			const input = target.querySelector<HTMLInputElement>('[aria-label="Variable ' + label + '"]')!;
			input.value = value;
			input.dispatchEvent(new Event('input'));
		}
		mockApi.changeVariable.mockResolvedValueOnce(plan);
		submit(target);
		expect(mockApi.changeVariable).toHaveBeenCalledWith(
			expect.objectContaining({
				action: 'create',
				scope: 'library',
				library_id: 'parts',
				name: 'width',
				value: 8,
			}),
			{ dry_run: true },
		);
	});

	it('resets library selection, search filter, and inline editor on modal reopen and focus change', async () => {
		const other = { id: 'parts', name: 'Parts', read_only: false };
		const partsGap = { ...gap, library_id: 'parts', description: 'From parts' };
		studio.variables.libraries = [other, lib];
		studio.variables.variables = [gap, partsGap, global];
		mockApi.getModel.mockResolvedValueOnce(makeDetail(makeModel('lib/box'), 20));
		mockApi.getVariables.mockResolvedValue({
			ok: true,
			libraries: [other, lib],
			variables: [gap, partsGap, global],
		});
		await studio.selectModel('lib/box');

		const { target } = mountManager();
		studio.variables.openModal();
		await vi.waitFor(() => expect(studio.variables.loading).toBe(false));
		flushSync();
		expect(target.querySelector('[aria-label="Library: Shop"]')).not.toBeNull();

		// Switch library, type a filter, and open an inline editor.
		click(target, 'Parts');
		expect(target.querySelector('[aria-label="Library: Parts"]')).not.toBeNull();
		const filter = target.querySelector<HTMLInputElement>('input[aria-label="Filter variables"]')!;
		filter.value = 'no-match';
		filter.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		expect(target.textContent).toContain('No variables match this filter.');
		click(target, 'New Variable');
		expect(target.querySelector('input[aria-label="Variable name"]')).not.toBeNull();

		// Closing and reopening the modal clears the editor, library override, and filter.
		studio.variables.closeModal();
		flushSync();
		studio.variables.openModal();
		flushSync();
		expect(target.querySelector('input[aria-label="Variable name"]')).toBeNull();
		expect(target.querySelector('[aria-label="Library: Shop"]')).not.toBeNull();
		expect(target.querySelector<HTMLInputElement>('input[aria-label="Filter variables"]')?.value).toBe('');

		// While still open, dirtying search and opening an editor does not block focusing a foreign variable.
		const filter2 = target.querySelector<HTMLInputElement>('input[aria-label="Filter variables"]')!;
		filter2.value = 'size';
		filter2.dispatchEvent(new Event('input', { bubbles: true }));
		flushSync();
		click(target, 'Edit size');
		expect(target.querySelector('input[aria-label="Edit value for size"]')).not.toBeNull();

		studio.variables.openModal({ libraryId: 'parts', name: 'gap' });
		flushSync();
		expect(target.querySelector('input[aria-label="Edit value for size"]')).toBeNull();
		expect(target.querySelector('[aria-label="Library: Parts"]')).not.toBeNull();
		expect(target.querySelector<HTMLInputElement>('input[aria-label="Filter variables"]')?.value).toBe('');
		expect(target.textContent).toContain('From parts');
		expect(button(target, 'Used by gap').getAttribute('aria-expanded')).toBe('true');
	});
});
