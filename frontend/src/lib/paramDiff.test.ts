import { describe, expect, it } from 'vitest';
import { formatParamValue, revertPresetDiff, updatePresetDiff } from './paramDiff';
import type { ComponentPresetBundle, ParamField, ParamsRecord, Preset, VariableEntry } from './types';

const FIELDS: ParamField[] = [
	{ name: 'width', path: 'width', label: 'Width', description: '', type: 'float', default: 20 },
	{ name: 'enabled', path: 'enabled', label: 'Enabled', description: '', type: 'bool', default: true },
	{
		name: 'lid',
		path: 'lid',
		label: 'Lid',
		description: '',
		type: 'group',
		default: { thickness: 2, label: 'Box' },
		children: [
			{
				name: 'thickness',
				path: 'lid.thickness',
				label: 'Thickness',
				description: '',
				type: 'float',
				default: 2,
			},
			{ name: 'label', path: 'lid.label', label: 'Label', description: '', type: 'str', default: 'Box' },
		],
	},
	{
		name: 'fastener',
		path: 'fastener',
		label: 'Fastener',
		description: '',
		type: 'group',
		component_id: 'lib/fastener',
		component_preset: 'm3',
		default: { hole_d: 3.2, depth: 5 },
		group_defaults: { hole_d: 3.2, depth: 5 },
		children: [
			{ name: 'hole_d', path: 'fastener.hole_d', label: 'Hole D', description: '', type: 'float', default: 3.2 },
			{ name: 'depth', path: 'fastener.depth', label: 'Depth', description: '', type: 'float', default: 5 },
		],
	},
	{
		name: 'lip',
		path: 'lip',
		label: 'Lip',
		description: '',
		type: 'group',
		nullable: true,
		default: null,
		group_defaults: { height: 3 },
		children: [{ name: 'height', path: 'lip.height', label: 'Height', description: '', type: 'float', default: 3 }],
	},
];

const DEFAULTS: ParamsRecord = {
	width: 20,
	enabled: true,
	lid: { thickness: 2, label: 'Box' },
	fastener: { hole_d: 3.2, depth: 5 },
	lip: null,
};

const COMPONENTS: Record<string, ComponentPresetBundle> = {
	'lib/fastener': {
		id: 'lib/fastener',
		name: 'Fastener',
		fields: FIELDS[3].children ?? [],
		defaults: { hole_d: 3.2, depth: 5 },
		presets: [
			{
				key: 'm3',
				label: 'M3 Insert',
				description: '',
				source: 'library',
				params: { hole_d: 3.2, depth: 5 },
				resolved_params: { hole_d: 3.2, depth: 5 },
			},
			{
				key: 'm4',
				label: 'M4 Insert',
				description: '',
				source: 'library',
				params: { hole_d: 4.3, depth: 6 },
				resolved_params: { hole_d: 4.3, depth: 6 },
			},
		],
	},
};

describe('formatParamValue', () => {
	it('formats primitives, nullable groups, and arrays compactly', () => {
		expect(formatParamValue(16.5)).toBe('16.5');
		expect(formatParamValue(false)).toBe('false');
		expect(formatParamValue('wide')).toBe('"wide"');
		expect(formatParamValue(null)).toBe('None');
		expect(formatParamValue(null, { height: 3 })).toBe('Off');
		expect(formatParamValue({ height: 3 }, null)).toBe('On');
		expect(formatParamValue([1, 2, 3])).toBe('[1,2,3]');
		expect(formatParamValue([1000000, 2000000, 3000000, 4000000, 5000000, 6000000])).toBe('[6 items]');
	});
});

