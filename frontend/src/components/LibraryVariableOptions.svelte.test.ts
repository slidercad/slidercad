import { flushSync, mount, unmount } from 'svelte';
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest';

vi.mock('../lib/api', async () => (await import('../lib/testing/studio')).mockedApi());
// happy-dom cannot parse Svelte's standalone table rows.
const table = vi.hoisted((): { props?: { rows: ParamDiffRow[] } } => ({}));
vi.mock('./ParamDiffTable.svelte', () => ({
	default: (_anchor: unknown, props: { rows: ParamDiffRow[] }) => void (table.props = props),
}));

import type { ParamDiffRow } from '../lib/paramDiff';
import { studio } from '../lib/studioState.svelte';
import { makeDetail, makeModel, mockApi, supportDialogs } from '../lib/testing/studio';
import CreatePresetModal from './CreatePresetModal.svelte';
import MovePresetModal from './MovePresetModal.svelte';
import PresetDetailsModal from './PresetDetailsModal.svelte';
import UpdatePresetModal from './UpdatePresetModal.svelte';
import UpdateSourceModal from './UpdateSourceModal.svelte';

const model = makeModel('lib/box');
const detail = makeDetail(model, 20, 'wide');
const wide = {
	key: 'wide',
	label: 'Wide',
	description: '',
	source: 'library',
	params: { width: 21 },
	resolved_params: { width: 21 },
};
const links = { width: 'gap' };
const gap = { name: 'gap', scope: 'global', library_id: '', value: 20, used_by: [] };
const mine = {
	...wide,
	key: 'mine',
	label: 'Mine',
	source: 'user',
	resolved_params: { width: 20 },
	resolved_links: links,
};

describe('library saves', () => {
	let modal: Record<string, unknown>;
	beforeEach(async () => {
		vi.clearAllMocks();
		supportDialogs();
		studio.config.preset_save_scope = 'library';
		studio.variables.variables = [gap];
		mockApi.getModel.mockResolvedValue({ ...detail, presets: [...detail.presets, wide, mine] });
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: {} });
		await studio.selectModel(model.id);
		studio.linkVariable('width', 'gap');
	});
	afterEach(async () => {
		await unmount(modal);
		studio.clearActiveModel();
		document.body.innerHTML = '';
	});
	function checkbox(label: string) {
		const el = [...document.querySelectorAll('label')]
			.find((l) => l.textContent?.includes(label))
			?.querySelector('input');
		if (!el) throw new Error('Missing checkbox ' + label);
		return el;
	}
	function add() {
		flushSync();
		const option = checkbox('Add gap');
		expect(option.checked).toBe(false);
		expect(document.body.textContent).toContain('library gets the number');
		option.click();
		flushSync();
	}
	function submit() {
		document.querySelector('form')!.dispatchEvent(new Event('submit', { bubbles: true, cancelable: true }));
	}
	it.each(['create', 'update'])('sends an opted-in variable on %s', async (action) => {
		const create = action === 'create';
		const api = create ? mockApi.createPreset : mockApi.updatePreset;
		api.mockResolvedValueOnce({ ok: true });
		modal = mount(create ? CreatePresetModal : UpdatePresetModal, { target: document.body });
		if (create) studio.createPresetModalOpen = true;
		else studio.updatePresetModalOpen = true;
		add();
		submit();
		await vi.waitFor(() => expect(api).toHaveBeenCalledOnce());
		expect(api.mock.calls[0][create ? 1 : 2]).toMatchObject({ scope: 'library', links, add_variables: ['gap'] });
	});
	it('uses the stored preset links for Move, independently of live edits', async () => {
		studio.unlinkVariable('width');
		mockApi.movePresetToLibrary.mockResolvedValueOnce({ ok: true });
		modal = mount(MovePresetModal, { target: document.body });
		studio.presetActionTarget = { modelId: model.id, key: 'mine', action: 'move' };
		add();
		[...document.querySelectorAll('button')].find((b) => b.textContent?.trim() === 'Move to Library')!.click();
		await vi.waitFor(() =>
			expect(mockApi.movePresetToLibrary).toHaveBeenCalledWith(model.id, 'mine', { add_variables: ['gap'] }),
		);
	});
	it('rechecks the source preview and applies just a Base link with the preview hash', async () => {
		const preview = {
			ok: true,
			sha256: 'hash',
			changes: [],
			link_changes: [{ path: 'width', before: '', after: 'gap', personal: true }],
			unsupported: [],
		};
		const linked = { ...preview, link_changes: [{ path: 'width', before: '', after: 'gap' }] };
		mockApi.updateModelDefaults
			.mockResolvedValueOnce(preview)
			.mockResolvedValueOnce(linked)
			.mockResolvedValueOnce(linked);
		modal = mount(UpdateSourceModal, { target: document.body });
		studio.openUpdateSourceModal();
		await vi.waitFor(() =>
			expect(table.props?.rows).toEqual([{ path: 'width (yours)', before: 'Unlinked', after: '=gap' }]),
		);
		expect(mockApi.updateModelDefaults.mock.calls[0][1]).toMatchObject({ dry_run: true, links });
		expect(mockApi.updateModelDefaults.mock.calls[0][1]).not.toHaveProperty('add_variables');
		checkbox('I understand').click();
		add();
		await vi.waitFor(() =>
			expect(table.props?.rows).toEqual([{ path: 'width', before: 'Unlinked', after: '=gap' }]),
		);
		expect(document.body.textContent).toContain('1 Base link');
		expect(mockApi.updateModelDefaults.mock.calls[1][1]).toMatchObject({
			dry_run: true,
			links,
			add_variables: ['gap'],
		});
		const button = document.querySelector<HTMLButtonElement>('button[type=submit]')!;
		expect(button.disabled).toBe(true);
		checkbox('I understand').click();
		flushSync();
		expect(button.disabled).toBe(false);
		mockApi.getModel.mockResolvedValueOnce({
			...detail,
			presets: [{ ...detail.presets[0], resolved_links: links, resolved_params: { width: 20 } }],
		});
		submit();
		await vi.waitFor(() => expect(document.body.textContent).toContain('Updated 1 Base link'));
		expect(mockApi.updateModelDefaults.mock.calls[2][1]).toMatchObject({
			dry_run: false,
			links,
			expected_sha256: 'hash',
			add_variables: ['gap'],
		});
		expect(studio.selectedPresetKey).toBe('base');
		expect(studio.paramLinks).toEqual(links);
	});
	it('points to the variable when it alone changes a library preset', () => {
		studio.presets = [{ ...wide, variable_overrides: { width: 'parts/gap' } }];
		expect(studio.presetVerificationScope(studio.presets[0])).toBe('user');
		modal = mount(PresetDetailsModal, { target: document.body });
		studio.presetDetailsModalOpen = true;
		flushSync();
		expect(document.body.textContent).toContain('Changed by your variable');
		expect(document.body.textContent).not.toContain('Revert');
		document.querySelector<HTMLButtonElement>('[title="Manage variable parts/gap"]')!.click();
		expect(studio.variables.focus).toEqual({ libraryId: 'parts', name: 'gap' });
		studio.variables.closeModal();
	});
});
