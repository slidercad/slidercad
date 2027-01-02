import { VariableCatalog } from './variables';
import { describe, expect, it } from 'vitest';
import { libraryLinkDiff, comparePresetDiff, formatParamValue, revertPresetDiff, updatePresetDiff } from './paramDiff';
import type { ComponentPresetBundle, ParamField, ParamsRecord, Preset } from './types';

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
		library_id: 'lib',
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
			below: { params: { ...DEFAULTS, width: 40, lid: { thickness: 3, label: 'Box' } } },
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
		const preset: Preset = {
			key: 'wide',
			label: 'Wide',
			description: '',
			source: 'library',
			params: { width: 20 },
			user_layer: { links: { width: 'wall_w' } },
			resolved_links: { width: 'wall_w' },
			resolved_params: { ...DEFAULTS, width: 20 },
		};

		expect(revertPresetDiff(preset, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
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
		below: { params: { ...DEFAULTS, width: 40 } },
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
		const preset: Preset = {
			key: 'custom',
			label: 'Custom',
			description: '',
			source: 'user',
			params: {},
			resolved_links: { width: 'old_w' },
			resolved_params: DEFAULTS,
		};
		const live = { ...DEFAULTS, width: 30, lid: { thickness: 2, label: 'Box' } };

		expect(
			updatePresetDiff(preset, 'user', live, { fastener: 'm3' }, DEFAULTS, FIELDS, COMPONENTS, {
				width: 'new_w',
				'lid.thickness': 'lid_t',
			}),
		).toEqual([
			{ path: 'width', before: '=old_w (20)', after: '=new_w (30)' },
			{ path: 'lid.thickness', before: '2', after: '=lid_t (2)' },
		]);

		// Unlinking width while keeping its numeric value shows =old_w (20) -> 20
		expect(
			updatePresetDiff(preset, 'user', DEFAULTS, { fastener: 'm3' }, DEFAULTS, FIELDS, COMPONENTS, {}),
		).toEqual([{ path: 'width', before: '=old_w (20)', after: '20' }]);
	});
});

