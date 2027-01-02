import { beforeEach, describe, expect, it, vi } from 'vitest';
vi.mock('./api', async () => (await import('./testing/studio')).mockedApi());

import { StudioState } from './studioState.svelte';
import { makeDetail, makeModel, mockApi } from './testing/studio';
import type { ParamField, VariableEntry } from './types';

const box = makeModel('lib/box');
const shared = { scope: 'library', library_id: 'parts', name: 'gap', value: 10, used_by: [] };
const personal = { ...shared, scope: 'user_library', value: 14 };
const local = { ...shared, library_id: 'lib', value: 5 };
const foreign = 'parts/gap';
const path = 'tab.size';
const group: ParamField = {
	type: 'group',
	path: 'tab',
	name: 'tab',
	label: 'Tab',
	description: '',
	default: null,
	nullable: true,
	group_defaults: { size: 10, depth: 10, height: 5 },
	component_id: 'parts/tab',
	component_preset: 'base',
	set_params: ['depth'],
	children: ['size', 'depth', 'height'].map((name) => ({
		type: 'float',
		path: 'tab.' + name,
		name,
		label: name,
		description: '',
		default: 10,
	})),
};

function modelWithTab(enabled: boolean, size = 14, link = foreign) {
	const detail = makeDetail(box, 30);
	const defaults = { size: 10, depth: 10, height: 10 };
	const resolved = { size, depth: size, height: size };
	detail.fields.push(group);
	detail.group_starts = { tab: { params: { size, depth: 10, height: 5 }, links: { [path]: link } } };
	detail.defaults.tab = enabled ? group.group_defaults : null;
	detail.presets[0] = {
		...detail.presets[0],
		resolved_params: { width: 30, tab: enabled ? { ...group.group_defaults, size } : null },
		resolved_links: enabled ? { [path]: link } : {},
	};
	detail.components['parts/tab'] = {
		id: 'parts/tab',
		library_id: 'parts',
		name: 'Tab',
		defaults,
		presets: [
			{
				key: 'base',
				source: 'base',
				label: 'Base',
				description: '',
				params: {},
				resolved_params: resolved,
				resolved_links: { size: link, depth: link, height: link },
			},
			{
				key: 'plain',
				source: 'library',
				label: 'Plain',
				description: '',
				params: defaults,
				resolved_params: defaults,
			},
		],
	};
	return detail;
}