describe('revertPresetDiff', () => {
	it('shows current user modifications returning to the library preset values', () => {
		const preset: Preset = {
			key: 'wide',
			label: 'Wide',
			description: '',
			source: 'library',
			params: { width: 40, lid: { thickness: 3 } },
			user_layer: { params: { width: 45, lid: { label: 'Custom' }, lip: { height: 4 } } },
			resolved_params: {
				width: 45,
				enabled: true,
				lid: { thickness: 3, label: 'Custom' },
				fastener: { hole_d: 3.2, depth: 5 },
				lip: { height: 4 },
			},
		};

		expect(revertPresetDiff(preset, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
			{ path: 'width', before: '45', after: '40' },
			{ path: 'lid.label', before: '"Custom"', after: '"Box"' },
			{ path: 'lip', before: 'On', after: 'Off' },
		]);
	});

	it('formats component preset picks with their labels', () => {
		const preset: Preset = {
			key: 'base',
			label: 'Base',
			description: '',
			source: 'base',
			params: {},
			user_layer: { component_presets: { fastener: 'm4' } },
			resolved_params: { ...DEFAULTS, fastener: { hole_d: 4.3, depth: 6 } },
		};

		expect(revertPresetDiff(preset, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
			{ path: 'fastener (preset)', before: 'M4 Insert', after: 'M3 Insert' },
		]);
	});

	it('shows variable link changes when reverting a user_layer link', () => {
		const vars = new Map<string, VariableEntry>([
			['wall_w', { name: 'wall_w', value: 20, unit: 'mm', used_by: [] }],
		]);
		const preset: Preset = {
			key: 'wide',
			label: 'Wide',
			description: '',
			source: 'library',
			params: { width: 20 },
			user_layer: { links: { width: 'wall_w' } },
			resolved_params: { ...DEFAULTS, width: 20 },
		};

		expect(revertPresetDiff(preset, DEFAULTS, FIELDS, COMPONENTS, vars)).toEqual([
			{ path: 'width', before: '=wall_w (20)', after: '20' },
		]);
	});
});

describe('updatePresetDiff', () => {
	const layeredLibraryPreset: Preset = {
		key: 'wide',
		label: 'Wide',
		description: '',
		source: 'library',
		params: { width: 40 },
		user_layer: { params: { width: 45 } },
		resolved_params: { ...DEFAULTS, width: 45 },
	};

	it('diffs against the saved preset for user scope and against the library preset for library scope', () => {
		const live = { ...DEFAULTS, width: 45, enabled: false };
		const picks = { fastener: 'm3' };

		expect(updatePresetDiff(layeredLibraryPreset, 'user', live, picks, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
			{ path: 'enabled', before: 'true', after: 'false' },
		]);

		expect(updatePresetDiff(layeredLibraryPreset, 'library', live, picks, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
			{ path: 'width', before: '40', after: '45' },
			{ path: 'enabled', before: 'true', after: 'false' },
		]);
	});

	it('summarizes component preset switches and only lists extra overrides on top of the new preset', () => {
		const preset: Preset = {
			key: 'base',
			label: 'Base',
			description: '',
			source: 'base',
			params: {},
			resolved_params: DEFAULTS,
		};
		const live = { ...DEFAULTS, fastener: { hole_d: 4.3, depth: 8 } };
		const picks = { fastener: 'm4' };

		expect(updatePresetDiff(preset, 'user', live, picks, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
			{ path: 'fastener (preset)', before: 'M3 Insert', after: 'M4 Insert' },
			{ path: 'fastener.depth', before: '6', after: '8' },
		]);
	});

	it('shows nullable groups as Off -> On when enabled', () => {
		const preset: Preset = {
			key: 'base',
			label: 'Base',
			description: '',
			source: 'base',
			params: {},
			resolved_params: DEFAULTS,
		};
		const live = { ...DEFAULTS, lip: { height: 3 } };

		expect(updatePresetDiff(preset, 'user', live, { fastener: 'm3' }, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
			{ path: 'lip', before: 'Off', after: 'On' },
		]);
	});

	it('shows variable link additions, removals, and re-links without duplicating rows', () => {
		const vars = new Map<string, VariableEntry>([
			['old_w', { name: 'old_w', value: 20, used_by: [] }],
			['new_w', { name: 'new_w', value: 30, used_by: [] }],
			['lid_t', { name: 'lid_t', value: 2, used_by: [] }],
		]);
		const preset: Preset = {
			key: 'custom',
			label: 'Custom',
			description: '',
			source: 'user',
			params: {},
			links: { width: 'old_w' },
			resolved_params: DEFAULTS,
		};
		const live = { ...DEFAULTS, width: 30, lid: { thickness: 2, label: 'Box' } };

		expect(
			updatePresetDiff(
				preset,
				'user',
				live,
				{ fastener: 'm3' },
				DEFAULTS,
				FIELDS,
				COMPONENTS,
				{ width: 'new_w', 'lid.thickness': 'lid_t' },
				vars,
			),
		).toEqual([
			{ path: 'width', before: '=old_w (20)', after: '=new_w (30)' },
			{ path: 'lid.thickness', before: '2', after: '=lid_t (2)' },
		]);

		// Unlinking width while keeping its numeric value shows =old_w (20) -> 20
		expect(
			updatePresetDiff(preset, 'user', DEFAULTS, { fastener: 'm3' }, DEFAULTS, FIELDS, COMPONENTS, {}, vars),
		).toEqual([{ path: 'width', before: '=old_w (20)', after: '20' }]);
	});
});