describe('comparePresetDiff', () => {
	const preset = (key: string, parts: Partial<Preset> = {}): Preset => ({
		key,
		label: key,
		description: '',
		source: 'library',
		params: {},
		resolved_params: DEFAULTS,
		...parts,
	});
	const compare = (
		against: Preset | null,
		live: ParamsRecord,
		picks: Record<string, string> = { fastener: 'm3' },
		fields = FIELDS,
	) => comparePresetDiff(against, live, picks, DEFAULTS, fields, COMPONENTS);

	it('has no differences for a sparse preset whose values are as it resolves', () => {
		const wide = preset('wide', { params: { width: 40 }, resolved_params: { ...DEFAULTS, width: 40 } });
		expect(compare(wide, { ...DEFAULTS, width: 40 })).toEqual([]);
		expect(compare(wide, { ...DEFAULTS, width: 40, enabled: false })).toEqual([
			{ path: 'enabled', before: 'true', after: 'false' },
		]);
	});

	it('lists a field whose variable link differs, with the same value or not', () => {
		const linked = preset('linked', { resolved_links: { width: 'box_w' } });
		const rows = (links: Record<string, string>, live = DEFAULTS) =>
			comparePresetDiff(linked, live, { fastener: 'm3' }, DEFAULTS, FIELDS, COMPONENTS, links);
		expect(rows({ width: 'box_w' })).toEqual([]);
		expect(rows({})).toEqual([{ path: 'width', before: '=box_w (20)', after: '20' }]);
		expect(rows({}, { ...DEFAULTS, width: 25 })).toEqual([{ path: 'width', before: '=box_w (20)', after: '25' }]);
	});

	it('compares with Base what the selected preset changes too', () => {
		const live = { ...DEFAULTS, width: 40, lid: { thickness: 3, label: 'Box' } };
		const rows = [
			{ path: 'width', before: '20', after: '40' },
			{ path: 'lid.thickness', before: '2', after: '3' },
		];
		expect(compare(preset('base'), live)).toEqual(rows);
		expect(compare(null, live)).toEqual(rows);
	});

	it('lists the values another linked preset brings, and not those it leaves alone', () => {
		const live = { ...DEFAULTS, fastener: { hole_d: 4.3, depth: 5 } };
		expect(compare(preset('base'), live, { fastener: 'm4' })).toEqual([
			{ path: 'fastener (preset)', before: 'M3 Insert', after: 'M4 Insert' },
			{ path: 'fastener.hole_d', before: '3.2', after: '4.3' },
		]);
	});

	it('takes the values of a preset that only names a linked one from that one', () => {
		const strong = preset('strong', {
			component_presets: { fastener: 'm4' },
			resolved_params: { ...DEFAULTS, fastener: { hole_d: 4.3, depth: 6 } },
		});
		expect(compare(strong, { ...DEFAULTS, fastener: { hole_d: 4.3, depth: 6 } }, { fastener: 'm4' })).toEqual([]);
		expect(compare(strong, { ...DEFAULTS, fastener: { hole_d: 4.3, depth: 9 } }, { fastener: 'm4' })).toEqual([
			{ path: 'fastener.depth', before: '6', after: '9' },
		]);
	});

	it('says that a group is on or off, with the values of one switched on', () => {
		expect(compare(preset('base'), { ...DEFAULTS, lip: { height: 3 } })).toEqual([
			{ path: 'lip', before: 'Off', after: 'On' },
			{ path: 'lip.height', before: 'None', after: '3' },
		]);
		const lipped = preset('lipped', { resolved_params: { ...DEFAULTS, lip: { height: 3 } } });
		expect(compare(lipped, DEFAULTS)).toEqual([{ path: 'lip', before: 'On', after: 'Off' }]);
	});

	it('names the linked preset of an optional spec, which is off or Auto without one', () => {
		const optional = (parts: Partial<ParamField>): ParamField[] =>
			FIELDS.map((field) => (field.path === 'fastener' ? { ...field, nullable: true, ...parts } : field));
		const without = preset('without', { resolved_params: { ...DEFAULTS, fastener: null } });
		const first = (fields: ParamField[]) => compare(without, DEFAULTS, { fastener: 'm3' }, fields)[0];
		const row = { path: 'fastener (preset)', after: 'M3 Insert' };
		expect(first(optional({}))).toEqual({ ...row, before: 'Off' });
		expect(first(optional({ component_role: 'spec', dynamic: ['preset'] }))).toEqual({ ...row, before: 'Auto' });
	});

	it('leaves out the copies that bind= makes of a changed value', () => {
		const bound = FIELDS.map((field) =>
			field.path === 'lid' ? { ...field, bind: { thickness: 'width' } } : field,
		);
		const live = { ...DEFAULTS, width: 30, lid: { thickness: 30, label: 'Box' } };
		expect(compare(preset('base'), live, { fastener: 'm3' }, bound)).toEqual([
			{ path: 'width', before: '20', after: '30' },
		]);
	});

	it('goes through a list too long to show whole item by item', () => {
		const slots = (width: number) => [
			{ width: 10, label: 'left side' },
			{ width, label: 'right side' },
		];
		const slotted = preset('slotted', { resolved_params: { ...DEFAULTS, slots: slots(20), steps: [1, 2] } });
		expect(compare(slotted, { ...DEFAULTS, slots: slots(25), steps: [1, 3] })).toEqual([
			{ path: 'slots #2.width', before: '20', after: '25' },
			{ path: 'steps', before: '[1,2]', after: '[1,3]' },
		]);
	});

	describe('for a list of groups, whose items may leave out their defaults', () => {
		const slots: ParamField = {
			name: 'slots',
			path: 'slots',
			label: 'Slots',
			description: '',
			type: 'list',
			default: [],
			item: {
				name: 'item',
				path: '',
				label: 'Slot',
				description: '',
				type: 'group',
				default: { width: 10, depth: 4, label: null },
			},
		};
		const fields = [...FIELDS, slots];
		const slotted = (items: unknown[]) =>
			preset('slotted', { params: { slots: items }, resolved_params: { ...DEFAULTS, slots: items } });
		const live = (items: unknown[]) => ({ ...DEFAULTS, slots: items });
		const long = [{ width: 20 }, { depth: 6 }, { width: 30 }];

		it('compares with the default that the control shows', () => {
			const rows = [{ path: 'slots #2.width', before: '10', after: '12' }];
			const edited = live([{ width: 20 }, { width: 12, depth: 6 }, { width: 30 }]);
			expect(compare(slotted(long), edited, undefined, fields)).toEqual(rows);
			const update = [edited, { fastener: 'm3' }, DEFAULTS, fields, COMPONENTS] as const;
			expect(updatePresetDiff(slotted(long), 'user', ...update)).toEqual(rows);
			expect(compare(slotted([{}]), live([{ width: 10, depth: 4, label: null }]), undefined, fields)).toEqual([]);
		});

		it('tells an item that is None from one with the default values, in every diff', () => {
			const optional = [
				...FIELDS,
				{ ...slots, item: { ...slots.item!, nullable: true, default: { width: 10 } } },
			];
			const library = slotted([null]);
			const edited = live([{ width: 10 }]);
			const rows = [{ path: 'slots', before: '[null]', after: '[{"width":10}]' }];
			expect(compare(library, edited, undefined, optional)).toEqual(rows);
			expect(compare(library, live([null]), undefined, optional)).toEqual([]);
			for (const scope of ['user', 'library'] as const) {
				expect(
					updatePresetDiff(library, scope, edited, { fastener: 'm3' }, DEFAULTS, optional, COMPONENTS),
				).toEqual(rows);
			}
			const layered = {
				...library,
				below: { params: library.resolved_params },
				user_layer: { params: edited },
				resolved_params: edited,
			};
			expect(revertPresetDiff(layered, DEFAULTS, optional, COMPONENTS)).toEqual([
				{ path: 'slots', before: '[{"width":10}]', after: '[null]' },
			]);
		});

		it('lists every value of an item that was added or taken out', () => {
			const more = [...long, { width: 7 }];
			expect(compare(slotted(long), live(more), undefined, fields)).toEqual([
				{ path: 'slots #4.width', before: 'Absent', after: '7' },
				{ path: 'slots #4.depth', before: 'Absent', after: '4' },
				{ path: 'slots #4.label', before: 'Absent', after: 'None' },
			]);
			expect(compare(slotted(more), live(long), undefined, fields)).toEqual([
				{ path: 'slots #4.width', before: '7', after: 'Absent' },
				{ path: 'slots #4.depth', before: '4', after: 'Absent' },
				{ path: 'slots #4.label', before: 'None', after: 'Absent' },
			]);
		});
	});

	it('tells an item that is None from one that is not there', () => {
		const names = ['a long enough name', 'and another long one', 'a third'];
		const named = (items: unknown[] | null) => ({ ...DEFAULTS, names: items });
		const against = (items: unknown[] | null) => preset('named', { resolved_params: named(items) });
		const row = { path: 'names #4', before: 'Absent', after: 'None' };
		expect(compare(against(names), named([...names, null]))).toEqual([row]);
		expect(compare(against([...names, null]), named(names))).toEqual([{ ...row, before: 'None', after: 'Absent' }]);
		// A list that there was none of at all is not summed up as so many items either.
		expect(compare(against(null), named(names))).toEqual(
			names.map((name, index) => ({
				path: `names #${index + 1}`,
				before: 'Absent',
				after: JSON.stringify(name),
			})),
		);
	});
});