describe('inherited variable links in the open model', () => {
	let state: StudioState;
	function variables(entries: VariableEntry[]) {
		return { ok: true, libraries: [], variables: entries };
	}
	async function open(enabled = true) {
		state = new StudioState();
		state.config.libraries = [{ id: 'lib', name: 'Lib', path: '/lib' }];
		state.variables.variables = [shared, personal, local];
		mockApi.getModel.mockResolvedValue(modelWithTab(enabled));
		mockApi.listModels.mockResolvedValue({ ok: true, models: [box] });
		mockApi.renderModel.mockResolvedValue({ ok: true, shapes: {} });
		await state.selectModel(box.id);
	}
	beforeEach(() => {
		vi.clearAllMocks();
	});
	it('inherits only start values on enable, then uses the whole explicit pick, including through undo and redo', async () => {
		await open(false);
		state.toggleNullableGroup('tab', group, true);
		expect(state.params.tab).toEqual({ size: 14, depth: 10, height: 5 });
		expect(state.paramLinks).toEqual({ [path]: foreign });
		expect(state.modelVariables.choices).toEqual([local]);
		expect(state.linkVariable('width', foreign)).toContain('Unknown');
		state.selectComponentPreset('tab', 'plain');
		expect(state.paramLinks).toEqual({});
		state.selectComponentPreset('tab', 'base');
		expect(state.paramLinks).toEqual({ [path]: foreign, 'tab.height': foreign, 'tab.depth': foreign });
		state.undoParams();
		expect(state.paramLinks).toEqual({});
		state.redoParams();
		expect(state.paramLinks[path]).toBe(foreign);
		state.toggleNullableGroup('tab', group, false);
		expect(state.paramLinks).toEqual({});
		state.toggleNullableGroup('tab', group, true);
		expect(state.paramLinks['tab.depth']).toBe(foreign);
		state.resetParams();
		expect(state.params.tab).toBeNull();
		expect(state.paramLinks).toEqual({});
	});
	it('keeps edits across variable and preset notifications and a source reload', async () => {
		await open();
		state.updateParam('width', 43, 'preview');
		const events = state as unknown as {
			handleVariablesChangedSSE(): Promise<void>;
			handlePresetsChanged(path: string): Promise<void>;
		};
		mockApi.getVariables.mockResolvedValueOnce(variables([shared, { ...personal, value: 18 }, local]));
		mockApi.getPresets.mockResolvedValueOnce(modelWithTab(true, 18));
		await events.handleVariablesChangedSSE();
		expect(state.params).toMatchObject({ width: 43, tab: { size: 18 } });
		expect(mockApi.listModels).toHaveBeenCalled();
		state.unlinkVariable(path);
		mockApi.getPresets.mockResolvedValueOnce(modelWithTab(true, 10, 'parts/space'));
		await events.handlePresetsChanged('/lib/box/presets.json');
		expect(state.paramLinks).toEqual({});
		expect(state.params).toMatchObject({ width: 43, tab: { size: 18 } });
		state.linkVariable(path, 'gap');
		mockApi.getModel.mockResolvedValueOnce(modelWithTab(true, 18));
		await state.handleFileChanged(box.path);
		expect(state.paramLinks).toEqual({ [path]: 'gap' });
		expect(state.params).toMatchObject({ width: 43, tab: { size: 5 } });
		state.resetParams();
		expect(state.paramLinks).toEqual({ [path]: foreign });
		expect(state.params).toMatchObject({ width: 30, tab: { size: 18 } });
	});
	it('follows a renamed library link on source reload without replacing an unsaved number', async () => {
		await open();
		state.updateParam('width', 43, 'preview');
		state.variables.variables = [{ ...shared, name: 'space' }, local];
		mockApi.getModel.mockResolvedValueOnce(modelWithTab(true, 10, 'parts/space'));
		await state.handleFileChanged(box.path);
		expect(state.paramLinks).toEqual({ [path]: 'parts/space' });
		expect(state.params).toMatchObject({ width: 43, tab: { size: 10 } });
	});
	it('takes the refreshed saved link when renaming an override and keeps its library fallback on undo', async () => {
		await open();
		state.updateParam('width', 43, 'preview');
		mockApi.getPresets.mockResolvedValueOnce(modelWithTab(true, 10));
		mockApi.changeVariable.mockResolvedValueOnce(variables([shared, { ...personal, name: 'clearance' }, local]));
		await state.variables.change({
			action: 'rename',
			scope: 'user_library',
			library_id: 'parts',
			name: 'gap',
			new_name: 'clearance',
		});
		expect(state.paramLinks).toEqual({ [path]: foreign });
		expect(state.params).toMatchObject({ width: 43, tab: { size: 10 } });
		state.undoParams();
		expect(state.paramLinks).toEqual({ [path]: foreign });
		expect(state.params).toMatchObject({ width: 30, tab: { size: 10 } });
	});
	it('prevents quick creation of a shared value that the field cannot use', async () => {
		await open();
		state.variables.variables = [{ ...local, scope: 'global', library_id: '', value: 17 }];
		await expect(
			state.createAndLinkVariable('width', {
				action: 'create',
				scope: 'library',
				library_id: 'lib',
				name: 'gap',
				value: 12,
			}),
		).rejects.toThrow('personal variable');
		expect(mockApi.changeVariable).not.toHaveBeenCalled();
	});
	it('retains unsaved links that still resolve after deleting a global definition', async () => {
		await open();
		state.variables.variables = [shared, personal, local, { ...local, scope: 'global', library_id: '', value: 17 }];
		state.linkVariable('width', 'gap');
		expect(state.params.width).toBe(17);
		mockApi.getPresets.mockResolvedValueOnce(modelWithTab(true));
		mockApi.changeVariable.mockResolvedValueOnce(variables([shared, personal, local]));
		await state.variables.change({ action: 'delete', scope: 'global', library_id: '', name: 'gap' });
		expect(state.paramLinks).toEqual({ width: 'gap', [path]: foreign });
		expect(state.params).toMatchObject({ width: 5, tab: { size: 14 } });
	});
});