describe('resolved library links', () => {
	const own = { scope: 'library', library_id: 'lib', name: 'width', value: 25, used_by: [] };
	const variables = new VariableCatalog([
		own,
		{ ...own, scope: 'global', library_id: '', value: 40 },
		{ ...own, scope: 'user_library', name: 'mine', value: 4 },
	]).forLibrary('lib');
	const preset: Preset = {
		key: 'short',
		label: 'Short',
		description: '',
		source: 'library',
		params: {},
		resolved_params: { ...DEFAULTS, width: 40 },
		resolved_links: { width: 'width' },
	};

	it('uses shared numbers and keeps personal links local unless added', () => {
		const live = { ...DEFAULTS, width: 4 };
		const rows = (add: string[]) =>
			updatePresetDiff(
				preset,
				'library',
				live,
				{ fastener: 'm3' },
				DEFAULTS,
				FIELDS,
				COMPONENTS,
				{ width: 'mine' },
				variables,
				add,
			);
		expect(rows([])).toEqual([{ path: 'width', before: '=width (25)', after: '4' }]);
		expect(rows(['mine'])).toEqual([{ path: 'width', before: '=width (25)', after: '=mine (4)' }]);
		expect(libraryLinkDiff({ width: 'width' }, variables, [])).toEqual([
			{ path: 'width', before: '=width (40)', after: '=width (25)' },
		]);
		expect(
			updatePresetDiff(
				preset,
				'library',
				live,
				{ fastener: 'm3' },
				DEFAULTS,
				FIELDS,
				COMPONENTS,
				{ width: 'width' },
				variables,
			),
		).toEqual([]);
	});

	it('reverts an explicit number to the inherited link the layer concealed', () => {
		const layered = {
			...preset,
			user_layer: { params: { width: 40 } },
			below: { params: preset.resolved_params, links: { width: 'parts/gap' } },
			resolved_links: {},
		};
		expect(revertPresetDiff(layered, DEFAULTS, FIELDS, COMPONENTS)).toEqual([
			{ path: 'width', before: '40', after: '=parts/gap (40)' },
		]);
	});
});
